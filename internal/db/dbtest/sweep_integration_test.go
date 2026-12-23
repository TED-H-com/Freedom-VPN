//go:build integration

package dbtest

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSweep_DropsOnlyIdleOldIsolatedDatabases(t *testing.T) {
	pool := openAdmin(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// Anchor is two hours ahead of the wall clock. Fixtures encoded against it
	// are not older than one hour of wall time, so another process sweeping
	// with the real clock leaves them alone. This sweep judges age from anchor.
	anchor := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	oldName := mustDatabaseName(t, anchor.Add(-2*time.Hour))
	youngName := mustDatabaseName(t, anchor.Add(-30*time.Minute))
	busyName := mustDatabaseName(t, anchor.Add(-2*time.Hour))
	legacyIdle := "fvpn_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	legacyBusy := "fvpn_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	foreign := "fvpn_do_not_touch_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	allow := map[string]struct{}{}
	for _, name := range []string{oldName, youngName, busyName, legacyIdle, legacyBusy, foreign} {
		createDatabase(t, pool, name)
		allow[name] = struct{}{}
	}
	holdConnection(t, pool, busyName)
	holdConnection(t, pool, legacyBusy)

	var adminName string
	if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&adminName); err != nil {
		t.Fatal(err)
	}
	protected := []string{adminName, "template0", "template1", youngName, busyName, legacyIdle, legacyBusy, foreign}

	log := captureSweepLog(t)

	t.Setenv("FVPN_TEST_DB_SWEEP_LEGACY", "")
	dropped, err := sweep(ctx, pool, time.Hour, anchor, allow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(dropped) != 1 || dropped[0] != oldName {
		t.Fatalf("dropped %v, want %s", dropped, oldName)
	}
	if databaseExists(t, pool, oldName) {
		t.Fatal("old database still exists")
	}
	for _, name := range protected {
		if !databaseExists(t, pool, name) {
			t.Fatalf("sweep removed %s", name)
		}
	}

	t.Setenv("FVPN_TEST_DB_SWEEP_LEGACY", "1")
	dropped, err = sweep(ctx, pool, time.Hour, anchor, allow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(dropped) != 1 || dropped[0] != legacyIdle {
		t.Fatalf("legacy dropped %v, want %s", dropped, legacyIdle)
	}
	if databaseExists(t, pool, legacyIdle) {
		t.Fatal("idle legacy database still exists")
	}
	for _, name := range []string{adminName, "template0", "template1", youngName, busyName, legacyBusy, foreign} {
		if !databaseExists(t, pool, name) {
			t.Fatalf("legacy sweep removed %s", name)
		}
	}
	wantLog := "dbtest sweep: dropped=1 skipped_busy=1 already_gone=0\n" +
		"dbtest sweep: dropped=1 skipped_busy=2 already_gone=0\n"
	if log.String() != wantLog {
		t.Fatalf("sweep log %q", log.String())
	}
}

func TestSweep_AlreadyGoneContinuesOnSameConnection(t *testing.T) {
	pool := openAdmin(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	created := time.Now()
	anchor := created.Add(2 * time.Hour)
	gone, next := mustDatabaseName(t, created), mustDatabaseName(t, created)
	if gone > next { // listDatabases sorts the targets by name.
		gone, next = next, gone
	}
	createDatabase(t, pool, gone)
	createDatabase(t, pool, next)
	allow := map[string]struct{}{gone: {}, next: {}}
	log := captureSweepLog(t)

	dropped, err := sweep(ctx, pool, time.Hour, anchor, allow, func() {
		// The sweep already holds its connection, so this uses another one.
		if _, err := pool.Exec(ctx, "DROP DATABASE "+pgx.Identifier{gone}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dropped) != 1 || dropped[0] != next {
		t.Fatalf("dropped %v, want only %s", dropped, next)
	}
	if databaseExists(t, pool, next) {
		t.Fatal("next database still exists")
	}
	if log.String() != "dbtest sweep: dropped=1 skipped_busy=0 already_gone=1\n" {
		t.Fatalf("sweep log %q", log.String())
	}
}

func TestSweep_ConcurrentSweepersDropOnce(t *testing.T) {
	pool := openAdmin(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	created := time.Now()
	anchor := created.Add(2 * time.Hour)
	name := mustDatabaseName(t, created)
	createDatabase(t, pool, name)
	allow := map[string]struct{}{name: {}}

	// Both sweepers must have the name on their list before either drops it.
	var listed, sweeps sync.WaitGroup
	var dropped [2][]string
	var errs [2]error
	listed.Add(len(dropped))
	for i := range dropped {
		sweeps.Go(func() {
			ready := sync.OnceFunc(listed.Done)
			defer ready() // Release the other sweeper even if listing fails.
			dropped[i], errs[i] = sweep(ctx, pool, time.Hour, anchor, allow, func() {
				ready()
				listed.Wait()
			})
		})
	}
	sweeps.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("sweep errors: %v", errs)
	}
	if got := append(dropped[0], dropped[1]...); len(got) != 1 || got[0] != name {
		t.Fatalf("dropped %v, want %s exactly once", dropped, name)
	}
	if databaseExists(t, pool, name) {
		t.Fatal("database still exists after concurrent sweeps")
	}
}

func captureSweepLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var log bytes.Buffer
	previousLog := sweepLog
	sweepLog = &log
	t.Cleanup(func() { sweepLog = previousLog })
	return &log
}

func openAdmin(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("FVPN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test requires FVPN_TEST_DATABASE_URL (PostgreSQL 17 admin DSN)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, dsn, db.OpenOptions{MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func mustDatabaseName(t *testing.T, created time.Time) string {
	t.Helper()
	name, err := databaseName(created)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func createDatabase(t *testing.T, pool *pgxpool.Pool, name string) {
	t.Helper()
	quoted := pgx.Identifier{name}.Sanitize()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := pool.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cctx, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		_, _ = pool.Exec(cctx, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)")
	})
}

func holdConnection(t *testing.T, pool *pgxpool.Pool, name string) {
	t.Helper()
	cfg := pool.Config().ConnConfig.Copy()
	cfg.Database = name
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	var one int
	if err := conn.QueryRow(context.Background(), "SELECT 1").Scan(&one); err != nil {
		t.Fatal(err)
	}
}

func databaseExists(t *testing.T, pool *pgxpool.Pool, name string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var found bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&found); err != nil {
		t.Fatal(err)
	}
	return found
}
