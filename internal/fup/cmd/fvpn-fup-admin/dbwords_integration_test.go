//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
)

// storePool returns a pool on base's database whose configuration edit has
// changed, closed when the test ends.
func storePool(t *testing.T, base *pgxpool.Pool, edit func(*pgxpool.Config)) *pgxpool.Pool {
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

// Test17_1_FupAdminStatementWordsAgainstPostgres runs the commands against a
// real database that refuses or ends their statements, and checks that each
// stop is said in words, says what the operator can do, and never prints the
// database's address, role or database name.
func Test17_1_FupAdminStatementWordsAgainstPostgres(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	admin, member := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO admin_identities (id, issuer, client_scope, subject) VALUES ($1, 'https://idp.example.com', 'admin', 'TEST-admin')`, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO members (id, email, display_name, status) VALUES ($1, 'member@example.com', 'TEST ONLY', 'active')`, member); err != nil {
		t.Fatal(err)
	}
	cfg := pool.Config().ConnConfig
	leaks := []string{cfg.User, cfg.Database, strconv.Itoa(int(cfg.Port)), "user=", "127.0.0.1"}
	cli := func(t *testing.T, p *pgxpool.Pool, args ...string) string {
		t.Helper()
		s, err := newDBStore(p, "")
		if err != nil {
			t.Fatal(err)
		}
		open := func(context.Context, string) (store, func(), error) { return s, func() {}, nil }
		var stdout, stderr bytes.Buffer
		err = run(ctx, append([]string{"-config", "control.json"}, args...), &stdout, &stderr, open, func() time.Time { return time.Now().UTC() })
		var out bytes.Buffer
		if code := finish(&out, err); code != 1 {
			t.Fatalf("exit %d; want 1 (stderr %q)", code, out.String())
		}
		if leaksConnection(out.String(), leaks) {
			t.Fatal("stderr includes database connection details")
		}
		return out.String()
	}
	m, a := member.String(), admin.String()
	setArgs := []string{"set", "-member", m, "-actor", a, "-down-bps", "50000000", "-up-bps", "20000000", "-priority", "1", "-for", "1h", "-reason", "TEST ONLY"}

	t.Run("lock held by another session", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `LOCK TABLE fup_member_overrides IN ACCESS EXCLUSIVE MODE`); err != nil {
			t.Fatal(err)
		}
		p := storePool(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["lock_timeout"] = "200ms" })
		got := cli(t, p, "list", "-member", m)
		if want := "fvpn-fup-admin: read overrides: " + lockWords + "; " + runAgain + "\n"; got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
	})

	t.Run("server takes no changes", func(t *testing.T) {
		p := storePool(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on" })
		got := cli(t, p, setArgs...)
		if want := "(SQLSTATE 25006); the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary\n"; !strings.HasPrefix(got, "fvpn-fup-admin: fup: insert override: the database refused it: cannot execute ") || !strings.HasSuffix(got, want) {
			t.Fatalf("stderr %q", got)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM fup_member_overrides WHERE member_id = $1`, member).Scan(&n); err != nil || n != 0 {
			t.Fatalf("overrides after a refused set = %d, %v", n, err)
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
		p := storePool(t, pool, func(c *pgxpool.Config) {
			c.AfterConnect = func(ctx context.Context, c *pgx.Conn) error { _, err := c.Exec(ctx, "SET ROLE "+role); return err }
		})
		got := cli(t, p, "admins")
		if want := "(SQLSTATE 42501); " + privilegeHint + "\n"; !strings.HasPrefix(got, "fvpn-fup-admin: read administrator identities: the database refused it: permission denied for ") || !strings.HasSuffix(got, want) {
			t.Fatalf("stderr %q", got)
		}
	})

	t.Run("server ended the session", func(t *testing.T) {
		p := storePool(t, pool, func(c *pgxpool.Config) {
			c.MaxConns = 1
			c.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return false }
		})
		var pid int
		if err := p.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		var ended bool
		if err := pool.QueryRow(ctx, `SELECT pg_terminate_backend($1, 5000)`, pid).Scan(&ended); err != nil || !ended {
			t.Fatalf("terminate the store's session = %v, %v", ended, err)
		}
		got := cli(t, p, "admins")
		want := "fvpn-fup-admin: read administrator identities: the database refused it: terminating connection due to administrator command (SQLSTATE 57P01); " +
			"the database server ended the session, for example while it shut down or restarted; " + runAgain + "\n"
		if got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
	})

	t.Run("nothing listens", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		leaks = append(leaks, strconv.Itoa(port))
		p := storePool(t, pool, func(c *pgxpool.Config) {
			c.ConnConfig.Host, c.ConnConfig.Port, c.ConnConfig.Fallbacks = "127.0.0.1", uint16(port), nil
		})
		got := cli(t, p, "list", "-member", m)
		want := "fvpn-fup-admin: read member: a new connection to the database could not be opened: nothing accepts connections at the database address; " + runAgain + "\n"
		if got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
	})
}

const privilegeHint = "the database role lacks that privilege; this command runs as fvpn_control, so check that the URL in database_url_file names that role, then run fvpn-migrate grants from this release"

func leaksConnection(text string, leaks []string) bool {
	text = strings.TrimPrefix(text, "fvpn-fup-admin: ")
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

func TestSEC02_FupAdminConnectionNameOverlapsCommand(t *testing.T) {
	const prefix = "fvpn-fup-admin: "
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
