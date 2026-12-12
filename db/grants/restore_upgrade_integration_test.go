//go:build integration

package grants

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/db/migrations"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// olderSchemaVersion is the migration an earlier release's database stands at
// in TestLogicalRestore_OlderDumpUpgradesAfterRestore. The migrations after it
// add a seeded singleton table (00197) and a constraint, trigger and function
// body that apply to existing member rows (00198), so the upgrade has to work
// on restored data rather than on an empty schema.
const olderSchemaVersion = 196

// seededSingletons are the tables whose rows the migrations themselves insert.
// A data-only restore into a migrated schema collides with each of them.
var seededSingletons = []string{
	"fleet_config", "retention_config", "usage_ledger_epochs", "usage_ledger_state",
	"usage_projection_generations", "worker_hold",
}

// migrateUpTo applies the embedded migrations up to and including version, as
// fvpn-migrate up would have on a release that stopped there.
func migrateUpTo(ctx context.Context, t *testing.T, pool *pgxpool.Pool, version int64) {
	t.Helper()
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, version); err != nil {
		t.Fatalf("migrate up to %05d: %v", version, err)
	}
}

// appliedVersions lists the migration versions goose_db_version records as
// applied, in order.
func appliedVersions(ctx context.Context, t *testing.T, pool *pgxpool.Pool) []int64 {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT version_id FROM goose_db_version WHERE is_applied AND version_id > 0 ORDER BY version_id`)
	if err != nil {
		t.Fatal(err)
	}
	v, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// TestLogicalRestore_OlderDumpUpgradesAfterRestore checks how a dump taken by an
// earlier release goes into a newer one: the full restore of the restore
// checklist, then fvpn-migrate up and fvpn-migrate grants. The source stands at
// olderSchemaVersion with the seeded rows when pg_dump runs as the fvpn_backup
// stand-in. After pg_restore as the fvpn_migrator stand-in, the later migrations
// must be pending and must then apply as that owner. The source is then upgraded
// in place the same way, and the two must match: the schema with owners and
// grants, the applied migrations, and every table's rows, with the worker hold
// row compared apart from the time 00197 seeded it. The later migrations'
// objects must work on the restored rows.
func TestLogicalRestore_OlderDumpUpgradesAfterRestore(t *testing.T) {
	o := newOwnerDB(t)
	tools := findPGTools(t, o.pool)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	migrateUpTo(ctx, t, o.owner, olderSchemaVersion)
	seedRestoreRows(ctx, t, o.pool)

	dump := runTool(ctx, t, o.dsn, nil, tools.dump, "--format=custom", "--no-password", "--role="+o.role("fvpn_backup"))
	target, targetDSN := dbtest.NewUnmigratedWithDSN(t)
	o.prepare(t, target)
	targetOwner := o.ownerPool(t, targetDSN)
	if out, err := restoreArchive(ctx, t, o, tools, targetDSN, dump); err != nil {
		t.Fatalf("pg_restore of the older dump: %v\n%s", err, out)
	}

	status, err := db.MigrationStatus(ctx, targetOwner)
	if err != nil {
		t.Fatal(err)
	}
	var pending int
	for _, s := range status {
		want := goose.StateApplied
		if s.Source.Version > olderSchemaVersion {
			want, pending = goose.StatePending, pending+1
		}
		if s.State != want {
			t.Errorf("migration %05d is %s on the restored older database, want %s", s.Source.Version, s.State, want)
		}
	}
	if pending == 0 {
		t.Fatalf("no migration after %05d is embedded, so the upgrade proves nothing", olderSchemaVersion)
	}
	if err := db.Migrate(ctx, targetOwner); err != nil {
		t.Fatalf("fvpn-migrate up on the restored older database (SQLSTATE %s): %v", sqlState(err), err)
	}
	if err := ApplySQL(ctx, targetOwner, o.script(RuntimeSQL)); err != nil {
		t.Fatalf("runtime.sql on the upgraded restore (SQLSTATE %s): %v", sqlState(err), err)
	}

	if err := db.Migrate(ctx, o.owner); err != nil {
		t.Fatalf("upgrading the source in place: %v", err)
	}
	if err := ApplySQL(ctx, o.owner, o.script(RuntimeSQL)); err != nil {
		t.Fatalf("runtime.sql on the upgraded source: %v", err)
	}
	if got, want := schemaDump(ctx, t, tools, targetDSN), schemaDump(ctx, t, tools, o.dsn); got != want {
		gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
		for i := range max(len(gl), len(wl)) {
			var g, w string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Fatalf("the upgraded restore's schema differs from the source upgraded in place at line %d:\n got %q\nwant %q", i+1, g, w)
			}
		}
	}
	if got, want := appliedVersions(ctx, t, target), appliedVersions(ctx, t, o.pool); !slices.Equal(got, want) {
		t.Errorf("applied migrations: restore %v, source %v", got, want)
	}
	src, dst := tableDigests(ctx, t, o.pool), tableDigests(ctx, t, target)
	for name, want := range src {
		// The migration log records when each migration ran, and 00197 seeds
		// worker_hold with updated_at set to that time; worker_hold is checked
		// below instead.
		if name == "goose_db_version" || name == "goose_db_version_id_seq" || name == "worker_hold" {
			continue
		}
		if got := dst[name]; got != want {
			t.Errorf("%s: upgraded restore %q, source upgraded in place %q", name, got, want)
		}
	}
	if len(dst) != len(src) {
		t.Errorf("the upgraded restore has %d tables and sequences, the source %d", len(dst), len(src))
	}

	// 00197's singleton was seeded by the upgrade, not the dump. Apart from
	// updated_at it must match the source's, which starts released.
	const holdRow = `SELECT count(*)::text || ' ' || string_agg(concat_ws(' ', id, held, reason, changed_by), '') FROM worker_hold`
	var gotHold, wantHold string
	if err := target.QueryRow(ctx, holdRow).Scan(&gotHold); err != nil {
		t.Fatal(err)
	}
	if err := o.pool.QueryRow(ctx, holdRow).Scan(&wantHold); err != nil {
		t.Fatal(err)
	}
	if gotHold != wantHold || !strings.HasPrefix(wantHold, "1 ") || !strings.Contains(wantHold, " f  migration") {
		t.Errorf("worker_hold after the upgrade: %q, source %q; want the one released seeded row", gotHold, wantHold)
	}
	// 00198's purge target clears the closed member the older dump carried, and
	// its constraint then holds on the restored row.
	tx, err := target.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{o.role("fvpn_retention")}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	var cleared int64
	if err := tx.QueryRow(ctx, `SELECT purge_retained('closed_members', '2002-01-01T00:00:00Z', 'TEST ONLY upgraded restore purge')`).Scan(&cleared); err != nil {
		t.Fatalf("purge_retained closed_members on the upgraded restore: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var email *string
	var clearedAt *time.Time
	if err := target.QueryRow(ctx, `SELECT email, personal_data_cleared_at FROM members WHERE id = $1`, restoreClosed).Scan(&email, &clearedAt); err != nil {
		t.Fatal(err)
	}
	if cleared != 1 || email != nil || clearedAt == nil {
		t.Errorf("closed member after purge on the upgraded restore: cleared %d, email set %v, mark %v", cleared, email != nil, clearedAt)
	}
	_, err = targetOwner.Exec(ctx, `UPDATE members SET email = 'back@example.com', resource_version = resource_version + 1 WHERE id = $1`, restoreClosed)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "members_personal_data_cleared" {
		t.Errorf("putting an email back on the cleared restored member: %v, want members_personal_data_cleared (23514)", err)
	}
}

// restoreDataOnly runs pg_restore --data-only --single-transaction as the
// migrator stand-in with fvpn.restore on for the session, restoring only the
// archive entries in list, and returns its combined output and error.
func restoreDataOnly(ctx context.Context, t *testing.T, o ownerDB, tools pgTools, dsn string, dump []byte, list string) ([]byte, error) {
	t.Helper()
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	path := filepath.Join(t.TempDir(), "restore.list")
	if err := os.WriteFile(path, []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, tools.restore, "--data-only", "--single-transaction", "--exit-on-error", "--no-password",
		"--use-list="+path, "--role="+o.migrator(), "--dbname="+cfg.Database)
	cmd.Env = append(libpqEnv(t, dsn), "PGOPTIONS=-c fvpn.restore=on")
	cmd.Stdin = bytes.NewReader(dump)
	return cmd.CombinedOutput()
}

// tocDataLine returns the archive's TABLE DATA entry for table, or "".
func tocDataLine(toc []byte, table string) string {
	for _, line := range strings.Split(string(toc), "\n") {
		f := strings.Fields(line)
		if len(f) >= 7 && f[3] == "TABLE" && f[4] == "DATA" && f[5] == "public" && f[6] == table {
			return line
		}
	}
	return ""
}

// dataListWithout returns the archive's table of contents with the TABLE DATA
// entries of the named tables left out.
func dataListWithout(toc []byte, tables ...string) string {
	var keep []string
	for _, line := range strings.Split(string(toc), "\n") {
		f := strings.Fields(line)
		if len(f) >= 7 && f[3] == "TABLE" && f[4] == "DATA" && f[5] == "public" && slices.Contains(tables, f[6]) {
			continue
		}
		keep = append(keep, line)
	}
	return strings.Join(keep, "\n")
}

// TestLogicalRestore_DataOnlyIntoMigratedSchemaStops shows why the database
// README does not offer a data-only restore into a migrated schema. The restore
// runs as the schema owner with fvpn.restore set for the session, as the README's
// earlier procedure set it; neither failure below reaches a guard that reads it.
// The migrations seed rows of their own, so loading the archive's copy of each
// seeded table on its own stops on a duplicate key. With those tables left out,
// the load still stops on a foreign key between members and identity bindings,
// which reference each other through keys checked at once: in the archive's
// order the binding comes first and stops on its member key, and with members
// moved ahead the member stops on its canonical identity key, so no order loads
// both. Each failed load rolls back.
func TestLogicalRestore_DataOnlyIntoMigratedSchemaStops(t *testing.T) {
	o := newOwnerDB(t)
	tools := findPGTools(t, o.pool)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := db.Migrate(ctx, o.owner); err != nil {
		t.Fatal(err)
	}
	seedRestoreRows(ctx, t, o.pool)
	dump := runTool(ctx, t, o.dsn, nil, tools.dump, "--format=custom", "--no-password", "--role="+o.role("fvpn_backup"))
	toc := runTool(ctx, t, o.dsn, dump, tools.restore, "--list")

	target, targetDSN := dbtest.NewUnmigratedWithDSN(t)
	o.prepare(t, target)
	targetOwner := o.ownerPool(t, targetDSN)
	if err := db.Migrate(ctx, targetOwner); err != nil {
		t.Fatal(err)
	}
	var seeded []string
	for name, digest := range tableDigests(ctx, t, target) {
		if !strings.HasPrefix(digest, "0 ") && !strings.HasSuffix(name, "_seq") && name != "goose_db_version" {
			seeded = append(seeded, name)
		}
	}
	slices.Sort(seeded)
	if !slices.Equal(seeded, seededSingletons) {
		t.Fatalf("a migrated database holds rows in %v, want %v", seeded, seededSingletons)
	}
	before := tableDigests(ctx, t, target)
	// fails runs one data-only restore of list, which must fail with want in its
	// output and leave every table as it was.
	fails := func(step, list, want string) {
		t.Helper()
		out, err := restoreDataOnly(ctx, t, o, tools, targetDSN, dump, list)
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("%s: %v, want a failed restore\n%s", step, err, out)
		}
		if !strings.Contains(string(out), want) {
			t.Errorf("%s failed without %q:\n%.800s", step, want, out)
		}
		after := tableDigests(ctx, t, target)
		for name, digest := range before {
			if after[name] != digest {
				t.Errorf("%s: %s changed from %q to %q", step, name, digest, after[name])
			}
		}
	}

	for _, table := range seededSingletons {
		line := tocDataLine(toc, table)
		if line == "" {
			t.Fatalf("the archive has no data entry for %s", table)
		}
		fails("data-only restore of "+table, line+"\n", "duplicate key value violates unique constraint")
	}

	rest := dataListWithout(toc, append([]string{"goose_db_version"}, seededSingletons...)...)
	members, bindings := tocDataLine(toc, "members"), tocDataLine(toc, "identity_bindings")
	if members == "" || bindings == "" || strings.Index(rest, bindings) > strings.Index(rest, members) {
		t.Fatalf("the archive does not list identity_bindings data ahead of members data:\n%s", rest)
	}
	fails("data-only restore in the archive's order", rest, `violates foreign key constraint "identity_bindings_member_id_fkey"`)
	reordered := strings.Replace(dataListWithout([]byte(rest), "members"), bindings, members+"\n"+bindings, 1)
	fails("data-only restore with members first", reordered, `violates foreign key constraint "members_canonical_identity_fk"`)
}
