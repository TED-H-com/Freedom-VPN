package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

const (
	lostWords     = "the connection to the database was lost before it answered"
	runAgain      = "nothing was changed, so the command can be run again"
	noListener    = "a new connection to the database could not be opened: nothing accepts connections at the database address"
	privilegeHint = "the database role lacks that privilege; this command runs as fvpn_control, so check that the URL in database_url_file names that role, then run fvpn-migrate grants from this release"
	lockWords     = "the database refused it: canceling statement due to lock timeout (SQLSTATE 55P03); it waited the session's lock_timeout for a lock that another session holds"
	readOnlyWords = "the database refused it: cannot execute INSERT in a read-only transaction (SQLSTATE 25006); the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary"
	// stopped follows a change that failed or was left without its audit event.
	stopped = "changes printed above this line are done and audited, and the changes after this one were not tried; " +
		"run the command without -withdraw-peer and -disable-route to see where each peer and route now stands"
	// afterChanges follows a failed read once the changes are made.
	afterChanges = "changes printed above this line are done and audited, so " +
		"run the command without -withdraw-peer and -disable-route to see where each peer and route now stands"
	notWritten   = "the change is done in NetBird, but its audit event was not written; " + stopped
	maybeWritten = "the change is done in NetBird, but its audit event may or may not have been written; " + stopped
	testRole     = "fvpn_role_TESTONLY"
	testDatabase = "fvpn_db_TESTONLY"
)

// dropServer is a database server that lets a client sign in and begin a
// transaction, and then breaks the connection when the next statement
// arrives, after the client has sent it. It stands for a connection lost
// while a statement was on its way.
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

// dbStep answers from a fakeNetBird, except the steps it is given: those go
// to the database through a dbSource, or fail with a fixed error.
type dbStep struct {
	*fakeNetBird
	records  func(ctx context.Context, n int) (records, error) // n counts the reads from 1
	isAdmin  func(context.Context, uuid.UUID) (bool, error)
	withdraw func(ctx context.Context, peer string, n int) ([]string, error) // n counts the withdrawals from 1
	write    func(context.Context, audit.Entry) error
	reads    int
	changes  int
}

func (s *dbStep) Records(ctx context.Context) (records, error) {
	s.reads++
	if s.records == nil {
		return s.fakeNetBird.Records(ctx)
	}
	return s.records(ctx, s.reads)
}

func (s *dbStep) IsAdmin(ctx context.Context, id uuid.UUID) (bool, error) {
	if s.isAdmin == nil {
		return s.fakeNetBird.IsAdmin(ctx, id)
	}
	return s.isAdmin(ctx, id)
}

func (s *dbStep) WithdrawPaidGroups(ctx context.Context, peer string) ([]string, error) {
	s.changes++
	if s.withdraw == nil {
		return s.fakeNetBird.WithdrawPaidGroups(ctx, peer)
	}
	return s.withdraw(ctx, peer, s.changes)
}

func (s *dbStep) Audit(ctx context.Context, e audit.Entry) error {
	if s.write == nil {
		return s.fakeNetBird.Audit(ctx, e)
	}
	if _, err := audit.NewEvent(e); err != nil {
		return err
	}
	s.entries = append(s.entries, e)
	return s.write(ctx, e)
}

// fromRead answers the reads before read number n from the fake, and the
// others from read.
func fromRead(f *fakeNetBird, n int, read func(context.Context) (records, error)) func(context.Context, int) (records, error) {
	return func(ctx context.Context, i int) (records, error) {
		if i < n {
			return f.recs, nil
		}
		return read(ctx)
	}
}

// readsFrom is a step whose reads from number n on come from read.
func readsFrom(n int, read func(context.Context) (records, error)) *dbStep {
	f := restored()
	return &dbStep{fakeNetBird: f, records: fromRead(f, n, read)}
}

func refuseRecords(err error) func(context.Context) (records, error) {
	return func(context.Context) (records, error) { return records{}, err }
}

func refuseAdmin(err error) func(context.Context, uuid.UUID) (bool, error) {
	return func(context.Context, uuid.UUID) (bool, error) { return false, err }
}

func refuseAudit(err error) func(context.Context, audit.Entry) error {
	return func(context.Context, audit.Entry) error { return err }
}

func openStep(s *dbStep) opener {
	return func(context.Context, string, bool) (source, func(), error) { return s, func() {}, nil }
}

// inventoryCLI runs the command with args against s and returns what finish
// prints and what the run printed on stdout, failing unless it exits 1.
func inventoryCLI(t *testing.T, s *dbStep, args []string) (stderr, stdout string) {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := finish(&errOut, run(context.Background(), append([]string{"-config", "control.json"}, args...), &out, openStep(s))); code != 1 {
		t.Fatalf("%v: exit %d; want 1 (stderr %q)", args, code, errOut.String())
	}
	return errOut.String(), out.String()
}

// dbStepCase is one database step of the command: the flags that reach it,
// the step that goes to the database, what the command says before the
// failure, and what follows the failure when the connection is lost and when
// no connection could be opened.
type dbStepCase struct {
	name           string
	args           []string
	step           func(dbSource) *dbStep
	prefix         string
	lost, noServer string
	calls          []string // NetBird calls the run made
	printed        int      // lines printed on stdout before the stop
}

func dbStepCases() []dbStepCase {
	both := func(advice string) (string, string) { return advice, advice }
	readLost, readNone := both(runAgain)
	afterLost, afterNone := both(afterChanges)
	return []dbStepCase{
		{name: "records", step: func(d dbSource) *dbStep { return readsFrom(1, d.Records) },
			prefix: "read database records: ", lost: readLost, noServer: readNone},
		{name: "administrator identity", args: withdrawArgs("-withdraw-peer", "fenced"),
			step:   func(d dbSource) *dbStep { return &dbStep{fakeNetBird: restored(), isAdmin: d.IsAdmin} },
			prefix: "read administrator identity: ", lost: readLost, noServer: readNone},
		{name: "records before the changes", args: withdrawArgs("-withdraw-peer", "fenced"),
			step:   func(d dbSource) *dbStep { return readsFrom(1, d.Records) },
			prefix: "read database records: ", lost: readLost, noServer: readNone},
		{name: "audit of a peer withdrawal", args: withdrawArgs("-withdraw-peer", "fenced", "-withdraw-peer", "ghost"),
			step:   func(d dbSource) *dbStep { return &dbStep{fakeNetBird: restored(), write: d.Audit} },
			prefix: "write audit event for peer fenced: ", lost: maybeWritten, noServer: notWritten,
			calls: []string{"read", "withdraw fenced"}},
		{name: "audit of a disabled route", args: withdrawArgs("-disable-route", "exit-ghost", "-disable-route", "exit-old"),
			step:   func(d dbSource) *dbStep { return &dbStep{fakeNetBird: restored(), write: d.Audit} },
			prefix: "write audit event for route exit-ghost: ", lost: maybeWritten, noServer: notWritten,
			calls: []string{"read", "disable exit-ghost"}},
		{name: "records after the changes", args: withdrawArgs("-withdraw-peer", "fenced"),
			step:   func(d dbSource) *dbStep { return readsFrom(2, d.Records) },
			prefix: "after the changes: read database records: ", lost: afterLost, noServer: afterNone,
			calls: []string{"read", "withdraw fenced"}, printed: 1},
	}
}

func dbSourceAt(pool *pgxpool.Pool) dbSource {
	return dbSource{pool: pool, writer: pool, deployment: "TEST-deployment"}
}

// checkRun checks what a stopped run did besides its message: the NetBird
// calls it made and how many lines it printed.
func checkRun(t *testing.T, tc dbStepCase, s *dbStep, stdout string) {
	t.Helper()
	if !slices.Equal(s.calls, tc.calls) {
		t.Fatalf("%s: NetBird calls %v, want %v", tc.name, s.calls, tc.calls)
	}
	if n := strings.Count(stdout, "\n"); n != tc.printed {
		t.Fatalf("%s: printed %d lines, want %d:\n%s", tc.name, n, tc.printed, stdout)
	}
}

// Test17_1_NetBirdInventorySaysWhyAStatementFailed runs each database step of
// the command against a database whose connection breaks once the statement
// is sent, and checks what finish prints: the failure in words in place of
// the driver's text, then what the operator can do. A read before the first
// change changed nothing and can be run again. An audit write after a change
// may or may not be kept, so the words say that the change is done but its
// audit event may be missing, which changes are done, and how to see where
// each peer and route now stands, never that nothing was changed.
func Test17_1_NetBirdInventorySaysWhyAStatementFailed(t *testing.T) {
	d := dbSourceAt(poolAt(t, dropServer(t)))
	for _, tc := range dbStepCases() {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.step(d)
			got, stdout := inventoryCLI(t, s, tc.args)
			if want := "fvpn-netbird-inventory: " + tc.prefix + lostWords + "; " + tc.lost + "\n"; got != want {
				t.Fatalf("stderr\n%q\nwant\n%q", got, want)
			}
			checkRun(t, tc, s, stdout)
		})
	}
}

// TestSEC02_NetBirdInventoryNeverPrintsTheDatabaseAddress checks that a
// statement that could not get a connection, or lost it, is printed without
// the database's address, port, role, database name or password, which the
// driver's own text names together; and that an audit write that never
// reached the database says its event was not written.
func TestSEC02_NetBirdInventoryNeverPrintsTheDatabaseAddress(t *testing.T) {
	for _, server := range []struct {
		name  string
		addr  func(*testing.T) string
		words string
		lost  bool
	}{
		{"nothing listens", closedAddress, noListener, false},
		{"connection lost", dropServer, lostWords, true},
	} {
		t.Run(server.name, func(t *testing.T) {
			addr := server.addr(t)
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				t.Fatal(err)
			}
			d := dbSourceAt(poolAt(t, addr))
			for _, tc := range dbStepCases() {
				s := tc.step(d)
				got, stdout := inventoryCLI(t, s, tc.args)
				advice := tc.noServer
				if server.lost {
					advice = tc.lost
				}
				if want := "fvpn-netbird-inventory: " + tc.prefix + server.words + "; " + advice + "\n"; got != want {
					t.Fatalf("%s: stderr\n%q\nwant\n%q", tc.name, got, want)
				}
				checkRun(t, tc, s, stdout)
				for _, leak := range []string{addr, ":" + port, "127.0.0.1", testRole, testDatabase, "TEST-ONLY-password", "user=", "unexpected EOF", "dial"} {
					if strings.Contains(got, leak) {
						t.Fatalf("%s: stderr %q names %q", tc.name, got, leak)
					}
				}
			}
		})
	}
}

// Test17_1_NetBirdInventorySaysWhatTheDatabaseRefused checks the words for a
// refusal or a failure at each step: what the server said and its SQLSTATE,
// what the code means for a command that runs as fvpn_control, and what the
// operator can do. Only a step before the first change says the command can
// be run again. A change that fails says which changes are done; when its
// audit write fails too, both failures are said in words.
func Test17_1_NetBirdInventorySaysWhatTheDatabaseRefused(t *testing.T) {
	privilege := &pgconn.PgError{Severity: "ERROR", Code: "42501", Message: "permission denied for table member_devices", Detail: "TEST ONLY detail naming TEST-secret-row"}
	auditPrivilege := &pgconn.PgError{Severity: "ERROR", Code: "42501", Message: "permission denied for table audit_events", Detail: "TEST ONLY detail naming TEST-secret-row"}
	lock := &pgconn.PgError{Severity: "ERROR", Code: "55P03", Message: "canceling statement due to lock timeout"}
	readOnly := &pgconn.PgError{Severity: "ERROR", Code: "25006", Message: "cannot execute INSERT in a read-only transaction"}
	unconfirmed := &netbird.Error{Kind: netbird.Unconfirmed}
	for _, tc := range []struct {
		name    string
		args    []string
		step    func() *dbStep
		want    string
		calls   []string
		entries []api.AuditEventResult
	}{
		{"records refused for lack of a privilege", nil,
			func() *dbStep { return readsFrom(1, refuseRecords(privilege)) },
			"read database records: the database refused it: permission denied for table member_devices (SQLSTATE 42501); " + privilegeHint,
			nil, nil},
		{"administrator check waited on a lock", withdrawArgs("-withdraw-peer", "fenced"),
			func() *dbStep { return &dbStep{fakeNetBird: restored(), isAdmin: refuseAdmin(lock)} },
			"read administrator identity: " + lockWords + "; " + runAgain,
			nil, nil},
		{"audit refused by a server that takes no changes", withdrawArgs("-withdraw-peer", "fenced", "-disable-route", "exit-old"),
			func() *dbStep { return &dbStep{fakeNetBird: restored(), write: refuseAudit(readOnly)} },
			"write audit event for peer fenced: " + readOnlyWords + "; " + notWritten,
			[]string{"read", "withdraw fenced"}, []api.AuditEventResult{api.AuditEventResultSucceeded}},
		{"audit failed for another reason", withdrawArgs("-disable-route", "exit-old"),
			func() *dbStep {
				return &dbStep{fakeNetBird: restored(), write: refuseAudit(errors.New("TEST ONLY audit insert failed"))}
			},
			"write audit event for route exit-old: TEST ONLY audit insert failed; " + notWritten,
			[]string{"read", "disable exit-old"}, []api.AuditEventResult{api.AuditEventResultSucceeded}},
		{"withdrawal waited on the adapter lock", withdrawArgs("-withdraw-peer", "fenced", "-withdraw-peer", "ghost"),
			func() *dbStep { f := restored(); f.withdrawErr = lock; return &dbStep{fakeNetBird: f} },
			"withdraw peer fenced: " + lockWords + "; " + stopped,
			[]string{"read", "withdraw fenced"}, []api.AuditEventResult{api.AuditEventResultFailed}},
		{"withdrawal waited on the adapter lock and its audit write was refused", withdrawArgs("-withdraw-peer", "fenced"),
			func() *dbStep {
				f := restored()
				f.withdrawErr = lock
				return &dbStep{fakeNetBird: f, write: refuseAudit(auditPrivilege)}
			},
			"withdraw peer fenced: " + lockWords + "; " + stopped + "\n" +
				"write audit event for peer fenced: the database refused it: permission denied for table audit_events (SQLSTATE 42501); " + privilegeHint +
				"; the audit event of this failed change was not written",
			[]string{"read", "withdraw fenced"}, []api.AuditEventResult{api.AuditEventResultFailed}},
		{"withdrawal and its audit write both lost", withdrawArgs("-withdraw-peer", "fenced"),
			func() *dbStep {
				f := restored()
				f.withdrawErr = io.ErrUnexpectedEOF
				return &dbStep{fakeNetBird: f, write: refuseAudit(io.ErrUnexpectedEOF)}
			},
			"withdraw peer fenced: " + lostWords + "; " + stopped + "\n" +
				"write audit event for peer fenced: " + lostWords + "; the audit event of this failed change may or may not have been written",
			[]string{"read", "withdraw fenced"}, []api.AuditEventResult{api.AuditEventResultFailed}},
		{"unconfirmed route and a refused audit write", withdrawArgs("-disable-route", "exit-old"),
			func() *dbStep {
				f := restored()
				f.disableErr = unconfirmed
				return &dbStep{fakeNetBird: f, write: refuseAudit(auditPrivilege)}
			},
			"disable route exit-old: " + netbird.Words(unconfirmed) + "; " + stopped + "\n" +
				"write audit event for route exit-old: the database refused it: permission denied for table audit_events (SQLSTATE 42501); " + privilegeHint +
				"; the audit event of this failed change was not written",
			[]string{"read", "disable exit-old"}, []api.AuditEventResult{api.AuditEventResultFailed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.step()
			got, stdout := inventoryCLI(t, s, tc.args)
			if want := "fvpn-netbird-inventory: " + tc.want + "\n"; got != want {
				t.Fatalf("stderr\n%q\nwant\n%q", got, want)
			}
			if stdout != "" {
				t.Fatalf("stdout %q", stdout)
			}
			if !slices.Equal(s.calls, tc.calls) {
				t.Fatalf("NetBird calls %v, want %v", s.calls, tc.calls)
			}
			var results []api.AuditEventResult
			for _, e := range s.entries {
				results = append(results, e.Result)
			}
			if !slices.Equal(results, tc.entries) {
				t.Fatalf("audit results %v, want %v", results, tc.entries)
			}
			for _, leak := range []string{"TEST-secret-row", "unexpected EOF", "ERROR:"} {
				if strings.Contains(got, leak) {
					t.Fatalf("stderr %q repeats %q", got, leak)
				}
			}
		})
	}
}

// Test17_1_AuditFailureKeepsTheDatabaseError checks that an audit write that
// failed, though said in words, still carries the database's own error, so a
// caller can tell what the database answered.
func Test17_1_AuditFailureKeepsTheDatabaseError(t *testing.T) {
	readOnly := &pgconn.PgError{Severity: "ERROR", Code: "25006", Message: "cannot execute INSERT in a read-only transaction"}
	for _, aerr := range []error{readOnly, io.ErrUnexpectedEOF} {
		s := &dbStep{fakeNetBird: restored(), write: refuseAudit(aerr)}
		err := run(context.Background(), withdrawArgs("-withdraw-peer", "fenced"), &bytes.Buffer{}, openStep(s))
		if !errors.Is(err, aerr) {
			t.Fatalf("err = %v, want it to carry %v", err, aerr)
		}
	}
}

// Test17_1_NetBirdInventoryRunStoppedHalfway checks a run whose second
// withdrawal loses the database connection after the first is done: it says
// which withdrawal failed, that the one printed above is done and audited,
// and how to see where each peer stands; and the same command run again is
// refused whole, changing nothing, because the first peer has left every
// paid group.
func Test17_1_NetBirdInventoryRunStoppedHalfway(t *testing.T) {
	f := restored()
	s := &dbStep{fakeNetBird: f, withdraw: func(ctx context.Context, peer string, n int) ([]string, error) {
		if n == 2 {
			f.calls = append(f.calls, "withdraw "+peer)
			return nil, io.ErrUnexpectedEOF
		}
		return f.WithdrawPaidGroups(ctx, peer)
	}}
	args := withdrawArgs("-withdraw-peer", "fenced", "-withdraw-peer", "ghost")
	got, stdout := inventoryCLI(t, s, args)
	if want := "fvpn-netbird-inventory: withdraw peer ghost: " + lostWords + "; " + stopped + "\n"; got != want {
		t.Fatalf("stderr\n%q\nwant\n%q", got, want)
	}
	if want := `{"withdrawn":{"peer_id":"fenced","paid_groups":["` + paidA + `"]}}` + "\n"; stdout != want {
		t.Fatalf("stdout\n%s\nwant\n%s", stdout, want)
	}
	if strings.Contains(got, runAgain) {
		t.Fatalf("stderr %q says nothing was changed after a change", got)
	}

	f.calls = nil
	err := run(context.Background(), append([]string{"-config", "control.json"}, args...), &bytes.Buffer{}, openStep(s))
	if err == nil || !strings.HasPrefix(err.Error(), "nothing was changed: peer fenced ") {
		t.Fatalf("second run: %v, want it refused whole", err)
	}
	if !slices.Equal(f.calls, []string{"read"}) {
		t.Fatalf("second run made NetBird calls %v", f.calls)
	}
}

// blockedNetBird is a NetBird client whose server holds every request until
// the request's context ends. arrived receives once per request.
func blockedNetBird(t *testing.T) (*netbird.Client, <-chan struct{}) {
	t.Helper()
	arrived := make(chan struct{}, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	token := filepath.Join(t.TempDir(), "netbird.token")
	if err := os.WriteFile(token, []byte("TEST ONLY synthetic token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := netbird.New(netbird.Config{BaseURL: srv.URL + "/api", DeploymentID: "TEST-deployment", Token: netbird.TokenFile(token),
		Bindings: netbird.NewMemoryBindingStore(), AllowInsecureHTTP: true, Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return c, arrived
}

// netbirdStep reads NetBird through the real client and the records from
// fixed rows.
type netbirdStep struct {
	dbSource
	recs records
}

func (s netbirdStep) Records(context.Context) (records, error) { return s.recs, nil }

// Test17_1_NetBirdInventorySaysWhichSideRanOutOfTime checks that a NetBird
// call that ran out of the command's time, or was stopped, says so in words
// and is never taken for a database statement, which the context's own error
// would otherwise be; a change, which also waits on the database for the
// adapter lock and the bindings, names both.
func Test17_1_NetBirdInventorySaysWhichSideRanOutOfTime(t *testing.T) {
	c, arrived := blockedNetBird(t)
	src := netbirdStep{dbSource: dbSource{client: c, deployment: "TEST-deployment"}}
	open := func(context.Context, string, bool) (source, func(), error) { return src, func() {}, nil }

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	err := run(ctx, []string{"-config", "control.json"}, &bytes.Buffer{}, open)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the context's deadline inside", err)
	}
	var stderr bytes.Buffer
	if code := finish(&stderr, err); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if want := "fvpn-netbird-inventory: read NetBird peers and routes: the command's time ran out before NetBird answered\n"; stderr.String() != want {
		t.Fatalf("stderr\n%q\nwant\n%q", stderr.String(), want)
	}

	for len(arrived) > 0 {
		<-arrived
	}
	ctx, cancel = context.WithCancel(context.Background())
	go func() { <-arrived; cancel() }()
	err = run(ctx, []string{"-config", "control.json"}, &bytes.Buffer{}, open)
	cancel()
	stderr.Reset()
	if code := finish(&stderr, err); code != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("exit %d, err %v", code, err)
	}
	if want := "fvpn-netbird-inventory: read NetBird peers and routes: the command was stopped before NetBird answered\n"; stderr.String() != want {
		t.Fatalf("stderr\n%q\nwant\n%q", stderr.String(), want)
	}

	for _, change := range []struct {
		name string
		call func(context.Context) error
	}{
		{"withdraw peer TEST-peer", func(ctx context.Context) error { _, err := src.WithdrawPaidGroups(ctx, "TEST-peer"); return err }},
		{"disable route TEST-route", func(ctx context.Context) error { _, err := src.DisableRoute(ctx, "TEST-route"); return err }},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		err := change.call(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: err = %v", change.name, err)
		}
		stderr.Reset()
		if code := finish(&stderr, changeError(change.name, err)); code != 1 {
			t.Fatalf("%s: exit %d", change.name, code)
		}
		if want := "fvpn-netbird-inventory: " + change.name + ": the command's time ran out before NetBird or the database answered; " + stopped + "\n"; stderr.String() != want {
			t.Fatalf("stderr\n%q\nwant\n%q", stderr.String(), want)
		}
	}
}

// Test17_1_OutOfTimeLeavesOtherErrorsAlone checks that only the context's own
// error is put in words: a driver error that wraps it is the database's, and
// says so through db.StatementWordsIn, and any other error is returned as it
// is.
func Test17_1_OutOfTimeLeavesOtherErrorsAlone(t *testing.T) {
	wrapped := fmt.Errorf("TEST ONLY driver: %w", context.DeadlineExceeded)
	nb := &netbird.Error{Kind: netbird.Unavailable}
	for _, err := range []error{nil, wrapped, nb, io.ErrUnexpectedEOF} {
		if got := outOfTime(err, "NetBird"); got != err {
			t.Errorf("outOfTime(%v) = %v, want it as it is", err, got)
		}
	}
	if got := db.StatementWordsIn(wrapped.Error(), wrapped, role); got != "TEST ONLY driver: the command's time ran out before the database answered" {
		t.Errorf("wrapped deadline said as %q", got)
	}
	for _, err := range []error{context.DeadlineExceeded, context.Canceled} {
		got := outOfTime(err, "NetBird")
		if !errors.Is(got, err) {
			t.Errorf("outOfTime(%v) lost the context's error", err)
		}
		if words := db.StatementWordsIn(got.Error(), got, role); words != got.Error() {
			t.Errorf("outOfTime(%v) taken for a database statement: %q", err, words)
		}
		if errors.Is(got, context.DeadlineExceeded) == errors.Is(got, context.Canceled) {
			t.Errorf("outOfTime(%v) matches both or neither context error", err)
		}
	}
}
