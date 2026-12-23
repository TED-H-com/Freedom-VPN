package db

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
)

// fakePostgresEach accepts every connection on a loopback port and hands the
// nth one (counted from 1) to serve. It returns the address and a count of the
// connections accepted.
func fakePostgresEach(t *testing.T, serve func(n int, conn net.Conn, backend *pgproto3.Backend)) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var accepted atomic.Int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			n := int(accepted.Add(1))
			go func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
				serve(n, conn, pgproto3.NewBackend(conn, conn))
			}()
		}
	}()
	return ln.Addr().String(), &accepted
}

// refuse answers a startup with the server's password refusal.
func refuse(backend *pgproto3.Backend) {
	if _, err := backend.ReceiveStartupMessage(); err != nil {
		return
	}
	backend.Send(&pgproto3.ErrorResponse{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "28P01", Message: "password authentication failed"})
	_ = backend.Flush()
}

// closedAddress is a loopback address where nothing listens.
func closedAddress(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func TestSEC02_OpenWithReasonSaysWhyTheConnectionFailed(t *testing.T) {
	clearPGEnv(t)
	t.Run("nothing listens", func(t *testing.T) {
		dsn := "postgres://fvpn_control:TEST-ONLY-password@" + closedAddress(t) + "/fvpn?sslmode=disable"
		pool, err := OpenWithReason(context.Background(), dsn, OpenOptions{ConnectTimeout: time.Second})
		want := "database connection failed: nothing accepts connections at the database address"
		if pool != nil || err == nil || err.Error() != want {
			t.Fatalf("OpenWithReason = %v, %v; want %q", pool, err, want)
		}
	})
	t.Run("the server refuses", func(t *testing.T) {
		addr, accepted := fakePostgresEach(t, func(_ int, _ net.Conn, backend *pgproto3.Backend) { refuse(backend) })
		dsn := "postgres://fvpn_control:TEST-ONLY-wrong-password@" + addr + "/fvpn?sslmode=disable"
		_, err := OpenWithReason(context.Background(), dsn, OpenOptions{ConnectTimeout: time.Second})
		want := "database connection failed: the database server refused the connection: password authentication failed (SQLSTATE 28P01)"
		if err == nil || err.Error() != want {
			t.Fatalf("OpenWithReason error = %v, want %q", err, want)
		}
		if n := accepted.Load(); n != 2 {
			t.Fatalf("server saw %d connections, want Open's and one more", n)
		}
		for _, secret := range []string{"TEST-ONLY-wrong-password", addr, "fvpn_control"} {
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("OpenWithReason error %q repeats %q from the DSN", err, secret)
			}
		}
	})
	t.Run("a malformed address is named once", func(t *testing.T) {
		_, err := OpenWithReason(context.Background(), "postgres://fvpn_control:TEST-ONLY-password@[::1/fvpn", OpenOptions{})
		if err == nil || err.Error() != "invalid database configuration" {
			t.Fatalf("OpenWithReason error = %v, want invalid database configuration", err)
		}
	})
	t.Run("the second connection succeeds", func(t *testing.T) {
		addr, _ := fakePostgresEach(t, func(n int, _ net.Conn, backend *pgproto3.Backend) {
			if n == 1 {
				refuse(backend)
				return
			}
			if _, err := backend.ReceiveStartupMessage(); err != nil {
				return
			}
			backend.Send(&pgproto3.AuthenticationOk{})
			backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			_ = backend.Flush()
			_, _ = backend.Receive()
		})
		dsn := "postgres://fvpn_control:TEST-ONLY-password@" + addr + "/fvpn?sslmode=disable"
		_, err := OpenWithReason(context.Background(), dsn, OpenOptions{ConnectTimeout: time.Second})
		if err == nil || err.Error() != "database connection failed" {
			t.Fatalf("OpenWithReason error = %v, want Open's own error when the reason has passed", err)
		}
	})
	t.Run("a stopped command does not connect again", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		dsn := "postgres://fvpn_control:TEST-ONLY-password@" + closedAddress(t) + "/fvpn?sslmode=disable"
		_, err := OpenWithReason(ctx, dsn, OpenOptions{ConnectTimeout: time.Second})
		if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "nothing accepts") {
			t.Fatalf("OpenWithReason error = %v, want the command's own stop", err)
		}
	})
}

// TestSEC02_OperatorCommandsSayWhyTheDatabaseConnectionFailed keeps every
// operator command on OpenWithReason. fvpn-control and fvpn-worker keep Open,
// whose one fixed error is all a service's start carries; their operators run
// -check-connections for the reason.
func TestSEC02_OperatorCommandsSayWhyTheDatabaseConnectionFailed(t *testing.T) {
	services := map[string]bool{"fvpn-control": true, "fvpn-worker": true, "fvpn-e2e-control": true}
	commands := 0
	err := filepath.WalkDir(filepath.Join("..", ".."), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// .agent is the tree's ignored scratch directory. The database make
		// targets put Go's temporary build directories there, and those
		// vanish while this walk runs.
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == ".agent") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		dir := filepath.Base(filepath.Dir(path))
		if filepath.Base(filepath.Dir(filepath.Dir(path))) != "cmd" || services[dir] {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(source), "db.Open(") {
			t.Errorf("%s opens the database with db.Open; use db.OpenWithReason so a failed connection says why", path)
		}
		if strings.Contains(string(source), "db.OpenWithReason(") {
			commands++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if commands < 9 {
		t.Fatalf("found %d operator commands that open the database, want at least 9", commands)
	}
}
