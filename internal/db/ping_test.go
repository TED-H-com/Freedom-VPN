package db

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
)

// clearPGEnv keeps the developer's own libpq settings out of the DSNs these
// tests build.
func clearPGEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSSLROOTCERT", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT", "PGTARGETSESSIONATTRS"} {
		t.Setenv(name, "")
	}
}

// fakePostgres accepts one connection on a loopback port and hands it to
// serve, which plays the server side of the protocol. It returns the address
// and a channel that is closed when serve returns.
func fakePostgres(t *testing.T, serve func(conn net.Conn, backend *pgproto3.Backend)) (string, <-chan struct{}) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		serve(conn, pgproto3.NewBackend(conn, conn))
	}()
	return ln.Addr().String(), done
}

func TestSEC02_PingConnectsAndClosesWithoutAQuery(t *testing.T) {
	clearPGEnv(t)
	var sawStartup, sawTerminate, sawOther bool
	addr, done := fakePostgres(t, func(_ net.Conn, backend *pgproto3.Backend) {
		msg, err := backend.ReceiveStartupMessage()
		if err != nil {
			return
		}
		_, sawStartup = msg.(*pgproto3.StartupMessage)
		backend.Send(&pgproto3.AuthenticationOk{})
		backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
		if backend.Flush() != nil {
			return
		}
		for {
			msg, err := backend.Receive()
			if err != nil {
				return
			}
			if _, ok := msg.(*pgproto3.Terminate); ok {
				sawTerminate = true
				return
			}
			sawOther = true
		}
	})
	if err := Ping(context.Background(), "postgres://fvpn_worker:TEST-ONLY-password@"+addr+"/fvpn?sslmode=disable", time.Second); err != nil {
		t.Fatalf("Ping against a ready server = %v", err)
	}
	<-done
	if !sawStartup || !sawTerminate || sawOther {
		t.Fatalf("startup %v, terminate %v, other messages %v; want a startup, a terminate and nothing between", sawStartup, sawTerminate, sawOther)
	}
}

func TestSEC02_PingNamesTheServersRefusalWithoutTheDSN(t *testing.T) {
	clearPGEnv(t)
	addr, done := fakePostgres(t, func(_ net.Conn, backend *pgproto3.Backend) {
		if _, err := backend.ReceiveStartupMessage(); err != nil {
			return
		}
		backend.Send(&pgproto3.ErrorResponse{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "28P01", Message: "password authentication failed"})
		_ = backend.Flush()
	})
	dsn := "postgres://fvpn_worker:TEST-ONLY-wrong-password@" + addr + "/fvpn?sslmode=disable"
	err := Ping(context.Background(), dsn, time.Second)
	<-done
	if err == nil {
		t.Fatal("Ping accepted a refused connection")
	}
	want := "the database server refused the connection: password authentication failed (SQLSTATE 28P01)"
	if err.Error() != want {
		t.Fatalf("Ping error = %q, want %q", err, want)
	}
	for _, secret := range []string{"TEST-ONLY-wrong-password", addr, "fvpn_worker"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("Ping error %q repeats %q from the DSN", err, secret)
		}
	}
}

func TestSEC02_PingNamesAServerWithoutTheTLSTheURLRequires(t *testing.T) {
	clearPGEnv(t)
	addr, done := fakePostgres(t, func(conn net.Conn, backend *pgproto3.Backend) {
		msg, err := backend.ReceiveStartupMessage()
		if err != nil {
			return
		}
		if _, ok := msg.(*pgproto3.SSLRequest); !ok {
			return
		}
		_, _ = conn.Write([]byte("N"))
	})
	err := Ping(context.Background(), "postgres://fvpn_worker:TEST-ONLY-password@"+addr+"/fvpn?sslmode=require", time.Second)
	<-done
	want := "the database server does not offer TLS, which the database URL's sslmode requires"
	if err == nil || err.Error() != want {
		t.Fatalf("Ping error = %v, want %q", err, want)
	}
}

func TestSEC02_PingNamesAnAddressWhereNothingListens(t *testing.T) {
	clearPGEnv(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	err = Ping(context.Background(), "postgres://fvpn_worker:TEST-ONLY-password@"+addr+"/fvpn?sslmode=disable", time.Second)
	want := "nothing accepts connections at the database address"
	if err == nil || err.Error() != want {
		t.Fatalf("Ping error = %v, want %q", err, want)
	}
}

func TestSEC02_PingNamesAServerThatDoesNotAnswerInTime(t *testing.T) {
	clearPGEnv(t)
	release := make(chan struct{})
	addr, done := fakePostgres(t, func(_ net.Conn, backend *pgproto3.Backend) {
		_, _ = backend.ReceiveStartupMessage()
		<-release
	})
	start := time.Now()
	err := Ping(context.Background(), "postgres://fvpn_worker:TEST-ONLY-password@"+addr+"/fvpn?sslmode=disable", 300*time.Millisecond)
	elapsed := time.Since(start)
	close(release)
	<-done
	want := "the database server did not answer within 300ms"
	if err == nil || err.Error() != want {
		t.Fatalf("Ping error = %v, want %q", err, want)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("Ping waited %s for a silent server, want about 300ms", elapsed)
	}
}

func TestSEC02_PingRedactsAMalformedDSN(t *testing.T) {
	clearPGEnv(t)
	dsn := "postgres://fvpn_worker:TEST-ONLY-password@[::1/fvpn"
	err := Ping(context.Background(), dsn, time.Second)
	if err == nil || err.Error() != "invalid database configuration" {
		t.Fatalf("Ping error = %v, want invalid database configuration", err)
	}
	if strings.Contains(err.Error(), "TEST-ONLY-password") {
		t.Fatalf("Ping error %q repeats the password", err)
	}
}

func TestSEC02_PingReasonsNeverRepeatTheDriverError(t *testing.T) {
	driver := errors.New("failed to connect to `user=fvpn_worker database=fvpn`: 192.0.2.10:5432 (db.example.com): something new")
	got := connectReason(driver, time.Second)
	if got.Error() != "database connection failed" {
		t.Fatalf("connectReason(unknown) = %q, want the generic reason", got)
	}
}

func TestSEC02_RetryUsesOriginalService(t *testing.T) {
	clearPGEnv(t)
	service := filepath.Join(t.TempDir(), "service.conf")
	t.Setenv("PGSERVICEFILE", service)
	write := func(host, port string) error {
		return os.WriteFile(service, fmt.Appendf(nil, "[test]\nhost=%s\nport=%s\nsslmode=disable\n", host, port), 0600)
	}
	addr, calls := fakePostgresEach(t, func(n int, _ net.Conn, backend *pgproto3.Backend) {
		if n == 1 {
			if err := write("0.0.0.0", "1"); err != nil {
				t.Error(err)
			}
		}
		refuse(backend)
	})
	host, port, _ := net.SplitHostPort(addr)
	if err := write(host, port); err != nil {
		t.Fatal(err)
	}
	_, err := OpenWithReason(t.Context(), "service=test", OpenOptions{})
	if err == nil || !strings.Contains(err.Error(), "28P01") || calls.Load() != 2 {
		t.Fatalf("original service saw %d attempts, want two: %v", calls.Load(), err)
	}
}
