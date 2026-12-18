// fvpn-migrate uses FVPN_DATABASE_URL and never prints connection credentials.
// `up` applies forward migrations, `status` lists them, and `grants` applies the
// least-privilege runtime grants in db/grants/runtime.sql after `up`.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/TED-H-com/Freedom-VPN/db/grants"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// usage is the help text; -h prints it on stderr and exits 0, and a mistake
// prints it and exits 2.
const usage = `usage: fvpn-migrate COMMAND

Commands:
  up      apply the forward migrations
  status  list every migration and whether it is applied
  grants  apply the least-privilege runtime grants (run after up)

The database is read from FVPN_DATABASE_URL, which is required. Connection
credentials are never printed.`

func main() { os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr)) }

// command reads the one argument. Asking for help, before or after the command,
// prints the usage and exits 0; any other mistake prints the usage and exits 2.
// Neither reads FVPN_DATABASE_URL or connects.
func command(args []string, stderr io.Writer) (name string, code int, ok bool) {
	for _, arg := range args {
		switch arg {
		case "-h", "-help", "--h", "--help":
			fmt.Fprintln(stderr, usage)
			return "", 0, false
		}
	}
	if len(args) == 1 {
		switch args[0] {
		case "up", "status", "grants":
			return args[0], 0, true
		case "help":
			fmt.Fprintln(stderr, usage)
			return "", 0, false
		}
	}
	fmt.Fprintln(stderr, usage)
	return "", 2, false
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	name, code, ok := command(args, stderr)
	if !ok {
		return code
	}
	dsn := getenv("FVPN_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(stderr, "FVPN_DATABASE_URL is required")
		return 2
	}
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signalCtx, 10*time.Minute)
	defer cancel()
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{StatementTimeout: 5 * time.Minute, LockTimeout: time.Minute})
	if err != nil {
		fmt.Fprintln(stderr, connectFailure(err))
		return 1
	}
	defer pool.Close()
	var database string
	if err = pool.QueryRow(ctx, "SELECT current_database()").Scan(&database); err != nil {
		fmt.Fprintln(stderr, "database identity query failed")
		return 1
	}
	fmt.Fprintf(stdout, "current_database=%q\n", database)
	if name == "up" {
		if err = db.Migrate(ctx, pool); err != nil {
			fmt.Fprintln(stderr, "migration failed; inspect database diagnostics using authorized tooling")
			return 1
		}
		fmt.Fprintln(stdout, "migrations applied")
		return 0
	}
	if name == "grants" {
		return applyGrants(ctx, pool, stdout, stderr)
	}
	status, err := db.MigrationStatus(ctx, pool)
	if err != nil {
		fmt.Fprintln(stderr, "migration status failed")
		return 1
	}
	for _, s := range status {
		fmt.Fprintf(stdout, "%05d %s\n", s.Source.Version, s.State)
	}
	return 0
}

// applyGrants runs the runtime grant file in one transaction, then prints how many
// tables each runtime role reaches and whether fvpn_backup reads all data. An error
// prints its SQLSTATE and message, such as a missing role, never credentials.
// connectFailure is the line fvpn-migrate prints when it cannot connect. It
// starts with "database connection failed", the words the deployment guide's
// read-back waits for, and goes on with the reason the connection found.
func connectFailure(err error) string {
	const failed = "database connection failed"
	if s := err.Error(); strings.HasPrefix(s, failed) {
		return s
	}
	return failed + ": " + err.Error()
}

func applyGrants(ctx context.Context, pool *pgxpool.Pool, stdout, stderr io.Writer) int {
	if err := grants.Apply(ctx, pool); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			fmt.Fprintf(stderr, "runtime grants failed (SQLSTATE %s): %s; nothing was changed\n", pgErr.Code, pgErr.Message)
		} else {
			fmt.Fprintln(stderr, "runtime grants failed; nothing was changed")
		}
		return 1
	}
	fmt.Fprintln(stdout, "runtime grants applied")
	for _, role := range grants.Roles {
		var tables int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'public' AND c.relkind = 'r'
			AND (has_table_privilege($1, c.oid, 'SELECT,INSERT,UPDATE,DELETE')
				OR has_any_column_privilege($1, c.oid, 'SELECT,INSERT,UPDATE'))`, role).Scan(&tables); err != nil {
			fmt.Fprintln(stderr, "runtime grant read-back failed")
			return 1
		}
		fmt.Fprintf(stdout, "%s tables=%d\n", role, tables)
	}
	reads, err := grants.BackupReadsAllData(ctx, pool)
	if err != nil {
		fmt.Fprintln(stderr, "runtime grant read-back failed")
		return 1
	}
	fmt.Fprintf(stdout, "fvpn_backup pg_read_all_data=%t\n", reads)
	if !reads {
		fmt.Fprintln(stderr, "fvpn_backup is not a member of pg_read_all_data; the cluster administrator grants it once: GRANT pg_read_all_data TO fvpn_backup;")
	}
	return 0
}
