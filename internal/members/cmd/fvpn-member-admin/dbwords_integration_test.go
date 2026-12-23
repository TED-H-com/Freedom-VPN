//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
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

// Test17_1_MemberAdminStatementWordsAgainstPostgres runs the commands against
// a real database that refuses or ends their statements, and checks that each
// stop is said in words, says what the operator can do, leaves the account as
// it was, and never prints the database's address, role or database name.
func Test17_1_MemberAdminStatementWordsAgainstPostgres(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	admin, member := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO admin_identities (id, issuer, client_scope, subject) VALUES ($1, 'https://idp.example.com', 'admin', 'TEST-admin')`, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO members (id, email, display_name, status) VALUES ($1, 'member@example.com', 'TEST ONLY', 'active')`, member); err != nil {
		t.Fatal(err)
	}
	engine, err := entitlement.NewStore(entitlement.TestConfig())
	if err != nil {
		t.Fatal(err)
	}
	cfg := pool.Config().ConnConfig
	leaks := []string{cfg.User, cfg.Database, strconv.Itoa(int(cfg.Port)), "user=", "127.0.0.1"}
	cli := func(t *testing.T, p *pgxpool.Pool, args ...string) (string, string) {
		t.Helper()
		s := newDBStore(p, engine)
		open := func(context.Context, string) (store, func(), error) { return s, func() {}, nil }
		var stdout, stderr, out bytes.Buffer
		finish(&out, run(ctx, append([]string{"-config", "control.json"}, args...), &stdout, &stderr, open))
		if leaksConnection(out.String(), leaks) {
			t.Fatal("stderr contains database connection details")
		}
		return stdout.String(), out.String()
	}
	status := func(t *testing.T) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `SELECT status FROM members WHERE id = $1`, member).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	m := member.String()
	shown, stop := cli(t, pool, "show", "-member", m)
	var view memberView
	if err := json.Unmarshal([]byte(shown), &view); err != nil || stop != "" {
		t.Fatalf("show = %s, %q, %v", shown, stop, err)
	}
	closeArgs := []string{"close", "-member", m, "-actor", admin.String(), "-version", view.ResourceVersion.String(), "-reason", "TEST ONLY"}

	t.Run("server takes no changes", func(t *testing.T) {
		p := storePool(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on" })
		_, got := cli(t, p, closeArgs...)
		if want := "(SQLSTATE 25006); the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary\n"; !strings.HasPrefix(got, "fvpn-member-admin: ") || !strings.Contains(got, "the database refused it: cannot execute ") || !strings.HasSuffix(got, want) {
			t.Fatalf("stderr %q", got)
		}
		if s := status(t); s != "active" {
			t.Fatalf("status after a refused close = %s", s)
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
		_, got := cli(t, p, "show", "-member", m)
		want := "fvpn-member-admin: read member: the database refused it: terminating connection due to administrator command (SQLSTATE 57P01); " +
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
		_, got := cli(t, p, closeArgs...)
		want := "fvpn-member-admin: read administrator identity: a new connection to the database could not be opened: nothing accepts connections at the database address; " + runAgain + "\n"
		if got != want {
			t.Fatalf("stderr\n%q\nwant\n%q", got, want)
		}
		if s := status(t); s != "active" {
			t.Fatalf("status after a close that could not connect = %s", s)
		}
	})
}

func leaksConnection(text string, leaks []string) bool {
	// Only the leading command name is public. Check the entire diagnostic.
	text = strings.TrimPrefix(text, "fvpn-member-admin: ")
	for _, leak := range leaks {
		if leak != "" && strings.Contains(text, leak) {
			return true
		}
	}
	return false
}

func TestSEC02_MemberAdminConnectionNameOverlapsCommand(t *testing.T) {
	const prefix = "fvpn-member-admin: "
	leaks := []string{strings.Split(prefix, "-")[0]}
	if leaksConnection(prefix+"connection failed", leaks) {
		t.Error("public command was mistaken for connection data")
	}
	for _, diagnostic := range []string{"connection failed for " + leaks[0], prefix} {
		if !leaksConnection(prefix+diagnostic, leaks) {
			t.Error("additional connection data went undetected")
		}
	}
}
