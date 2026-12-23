package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	lostWords  = "the connection to the database was lost before it answered"
	runAgain   = "nothing was changed, so the command can be run again"
	setUnsure  = "the override may or may not be recorded, so run list for the member before you set it again"
	lockWords  = "the database refused it: canceling statement due to lock timeout (SQLSTATE 55P03); it waited the session's lock_timeout for a lock that another session holds"
	retryWords = "the database refused it: could not serialize access due to concurrent update (SQLSTATE 40001); it collided with other sessions' changes"
)

func refused(code, msg string) error {
	return &pgconn.PgError{Severity: "ERROR", Code: code, Message: msg}
}

// Test17_1_FupAdminSaysWhyAStatementFailed runs each command against a store
// whose statement fails, and checks what finish prints: the failure in words
// in place of the driver's text, and then what the operator can do. A read,
// and a statement the database refused without changing anything, can be run
// again. A change whose connection was lost may or may not be recorded, so
// the message says how to find out. A failure after the change is recorded
// says to recompute and never that nothing was changed.
func Test17_1_FupAdminSaysWhyAStatementFailed(t *testing.T) {
	lost := func(what string) error { return fmt.Errorf("%s: %w", what, io.ErrUnexpectedEOF) }
	for _, tc := range []struct {
		name  string
		args  func(h *harness) []string
		fail  func(s *fakeStore)
		want  string
		wants []string
	}{
		{
			name: "admins lost",
			args: func(*harness) []string { return []string{"admins"} },
			fail: func(s *fakeStore) { s.adminsErr = lost("read administrator identities") },
			want: "read administrator identities: " + lostWords + "; " + runAgain,
		},
		{
			name: "admins lacks a privilege",
			args: func(*harness) []string { return []string{"admins"} },
			fail: func(s *fakeStore) {
				s.adminsErr = fmt.Errorf("read administrator identities: %w", refused("42501", "permission denied for table admin_identities"))
			},
			want: "read administrator identities: the database refused it: permission denied for table admin_identities (SQLSTATE 42501); " +
				"the database role lacks that privilege; this command runs as fvpn_control, so check that the URL in database_url_file names that role, " +
				"then run fvpn-migrate grants from this release",
		},
		{
			name: "list member lost",
			args: func(h *harness) []string { return []string{"list", "-member", h.member.String()} },
			fail: func(s *fakeStore) { s.memberErr = lost("read member") },
			want: "read member: " + lostWords + "; " + runAgain,
		},
		{
			name: "list overrides waited on a lock",
			args: func(h *harness) []string { return []string{"list", "-member", h.member.String()} },
			fail: func(s *fakeStore) {
				s.overridesErr = fmt.Errorf("read overrides: %w", refused("55P03", "canceling statement due to lock timeout"))
			},
			want: "read overrides: " + lockWords + "; " + runAgain,
		},
		{
			name: "set administrator check lost",
			args: setArgs,
			fail: func(s *fakeStore) { s.isAdminErr = lost("read administrator identity") },
			want: "read administrator identity: " + lostWords + "; " + runAgain,
		},
		{
			name: "set overrides lost",
			args: setArgs,
			fail: func(s *fakeStore) { s.overridesErr = lost("read overrides") },
			want: "read overrides: " + lostWords + "; " + runAgain,
		},
		{
			name: "set lost",
			args: setArgs,
			fail: func(s *fakeStore) { s.setErr = lost("fup: insert override") },
			want: "fup: insert override: " + lostWords + "; " + setUnsure,
		},
		{
			name: "set collided",
			args: setArgs,
			fail: func(s *fakeStore) {
				s.setErr = fmt.Errorf("fup: insert override: %w", refused("40001", "could not serialize access due to concurrent update"))
			},
			want: "fup: insert override: " + retryWords + "; " + runAgain,
		},
		{
			name: "set on a standby",
			args: setArgs,
			fail: func(s *fakeStore) {
				s.setErr = fmt.Errorf("fup: insert override: %w", refused("25006", "cannot execute INSERT in a read-only transaction"))
			},
			want: "fup: insert override: the database refused it: cannot execute INSERT in a read-only transaction (SQLSTATE 25006); " +
				"the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary",
		},
		{
			name: "set recorded, recompute lost",
			args: setArgs,
			fail: func(s *fakeStore) { s.evalErr = recomputeFailed(lost("fup: read usage snapshot")) },
			wants: []string{"is recorded, but recomputing the member's fair-use state failed: fup: read usage snapshot: " + lostWords +
				"; run recompute for this member to apply it\n"},
		},
		{
			name: "revoke lost",
			args: func(h *harness) []string {
				return []string{"revoke", "-member", h.member.String(), "-override", h.admin.String(), "-actor", h.admin.String(), "-reason", "done"}
			},
			fail: func(s *fakeStore) { s.revokeErr = lost("fup: update override revocation") },
			want: "fup: update override revocation: " + lostWords +
				"; the revocation may or may not be recorded, so run list for the member to see whether the override is revoked",
		},
		{
			name: "revoke recorded, recompute lost",
			args: func(h *harness) []string {
				return []string{"revoke", "-member", h.member.String(), "-override", h.admin.String(), "-actor", h.admin.String(), "-reason", "done"}
			},
			fail: func(s *fakeStore) { s.revokeErr = recomputeFailed(lost("fup: read usage snapshot")) },
			wants: []string{"is revoked, but recomputing the member's fair-use state failed: fup: read usage snapshot: " + lostWords +
				"; run recompute for this member to apply the revocation\n"},
		},
		{
			name: "recompute lost",
			args: func(h *harness) []string {
				return []string{"recompute", "-member", h.member.String(), "-actor", h.admin.String()}
			},
			fail: func(s *fakeStore) { s.recomputeErr = lost("fup: read usage snapshot") },
			want: "fup: read usage snapshot: " + lostWords + "; the recompute may or may not have finished; running recompute again is safe",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness()
			tc.fail(h.store)
			var stderr bytes.Buffer
			code := finish(&stderr, h.run(tc.args(h)...))
			if code != 1 {
				t.Fatalf("exit %d; want 1; stderr %q", code, stderr.String())
			}
			got := stderr.String()
			if tc.want != "" && got != "fvpn-fup-admin: "+tc.want+"\n" {
				t.Fatalf("stderr\n%q\nwant\n%q", got, "fvpn-fup-admin: "+tc.want+"\n")
			}
			for _, w := range tc.wants {
				if !strings.Contains(got, w) {
					t.Fatalf("stderr %q lacks %q", got, w)
				}
			}
			if tc.wants != nil && strings.Contains(got, runAgain) {
				t.Fatalf("stderr %q says nothing was changed after the change was recorded", got)
			}
			if strings.Contains(got, "unexpected EOF") {
				t.Fatalf("stderr %q repeats the driver's text", got)
			}
		})
	}
}

func setArgs(h *harness) []string {
	return []string{"set", "-member", h.member.String(), "-actor", h.admin.String(), "-down-bps", "50000000", "-up-bps", "20000000",
		"-priority", "1", "-for", "1h", "-reason", "support case"}
}

// TestSEC02_FupAdminNeverPrintsTheDatabaseAddress checks that a failed
// statement whose driver error names the database's address, role and
// database is printed without them.
func TestSEC02_FupAdminNeverPrintsTheDatabaseAddress(t *testing.T) {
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
	reset := &net.OpError{Op: "read", Net: "tcp", Source: &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 50000},
		Addr: &net.TCPAddr{IP: net.ParseIP("192.0.2.20"), Port: 5432}, Err: syscall.ECONNRESET}
	for _, tc := range []struct {
		name string
		fail func(s *fakeStore)
		want string
	}{
		{"new connection", func(s *fakeStore) { s.memberErr = fmt.Errorf("read member: %w", cerr) },
			"fvpn-fup-admin: read member: a new connection to the database could not be opened: nothing accepts connections at the database address; " + runAgain + "\n"},
		{"connection reset", func(s *fakeStore) { s.overridesErr = fmt.Errorf("read overrides: %w", reset) },
			"fvpn-fup-admin: read overrides: " + lostWords + "; " + runAgain + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness()
			tc.fail(h.store)
			var stderr bytes.Buffer
			if code := finish(&stderr, h.run("list", "-member", h.member.String())); code != 1 || stderr.String() != tc.want {
				t.Fatalf("exit %d, stderr\n%q\nwant\n%q", code, stderr.String(), tc.want)
			}
			for _, leak := range []string{addr, ":" + port, "127.0.0.1", "192.0.2.", "fvpn_role_TESTONLY", "fvpn_db_TESTONLY", "TEST-ONLY-password", "user="} {
				if strings.Contains(stderr.String(), leak) {
					t.Fatalf("stderr %q names %q", stderr.String(), leak)
				}
			}
		})
	}
}
