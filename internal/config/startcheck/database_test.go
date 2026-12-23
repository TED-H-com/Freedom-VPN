package startcheck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	skipped := Database(context.Background(), filepath.Join(t.TempDir(), "absent"), Result{Setting: databaseSetting, Err: errors.New("absent")})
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

func TestSEC02_DatabaseCheckSkipsUnverifiedTransport(t *testing.T) {
	clearPGEnv(t)
	path := writeURL(t, "postgres://192.0.2.1/fvpn?sslmode=disable")
	_, err := DatabaseURL(path, db.OpenOptions{})
	r := Database(t.Context(), path, Result{Setting: databaseSetting, Err: err})
	if r.Err != nil || r.Skip != "database_url_file did not pass its check" || r.Note != "" {
		t.Fatalf("off-host connection without TLS: %+v", r)
	}
}

func TestSEC02_StartupDatabaseURLRejectsInvalidInputWithoutLogging(t *testing.T) {
	clearPGEnv(t)
	dir := t.TempDir()
	for name, path := range map[string]string{
		"missing":   filepath.Join(dir, "absent"),
		"directory": dir,
		"empty":     writeURL(t, ""),
		"malformed": writeURL(t, "postgres://127.0.0.1/test?pool_max_conns=TEST-ONLY-invalid"),
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			prepared, err := StartupDatabaseURL(path, slog.New(slog.NewTextHandler(&logs, nil)), db.OpenOptions{})
			var setting interface{ Setting() string }
			if prepared != nil || !errors.As(err, &setting) || setting.Setting() != "database_url_file" {
				t.Fatal("expected a database_url_file error and no DSN")
			}
			if logs.Len() != 0 || strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "TEST-ONLY-invalid") {
				t.Fatal("unexpected log or sensitive database error")
			}
		})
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

func TestSEC02_ConnectionUsesCheckedService(t *testing.T) {
	clearPGEnv(t)
	for _, mode := range []string{"check", "start"} {
		t.Run(mode, func(t *testing.T) {
			service := filepath.Join(t.TempDir(), "pg_service.conf")
			_, port, _ := net.SplitHostPort(readyPostgres(t, "127.0.0.1"))
			write := func(host, port string) {
				t.Helper()
				if err := os.WriteFile(service, fmt.Appendf(nil, "[test]\nhost=%s\nport=%s\nsslmode=disable\n", host, port), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("127.0.0.1", port)
			t.Setenv("PGSERVICEFILE", service)
			path := writeURL(t, "service=test")
			var logs bytes.Buffer
			var prepared *db.Prepared
			var err error
			if mode == "start" {
				prepared, err = StartupDatabaseURL(path, slog.New(slog.NewTextHandler(&logs, nil)), db.OpenOptions{})
			} else {
				prepared, err = DatabaseURL(path, db.OpenOptions{})
			}
			if err != nil || logs.Len() != 0 {
				t.Fatalf("valid service refused or warned: %v", err)
			}
			write("0.0.0.0", "1")
			if err := prepared.Ping(t.Context()); err != nil {
				t.Errorf("did not dial the checked service: %v", err)
			}
		})
	}
}

func TestSEC02_RotatedDatabaseFailsConnectionReport(t *testing.T) {
	clearPGEnv(t)
	for _, program := range []string{"fvpn-control", "fvpn-worker"} {
		t.Run(program, func(t *testing.T) {
			path := writeURL(t, "host=127.0.0.1 sslmode=disable")
			offline := Run("database_url_file", func() error {
				_, err := DatabaseURL(path, db.OpenOptions{})
				return err
			})
			if offline.Err != nil {
				t.Fatal(offline.Err)
			}
			if err := os.WriteFile(path, []byte("host=0.0.0.0 port=1 sslmode=disable user=TEST-ONLY-rotated"), 0600); err != nil {
				t.Fatal(err)
			}
			result := Database(t.Context(), path, offline)
			var out bytes.Buffer
			failed := errors.New("check failed")
			err := Report(&out, &bytes.Buffer{}, program, []Result{offline, result}, "", true, failed)
			if !errors.Is(err, failed) || !strings.Contains(out.String(), "FAIL  database_url_file:") || !strings.Contains(out.String(), "verified TLS") || strings.Contains(out.String(), "TEST-ONLY-rotated") || strings.Contains(out.String(), "checks passed") {
				t.Errorf("unexpected connection report: %v, %s", err, out.String())
			}
		})
	}
}
