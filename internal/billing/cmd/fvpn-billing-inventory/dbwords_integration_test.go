//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
)

const (
	lockWords  = "the database refused it: canceling statement due to lock timeout (SQLSTATE 55P03); it waited the session's lock_timeout for a lock that another session holds"
	endedWords = "the database refused it: terminating connection due to administrator command (SQLSTATE 57P01); the database server ended the session, for example while it shut down or restarted"
)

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

func inboxRows(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT external_event_id FROM inbox_events ORDER BY external_event_id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

// Test17_1_BillingInventoryStatementWordsAgainstPostgres runs the command's
// database steps against a real database that refuses or ends their
// statements, and checks that each stop is said in words, says what the
// operator can do, and never prints the database's address, role or database
// name.
func Test17_1_BillingInventoryStatementWordsAgainstPostgres(t *testing.T) {
	fixClock(t, now)
	ctx := context.Background()
	pool := dbtest.New(t)
	leaks := connLeaks(pool)
	recs := withCheckout()
	replaySubs := []billing.ProviderSubscription{sub("TEST-sub-a", "active", checkoutA)}

	t.Run("lock held by another session", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `LOCK TABLE subscriptions IN ACCESS EXCLUSIVE MODE`); err != nil {
			t.Fatal(err)
		}
		p := editedPool(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["lock_timeout"] = "200ms" })
		got := inventoryCLI(t, dbStep{dbSource: dbSource{pool: p, priceIDs: []string{}}}, nil)
		if want := "fvpn-billing-inventory: read database records: " + lockWords + "; " + runAgain + "\n"; got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
		checkLeaks(t, got, leaks)
	})

	t.Run("server takes no changes", func(t *testing.T) {
		p := editedPool(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on" })
		src := dbStep{dbSource: dbSource{pool: p, billing: replayService(t, p), priceIDs: []string{}}, recs: &recs, subs: replaySubs}
		got := inventoryCLI(t, src, []string{"-replay"})
		want := "fvpn-billing-inventory: queue replay for TEST-sub-a: the database refused it: cannot execute INSERT in a read-only transaction (SQLSTATE 25006); " +
			"the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary\n"
		if got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
		checkLeaks(t, got, leaks)
		if ids := inboxRows(t, pool); len(ids) != 0 {
			t.Fatalf("inbox after a refused queue = %v", ids)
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
		p := editedPool(t, pool, func(c *pgxpool.Config) {
			c.AfterConnect = func(ctx context.Context, c *pgx.Conn) error { _, err := c.Exec(ctx, "SET ROLE "+role); return err }
		})
		stored := storedSubscription()
		for _, tc := range []struct {
			args  []string
			src   dbStep
			table string
			step  string
		}{
			{nil, dbStep{dbSource: dbSource{pool: p, priceIDs: []string{}}}, "subscriptions", "read database records: "},
			{eventArgs, dbStep{dbSource: dbSource{pool: p, priceIDs: []string{}}, recs: &stored, events: missedEvents()}, "inbox_events", "read the billing inbox: "},
		} {
			got := inventoryCLI(t, tc.src, tc.args)
			want := "fvpn-billing-inventory: " + tc.step + "the database refused it: permission denied for table " + tc.table + " (SQLSTATE 42501); " + privilegeHint + "\n"
			if got != want {
				t.Fatalf("stderr\n%q\nwant\n%q", got, want)
			}
			checkLeaks(t, got, append(leaks, role))
		}
	})

	t.Run("server ended the session", func(t *testing.T) {
		for _, tc := range dbStepCases() {
			p := editedPool(t, pool, oneSession)
			endSession(t, pool, p)
			got := inventoryCLI(t, tc.src(dbSource{pool: p, billing: replayService(t, p), priceIDs: []string{}}), tc.args)
			if want := "fvpn-billing-inventory: " + tc.prefix + endedWords + "; " + tc.advice + "\n"; got != want {
				t.Fatalf("%s: stderr\n%q\nwant\n%q", tc.name, got, want)
			}
			checkLeaks(t, got, leaks)
		}
		if ids := inboxRows(t, pool); len(ids) != 0 {
			t.Fatalf("inbox after queues whose session ended = %v", ids)
		}
	})
}

// endBefore is a source that has the server end its pool's one session
// before the second queue, as a restart in the middle of a -replay run would.
type endBefore struct {
	dbStep
	n   *int
	end func()
}

func (s endBefore) QueueReplay(ctx context.Context, id string) (billing.IngestResult, error) {
	if *s.n++; *s.n == 2 {
		s.end()
	}
	return s.dbStep.QueueReplay(ctx, id)
}

// Test17_1_BillingInventoryReplayRunStoppedHalfway checks a -replay run whose
// session ends after the first of two replays is queued: it says which
// replay failed, that the one before it is queued and that running the same
// command again is safe; and running it again queues only the second, and
// reports the first as already queued.
func Test17_1_BillingInventoryReplayRunStoppedHalfway(t *testing.T) {
	fixClock(t, now)
	ctx := context.Background()
	pool := dbtest.New(t)
	memberA, memberB, group, plan, revision := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO members (id, status) VALUES ($1, 'pending_payment'), ($2, 'pending_payment')`, []any{memberA, memberB}},
		{`INSERT INTO member_groups (id, code, name) VALUES ($1, $2, 'TEST ONLY')`, []any{group, "inventory-" + group.String()[:8]}},
		{`INSERT INTO plans (id, code) VALUES ($1, $2)`, []any{plan, "inventory-" + plan.String()[:8]}},
		{`INSERT INTO plan_revisions (id, plan_id, revision, device_limit, exit_group_ids, provider, provider_price_ref, schema_version, payload)
			VALUES ($1, $2, 1, 3, $3, 'stripe', 'TEST-price', 1, '{}')`, []any{revision, plan, []uuid.UUID{group}}},
		{`INSERT INTO billing_sessions (id, member_id, provider, kind, plan_revision_id, return_url) VALUES
			($1, $3, 'stripe', 'checkout', $5, 'https://portal.example.invalid/billing/return'),
			($2, $4, 'stripe', 'checkout', $5, 'https://portal.example.invalid/billing/return')`,
			[]any{checkoutA, checkoutB, memberA, memberB, revision}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	subs := []billing.ProviderSubscription{sub("TEST-sub-a", "active", checkoutA), sub("TEST-sub-b", "active", checkoutB)}

	p := editedPool(t, pool, oneSession)
	n := 0
	first := endBefore{dbStep: dbStep{dbSource: dbSource{pool: p, billing: replayService(t, p), priceIDs: []string{}}, subs: subs}, n: &n,
		end: func() { endSession(t, pool, p) }}
	got := inventoryCLI(t, first, []string{"-replay"})
	if want := "fvpn-billing-inventory: queue replay for TEST-sub-b: " + endedWords + "; the replay before it is queued; " + rerunReplay + "\n"; got != want {
		t.Fatalf("stderr\n%q\nwant\n%q", got, want)
	}
	checkLeaks(t, got, connLeaks(pool))
	if ids := inboxRows(t, pool); strings.Join(ids, ",") != "inventory:TEST-sub-a" {
		t.Fatalf("inbox after the stopped run = %v, want the first replay only", ids)
	}

	again := dbStep{dbSource: dbSource{pool: pool, billing: replayService(t, pool), priceIDs: []string{}}, subs: subs}
	var out bytes.Buffer
	if err := run(ctx, []string{"-config", "c.json", "-replay"}, &out, openSrc(again)); err != errFindings {
		t.Fatalf("second run: %v, want the replay findings", err)
	}
	for _, want := range []string{
		`"subscription_id":"TEST-sub-a"`, `"subscription_id":"TEST-sub-b"`, `"already_queued":true`, `"queued":2`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("second run output lacks %s:\n%s", want, out.String())
		}
	}
	if c := strings.Count(out.String(), `"already_queued":true`); c != 1 {
		t.Fatalf("second run reports %d replays already queued, want the first only:\n%s", c, out.String())
	}
	if ids := inboxRows(t, pool); strings.Join(ids, ",") != "inventory:TEST-sub-a,inventory:TEST-sub-b" {
		t.Fatalf("inbox after the second run = %v", ids)
	}
}

func leaksConnection(text string, leaks []string) bool {
	text = strings.TrimPrefix(text, "fvpn-billing-inventory: ")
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

func TestSEC02_BillingInventoryConnectionNameOverlapsCommand(t *testing.T) {
	const prefix = "fvpn-billing-inventory: "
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
