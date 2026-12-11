//go:build integration

package usage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// waitForLockWait polls until a backend in this test database, other than
// exclude, is waiting on a lock while running a query that contains fragment.
// It returns that backend's pid and the pids blocking it.
func waitForLockWait(ctx context.Context, pool *pgxpool.Pool, exclude int, fragment string) (int, []int32, error) {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var pid int
		var blockers []int32
		err := pool.QueryRow(ctx, `SELECT pid, pg_blocking_pids(pid) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND pid <> $1
			AND position($2 in query) > 0 LIMIT 1`, exclude, fragment).Scan(&pid, &blockers)
		if err == nil {
			return pid, blockers, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, nil, err
		}
		select {
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func blockedBy(blockers []int32, pid int) bool {
	for _, b := range blockers {
		if b == int32(pid) {
			return true
		}
	}
	return false
}

// ledgerHold runs a recovery operation that locks usage_ledger_state FOR UPDATE
// and then the registered nodes (FreezeIngest, and BeginRecovery outside frozen
// mode, D-095). A gate transaction holds node1, so the operation stops there
// with the ledger row locked until release.
type ledgerHold struct {
	t       *testing.T
	ctx     context.Context
	env     *testEnv
	gate    pgx.Tx
	pid     int
	opErr   chan error
	running []chan struct{}
}

func holdLedger(t *testing.T, ctx context.Context, env *testEnv, op func(context.Context) error) *ledgerHold {
	t.Helper()
	gate, err := env.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h := &ledgerHold{t: t, ctx: ctx, env: env, gate: gate, opErr: make(chan error, 1)}
	// Registered after dbtest's cleanup, so it runs first: the test database is
	// dropped only after the gate is gone and every goroutine has returned.
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_ = gate.Rollback(cleanup)
		for _, done := range h.running {
			select {
			case <-done:
			case <-cleanup.Done():
				t.Error("goroutine did not stop")
			}
		}
	})
	var gatePID int
	if err := gate.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&gatePID); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.Exec(ctx, `SELECT id FROM nodes WHERE id = $1 FOR UPDATE`, env.node1); err != nil {
		t.Fatal(err)
	}
	h.spawn(func() { h.opErr <- op(ctx) })
	pid, blockers, err := waitForLockWait(ctx, env.pool, gatePID, "lifecycle_state IN")
	if err != nil || !blockedBy(blockers, gatePID) {
		t.Fatalf("recovery operation did not wait on the node gate: blockers=%v error=%v", blockers, err)
	}
	h.pid = pid
	return h
}

func (h *ledgerHold) spawn(f func()) {
	done := make(chan struct{})
	h.running = append(h.running, done)
	go func() {
		defer close(done)
		f()
	}()
}

// startWaiter runs batch in the background and returns once it waits on the
// held ledger row, checking that the stream checkpoint is still free.
func (h *ledgerHold) startWaiter(batch func(context.Context) error) chan error {
	h.t.Helper()
	errs := make(chan error, 1)
	h.spawn(func() { errs <- batch(h.ctx) })
	_, blockers, err := waitForLockWait(h.ctx, h.env.pool, h.pid, "usage_ledger_state")
	if err != nil || !blockedBy(blockers, h.pid) {
		h.t.Fatalf("batch did not wait on the held ledger row: blockers=%v error=%v", blockers, err)
	}
	// BeginRecovery rewrites this checkpoint after the nodes; a waiter that
	// held it would make the two transactions wait on each other.
	if _, err := h.env.pool.Exec(h.ctx, `SELECT id FROM usage_checkpoints
		WHERE node_id = $1 AND incarnation_id = $2 FOR UPDATE NOWAIT`, h.env.node1, h.env.inc1); err != nil {
		h.t.Fatalf("batch held its stream checkpoint while waiting for the ledger: %v", err)
	}
	return errs
}

func (h *ledgerHold) release() error {
	h.t.Helper()
	if err := h.gate.Commit(h.ctx); err != nil {
		h.t.Fatalf("release node gate: %v", err)
	}
	return <-h.opErr
}

var lockOrderMeterEpoch = uuid.MustParse("0193f1d0-0000-7000-8000-00000000a001")

func lockOrderEvent(t *testing.T, env *testEnv, seq uint64) api.UsageEvent {
	t.Helper()
	start := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC).Add(time.Duration(seq-1) * time.Minute)
	return makeSignedEvent(t, env.identity1, seq, lockOrderMeterEpoch, start, start.Add(time.Minute), api.UsageQualityComplete, nil, []api.UsageRecord{{
		MemberId: env.memberA, DeviceId: env.deviceA, BindingRevision: 1,
		PeriodId: "2026-10", UploadBytes: 10, DownloadBytes: 20,
	}})
}

func lockOrderIngest(env *testEnv, events ...api.UsageEvent) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := env.svc.IngestBatch(ctx, env.identity1, api.UsageBatchRequest{
			NodeId: env.node1, NodeIncarnationId: env.inc1, Events: events,
		})
		return err
	}
}

func lockOrderRecovery(env *testEnv) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := env.svc.BeginRecovery(ctx, usage.RecoveryRequest{
			RestoredTo: env.now, AffectedSince: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
			Reason: "TEST ONLY lock order", Actor: "ops-admin",
		})
		return err
	}
}

func countNode1Events(t *testing.T, ctx context.Context, env *testEnv) int {
	t.Helper()
	var n int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM usage_events WHERE node_id = $1`, env.node1).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// BeginRecovery locks usage_ledger_state and then rewrites every stream
// checkpoint (§17.3 steps 2-3). An ingest that arrives while a recovery holds
// the ledger waits for the ledger without holding its stream checkpoint, so the
// recovery finishes and the ingest is told the epoch changed.
func Test17_3_IngestWaitsForRecoveryLedgerWithoutCheckpoint(t *testing.T) {
	env := setupTestEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The first event creates the stream checkpoint that BeginRecovery rewrites.
	if err := lockOrderIngest(env, lockOrderEvent(t, env, 1))(ctx); err != nil {
		t.Fatalf("IngestBatch(seq 1): %v", err)
	}

	hold := holdLedger(t, ctx, env, lockOrderRecovery(env))
	ingestErr := hold.startWaiter(lockOrderIngest(env, lockOrderEvent(t, env, 2)))
	if err := hold.release(); err != nil {
		t.Fatalf("BeginRecovery: %v", err)
	}
	var ae *apierr.Error
	if err := <-ingestErr; !errors.As(err, &ae) || ae.Code != apierr.LedgerEpochMismatch {
		t.Fatalf("ingest after recovery = %v, want %s", err, apierr.LedgerEpochMismatch)
	}
	if n := countNode1Events(t, ctx, env); n != 1 {
		t.Fatalf("usage_events for node1 = %d, want 1", n)
	}
}

// A replay_unavailable report takes the same order while the ledger is
// reconciling: a second BeginRecovery that holds the ledger finishes, and the
// report is told the epoch changed and records nothing.
func Test17_3_ReplayUnavailableWaitsForRecoveryLedgerWithoutCheckpoint(t *testing.T) {
	env := setupTestEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := lockOrderIngest(env, lockOrderEvent(t, env, 1))(ctx); err != nil {
		t.Fatalf("IngestBatch(seq 1): %v", err)
	}
	if err := lockOrderRecovery(env)(ctx); err != nil {
		t.Fatalf("first BeginRecovery: %v", err)
	}
	state, err := env.svc.GetLedgerState(ctx)
	if err != nil || state.Mode != usage.LedgerModeReconciling {
		t.Fatalf("ledger mode = %s (error %v), want reconciling", state.Mode, err)
	}

	hold := holdLedger(t, ctx, env, lockOrderRecovery(env))
	ranges := []api.ReplayUnavailableRange{{StartSeq: 2, EndSeq: 3, Reason: api.ReplayUnavailableRangeReasonLocalDataLost}}
	replayErr := hold.startWaiter(func(ctx context.Context) error {
		_, err := env.svc.IngestBatch(ctx, env.identity1, api.UsageBatchRequest{
			NodeId: env.node1, NodeIncarnationId: env.inc1,
			LedgerEpoch:       presence.NewNullableWithValue(state.LedgerEpoch),
			ReplayUnavailable: &ranges,
		})
		return err
	})
	if err := hold.release(); err != nil {
		t.Fatalf("second BeginRecovery: %v", err)
	}
	var ae *apierr.Error
	if err := <-replayErr; !errors.As(err, &ae) || ae.Code != apierr.LedgerEpochMismatch {
		t.Fatalf("replay_unavailable after recovery = %v, want %s", err, apierr.LedgerEpochMismatch)
	}
	if n := countNode1Events(t, ctx, env); n != 1 {
		t.Fatalf("usage_events for node1 = %d, want 1 (no tombstones)", n)
	}
}

// A freeze that commits after IngestBatch's first ledger read, while the event
// waits for its share lock, refuses the event: the mode read under the lock is
// the fence (§17.3 step 1).
func Test17_3_FreezeCommittedDuringIngestRefusesEvent(t *testing.T) {
	env := setupTestEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The first event creates the checkpoint row that startWaiter probes.
	if err := lockOrderIngest(env, lockOrderEvent(t, env, 1))(ctx); err != nil {
		t.Fatalf("IngestBatch(seq 1): %v", err)
	}

	hold := holdLedger(t, ctx, env, func(ctx context.Context) error {
		return env.svc.FreezeIngest(ctx, "ops-admin", "TEST ONLY freeze during ingest")
	})
	ingestErr := hold.startWaiter(lockOrderIngest(env, lockOrderEvent(t, env, 2)))
	if err := hold.release(); err != nil {
		t.Fatalf("FreezeIngest: %v", err)
	}
	var ae *apierr.Error
	if err := <-ingestErr; !errors.As(err, &ae) || ae.Code != apierr.DependencyUnavailable {
		t.Fatalf("ingest after freeze = %v, want %s", err, apierr.DependencyUnavailable)
	}
	if n := countNode1Events(t, ctx, env); n != 1 {
		t.Fatalf("usage_events for node1 = %d, want 1", n)
	}
}
