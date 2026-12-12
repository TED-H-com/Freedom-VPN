//go:build integration

package usage_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/usage"
)

type workerHoldAudit struct {
	after map[string]any
}

func workerHoldAudits(t *testing.T, env *testEnv) []workerHoldAudit {
	t.Helper()
	rows, err := env.pool.Query(context.Background(), `
		SELECT action, after_diff FROM audit_events
		WHERE action LIKE 'worker.%' ORDER BY occurred_at, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []workerHoldAudit
	for rows.Next() {
		var action string
		var raw []byte
		if err := rows.Scan(&action, &raw); err != nil {
			t.Fatal(err)
		}
		if action != "worker.hold" {
			t.Fatalf("unexpected worker audit action %q", action)
		}
		var after map[string]any
		if err := json.Unmarshal(raw, &after); err != nil {
			t.Fatal(err)
		}
		out = append(out, workerHoldAudit{after: after})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func readHold(t *testing.T, env *testEnv) db.WorkerHold {
	t.Helper()
	h, err := env.svc.WorkerHold(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// TestFreezeIngestHoldsWorker proves that freezing the ledger out of normal
// operation sets the worker hold in the same transaction, so a worker started
// with the restored database claims nothing; that a later freeze or the usual
// begin-recovery does not set it again once the operator released it; and that
// the release stays an explicit step.
func TestFreezeIngestHoldsWorker(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	const actor = "TEST ONLY operator"

	if h := readHold(t, env); h.Held {
		t.Fatalf("fresh database hold = %+v, want released", h)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO outbox_events (aggregate_id, aggregate_type, aggregate_version, event_type, schema_version, payload)
		VALUES (gen_random_uuid(), 'member', 1, 'members.reconcile', 1, '{}'::jsonb)`); err != nil {
		t.Fatal(err)
	}

	if err := env.svc.FreezeIngest(ctx, actor, "TEST ONLY restored database"); err != nil {
		t.Fatalf("FreezeIngest: %v", err)
	}
	h := readHold(t, env)
	if !h.Held || h.Reason != usage.RecoveryWorkerHoldReason("TEST ONLY restored database") || h.ChangedBy != actor {
		t.Fatalf("hold after freeze = %+v", h)
	}
	audits := workerHoldAudits(t, env)
	if len(audits) != 1 || audits[0].after["set_by"] != "usage_ledger.freeze" || audits[0].after["held"] != true ||
		audits[0].after["reason"] != h.Reason || audits[0].after["worker_hold_id"] != db.WorkerHoldID {
		t.Fatalf("worker audits after freeze = %+v", audits)
	}
	claimed, err := db.ClaimOutbox(ctx, env.pool, "TEST-worker", 10, time.Minute)
	if err != nil || len(claimed) != 0 {
		t.Fatalf("claim while held = %d events, %v; want none", len(claimed), err)
	}

	// Freezing a frozen ledger changes neither the hold nor its audit trail.
	if err := env.svc.FreezeIngest(ctx, actor, "TEST ONLY second freeze"); err != nil {
		t.Fatalf("second FreezeIngest: %v", err)
	}
	if got := readHold(t, env); got != h {
		t.Fatalf("hold after second freeze = %+v, want %+v", got, h)
	}
	if n := len(workerHoldAudits(t, env)); n != 1 {
		t.Fatalf("worker audits after second freeze = %d, want 1", n)
	}

	// The operator releases the worker; begin-recovery from frozen leaves it released.
	if _, err := env.svc.ReleaseWorker(ctx, actor, "TEST ONLY withdrawals applied"); err != nil {
		t.Fatalf("ReleaseWorker: %v", err)
	}
	if _, err := env.svc.BeginRecovery(ctx, usage.RecoveryRequest{Actor: actor, Reason: "TEST ONLY begin"}); err != nil {
		t.Fatalf("BeginRecovery: %v", err)
	}
	if got := readHold(t, env); got.Held {
		t.Fatalf("hold after begin-recovery from frozen = %+v, want released", got)
	}
	claimed, err = db.ClaimOutbox(ctx, env.pool, "TEST-worker", 10, time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim after release = %d events, %v; want one", len(claimed), err)
	}
}

// TestBeginRecoveryFromNormalHoldsWorker proves that a begin-recovery that
// skips freeze sets the hold too, and that a hold the operator set first keeps
// its reason and gains no audit row.
func TestBeginRecoveryFromNormalHoldsWorker(t *testing.T) {
	t.Run("direct_begin", func(t *testing.T) {
		env := setupTestEnv(t)
		ctx := context.Background()
		if _, err := env.svc.BeginRecovery(ctx, usage.RecoveryRequest{Actor: "TEST ONLY operator", Reason: "TEST ONLY direct"}); err != nil {
			t.Fatalf("BeginRecovery: %v", err)
		}
		h := readHold(t, env)
		if !h.Held || h.Reason != usage.RecoveryWorkerHoldReason("TEST ONLY direct") || h.ChangedBy != "TEST ONLY operator" {
			t.Fatalf("hold after direct begin-recovery = %+v", h)
		}
		audits := workerHoldAudits(t, env)
		if len(audits) != 1 || audits[0].after["set_by"] != "usage_ledger.begin_recovery" {
			t.Fatalf("worker audits = %+v", audits)
		}
	})
	t.Run("operator_hold_first", func(t *testing.T) {
		env := setupTestEnv(t)
		ctx := context.Background()
		set, err := env.svc.HoldWorker(ctx, "TEST ONLY first operator", "TEST ONLY checking NetBird")
		if err != nil {
			t.Fatalf("HoldWorker: %v", err)
		}
		if err := env.svc.FreezeIngest(ctx, "TEST ONLY second operator", "TEST ONLY restored"); err != nil {
			t.Fatalf("FreezeIngest: %v", err)
		}
		if got := readHold(t, env); got != set {
			t.Fatalf("hold after freeze = %+v, want the operator's %+v", got, set)
		}
		audits := workerHoldAudits(t, env)
		if len(audits) != 1 || audits[0].after["actor"] != "TEST ONLY first operator" || audits[0].after["set_by"] != nil {
			t.Fatalf("worker audits = %+v, want only the operator's hold", audits)
		}
	})
}
