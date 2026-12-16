// Package dbtest creates isolated PostgreSQL databases for integration tests.
package dbtest

import (
	"context"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// New creates and migrates a fresh fvpn_t<unix hex>_<random> database. Cleanup
// uses an independent context so a failed or canceled test still drops its own
// database. It never changes cluster roles or other databases. No DSN is printed.
// When FVPN_TEST_DB_SWEEP=1, the first call in a process also sweeps idle leaked
// databases older than one hour.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	pool, _ := newDatabase(t, true)
	return pool
}

// NewUnmigrated provides the same isolation and cleanup for concurrent bootstrap
// tests, which must exercise Migrate before any schema exists.
func NewUnmigrated(t testing.TB) *pgxpool.Pool {
	t.Helper()
	pool, _ := newDatabase(t, false)
	return pool
}

// NewUnmigratedWithDSN returns an isolated pool and its connection URL for CLI
// subprocesses. Both use the rewritten URL, preserving the admin URL's query
// parameters. Never serialize a mutated pgx config: ConnString retains its input.
func NewUnmigratedWithDSN(t testing.TB) (*pgxpool.Pool, string) {
	t.Helper()
	return newDatabase(t, false)
}

func isolatedDSN(dsn, name string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Opaque != "" || u.Fragment != "" {
		return "", errors.New("test database DSN must be a PostgreSQL URL")
	}
	u.Path, u.RawPath = "/"+name, ""
	isolated := u.String()
	// Query parameters such as dbname/database can override the URL path. Fail
	// closed rather than silently discard parameters or connect to another DB.
	cfg, err := pgxpool.ParseConfig(isolated)
	if err != nil || cfg.ConnConfig.Database != name {
		return "", errors.New("test database URL must resolve to the isolated database")
	}
	return isolated, nil
}

func newDatabase(t testing.TB, migrate bool) (*pgxpool.Pool, string) {
	t.Helper()
	dsn := os.Getenv("FVPN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test requires FVPN_TEST_DATABASE_URL (PostgreSQL 17 admin DSN)")
	}
	name, err := databaseName(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	isolated, err := isolatedDSN(dsn, name)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := db.Open(ctx, dsn, adminOptions())
	if err != nil {
		t.Fatal("open test database admin connection:", err)
	}
	maybeSweep(t, admin)
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		admin.Close()
		t.Fatal("create isolated database failed")
	}
	t.Logf("isolated database: %s", name)
	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if pool != nil {
			pool.Close()
		}
		cleanup, done := context.WithTimeout(context.Background(), dropTimeout)
		defer done()
		if _, err := admin.Exec(cleanup, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			t.Errorf("drop isolated test database failed: %s: %s", name, dropFailure(err))
		}
		admin.Close()
	})
	cfg, err := isolatedConfig(isolated)
	if err != nil {
		t.Fatal("invalid test database config")
	}
	pool, err = pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("open isolated database failed")
	}
	if migrate {
		if err = db.Migrate(ctx, pool); err != nil {
			t.Fatalf("migrate isolated database: %v", err)
		}
	}
	return pool, isolated
}

// connectTimeout bounds each attempt to connect to a test database, the admin
// database and the isolated one. The services' own 5 second default is too
// short on a CI runner busy with many integration packages at once, where
// password authentication has taken longer and failed a test before it ran. The
// one minute context that creates and migrates the database still bounds the
// whole setup.
const connectTimeout = 30 * time.Second

// adminOptions opens the admin connection that creates and drops isolated
// databases.
func adminOptions() db.OpenOptions {
	return db.OpenOptions{MaxConns: 2, ConnectTimeout: connectTimeout}
}

// isolatedConfig is the pool configuration for an isolated test database: UTC,
// the statement, lock and idle transaction timeouts tests rely on, and
// connectTimeout in place of any connect_timeout the DSN carries.
func isolatedConfig(isolated string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(isolated)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.ConnectTimeout = connectTimeout
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "30000"
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "10000"
	cfg.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "30000"
	cfg.MaxConns = 10
	db.ConfigureUTC(cfg)
	return cfg, nil
}

// dropTimeout bounds the DROP DATABASE that cleans up after a test. PostgreSQL
// makes DROP DATABASE wait for a checkpoint it forces (wait event
// CheckpointDone), and on a server that many test packages share under the race
// detector that wait has run past 30 seconds in CI. The longer bound does not
// hide a leaked connection: WITH (FORCE) gives up within about five seconds on
// a session it cannot end, and the server says so.
const dropTimeout = 2 * time.Minute

// dropFailure says why the cleanup's DROP DATABASE failed without printing the
// DSN: the server's SQLSTATE and message, the timeout, or that no answer came.
func dropFailure(err error) string {
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr):
		return "server answered " + pgErr.Code + ": " + pgErr.Message
	case errors.Is(err, context.DeadlineExceeded):
		return "no answer within " + dropTimeout.String()
	default:
		return "the admin connection failed"
	}
}

// maybeSweep runs Sweep at most once per process. A failure is reported on the
// test that first opened a database; later tests do not retry it.
var sweepOnce sync.Once

func maybeSweep(t testing.TB, admin *pgxpool.Pool) {
	t.Helper()
	if os.Getenv("FVPN_TEST_DB_SWEEP") != "1" {
		return
	}
	sweepOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := Sweep(ctx, admin, time.Hour); err != nil {
			t.Errorf("dbtest sweep: %v", err)
		}
	})
}
