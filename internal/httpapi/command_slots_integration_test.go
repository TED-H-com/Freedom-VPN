//go:build integration

package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/httpapi/gen"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// nestingFixture is a command handler that, while its command transaction is
// open, takes a second connection from the same pool, as usage upload, node
// certificate commands and device revocation do in control.
type nestingFixture struct {
	*commandFixture
	open    atomic.Int32
	maxOpen atomic.Int32
}

func (f *nestingFixture) UpdateNode(ctx context.Context, r gen.UpdateNodeRequestObject) (gen.UpdateNodeResponseObject, error) {
	tx, e := Transaction(ctx)
	if e != nil {
		return nil, e
	}
	if _, e = tx.Exec(ctx, `SELECT 1`); e != nil {
		return nil, e
	}
	n := f.open.Add(1)
	defer f.open.Add(-1)
	for {
		m := f.maxOpen.Load()
		if n <= m || f.maxOpen.CompareAndSwap(m, n) {
			break
		}
	}
	// Give other commands time to open their transactions too, so that
	// without a limit every connection is held before anyone nests.
	time.Sleep(50 * time.Millisecond)
	conn, e := f.pool.Acquire(ctx)
	if e != nil {
		return nil, e
	}
	_, e = conn.Exec(ctx, `SELECT 1`)
	conn.Release()
	if e != nil {
		return nil, e
	}
	if r.Body.Name != nil && *r.Body.Name == "panic" {
		panic("command handler failed")
	}
	return f.commandFixture.UpdateNode(ctx, r)
}

func smallPool(t *testing.T, maxConns int32) *pgxpool.Pool {
	t.Helper()
	base := dbtest.New(t)
	cfg, e := pgxpool.ParseConfig(base.Config().ConnString())
	if e != nil {
		t.Fatal(e)
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = 0
	pool, e := pgxpool.NewWithConfig(context.Background(), cfg)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestCommandSlots_CommandsThatNestASecondConnectionFinishOnAFullPool(t *testing.T) {
	const maxConns = 3
	pool := smallPool(t, maxConns)
	p := principal(auth.Admin)
	f := &nestingFixture{commandFixture: &commandFixture{pool: pool}}
	c := config.Defaults()
	c.PublicOrigin = "https://portal.example.invalid"
	c.BrowserRate = config.Bucket{PerSecond: 1000, Burst: 1000}
	// Without a limit the commands below hold every connection and then wait
	// for a second one until this deadline ends each request.
	c.WriteTimeoutSeconds = 5
	handlers, e := Compose(f)
	if e != nil {
		t.Fatal(e)
	}
	commands := &Commands{Pool: pool, Retention: time.Hour}
	apiHandler, e := New(handlers, Options{Config: c, Sessions: auth.SessionAuthenticatorFunc(func(*http.Request) (auth.Principal, error) { return p, nil }), Commands: commands})
	if e != nil {
		t.Fatal(e)
	}
	h := Transport(nil, apiHandler)
	const requests = 12
	var wg sync.WaitGroup
	codes := make(chan int, requests)
	start := time.Now()
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := request("PATCH", "/api/v1/admin/nodes/"+uuid.NewString(), `{"name":"new"}`, p)
			r.Header.Set("Idempotency-Key", uuid.NewString())
			r.Header.Set("If-Match", `"7"`)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			codes <- w.Code
		}()
	}
	wg.Wait()
	close(codes)
	elapsed := time.Since(start)
	for code := range codes {
		if code != http.StatusAccepted {
			t.Errorf("command status %d after %v, want 202", code, elapsed)
		}
	}
	if got := f.calls.Load(); got != requests {
		t.Fatalf("%d commands completed, want %d", got, requests)
	}
	if got := f.maxOpen.Load(); got > maxConns-1 {
		t.Fatalf("%d command transactions were open at once on a pool of %d, want at most %d", got, maxConns, maxConns-1)
	}
	if got, want := commands.TransactionLimit(), maxConns-1; got != want {
		t.Fatalf("transaction limit %d, want %d", got, want)
	}
	if got := commands.OpenTransactions(); got != 0 {
		t.Fatalf("%d command transactions still counted open after every request returned", got)
	}
	if commands.TransactionWaits() == 0 {
		t.Fatal("no command waited for a transaction slot although more commands than slots arrived at once")
	}
}

// A command whose handler panics gives its slot back with its transaction,
// so the next command still runs.
func TestCommandSlots_APanickingCommandGivesItsSlotBack(t *testing.T) {
	pool := smallPool(t, 2)
	p := principal(auth.Admin)
	f := &nestingFixture{commandFixture: &commandFixture{pool: pool}}
	c := config.Defaults()
	c.PublicOrigin = "https://portal.example.invalid"
	c.BrowserRate = config.Bucket{PerSecond: 1000, Burst: 1000}
	c.WriteTimeoutSeconds = 5
	handlers, e := Compose(f)
	if e != nil {
		t.Fatal(e)
	}
	commands := &Commands{Pool: pool, Retention: time.Hour}
	apiHandler, e := New(handlers, Options{Config: c, Sessions: auth.SessionAuthenticatorFunc(func(*http.Request) (auth.Principal, error) { return p, nil }), Commands: commands})
	if e != nil {
		t.Fatal(e)
	}
	h := Transport(nil, apiHandler)
	invoke := func(name string) int {
		r := request("PATCH", "/api/v1/admin/nodes/"+uuid.NewString(), `{"name":"`+name+`"}`, p)
		r.Header.Set("Idempotency-Key", uuid.NewString())
		r.Header.Set("If-Match", `"7"`)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code := invoke("panic"); code != http.StatusInternalServerError {
		t.Fatalf("panicking command status %d, want 500", code)
	}
	if got := commands.OpenTransactions(); got != 0 {
		t.Fatalf("%d command transactions counted open after the panic, want 0", got)
	}
	if code := invoke("new"); code != http.StatusAccepted {
		t.Fatalf("command after the panic status %d, want 202", code)
	}
}
