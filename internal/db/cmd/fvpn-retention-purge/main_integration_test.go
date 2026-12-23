//go:build integration

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/TED-H-com/Freedom-VPN/db/migrations"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
)

// migratedWithConfig returns a migrated isolated database and a control.json
// whose database_url_file holds its DSN.
func migratedWithConfig(t *testing.T, rawDays, rollupMonths, auditDays int) (*pgxpool.Pool, string) {
	t.Helper()
	pool, control, _ := migratedWithDSN(t, rawDays, rollupMonths, auditDays)
	return pool, control
}

// migratedWithDSN is migratedWithConfig that also returns the DSN.
func migratedWithDSN(t *testing.T, rawDays, rollupMonths, auditDays int) (*pgxpool.Pool, string, string) {
	t.Helper()
	pool, dsn := dbtest.NewUnmigratedWithDSN(t)
	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool, configFor(t, dsn, rawDays, rollupMonths, auditDays), dsn
}

// configFor writes a control.json whose database_url_file holds dsn.
func configFor(t *testing.T, dsn string, rawDays, rollupMonths, auditDays int) string {
	t.Helper()
	control := writeConfigs(t, rawDays, rollupMonths, auditDays)
	dir := filepath.Dir(control)
	if err := os.WriteFile(filepath.Join(dir, "database-control.url"), []byte(dsn+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return control
}

// holdRetentionConfig locks the retention_config row until the test ends, so
// purge_retained waits for it.
func holdRetentionConfig(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM retention_config FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
}

// openWith returns an opener for a pool with these statement and lock limits.
func openWith(t *testing.T, dsn string, statement, lock time.Duration) opener {
	t.Helper()
	pool, err := db.OpenWithReason(t.Context(), dsn, db.OpenOptions{MaxConns: 1, StatementTimeout: statement, LockTimeout: lock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return func(context.Context, config.Config) (purger, func(), error) { return poolPurger{pool}, func() {}, nil }
}

// runFailing runs the purge, expects every target to fail and returns the lines.
func runFailing(t *testing.T, ctx context.Context, control string, open opener) []result {
	t.Helper()
	var out bytes.Buffer
	err := run(ctx, []string{"-config", control}, &out, time.Now(), open)
	if !errors.Is(err, errFailed) || err.Error() != "all 4 targets failed; each line's error says why and what to do" {
		t.Fatalf("err = %v\n%s", err, out.String())
	}
	rs := decode(t, &out)
	if len(rs) != 4 {
		t.Fatalf("output %s", out.String())
	}
	for _, r := range rs {
		if r.DeletedRows != nil || r.ClearedMembers != nil {
			t.Fatalf("line %+v", r)
		}
	}
	return rs
}

// nothingPurged checks that the old audit row is still there and that no
// retention.purge row was written.
func nothingPurged(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if old, purges := countAudit(t, pool, "test.old"), countAudit(t, pool, "retention.purge"); old != 1 || purges != 0 {
		t.Fatalf("old audit rows %d, retention.purge rows %d", old, purges)
	}
}

// The pool the command opens sets the statement and lock limits that its
// messages name.
func TestOpenPoolSetsTheLimitsTheMessagesName(t *testing.T) {
	_, dsn := dbtest.NewUnmigratedWithDSN(t)
	p, closeFn, err := openPool(t.Context(), config.Config{DatabaseURLFile: dbURLFile(t, dsn)})
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	var statement, lock string
	if err := p.(poolPurger).pool.QueryRow(t.Context(), `SELECT current_setting('statement_timeout'), current_setting('lock_timeout')`).Scan(&statement, &lock); err != nil {
		t.Fatal(err)
	}
	if statement != "30min" || lock != "30s" {
		t.Fatalf("statement_timeout %s, lock_timeout %s", statement, lock)
	}
}

func dbURLFile(t *testing.T, dsn string) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "database.url")
	if err := os.WriteFile(f, []byte(dsn+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPurgeSaysItWaitedTooLongForALock(t *testing.T) {
	pool, control, dsn := migratedWithDSN(t, 90, 24, 365)
	insertAudit(t, pool, "test.old", time.Now().AddDate(0, 0, -400))
	holdRetentionConfig(t, pool)
	rs := runFailing(t, t.Context(), control, openWith(t, dsn, 30*time.Second, 200*time.Millisecond))
	for _, r := range rs {
		if !strings.HasPrefix(r.Error, "the database stopped purge_retained: ") || !strings.HasSuffix(r.Error, " (SQLSTATE 55P03), so nothing was purged for this target; it waited 30 seconds for a lock that another session holds; the next run tries again") {
			t.Fatalf("line %+v", r)
		}
	}
	nothingPurged(t, pool)
}

func TestPurgeSaysAStatementRanPastItsLimit(t *testing.T) {
	pool, control, dsn := migratedWithDSN(t, 90, 24, 365)
	insertAudit(t, pool, "test.old", time.Now().AddDate(0, 0, -400))
	holdRetentionConfig(t, pool)
	rs := runFailing(t, t.Context(), control, openWith(t, dsn, 300*time.Millisecond, 30*time.Second))
	for _, r := range rs {
		if r.Error != "the database stopped purge_retained: canceling statement due to statement timeout (SQLSTATE 57014), so nothing was purged for this target; fvpn-retention-purge stops a statement that runs longer than 30 minutes; the next run tries again" {
			t.Fatalf("line %+v", r)
		}
	}
	nothingPurged(t, pool)
}

func TestPurgeStoppedByTheRunLimitSaysSoForEveryTarget(t *testing.T) {
	pool, control, dsn := migratedWithDSN(t, 90, 24, 365)
	insertAudit(t, pool, "test.old", time.Now().AddDate(0, 0, -400))
	holdRetentionConfig(t, pool)
	open := openWith(t, dsn, 30*time.Second, 30*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	rs := runFailing(t, ctx, control, open)
	if rs[0].Error != "the run reached its limit of one hour before this target finished, so nothing was purged for it; the next run tries again" {
		t.Fatalf("first line %+v", rs[0])
	}
	for _, r := range rs[1:] {
		if r.Error != "the run reached its limit of one hour before this target started, so nothing was purged for it; the next run tries again" {
			t.Fatalf("line %+v", r)
		}
	}
	nothingPurged(t, pool)
}

func TestPurgeOnADatabaseWithoutTheSchema(t *testing.T) {
	_, dsn := dbtest.NewUnmigratedWithDSN(t)
	rs := runFailing(t, t.Context(), configFor(t, dsn, 90, 24, 365), openPool)
	for _, r := range rs {
		if r.Error != "the database stopped purge_retained: function purge_retained(text, timestamp with time zone, text) does not exist (SQLSTATE 42883), so nothing was purged for this target; this database has no purge_retained function; check that the database URL names the Freedom VPN database, then run fvpn-migrate up from this release" {
			t.Fatalf("line %+v", r)
		}
	}
}

func TestPurgeOnASchemaWithoutTheClosedMemberTarget(t *testing.T) {
	// 00198 adds the closed_members target. A database one migration behind
	// still purges the other three.
	pool, dsn := dbtest.NewUnmigratedWithDSN(t)
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 197); err != nil {
		t.Fatalf("UpTo(197): %v", err)
	}
	var out bytes.Buffer
	err = run(t.Context(), []string{"-config", configFor(t, dsn, 90, 24, 365)}, &out, time.Now(), openPool)
	if !errors.Is(err, errFailed) || err.Error() != "1 of 4 targets failed; the others ran, and each failed line's error says why and what to do" {
		t.Fatalf("err = %v\n%s", err, out.String())
	}
	rs := decode(t, &out)
	if len(rs) != 4 || rs[0].Error != "" || rs[1].Error != "" || rs[2].Error != "" || rs[3].ClearedMembers != nil ||
		rs[3].Error != "this database's purge_retained does not accept the closed_members target, so nothing was purged for it; its schema is older than this command, so run fvpn-migrate up from this release" {
		t.Fatalf("output %s", out.String())
	}
	if n := countAudit(t, pool, "retention.purge"); n != 3 {
		t.Fatalf("retention.purge rows = %d, want 3", n)
	}
}

func insertAudit(t *testing.T, pool *pgxpool.Pool, action string, at time.Time) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `INSERT INTO audit_events(actor,actor_type,action,resource,result,occurred_at) VALUES('00000000-0000-0000-0000-000000000000','system',$1,'fleet_config:00000000-0000-0000-0000-000000000001','succeeded',$2)`, action, at); err != nil {
		t.Fatal(err)
	}
}

func countAudit(t *testing.T, pool *pgxpool.Pool, action string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events WHERE action=$1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPurgeAgainstTheDatabaseFunction(t *testing.T) {
	pool, control := migratedWithConfig(t, 90, 24, 365)
	now := time.Now().UTC()
	insertAudit(t, pool, "test.old", now.AddDate(0, 0, -400))
	insertAudit(t, pool, "test.recent", now.AddDate(0, 0, -200))
	// One member closed long ago and one closed last week.
	if _, err := pool.Exec(t.Context(), `INSERT INTO members(email,display_name,status,closed_at) VALUES
  ('old@example.com','TEST ONLY Old','closed',$1),('recent@example.com','TEST ONLY Recent','closed',$2)`, now.AddDate(0, 0, -400), now.AddDate(0, 0, -7)); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run(t.Context(), []string{"-config", control}, &out, now, openPool); err != nil {
		t.Fatalf("run: %v\n%s", err, out.String())
	}
	rs := decode(t, &out)
	if len(rs) != 4 {
		t.Fatalf("output %s", out.String())
	}
	for _, r := range rs[:3] {
		if r.Error != "" || r.DeletedRows == nil || r.ClearedMembers != nil {
			t.Fatalf("line %+v", r)
		}
	}
	if r := rs[3]; r.Target != closedMembers || r.Error != "" || r.DeletedRows != nil || r.ClearedMembers == nil || *r.ClearedMembers != 1 {
		t.Fatalf("closed_members line %+v", r)
	}
	var cleared, kept int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE personal_data_cleared_at IS NOT NULL AND email IS NULL AND display_name=''),
  count(*) FILTER (WHERE personal_data_cleared_at IS NULL AND email='recent@example.com') FROM members`).Scan(&cleared, &kept); err != nil || cleared != 1 || kept != 1 {
		t.Fatalf("members cleared=%d kept=%d err=%v", cleared, kept, err)
	}
	if *rs[2].DeletedRows != 1 || countAudit(t, pool, "test.old") != 0 || countAudit(t, pool, "test.recent") != 1 {
		t.Fatalf("audit purge: deleted %d, old %d, recent %d", *rs[2].DeletedRows, countAudit(t, pool, "test.old"), countAudit(t, pool, "test.recent"))
	}

	// Each call records one retention.purge row naming its table, cutoff and reason.
	rows, err := pool.Query(t.Context(), `SELECT after_diff->>'table', after_diff->>'deleted_rows', after_diff->>'reason' FROM audit_events WHERE action='retention.purge' ORDER BY occurred_at, after_diff->>'table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var table, deleted, why string
		if err := rows.Scan(&table, &deleted, &why); err != nil {
			t.Fatal(err)
		}
		if why != reason {
			t.Fatalf("reason %q", why)
		}
		got = append(got, table+"="+deleted)
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	if !sameSet(got, []string{"usage_event_payloads=0", "usage_rollups=0", "audit_events=1", "closed_members=1"}) {
		t.Fatalf("retention.purge rows %v", got)
	}

	// A second run the same day deletes and clears nothing more and records
	// four more rows.
	out.Reset()
	if err := run(t.Context(), []string{"-config", control}, &out, now, openPool); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if n := countAudit(t, pool, "retention.purge"); n != 8 {
		t.Fatalf("retention.purge rows after two runs = %d", n)
	}
}

func TestPurgeReportsASettingShorterThanTheDatabaseFloor(t *testing.T) {
	// retention_config.raw_usage_days defaults to 35, so 30 days asks for too
	// new a cutoff. The other three targets still run.
	pool, control := migratedWithConfig(t, 30, 24, 365)
	var out bytes.Buffer
	err := run(t.Context(), []string{"-config", control}, &out, time.Now(), openPool)
	if !errors.Is(err, errFailed) {
		t.Fatalf("err = %v\n%s", err, out.String())
	}
	rs := decode(t, &out)
	if len(rs) != 4 || !strings.Contains(rs[0].Error, "raise raw_usage_retention_days") || rs[1].Error != "" || rs[2].Error != "" || rs[3].Error != "" {
		t.Fatalf("output %s", out.String())
	}
	if n := countAudit(t, pool, "retention.purge"); n != 3 {
		t.Fatalf("retention.purge rows = %d, want 3", n)
	}
}

func TestPurgeReportsAClosedMemberWindowShorterThanTheDatabaseFloor(t *testing.T) {
	// The operator raised the database's closed-member floor to 45 days while
	// usage.json still takes the 30-day default.
	pool, control := migratedWithConfig(t, 90, 24, 365)
	if _, err := pool.Exec(t.Context(), `UPDATE retention_config SET closed_member_days=45`); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := run(t.Context(), []string{"-config", control}, &out, time.Now(), openPool)
	if !errors.Is(err, errFailed) {
		t.Fatalf("err = %v\n%s", err, out.String())
	}
	rs := decode(t, &out)
	if len(rs) != 4 || rs[0].Error != "" || rs[1].Error != "" || rs[2].Error != "" ||
		!strings.Contains(rs[3].Error, "raise closed_member_retention_days") || !strings.Contains(rs[3].Error, "retention_config.closed_member_days") || rs[3].ClearedMembers != nil {
		t.Fatalf("output %s", out.String())
	}
	if n := countAudit(t, pool, "retention.purge"); n != 3 {
		t.Fatalf("retention.purge rows = %d, want 3", n)
	}
}

func TestPurgeAtTheDatabaseFloor(t *testing.T) {
	// 13 months, 180 days and the omitted closed-member window of 30 days equal
	// the retention_config defaults, so these
	// cutoffs sit at the database floor. They must not be newer than
	// PostgreSQL's own interval arithmetic on any day of the month.
	pool, control := migratedWithConfig(t, 90, 13, 180)
	var dbNow time.Time
	if err := pool.QueryRow(t.Context(), `SELECT clock_timestamp()`).Scan(&dbNow); err != nil {
		t.Fatal(err)
	}
	plan := planCutoffs(mustUsage(t, 90, 13, 180), dbNow)
	var ok bool
	if err := pool.QueryRow(t.Context(), `SELECT $1::timestamptz <= clock_timestamp()-make_interval(months=>13) AND $2::timestamptz <= clock_timestamp()-make_interval(days=>180)
  AND $3::timestamptz <= clock_timestamp()-make_interval(days=>30)`, plan[1].Cutoff, plan[2].Cutoff, plan[3].Cutoff).Scan(&ok); err != nil || !ok {
		t.Fatalf("cutoffs %s, %s and %s are newer than the database floor (%v)", plan[1].Cutoff, plan[2].Cutoff, plan[3].Cutoff, err)
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-config", control}, &out, dbNow, openPool); err != nil {
		t.Fatalf("run: %v\n%s", err, out.String())
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		if seen[s] == 0 {
			return false
		}
		seen[s]--
	}
	return true
}

func mustUsage(t *testing.T, rawDays, rollupMonths, auditDays int) config.UsageConfig {
	t.Helper()
	return config.UsageConfig{SigningConfigFile: "TEST ONLY unused", RawUsageRetentionDays: rawDays, RollupRetentionMonths: rollupMonths, AuditRetentionDays: auditDays, ProjectionBatchSize: 512}
}
