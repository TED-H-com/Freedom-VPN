//go:build integration

package worker

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	usagepkg "github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

type holdRow struct {
	attempt        int
	delivered      bool
	dead           bool
	code           string
	availableAt    time.Time
	leaseOwnerNull bool
}

func readHoldRow(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) holdRow {
	t.Helper()
	var r holdRow
	if err := pool.QueryRow(t.Context(), `SELECT attempt, delivered_at IS NOT NULL, dead_lettered_at IS NOT NULL,
		coalesce(last_error_code,''),
		CASE WHEN available_at='infinity' THEN 'epoch'::timestamptz ELSE available_at END,
		lease_owner IS NULL
		FROM outbox_events WHERE id=$1`, id).Scan(&r.attempt, &r.delivered, &r.dead, &r.code, &r.availableAt, &r.leaseOwnerNull); err != nil {
		t.Fatal(err)
	}
	return r
}

// dbClock reads the database clock, the same clock the dispatcher uses to set
// available_at, so delays can be bounded without depending on how long the
// test itself takes between statements.
func dbClock(t *testing.T, pool *pgxpool.Pool) time.Time {
	t.Helper()
	var now time.Time
	if err := pool.QueryRow(t.Context(), `SELECT clock_timestamp()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	return now
}

func makeDue(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `UPDATE outbox_events SET available_at=clock_timestamp() WHERE id=$1 AND dead_lettered_at IS NULL`, id); err != nil {
		t.Fatal(err)
	}
}

func eventResults(t *testing.T, registry *prometheus.Registry) map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, family := range families {
		if family.GetName() != "fvpn_worker_events_total" {
			continue
		}
		for _, metric := range family.Metric {
			for _, label := range metric.Label {
				out[label.GetValue()] = metric.GetCounter().GetValue()
			}
		}
	}
	return out
}

// 2b-3: the compiler holds a node's first post-restore compile until a fresh
// observation arrives (D-095). While the ledger is frozen or reconciling, that
// hold is a wait, not a failure, so it must not use up the dead-letter budget.
func TestRecoveryModeT7_RestoreHoldKeepsAttempts(t *testing.T) {
	hold := apierr.New(apierr.DependencyUnavailable, usagepkg.RestoreObservationStatus).
		WithDetail("node_id", uuid.NewString()).WithDetail("node_incarnation_id", uuid.NewString())
	cases := []struct {
		name string
		mode string
		err  error
		held bool
	}{
		{"frozen", "frozen", hold, true},
		{"reconciling, wrapped by the handler", "reconciling", fmt.Errorf("policies worker: recompile desired state: %w", hold), true},
		{"missing ledger state", "missing", hold, true},
		{"frozen, sync succeeded and the recompile held", "frozen", errors.Join(nil, hold), true},
		{"frozen, sync failed and the recompile held", "frozen", errors.Join(errors.New("TEST ONLY NetBird sync failed"), hold), false},
		{"normal", "normal", hold, false},
		{"reconciling, another dependency", "reconciling", apierr.New(apierr.DependencyUnavailable, "TEST ONLY NetBird unavailable"), false},
		{"reconciling, hold text without the type", "reconciling", errors.New(usagepkg.RestoreObservationStatus), false},
		{"reconciling, hold text with another code", "reconciling", apierr.New(apierr.StateConflict, usagepkg.RestoreObservationStatus), false},
	}
	// holdClamp is below the 30s hold poll, so the delay shows the clamp, and
	// wide enough that the early-retry check cannot race the delay running out.
	const holdClamp = 20 * time.Second
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pool := dbtest.New(t)
			if tc.mode == "missing" {
				recoveryRemoveLedgerState(t, pool)
			} else {
				recoverySetMode(t, pool, tc.mode)
			}
			id := recoveryEvent(t, pool, "member.entitlement_changed", map[string]any{}, time.Now().Add(-time.Minute))
			const holds = 5
			calls := 0
			registry := prometheus.NewRegistry()
			d, err := New(pool, Registry{"member.entitlement_changed": func(context.Context, db.ClaimedEvent) (string, error) {
				calls++
				if calls <= holds {
					return "", tc.err
				}
				return "TEST ONLY receipt", nil
			}}, Config{Concurrency: 1, Attempts: 2, Lease: time.Minute, JobTimeout: time.Second, Poll: time.Millisecond, Backoff: time.Millisecond, MaxBackoff: holdClamp}, registry, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.held {
				for i := 1; i <= 2; i++ {
					if worked, err := d.Once(t.Context()); err != nil || !worked {
						t.Fatalf("claim %d: worked=%v err=%v", i, worked, err)
					}
					makeDue(t, pool, id)
				}
				if r := readHoldRow(t, pool, id); !r.dead || r.attempt != 2 || r.code != "HANDLER_FAILED" || r.delivered {
					t.Fatalf("not a restore hold in %s mode: row %+v, want dead letter at attempt 2", tc.mode, r)
				}
				if got := eventResults(t, registry)["restore_hold"]; got != 0 {
					t.Fatalf("restore_hold counted %v times, want 0", got)
				}
				return
			}
			for i := 1; i <= holds; i++ {
				before := dbClock(t, pool)
				if worked, err := d.Once(t.Context()); err != nil || !worked {
					t.Fatalf("hold %d: worked=%v err=%v", i, worked, err)
				}
				after := dbClock(t, pool)
				r := readHoldRow(t, pool, id)
				if r.attempt != 0 || r.dead || r.delivered || r.code != "" || !r.leaseOwnerNull {
					t.Fatalf("hold %d: row %+v, want attempt 0, released, not dead-lettered", i, r)
				}
				// The hold poll (30s) is clamped to MaxBackoff and jittered to half
				// or more. The release happened between before and after, so the
				// delay it set is at most available_at-before and at least
				// available_at-after.
				if most, least := r.availableAt.Sub(before), r.availableAt.Sub(after); least > holdClamp || most < holdClamp/2 {
					t.Fatalf("hold %d: next try %v to %v after the release, want %v..%v", i, least, most, holdClamp/2, holdClamp)
				}
				if worked, err := d.Once(t.Context()); err != nil || worked {
					t.Fatalf("hold %d: retried before its delay: worked=%v err=%v", i, worked, err)
				}
				makeDue(t, pool, id)
			}
			if worked, err := d.Once(t.Context()); err != nil || !worked {
				t.Fatalf("delivery: worked=%v err=%v", worked, err)
			}
			if r := readHoldRow(t, pool, id); !r.delivered || r.attempt != 1 || r.dead {
				t.Fatalf("after the hold cleared: row %+v, want delivered at attempt 1", r)
			}
			results := eventResults(t, registry)
			if results["restore_hold"] != holds || results["retry"] != 0 || results["delivered"] != 1 {
				t.Fatalf("event results = %v, want restore_hold=%d retry=0 delivered=1", results, holds)
			}
		})
	}
}
