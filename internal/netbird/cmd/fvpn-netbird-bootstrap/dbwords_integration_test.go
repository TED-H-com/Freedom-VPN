//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/devices"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
)

const endedWords = "the database refused it: terminating connection due to administrator command (SQLSTATE 57P01); the database server ended the session, for example while it shut down or restarted"

// editedPool is a pool on base's database whose configuration edit has
// changed; it is closed when the test ends.
func editedPool(t *testing.T, base *pgxpool.Pool, edit func(*pgxpool.Config)) *pgxpool.Pool {
	t.Helper()
	cfg := base.Config()
	cfg.MaxConns = 2
	edit(cfg)
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// oneSession keeps a pool to one connection that is never pinged first, so a
// session ended by the server is met by the command's own statement.
func oneSession(c *pgxpool.Config) {
	c.MaxConns = 1
	c.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return false }
}

// endSession has the server end p's one session, as a shutdown or an
// administrator would.
func endSession(t *testing.T, base, p *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	var pid int
	if err := p.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	var ended bool
	if err := base.QueryRow(ctx, `SELECT pg_terminate_backend($1, 5000)`, pid).Scan(&ended); err != nil || !ended {
		t.Fatalf("terminate the command's session = %v, %v", ended, err)
	}
}

func connLeaks(base *pgxpool.Pool) []string {
	cfg := base.Config().ConnConfig
	return []string{cfg.User, cfg.Database, strconv.Itoa(int(cfg.Port)), "user=", "127.0.0.1"}
}

// bindings counts the adapter bindings the database holds for the test
// deployment.
func bindings(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM external_bindings WHERE provider='netbird' AND deployment_id=$1`, deployment).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// pgSteps are the command's steps, each with the adapter it runs through,
// what it says before the failure and what it advises after it.
func pgSteps() []struct {
	name, prefix, advice string
	args                 []string
	adapt                func(*netbird.Client) bootstrapper
} {
	plain := func(c *netbird.Client) bootstrapper { return c }
	return []struct {
		name, prefix, advice string
		args                 []string
		adapt                func(*netbird.Client) bootstrapper
	}{
		{"remove-default-policy", "", runAgain, []string{"remove-default-policy"}, plain},
		{"paid groups read", paidRead, runAgain, accessArgs, plain},
		{"access changes", "", stays, accessArgs, func(c *netbird.Client) bootstrapper { return paidKnown{c} }},
	}
}

// Test17_1_NetBirdBootstrapStatementWordsAgainstPostgres runs the command
// against a real database that refuses or ends its statements, and checks
// that each stop is said in words, says what the operator can do next and
// never prints the database's address, role or database name. A stop at the
// adapter lock is before any change. A write refused after NetBird made a
// change says that the change stays, and the same command run again with a
// database that takes the write finishes without making anything twice.
func Test17_1_NetBirdBootstrapStatementWordsAgainstPostgres(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	leaks := connLeaks(pool)
	if err := (devices.NetBirdBindings{Pool: pool}).Put(ctx, paidBinding()); err != nil {
		t.Fatal(err)
	}

	t.Run("adapter lock held by another session", func(t *testing.T) {
		conn, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1,119))`, deployment); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended($1,119))`, deployment); err != nil {
				t.Error(err)
			}
		}()
		p := editedPool(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["lock_timeout"] = "200ms" })
		for _, step := range pgSteps() {
			f := newFakeNetBird(t)
			stderr, stdout, code := bootstrapCLI(ctx, step.adapt(newClient(t, f, devices.NetBirdBindings{Pool: p})), step.args...)
			if want := "fvpn-netbird-bootstrap: " + step.prefix + lockWords + "; " + step.advice + "\n"; stderr != want || code != 1 || stdout != "" {
				t.Fatalf("%s: stderr\n%q\nwant\n%q\nexit %d, stdout %q", step.name, stderr, want, code, stdout)
			}
			if calls := f.takeCalls(); len(calls) != 0 {
				t.Fatalf("%s: NetBird calls %v while another session held the lock", step.name, calls)
			}
			checkLeaks(t, stderr, leaks)
		}
	})

	t.Run("server ended the session", func(t *testing.T) {
		for _, step := range pgSteps() {
			p := editedPool(t, pool, oneSession)
			endSession(t, pool, p)
			f := newFakeNetBird(t)
			stderr, stdout, code := bootstrapCLI(ctx, step.adapt(newClient(t, f, devices.NetBirdBindings{Pool: p})), step.args...)
			if want := "fvpn-netbird-bootstrap: " + step.prefix + endedWords + "; " + step.advice + "\n"; stderr != want || code != 1 || stdout != "" {
				t.Fatalf("%s: stderr\n%q\nwant\n%q\nexit %d, stdout %q", step.name, stderr, want, code, stdout)
			}
			if calls := f.takeCalls(); len(calls) != 0 {
				t.Fatalf("%s: NetBird calls %v after the session ended", step.name, calls)
			}
			checkLeaks(t, stderr, leaks)
		}
	})

	// madeAfterRefusal runs access with p, which refuses the first binding
	// write with want's words, and then again with pool, and checks what each
	// run left in NetBird and the database.
	madeAfterRefusal := func(t *testing.T, p *pgxpool.Pool, words string, extraLeaks ...string) {
		t.Helper()
		f := newFakeNetBird(t)
		stderr, stdout, code := bootstrapCLI(ctx, newClient(t, f, devices.NetBirdBindings{Pool: p}), accessArgs...)
		if want := "fvpn-netbird-bootstrap: " + words + "; " + stays + "\n"; stderr != want || code != 1 || stdout != "" {
			t.Fatalf("stderr\n%q\nwant\n%q\nexit %d, stdout %q", stderr, want, code, stdout)
		}
		if want := []string{"GET groups/" + paidID, "GET peers/" + resolverID, "GET groups", "POST groups"}; !slices.Equal(f.takeCalls(), want) {
			t.Fatalf("NetBird calls, want %v", want)
		}
		checkLeaks(t, stderr, append(leaks, extraLeaks...))
		if n := bindings(t, pool); n != 1 {
			t.Fatalf("bindings after the refused write = %d, want the paid group's only", n)
		}

		stderr, stdout, code = bootstrapCLI(ctx, newClient(t, f, devices.NetBirdBindings{Pool: pool}), accessArgs...)
		if stderr != "" || code != 0 || !strings.Contains(stdout, `"status":"done"`) {
			t.Fatalf("second run: exit %d, stderr %q, stdout %q", code, stderr, stdout)
		}
		checkMade(t, f, true)
		// The paid group, three groups, three policies and the nameserver group.
		if n := bindings(t, pool); n != 8 {
			t.Fatalf("bindings after the second run = %d, want 8", n)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM external_bindings WHERE provider='netbird' AND deployment_id=$1 AND external_id<>$2`, deployment, "groups:"+paidID); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("server takes no changes", func(t *testing.T) {
		p := editedPool(t, pool, func(c *pgxpool.Config) { c.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on" })
		madeAfterRefusal(t, p, readOnlyWords)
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
		readOnly := pgx.Identifier{"fvpn_noaccess_" + hex.EncodeToString(b)}.Sanitize()
		// The role reads the bindings but cannot write them.
		if _, err := pool.Exec(ctx, "CREATE ROLE "+readOnly+" NOLOGIN"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := pool.Exec(context.Background(), "REVOKE ALL ON external_bindings FROM "+readOnly); err != nil {
				t.Errorf("revoke from test role: %v", err)
			}
			if _, err := pool.Exec(context.Background(), "DROP ROLE IF EXISTS "+readOnly); err != nil {
				t.Errorf("drop test role: %v", err)
			}
		})
		if _, err := pool.Exec(ctx, "GRANT SELECT ON external_bindings TO "+readOnly); err != nil {
			t.Fatal(err)
		}
		p := editedPool(t, pool, func(c *pgxpool.Config) {
			c.AfterConnect = func(ctx context.Context, c *pgx.Conn) error { _, err := c.Exec(ctx, "SET ROLE "+readOnly); return err }
		})
		madeAfterRefusal(t, p, "the database refused it: permission denied for table external_bindings (SQLSTATE 42501); "+privilegeHint,
			readOnly, strings.Trim(readOnly, `"`))
	})
}
