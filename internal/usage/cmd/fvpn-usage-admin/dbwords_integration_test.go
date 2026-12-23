//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
)

const (
	lockWords  = "the database refused it: canceling statement due to lock timeout (SQLSTATE 55P03); it waited the session's lock_timeout for a lock that another session holds"
	endedWords = "the database refused it: terminating connection due to administrator command (SQLSTATE 57P01); the database server ended the session, for example while it shut down or restarted"
)

// usageStore builds the usage service on a pool on base's database whose
// configuration edit has changed; the pool is closed when the test ends.
func usageStore(t *testing.T, base *pgxpool.Pool, edit func(*pgxpool.Config)) (*usage.Service, *pgxpool.Pool) {
	t.Helper()
	cfg := base.Config()
	edit(cfg)
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ps := usage.NewProviderSigner(usagetest.New(t).Provider)
	svc, err := usage.NewService(usage.Config{Pool: p, Signer: ps, LedgerEpochSigner: ps})
	if err != nil {
		t.Fatal(err)
	}
	return svc, p
}

// oneSession keeps a pool to one connection that is never pinged first, so a
// session ended by the server is met by the command's own statement.
func oneSession(c *pgxpool.Config) {
	c.MaxConns = 1
	c.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return false }
}

// endSession has the server end p's one session, as a shutdown or an
// administrator would.
func endSession(t *testing.T, base, p *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	var pid int
	if err := p.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	var ended bool
	if err := base.QueryRow(ctx, `SELECT pg_terminate_backend($1, 5000)`, pid).Scan(&ended); err != nil || !ended {
		t.Fatalf("terminate the store's session = %v, %v", ended, err)
	}
}

const privilegeAdvice = "the database role lacks that privilege; this command runs as fvpn_recovery, so check that the URL in database_url_file names that role, " +
	"then run fvpn-migrate grants from this release\n"

// A database login can be a substring of the public program and role names.
// The tests assert the full messages separately. Mask only these exact fixed
// positions so even a second occurrence in the diagnostic is caught.
func leaksConnection(text string, leaks []string) bool {
	text = strings.TrimPrefix(text, "fvpn-usage-admin: ")
	text = strings.TrimSuffix(text, privilegeAdvice)
	for _, leak := range leaks {
		if leak != "" && strings.Contains(text, leak) {
			return true
		}
	}
	return false
}

func TestSEC02_UsageAdminConnectionNameOverlapsCommand(t *testing.T) {
	const prefix = "fvpn-usage-admin: "
	leaks := []string{strings.Split(prefix, "-")[0]}
	if leaksConnection(prefix+"permission denied. "+privilegeAdvice, leaks) {
		t.Fatal("public command or role was mistaken for connection data")
	}
	for _, diagnostic := range []string{leaks[0], prefix, privilegeAdvice} {
		if !leaksConnection(prefix+diagnostic+privilegeAdvice, leaks) {
			t.Fatal("additional connection data went undetected")
		}
	}
}

// usageCLI runs a subcommand and returns what finish prints, failing unless
// it exits 1, writes nothing to stdout and names none of leaks.
func usageCLI(t *testing.T, svc *usage.Service, leaks []string, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := finish(&stderr, Run(context.Background(), svc, args, &stdout)); code != 1 {
		t.Fatalf("%v: exit %d; want 1 (stderr %q)", args, code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("%v: stdout %q", args, stdout.String())
	}
	if leaksConnection(stderr.String(), leaks) {
		t.Fatalf("%s: stderr contains database connection details", args[0])
	}
	return stderr.String()
}

func connLeaks(base *pgxpool.Pool) []string {
	cfg := base.Config().ConnConfig
	return []string{cfg.User, cfg.Database, strconv.Itoa(int(cfg.Port)), "user=", "127.0.0.1"}
}

func ledgerMode(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var mode string
	if err := pool.QueryRow(context.Background(), `SELECT mode FROM usage_ledger_state`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	return mode
}

// Test17_1_UsageAdminStatementWordsAgainstPostgres runs the subcommands
// against a real database that refuses or ends their statements, and checks
// that each stop is said in words, says what the operator can do, and never
// prints the database's address, role or database name.
func Test17_1_UsageAdminStatementWordsAgainstPostgres(t *testing.T) {
	ctx := context.Background()
	_, pool := newCLIService(t)
	leaks := connLeaks(pool)
	actor := uuid.NewString()

	t.Run("lock held by another session", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `LOCK TABLE usage_ledger_state IN ACCESS EXCLUSIVE MODE`); err != nil {
			t.Fatal(err)
		}
		svc, _ := usageStore(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["lock_timeout"] = "200ms" })
		got := usageCLI(t, svc, leaks, "freeze", "--actor", actor, "--reason", "TEST ONLY")
		want := "fvpn-usage-admin: usage: lock ledger state for freeze: usage: lock ledger state in tx: " + lockWords + "; " + runAgain + "\n"
		if got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
		_ = tx.Rollback(ctx)
		if mode := ledgerMode(t, pool); mode != string(usage.LedgerModeNormal) {
			t.Fatalf("ledger mode after a freeze that waited on a lock = %s", mode)
		}
	})

	t.Run("server takes no changes", func(t *testing.T) {
		svc, _ := usageStore(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on" })
		got := usageCLI(t, svc, leaks, "hold-worker", "--actor", actor, "--reason", "TEST ONLY")
		if !strings.HasPrefix(got, "fvpn-usage-admin: usage: lock worker hold: the database refused it: cannot execute ") ||
			!strings.HasSuffix(got, "(SQLSTATE 25006); the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary\n") {
			t.Fatalf("stderr %q", got)
		}
		var held bool
		if err := pool.QueryRow(ctx, `SELECT held FROM worker_hold`).Scan(&held); err != nil || held {
			t.Fatalf("worker hold after a refused hold-worker = %v, %v", held, err)
		}
	})

	t.Run("role lacks a privilege", func(t *testing.T) {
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
		role := pgx.Identifier{"fvpn_noaccess_" + hex.EncodeToString(b)}.Sanitize()
		if _, err := pool.Exec(ctx, "CREATE ROLE "+role+" NOLOGIN"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := pool.Exec(context.Background(), "DROP ROLE IF EXISTS "+role); err != nil {
				t.Errorf("drop test role: %v", err)
			}
		})
		svc, _ := usageStore(t, pool, func(c *pgxpool.Config) {
			c.AfterConnect = func(ctx context.Context, c *pgx.Conn) error { _, err := c.Exec(ctx, "SET ROLE "+role); return err }
		})
		got := usageCLI(t, svc, leaks, "recovery-status")
		want := "fvpn-usage-admin: usage: read ledger state in tx: the database refused it: permission denied for table usage_ledger_state (SQLSTATE 42501); " +
			privilegeAdvice
		if got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
	})

	t.Run("server ended the session", func(t *testing.T) {
		for _, tc := range usageAdminStatements() {
			svc, p := usageStore(t, pool, oneSession)
			endSession(t, pool, p)
			advice := tc.unsure
			if advice == "" {
				advice = runAgain
			}
			prefix := ""
			if tc.args[0] == "drill-down" {
				prefix = "DEPENDENCY_UNAVAILABLE: usage ledger database unavailable: "
			}
			got := usageCLI(t, svc, leaks, tc.args...)
			if want := "fvpn-usage-admin: " + prefix + endedWords + "; " + advice + "\n"; got != want {
				t.Fatalf("%v: stderr\n%q\nwant\n%q", tc.args, got, want)
			}
		}
		if mode := ledgerMode(t, pool); mode != string(usage.LedgerModeNormal) {
			t.Fatalf("ledger mode after commands whose session ended = %s", mode)
		}
	})

	t.Run("nothing listens", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		svc, _ := usageStore(t, pool, func(c *pgxpool.Config) {
			c.ConnConfig.Host, c.ConnConfig.Port, c.ConnConfig.Fallbacks = "127.0.0.1", uint16(port), nil
		})
		got := usageCLI(t, svc, append(leaks, strconv.Itoa(port)), "adjust", "--member-id", uuid.NewString(), "--period", "2026-12",
			"--download-bytes", "7", "--actor", actor, "--reason", "TEST ONLY")
		if want := "fvpn-usage-admin: " + noListener + "; " + runAgain + "\n"; got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
	})
}

// Test17_1_UsageAdminFreezeRecordedBeforeTheHoldRead checks that freeze, when
// the freeze is recorded and only the read of the worker hold that follows
// fails, says the ledger is frozen and never that nothing was changed.
func Test17_1_UsageAdminFreezeRecordedBeforeTheHoldRead(t *testing.T) {
	ctx := context.Background()
	base, pool := newCLIService(t)
	actor := uuid.NewString()
	if err := Run(ctx, base, []string{"freeze", "--actor", actor, "--reason", "TEST ONLY"}, io.Discard); err != nil {
		t.Fatalf("first freeze: %v", err)
	}
	var audits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'usage_ledger.freeze'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("freeze audit events = %d, %v", audits, err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `LOCK TABLE worker_hold IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	svc, _ := usageStore(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["lock_timeout"] = "200ms" })
	got := usageCLI(t, svc, connLeaks(pool), "freeze", "--actor", actor, "--reason", "TEST ONLY again")
	if want := "fvpn-usage-admin: freeze: ledger frozen, but reading the worker hold failed: " + lockWords + "\n"; got != want {
		t.Fatalf("stderr\n%q\nwant\n%q", got, want)
	}
	_ = tx.Rollback(ctx)
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'usage_ledger.freeze'`).Scan(&audits); err != nil || audits != 2 {
		t.Fatalf("freeze audit events after the second freeze = %d, %v; the second freeze is recorded", audits, err)
	}
	if mode := ledgerMode(t, pool); mode != string(usage.LedgerModeFrozen) {
		t.Fatalf("ledger mode = %s", mode)
	}
}

// endOnWrite ends a session the first time --wait writes a progress line,
// which it does before it reads the rebuild again.
type endOnWrite struct {
	once sync.Once
	end  func()
}

func (w *endOnWrite) Write(p []byte) (int, error) {
	w.once.Do(w.end)
	return len(p), nil
}

// Test17_1_UsageAdminRebuildQueuedBeforeItsReadFails checks that
// rebuild-projection --wait, when the rebuild is queued and only a later read
// of it fails, names the queued event and the command that follows it, and
// never says that nothing was changed.
func Test17_1_UsageAdminRebuildQueuedBeforeItsReadFails(t *testing.T) {
	ctx := context.Background()
	_, pool := newCLIService(t)
	svc, p := usageStore(t, pool, oneSession)
	oldPoll, oldProgress := projectionRebuildPoll, projectionRebuildProgress
	t.Cleanup(func() { projectionRebuildPoll, projectionRebuildProgress = oldPoll, oldProgress })
	projectionRebuildPoll = 10 * time.Millisecond
	var pid int
	if err := p.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	projectionRebuildProgress = &endOnWrite{end: func() {
		var ended bool
		if err := pool.QueryRow(ctx, `SELECT pg_terminate_backend($1, 5000)`, pid).Scan(&ended); err != nil || !ended {
			t.Errorf("terminate the store's session = %v, %v", ended, err)
		}
	}}
	got := usageCLI(t, svc, connLeaks(pool), "rebuild-projection", "--actor", uuid.NewString(), "--reason", "TEST ONLY", "--wait", "1m")
	var id uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM outbox_events WHERE event_type = $1 AND delivered_at IS NULL`, usage.ProjectionRebuildEvent).Scan(&id); err != nil {
		t.Fatalf("queued rebuild: %v", err)
	}
	want := "fvpn-usage-admin: rebuild-projection: projection rebuild " + id.String() + " is queued, but reading its state failed: " + endedWords +
		"; run projection-rebuild-status --event-id " + id.String() + " to follow it\n"
	if got != want {
		t.Fatalf("stderr\n%q\nwant\n%q", got, want)
	}
}

func Test17_4_HoldLockRefusalRequiresReadBack(t *testing.T) {
	ctx := t.Context()
	base, pool := newCLIService(t)
	if _, err := base.HoldWorker(ctx, uuid.NewString(), "TEST ONLY"); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT held FROM worker_hold FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	svc, _ := usageStore(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["lock_timeout"] = "200ms" })
	for _, cmd := range []string{"hold-worker", "release-worker"} {
		got := usageCLI(t, svc, connLeaks(pool), cmd, "--actor", uuid.NewString(), "--reason", "TEST ONLY")
		if !strings.Contains(got, lockWords) || strings.Contains(got, runAgain) ||
			!strings.Contains(got, "do not retry") || !strings.Contains(got, "changed_by") || !strings.Contains(got, "updated_at") {
			t.Errorf("%s did not require verifying the latest hold: %q", cmd, got)
		}
	}
}
