// fvpn-migrate uses FVPN_DATABASE_URL and never prints connection credentials.
// `up` applies forward migrations, `status` lists them, and `grants` applies the
// least-privilege runtime grants in db/grants/runtime.sql after `up`.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/TED-H-com/Freedom-VPN/db/grants"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() { os.Exit(run()) }
func run() int {
	if len(os.Args) != 2 || (os.Args[1] != "up" && os.Args[1] != "status" && os.Args[1] != "grants") {
		fmt.Fprintln(os.Stderr, "usage: fvpn-migrate up|status|grants (FVPN_DATABASE_URL required)")
		return 2
	}
	dsn := os.Getenv("FVPN_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "FVPN_DATABASE_URL is required")
		return 2
	}
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signalCtx, 10*time.Minute)
	defer cancel()
	pool, err := db.Open(ctx, dsn, db.OpenOptions{StatementTimeout: 5 * time.Minute, LockTimeout: time.Minute})
	if err != nil {
		fmt.Fprintln(os.Stderr, "database connection failed")
		return 1
	}
	defer pool.Close()
	var database string
	if err = pool.QueryRow(ctx, "SELECT current_database()").Scan(&database); err != nil {
		fmt.Fprintln(os.Stderr, "database identity query failed")
		return 1
	}
	fmt.Printf("current_database=%q\n", database)
	if os.Args[1] == "up" {
		if err = db.Migrate(ctx, pool); err != nil {
			fmt.Fprintln(os.Stderr, "migration failed; inspect database diagnostics using authorized tooling")
			return 1
		}
		fmt.Println("migrations applied")
		return 0
	}
	if os.Args[1] == "grants" {
		return applyGrants(ctx, pool)
	}
	status, err := db.MigrationStatus(ctx, pool)
	if err != nil {
		fmt.Fprintln(os.Stderr, "migration status failed")
		return 1
	}
	for _, s := range status {
		fmt.Printf("%05d %s\n", s.Source.Version, s.State)
	}
	return 0
}

// applyGrants runs the runtime grant file in one transaction, then prints how many
// tables each runtime role reaches and whether fvpn_backup reads all data. An error
// prints its SQLSTATE and message, such as a missing role, never credentials.
func applyGrants(ctx context.Context, pool *pgxpool.Pool) int {
	if err := grants.Apply(ctx, pool); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			fmt.Fprintf(os.Stderr, "runtime grants failed (SQLSTATE %s): %s; nothing was changed\n", pgErr.Code, pgErr.Message)
		} else {
			fmt.Fprintln(os.Stderr, "runtime grants failed; nothing was changed")
		}
		return 1
	}
	fmt.Println("runtime grants applied")
	for _, role := range grants.Roles {
		var tables int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'public' AND c.relkind = 'r'
			AND (has_table_privilege($1, c.oid, 'SELECT,INSERT,UPDATE,DELETE')
				OR has_any_column_privilege($1, c.oid, 'SELECT,INSERT,UPDATE'))`, role).Scan(&tables); err != nil {
			fmt.Fprintln(os.Stderr, "runtime grant read-back failed")
			return 1
		}
		fmt.Printf("%s tables=%d\n", role, tables)
	}
	reads, err := grants.BackupReadsAllData(ctx, pool)
	if err != nil {
		fmt.Fprintln(os.Stderr, "runtime grant read-back failed")
		return 1
	}
	fmt.Printf("fvpn_backup pg_read_all_data=%t\n", reads)
	if !reads {
		fmt.Fprintln(os.Stderr, "fvpn_backup is not a member of pg_read_all_data; the cluster administrator grants it once: GRANT pg_read_all_data TO fvpn_backup;")
	}
	return 0
}
