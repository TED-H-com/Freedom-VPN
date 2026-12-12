//go:build integration

package worker

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

func holdSet(t *testing.T, pool *pgxpool.Pool, held bool, reason string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `UPDATE worker_hold SET held=$1, reason=$2, changed_by='TEST ONLY'`, held, reason); err != nil {
		t.Fatal(err)
	}
}

// heldGauge reads fvpn_worker_held as a scrape would.
func heldGauge(t *testing.T, reg *prometheus.Registry) float64 {
	t.Helper()
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		if f.GetName() == "fvpn_worker_held" && len(f.GetMetric()) == 1 {
			return f.GetMetric()[0].GetGauge().GetValue()
		}
	}
	t.Fatal("fvpn_worker_held not exported")
	return 0
}

// TestWorkerHold_ClaimsNothingInAnyMode proves the hold stops both claim paths
// in every ledger mode, including withdrawals that recovery mode allows, and
// that releasing it lets the same rows be claimed with their attempts intact.
func TestWorkerHold_ClaimsNothingInAnyMode(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	now := time.Now().UTC().Add(-time.Minute)
	recovery := recoveryEvent(t, pool, "device.revoked", map[string]string{}, now)
	withdrawal := recoveryEvent(t, pool, recoveryFilteredType, map[string]string{"operation_id": recoveryOperation(t, pool, "node.revoke").String()}, now)
	waiting := recoveryEvent(t, pool, "devices.discover", map[string]string{}, now)

	holdSet(t, pool, true, "TEST ONLY restore")
	for _, mode := range []string{"normal", "frozen", "reconciling"} {
		recoverySetMode(t, pool, mode)
		if got := recoveryClaim(t, pool); len(got) != 0 {
			t.Fatalf("%s: claimed %d events while held", mode, len(got))
		}
		got, err := db.ClaimOutbox(ctx, pool, "TEST ONLY plain", 1000, time.Minute)
		if err != nil || len(got) != 0 {
			t.Fatalf("%s: plain claim while held = %d, %v", mode, len(got), err)
		}
	}
	var attempts int
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(attempt),0) FROM outbox_events WHERE id = ANY($1)`, []uuid.UUID{recovery, withdrawal, waiting}).Scan(&attempts); err != nil || attempts != 0 {
		t.Fatalf("held rows gained attempts: %d, %v", attempts, err)
	}

	holdSet(t, pool, false, "")
	recoverySetMode(t, pool, "reconciling")
	got := map[string]bool{}
	for _, e := range recoveryClaim(t, pool) {
		got[e.ID.String()] = true
		if e.Attempt != 1 {
			t.Fatalf("%s attempt = %d after release", e.EventType, e.Attempt)
		}
	}
	if !got[recovery.String()] || !got[withdrawal.String()] || got[waiting.String()] {
		t.Fatalf("after release in reconciling mode claimed %v", got)
	}
}

// TestWorkerHold_DispatcherExportsAndLogsOnce runs the dispatcher against a
// held database: it does no work, exports fvpn_worker_held 1 and logs the hold
// once; after release it delivers the due event and logs the release once.
func TestWorkerHold_DispatcherExportsAndLogsOnce(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	holdSet(t, pool, true, "TEST ONLY first start")
	event := recoveryEvent(t, pool, "test.hold", map[string]string{}, time.Now().UTC().Add(-time.Second))
	ran := 0
	var logs bytes.Buffer
	reg := prometheus.NewRegistry()
	d, err := New(pool, Registry{"test.hold": func(context.Context, db.ClaimedEvent) (string, error) { ran++; return "test:hold", nil }},
		Config{Concurrency: 1, Attempts: 3, Lease: time.Minute, JobTimeout: time.Second, Poll: 10 * time.Millisecond, Backoff: time.Millisecond, MaxBackoff: time.Second},
		reg, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		worked, err := d.Once(ctx)
		if worked || err != nil {
			t.Fatalf("held Once = %v, %v", worked, err)
		}
	}
	if ran != 0 || heldGauge(t, reg) != 1 {
		t.Fatalf("held: ran %d, gauge %v", ran, heldGauge(t, reg))
	}
	if n := strings.Count(logs.String(), "worker held"); n != 1 || !strings.Contains(logs.String(), "TEST ONLY first start") {
		t.Fatalf("hold logs (%d):\n%s", n, logs.String())
	}
	holdSet(t, pool, false, "")
	if worked, err := d.Once(ctx); !worked || err != nil || ran != 1 {
		t.Fatalf("after release Once = %v, %v, ran %d", worked, err, ran)
	}
	if heldGauge(t, reg) != 0 || strings.Count(logs.String(), "worker hold released") != 1 {
		t.Fatalf("release not observed: gauge %v\n%s", heldGauge(t, reg), logs.String())
	}
	if worked, err := d.Once(ctx); worked || err != nil || strings.Count(logs.String(), "worker hold released") != 1 {
		t.Fatalf("idle poll after release = %v, %v\n%s", worked, err, logs.String())
	}
	var delivered bool
	if err := pool.QueryRow(ctx, `SELECT delivered_at IS NOT NULL FROM outbox_events WHERE id=$1`, event).Scan(&delivered); err != nil || !delivered {
		t.Fatalf("event delivered = %v, %v", delivered, err)
	}
}
