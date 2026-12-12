//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
)

func TestCLI_FreezeRecoveryCompleteAdjustAndAudit(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)

	uFix := usagetest.New(t)
	ps := usage.NewProviderSigner(uFix.Provider)
	svc, err := usage.NewService(usage.Config{
		Pool:              pool,
		Signer:            ps,
		LedgerEpochSigner: ps,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	adminID := uuid.New()
	memberID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO members (id, email, display_name, status)
		VALUES ($1, 'cli-member@example.com', 'CLI Member', 'active')
	`, memberID); err != nil {
		t.Fatalf("insert member: %v", err)
	}

	// 1. freeze
	var out bytes.Buffer
	if err := Run(ctx, svc, []string{"freeze", "--actor", adminID.String(), "--reason", "planned restore"}, &out); err != nil {
		t.Fatalf("Run freeze: %v", err)
	}
	var frozen struct {
		Status     string `json:"status"`
		WorkerHold struct {
			Held      bool   `json:"held"`
			Reason    string `json:"reason"`
			ChangedBy string `json:"changed_by"`
		} `json:"worker_hold"`
	}
	if err := json.Unmarshal(out.Bytes(), &frozen); err != nil {
		t.Fatalf("unmarshal freeze output %q: %v", out.String(), err)
	}
	if frozen.Status != "frozen" || !frozen.WorkerHold.Held || frozen.WorkerHold.ChangedBy != adminID.String() ||
		frozen.WorkerHold.Reason != usage.RecoveryWorkerHoldReason("planned restore") {
		t.Fatalf("freeze output = %s, want the ledger frozen and the worker held", out.String())
	}

	// 2. begin-recovery
	out.Reset()
	if err := Run(ctx, svc, []string{"begin-recovery", "--actor", adminID.String(), "--reason", "restore snapshot"}, &out); err != nil {
		t.Fatalf("Run begin-recovery: %v", err)
	}
	var recState usage.RecoveryState
	if err := json.Unmarshal(out.Bytes(), &recState); err != nil {
		t.Fatalf("unmarshal begin-recovery output: %v", err)
	}
	rawRecEnv, err := recState.SignedRecord.MarshalCanonical()
	if err != nil {
		t.Fatalf("MarshalCanonical: %v", err)
	}
	if _, _, err := envelope.Verify(rawRecEnv, uFix.CentralTrust, envelope.PurposeLedgerEpoch, time.Now().UTC()); err != nil {
		t.Fatalf("Verify recovery record with PurposeLedgerEpoch: %v", err)
	}

	// 3. complete-recovery: refused until the worker's catch-up runs finish,
	// then --wait completes once they do.
	out.Reset()
	err = Run(ctx, svc, []string{"complete-recovery", "--actor", adminID.String()}, &out)
	if !waitingForRecovery(err) || !strings.Contains(err.Error(), "recovery catch-up has not finished") || out.Len() != 0 {
		t.Fatalf("Run complete-recovery before catch-up: err %v output %q, want a catch-up refusal and no output", err, out.String())
	}
	progress := &lockedBuffer{}
	setCompleteRecoveryWait(t, 10*time.Millisecond, progress)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, svc, []string{"complete-recovery", "--actor", adminID.String(), "--wait", "1m"}, &out)
	}()
	waitFor(t, func() bool {
		return strings.Contains(progress.String(), "complete-recovery: waiting: STATE_CONFLICT: recovery catch-up has not finished")
	})
	time.Sleep(100 * time.Millisecond) // several more polls see the same reason
	usagetest.CompleteRecoveryCatchUp(t, pool)
	if err := <-done; err != nil {
		t.Fatalf("Run complete-recovery --wait: %v", err)
	}
	if n := strings.Count(progress.String(), "\n"); n != 1 {
		t.Fatalf("progress repeated an unchanged reason: %q", progress.String())
	}
	var completed struct {
		Status     string              `json:"status"`
		Actor      string              `json:"actor"`
		RecoveryID uuid.UUID           `json:"recovery_id"`
		CatchUp    []usage.CatchUpStep `json:"catch_up"`
		DeadLetter map[string]int      `json:"dead_lettered_since_recovery"`
	}
	if err := json.Unmarshal(out.Bytes(), &completed); err != nil {
		t.Fatalf("unmarshal complete-recovery output %q: %v", out.String(), err)
	}
	if completed.Status != "normal" || completed.Actor != adminID.String() || completed.RecoveryID != recState.RecoveryID ||
		len(completed.CatchUp) != 2 || completed.CatchUp[0].Status != usage.CatchUpDone || completed.CatchUp[1].Status != usage.CatchUpDone ||
		completed.DeadLetter == nil || len(completed.DeadLetter) != 0 {
		t.Fatalf("complete-recovery output = %s", out.String())
	}

	// 4. adjust
	out.Reset()
	if err := Run(ctx, svc, []string{
		"adjust",
		"--member-id", memberID.String(),
		"--period", "2026-10",
		"--upload-bytes", "-1024",
		"--download-bytes", "-2048",
		"--actor", adminID.String(),
		"--reason", "operator correction",
	}, &out); err != nil {
		t.Fatalf("Run adjust: %v", err)
	}

	// 5. drill-down
	out.Reset()
	if err := Run(ctx, svc, []string{
		"drill-down",
		"--member-id", memberID.String(),
		"--period", "2026-10",
	}, &out); err != nil {
		t.Fatalf("Run drill-down: %v", err)
	}

	// Verify all 4 mutating commands wrote valid audit rows with 0 anomalies.
	auditStore := &audit.Store{Pool: pool}
	page, err := auditStore.List(ctx, api.ListAuditEventsParams{})
	if err != nil {
		t.Fatalf("auditStore.List: %v", err)
	}
	if auditStore.AnomalyCount() != 0 {
		t.Fatalf("expected 0 audit anomalies, got %d", auditStore.AnomalyCount())
	}
	if len(page.Items) < 4 {
		t.Fatalf("expected at least 4 audit events, got %d", len(page.Items))
	}
	for _, item := range page.Items {
		switch item.Action {
		case "usage_ledger.freeze", "usage_ledger.begin_recovery", "usage_ledger.complete_recovery":
			if item.Resource.Type != api.ResourceTypeFleetConfig || uuid.UUID(item.Resource.Id).String() != "00000000-0000-0000-0000-000000000001" {
				t.Fatalf("%s resource = %+v, want fleet_config:00000000-0000-0000-0000-000000000001 (D-051)", item.Action, item.Resource)
			}
			afterMap, err := item.Changes.After.Get()
			if err != nil {
				t.Fatalf("%s missing changes.after metadata: %v", item.Action, err)
			}
			if got, _ := afterMap["usage_ledger_id"].(string); got != "00000000-0000-0000-0000-000000000130" {
				t.Fatalf("%s changes.after.usage_ledger_id = %q, want 00000000-0000-0000-0000-000000000130", item.Action, got)
			}
			if item.Action != "usage_ledger.freeze" {
				if got, _ := afterMap["recovery_id"].(string); got != recState.RecoveryID.String() {
					t.Fatalf("%s changes.after.recovery_id = %q, want %s", item.Action, got, recState.RecoveryID)
				}
			}
		}
	}
}

// lockedBuffer is a bytes.Buffer safe for one writer and one reader.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func setCompleteRecoveryWait(t *testing.T, poll time.Duration, progress *lockedBuffer) {
	t.Helper()
	oldPoll, oldProgress := completeRecoveryPoll, completeRecoveryProgress
	completeRecoveryPoll, completeRecoveryProgress = poll, progress
	t.Cleanup(func() { completeRecoveryPoll, completeRecoveryProgress = oldPoll, oldProgress })
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 10s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func newCLIService(t *testing.T) (*usage.Service, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	uFix := usagetest.New(t)
	ps := usage.NewProviderSigner(uFix.Provider)
	svc, err := usage.NewService(usage.Config{Pool: pool, Signer: ps, LedgerEpochSigner: ps})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, pool
}

// TestCLI_CompleteRecoveryWaitAndSkip proves --wait gives up with the last
// refusal when time runs out, does not wait on a refusal that waiting cannot
// fix, and that --skip-catch-up completes without the catch-up and is audited.
func TestCLI_CompleteRecoveryWaitAndSkip(t *testing.T) {
	ctx := context.Background()
	svc, pool := newCLIService(t)
	progress := &lockedBuffer{}
	setCompleteRecoveryWait(t, 10*time.Millisecond, progress)
	var out bytes.Buffer

	// In normal mode the refusal is final: --wait returns at once.
	started := time.Now()
	err := Run(ctx, svc, []string{"complete-recovery", "--actor", "ops-admin", "--wait", "5s"}, &out)
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Code != apierr.StateConflict || waitingForRecovery(err) || time.Since(started) > 2*time.Second {
		t.Fatalf("complete-recovery --wait in normal mode: err %v after %s, want an immediate final refusal", err, time.Since(started))
	}
	if progress.String() != "" {
		t.Fatalf("progress written for a final refusal: %q", progress.String())
	}

	if err := Run(ctx, svc, []string{"begin-recovery", "--actor", "ops-admin", "--reason", "restore snapshot"}, &out); err != nil {
		t.Fatalf("Run begin-recovery: %v", err)
	}
	var recState usage.RecoveryState
	if err := json.Unmarshal(out.Bytes(), &recState); err != nil {
		t.Fatalf("unmarshal begin-recovery output: %v", err)
	}

	// --wait runs out: the last refusal comes back, still a catch-up refusal.
	out.Reset()
	err = Run(ctx, svc, []string{"complete-recovery", "--actor", "ops-admin", "--wait", "50ms"}, &out)
	if !waitingForRecovery(err) || !strings.Contains(err.Error(), "still refused after waiting 50ms") || out.Len() != 0 {
		t.Fatalf("complete-recovery --wait 50ms: err %v output %q", err, out.String())
	}

	// --skip-catch-up completes and audits the reason.
	err = Run(ctx, svc, []string{"complete-recovery", "--actor", "ops-admin", "--skip-catch-up", "worker down during drill"}, &out)
	if err != nil {
		t.Fatalf("complete-recovery --skip-catch-up: %v", err)
	}
	var completed struct {
		Status  string              `json:"status"`
		CatchUp []usage.CatchUpStep `json:"catch_up"`
		Reason  string              `json:"catch_up_skipped_reason"`
	}
	if err := json.Unmarshal(out.Bytes(), &completed); err != nil {
		t.Fatalf("unmarshal complete-recovery output %q: %v", out.String(), err)
	}
	if completed.Status != "normal" || completed.Reason != "worker down during drill" || len(completed.CatchUp) != 2 ||
		completed.CatchUp[0].Status != usage.CatchUpSkipped || completed.CatchUp[1].Status != usage.CatchUpSkipped {
		t.Fatalf("complete-recovery --skip-catch-up output = %s", out.String())
	}
	var reason string
	if err := pool.QueryRow(ctx, `SELECT after_diff->>'catch_up_skipped_reason' FROM audit_events
		WHERE action = 'usage_ledger.complete_recovery' AND after_diff->>'recovery_id' = $1`, recState.RecoveryID.String()).Scan(&reason); err != nil || reason != "worker down during drill" {
		t.Fatalf("audit catch_up_skipped_reason = %q, %v", reason, err)
	}
}

// TestCLI_CompleteRecoveryWaitsForNodes proves --wait keeps waiting while a
// serving node has not reported since the restore, and --accept-waiting-node
// with --accept-waiting-reason completes with that node and audits it.
func TestCLI_CompleteRecoveryWaitsForNodes(t *testing.T) {
	ctx := context.Background()
	svc, pool := newCLIService(t)
	progress := &lockedBuffer{}
	setCompleteRecoveryWait(t, 10*time.Millisecond, progress)
	node, inc := uuid.New(), uuid.New()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO nodes(id, lifecycle_state, provisioning_state) VALUES ($1, 'registered', 'ready')`, []any{node}},
		{`INSERT INTO node_incarnations(id, node_id, public_key_fingerprint, os, arch)
			VALUES ($1, $2, decode(repeat('55', 32), 'hex'), 'ubuntu', 'amd64')`, []any{inc, node}},
		{`UPDATE nodes SET current_incarnation_id = $2, resource_version = resource_version + 1 WHERE id = $1`, []any{node, inc}},
	} {
		if _, err := pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatalf("seed node: %v", err)
		}
	}
	var out bytes.Buffer
	if err := Run(ctx, svc, []string{"begin-recovery", "--actor", "ops-admin", "--reason", "restore snapshot"}, &out); err != nil {
		t.Fatalf("Run begin-recovery: %v", err)
	}
	usagetest.CompleteRecoveryCatchUp(t, pool)

	out.Reset()
	err := Run(ctx, svc, []string{"complete-recovery", "--actor", "ops-admin", "--wait", "50ms"}, &out)
	if !waitingForRecovery(err) || !strings.Contains(err.Error(), "still refused after waiting 50ms") ||
		!strings.Contains(err.Error(), "node "+node.String()+" waits for observation, usage, policy") || out.Len() != 0 {
		t.Fatalf("complete-recovery --wait 50ms with a node waiting: err %v output %q", err, out.String())
	}
	if !strings.Contains(progress.String(), "complete-recovery: waiting: STATE_CONFLICT: 1 serving node has not caught up") {
		t.Fatalf("progress = %q", progress.String())
	}

	err = Run(ctx, svc, []string{"complete-recovery", "--actor", "ops-admin",
		"--accept-waiting-node", node.String(), "--accept-waiting-reason", "exit replaced"}, &out)
	if err != nil {
		t.Fatalf("complete-recovery --accept-waiting-node: %v", err)
	}
	var completed struct {
		Status string              `json:"status"`
		Nodes  []usage.WaitingNode `json:"accepted_waiting_nodes"`
		Reason string              `json:"accepted_waiting_reason"`
	}
	if err := json.Unmarshal(out.Bytes(), &completed); err != nil {
		t.Fatalf("unmarshal complete-recovery output %q: %v", out.String(), err)
	}
	if completed.Status != "normal" || completed.Reason != "exit replaced" || len(completed.Nodes) != 1 ||
		completed.Nodes[0].NodeID != node || completed.Nodes[0].NodeIncarnationID != inc {
		t.Fatalf("complete-recovery --accept-waiting-node output = %s", out.String())
	}
	var audited string
	if err := pool.QueryRow(ctx, `SELECT after_diff->'accepted_waiting_nodes'->0->>'node_id' FROM audit_events
		WHERE action = 'usage_ledger.complete_recovery' AND after_diff->>'accepted_waiting_reason' = 'exit replaced'`).Scan(&audited); err != nil || audited != node.String() {
		t.Fatalf("audit accepted node = %q, %v", audited, err)
	}
}

// TestCLI_HoldAndReleaseWorker proves hold-worker sets the hold with its
// reason and audits it, holding again replaces the reason, release-worker
// clears it and audits once, and a second release changes nothing.
func TestCLI_HoldAndReleaseWorker(t *testing.T) {
	ctx := context.Background()
	svc, pool := newCLIService(t)
	actor := uuid.New().String()
	run := func(args ...string) map[string]any {
		t.Helper()
		var out bytes.Buffer
		if err := Run(ctx, svc, args, &out); err != nil {
			t.Fatalf("Run %v: %v", args, err)
		}
		var got struct {
			WorkerHold map[string]any `json:"worker_hold"`
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.WorkerHold == nil {
			t.Fatalf("Run %v output %q: %v", args, out.String(), err)
		}
		return got.WorkerHold
	}
	actions := func() []string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT action FROM audit_events WHERE action LIKE 'worker.%' ORDER BY occurred_at, id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var a string
			if err := rows.Scan(&a); err != nil {
				t.Fatal(err)
			}
			out = append(out, a)
		}
		return out
	}

	if h := run("hold-worker", "--actor", actor, "--reason", "restore drill"); h["held"] != true || h["reason"] != "restore drill" || h["changed_by"] != actor {
		t.Fatalf("hold-worker = %v", h)
	}
	if h := run("hold-worker", "--actor", actor, "--reason", "withdrawals not yet applied"); h["held"] != true || h["reason"] != "withdrawals not yet applied" {
		t.Fatalf("second hold-worker = %v", h)
	}
	var held bool
	if err := pool.QueryRow(ctx, `SELECT held FROM worker_hold`).Scan(&held); err != nil || !held {
		t.Fatalf("worker_hold.held = %v, %v", held, err)
	}
	if h := run("release-worker", "--actor", actor, "--reason", "drill finished"); h["held"] != false || h["reason"] != "" {
		t.Fatalf("release-worker = %v", h)
	}
	if h := run("release-worker", "--actor", actor); h["held"] != false {
		t.Fatalf("second release-worker = %v", h)
	}
	if got := strings.Join(actions(), ","); got != "worker.hold,worker.hold,worker.release" {
		t.Fatalf("audit actions = %s", got)
	}

	auditStore := &audit.Store{Pool: pool}
	page, err := auditStore.List(ctx, api.ListAuditEventsParams{})
	if err != nil {
		t.Fatal(err)
	}
	if auditStore.AnomalyCount() != 0 {
		t.Fatalf("audit anomalies = %d", auditStore.AnomalyCount())
	}
	seen := 0
	for _, item := range page.Items {
		if !strings.HasPrefix(item.Action, "worker.") {
			continue
		}
		seen++
		if item.Resource.Type != api.ResourceTypeFleetConfig || uuid.UUID(item.Resource.Id).String() != "00000000-0000-0000-0000-000000000001" {
			t.Fatalf("%s resource = %+v", item.Action, item.Resource)
		}
		after, err := item.Changes.After.Get()
		if err != nil || after["worker_hold_id"] != "00000000-0000-0000-0000-000000000197" {
			t.Fatalf("%s changes.after = %v, %v", item.Action, after, err)
		}
	}
	if seen != 3 {
		t.Fatalf("listed %d worker audit events, want 3", seen)
	}

	var out bytes.Buffer
	err = Run(ctx, svc, []string{"hold-worker", "--actor", actor, "--reason", "  "}, &out)
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || out.Len() != 0 {
		t.Fatalf("blank reason = %v, output %q", err, out.String())
	}
}

// TestCLI_RecoveryStatus proves recovery-status refuses outside reconciling
// with no output, prints the report and returns notReadyError while the
// catch-up runs, and returns nil once nothing waits. With no nodes, the
// catch-up is all there is to wait for.
func TestCLI_RecoveryStatus(t *testing.T) {
	ctx := context.Background()
	svc, pool := newCLIService(t)
	var out bytes.Buffer

	err := Run(ctx, svc, []string{"recovery-status"}, &out)
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Code != apierr.StateConflict || out.Len() != 0 {
		t.Fatalf("recovery-status in normal mode: err %v output %q", err, out.String())
	}

	if err := Run(ctx, svc, []string{"begin-recovery", "--actor", "ops-admin", "--reason", "restore snapshot"}, &out); err != nil {
		t.Fatalf("Run begin-recovery: %v", err)
	}
	var recState usage.RecoveryState
	if err := json.Unmarshal(out.Bytes(), &recState); err != nil {
		t.Fatalf("unmarshal begin-recovery output: %v", err)
	}

	out.Reset()
	err = Run(ctx, svc, []string{"recovery-status"}, &out)
	var notReady *notReadyError
	if !errors.As(err, &notReady) || err.Error() != "recovery is not ready: waiting for catch_up" {
		t.Fatalf("recovery-status before catch-up: err %v", err)
	}
	var report usage.RecoveryReadiness
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal recovery-status output %q: %v", out.String(), err)
	}
	if report.Ready || report.RecoveryID != recState.RecoveryID || report.LedgerEpoch != recState.NewLedgerEpoch ||
		len(report.CatchUp) != 2 || report.Nodes == nil || len(report.Nodes) != 0 {
		t.Fatalf("recovery-status before catch-up = %s", out.String())
	}

	usagetest.CompleteRecoveryCatchUp(t, pool)
	out.Reset()
	if err := Run(ctx, svc, []string{"recovery-status"}, &out); err != nil {
		t.Fatalf("recovery-status after catch-up: %v", err)
	}
	report = usage.RecoveryReadiness{}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || !report.Ready || !report.CompleteRecoveryOK || len(report.WaitingFor) != 0 {
		t.Fatalf("recovery-status after catch-up = %s, %v", out.String(), err)
	}
}
