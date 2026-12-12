//go:build integration

package grants

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"
)

// pgTools are the pg_dump and pg_restore the logical restore test runs.
type pgTools struct{ dump, restore string }

var toolMajor = regexp.MustCompile(`\(PostgreSQL\) (\d+)`)

// findPGTools locates pg_dump and pg_restore. When FVPN_TEST_PG_BINDIR is set it
// must hold both, and they must work: the PostgreSQL workflow points it at
// wrappers that run the service container's own PostgreSQL 17 tools, so the test
// cannot silently skip there. Otherwise the tools come from PATH, and the test
// skips when either is missing or older than the server, because pg_dump refuses
// to dump a newer server.
func findPGTools(t *testing.T, admin *pgxpool.Pool) pgTools {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var num string
	if err := admin.QueryRow(ctx, "SHOW server_version_num").Scan(&num); err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(num)
	if err != nil {
		t.Fatalf("server_version_num %q: %v", num, err)
	}
	server := n / 10000
	dir := os.Getenv("FVPN_TEST_PG_BINDIR")
	fail := t.Skipf
	if dir != "" {
		fail = t.Fatalf
		// go test runs each package in its own directory, so a relative
		// directory would name a different place for every package.
		if dir, err = filepath.Abs(dir); err != nil {
			t.Fatalf("FVPN_TEST_PG_BINDIR: %v", err)
		}
	}
	var tools pgTools
	for _, c := range []struct {
		name string
		dst  *string
	}{{"pg_dump", &tools.dump}, {"pg_restore", &tools.restore}} {
		path := filepath.Join(dir, c.name)
		if dir == "" {
			if path, err = exec.LookPath(c.name); err != nil {
				fail("%s not found on PATH; set FVPN_TEST_PG_BINDIR to a directory holding PostgreSQL %d client tools", c.name, server)
				return tools
			}
		}
		out, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
		m := toolMajor.FindSubmatch(out)
		if err != nil || m == nil {
			fail("%s --version: %v: %.200s", path, err, out)
			return tools
		}
		if major, _ := strconv.Atoi(string(m[1])); major < server {
			fail("%s is PostgreSQL %d, older than the server's %d", path, major, server)
			return tools
		}
		*c.dst = path
	}
	return tools
}

// libpqEnv carries a DSN's connection settings to a client tool in the
// environment, so no password reaches a command line. Any PG* variable already
// set is dropped first. Only the host, port, user, password, database and
// sslmode are carried; a test DSN that needs certificate files is not supported.
func libpqEnv(t *testing.T, dsn string) []string {
	t.Helper()
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PG") {
			env = append(env, kv)
		}
	}
	env = append(env, "PGHOST="+cfg.Host, "PGPORT="+strconv.Itoa(int(cfg.Port)), "PGUSER="+cfg.User,
		"PGDATABASE="+cfg.Database, "PGCONNECT_TIMEOUT=10")
	if cfg.Password != "" {
		env = append(env, "PGPASSWORD="+cfg.Password)
	}
	mode := ""
	if u, err := url.Parse(dsn); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		mode = u.Query().Get("sslmode")
	} else if m := regexp.MustCompile(`(?:^|\s)sslmode=(\S+)`).FindStringSubmatch(dsn); m != nil {
		mode = m[1]
	}
	if mode != "" {
		env = append(env, "PGSSLMODE="+mode)
	}
	return env
}

// runTool runs a client tool against dsn, feeding it stdin, and returns stdout.
// Its standard error is reported on failure; it never holds the password.
func runTool(ctx context.Context, t *testing.T, dsn string, stdin []byte, path string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = libpqEnv(t, dsn)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s: %v\n%s", filepath.Base(path), strings.Join(args, " "), err, stderr.String())
	}
	return stdout.Bytes()
}

// schemaDump is the schema with owners and grants, minus the per-run
// \restrict keys newer pg_dump releases write.
func schemaDump(ctx context.Context, t *testing.T, tools pgTools, dsn string) string {
	t.Helper()
	out := runTool(ctx, t, dsn, nil, tools.dump, "--schema-only", "--no-password")
	var keep []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, `\restrict `) || strings.HasPrefix(line, `\unrestrict `) {
			continue
		}
		keep = append(keep, line)
	}
	return strings.Join(keep, "\n")
}

// tableDigests returns, for every table in public, its row count and an md5 of
// its rows in a stable order, and every sequence's position.
func tableDigests(ctx context.Context, t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT c.relname, c.relkind FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'S') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	type rel struct {
		name string
		kind byte
	}
	rels, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rel, error) {
		var x rel
		var kind string
		if err := r.Scan(&x.name, &kind); err != nil {
			return x, err
		}
		x.kind = kind[0]
		return x, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range rels {
		name := pgx.Identifier{"public", r.name}.Sanitize()
		var digest string
		q := `SELECT count(*)::text || ' ' || md5(coalesce(string_agg(t::text, E'\n' ORDER BY t::text), '')) FROM ` + name + ` t`
		if r.kind == 'S' {
			q = `SELECT last_value::text || ' ' || is_called::text FROM ` + name
		}
		if err := pool.QueryRow(ctx, q).Scan(&digest); err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		out[r.name] = digest
	}
	return out
}

const (
	restoreMember   = "6f1b1f4e-0d3a-4b8e-9c55-1a2b3c4d5e01"
	restoreBinding  = "6f1b1f4e-0d3a-4b8e-9c55-1a2b3c4d5e02"
	restoreClosed   = "6f1b1f4e-0d3a-4b8e-9c55-1a2b3c4d5e03"
	restoreOldAudit = "6f1b1f4e-0d3a-4b8e-9c55-1a2b3c4d5e04"
)

// seedRestoreRows writes rows that a restore has to order correctly: a member
// whose canonical identity points at a binding that points back at the member,
// a closed member whose personal fields retention has not cleared yet, and
// append-only audit rows, one of them old enough to purge.
func seedRestoreRows(ctx context.Context, t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for _, stmt := range []string{
		`INSERT INTO members (id, email, display_name, status) VALUES ('` + restoreMember + `', 'member@example.com', 'Example Member', 'active')`,
		`INSERT INTO identity_bindings (id, member_id, issuer, client_scope, subject, stable_claim_ref, binding_method, verified_at)
			VALUES ('` + restoreBinding + `', '` + restoreMember + `', 'https://idp.example.com', 'portal', 'subject-1', 'claim-1', 'oidc', now())`,
		`UPDATE members SET canonical_identity_ref = '` + restoreBinding + `', resource_version = resource_version + 1 WHERE id = '` + restoreMember + `'`,
		`INSERT INTO members (id, email, display_name, status, closed_at) VALUES ('` + restoreClosed + `', 'closed@example.com', 'Closed Member', 'closed', '2001-01-01T00:00:00Z')`,
		`INSERT INTO audit_events (actor, actor_type, action, resource, result) VALUES ('operator', 'admin', 'member.update', 'members/` + restoreMember + `', 'success')`,
		`INSERT INTO audit_events (id, actor, actor_type, action, resource, result, occurred_at)
			VALUES ('` + restoreOldAudit + `', 'operator', 'admin', 'member.close', 'members/` + restoreClosed + `', 'success', '2001-01-01T00:00:00Z')`,
	} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("seed: %v\n%s", err, stmt)
		}
	}
}

// TestLogicalRestore_FullDumpRestoresAsSchemaOwner checks the logical restore
// path, step 2.1 of Phase 2 in the restore checklist, with the production roles. The source is set up as
// deploy.md §3.2 and §3.3 set up production and holds seeded rows. A custom-format
// pg_dump runs as the fvpn_backup stand-in, which reads through pg_read_all_data
// only. pg_restore --single-transaction runs as the non-superuser fvpn_migrator
// stand-in into a new database the cluster administrator prepared the same way.
// The restored schema, with owners and grants, must equal the source's, as must
// every table's rows and every sequence; migrations must report nothing pending;
// runtime.sql must reapply as the owner; and the guards, retention purge and
// runtime grants must behave as on the source.
func TestLogicalRestore_FullDumpRestoresAsSchemaOwner(t *testing.T) {
	o := newOwnerDB(t)
	tools := findPGTools(t, o.pool)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := db.Migrate(ctx, o.owner); err != nil {
		t.Fatalf("migrate source as the schema owner: %v", err)
	}
	if err := ApplySQL(ctx, o.owner, o.script(RuntimeSQL)); err != nil {
		t.Fatalf("runtime.sql on the source: %v", err)
	}
	seedRestoreRows(ctx, t, o.pool)

	dump := runTool(ctx, t, o.dsn, nil, tools.dump, "--format=custom", "--no-password", "--role="+o.role("fvpn_backup"))
	if len(dump) < 1024 || !bytes.HasPrefix(dump, []byte("PGDMP")) {
		t.Fatalf("pg_dump wrote %d bytes, not a custom-format archive", len(dump))
	}

	target, targetDSN := dbtest.NewUnmigratedWithDSN(t)
	o.prepare(t, target)
	targetOwner := o.ownerPool(t, targetDSN)
	var targetName string
	if err := target.QueryRow(ctx, "SELECT current_database()").Scan(&targetName); err != nil {
		t.Fatal(err)
	}
	runTool(ctx, t, targetDSN, dump, tools.restore, "--single-transaction", "--exit-on-error", "--no-password",
		"--role="+o.migrator(), "--dbname="+targetName)

	if got, want := schemaDump(ctx, t, tools, targetDSN), schemaDump(ctx, t, tools, o.dsn); got != want {
		gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
		for i := 0; i < len(gl) || i < len(wl); i++ {
			var g, w string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Fatalf("restored schema differs from the source at line %d:\n got %q\nwant %q", i+1, g, w)
			}
		}
	}
	src, dst := tableDigests(ctx, t, o.pool), tableDigests(ctx, t, target)
	if len(src) < 80 {
		t.Fatalf("source has %d tables and sequences, want the migrated schema", len(src))
	}
	for name, want := range src {
		if got := dst[name]; got != want {
			t.Errorf("%s: restored %q, source %q", name, got, want)
		}
	}
	for _, table := range []string{"members", "identity_bindings", "audit_events", "goose_db_version"} {
		if strings.HasPrefix(src[table], "0 ") {
			t.Errorf("%s is empty on the source, so its comparison proves nothing", table)
		}
	}

	// fvpn-migrate status and up after a restore (Phase 2 step 2.2 in the checklist).
	status, err := db.MigrationStatus(ctx, targetOwner)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range status {
		if s.State != goose.StateApplied {
			t.Errorf("migration %05d is %s on the restored database", s.Source.Version, s.State)
		}
	}
	if err := db.Migrate(ctx, targetOwner); err != nil {
		t.Fatalf("fvpn-migrate up on the restored database: %v", err)
	}

	// The grants came back with the schema, and reapplying runtime.sql as the
	// owner leaves them as they were.
	srcGrants := o.runtimePrivileges(t, o.migrator())
	restored := grantDB{pool: target, suffix: o.suffix}
	if got := restored.runtimePrivileges(t, o.migrator()); !slices.Equal(got, srcGrants) {
		t.Fatalf("restored privileges differ: %d entries, source %d", len(got), len(srcGrants))
	}
	if err := ApplySQL(ctx, targetOwner, o.script(RuntimeSQL)); err != nil {
		t.Fatalf("runtime.sql on the restored database (SQLSTATE %s): %v", sqlState(err), err)
	}
	if got := restored.runtimePrivileges(t, o.migrator()); !slices.Equal(got, srcGrants) {
		t.Fatalf("reapplied privileges differ: %d entries, source %d", len(got), len(srcGrants))
	}

	// The append-only guard is back: even the owner cannot change an audit row.
	if _, err := targetOwner.Exec(ctx, `UPDATE audit_events SET result = result`); sqlState(err) != "23514" {
		t.Errorf("UPDATE audit_events on the restored database: got %v, want the append-only guard (23514)", err)
	}
	// Runtime roles reach what runtime.sql grants and nothing more.
	asRole := func(role, sql string, dst ...any) error {
		tx, err := target.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{o.role(role)}.Sanitize()); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, sql).Scan(dst...); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	var members int
	if err := asRole("fvpn_control", `SELECT count(*) FROM members`, &members); err != nil || members != 2 {
		t.Errorf("fvpn_control reading members on the restored database: %d, %v; want 2", members, err)
	}
	if err := asRole("fvpn_retention", `SELECT count(*) FROM members`, &members); sqlState(err) != "42501" {
		t.Errorf("fvpn_retention reading members on the restored database: %v; want permission denied (42501)", err)
	}
	// purge_retained, SECURITY DEFINER and now owned by the restoring migrator,
	// still deletes old audit rows and clears closed members' personal fields.
	var purged int64
	if err := asRole("fvpn_retention", `SELECT purge_retained('audit_events', '2002-01-01T00:00:00Z', 'TEST ONLY restored purge')`, &purged); err != nil {
		t.Fatalf("purge_retained audit_events on the restored database: %v", err)
	}
	var left bool
	if err := target.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_events WHERE id = $1)`, restoreOldAudit).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if purged < 1 || left {
		t.Errorf("purge_retained on the restored database removed %d audit rows, old row still there: %v", purged, left)
	}
	if err := asRole("fvpn_retention", `SELECT purge_retained('closed_members', '2002-01-01T00:00:00Z', 'TEST ONLY restored purge')`, &purged); err != nil {
		t.Fatalf("purge_retained closed_members on the restored database: %v", err)
	}
	var email *string
	var cleared *time.Time
	if err := target.QueryRow(ctx, `SELECT email, personal_data_cleared_at FROM members WHERE id = $1`, restoreClosed).Scan(&email, &cleared); err != nil {
		t.Fatal(err)
	}
	if email != nil || cleared == nil {
		t.Errorf("closed member after purge on the restored database: email set %v, cleared %v", email != nil, cleared)
	}
}

// restoreArchive runs pg_restore --single-transaction as the migrator stand-in
// into the database at dsn and returns its combined output and error, so a test
// can expect it to fail.
func restoreArchive(ctx context.Context, t *testing.T, o ownerDB, tools pgTools, dsn string, dump []byte) ([]byte, error) {
	t.Helper()
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	cmd := exec.CommandContext(ctx, tools.restore, "--single-transaction", "--exit-on-error", "--no-password",
		"--role="+o.migrator(), "--dbname="+cfg.Database)
	cmd.Env = libpqEnv(t, dsn)
	cmd.Stdin = bytes.NewReader(dump)
	return cmd.CombinedOutput()
}

// publicRelations lists the relations in the public schema, sorted.
func publicRelations(ctx context.Context, t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// TestLogicalRestore_NeedsPreparedDatabase shows why the target must be prepared
// as deploy.md §3.2 prepares production: without ownership of the public schema, the
// schema owner's restore stops at the archive's first statement, which hands the
// schema to the migrator, before it creates anything.
func TestLogicalRestore_NeedsPreparedDatabase(t *testing.T) {
	o := newOwnerDB(t)
	tools := findPGTools(t, o.pool)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := db.Migrate(ctx, o.owner); err != nil {
		t.Fatal(err)
	}
	dump := runTool(ctx, t, o.dsn, nil, tools.dump, "--format=custom", "--no-password", "--role="+o.role("fvpn_backup"))
	target, targetDSN := dbtest.NewUnmigratedWithDSN(t)
	out, err := restoreArchive(ctx, t, o, tools, targetDSN, dump)
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("pg_restore into an unprepared database: %v, want a failed restore\n%s", err, out)
	}
	if !strings.Contains(string(out), "must be owner of schema public") {
		t.Errorf("pg_restore into an unprepared database failed without the schema owner error:\n%.600s", out)
	}
	if rels := publicRelations(ctx, t, target); len(rels) != 0 {
		t.Errorf("the failed restore left relations behind: %v", rels)
	}
}

// TestLogicalRestore_FailureRollsBack checks that a single-transaction restore
// that fails late leaves the target as it was. The target is prepared, but the
// migrator has already created an index named like one in the archive. pg_dump
// writes indexes after the data, so the restore creates every table and loads
// every row before it fails on that name, and all of it must roll back.
func TestLogicalRestore_FailureRollsBack(t *testing.T) {
	o := newOwnerDB(t)
	tools := findPGTools(t, o.pool)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := db.Migrate(ctx, o.owner); err != nil {
		t.Fatal(err)
	}
	seedRestoreRows(ctx, t, o.pool)
	dump := runTool(ctx, t, o.dsn, nil, tools.dump, "--format=custom", "--no-password", "--role="+o.role("fvpn_backup"))

	target, targetDSN := dbtest.NewUnmigratedWithDSN(t)
	o.prepare(t, target)
	targetOwner := o.ownerPool(t, targetDSN)
	if _, err := targetOwner.Exec(ctx, `CREATE TABLE zz_restore_conflict (status text);
		CREATE INDEX members_status_idx ON zz_restore_conflict (status)`); err != nil {
		t.Fatal(err)
	}
	before := publicRelations(ctx, t, target)

	out, err := restoreArchive(ctx, t, o, tools, targetDSN, dump)
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("pg_restore over a conflicting index: %v, want a failed restore\n%s", err, out)
	}
	if !strings.Contains(string(out), `"members_status_idx" already exists`) {
		t.Errorf("pg_restore failed for another reason than the conflicting index:\n%.600s", out)
	}
	if after := publicRelations(ctx, t, target); !slices.Equal(after, before) {
		t.Errorf("the failed restore changed the target's relations: %v, want %v", after, before)
	}
}
