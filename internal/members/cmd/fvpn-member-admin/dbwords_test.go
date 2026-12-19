package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	lostWords = "the connection to the database was lost before it answered"
	runAgain  = "nothing was changed, so the command can be run again"
)

func refused(code, msg string) error {
	return &pgconn.PgError{Severity: "ERROR", Code: code, Message: msg}
}

// Test17_1_MemberAdminSaysWhyAStatementFailed runs each command against a
// store whose statement fails, and checks what finish prints: the failure in
// words in place of the driver's text, and then what the operator can do. A
// read, and a close the database refused without changing anything, can be
// run again. A close whose connection was lost may or may not have closed the
// account, and the message says running it again is safe.
func Test17_1_MemberAdminSaysWhyAStatementFailed(t *testing.T) {
	lost := func(what string) error { return fmt.Errorf("%s: %w", what, io.ErrUnexpectedEOF) }
	for _, tc := range []struct {
		name string
		args func(f *fixture) []string
		fail func(s *fakeStore)
		want string
	}{
		{
			name: "admins lost",
			args: func(*fixture) []string { return []string{"admins"} },
			fail: func(s *fakeStore) { s.adminsErr = lost("read administrator identities") },
			want: "read administrator identities: " + lostWords + "; " + runAgain,
		},
		{
			name: "show on an unmigrated database",
			args: func(f *fixture) []string { return []string{"show", "-member", f.member.String()} },
			fail: func(s *fakeStore) {
				s.memberErr = fmt.Errorf("read member: %w", refused("42P01", `relation "members" does not exist`))
			},
			want: `read member: the database refused it: relation "members" does not exist (SQLSTATE 42P01); ` +
				"the database lacks a table, column or function this release uses; check that the URL in database_url_file names the Freedom VPN database, " +
				"then run fvpn-migrate status from this release",
		},
		{
			name: "close administrator check lost",
			args: func(f *fixture) []string { return f.closeArgs() },
			fail: func(s *fakeStore) { s.isAdminErr = lost("read administrator identity") },
			want: "read administrator identity: " + lostWords + "; " + runAgain,
		},
		{
			name: "close member read lost",
			args: func(f *fixture) []string { return f.closeArgs() },
			fail: func(s *fakeStore) { s.memberErr = lost("read member") },
			want: "read member: " + lostWords + "; " + runAgain,
		},
		{
			name: "close lost",
			args: func(f *fixture) []string { return f.closeArgs() },
			fail: func(s *fakeStore) { s.closeErr = io.ErrUnexpectedEOF },
			want: lostWords + "; the account may or may not be closed; running the same close again is safe, " +
				"because it closes the account or says it was already closed",
		},
		{
			name: "close waited on a lock",
			args: func(f *fixture) []string { return f.closeArgs() },
			fail: func(s *fakeStore) { s.closeErr = refused("55P03", "canceling statement due to lock timeout") },
			want: "the database refused it: canceling statement due to lock timeout (SQLSTATE 55P03); " +
				"it waited the session's lock_timeout for a lock that another session holds; " + runAgain,
		},
		{
			name: "close on a standby",
			args: func(f *fixture) []string { return f.closeArgs() },
			fail: func(s *fakeStore) { s.closeErr = refused("25006", "cannot execute UPDATE in a read-only transaction") },
			want: "the database refused it: cannot execute UPDATE in a read-only transaction (SQLSTATE 25006); " +
				"the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			tc.fail(f.store)
			var stderr bytes.Buffer
			code := finish(&stderr, f.run(tc.args(f)...))
			if want := "fvpn-member-admin: " + tc.want + "\n"; code != 1 || stderr.String() != want {
				t.Fatalf("exit %d, stderr\n%q\nwant exit 1, stderr\n%q", code, stderr.String(), want)
			}
		})
	}
}

// TestSEC02_MemberAdminNeverPrintsTheDatabaseAddress checks that a new
// connection that could not be opened is printed without the database's
// address, role and database, which the driver's text names.
func TestSEC02_MemberAdminNeverPrintsTheDatabaseAddress(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := closed.Addr().String()
	_, port, _ := net.SplitHostPort(addr)
	closed.Close()
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT"} {
		t.Setenv(name, "")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, cerr := pgconn.Connect(ctx, "postgres://fvpn_role_TESTONLY:TEST-ONLY-password@"+addr+"/fvpn_db_TESTONLY?sslmode=disable")
	if cerr == nil {
		_ = conn.Close(context.Background())
		t.Fatal("the connection opened")
	}
	f := newFixture()
	f.store.memberErr = fmt.Errorf("read member: %w", cerr)
	var stderr bytes.Buffer
	want := "fvpn-member-admin: read member: a new connection to the database could not be opened: nothing accepts connections at the database address; " + runAgain + "\n"
	if code := finish(&stderr, f.run("show", "-member", f.member.String())); code != 1 || stderr.String() != want {
		t.Fatalf("exit %d, stderr\n%q\nwant\n%q", code, stderr.String(), want)
	}
	for _, leak := range []string{addr, ":" + port, "127.0.0.1", "fvpn_role_TESTONLY", "fvpn_db_TESTONLY", "TEST-ONLY-password", "user="} {
		if strings.Contains(stderr.String(), leak) {
			t.Fatalf("stderr %q names %q", stderr.String(), leak)
		}
	}
}
