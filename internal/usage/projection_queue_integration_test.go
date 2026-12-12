//go:build integration

package usage_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

func queueCounts(t *testing.T, env *testEnv) (events, audits int) {
	t.Helper()
	if err := env.pool.QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM outbox_events WHERE event_type = 'usage.projection_rebuild'),
		       (SELECT count(*) FROM audit_events WHERE action = 'usage_ledger.queue_projection_rebuild')`).Scan(&events, &audits); err != nil {
		t.Fatal(err)
	}
	return events, audits
}

func wantAPIErr(t *testing.T, err error, code apierr.Code) {
	t.Helper()
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Code != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
}

// TestQueueProjectionRebuild_Validates refuses a request with no actor or no
// reason before it writes anything.
func TestQueueProjectionRebuild_Validates(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	for _, tc := range []struct{ actor, reason string }{{"", "TEST ONLY reason"}, {"TEST ONLY operator", "  "}} {
		_, err := env.svc.QueueProjectionRebuild(ctx, tc.actor, tc.reason)
		wantAPIErr(t, err, apierr.ValidationFailed)
	}
	if events, audits := queueCounts(t, env); events != 0 || audits != 0 {
		t.Fatalf("invalid requests wrote %d events and %d audit rows", events, audits)
	}
	_, err := env.svc.ProjectionRebuildStatus(ctx, uuid.New())
	wantAPIErr(t, err, apierr.ResourceNotFound)
}

// TestQueueProjectionRebuild_CoalescesAndAudits queues one rebuild, returns it
// again while it is pending, and queues a fresh one once it is delivered or dead
// lettered. Each new event has one audit row with the actor and the reason.
func TestQueueProjectionRebuild_CoalescesAndAudits(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()

	first, err := env.svc.QueueProjectionRebuild(ctx, "TEST ONLY operator", "TEST ONLY totals look wrong")
	if err != nil {
		t.Fatal(err)
	}
	if first.AlreadyQueued || first.State != usage.ProjectionRebuildPending || first.Attempt != 0 ||
		first.LedgerMode != "normal" || first.WorkerHeld || first.ActiveGeneration != 1 || first.QueuedAt.IsZero() {
		t.Fatalf("first = %+v", first)
	}
	var payload, after []byte
	var aggregateType string
	if err := env.pool.QueryRow(ctx, `SELECT payload, aggregate_type FROM outbox_events WHERE id = $1`, first.EventID).Scan(&payload, &aggregateType); err != nil {
		t.Fatal(err)
	}
	var p map[string]string
	if err := json.Unmarshal(payload, &p); err != nil || p["actor"] != "TEST ONLY operator" || p["reason"] != "TEST ONLY totals look wrong" || aggregateType != "usage_ledger" {
		t.Fatalf("payload %s (%v), aggregate %q", payload, err, aggregateType)
	}
	if err := env.pool.QueryRow(ctx, `SELECT after_diff FROM audit_events WHERE action = 'usage_ledger.queue_projection_rebuild'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	var a map[string]string
	if err := json.Unmarshal(after, &a); err != nil || a["outbox_event_id"] != first.EventID.String() || a["reason"] != "TEST ONLY totals look wrong" || a["active_generation"] != "1" {
		t.Fatalf("audit after_diff %s (%v)", after, err)
	}

	again, err := env.svc.QueueProjectionRebuild(ctx, "TEST ONLY second operator", "TEST ONLY same problem")
	if err != nil {
		t.Fatal(err)
	}
	if !again.AlreadyQueued || again.EventID != first.EventID {
		t.Fatalf("second request = %+v, want the pending %s", again, first.EventID)
	}
	if events, audits := queueCounts(t, env); events != 1 || audits != 1 {
		t.Fatalf("after coalescing: %d events, %d audit rows", events, audits)
	}

	// The worker delivers it: rebuild, then record the receipt the handler returns.
	res, err := env.svc.RebuildProjection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, env.pool, `UPDATE outbox_events SET attempt = 1, delivered_at = clock_timestamp(), delivery_receipt = $2 WHERE id = $1`,
		first.EventID, "usage_projection_generation:2")
	done, err := env.svc.ProjectionRebuildStatus(ctx, first.EventID)
	if err != nil {
		t.Fatal(err)
	}
	if res.NewGeneration != 2 || done.State != usage.ProjectionRebuildDelivered || done.DeliveredAt == nil ||
		done.Receipt != "usage_projection_generation:2" || done.ActiveGeneration != 2 {
		t.Fatalf("delivered = %+v (rebuild %+v)", done, res)
	}

	second, err := env.svc.QueueProjectionRebuild(ctx, "TEST ONLY operator", "TEST ONLY check again")
	if err != nil {
		t.Fatal(err)
	}
	if second.AlreadyQueued || second.EventID == first.EventID {
		t.Fatalf("after delivery = %+v", second)
	}
	mustExec(t, env.pool, `UPDATE outbox_events SET attempt = 3, dead_lettered_at = clock_timestamp(), last_error_code = 'HANDLER_FAILED' WHERE id = $1`, second.EventID)
	dead, err := env.svc.ProjectionRebuildStatus(ctx, second.EventID)
	if err != nil {
		t.Fatal(err)
	}
	if dead.State != usage.ProjectionRebuildDeadLettered || dead.LastError != "HANDLER_FAILED" || dead.Attempt != 3 {
		t.Fatalf("dead lettered = %+v", dead)
	}
	third, err := env.svc.QueueProjectionRebuild(ctx, "TEST ONLY operator", "TEST ONLY after the dead letter")
	if err != nil {
		t.Fatal(err)
	}
	if third.AlreadyQueued || third.EventID == second.EventID {
		t.Fatalf("after dead letter = %+v", third)
	}
	if events, audits := queueCounts(t, env); events != 3 || audits != 3 {
		t.Fatalf("final: %d events, %d audit rows", events, audits)
	}
}

// TestQueueProjectionRebuild_ReportsLedgerModeAndHold shows the two reasons a
// queued rebuild waits: a ledger that is not normal and the worker hold.
func TestQueueProjectionRebuild_ReportsLedgerModeAndHold(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	mustExec(t, env.pool, `UPDATE usage_ledger_state SET mode = 'frozen'`)
	mustExec(t, env.pool, `UPDATE worker_hold SET held = true, reason = 'TEST ONLY restore', changed_by = 'TEST ONLY'`)
	q, err := env.svc.QueueProjectionRebuild(ctx, "TEST ONLY operator", "TEST ONLY queued during a restore")
	if err != nil {
		t.Fatal(err)
	}
	if q.LedgerMode != "frozen" || !q.WorkerHeld || q.State != usage.ProjectionRebuildPending {
		t.Fatalf("queued during restore = %+v", q)
	}
}
