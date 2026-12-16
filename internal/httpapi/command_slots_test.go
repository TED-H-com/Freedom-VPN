package httpapi

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/jackc/pgx/v5/pgxpool"
)

// lazyPool opens a pool that never connects: no test here acquires from it,
// and 192.0.2.1 is a documentation address.
func lazyPool(t *testing.T, maxConns int32) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig("postgres://fvpn@192.0.2.1:5432/fvpn?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = 0
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Command transactions leave one of the pool's connections for the second
// connection some commands take while their transaction is open.
func TestAPI01_CommandTransactionLimitIsOneBelowThePoolSize(t *testing.T) {
	for _, tc := range []struct {
		name     string
		commands *Commands
		want     int
	}{
		{"pool of ten", &Commands{Pool: lazyPool(t, 10)}, 9},
		{"pool of two", &Commands{Pool: lazyPool(t, 2)}, 1},
		{"pool of one", &Commands{Pool: lazyPool(t, 1)}, 1},
		{"no pool", &Commands{}, 1},
		{"set explicitly", &Commands{Pool: lazyPool(t, 10), MaxTransactions: 4}, 4},
	} {
		if got := tc.commands.TransactionLimit(); got != tc.want {
			t.Errorf("%s: limit %d, want %d", tc.name, got, tc.want)
		}
		if got := tc.commands.OpenTransactions(); got != 0 {
			t.Errorf("%s: %d open before any command", tc.name, got)
		}
	}
}

// A command that finds every slot taken waits; when its request ends first
// it answers DEPENDENCY_UNAVAILABLE, which tells the caller to retry with
// the same Idempotency-Key, and takes no slot.
func TestAPI01_ACommandWaitingForASlotGivesUpWithItsRequest(t *testing.T) {
	c := &Commands{MaxTransactions: 1}
	release, err := c.openTransactionSlot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err = c.openTransactionSlot(ctx)
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Code != apierr.DependencyUnavailable || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting past the request deadline returned %v, want DEPENDENCY_UNAVAILABLE wrapping the deadline", err)
	}
	if got := c.TransactionWaits(); got != 1 {
		t.Fatalf("waits %d, want 1", got)
	}
	if got := c.OpenTransactions(); got != 1 {
		t.Fatalf("%d open after the waiter gave up, want 1", got)
	}
	release()
	if got := c.OpenTransactions(); got != 0 {
		t.Fatalf("%d open after release, want 0", got)
	}
	release, err = c.openTransactionSlot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	release()
	if got := c.TransactionWaits(); got != 1 {
		t.Fatalf("a command that found a free slot counted as waiting: waits %d", got)
	}
}

// A waiting command takes the slot the moment another command gives it back.
func TestAPI01_ACommandWaitingForASlotTakesTheFreedSlot(t *testing.T) {
	c := &Commands{MaxTransactions: 1}
	release, err := c.openTransactionSlot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() {
		r, err := c.openTransactionSlot(t.Context())
		if err == nil {
			r()
		}
		got <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for c.TransactionWaits() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("second command never waited")
		}
		time.Sleep(time.Millisecond)
	}
	release()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waiting command did not take the freed slot")
	}
	if got := c.OpenTransactions(); got != 0 {
		t.Fatalf("%d open after both commands, want 0", got)
	}
}
