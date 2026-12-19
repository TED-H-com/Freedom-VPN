package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
)

const (
	lostWords     = "the connection to the database was lost before it answered"
	runAgain      = "nothing was changed, so the command can be run again"
	noListener    = "a new connection to the database could not be opened: nothing accepts connections at the database address"
	privilegeHint = "the database role lacks that privilege; this command runs as fvpn_control, so check that the URL in database_url_file names that role, then run fvpn-migrate grants from this release"
	rerunReplay   = "running the same command again is safe, because it reports a replay that is already queued with already_queued true instead of queuing it again"
	rerunRecovery = "running the same command again is safe, because it lists an event whose recovery is already queued with inbox recovered instead of queuing it again"
	testRole      = "fvpn_role_TESTONLY"
	testDatabase  = "fvpn_db_TESTONLY"
)

var (
	eventArgs       = []string{"-restore-point", "2027-01-15T03:00:00Z", "-events"}
	replayEventArgs = []string{"-restore-point", "2027-01-15T03:00:00Z", "-events", "-replay"}
)

// dropServer is a database server that lets a client sign in and begin a
// transaction, and then breaks the connection when the next statement
// arrives, after the client has sent it. It stands for a connection lost
// while a transaction's statement was on its way.
func dropServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				be := pgproto3.NewBackend(conn, conn)
				if _, err := be.ReceiveStartupMessage(); err != nil {
					return
				}
				be.Send(&pgproto3.AuthenticationOk{})
				for _, p := range [][2]string{{"server_version", "16.0"}, {"client_encoding", "UTF8"}, {"standard_conforming_strings", "on"}, {"DateStyle", "ISO, MDY"}} {
					be.Send(&pgproto3.ParameterStatus{Name: p[0], Value: p[1]})
				}
				be.Send(&pgproto3.BackendKeyData{ProcessID: 1, SecretKey: []byte{0, 0, 0, 1}})
				be.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
				if err := be.Flush(); err != nil {
					return
				}
				for {
					msg, err := be.Receive()
					if err != nil {
						return
					}
					q, ok := msg.(*pgproto3.Query)
					if !ok || !strings.HasPrefix(strings.ToLower(q.String), "begin") {
						return
					}
					be.Send(&pgproto3.CommandComplete{CommandTag: []byte("BEGIN")})
					be.Send(&pgproto3.ReadyForQuery{TxStatus: 'T'})
					if err := be.Flush(); err != nil {
						return
					}
				}
			}()
		}
	}()
	return ln.Addr().String()
}

// closedAddress is a local address where nothing accepts connections.
func closedAddress(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

// poolAt is a pool that connects to addr as a TEST ONLY role, without
// pinging a connection before it is used.
func poolAt(t *testing.T, addr string) *pgxpool.Pool {
	t.Helper()
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT", "PGOPTIONS"} {
		t.Setenv(name, "")
	}
	cfg, err := pgxpool.ParseConfig("postgres://" + testRole + ":TEST-ONLY-password@" + addr + "/" + testDatabase + "?sslmode=disable&connect_timeout=5")
	if err != nil {
		t.Fatal(err)
	}
	cfg.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return false }
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// replayService is the billing service a -replay run queues through, on pool,
// with a TEST ONLY vault key.
func replayService(t *testing.T, pool *pgxpool.Pool) *billing.Service {
	t.Helper()
	key := bytes.Repeat([]byte{7}, 32) // TEST ONLY
	vault, err := billing.NewVault("TEST-ONLY-key", map[string][]byte{"TEST-ONLY-key": key})
	if err != nil {
		t.Fatal(err)
	}
	return &billing.Service{Pool: pool, Provider: (*billing.Stripe)(nil), Vault: vault}
}

// dbStep is a source that answers Stripe's side from fixed lists and the
// database's side through dbSource, except where a fixed answer is given, so
// a run reaches the database step under test.
type dbStep struct {
	dbSource
	subs     []billing.ProviderSubscription
	events   []billing.ProviderEvent
	recs     *records          // nil reads the database
	received map[string]string // nil reads the database
}

func (s dbStep) ListSubscriptions(context.Context) ([]billing.ProviderSubscription, error) {
	return s.subs, nil
}

func (s dbStep) ListEvents(context.Context, time.Time) ([]billing.ProviderEvent, error) {
	return s.events, nil
}

func (s dbStep) Records(ctx context.Context) (records, error) {
	if s.recs != nil {
		return *s.recs, nil
	}
	return s.dbSource.Records(ctx)
}

func (s dbStep) Received(ctx context.Context, ids []string) (map[string]string, error) {
	if s.received != nil {
		return s.received, nil
	}
	return s.dbSource.Received(ctx, ids)
}

func openSrc(src source) opener {
	return func(context.Context, string, bool) (source, func(), error) { return src, func() {}, nil }
}

// dbStepCase is one database step of the command: the flags that reach it,
// the source answers that lead to it, and the words that follow the failure.
type dbStepCase struct {
	name   string
	args   []string
	src    func(dbSource) dbStep
	prefix string // what the command says before the failure
	advice string // what follows the failure when the connection is lost
}

func dbStepCases() []dbStepCase {
	recs, stored, none := withCheckout(), storedSubscription(), map[string]string{}
	return []dbStepCase{
		{"subscription records", nil, func(d dbSource) dbStep { return dbStep{dbSource: d} },
			"read database records: ", runAgain},
		{"event records", eventArgs, func(d dbSource) dbStep { return dbStep{dbSource: d, events: missedEvents()} },
			"read database records: ", runAgain},
		{"billing inbox", eventArgs, func(d dbSource) dbStep { return dbStep{dbSource: d, recs: &stored, events: missedEvents()} },
			"read the billing inbox: ", runAgain},
		{"plans", []string{"-prices"}, func(d dbSource) dbStep { return dbStep{dbSource: d} },
			"read plans: ", runAgain},
		{"replay queue", []string{"-replay"}, func(d dbSource) dbStep {
			return dbStep{dbSource: d, recs: &recs, subs: []billing.ProviderSubscription{sub("TEST-sub-a", "active", checkoutA)}}
		}, "queue replay for TEST-sub-a: ", "the replay may or may not be queued; " + rerunReplay},
		{"recovery queue", replayEventArgs, func(d dbSource) dbStep {
			return dbStep{dbSource: d, recs: &stored, received: none, events: missedEvents()}
		}, "queue recovery for TEST-evt-1: ", "the recovery may or may not be queued; " + rerunRecovery},
	}
}

// inventoryCLI runs the command with args against src and returns what finish
// prints, failing unless it exits 1 and writes nothing to stdout.
func inventoryCLI(t *testing.T, src source, args []string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := finish(&stderr, run(context.Background(), append([]string{"-config", "c.json"}, args...), &stdout, openSrc(src))); code != 1 {
		t.Fatalf("%v: exit %d; want 1 (stderr %q)", args, code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("%v: stdout %q after a failed statement", args, stdout.String())
	}
	return stderr.String()
}

// Test17_1_BillingInventorySaysWhyAStatementFailed runs each database step of
// the command against a database whose connection breaks once the statement
// is sent, and checks what finish prints: the failure in words in place of
// the driver's text, then what the operator can do. A read changed nothing
// and can be run again. A -replay queue may or may not be kept, so the words
// say so and that running the same command again is safe, never that nothing
// was changed.
func Test17_1_BillingInventorySaysWhyAStatementFailed(t *testing.T) {
	fixClock(t, now)
	pool := poolAt(t, dropServer(t))
	d := dbSource{pool: pool, billing: replayService(t, pool), priceIDs: []string{}}
	for _, tc := range dbStepCases() {
		t.Run(tc.name, func(t *testing.T) {
			got := inventoryCLI(t, tc.src(d), tc.args)
			if want := "fvpn-billing-inventory: " + tc.prefix + lostWords + "; " + tc.advice + "\n"; got != want {
				t.Fatalf("stderr\n%q\nwant\n%q", got, want)
			}
		})
	}
}

// TestSEC02_BillingInventoryNeverPrintsTheDatabaseAddress checks that a
// statement that could not get a connection, or lost it, is printed without
// the database's address, port, role, database name or password, which the
// driver's own text names together, and that each step says it can be run
// again when no connection could be opened.
func TestSEC02_BillingInventoryNeverPrintsTheDatabaseAddress(t *testing.T) {
	fixClock(t, now)
	for _, server := range []struct {
		name  string
		addr  func(*testing.T) string
		words string
	}{
		{"nothing listens", closedAddress, noListener},
		{"connection lost", dropServer, lostWords},
	} {
		t.Run(server.name, func(t *testing.T) {
			addr := server.addr(t)
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				t.Fatal(err)
			}
			pool := poolAt(t, addr)
			d := dbSource{pool: pool, billing: replayService(t, pool), priceIDs: []string{}}
			for _, tc := range dbStepCases() {
				got := inventoryCLI(t, tc.src(d), tc.args)
				if !strings.HasPrefix(got, "fvpn-billing-inventory: "+tc.prefix+server.words+"; ") {
					t.Fatalf("%s: stderr %q lacks %q", tc.name, got, server.words)
				}
				if server.name == "nothing listens" && !strings.HasSuffix(got, ": "+noListener+"; "+runAgain+"\n") {
					t.Fatalf("%s: stderr %q; nothing reached the database, so it can be run again", tc.name, got)
				}
				for _, leak := range []string{addr, ":" + port, "127.0.0.1", testRole, testDatabase, "TEST-ONLY-password", "user=", "unexpected EOF", "dial"} {
					if strings.Contains(got, leak) {
						t.Fatalf("%s: stderr %q names %q", tc.name, got, leak)
					}
				}
			}
		})
	}
}

// Test17_1_BillingInventorySaysWhatTheDatabaseRefused checks the words for a
// refusal at each read: what the server said and its SQLSTATE, what the code
// means for a command that runs as fvpn_control, and that the command can be
// run again only after a refusal that changed nothing and that a second run
// can get past.
func Test17_1_BillingInventorySaysWhatTheDatabaseRefused(t *testing.T) {
	fixClock(t, now)
	privilege := &pgconn.PgError{Severity: "ERROR", Code: "42501", Message: "permission denied for table subscriptions", Detail: "TEST ONLY detail naming TEST-cus-secret"}
	timeout := &pgconn.PgError{Severity: "ERROR", Code: "57014", Message: "canceling statement due to statement timeout"}
	conflict := &pgconn.PgError{Severity: "ERROR", Code: "40001", Message: "could not serialize access due to concurrent update"}
	missing := &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: `relation "inbox_events" does not exist`}
	for _, tc := range []struct {
		name string
		args []string
		f    fakeSource
		want string
	}{
		{"privilege", nil, fakeSource{recsErr: privilege},
			"read database records: the database refused it: permission denied for table subscriptions (SQLSTATE 42501); " + privilegeHint},
		{"statement timeout", eventArgs, fakeSource{recs: emptyRecords(), events: missedEvents(), receivedErr: timeout},
			"read the billing inbox: the database refused it: canceling statement due to statement timeout (SQLSTATE 57014); the session's statement_timeout or an administrator stopped the statement; " + runAgain},
		{"conflict", []string{"-prices"}, fakeSource{plansErr: conflict},
			"read plans: the database refused it: could not serialize access due to concurrent update (SQLSTATE 40001); it collided with other sessions' changes; " + runAgain},
		{"missing table", eventArgs, fakeSource{recsErr: missing},
			`read database records: the database refused it: relation "inbox_events" does not exist (SQLSTATE 42P01); the database lacks a table, column or function this release uses; check that the URL in database_url_file names the Freedom VPN database, then run fvpn-migrate status from this release`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := inventoryCLI(t, tc.f, tc.args)
			if want := "fvpn-billing-inventory: " + tc.want + "\n"; got != want {
				t.Fatalf("stderr\n%q\nwant\n%q", got, want)
			}
			if strings.Contains(got, "TEST-cus-secret") {
				t.Fatalf("stderr %q repeats the server's detail", got)
			}
		})
	}
}

// Test17_1_BillingInventorySaysWhatAReplayRunQueued checks the words after a
// -replay queue fails: with nothing queued before it, a refusal that changed
// nothing says the command can be run again, one that may have been kept says
// so, and any other error is left as it is; once the run has queued lines
// before it, the words name how many are queued, whatever the failure, and
// never say that nothing was changed.
func Test17_1_BillingInventorySaysWhatAReplayRunQueued(t *testing.T) {
	fixClock(t, now)
	recs := withCheckout()
	recs.Checkouts[checkoutB] = checkout{MemberID: "TEST-member-b", PriceID: "TEST-price", MemberStatus: "pending_payment"}
	subs := []billing.ProviderSubscription{sub("a-replay", "active", checkoutA), sub("b-replay", "active", checkoutB)}
	lock := &pgconn.PgError{Severity: "ERROR", Code: "55P03", Message: "canceling statement due to lock timeout"}
	readOnly := &pgconn.PgError{Severity: "ERROR", Code: "25006", Message: "cannot execute INSERT in a read-only transaction"}
	other := errors.New("TEST ONLY queue failure")
	lockWords := "the database refused it: canceling statement due to lock timeout (SQLSTATE 55P03); it waited the session's lock_timeout for a lock that another session holds"
	readOnlyWords := "the database refused it: cannot execute INSERT in a read-only transaction (SQLSTATE 25006); the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary"
	for _, tc := range []struct {
		name   string
		args   []string
		f      fakeSource
		queued string
		want   string
	}{
		{"first replay waited on a lock", []string{"-replay"}, fakeSource{recs: recs, subs: subs, failAt: map[string]error{"a-replay": lock}},
			"a-replay", "queue replay for a-replay: " + lockWords + "; " + runAgain},
		{"first replay refused by a standby", []string{"-replay"}, fakeSource{recs: recs, subs: subs, failAt: map[string]error{"a-replay": readOnly}},
			"a-replay", "queue replay for a-replay: " + readOnlyWords},
		{"first replay lost", []string{"-replay"}, fakeSource{recs: recs, subs: subs, failAt: map[string]error{"a-replay": io.ErrUnexpectedEOF}},
			"a-replay", "queue replay for a-replay: " + lostWords + "; the replay may or may not be queued; " + rerunReplay},
		{"first replay other error", []string{"-replay"}, fakeSource{recs: recs, subs: subs, failAt: map[string]error{"a-replay": other}},
			"a-replay", "queue replay for a-replay: TEST ONLY queue failure"},
		{"second replay waited on a lock", []string{"-replay"}, fakeSource{recs: recs, subs: subs, failAt: map[string]error{"b-replay": lock}},
			"a-replay,b-replay", "queue replay for b-replay: " + lockWords + "; the replay before it is queued; " + rerunReplay},
		{"second replay other error", []string{"-replay"}, fakeSource{recs: recs, subs: subs, failAt: map[string]error{"b-replay": other}},
			"a-replay,b-replay", "queue replay for b-replay: TEST ONLY queue failure; the replay before it is queued; " + rerunReplay},
		{"first recovery lost", replayEventArgs,
			fakeSource{recs: storedSubscription(), events: missedEvents(), received: map[string]string{}, failAt: map[string]error{"TEST-evt-1": io.ErrUnexpectedEOF}},
			"TEST-evt-1", "queue recovery for TEST-evt-1: " + lostWords + "; the recovery may or may not be queued; " + rerunRecovery},
		{"second recovery refused by a standby", replayEventArgs,
			fakeSource{recs: storedSubscription(), events: missedEvents(), received: map[string]string{}, failAt: map[string]error{"TEST-evt-2": readOnly}},
			"TEST-evt-1,TEST-evt-2", "queue recovery for TEST-evt-2: " + readOnlyWords + "; the recovery before it is queued; " + rerunRecovery},
		{"third recovery lost", replayEventArgs,
			fakeSource{recs: storedSubscription(), events: missedEvents(), received: map[string]string{}, failAt: map[string]error{"TEST-evt-5": io.ErrUnexpectedEOF}},
			"TEST-evt-1,TEST-evt-2,TEST-evt-3,TEST-evt-5", "queue recovery for TEST-evt-5: " + lostWords + "; the 3 recoveries before it are queued; " + rerunRecovery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var queued []string
			tc.f.queued = &queued
			got := inventoryCLI(t, tc.f, tc.args)
			if want := "fvpn-billing-inventory: " + tc.want + "\n"; got != want {
				t.Fatalf("stderr\n%q\nwant\n%q", got, want)
			}
			if strings.Join(queued, ",") != tc.queued {
				t.Fatalf("queued %v, want %s", queued, tc.queued)
			}
			if strings.Count(tc.queued, ",") > 0 && strings.Contains(got, runAgain) {
				t.Fatalf("stderr %q says nothing was changed after earlier lines were queued", got)
			}
		})
	}
}

// TestBILL01_InventoryKeepsStripeWordsBesideDatabaseWords checks that a
// Stripe failure is still said as billing.Words says it, untouched by the
// database words, which only rewrite a database failure.
func TestBILL01_InventoryKeepsStripeWordsBesideDatabaseWords(t *testing.T) {
	err := queueAdvice(&billing.ProviderFailure{Status: 503}, 2, replayWords)
	var stderr bytes.Buffer
	if code := finish(&stderr, err); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if got := stderr.String(); !strings.HasPrefix(got, "fvpn-billing-inventory: Stripe ") || !strings.HasSuffix(got, " (HTTP 503); the 2 replays before it are queued; "+rerunReplay+"\n") {
		t.Fatalf("stderr %q", got)
	}
}
