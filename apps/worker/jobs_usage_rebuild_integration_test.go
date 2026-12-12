//go:build integration

package worker

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	usagepkg "github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
)

// TestUsageProjectionRebuild_QueuedByOperatorRunsOnce queues a rebuild the way
// fvpn-usage-admin rebuild-projection does and runs the real dispatcher with the
// usage registry. While the ledger is frozen or the worker is held the event
// waits with no attempt; once both clear, one dispatch rebuilds the projection
// and the receipt names the generation readers now use.
func TestUsageProjectionRebuild_QueuedByOperatorRunsOnce(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	fixture := usagetest.New(t)
	signer := usagepkg.NewProviderSigner(fixture.Provider)
	svc, err := usagepkg.NewService(usagepkg.Config{Pool: pool, Signer: signer, LedgerEpochSigner: signer})
	if err != nil {
		t.Fatal(err)
	}
	queued, err := svc.QueueProjectionRebuild(ctx, "TEST ONLY operator", "TEST ONLY rebuild after a restore")
	if err != nil {
		t.Fatal(err)
	}
	if queued.State != usagepkg.ProjectionRebuildPending || queued.AlreadyQueued {
		t.Fatalf("queued = %+v", queued)
	}
	d, err := New(pool, UsageJobs(),
		Config{Concurrency: 1, Attempts: 3, Lease: time.Minute, JobTimeout: 30 * time.Second, Poll: 10 * time.Millisecond, Backoff: time.Millisecond, MaxBackoff: time.Second},
		nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	jobCtx := WithUsage(ctx, &UsageServices{Pool: pool, Config: fixture.Usage, Service: svc})

	recoverySetMode(t, pool, "frozen")
	if worked, err := d.Once(jobCtx); worked || err != nil {
		t.Fatalf("frozen Once = %v, %v", worked, err)
	}
	recoverySetMode(t, pool, "normal")
	holdSet(t, pool, true, "TEST ONLY restore")
	if worked, err := d.Once(jobCtx); worked || err != nil {
		t.Fatalf("held Once = %v, %v", worked, err)
	}
	waiting, err := svc.ProjectionRebuildStatus(ctx, queued.EventID)
	if err != nil {
		t.Fatal(err)
	}
	if waiting.State != usagepkg.ProjectionRebuildPending || waiting.Attempt != 0 || !waiting.WorkerHeld {
		t.Fatalf("while held = %+v", waiting)
	}

	holdSet(t, pool, false, "")
	if worked, err := d.Once(jobCtx); !worked || err != nil {
		t.Fatalf("Once = %v, %v", worked, err)
	}
	done, err := svc.ProjectionRebuildStatus(ctx, queued.EventID)
	if err != nil {
		t.Fatal(err)
	}
	want := queued.ActiveGeneration + 1
	if done.State != usagepkg.ProjectionRebuildDelivered || done.ActiveGeneration != want ||
		done.Receipt != fmt.Sprintf("usage_projection_generation:%d", want) || done.DeliveredAt == nil || done.Attempt != 1 {
		t.Fatalf("after dispatch = %+v, want generation %d", done, want)
	}
	if worked, err := d.Once(jobCtx); worked || err != nil {
		t.Fatalf("second Once = %v, %v", worked, err)
	}
}
