//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/TED-H-com/Freedom-VPN/db/migrations"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// cli runs fvpn-migrate name against dsn and returns its exit code, stdout and
// stderr.
func cli(t *testing.T, dsn, name string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run([]string{name}, func(key string) string {
		if key != "FVPN_DATABASE_URL" {
			t.Fatalf("read %s", key)
		}
		return dsn
	}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// versions lists the migrations this build embeds, oldest first.
func versions(t *testing.T) []int64 {
	t.Helper()
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil || len(names) < 4 {
		t.Fatalf("embedded migrations: %v (%d files)", err, len(names))
	}
	var out []int64
	for _, name := range names {
		prefix, _, _ := strings.Cut(name, "_")
		v, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			t.Fatalf("migration name %q", name)
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

// identity is the first line every command prints once connected.
func identity(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var name string
	if err := pool.QueryRow(t.Context(), `SELECT current_database()`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("current_database=%q\n", name)
}

// statusLines is what status prints after the identity line when the
// versions in applied are applied and every other one is pending.
func statusLines(all []int64, applied func(int64) bool) string {
	var b strings.Builder
	for _, v := range all {
		state := "pending"
		if applied(v) {
			state = "applied"
		}
		fmt.Fprintf(&b, "%05d %s\n", v, state)
	}
	return b.String()
}

// recorded lists the versions goose_db_version records as applied.
func recorded(t *testing.T, pool *pgxpool.Pool) []int64 {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT version_id FROM goose_db_version WHERE is_applied AND version_id > 0 ORDER BY version_id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// migrated is an isolated database that fvpn-migrate up has migrated.
func migrated(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	pool, dsn := dbtest.NewUnmigratedWithDSN(t)
	if code, _, stderr := cli(t, dsn, "up"); code != 0 {
		t.Fatalf("up: exit %d, stderr %q", code, stderr)
	}
	return pool, dsn
}

// TestMain_UpAndStatusPrintOnlyTheirLines proves a normal up, a repeated up and
// a status print exactly what the deployment guide and the backup scripts
// read, and nothing on stderr: the backup review compares status's combined
// output line by line.
func TestMain_UpAndStatusPrintOnlyTheirLines(t *testing.T) {
	pool, dsn := dbtest.NewUnmigratedWithDSN(t)
	id := identity(t, pool)
	all := versions(t)
	for range 2 {
		code, stdout, stderr := cli(t, dsn, "up")
		if code != 0 || stdout != id+"migrations applied\n" || stderr != "" {
			t.Fatalf("up: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	}
	code, stdout, stderr := cli(t, dsn, "status")
	if want := id + statusLines(all, func(int64) bool { return true }); code != 0 || stdout != want || stderr != "" {
		t.Fatalf("status: exit %d, stdout %q, stderr %q; want stdout %q", code, stdout, stderr, want)
	}
}

// TestMain_UpNamesTheMigrationThatStopped proves a migration the server
// refuses is named by its file with the server's words, that its own changes
// were rolled back, and which migrations this run applied before it, which
// status then lists as applied.
func TestMain_UpNamesTheMigrationThatStopped(t *testing.T) {
	all := versions(t)
	for _, tc := range []struct {
		table, file string
		before      string
		applied     int
	}{
		{"members", "00001_members.sql", "no migration was applied before it in this run", 0},
		{"usage_events", "00003_ledger_and_work.sql", "the 2 migrations before it in this run, 00001 to 00002, were applied and stay applied", 2},
	} {
		t.Run(tc.table, func(t *testing.T) {
			pool, dsn := dbtest.NewUnmigratedWithDSN(t)
			id := identity(t, pool)
			if _, err := pool.Exec(t.Context(), "CREATE TABLE "+tc.table+" (placeholder int)"); err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := cli(t, dsn, "up")
			want := "migration failed: " + tc.file + ` stopped: the database refused it: relation "` + tc.table + `" already exists (SQLSTATE 42P07)` + "\n" +
				"that migration ran in its own transaction, which was rolled back, so it changed nothing; " + tc.before + "\n"
			if code != 1 || stdout != id || stderr != want {
				t.Fatalf("up: exit %d, stdout %q\nstderr %q\nwant   %q", code, stdout, stderr, want)
			}
			if got := recorded(t, pool); !slices.Equal(got, all[:tc.applied]) {
				t.Fatalf("recorded %v, want %v", got, all[:tc.applied])
			}
			code, stdout, stderr = cli(t, dsn, "status")
			applied := func(v int64) bool { return slices.Contains(all[:tc.applied], v) }
			if want := id + statusLines(all, applied); code != 0 || stdout != want || stderr != "" {
				t.Fatalf("status: exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

// TestMain_UpRefusesAMigrationLeftOutOfOrder proves up applies nothing while
// one of this release's migrations is missing below a later recorded one,
// names it, and that status lists it pending without a note.
func TestMain_UpRefusesAMigrationLeftOutOfOrder(t *testing.T) {
	pool, dsn := migrated(t)
	id := identity(t, pool)
	all := versions(t)
	left := all[1]
	if _, err := pool.Exec(t.Context(), `DELETE FROM goose_db_version WHERE version_id = $1`, left); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := cli(t, dsn, "up")
	want := fmt.Sprintf("migration failed: this release's migration %05d is not applied, but the database records the later migration %05d; fvpn-migrate applies migrations only in order, so it applied nothing\n", left, all[len(all)-1])
	if code != 1 || stdout != id || stderr != want {
		t.Fatalf("up: exit %d, stdout %q\nstderr %q\nwant   %q", code, stdout, stderr, want)
	}
	if got := recorded(t, pool); slices.Contains(got, left) || len(got) != len(all)-1 {
		t.Fatalf("up changed what is recorded: %v", got)
	}
	code, stdout, stderr = cli(t, dsn, "status")
	if want := id + statusLines(all, func(v int64) bool { return v != left }); code != 0 || stdout != want || stderr != "" {
		t.Fatalf("status: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// TestMain_AheadDatabaseIsNamedOnStderr proves status and up still exit 0 and
// print their usual lines on a database migrated past this release, and say so
// on stderr.
func TestMain_AheadDatabaseIsNamedOnStderr(t *testing.T) {
	pool, dsn := migrated(t)
	id := identity(t, pool)
	all := versions(t)
	last := all[len(all)-1]
	if _, err := pool.Exec(t.Context(), `INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)`, last+1); err != nil {
		t.Fatal(err)
	}
	note := fmt.Sprintf("note: the database records migration %05d, newer than this release's newest, %05d: it was migrated past this release, which was not built for its schema\n", last+1, last)
	code, stdout, stderr := cli(t, dsn, "status")
	if want := id + statusLines(all, func(int64) bool { return true }); code != 0 || stdout != want || stderr != note {
		t.Fatalf("status: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = cli(t, dsn, "up")
	if code != 0 || stdout != id+"migrations applied\n" || stderr != note {
		t.Fatalf("up: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// TestMain_UpFailureReadsARealPartialError proves the message holds for what
// goose itself returns when a later migration in a run fails, with the
// server's SQLSTATE found through goose's wrapping.
func TestMain_UpFailureReadsARealPartialError(t *testing.T) {
	pool, _ := dbtest.NewUnmigratedWithDSN(t)
	sources := fstest.MapFS{
		"00001_a.sql": {Data: []byte("-- +goose Up\nCREATE TABLE a (id int);\n")},
		"00002_b.sql": {Data: []byte("-- +goose Up\nCREATE TABLE b (id int);\n")},
		"00003_c.sql": {Data: []byte("-- +goose Up\nCREATE TABLE c (id int);\nSELECT 1/0;\n")},
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sources)
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Up(t.Context())
	var partial *goose.PartialError
	if !errors.As(err, &partial) {
		t.Fatalf("want a partial error, got %v", err)
	}
	want := "migration failed: 00003_c.sql stopped: the database refused it: division by zero (SQLSTATE 22012)\n" +
		"that migration ran in its own transaction, which was rolled back, so it changed nothing; the 2 migrations before it in this run, 00001 to 00002, were applied and stay applied"
	if got := upFailure(t.Context(), err, sources); got != want {
		t.Fatalf("upFailure:\n%q\nwant\n%q", got, want)
	}
	var c *string
	if err := pool.QueryRow(t.Context(), `SELECT to_regclass('public.c')::text`).Scan(&c); err != nil || c != nil {
		t.Fatalf("table c survived the rollback: %v %v", c, err)
	}
}

// TestMain_AMissingPrivilegeNamesTheRole proves a role that may not create
// in the schema gets the server's words, its SQLSTATE and what to check in
// FVPN_DATABASE_URL, from up, status and grants alike.
func TestMain_AMissingPrivilegeNamesTheRole(t *testing.T) {
	pool, dsn := dbtest.NewUnmigratedWithDSN(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var canCreate bool
	if err := pool.QueryRow(ctx, `SELECT rolsuper OR rolcreaterole FROM pg_roles WHERE rolname = current_user`).Scan(&canCreate); err != nil {
		t.Fatal(err)
	}
	if !canCreate {
		t.Skip("the test database user cannot create roles")
	}
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	role := "fvpn_t_noddl_" + hex.EncodeToString(b)
	quoted := pgx.Identifier{role}.Sanitize()
	if _, err := pool.Exec(ctx, "CREATE ROLE "+quoted+" NOLOGIN"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := pool.Exec(ctx, "DROP ROLE IF EXISTS "+quoted); err != nil {
			t.Errorf("drop test role: %v", err)
		}
	})
	if _, err := pool.Exec(ctx, "GRANT "+quoted+" TO current_user"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "REVOKE CREATE ON SCHEMA public FROM PUBLIC"); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("role", role)
	u.RawQuery = q.Encode()
	id := identity(t, pool)
	code, stdout, stderr := cli(t, u.String(), "up")
	want := "migration failed: could not read which migrations the database records: the database refused it: permission denied for schema public (SQLSTATE 42501); the role in FVPN_DATABASE_URL lacks that privilege, and fvpn-migrate runs as the role that owns the schema\n"
	if code != 1 || stdout != id || stderr != want {
		t.Fatalf("up: exit %d, stdout %q\nstderr %q\nwant   %q", code, stdout, stderr, want)
	}
	code, stdout, stderr = cli(t, u.String(), "status")
	want = "migration status failed: the database refused it: permission denied for schema public (SQLSTATE 42501); the role in FVPN_DATABASE_URL lacks that privilege, and fvpn-migrate runs as the role that owns the schema\n"
	if code != 1 || stdout != id || stderr != want {
		t.Fatalf("status: exit %d, stdout %q\nstderr %q\nwant   %q", code, stdout, stderr, want)
	}
	code, stdout, stderr = cli(t, u.String(), "grants")
	want = "runtime grants failed: could not read which migrations the database records: the database refused it: permission denied for schema public (SQLSTATE 42501); the role in FVPN_DATABASE_URL lacks that privilege, and fvpn-migrate runs as the role that owns the schema; no grant was changed\n"
	if code != 1 || stdout != id || stderr != want {
		t.Fatalf("grants: exit %d, stdout %q\nstderr %q\nwant   %q", code, stdout, stderr, want)
	}
}

// pendingTail ends the refusal grants prints while migrations are pending.
const pendingTail = ", and its grant file is written for the schema they make; run fvpn-migrate up first; no grant was changed\n"

// TestMain_GrantsRefusesWhileMigrationsArePending proves grants applies
// nothing on a database that has not run this release's migrations, whether
// it has run none or all but the newest, and names them.
func TestMain_GrantsRefusesWhileMigrationsArePending(t *testing.T) {
	all := versions(t)
	t.Run("none applied", func(t *testing.T) {
		pool, dsn := dbtest.NewUnmigratedWithDSN(t)
		id := identity(t, pool)
		code, stdout, stderr := cli(t, dsn, "grants")
		want := fmt.Sprintf("runtime grants failed: %d of this release's migrations are not applied, %05d the oldest and %05d the newest", len(all), all[0], all[len(all)-1]) + pendingTail
		if code != 1 || stdout != id || stderr != want {
			t.Fatalf("grants: exit %d, stdout %q\nstderr %q\nwant   %q", code, stdout, stderr, want)
		}
	})
	t.Run("newest pending", func(t *testing.T) {
		pool, dsn := migrated(t)
		id := identity(t, pool)
		last := all[len(all)-1]
		if _, err := pool.Exec(t.Context(), `DELETE FROM goose_db_version WHERE version_id = $1`, last); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := cli(t, dsn, "grants")
		want := fmt.Sprintf("runtime grants failed: this release's migration %05d is not applied", last) + pendingTail
		if code != 1 || stdout != id || stderr != want {
			t.Fatalf("grants: exit %d, stdout %q\nstderr %q\nwant   %q", code, stdout, stderr, want)
		}
	})
}

// TestMain_GrantsRefusesADatabaseAheadOfThisRelease proves grants applies
// nothing on a database that records a migration newer than this release
// carries, whose tables this release's grant file would leave without their
// privileges.
func TestMain_GrantsRefusesADatabaseAheadOfThisRelease(t *testing.T) {
	pool, dsn := migrated(t)
	id := identity(t, pool)
	all := versions(t)
	last := all[len(all)-1]
	if _, err := pool.Exec(t.Context(), `INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)`, last+1); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := cli(t, dsn, "grants")
	want := fmt.Sprintf("runtime grants failed: the database records migration %05d, newer than this release's newest, %05d; this release's grant file would take the runtime roles' privileges on the tables it does not know, so run fvpn-migrate grants from the release that carries %05d; no grant was changed\n", last+1, last, last+1)
	if code != 1 || stdout != id || stderr != want {
		t.Fatalf("grants: exit %d, stdout %q\nstderr %q\nwant   %q", code, stdout, stderr, want)
	}
}

// TestMain_GrantsNamesAMissingRoleAndChangesNothing proves grants on a
// migrated database whose cluster lacks the runtime roles prints the line the
// database README quotes, says who creates the roles, and rolls back the
// file's first statement, which would take CREATE on the schema from PUBLIC.
func TestMain_GrantsNamesAMissingRoleAndChangesNothing(t *testing.T) {
	pool, dsn := migrated(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var present int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_roles WHERE rolname IN ('fvpn_control', 'fvpn_worker', 'fvpn_recovery', 'fvpn_retention', 'fvpn_backup')`).Scan(&present); err != nil {
		t.Fatal(err)
	}
	if present != 0 {
		t.Skip("this cluster has runtime roles, so the grants would apply")
	}
	if _, err := pool.Exec(ctx, "GRANT CREATE ON SCHEMA public TO PUBLIC"); err != nil {
		t.Fatal(err)
	}
	id := identity(t, pool)
	code, stdout, stderr := cli(t, dsn, "grants")
	want := `runtime grants failed (SQLSTATE 42704): role "fvpn_control" does not exist; nothing was changed; the cluster administrator creates the runtime roles before the grants run, as the deployment runbook's section 3.2 shows` + "\n"
	if code != 1 || stdout != id || stderr != want {
		t.Fatalf("grants: exit %d, stdout %q\nstderr %q\nwant   %q", code, stdout, stderr, want)
	}
	var create bool
	if err := pool.QueryRow(ctx, `SELECT has_schema_privilege('public', 'public', 'CREATE')`).Scan(&create); err != nil || !create {
		t.Fatalf("PUBLIC lost CREATE on the schema: %v %v", create, err)
	}
}
