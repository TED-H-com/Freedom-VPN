package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
)

const (
	lostWords    = "the connection to the database was lost before it answered"
	runAgain     = "nothing was changed, so the command can be run again"
	noListener   = "a new connection to the database could not be opened: nothing accepts connections at the database address"
	testRole     = "fvpn_role_TESTONLY"
	testDatabase = "fvpn_db_TESTONLY"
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

// serviceAt builds the usage service on a pool that connects to addr.
func serviceAt(t *testing.T, addr string) *usage.Service {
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
	fix := usagetest.New(t)
	ps := usage.NewProviderSigner(fix.Provider)
	svc, err := usage.NewService(usage.Config{Pool: pool, Signer: ps, LedgerEpochSigner: ps})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// usageStatement is a subcommand that reaches the database, the step its
// first statement after BEGIN names, and what it says when its connection is
// lost after a change may have been sent: empty for a read, which can simply
// be run again.
type usageStatement struct {
	args         []string
	step, unsure string
}

// usageAdminStatements is every subcommand that reaches the database.
func usageAdminStatements() []usageStatement {
	actor, member, event := uuid.NewString(), uuid.NewString(), uuid.NewString()
	return []usageStatement{
		{[]string{"freeze", "--actor", actor, "--reason", "TEST ONLY"}, "usage: lock ledger state for freeze: usage: lock ledger state in tx: ", freezeUnsure},
		{[]string{"begin-recovery", "--actor", actor, "--reason", "TEST ONLY"}, "usage: lock ledger state: usage: lock ledger state in tx: ", beginUnsure},
		{[]string{"recovery-status"}, "usage: read ledger state in tx: ", ""},
		{[]string{"complete-recovery", "--actor", actor}, "usage: lock ledger state in tx: ", completeUnsure},
		{[]string{"complete-recovery", "--actor", actor, "--wait", "1h"}, "usage: lock ledger state in tx: ", completeUnsure},
		{[]string{"hold-worker", "--actor", actor, "--reason", "TEST ONLY"}, "usage: lock worker hold: ", holdUnsure},
		{[]string{"release-worker", "--actor", actor}, "usage: lock worker hold: ", releaseUnsure},
		{[]string{"adjust", "--member-id", member, "--period", "2026-12", "--upload-bytes", "-5", "--actor", actor, "--reason", "TEST ONLY"}, "usage: check member existence: ", adjustUnsure},
		{[]string{"drill-down", "--member-id", member, "--period", "2026-12"}, "DEPENDENCY_UNAVAILABLE: usage ledger database unavailable: ", ""},
		{[]string{"rebuild-projection", "--actor", actor, "--reason", "TEST ONLY"}, "usage: lock projection rebuild queue: ", rebuildUnsure},
		{[]string{"rebuild-projection", "--actor", actor, "--reason", "TEST ONLY", "--wait", "1h"}, "usage: lock projection rebuild queue: ", rebuildUnsure},
		{[]string{"projection-rebuild-status", "--event-id", event}, "usage: read projection rebuild: ", ""},
	}
}

// Test17_1_UsageAdminSaysWhyAStatementFailed runs every subcommand against a
// database whose connection breaks once the statement is sent, and checks
// what finish prints: the failure in words in place of the driver's text, and
// then what the operator can do. A read can be run again. A change may or may
// not be kept, so the message says how to tell, or that running the same
// command again is safe, and never that nothing was changed.
func Test17_1_UsageAdminSaysWhyAStatementFailed(t *testing.T) {
	svc := serviceAt(t, dropServer(t))
	for _, tc := range usageAdminStatements() {
		t.Run(tc.args[0], func(t *testing.T) {
			advice := tc.unsure
			if advice == "" {
				advice = runAgain
			}
			var stdout, stderr bytes.Buffer
			code := finish(&stderr, Run(context.Background(), svc, tc.args, &stdout))
			if want := "fvpn-usage-admin: " + tc.step + lostWords + "; " + advice + "\n"; code != 1 || stderr.String() != want {
				t.Fatalf("exit %d, stderr\n%q\nwant exit 1, stderr\n%q", code, stderr.String(), want)
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout %q after a failed statement", stdout.String())
			}
			if tc.unsure != "" && strings.Contains(stderr.String(), runAgain) {
				t.Fatalf("stderr %q says nothing was changed after a change may have been sent", stderr.String())
			}
		})
	}
}

// TestSEC02_UsageAdminNeverPrintsTheDatabaseAddress checks that a statement
// that could not get a connection, or lost it, is printed without the
// database's address, port, role, database name or password, which the
// driver's own text names together, and that every subcommand says the
// statement can be run again when no connection could be opened.
func TestSEC02_UsageAdminNeverPrintsTheDatabaseAddress(t *testing.T) {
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
			if _, err := strconv.Atoi(port); err != nil {
				t.Fatal(err)
			}
			svc := serviceAt(t, addr)
			for _, tc := range usageAdminStatements() {
				var stderr bytes.Buffer
				err := Run(context.Background(), svc, tc.args, io.Discard)
				if finish(&stderr, err) != 1 {
					t.Fatalf("%v: exit status not 1; stderr %q", tc.args, stderr.String())
				}
				got := stderr.String()
				if !strings.Contains(got, ": "+server.words+"; ") {
					t.Fatalf("%v: stderr %q lacks %q", tc.args, got, server.words)
				}
				if server.name == "nothing listens" && !strings.HasSuffix(got, ": "+noListener+"; "+runAgain+"\n") {
					t.Fatalf("%v: stderr %q; nothing reached the database, so it can be run again", tc.args, got)
				}
				for _, leak := range []string{addr, ":" + port, "127.0.0.1", testRole, testDatabase, "TEST-ONLY-password", "user=", "unexpected EOF", "dial"} {
					if strings.Contains(got, leak) {
						t.Fatalf("%v: stderr %q names %q", tc.args, got, leak)
					}
				}
			}
		})
	}
}
