//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

func setProjectionRebuildWait(t *testing.T, poll time.Duration, progress *lockedBuffer) {
	t.Helper()
	oldPoll, oldProgress := projectionRebuildPoll, projectionRebuildProgress
	projectionRebuildPoll, projectionRebuildProgress = poll, progress
	t.Cleanup(func() { projectionRebuildPoll, projectionRebuildProgress = oldPoll, oldProgress })
}

// deliverRebuild does what the worker does for one queued rebuild: rebuild the
// projection, then record the receipt and the delivery on the event.
func deliverRebuild(t *testing.T, svc *usage.Service, pool *pgxpool.Pool, id uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	res, err := svc.RebuildProjection(ctx)
	if err != nil {
		t.Errorf("RebuildProjection: %v", err)
		return
	}
	if _, err := pool.Exec(ctx, `UPDATE outbox_events SET attempt = attempt + 1, delivered_at = clock_timestamp(), delivery_receipt = $2 WHERE id = $1`, id, fmt.Sprintf("usage_projection_generation:%d", res.NewGeneration)); err != nil {
		t.Errorf("deliver %s: %v", id, err)
	}
}

func decodeRebuild(t *testing.T, out *bytes.Buffer) usage.ProjectionRebuild {
	t.Helper()
	var rb usage.ProjectionRebuild
	if err := json.Unmarshal(out.Bytes(), &rb); err != nil {
		t.Fatalf("unmarshal %q: %v", out.String(), err)
	}
	out.Reset()
	return rb
}

// TestCLI_RebuildProjection queues a rebuild, shows it pending (status 3 with
// --wait and from projection-rebuild-status), returns the same event to a second
// request, reports the delivery, waits for a rebuild that the worker finishes,
// and fails on a dead letter.
func TestCLI_RebuildProjection(t *testing.T) {
	ctx := context.Background()
	svc, pool := newCLIService(t)
	progress := &lockedBuffer{}
	setProjectionRebuildWait(t, 10*time.Millisecond, progress)
	var out bytes.Buffer

	if err := Run(ctx, svc, []string{"rebuild-projection", "--actor", "ops-admin", "--reason", "totals check"}, &out); err != nil {
		t.Fatalf("rebuild-projection: %v", err)
	}
	first := decodeRebuild(t, &out)
	if first.State != usage.ProjectionRebuildPending || first.AlreadyQueued || first.ActiveGeneration != 1 || first.LedgerMode != "normal" {
		t.Fatalf("queued = %+v", first)
	}

	var pending *rebuildPendingError
	err := Run(ctx, svc, []string{"rebuild-projection", "--actor", "ops-admin", "--reason", "totals check again", "--wait", "40ms"}, &out)
	if !errors.As(err, &pending) || !strings.Contains(err.Error(), "no worker has claimed it yet") {
		t.Fatalf("second request with --wait: %v", err)
	}
	again := decodeRebuild(t, &out)
	if !again.AlreadyQueued || again.EventID != first.EventID || !strings.Contains(progress.String(), "rebuild-projection: waiting: no worker has claimed it yet") {
		t.Fatalf("second request = %+v, progress %q", again, progress.String())
	}
	if err := Run(ctx, svc, []string{"projection-rebuild-status", "--event-id", first.EventID.String()}, &out); !errors.As(err, &pending) {
		t.Fatalf("status while pending: %v", err)
	}
	out.Reset()

	deliverRebuild(t, svc, pool, first.EventID)
	if err := Run(ctx, svc, []string{"projection-rebuild-status", "--event-id", first.EventID.String()}, &out); err != nil {
		t.Fatalf("status after delivery: %v", err)
	}
	if got := decodeRebuild(t, &out); got.State != usage.ProjectionRebuildDelivered || got.Receipt != "usage_projection_generation:2" || got.ActiveGeneration != 2 {
		t.Fatalf("delivered = %+v", got)
	}

	// --wait returns once the worker delivers the new request.
	done := make(chan struct{})
	go func() {
		defer close(done)
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			var id uuid.UUID
			err := pool.QueryRow(ctx, `SELECT id FROM outbox_events WHERE event_type = 'usage.projection_rebuild' AND delivered_at IS NULL AND dead_lettered_at IS NULL`).Scan(&id)
			if err == nil {
				time.Sleep(30 * time.Millisecond)
				deliverRebuild(t, svc, pool, id)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Error("no pending rebuild appeared")
	}()
	err = Run(ctx, svc, []string{"rebuild-projection", "--actor", "ops-admin", "--reason", "after restore", "--wait", "10s"}, &out)
	<-done
	if err != nil {
		t.Fatalf("rebuild-projection --wait: %v", err)
	}
	waited := decodeRebuild(t, &out)
	if waited.AlreadyQueued || waited.State != usage.ProjectionRebuildDelivered || waited.ActiveGeneration != 3 || waited.Receipt != "usage_projection_generation:3" {
		t.Fatalf("waited = %+v", waited)
	}

	if err := Run(ctx, svc, []string{"rebuild-projection", "--actor", "ops-admin", "--reason", "one more"}, &out); err != nil {
		t.Fatal(err)
	}
	last := decodeRebuild(t, &out)
	if _, err := pool.Exec(ctx, `UPDATE outbox_events SET attempt = 3, dead_lettered_at = clock_timestamp(), last_error_code = 'HANDLER_FAILED' WHERE id = $1`, last.EventID); err != nil {
		t.Fatal(err)
	}
	err = Run(ctx, svc, []string{"projection-rebuild-status", "--event-id", last.EventID.String()}, &out)
	if err == nil || errors.As(err, &pending) || !strings.Contains(err.Error(), "dead-lettered") || !strings.Contains(err.Error(), "HANDLER_FAILED") {
		t.Fatalf("status after dead letter: %v", err)
	}
	if got := decodeRebuild(t, &out); got.State != usage.ProjectionRebuildDeadLettered {
		t.Fatalf("dead lettered = %+v", got)
	}

	err = Run(ctx, svc, []string{"projection-rebuild-status", "--event-id", uuid.NewString()}, &out)
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Code != apierr.ResourceNotFound || out.Len() != 0 {
		t.Fatalf("unknown event: %v, output %q", err, out.String())
	}

	var audits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'usage_ledger.queue_projection_rebuild'`).Scan(&audits); err != nil || audits != 3 {
		t.Fatalf("audit rows = %d, %v", audits, err)
	}
}

func Test17_4_RebuildChecksLedgerAndHoldOwner(t *testing.T) {
	ctx := t.Context()
	svc, _ := newCLIService(t)
	actor, owner := uuid.NewString(), uuid.NewString()
	event, err := svc.QueueProjectionRebuild(ctx, actor, "TEST ONLY")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.HoldWorker(ctx, owner, "TEST ONLY"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"normal", "frozen"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "frozen" {
				if err := svc.FreezeIngest(ctx, owner, "TEST ONLY"); err != nil {
					t.Fatal(err)
				}
			}
			check := func(msg string) {
				t.Helper()
				if strings.Contains(msg, "release-worker") || !strings.Contains(msg, "changed_by") || !strings.Contains(msg, "updated_at") {
					t.Errorf("missing ownership check before release: %q", msg)
				}
				if mode == "frozen" {
					ledger := strings.Index(msg, "ledger is frozen")
					if ledger < 0 || ledger > strings.Index(msg, "worker hold") {
						t.Errorf("ledger restriction must come first: %q", msg)
					}
				}
			}
			progress := &lockedBuffer{}
			setProjectionRebuildWait(t, time.Millisecond, progress)
			for _, args := range [][]string{
				{"projection-rebuild-status", "--event-id", event.EventID.String()},
				{"rebuild-projection", "--actor", actor, "--reason", "TEST ONLY", "--wait", "5ms"},
			} {
				var out, stderr bytes.Buffer
				if code := finish(&stderr, Run(ctx, svc, args, &out)); code != 3 {
					t.Fatalf("%s exit %d: %s", args[0], code, stderr.String())
				}
				rb := decodeRebuild(t, &out)
				if rb.EventID != event.EventID || !rb.WorkerHeld || rb.LedgerMode != mode {
					t.Fatalf("unexpected rebuild: %+v", rb)
				}
				check(stderr.String())
			}
			check(progress.String())
		})
	}
}
