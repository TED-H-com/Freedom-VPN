//go:build integration

package usage_test

import (
	"context"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
)

// TestRecoveryReadiness_FollowsNodesAfterRestore walks one restore: the report
// refuses outside reconciling, then follows each node from no report, through
// a fresh observation and a usage outbox that holds events central lacks, to
// replayed and applied, while complete-recovery's own checks already pass. It
// leaves out a node whose current incarnation is revoked and changes nothing.
func TestRecoveryReadiness_FollowsNodesAfterRestore(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	meterEpoch := uuid.New()
	base := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	ingest := func(identity usage.NodeIdentity, epoch presence.Nullable[uuid.UUID], member, device uuid.UUID, seqs ...uint64) {
		t.Helper()
		events := make([]api.UsageEvent, 0, len(seqs))
		for _, seq := range seqs {
			start := base.Add(time.Duration(seq) * time.Minute)
			events = append(events, makeSignedEvent(t, identity, seq, meterEpoch, start, start.Add(time.Minute), api.UsageQualityComplete, nil,
				[]api.UsageRecord{{MemberId: member, DeviceId: device, BindingRevision: 1, PeriodId: "2026-10", UploadBytes: 10, DownloadBytes: 20}}))
		}
		if _, err := env.svc.IngestBatch(ctx, identity, api.UsageBatchRequest{
			NodeId: identity.NodeID, NodeIncarnationId: identity.NodeIncarnationID, Events: events, LedgerEpoch: epoch,
		}); err != nil {
			t.Fatalf("IngestBatch: %v", err)
		}
	}
	observe := func(node, inc uuid.UUID, at time.Time, applied uint64, outbox string) {
		t.Helper()
		mustExec(t, env.pool, `INSERT INTO node_observations
			(node_id,incarnation_id,report_id,payload_hash,observed_at,received_at,applied_generation,
			schema_version,checks,control_status,data_health,safety_status)
			VALUES($1,$2,$3,decode(repeat('cd',32),'hex'),$4,$4,$5::numeric,1,'{}','online','healthy','passed')`,
			node, inc, uuid.New(), at, strconv.FormatUint(applied, 10))
		if outbox != "" {
			mustExec(t, env.pool, `UPDATE node_incarnations SET usage_outbox = $2::jsonb, usage_outbox_observed_at = $3 WHERE id = $1`, inc, outbox, at)
		}
	}
	desired := func(node, inc uuid.UUID, gen uint64) {
		t.Helper()
		mustExec(t, env.pool, `INSERT INTO desired_states(node_id,incarnation_id,generation,policy_refs,binding_revision,config_hash,schema_version,signed_at)
			VALUES($1,$2,$3::numeric,'{}',0,decode(repeat('ef',32),'hex'),1,now())`, node, inc, strconv.FormatUint(gen, 10))
	}
	states := func(r usage.RecoveryReadiness) map[uuid.UUID]string {
		out := map[uuid.UUID]string{}
		for _, n := range r.Nodes {
			out[n.NodeID] = n.Observation + "/" + n.Usage + "/" + n.Policy
		}
		return out
	}
	report := func() usage.RecoveryReadiness {
		t.Helper()
		r, err := env.svc.RecoveryReadiness(ctx)
		if err != nil {
			t.Fatalf("RecoveryReadiness: %v", err)
		}
		return r
	}

	// A third registered node whose current incarnation is revoked is never listed.
	node3, inc3 := uuid.New(), uuid.New()
	mustExec(t, env.pool, `INSERT INTO nodes(id, lifecycle_state, provisioning_state) VALUES ($1, 'registered', 'ready')`, node3)
	mustExec(t, env.pool, `INSERT INTO node_incarnations(id, node_id, public_key_fingerprint, os, arch, revoked_at)
		VALUES ($1, $2, decode(repeat('33', 32), 'hex'), 'ubuntu', 'amd64', now())`, inc3, node3)
	mustExec(t, env.pool, `UPDATE nodes SET current_incarnation_id = $2, resource_version = resource_version + 1 WHERE id = $1`, node3, inc3)

	ingest(env.identity1, presence.NewNullNullable[uuid.UUID](), env.memberA, env.deviceA, 1, 2)
	ingest(env.identity2, presence.NewNullNullable[uuid.UUID](), env.memberB, env.deviceB, 1)

	if _, err := env.svc.RecoveryReadiness(ctx); err == nil {
		t.Fatal("RecoveryReadiness in normal mode succeeded")
	} else {
		requireStateConflict(t, err, "normal", "recovery-status")
	}
	frozenAt := env.now
	if err := env.svc.FreezeIngest(ctx, "ops-admin", "restore drill"); err != nil {
		t.Fatalf("FreezeIngest: %v", err)
	}
	if _, err := env.svc.RecoveryReadiness(ctx); err == nil {
		t.Fatal("RecoveryReadiness while frozen succeeded")
	} else {
		requireStateConflict(t, err, "frozen")
	}

	// A receipt after the freeze but before begin-recovery already counts: the
	// cutoff is the node's restore-observation operation, as for the compiler.
	desired(env.node1, env.inc1, 3)
	desired(env.node2, env.inc2, 2)
	observe(env.node2, env.inc2, frozenAt.Add(-time.Minute), 2, `{"last_durable_event_seq":"1","unacked_event_count":0,"blocked_seq":null}`)
	observe(env.node1, env.inc1, frozenAt.Add(30*time.Second), 3,
		`{"last_durable_event_seq":"2","central_acked_through":"2","unacked_event_count":0,"blocked_seq":null}`)

	env.now = frozenAt.Add(time.Minute)
	rec, err := env.svc.BeginRecovery(ctx, usage.RecoveryRequest{RestoredTo: frozenAt, AffectedSince: base, Reason: "restore drill", Actor: "ops-admin"})
	if err != nil {
		t.Fatalf("BeginRecovery: %v", err)
	}

	r := report()
	if r.Ready || r.CompleteRecoveryOK || r.RecoveryID != rec.RecoveryID || r.LedgerEpoch != rec.NewLedgerEpoch || len(r.Nodes) != 2 {
		t.Fatalf("after begin-recovery = %+v", r)
	}
	if want := []string{usage.ReadinessCatchUp, usage.ReadinessObservation, usage.ReadinessUsage, usage.ReadinessPolicy}; !reflect.DeepEqual(r.WaitingFor, want) {
		t.Fatalf("waiting_for = %v, want %v", r.WaitingFor, want)
	}
	want := map[uuid.UUID]string{env.node1: "fresh/caught_up/applied", env.node2: "pending/no_report/unknown"}
	if got := states(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("node states = %v, want %v", got, want)
	}
	for _, n := range r.Nodes {
		if !n.RestoreCutoff.Equal(frozenAt) {
			t.Fatalf("node %s cutoff = %v, want the freeze time %v", n.NodeID, n.RestoreCutoff, frozenAt)
		}
	}

	// The catch-up finishes and node2 reports, holding seq 3 central never saw.
	// complete-recovery would now succeed; the report still waits for node2.
	usagetest.CompleteRecoveryCatchUp(t, env.pool)
	observe(env.node2, env.inc2, env.now.Add(time.Minute), 2, `{"last_durable_event_seq":"3","central_acked_through":"3","unacked_event_count":0,"blocked_seq":null}`)
	r = report()
	if r.Ready || !r.CompleteRecoveryOK || r.NodesWaiting != 1 || !reflect.DeepEqual(r.WaitingFor, []string{usage.ReadinessUsage}) {
		t.Fatalf("node2 behind = %+v", r)
	}
	want[env.node2] = "fresh/behind/applied"
	if got := states(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("node states = %v, want %v", got, want)
	}

	// A newer desired state for node1 makes its policy wait.
	desired(env.node1, env.inc1, 4)
	r = report()
	want[env.node1] = "fresh/caught_up/behind"
	if got := states(r); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(r.WaitingFor, []string{usage.ReadinessUsage, usage.ReadinessPolicy}) {
		t.Fatalf("node1 behind: states = %v, waiting_for = %v", got, r.WaitingFor)
	}

	// node2 replays seq 2 and 3 in the new epoch, and node1 applies generation 4.
	ingest(env.identity2, presence.NewNullableWithValue(rec.NewLedgerEpoch), env.memberB, env.deviceB, 2, 3)
	observe(env.node1, env.inc1, env.now.Add(2*time.Minute), 4, "")
	before := readCompleteRecoveryView(t, env)
	r = report()
	if !r.Ready || !r.CompleteRecoveryOK || len(r.WaitingFor) != 0 || r.NodesWaiting != 0 {
		t.Fatalf("all ready = %+v", r)
	}
	if got := readCompleteRecoveryView(t, env); got != before {
		t.Fatalf("report changed state: %+v, want %+v", got, before)
	}

	if err := env.svc.CompleteRecovery(ctx, "ops-admin"); err != nil {
		t.Fatalf("CompleteRecovery: %v", err)
	}
	if _, err := env.svc.RecoveryReadiness(ctx); err == nil {
		t.Fatal("RecoveryReadiness after complete-recovery succeeded")
	}
}
