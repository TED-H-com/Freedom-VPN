// fvpn-migrate uses FVPN_DATABASE_URL and never prints connection credentials.
// `up` applies forward migrations, `status` lists them, and `grants` applies the
// least-privilege runtime grants in db/grants/runtime.sql after `up`. When a
// command stops, it says why in words: which migration failed and whether its
// changes were rolled back, a migration left out of order, or the database
// server's refusal with its SQLSTATE. `up` and `status` also say when the
// database records a migration newer than this release carries; `grants`
// applies nothing then, or while a migration is pending.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/db/grants"
	"github.com/TED-H-com/Freedom-VPN/db/migrations"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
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
credentials are never printed.

When a command stops, it says why on stderr. up applies migrations only in
order and names the migration that failed and what stays applied. up and
status still exit 0, with a note on stderr, when the database records a
migration newer than this release carries. grants applies nothing then, or
while any of this release's migrations is pending.`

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
	ctx, cancel := context.WithTimeout(signalCtx, runLimit)
	defer cancel()
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{StatementTimeout: statementLimit, LockTimeout: lockLimit})
	if err != nil {
		fmt.Fprintln(stderr, connectFailure(err))
		return 1
	}
	defer pool.Close()
	var database string
	if err = pool.QueryRow(ctx, "SELECT current_database()").Scan(&database); err != nil {
		fmt.Fprintln(stderr, "database identity query failed: "+reason(ctx, err))
		return 1
	}
	fmt.Fprintf(stdout, "current_database=%q\n", database)
	switch name {
	case "up":
		return up(ctx, pool, stdout, stderr)
	case "grants":
		return applyGrants(ctx, pool, stdout, stderr)
	}
	state, err := db.ReadMigrationState(ctx, pool)
	if err != nil {
		fmt.Fprintln(stderr, "migration status failed: "+reason(ctx, err))
		return 1
	}
	for _, s := range state.Status {
		fmt.Fprintf(stdout, "%05d %s\n", s.Source.Version, s.State)
	}
	if note := aheadNote(state); note != "" {
		fmt.Fprintln(stderr, note)
	}
	return 0
}

// up reads what the database records first. It applies nothing while one of
// this release's migrations is left behind a later one, since migrations run
// only in order; otherwise it applies the pending ones and, if one fails, says
// which and why. Either way it says when the database was migrated past this
// release.
func up(ctx context.Context, pool *pgxpool.Pool, stdout, stderr io.Writer) int {
	state, err := db.ReadMigrationState(ctx, pool)
	if err != nil {
		fmt.Fprintln(stderr, "migration failed: could not read which migrations the database records: "+reason(ctx, err))
		return 1
	}
	if missing := outOfOrder(state); len(missing) > 0 {
		fmt.Fprintln(stderr, outOfOrderFailure(state, missing))
		return 1
	}
	if err = db.Migrate(ctx, pool); err != nil {
		fmt.Fprintln(stderr, upFailure(ctx, err, migrations.FS))
		return 1
	}
	fmt.Fprintln(stdout, "migrations applied")
	if note := aheadNote(state); note != "" {
		fmt.Fprintln(stderr, note)
	}
	return 0
}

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

// applyGrants first reads which migrations the database records and applies
// nothing while one of this release's is pending or the database records a
// newer one. It then runs the runtime grant file in one transaction and prints
// how many tables each runtime role reaches and whether fvpn_backup reads all
// data. Each failure says why on stderr, with a server refusal's SQLSTATE and
// message, such as a missing role, and never credentials.
func applyGrants(ctx context.Context, pool *pgxpool.Pool, stdout, stderr io.Writer) int {
	tx, state, err := db.BeginMigrationCheck(ctx, pool)
	if err != nil {
		fmt.Fprintln(stderr, "runtime grants failed: could not read which migrations the database records: "+reason(ctx, err)+"; no grant was changed")
		return 1
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if blocked := grantsBlocked(state); blocked != "" {
		fmt.Fprintln(stderr, blocked)
		return 1
	}
	if err = grants.ApplyAndCommit(ctx, tx, grants.RuntimeSQL); err != nil {
		fmt.Fprintln(stderr, grantsFailure(ctx, err))
		return 1
	}
	fmt.Fprintln(stdout, "runtime grants applied")
	for _, role := range grants.Roles {
		var tables int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'public' AND c.relkind = 'r'
			AND (has_table_privilege($1, c.oid, 'SELECT,INSERT,UPDATE,DELETE')
				OR has_any_column_privilege($1, c.oid, 'SELECT,INSERT,UPDATE'))`, role).Scan(&tables); err != nil {
			fmt.Fprintln(stderr, readBackFailure(ctx, "how many tables "+role+" reaches", err))
			return 1
		}
		fmt.Fprintf(stdout, "%s tables=%d\n", role, tables)
	}
	reads, err := grants.BackupReadsAllData(ctx, pool)
	if err != nil {
		fmt.Fprintln(stderr, readBackFailure(ctx, "whether fvpn_backup can use pg_read_all_data", err))
		return 1
	}
	fmt.Fprintf(stdout, "fvpn_backup pg_read_all_data=%t\n", reads)
	if !reads {
		fmt.Fprintln(stderr, "fvpn_backup is not a member of pg_read_all_data; the cluster administrator grants it once: GRANT pg_read_all_data TO fvpn_backup;")
	}
	return 0
}
