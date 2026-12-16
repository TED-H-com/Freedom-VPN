//go:build integration

package heldconns

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5/pgxpool"
)

// open returns a pool of three from db.Open, traced by the returned Tracer,
// as fvpn-control opens its own.
func open(t *testing.T) (*pgxpool.Pool, *Tracer) {
	t.Helper()
	_, dsn := dbtest.NewUnmigratedWithDSN(t)
	tracer := NewTracer()
	pool, err := db.Open(t.Context(), dsn, db.OpenOptions{MaxConns: 3, Tracer: tracer})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, tracer
}

func tracked(t *testing.T, tracer *Tracer) int {
	t.Helper()
	n := 0
	tracer.held.Range(func(any, any) bool { n++; return true })
	return n
}

func check(t *testing.T, name string, w *Work, held, peak int) {
	t.Helper()
	if w.Held() != held || w.Peak() != peak {
		t.Errorf("%s: held %d, peak %d; want held %d, peak %d", name, w.Held(), w.Peak(), held, peak)
	}
}

func TestTracer_CountsTheConnectionsOneTrackedContextHolds(t *testing.T) {
	pool, tracer := open(t)
	ctx := t.Context()

	// Work on a context that was not tracked counts toward nothing and leaves
	// nothing behind.
	if _, err := pool.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if n := tracked(t, tracer); n != 0 {
		t.Fatalf("untracked Exec left %d connections tracked", n)
	}

	t.Run("one statement at a time holds one connection", func(t *testing.T) {
		tctx, w := Track(ctx)
		if _, err := pool.Exec(tctx, "SELECT 1"); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := pool.QueryRow(tctx, "SELECT 2").Scan(&n); err != nil || n != 2 {
			t.Fatal(n, err)
		}
		check(t, "Exec then QueryRow", w, 0, 1)
	})

	t.Run("open rows and a second statement hold two", func(t *testing.T) {
		tctx, w := Track(ctx)
		rows, err := pool.Query(tctx, "SELECT generate_series(1, 3)")
		if err != nil {
			t.Fatal(err)
		}
		check(t, "rows open", w, 1, 1)
		if _, err := pool.Exec(tctx, "SELECT 1"); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		check(t, "Exec while rows open", w, 1, 2)
		rows.Close()
		check(t, "rows closed", w, 0, 2)
	})

	t.Run("a transaction is one connection until the pool is used beside it", func(t *testing.T) {
		tctx, w := Track(ctx)
		tx, err := pool.Begin(tctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(tctx, "SELECT 1"); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
		check(t, "statement in the transaction", w, 1, 1)
		if _, err := pool.Exec(tctx, "SELECT 1"); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
		check(t, "pool statement beside the transaction", w, 1, 2)
		if err := tx.Commit(tctx); err != nil {
			t.Fatal(err)
		}
		check(t, "committed", w, 0, 2)
	})

	t.Run("a connection the pool destroys on release still ends its count", func(t *testing.T) {
		tctx, w := Track(ctx)
		c, err := pool.Acquire(tctx)
		if err != nil {
			t.Fatal(err)
		}
		// A connection left inside a transaction is closed, not returned.
		if _, err := c.Exec(tctx, "BEGIN"); err != nil {
			c.Release()
			t.Fatal(err)
		}
		check(t, "acquired", w, 1, 1)
		c.Release()
		check(t, "released", w, 0, 1)
	})

	t.Run("concurrent work counts separately", func(t *testing.T) {
		const n = 3
		works := make([]*Work, n)
		var acquired, done sync.WaitGroup
		release := make(chan struct{})
		errs := make(chan error, n)
		acquired.Add(n)
		for i := range n {
			tctx, w := Track(ctx)
			works[i] = w
			done.Go(func() {
				c, err := pool.Acquire(tctx)
				acquired.Done()
				if err != nil {
					errs <- err
					return
				}
				<-release
				c.Release()
			})
		}
		acquired.Wait()
		close(release)
		done.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
		for i, w := range works {
			check(t, "worker "+string(rune('a'+i)), w, 0, 1)
		}
	})

	t.Run("an acquire that gives up counts while it waits", func(t *testing.T) {
		var held []*pgxpool.Conn
		defer func() {
			for _, c := range held {
				c.Release()
			}
		}()
		for range 3 {
			c, err := pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, c)
		}
		tctx, w := Track(ctx)
		short, cancel := context.WithTimeout(tctx, 200*time.Millisecond)
		defer cancel()
		if _, err := pool.Exec(short, "SELECT 1"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Exec on a full pool: %v", err)
		}
		check(t, "timed out on a full pool", w, 0, 1)
	})

	// The case the count is for: work that keeps one connection and waits for
	// a second on a full pool reaches a peak of two even when it gives up.
	t.Run("holding one and giving up on a second peaks at two", func(t *testing.T) {
		tctx, w := Track(ctx)
		first, err := pool.Acquire(tctx)
		if err != nil {
			t.Fatal(err)
		}
		held := []*pgxpool.Conn{first}
		defer func() {
			for _, c := range held {
				c.Release()
			}
		}()
		for range 2 {
			c, err := pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, c)
		}
		short, cancel := context.WithTimeout(tctx, 200*time.Millisecond)
		defer cancel()
		if _, err := pool.Exec(short, "SELECT 1"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("second connection on a full pool: %v", err)
		}
		check(t, "one held, a second given up", w, 1, 2)
		first.Release()
		held = held[1:]
		check(t, "after releasing the first", w, 0, 2)
	})

	t.Run("a nested Track counts toward the inner work only", func(t *testing.T) {
		outer, ow := Track(ctx)
		inner, iw := Track(outer)
		if _, err := pool.Exec(inner, "SELECT 1"); err != nil {
			t.Fatal(err)
		}
		check(t, "outer", ow, 0, 0)
		check(t, "inner", iw, 0, 1)
	})

	if n := tracked(t, tracer); n != 0 {
		t.Errorf("%d connections still tracked after every release", n)
	}
	if s := pool.Stat(); s.AcquiredConns() != 0 {
		t.Errorf("%d connections still acquired", s.AcquiredConns())
	}
}
