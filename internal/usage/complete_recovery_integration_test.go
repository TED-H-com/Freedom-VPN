//go:build integration

package usage_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// completeRecoveryView is what complete-recovery may change: the ledger mode,
// the active recovery record, the rollup reconciliation flag and the audit trail.
type completeRecoveryView struct {
	Mode                string
	RecordStatus        string
	RollupsReconciling  int
	CompleteAuditRows   int
	CompletedRecordRows int
}

func readCompleteRecoveryView(t *testing.T, env *testEnv) completeRecoveryView {
	t.Helper()
	var v completeRecoveryView
	if err := env.pool.QueryRow(context.Background(), `
		SELECT s.mode::text,
		       coalesce((SELECT r.status FROM usage_recovery_records r WHERE r.id = e.recovery_record_id), ''),
		       (SELECT count(*) FROM usage_rollups WHERE reconciliation_in_progress),
		       (SELECT count(*) FROM audit_events WHERE action = 'usage_ledger.complete_recovery'),
		       (SELECT count(*) FROM usage_recovery_records WHERE status = 'completed')
		FROM usage_ledger_state s
		JOIN usage_ledger_epochs e ON e.id = s.current_epoch
	`).Scan(&v.Mode, &v.RecordStatus, &v.RollupsReconciling, &v.CompleteAuditRows, &v.CompletedRecordRows); err != nil {
		t.Fatalf("read complete-recovery view: %v", err)
	}
	return v
}

func requireStateConflict(t *testing.T, err error, wantInMessage ...string) *apierr.Error {
	t.Helper()
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Code != apierr.StateConflict {
		t.Fatalf("CompleteRecovery error = %v, want %s", err, apierr.StateConflict)
	}
	for _, want := range wantInMessage {
		if !strings.Contains(ae.Message, want) {
			t.Fatalf("CompleteRecovery message %q does not mention %q", ae.Message, want)
		}
	}
	return ae
}

// TestCompleteRecovery_RequiresReconcilingMode proves complete-recovery refuses
// to run outside reconciling mode: in normal mode it would only write a false
// audit row, and from frozen it would skip begin-recovery's new ledger epoch,
// checkpoint reset and D-095 hold altogether (§17.3 steps 2-6).
func TestCompleteRecovery_RequiresReconcilingMode(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()

	err := env.svc.CompleteRecovery(ctx, "ops-admin")
	requireStateConflict(t, err, "normal", "begin-recovery")
	if got, want := readCompleteRecoveryView(t, env), (completeRecoveryView{Mode: "normal"}); got != want {
		t.Fatalf("after refused complete in normal mode: %+v, want %+v", got, want)
	}

	if err := env.svc.FreezeIngest(ctx, "ops-admin", "restore drill"); err != nil {
		t.Fatalf("FreezeIngest: %v", err)
	}
	err = env.svc.CompleteRecovery(ctx, "ops-admin")
	requireStateConflict(t, err, "frozen", "begin-recovery")
	if got, want := readCompleteRecoveryView(t, env), (completeRecoveryView{Mode: "frozen"}); got != want {
		t.Fatalf("after refused complete in frozen mode: %+v, want %+v", got, want)
	}

	// The same holds after an earlier recovery, when the current epoch already
	// names a (completed) recovery record.
	if _, err := env.svc.BeginRecovery(ctx, usage.RecoveryRequest{RestoredTo: env.now, Reason: "restore drill", Actor: "ops-admin"}); err != nil {
		t.Fatalf("BeginRecovery: %v", err)
	}
	usagetest.CompleteRecoveryCatchUp(t, env.pool)
	if _, err := usagetest.CompleteRecoveryAcceptingNodes(t, env.svc, "ops-admin"); err != nil {
		t.Fatalf("CompleteRecovery with nothing to replay: %v", err)
	}
	if err := env.svc.FreezeIngest(ctx, "ops-admin", "second restore drill"); err != nil {
		t.Fatalf("FreezeIngest: %v", err)
	}
	err = env.svc.CompleteRecovery(ctx, "ops-admin")
	requireStateConflict(t, err, "frozen", "begin-recovery")
	want := completeRecoveryView{Mode: "frozen", RecordStatus: "completed", CompleteAuditRows: 1, CompletedRecordRows: 1}
	if got := readCompleteRecoveryView(t, env); got != want {
		t.Fatalf("after refused complete in frozen mode after a recovery: %+v, want %+v", got, want)
	}
}

// TestCompleteRecovery_WaitsForUnresolvedReplay proves complete-recovery stays
// refused while a current stream still has a sequence gap, names the stream,
// changes nothing, and succeeds once the node replays or reports the range
// unavailable (§17.3 step 9, §17.4 step 5). A revoked incarnation can no longer
// replay or report, so its gap does not hold the ledger.
func TestCompleteRecovery_WaitsForUnresolvedReplay(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	meterEpoch := uuid.New()
	base := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	record := func(member, device uuid.UUID) []api.UsageRecord {
		return []api.UsageRecord{{
			MemberId:        member,
			DeviceId:        device,
			BindingRevision: 1,
			PeriodId:        "2026-10",
			UploadBytes:     100,
			DownloadBytes:   200,
		}}
	}
	ingest := func(identity usage.NodeIdentity, epoch presence.Nullable[uuid.UUID], events ...api.UsageEvent) {
		t.Helper()
		if _, err := env.svc.IngestBatch(ctx, identity, api.UsageBatchRequest{
			NodeId:            identity.NodeID,
			NodeIncarnationId: identity.NodeIncarnationID,
			Events:            events,
			LedgerEpoch:       epoch,
		}); err != nil {
			t.Fatalf("IngestBatch: %v", err)
		}
	}

	// node1 holds seq 1 and 4 (gap 2..3); node2 holds seq 1 and 3 (gap 2).
	ingest(env.identity1, presence.NewNullNullable[uuid.UUID](),
		makeSignedEvent(t, env.identity1, 1, meterEpoch, base, base.Add(time.Minute), api.UsageQualityComplete, nil, record(env.memberA, env.deviceA)),
		makeSignedEvent(t, env.identity1, 4, meterEpoch, base.Add(3*time.Minute), base.Add(4*time.Minute), api.UsageQualityComplete, nil, record(env.memberA, env.deviceA)))
	ingest(env.identity2, presence.NewNullNullable[uuid.UUID](),
		makeSignedEvent(t, env.identity2, 1, meterEpoch, base, base.Add(time.Minute), api.UsageQualityComplete, nil, record(env.memberB, env.deviceB)),
		makeSignedEvent(t, env.identity2, 3, meterEpoch, base.Add(2*time.Minute), base.Add(3*time.Minute), api.UsageQualityComplete, nil, record(env.memberB, env.deviceB)))

	rec, err := env.svc.BeginRecovery(ctx, usage.RecoveryRequest{
		RestoredTo:    env.now,
		AffectedSince: base,
		Reason:        "restore drill",
		Actor:         "ops-admin",
	})
	if err != nil {
		t.Fatalf("BeginRecovery: %v", err)
	}
	usagetest.CompleteRecoveryCatchUp(t, env.pool)
	before := readCompleteRecoveryView(t, env)
	if before.Mode != "reconciling" || before.RecordStatus != "reconciling" || before.RollupsReconciling == 0 {
		t.Fatalf("after BeginRecovery: %+v, want reconciling with rollups marked", before)
	}

	// Both streams still have gaps.
	err = env.svc.CompleteRecovery(ctx, "ops-admin")
	ae := requireStateConflict(t, err, "replay has not finished", "2 streams", env.node1.String(), env.node2.String())
	if got := ae.Details["open_stream_count"]; got != 2 {
		t.Fatalf("open_stream_count = %v, want 2", got)
	}
	if got := readCompleteRecoveryView(t, env); got != before {
		t.Fatalf("refused complete changed state: %+v, want %+v", got, before)
	}

	// node1 replays seq 2 and reports seq 3 unavailable; node2's gap remains.
	epoch := presence.NewNullableWithValue(rec.NewLedgerEpoch)
	ingest(env.identity1, epoch,
		makeSignedEvent(t, env.identity1, 2, meterEpoch, base.Add(time.Minute), base.Add(2*time.Minute), api.UsageQualityComplete, nil, record(env.memberA, env.deviceA)))
	if err := env.svc.RecordReplayUnavailable(ctx, env.identity1, rec.NewLedgerEpoch, []api.ReplayUnavailableRange{
		{StartSeq: 3, EndSeq: 3, Reason: api.ReplayUnavailableRangeReasonRetentionExpired},
	}); err != nil {
		t.Fatalf("RecordReplayUnavailable: %v", err)
	}
	err = env.svc.CompleteRecovery(ctx, "ops-admin")
	requireStateConflict(t, err, "1 stream", env.node2.String(), "contiguous 1, seen 3")
	if strings.Contains(err.Error(), env.node1.String()) {
		t.Fatalf("resolved node1 stream still reported: %v", err)
	}
	if got := readCompleteRecoveryView(t, env); got != before {
		t.Fatalf("refused complete changed state: %+v, want %+v", got, before)
	}

	// node2's incarnation is revoked: it can no longer replay, so it no longer blocks.
	mustExec(t, env.pool, `UPDATE node_incarnations SET revoked_at = now() WHERE id = $1`, env.inc2)
	if _, err := usagetest.CompleteRecoveryAcceptingNodes(t, env.svc, "ops-admin"); err != nil {
		t.Fatalf("CompleteRecovery after replay finished: %v", err)
	}
	want := completeRecoveryView{Mode: "normal", RecordStatus: "completed", CompleteAuditRows: 1, CompletedRecordRows: 1}
	if got := readCompleteRecoveryView(t, env); got != want {
		t.Fatalf("after complete: %+v, want %+v", got, want)
	}

	// A second complete is refused and writes no second audit row.
	err = env.svc.CompleteRecovery(ctx, "ops-admin")
	requireStateConflict(t, err, "normal")
	if got := readCompleteRecoveryView(t, env); got != want {
		t.Fatalf("after second complete: %+v, want %+v", got, want)
	}
}

// TestCompleteRecovery_AcceptsNamedWaitingNodes proves complete-recovery
// refuses while serving nodes have not reported since the restore, completes
// only when every waiting node is named with a reason, and records the nodes,
// what each still waited for and the reason in its result and audit row.
func TestCompleteRecovery_AcceptsNamedWaitingNodes(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	if err := env.svc.FreezeIngest(ctx, "ops-admin", "restore drill"); err != nil {
		t.Fatalf("FreezeIngest: %v", err)
	}
	if _, err := env.svc.BeginRecovery(ctx, usage.RecoveryRequest{Reason: "restore drill", Actor: "ops-admin"}); err != nil {
		t.Fatalf("BeginRecovery: %v", err)
	}
	usagetest.CompleteRecoveryCatchUp(t, env.pool)
	before := readCompleteRecoveryView(t, env)
	first, second := env.node1, env.node2
	if second.String() < first.String() {
		first, second = second, first
	}

	// A reason with no node, and a node with a blank reason, are refused before
	// the ledger is read.
	for _, req := range []usage.CompleteRecoveryRequest{
		{Actor: "ops-admin", AcceptWaitingReason: "exit replaced"},
		{Actor: "ops-admin", AcceptWaitingNodes: []uuid.UUID{env.node1}, AcceptWaitingReason: " \t"},
	} {
		_, err := env.svc.CompleteRecoveryWithReport(ctx, req)
		var ae *apierr.Error
		if !errors.As(err, &ae) || ae.Code != apierr.ValidationFailed {
			t.Fatalf("CompleteRecovery %+v: %v, want %s", req, err, apierr.ValidationFailed)
		}
	}

	// Naming one of the two waiting nodes still refuses, listing only the other.
	for _, accept := range [][]uuid.UUID{nil, {first}} {
		req := usage.CompleteRecoveryRequest{Actor: "ops-admin", AcceptWaitingNodes: accept}
		if accept != nil {
			req.AcceptWaitingReason = "exit replaced"
		}
		_, err := env.svc.CompleteRecoveryWithReport(ctx, req)
		ae := requireStateConflict(t, err, "not caught up since the restore", "node "+second.String()+" waits for observation, usage, policy")
		nodes, _ := ae.Details["waiting_nodes"].([]usage.WaitingNode)
		want := 2 - len(accept)
		if ae.Details["waiting_for"] != "nodes" || ae.Details["waiting_node_count"] != want || len(nodes) != want || nodes[want-1].NodeID != second {
			t.Fatalf("accepting %v: details = %v", accept, ae.Details)
		}
		if got := readCompleteRecoveryView(t, env); got != before {
			t.Fatalf("refused complete-recovery changed state: %+v, want %+v", got, before)
		}
	}

	// Naming both completes; a node that is not serving changes nothing.
	report, err := env.svc.CompleteRecoveryWithReport(ctx, usage.CompleteRecoveryRequest{
		Actor: "ops-admin", AcceptWaitingNodes: []uuid.UUID{second, uuid.New(), first}, AcceptWaitingReason: "  exit replaced ",
	})
	if err != nil {
		t.Fatalf("CompleteRecovery accepting both nodes: %v", err)
	}
	if got, want := readCompleteRecoveryView(t, env), (completeRecoveryView{Mode: "normal", RecordStatus: "completed", CompleteAuditRows: 1, CompletedRecordRows: 1}); got != want {
		t.Fatalf("after complete: %+v, want %+v", got, want)
	}
	pending := []string{usage.ReadinessObservation, usage.ReadinessUsage, usage.ReadinessPolicy}
	if report.AcceptedWaitingReason != "exit replaced" || len(report.AcceptedWaitingNodes) != 2 ||
		report.AcceptedWaitingNodes[0].NodeID != first || report.AcceptedWaitingNodes[1].NodeID != second ||
		!reflect.DeepEqual(report.AcceptedWaitingNodes[0].WaitingFor, pending) {
		t.Fatalf("report = %+v", report)
	}
	var raw []byte
	if err := env.pool.QueryRow(ctx, `SELECT after_diff FROM audit_events WHERE action = 'usage_ledger.complete_recovery'`).Scan(&raw); err != nil {
		t.Fatalf("read complete_recovery audit: %v", err)
	}
	var after struct {
		Nodes  []usage.WaitingNode `json:"accepted_waiting_nodes"`
		Reason string              `json:"accepted_waiting_reason"`
	}
	if err := json.Unmarshal(raw, &after); err != nil || after.Reason != "exit replaced" || !reflect.DeepEqual(after.Nodes, report.AcceptedWaitingNodes) {
		t.Fatalf("audit = %s, %v", raw, err)
	}
}
