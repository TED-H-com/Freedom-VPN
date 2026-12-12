//go:build integration

package usage_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
)

// catchUpRow inserts, TEST ONLY, one outbox row of a member-maintenance run.
// createdAgo and deliveredAgo are seconds before the database clock; a
// negative deliveredAgo leaves the row pending. recovery may be uuid.Nil for
// a run of the normal schedule, which carries no recovery_id.
func catchUpRow(t *testing.T, env *testEnv, eventType string, run, recovery uuid.UUID, createdAgo, deliveredAgo int) uuid.UUID {
	t.Helper()
	payload := map[string]string{"run_id": run.String(), "after": uuid.Nil.String()}
	if recovery != uuid.Nil {
		payload["recovery_id"] = recovery.String()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	mustExec(t, env.pool, `
		INSERT INTO outbox_events (id, aggregate_id, aggregate_type, aggregate_version, event_type, schema_version,
		                           payload, created_at, available_at, delivered_at)
		VALUES ($1, $2, 'member_maintenance', 1, $3, 1, $4::jsonb,
		        clock_timestamp() - make_interval(secs => $5::int),
		        clock_timestamp() - make_interval(secs => $5::int),
		        CASE WHEN $6::int < 0 THEN NULL ELSE clock_timestamp() - make_interval(secs => $6::int) END)
	`, id, run, eventType, string(raw), createdAgo, deliveredAgo)
	return id
}

func deadLetterRow(t *testing.T, env *testEnv, id uuid.UUID) {
	t.Helper()
	mustExec(t, env.pool, `UPDATE outbox_events SET dead_lettered_at = clock_timestamp(), available_at = 'infinity',
		last_error_code = 'TEST_ONLY' WHERE id = $1`, id)
}

func deliverRow(t *testing.T, env *testEnv, id uuid.UUID) {
	t.Helper()
	mustExec(t, env.pool, `UPDATE outbox_events SET delivered_at = clock_timestamp() WHERE id = $1`, id)
}

// catchUpStatus is the comparable part of a catch-up step.
type catchUpStatus struct {
	EventType   string
	Status      string
	PendingRows int
}

func catchUpStatuses(t *testing.T, raw any) []catchUpStatus {
	t.Helper()
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("encode catch_up: %v", err)
	}
	var steps []usage.CatchUpStep
	if err := json.Unmarshal(b, &steps); err != nil {
		t.Fatalf("decode catch_up %s: %v", b, err)
	}
	out := make([]catchUpStatus, len(steps))
	for i, s := range steps {
		out[i] = catchUpStatus{EventType: s.EventType, Status: s.Status, PendingRows: s.PendingRows}
	}
	return out
}

func requireCatchUpRefusal(t *testing.T, env *testEnv, before completeRecoveryView, want []catchUpStatus, wantInMessage ...string) {
	t.Helper()
	_, err := env.svc.CompleteRecoveryWithReport(context.Background(), usage.CompleteRecoveryRequest{Actor: "ops-admin"})
	ae := requireStateConflict(t, err, append([]string{"recovery catch-up has not finished"}, wantInMessage...)...)
	if got := ae.Details["waiting_for"]; got != "catch_up" {
		t.Fatalf("waiting_for = %v, want catch_up", got)
	}
	if got := catchUpStatuses(t, ae.Details["catch_up"]); !reflect.DeepEqual(got, want) {
		t.Fatalf("catch_up = %+v, want %+v", got, want)
	}
	if got := readCompleteRecoveryView(t, env); got != before {
		t.Fatalf("refused complete changed state: %+v, want %+v", got, before)
	}
}

// completeAuditAfter returns the changes.after of the one complete_recovery
// audit row.
func completeAuditAfter(t *testing.T, env *testEnv) map[string]any {
	t.Helper()
	var raw []byte
	if err := env.pool.QueryRow(context.Background(), `SELECT after_diff FROM audit_events
		WHERE action = 'usage_ledger.complete_recovery'`).Scan(&raw); err != nil {
		t.Fatalf("read complete_recovery audit: %v", err)
	}
	var after map[string]any
	if err := json.Unmarshal(raw, &after); err != nil {
		t.Fatalf("decode complete_recovery audit: %v", err)
	}
	return after
}

// TestCompleteRecovery_WaitsForCatchUp proves complete-recovery stays refused,
// changing nothing, until the recovery's billing reconcile run and then a
// member sweep queued after it have been delivered (§17.4 step 5), names the
// step it waits for, ignores runs of other recoveries and of the normal
// schedule, and reports dead letters since the recovery began without waiting
// for them.
func TestCompleteRecovery_WaitsForCatchUp(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	rec, err := env.svc.BeginRecovery(ctx, usage.RecoveryRequest{RestoredTo: env.now, Reason: "restore drill", Actor: "ops-admin"})
	if err != nil {
		t.Fatalf("BeginRecovery: %v", err)
	}
	before := readCompleteRecoveryView(t, env)
	if before.Mode != "reconciling" || before.RecordStatus != "reconciling" {
		t.Fatalf("after BeginRecovery: %+v", before)
	}
	notQueued := []catchUpStatus{{"billing.reconcile", usage.CatchUpNotQueued, 0}, {"members.reconcile", usage.CatchUpNotQueued, 0}}

	// Nothing queued yet; runs of the normal schedule and of another recovery do not count.
	catchUpRow(t, env, "billing.reconcile", uuid.New(), uuid.Nil, 30, 29)
	catchUpRow(t, env, "billing.reconcile", uuid.New(), uuid.New(), 30, 29)
	catchUpRow(t, env, "members.reconcile", uuid.New(), uuid.Nil, 28, 27)
	requireCatchUpRefusal(t, env, before, notQueued, "billing.reconcile is not queued yet", "check that the worker is running")

	// The billing run's first page was delivered and its second page is pending.
	billing1 := uuid.New()
	catchUpRow(t, env, "billing.reconcile", billing1, rec.RecoveryID, 26, 25)
	page2 := catchUpRow(t, env, "billing.reconcile", billing1, rec.RecoveryID, 25, -1)
	requireCatchUpRefusal(t, env, before,
		[]catchUpStatus{{"billing.reconcile", usage.CatchUpRunning, 1}, {"members.reconcile", usage.CatchUpNotQueued, 0}},
		"billing.reconcile is running (1 rows pending)")

	// The pending page ended in a dead letter: the run can never finish.
	deadLetterRow(t, env, page2)
	requireCatchUpRefusal(t, env, before,
		[]catchUpStatus{{"billing.reconcile", usage.CatchUpDeadLettered, 0}, {"members.reconcile", usage.CatchUpNotQueued, 0}},
		"every billing.reconcile run ended in a dead letter")

	// A replacement billing run finished; a member sweep queued before that does not count.
	catchUpRow(t, env, "billing.reconcile", uuid.New(), rec.RecoveryID, 20, 15)
	catchUpRow(t, env, "members.reconcile", uuid.New(), rec.RecoveryID, 18, 17)
	requireCatchUpRefusal(t, env, before,
		[]catchUpStatus{{"billing.reconcile", usage.CatchUpDone, 0}, {"members.reconcile", usage.CatchUpNotQueued, 0}},
		"members.reconcile is not queued yet", "once the previous step has finished")

	// The member sweep queued after billing finished is running, then delivered.
	sweep := uuid.New()
	catchUpRow(t, env, "members.reconcile", sweep, rec.RecoveryID, 10, 9)
	last := catchUpRow(t, env, "members.reconcile", sweep, rec.RecoveryID, 9, -1)
	requireCatchUpRefusal(t, env, before,
		[]catchUpStatus{{"billing.reconcile", usage.CatchUpDone, 0}, {"members.reconcile", usage.CatchUpRunning, 1}},
		"members.reconcile is running (1 rows pending)")

	// A device sync dead-lettered before the recovery began is not reported; one after it is.
	older := catchUpRow(t, env, "netbird.device_sync", uuid.New(), uuid.Nil, 60, -1)
	mustExec(t, env.pool, `UPDATE outbox_events SET dead_lettered_at = (SELECT created_at FROM usage_recovery_records WHERE id = $2) - interval '1 minute',
		available_at = 'infinity' WHERE id = $1`, older, rec.RecoveryID)
	deadLetterRow(t, env, catchUpRow(t, env, "netbird.device_sync", uuid.New(), uuid.Nil, 8, -1))

	deliverRow(t, env, last)
	report, err := env.svc.CompleteRecoveryWithReport(ctx, usage.CompleteRecoveryRequest{Actor: "ops-admin", AcceptWaitingNodes: []uuid.UUID{env.node1, env.node2}, AcceptWaitingReason: usagetest.AcceptWaitingNodesReason})
	if err != nil {
		t.Fatalf("CompleteRecovery after catch-up: %v", err)
	}
	want := completeRecoveryView{Mode: "normal", RecordStatus: "completed", CompleteAuditRows: 1, CompletedRecordRows: 1}
	if got := readCompleteRecoveryView(t, env); got != want {
		t.Fatalf("after complete: %+v, want %+v", got, want)
	}
	done := []catchUpStatus{{"billing.reconcile", usage.CatchUpDone, 0}, {"members.reconcile", usage.CatchUpDone, 0}}
	if got := catchUpStatuses(t, report.CatchUp); !reflect.DeepEqual(got, done) {
		t.Fatalf("report catch_up = %+v, want %+v", got, done)
	}
	if report.CatchUp[1].RunID != sweep.String() || report.CatchUp[0].FinishedAt == nil || report.CatchUp[1].FinishedAt == nil {
		t.Fatalf("report catch_up runs = %+v, want members run %s with finish times", report.CatchUp, sweep)
	}
	wantDead := map[string]int{"billing.reconcile": 1, "netbird.device_sync": 1}
	if report.RecoveryID != rec.RecoveryID || report.LedgerEpoch != rec.NewLedgerEpoch ||
		!reflect.DeepEqual(report.DeadLetteredSinceRecovery, wantDead) || report.CatchUpSkippedReason != "" {
		t.Fatalf("report = %+v, want recovery %s epoch %s dead letters %v", report, rec.RecoveryID, rec.NewLedgerEpoch, wantDead)
	}
	after := completeAuditAfter(t, env)
	if got := catchUpStatuses(t, after["catch_up"]); !reflect.DeepEqual(got, done) {
		t.Fatalf("audit catch_up = %+v, want %+v", got, done)
	}
	if got, _ := json.Marshal(after["dead_lettered_since_recovery"]); string(got) != `{"billing.reconcile":1,"netbird.device_sync":1}` {
		t.Fatalf("audit dead_lettered_since_recovery = %s", got)
	}
	if _, ok := after["catch_up_skipped_reason"]; ok {
		t.Fatalf("audit records a skip reason without a skip: %v", after)
	}
}

// TestCompleteRecovery_SkipCatchUp proves a skip reason completes without the
// catch-up runs and is audited, a blank reason is no skip, and a skip never
// skips the replay check.
func TestCompleteRecovery_SkipCatchUp(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	meterEpoch := uuid.New()
	base := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	record := []api.UsageRecord{{MemberId: env.memberA, DeviceId: env.deviceA, BindingRevision: 1, PeriodId: "2026-10", UploadBytes: 100, DownloadBytes: 200}}
	// node1 holds seq 1 and 3: seq 2 is missing.
	if _, err := env.svc.IngestBatch(ctx, env.identity1, api.UsageBatchRequest{
		NodeId: env.identity1.NodeID, NodeIncarnationId: env.identity1.NodeIncarnationID,
		LedgerEpoch: presence.NewNullNullable[uuid.UUID](),
		Events: []api.UsageEvent{
			makeSignedEvent(t, env.identity1, 1, meterEpoch, base, base.Add(time.Minute), api.UsageQualityComplete, nil, record),
			makeSignedEvent(t, env.identity1, 3, meterEpoch, base.Add(2*time.Minute), base.Add(3*time.Minute), api.UsageQualityComplete, nil, record),
		},
	}); err != nil {
		t.Fatalf("IngestBatch: %v", err)
	}
	rec, err := env.svc.BeginRecovery(ctx, usage.RecoveryRequest{RestoredTo: env.now, AffectedSince: base, Reason: "restore drill", Actor: "ops-admin"})
	if err != nil {
		t.Fatalf("BeginRecovery: %v", err)
	}
	before := readCompleteRecoveryView(t, env)

	// A skip reason does not skip replay.
	_, err = env.svc.CompleteRecoveryWithReport(ctx, usage.CompleteRecoveryRequest{Actor: "ops-admin", SkipCatchUpReason: "worker down during drill"})
	ae := requireStateConflict(t, err, "replay has not finished")
	if got := ae.Details["waiting_for"]; got != "replay" {
		t.Fatalf("waiting_for = %v, want replay", got)
	}
	if got := readCompleteRecoveryView(t, env); got != before {
		t.Fatalf("refused complete changed state: %+v, want %+v", got, before)
	}

	if err := env.svc.RecordReplayUnavailable(ctx, env.identity1, rec.NewLedgerEpoch, []api.ReplayUnavailableRange{
		{StartSeq: 2, EndSeq: 2, Reason: api.ReplayUnavailableRangeReasonRetentionExpired},
	}); err != nil {
		t.Fatalf("RecordReplayUnavailable: %v", err)
	}
	// A blank reason is no skip.
	_, err = env.svc.CompleteRecoveryWithReport(ctx, usage.CompleteRecoveryRequest{Actor: "ops-admin", SkipCatchUpReason: " \t"})
	requireStateConflict(t, err, "recovery catch-up has not finished", "To complete without it, pass a reason to skip the catch-up")
	if got := readCompleteRecoveryView(t, env); got != before {
		t.Fatalf("refused complete changed state: %+v, want %+v", got, before)
	}

	// Billing finished, the member sweep did not: the skip marks only the unfinished step.
	catchUpRow(t, env, "billing.reconcile", uuid.New(), rec.RecoveryID, 10, 9)
	report, err := env.svc.CompleteRecoveryWithReport(ctx, usage.CompleteRecoveryRequest{Actor: "ops-admin", SkipCatchUpReason: "  worker down during drill ",
		AcceptWaitingNodes: []uuid.UUID{env.node1, env.node2}, AcceptWaitingReason: usagetest.AcceptWaitingNodesReason})
	if err != nil {
		t.Fatalf("CompleteRecovery with skip: %v", err)
	}
	want := completeRecoveryView{Mode: "normal", RecordStatus: "completed", CompleteAuditRows: 1, CompletedRecordRows: 1}
	if got := readCompleteRecoveryView(t, env); got != want {
		t.Fatalf("after complete: %+v, want %+v", got, want)
	}
	skipped := []catchUpStatus{{"billing.reconcile", usage.CatchUpDone, 0}, {"members.reconcile", usage.CatchUpSkipped, 0}}
	if got := catchUpStatuses(t, report.CatchUp); !reflect.DeepEqual(got, skipped) || report.CatchUpSkippedReason != "worker down during drill" {
		t.Fatalf("report = %+v, want catch_up %+v and the trimmed reason", report, skipped)
	}
	after := completeAuditAfter(t, env)
	if got := catchUpStatuses(t, after["catch_up"]); !reflect.DeepEqual(got, skipped) {
		t.Fatalf("audit catch_up = %+v, want %+v", got, skipped)
	}
	if got := after["catch_up_skipped_reason"]; got != "worker down during drill" {
		t.Fatalf("audit catch_up_skipped_reason = %v", got)
	}
}
