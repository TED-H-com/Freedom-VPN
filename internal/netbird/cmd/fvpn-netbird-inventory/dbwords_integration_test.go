//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
)

const endedWords = "the database refused it: terminating connection due to administrator command (SQLSTATE 57P01); the database server ended the session, for example while it shut down or restarted"

// editedPool is a pool on base's database whose configuration edit has
// changed; it is closed when the test ends.
func editedPool(t *testing.T, base *pgxpool.Pool, edit func(*pgxpool.Config)) *pgxpool.Pool {
	t.Helper()
	cfg := base.Config()
	edit(cfg)
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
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
		t.Fatalf("terminate the command's session = %v, %v", ended, err)
	}
}

func connLeaks(base *pgxpool.Pool) []string {
	cfg := base.Config().ConnConfig
	return []string{cfg.User, cfg.Database, strconv.Itoa(int(cfg.Port)), "user=", "127.0.0.1"}
}

// checkLeaks fails when got names any of leaks.
func checkLeaks(t *testing.T, got string, leaks []string) {
	t.Helper()
	if leaksConnection(got, leaks) {
		t.Fatal("stderr includes database connection details")
	}
}

// netbirdAudits lists the resource of each NetBird audit event in the order
// they were written.
func netbirdAudits(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT resource FROM audit_events WHERE action LIKE 'netbird_%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	resources, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return resources
}

// sqlStep is a step of the command that goes to the database, with the flags
// that reach it and what the command says before the failure.
type sqlStep struct {
	name   string
	table  string // the table the step reads or writes first
	args   []string
	step   func(dbSource) *dbStep
	prefix string
	calls  []string // NetBird calls the run made
	write  bool     // the step writes an audit event after a change
}

func sqlSteps() []sqlStep {
	return []sqlStep{
		{name: "records", table: "member_devices",
			step:   func(d dbSource) *dbStep { return readsFrom(1, d.Records) },
			prefix: "read database records: "},
		{name: "administrator identity", table: "admin_identities", args: withdrawArgs("-withdraw-peer", "fenced"),
			step:   func(d dbSource) *dbStep { return &dbStep{fakeNetBird: restored(), isAdmin: d.IsAdmin} },
			prefix: "read administrator identity: "},
		{name: "audit of a peer withdrawal", table: "audit_events", args: withdrawArgs("-withdraw-peer", "fenced", "-withdraw-peer", "ghost"),
			step:   func(d dbSource) *dbStep { return &dbStep{fakeNetBird: restored(), write: d.Audit} },
			prefix: "write audit event for peer fenced: ", calls: []string{"read", "withdraw fenced"}, write: true},
	}
}

// Test17_1_NetBirdInventoryStatementWordsAgainstPostgres runs the command's
// database steps against a real database that refuses or ends their
// statements, and checks that each stop is said in words, says what the
// operator can do, and never prints the database's address, role or database
// name. A read before the first change can be run again. An audit write that
// the server refused was not written; one whose session ended may or may not
// have been; either way the change is done in NetBird and the run stops.
func Test17_1_NetBirdInventoryStatementWordsAgainstPostgres(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	leaks := connLeaks(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO admin_identities (id, issuer, client_scope, subject) VALUES ($1, 'https://idp.example.com', 'admin', 'TEST-admin')`, adminID); err != nil {
		t.Fatal(err)
	}
	advice := func(tc sqlStep, readAdvice, writeAdvice string) string {
		if tc.write {
			return writeAdvice
		}
		return readAdvice
	}

	t.Run("lock held by another session", func(t *testing.T) {
		locked := func(table string, run func()) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, `LOCK TABLE `+table+` IN ACCESS EXCLUSIVE MODE`); err != nil {
				t.Fatal(err)
			}
			run()
		}
		for _, tc := range sqlSteps() {
			p := editedPool(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["lock_timeout"] = "200ms" })
			s := tc.step(dbSourceAt(p))
			var got string
			locked(tc.table, func() { got, _ = inventoryCLI(t, s, tc.args) })
			if want := "fvpn-netbird-inventory: " + tc.prefix + lockWords + "; " + advice(tc, runAgain, notWritten) + "\n"; got != want {
				t.Fatalf("%s: stderr\n%q\nwant\n%q", tc.name, got, want)
			}
			if !slices.Equal(s.calls, tc.calls) {
				t.Fatalf("%s: NetBird calls %v, want %v", tc.name, s.calls, tc.calls)
			}
			checkLeaks(t, got, leaks)
		}
	})

	t.Run("server takes no changes", func(t *testing.T) {
		p := editedPool(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on" })
		d := dbSourceAt(p)
		s := &dbStep{fakeNetBird: restored(), isAdmin: d.IsAdmin, write: d.Audit}
		got, stdout := inventoryCLI(t, s, withdrawArgs("-withdraw-peer", "fenced", "-disable-route", "exit-old"))
		if want := "fvpn-netbird-inventory: write audit event for peer fenced: " + readOnlyWords + "; " + notWritten + "\n"; got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
		if want := []string{"read", "withdraw fenced"}; !slices.Equal(s.calls, want) || stdout != "" {
			t.Fatalf("NetBird calls %v, stdout %q", s.calls, stdout)
		}
		checkLeaks(t, got, leaks)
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
		noAccess := pgx.Identifier{"fvpn_noaccess_" + hex.EncodeToString(b)}.Sanitize()
		if _, err := pool.Exec(ctx, "CREATE ROLE "+noAccess+" NOLOGIN"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := pool.Exec(context.Background(), "DROP ROLE IF EXISTS "+noAccess); err != nil {
				t.Errorf("drop test role: %v", err)
			}
		})
		p := editedPool(t, pool, func(c *pgxpool.Config) {
			c.AfterConnect = func(ctx context.Context, c *pgx.Conn) error { _, err := c.Exec(ctx, "SET ROLE "+noAccess); return err }
		})
		for _, tc := range sqlSteps() {
			s := tc.step(dbSourceAt(p))
			got, _ := inventoryCLI(t, s, tc.args)
			want := "fvpn-netbird-inventory: " + tc.prefix + "the database refused it: permission denied for table " + tc.table + " (SQLSTATE 42501); " +
				privilegeHint + advice(tc, "", "; "+notWritten) + "\n"
			if got != want {
				t.Fatalf("%s: stderr\n%q\nwant\n%q", tc.name, got, want)
			}
			if !slices.Equal(s.calls, tc.calls) {
				t.Fatalf("%s: NetBird calls %v, want %v", tc.name, s.calls, tc.calls)
			}
			checkLeaks(t, got, append(leaks, noAccess, strings.Trim(noAccess, `"`)))
		}
	})

	t.Run("server ended the session", func(t *testing.T) {
		for _, tc := range dbStepCases() {
			p := editedPool(t, pool, oneSession)
			endSession(t, pool, p)
			s := tc.step(dbSourceAt(p))
			got, stdout := inventoryCLI(t, s, tc.args)
			if want := "fvpn-netbird-inventory: " + tc.prefix + endedWords + "; " + tc.lost + "\n"; got != want {
				t.Fatalf("%s: stderr\n%q\nwant\n%q", tc.name, got, want)
			}
			checkRun(t, tc, s, stdout)
			checkLeaks(t, got, leaks)
		}
	})

	if rows := netbirdAudits(t, pool); len(rows) != 0 {
		t.Fatalf("NetBird audit events after writes that failed = %v", rows)
	}
}

// Test17_1_NetBirdInventoryRunStoppedHalfwayAgainstPostgres checks a run
// whose session ends after the first of two withdrawals is done and audited:
// it says which audit write failed, that its change is done in NetBird, which
// changes are done and audited, and how to see where each peer stands; the
// database holds the first audit event only; and the same command run again
// is refused whole, writing nothing.
func Test17_1_NetBirdInventoryRunStoppedHalfwayAgainstPostgres(t *testing.T) {
	pool := dbtest.New(t)
	p := editedPool(t, pool, oneSession)
	d := dbSourceAt(p)
	f := restored()
	writes := 0
	s := &dbStep{fakeNetBird: f, write: func(ctx context.Context, e audit.Entry) error {
		if writes++; writes == 2 {
			endSession(t, pool, p)
		}
		return d.Audit(ctx, e)
	}}
	args := withdrawArgs("-withdraw-peer", "fenced", "-withdraw-peer", "ghost")
	got, stdout := inventoryCLI(t, s, args)
	if want := "fvpn-netbird-inventory: write audit event for peer ghost: " + endedWords + "; " + maybeWritten + "\n"; got != want {
		t.Fatalf("stderr\n%q\nwant\n%q", got, want)
	}
	if want := `{"withdrawn":{"peer_id":"fenced","paid_groups":["` + paidA + `"]}}` + "\n"; stdout != want {
		t.Fatalf("stdout\n%s\nwant\n%s", stdout, want)
	}
	if want := []string{"read", "withdraw fenced", "withdraw ghost"}; !slices.Equal(f.calls, want) {
		t.Fatalf("NetBird calls %v, want %v", f.calls, want)
	}
	checkLeaks(t, got, connLeaks(pool))
	audited := []string{"member_device:" + devID}
	if rows := netbirdAudits(t, pool); !slices.Equal(rows, audited) {
		t.Fatalf("NetBird audit events = %v, want %v", rows, audited)
	}

	f.calls = nil
	again := &dbStep{fakeNetBird: f, write: dbSourceAt(pool).Audit}
	err := run(context.Background(), append([]string{"-config", "control.json"}, args...), &bytes.Buffer{}, openStep(again))
	if err == nil || !strings.HasPrefix(err.Error(), "nothing was changed: peer fenced ") {
		t.Fatalf("second run: %v, want it refused whole", err)
	}
	if !slices.Equal(f.calls, []string{"read"}) {
		t.Fatalf("second run made NetBird calls %v", f.calls)
	}
	if rows := netbirdAudits(t, pool); !slices.Equal(rows, audited) {
		t.Fatalf("NetBird audit events after the second run = %v, want %v", rows, audited)
	}
}

func leaksConnection(text string, leaks []string) bool {
	text = strings.TrimPrefix(text, "fvpn-netbird-inventory: ")
	for _, leak := range leaks {
		if leak != "" && strings.Contains(text, leak) {
			// The exact 42501 advice names a public role and command. Count
			// every occurrence so even one extra copy of the login fails.
			if strings.Contains(text, "(SQLSTATE 42501); "+privilegeHint) &&
				strings.Count(text, leak) == strings.Count("fvpn_control", leak)+strings.Count("fvpn-migrate", leak) {
				continue
			}
			return true
		}
	}
	return false
}

func TestSEC02_NetBirdInventoryConnectionNameOverlapsCommand(t *testing.T) {
	const prefix = "fvpn-netbird-inventory: "
	leaks := []string{strings.Split(prefix, "-")[0]}
	if leaksConnection(prefix+"connection failed", leaks) {
		t.Error("public command was mistaken for connection data")
	}
	const advice = "(SQLSTATE 42501); " + privilegeHint
	if leaksConnection(prefix+advice, leaks) {
		t.Error("fixed privilege advice was mistaken for connection data")
	}
	for _, diagnostic := range []string{"connection failed for " + leaks[0], prefix, advice + leaks[0], leaks[0] + advice, advice + advice} {
		if !leaksConnection(prefix+diagnostic, leaks) {
			t.Error("additional connection data went undetected")
		}
	}
}
