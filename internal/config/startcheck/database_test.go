package startcheck

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/jackc/pgx/v5/pgproto3"
)

func clearPGEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSSLROOTCERT", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT", "PGTARGETSESSIONATTRS"} {
		t.Setenv(name, "")
	}
}

// readyPostgres accepts one connection on host and answers its startup as a
// server that needs no password, then waits for the client to leave.
func readyPostgres(t *testing.T, host string) string {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		backend := pgproto3.NewBackend(conn, conn)
		if _, err := backend.ReceiveStartupMessage(); err != nil {
			return
		}
		backend.Send(&pgproto3.AuthenticationOk{})
		backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
		if backend.Flush() != nil {
			return
		}
		for {
			if _, err := backend.Receive(); err != nil {
				return
			}
		}
	}()
	return ln.Addr().String()
}

func writeURL(t *testing.T, dsn string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "database-url")
	if err := os.WriteFile(path, []byte(dsn+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestSEC02_DatabaseCheckConnectsOnceAndNamesWhyNot connects with the URL file
// a start reads: a ready server passes, an address with nothing listening
// fails in words, an unreadable file skips, and nothing printed repeats the URL.
func TestSEC02_DatabaseCheckConnectsOnceAndNamesWhyNot(t *testing.T) {
	clearPGEnv(t)
	ready := Database(context.Background(), writeURL(t, "postgres://fvpn_worker:TEST-ONLY-password@"+readyPostgres(t, "127.0.0.1")+"/fvpn?sslmode=disable"))
	if ready.Setting != "database" || ready.Err != nil || ready.Skip != "" || ready.Note != "" {
		t.Fatalf("ready server: %+v", ready)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()
	refused := Database(context.Background(), writeURL(t, "postgres://fvpn_worker:TEST-ONLY-password@"+closed+"/fvpn?sslmode=disable"))
	skipped := Database(context.Background(), filepath.Join(t.TempDir(), "absent"))
	var out bytes.Buffer
	failed, err := Write(&out, "fvpn-test", []Result{ready, refused, skipped}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "fvpn-test configuration check\n" +
		"ok    database\n" +
		"FAIL  database: nothing accepts connections at the database address\n" +
		"skip  database: database_url_file did not pass its check\n" +
		"1 of 2 checks failed; fvpn-test does not start until they pass.\n"
	if failed != 1 || out.String() != want {
		t.Fatalf("failed = %d, output:\n%s\nwant:\n%s", failed, out.String(), want)
	}
	if strings.Contains(out.String(), "TEST-ONLY-password") || strings.Contains(out.String(), closed) {
		t.Fatalf("output repeats the database URL:\n%s", out.String())
	}
}

// TestSEC02_DatabaseCheckNotesAnUnverifiedConnectionOffThisHost connects to a
// server on one of this host's own network addresses without TLS: the check
// passes and carries the warning a start logs for such a URL.
func TestSEC02_DatabaseCheckNotesAnUnverifiedConnectionOffThisHost(t *testing.T) {
	clearPGEnv(t)
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skipf("no interface addresses: %v", err)
	}
	host := ""
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			host = n.IP.String()
			break
		}
	}
	if host == "" {
		t.Skip("this host has no non-loopback IPv4 address")
	}
	r := Database(context.Background(), writeURL(t, "postgres://fvpn_worker:TEST-ONLY-password@"+readyPostgres(t, host)+"/fvpn?sslmode=disable"))
	if r.Err != nil || r.Note != db.UnverifiedTransportWarning {
		t.Fatalf("off-host connection without TLS: %+v", r)
	}
	var out bytes.Buffer
	if _, err := Write(&out, "fvpn-test", []Result{r}, ""); err != nil {
		t.Fatal(err)
	}
	if want := "ok    database: " + db.UnverifiedTransportWarning + "\n"; !strings.Contains(out.String(), want) {
		t.Fatalf("output:\n%s\nwant the line %q", out.String(), want)
	}
}

// TestAPI01_WriteKeepsANoteOnItsPassingLine checks that a note does not turn a
// pass into a failure and is said on one line.
func TestAPI01_WriteKeepsANoteOnItsPassingLine(t *testing.T) {
	r := Run("database", func() error { return nil })
	r.Note = "TEST ONLY first\nsecond"
	failed, err := Write(&bytes.Buffer{}, "fvpn-test", []Result{r, Run("x", func() error { return errors.New("TEST ONLY") })}, "")
	if err != nil || failed != 1 {
		t.Fatalf("failed = %d, err = %v; want only the second check failed", failed, err)
	}
	var out bytes.Buffer
	if _, err := Write(&out, "fvpn-test", []Result{r}, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\nok    database: TEST ONLY first second\nAll 1 checks passed.\n") {
		t.Fatalf("output:\n%s", out.String())
	}
}
