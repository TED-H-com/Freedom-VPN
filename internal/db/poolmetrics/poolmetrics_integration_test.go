//go:build integration

package poolmetrics

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// snapshot is the pool's exported state in one gather.
type snapshot struct {
	max, acquired, idle, constructing       float64
	acquires, waited, waitSeconds, canceled float64
}

func read(t *testing.T, registry *prometheus.Registry) snapshot {
	t.Helper()
	got := gather(t, registry)
	one := func(name string) float64 {
		series := got["fvpn_control_db_pool_"+name]
		if len(series) != 1 {
			t.Fatalf("%s: %v", name, series)
		}
		return series[0].value
	}
	s := snapshot{max: one("max_connections"), acquires: one("acquires_total"), waited: one("waited_acquires_total"), waitSeconds: one("acquire_wait_seconds_total"), canceled: one("canceled_acquires_total")}
	for _, c := range got["fvpn_control_db_pool_connections"] {
		switch c.labels["state"] {
		case "acquired":
			s.acquired = c.value
		case "idle":
			s.idle = c.value
		case "constructing":
			s.constructing = c.value
		}
	}
	return s
}

// The pool comes from db.Open as control and the worker open theirs, with a
// size of two so the test can fill it.
func TestPoolMetrics_FollowsAcquiresWaitsAndCancellations(t *testing.T) {
	_, dsn := dbtest.NewUnmigratedWithDSN(t)
	pool, err := db.Open(t.Context(), dsn, db.OpenOptions{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	// pool.Close waits for every acquired connection, so a failed check must
	// not leave one held. This cleanup runs before pool.Close.
	var mu sync.Mutex
	held := map[*pgxpool.Conn]bool{}
	take := func(c *pgxpool.Conn, err error) *pgxpool.Conn {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		held[c] = true
		return c
	}
	release := func(c *pgxpool.Conn) {
		mu.Lock()
		defer mu.Unlock()
		delete(held, c)
		c.Release()
	}
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for c := range held {
			c.Release()
		}
	})
	registry := prometheus.NewRegistry()
	if err := Register(registry, "fvpn_control", pool); err != nil {
		t.Fatal(err)
	}
	// db.Open pings once, so the pool starts with one idle connection.
	base := read(t, registry)
	if base.max != 2 || base.acquired != 0 || base.idle != 1 || base.constructing != 0 || base.canceled != 0 {
		t.Fatalf("after open: %+v", base)
	}
	first := take(pool.Acquire(t.Context()))
	s := read(t, registry)
	if s.acquired != 1 || s.idle != 0 || s.acquires != base.acquires+1 || s.waited != base.waited || s.waitSeconds != base.waitSeconds {
		t.Fatalf("an idle connection was not taken without waiting: %+v, base %+v", s, base)
	}
	second := take(pool.Acquire(t.Context()))
	s = read(t, registry)
	if s.acquired != 2 || s.idle != 0 || s.acquires != base.acquires+2 || s.waited != base.waited+1 {
		t.Fatalf("opening a connection did not count as a wait: %+v, base %+v", s, base)
	}
	waitedBefore := s.waitSeconds
	short, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	_, err = pool.Acquire(short) // a full pool: no connection to hold
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("acquire from a full pool: %v", err)
	}
	s = read(t, registry)
	if s.canceled != 1 || s.acquires != base.acquires+2 || s.waitSeconds != waitedBefore {
		t.Fatalf("a timed-out acquire was not counted as canceled: %+v", s)
	}
	// The release comes a hold after the waiting acquire starts, so the acquire
	// waits for it: the pool is full and cannot open a third connection.
	const hold = 300 * time.Millisecond
	started := make(chan struct{})
	got := make(chan *pgxpool.Conn, 1)
	go func() {
		close(started)
		c, err := pool.Acquire(t.Context())
		if err != nil {
			t.Error(err)
			c = nil
		} else {
			mu.Lock()
			held[c] = true
			mu.Unlock()
		}
		got <- c
	}()
	<-started
	time.Sleep(hold)
	release(first)
	third := <-got
	if third == nil {
		t.FailNow()
	}
	s = read(t, registry)
	if s.acquired != 2 || s.waited != base.waited+2 || s.acquires != base.acquires+3 || s.waitSeconds-base.waitSeconds < hold.Seconds()/2 {
		t.Fatalf("an acquire that waited for a release: %+v, base %+v", s, base)
	}
	release(second)
	release(third)
	s = read(t, registry)
	if s.acquired != 0 || s.idle != 2 || s.constructing != 0 || s.canceled != 1 {
		t.Fatalf("after every release: %+v", s)
	}
}
