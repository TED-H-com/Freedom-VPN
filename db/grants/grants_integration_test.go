//go:build integration

package grants

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var roleName = regexp.MustCompile(`\bfvpn_(control|worker|recovery|retention|backup)\b`)

// noRuntimeAccess lists the tables no runtime role touches: migration bookkeeping,
// an unused legacy table, and retention_config, which only purge_retained reads as
// its owner.
var noRuntimeAccess = []string{"assignments", "goose_db_version", "retention_config"}

type grantDB struct {
	pool   *pgxpool.Pool
	suffix string
}

// role maps a role name in runtime.sql to this test's cluster-unique stand-in.
func (g grantDB) role(name string) string { return name + "_" + g.suffix }

func (g grantDB) script(sql string) string { return roleName.ReplaceAllString(sql, "${0}_"+g.suffix) }

// newGrantDB migrates an isolated database, creates NOLOGIN stand-ins for the
// runtime roles and fvpn_backup with a random suffix, grants the backup stand-in
// pg_read_all_data as deploy.md §3.2 does, and applies runtime.sql to them as the
// test superuser. owner_integration_test.go applies it as a schema owner instead. Roles are cluster-wide,
// so cleanup drops them before dbtest drops the database.
func newGrantDB(t *testing.T) grantDB {
	t.Helper()
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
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
	g := grantDB{pool: pool, suffix: hex.EncodeToString(b)}
	names := []string{}
	for _, r := range append(slices.Clone(Roles), "fvpn_backup") {
		names = append(names, pgx.Identifier{g.role(r)}.Sanitize())
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		list := strings.Join(names, ", ")
		if _, err := pool.Exec(ctx, "DROP OWNED BY "+list); err != nil {
			t.Errorf("drop owned by test roles: %v", err)
		}
		if _, err := pool.Exec(ctx, "DROP ROLE IF EXISTS "+list); err != nil {
			t.Errorf("drop test roles: %v", err)
		}
	})
	for _, n := range names {
		if _, err := pool.Exec(ctx, "CREATE ROLE "+n+" NOLOGIN"); err != nil {
			t.Fatalf("create role: %v", err)
		}
	}
	// The cluster administrator grants this with the roles (deploy.md §3.2).
	if _, err := pool.Exec(ctx, "GRANT pg_read_all_data TO "+pgx.Identifier{g.role("fvpn_backup")}.Sanitize()); err != nil {
		t.Fatalf("grant pg_read_all_data: %v", err)
	}
	if err := ApplySQL(ctx, pool, g.script(RuntimeSQL)); err != nil {
		t.Fatalf("apply runtime.sql: %v", err)
	}
	return g
}

// planAs plans sql under role without executing it. EXPLAIN runs the executor's
// permission checks, including column and row-lock privileges; LOCK TABLE cannot be
// explained, so it runs inside the rolled-back transaction instead.
func (g grantDB) planAs(ctx context.Context, role, sql string) error {
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{g.role(role)}.Sanitize(), pgx.QueryExecModeSimpleProtocol); err != nil {
		return err
	}
	sql = strings.TrimSuffix(strings.TrimSpace(sql), ";")
	if !strings.HasPrefix(strings.ToUpper(sql), "LOCK ") {
		sql = "EXPLAIN (GENERIC_PLAN) " + sql
	}
	_, err = tx.Exec(ctx, sql, pgx.QueryExecModeSimpleProtocol)
	return err
}

func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func TestGrants_EveryStatementPlansUnderItsRole(t *testing.T) {
	g := newGrantDB(t)
	stmts, err := Statements()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	planned := map[string]int{}
	for _, s := range stmts {
		if !s.Plan {
			continue
		}
		for _, role := range s.Roles {
			if err := g.planAs(ctx, role, s.SQL); err != nil {
				t.Errorf("%s cannot run a %s statement (SQLSTATE %s): %v\n\t%.300s", role, s.Source, sqlState(err), err, s.SQL)
				continue
			}
			planned[role]++
		}
	}
	for _, role := range Roles {
		if planned[role] == 0 {
			t.Errorf("no statement planned under %s", role)
		}
	}
	t.Logf("planned statements per role: %v", planned)

	// The stand-ins really are restricted: statements outside a role's grants fail.
	for _, c := range []struct{ role, sql string }{
		{"fvpn_retention", "SELECT id FROM audit_events"},
		{"fvpn_worker", "UPDATE usage_checkpoints SET ledger_epoch = ledger_epoch"},
		{"fvpn_control", "UPDATE usage_ledger_state SET current_epoch = current_epoch"},
		{"fvpn_control", "DELETE FROM audit_events"},
		{"fvpn_worker", "UPDATE worker_hold SET reason = reason"},
		{"fvpn_recovery", "SELECT 1 FROM members FOR UPDATE"},
	} {
		if err := g.planAs(ctx, c.role, c.sql); sqlState(err) != "42501" {
			t.Errorf("%s ran %q: got %v, want permission denied (42501)", c.role, c.sql, err)
		}
	}
}

func TestGrants_RoleContract(t *testing.T) {
	g := newGrantDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var tables []string
	rows, err := g.pool.Query(ctx, `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) < 80 {
		t.Fatalf("found %d tables, want the migrated schema", len(tables))
	}
	check := func(query string, args ...any) bool {
		t.Helper()
		var ok bool
		if err := g.pool.QueryRow(ctx, query, args...).Scan(&ok); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return ok
	}
	tablePriv := func(role, table, priv string) bool {
		return check(`SELECT has_table_privilege($1, $2::regclass, $3)`, g.role(role), table, priv)
	}
	anyColumn := func(role, table, priv string) bool {
		return check(`SELECT has_any_column_privilege($1, $2::regclass, $3)`, g.role(role), table, priv)
	}
	column := func(role, table, col, priv string) bool {
		return check(`SELECT has_column_privilege($1, $2::regclass, $3, $4)`, g.role(role), table, col, priv)
	}

	for _, table := range tables {
		reached := false
		for _, role := range Roles {
			for _, p := range []string{"TRUNCATE", "REFERENCES", "TRIGGER"} {
				if tablePriv(role, table, p) {
					t.Errorf("%s has %s on %s", role, p, table)
				}
			}
			if anyColumn(role, table, "SELECT") || anyColumn(role, table, "INSERT") || anyColumn(role, table, "UPDATE") || tablePriv(role, table, "DELETE") {
				reached = true
			}
		}
		if reached == slices.Contains(noRuntimeAccess, table) {
			t.Errorf("%s: runtime access %v, but noRuntimeAccess says %v; grant the new table in runtime.sql or list it as unused", table, reached, !reached)
		}
		if !tablePriv("fvpn_backup", table, "SELECT") {
			t.Errorf("fvpn_backup cannot read %s", table)
		}
		for _, p := range []string{"INSERT", "UPDATE", "DELETE", "TRUNCATE"} {
			if tablePriv("fvpn_backup", table, p) {
				t.Errorf("fvpn_backup has %s on %s", p, table)
			}
		}
		for _, p := range []string{"SELECT", "INSERT", "UPDATE"} {
			if anyColumn("fvpn_retention", table, p) {
				t.Errorf("fvpn_retention has %s on %s; it may only execute purge_retained", p, table)
			}
		}
	}
	for _, role := range append(slices.Clone(Roles), "fvpn_backup") {
		if check(`SELECT has_schema_privilege($1, 'public', 'CREATE')`, g.role(role)) {
			t.Errorf("%s can create objects in schema public", role)
		}
		if check(`SELECT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'public' AND c.relowner = $1::regrole)`, g.role(role)) {
			t.Errorf("%s owns a relation", role)
		}
	}
	purge := `SELECT has_function_privilege($1, 'purge_retained(text, timestamptz, text)', 'EXECUTE')`
	for _, role := range Roles {
		want := role == "fvpn_retention"
		if got := check(purge, g.role(role)); got != want {
			t.Errorf("%s EXECUTE on purge_retained = %v, want %v", role, got, want)
		}
	}

	// Append-only and historical rows are never changed or deleted directly.
	for _, table := range []string{"audit_events", "usage_events", "usage_samples"} {
		for _, role := range Roles {
			if anyColumn(role, table, "UPDATE") || tablePriv(role, table, "DELETE") {
				t.Errorf("%s may change append-only %s", role, table)
			}
		}
	}
	for _, table := range []string{"audit_events", "usage_events", "usage_samples", "usage_event_payloads", "usage_rollups",
		"usage_checkpoints", "usage_ledger_epochs", "usage_recovery_records", "projection_receipts", "entitlement_history",
		"billing_records", "fup_evaluations", "update_results"} {
		for _, role := range Roles {
			if tablePriv(role, table, "DELETE") {
				t.Errorf("%s may delete historical %s rows", role, table)
			}
		}
	}

	// A new usage epoch is a recovery action (docs/db/README.md).
	for _, role := range []string{"fvpn_control", "fvpn_worker"} {
		if column(role, "usage_checkpoints", "ledger_epoch", "UPDATE") {
			t.Errorf("%s may change usage_checkpoints.ledger_epoch", role)
		}
		for _, col := range []string{"current_epoch", "mode"} {
			if column(role, "usage_ledger_state", col, "UPDATE") {
				t.Errorf("%s may change usage_ledger_state.%s", role, col)
			}
		}
		for _, table := range []string{"usage_ledger_epochs", "usage_recovery_records"} {
			if tablePriv(role, table, "INSERT") {
				t.Errorf("%s may insert into %s", role, table)
			}
		}
	}
	if anyColumn("fvpn_worker", "usage_checkpoints", "UPDATE") || tablePriv("fvpn_worker", "usage_checkpoints", "INSERT") {
		t.Error("fvpn_worker may write usage_checkpoints")
	}
	for _, col := range []string{"highest_contiguous_seq", "max_seen_seq", "prefix_proof"} {
		if !column("fvpn_control", "usage_checkpoints", col, "UPDATE") {
			t.Errorf("fvpn_control cannot advance usage_checkpoints.%s during ingest", col)
		}
	}
	if !column("fvpn_recovery", "usage_checkpoints", "ledger_epoch", "UPDATE") || !column("fvpn_recovery", "usage_ledger_state", "current_epoch", "UPDATE") {
		t.Error("fvpn_recovery cannot rotate the usage epoch")
	}

	// Only the recovery operator sets or clears the worker hold; workers read it.
	if !tablePriv("fvpn_worker", "worker_hold", "SELECT") || anyColumn("fvpn_worker", "worker_hold", "UPDATE") || tablePriv("fvpn_worker", "worker_hold", "INSERT") {
		t.Error("fvpn_worker must only read worker_hold")
	}
	if anyColumn("fvpn_control", "worker_hold", "SELECT") || anyColumn("fvpn_control", "worker_hold", "UPDATE") {
		t.Error("fvpn_control must not reach worker_hold")
	}
	if !tablePriv("fvpn_recovery", "worker_hold", "UPDATE") {
		t.Error("fvpn_recovery cannot set the worker hold")
	}
}

// stagingGrants is the broad staging block in docs/handover/deploy.md §3.3.
const stagingGrants = `
GRANT USAGE ON SCHEMA public TO fvpn_control, fvpn_worker, fvpn_retention, fvpn_recovery, fvpn_backup;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO fvpn_control, fvpn_worker, fvpn_recovery;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO fvpn_control, fvpn_worker, fvpn_recovery;
GRANT EXECUTE ON FUNCTION purge_retained(text, timestamptz, text) TO fvpn_retention, fvpn_worker;
GRANT pg_read_all_data TO fvpn_backup;
`

// privileges lists every table, column, sequence and function ACL entry the test
// roles hold, plus their role memberships.
func (g grantDB) privileges(t *testing.T) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rows, err := g.pool.Query(ctx, `
		WITH roles AS (SELECT oid, rolname FROM pg_roles WHERE rolname LIKE '%\_' || $1)
		SELECT r.rolname || ' ' || a.privilege_type || ' ' || c.relname
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace, aclexplode(c.relacl) a JOIN roles r ON r.oid = a.grantee
		WHERE n.nspname = 'public'
		UNION ALL
		SELECT r.rolname || ' ' || a.privilege_type || ' ' || c.relname || '.' || att.attname
		FROM pg_attribute att JOIN pg_class c ON c.oid = att.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace,
			aclexplode(att.attacl) a JOIN roles r ON r.oid = a.grantee
		WHERE n.nspname = 'public'
		UNION ALL
		SELECT r.rolname || ' ' || a.privilege_type || ' ' || p.oid::regprocedure::text
		FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace, aclexplode(p.proacl) a JOIN roles r ON r.oid = a.grantee
		WHERE n.nspname = 'public'
		UNION ALL
		SELECT r.rolname || ' member of ' || b.rolname
		FROM pg_auth_members m JOIN roles r ON r.oid = m.member JOIN pg_roles b ON b.oid = m.roleid
		ORDER BY 1`, g.suffix)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestGrants_ReplaceStagingGrants shows that applying runtime.sql over the broad
// staging grants leaves exactly the runtime set, and that reapplying it after a later
// migration run changes nothing.
func TestGrants_ReplaceStagingGrants(t *testing.T) {
	g := newGrantDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	want := g.privileges(t)
	if len(want) < 100 {
		t.Fatalf("runtime grants produced %d entries", len(want))
	}
	if err := ApplySQL(ctx, g.pool, g.script(stagingGrants)); err != nil {
		t.Fatalf("apply staging grants: %v", err)
	}
	if got := g.privileges(t); slices.Equal(got, want) {
		t.Fatal("staging grants did not widen the privileges; the comparison would prove nothing")
	}
	for i := 0; i < 2; i++ {
		if err := ApplySQL(ctx, g.pool, g.script(RuntimeSQL)); err != nil {
			t.Fatalf("reapply runtime.sql: %v", err)
		}
		if got := g.privileges(t); !slices.Equal(got, want) {
			t.Fatalf("pass %d: privileges after reapplying runtime.sql differ from a fresh application:\n got %d entries\nwant %d entries", i+1, len(got), len(want))
		}
	}
}
