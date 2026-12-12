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
// a fresh observation and a usage outbox showing events the restore lost, to
// replayed and applied. complete-recovery refuses, naming the node, while any
// node waits, and completes once none does. A node's live upload backlog never
// holds it back, an unreadable usage store does, and a node with no
// restore-observation operation takes the recovery record's time as its
// cutoff. It leaves out a node whose current incarnation is revoked and changes
// nothing.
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
	// node4 registers after the freeze, so it has no restore-observation
	// operation and its stream holds nothing.
	node4, inc4 := uuid.New(), uuid.New()
	mustExec(t, env.pool, `INSERT INTO nodes(id, lifecycle_state, provisioning_state) VALUES ($1, 'registered', 'ready')`, node4)
	mustExec(t, env.pool, `INSERT INTO node_incarnations(id, node_id, public_key_fingerprint, os, arch)
		VALUES ($1, $2, decode(repeat('44', 32), 'hex'), 'ubuntu', 'amd64')`, inc4, node4)
	mustExec(t, env.pool, `UPDATE nodes SET current_incarnation_id = $2, resource_version = resource_version + 1 WHERE id = $1`, node4, inc4)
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

	began := env.now
	r := report()
	if r.Ready || r.CompleteRecoveryOK || r.RecoveryID != rec.RecoveryID || r.LedgerEpoch != rec.NewLedgerEpoch || len(r.Nodes) != 3 {
		t.Fatalf("after begin-recovery = %+v", r)
	}
	if want := []string{usage.ReadinessCatchUp, usage.ReadinessObservation, usage.ReadinessUsage, usage.ReadinessPolicy}; !reflect.DeepEqual(r.WaitingFor, want) {
		t.Fatalf("waiting_for = %v, want %v", r.WaitingFor, want)
	}
	want := map[uuid.UUID]string{env.node1: "fresh/caught_up/applied", env.node2: "pending/no_report/unknown", node4: "pending/no_report/unknown"}
	if got := states(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("node states = %v, want %v", got, want)
	}
	for _, n := range r.Nodes {
		cutoff := frozenAt
		if n.NodeID == node4 {
			cutoff = began
		}
		if !n.RestoreCutoff.Equal(cutoff) {
			t.Fatalf("node %s cutoff = %v, want %v", n.NodeID, n.RestoreCutoff, cutoff)
		}
	}

	// node1's usage store cannot be read, so its agent sends the zero outbox.
	// Central holds node1's events, so that report says nothing about them.
	// node4 sends the same shape, but central holds nothing for it either.
	const placeholder = `{"acked_archive_bytes":"0","blocked_seq":null,"central_acked_through":"0","last_durable_event_seq":"0",` +
		`"ledger_epoch":null,"meter_epoch_id":null,"oldest_unacked_at":null,"unacked_event_count":0,"unacked_payload_bytes":"0"}`
	observe(env.node1, env.inc1, began.Add(30*time.Second), 3, placeholder)
	observe(node4, inc4, began.Add(30*time.Second), 0, placeholder)
	r = report()
	want[env.node1], want[node4] = "fresh/unreadable/applied", "fresh/caught_up/applied"
	if got := states(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("unreadable store: node states = %v, want %v", got, want)
	}

	// The catch-up finishes. node1 reads its store again and has three events
	// made since the cutoff waiting for the next upload. node2 reports that the
	// old central acknowledged through seq 3, but the restored ledger holds only
	// seq 1, so the report and complete-recovery both wait for node2.
	usagetest.CompleteRecoveryCatchUp(t, env.pool)
	stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }
	observe(env.node1, env.inc1, began.Add(time.Minute), 3,
		`{"last_durable_event_seq":"5","central_acked_through":"2","unacked_event_count":3,"oldest_unacked_at":"`+stamp(began.Add(40*time.Second))+`","blocked_seq":null}`)
	observe(env.node2, env.inc2, began.Add(time.Minute), 2, `{"last_durable_event_seq":"3","central_acked_through":"3","unacked_event_count":0,"blocked_seq":null}`)
	r = report()
	if r.Ready || r.CompleteRecoveryOK || r.NodesWaiting != 1 || !reflect.DeepEqual(r.WaitingFor, []string{usage.ReadinessUsage}) {
		t.Fatalf("node2 behind = %+v", r)
	}
	refused := readCompleteRecoveryView(t, env)
	for _, accept := range [][]uuid.UUID{nil, {env.node1, node4}} {
		req := usage.CompleteRecoveryRequest{Actor: "ops-admin", AcceptWaitingNodes: accept}
		if accept != nil {
			req.AcceptWaitingReason = "nodes that are ready need no acceptance"
		}
		_, err := env.svc.CompleteRecoveryWithReport(ctx, req)
		ae := requireStateConflict(t, err, "1 serving node has not caught up", "node "+env.node2.String()+" waits for usage")
		nodes, _ := ae.Details["waiting_nodes"].([]usage.WaitingNode)
		if ae.Details["waiting_for"] != "nodes" || ae.Details["waiting_node_count"] != 1 || len(nodes) != 1 ||
			nodes[0].NodeID != env.node2 || nodes[0].NodeIncarnationID != env.inc2 || !reflect.DeepEqual(nodes[0].WaitingFor, []string{usage.ReadinessUsage}) {
			t.Fatalf("accepting %v: details = %v", accept, ae.Details)
		}
		if got := readCompleteRecoveryView(t, env); got != refused {
			t.Fatalf("refused complete-recovery changed state: %+v, want %+v", got, refused)
		}
	}
	want[env.node1], want[env.node2] = "fresh/caught_up/applied", "fresh/behind/applied"
	if got := states(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("node states = %v, want %v", got, want)
	}
	for _, n := range r.Nodes {
		if n.NodeID == env.node1 && (n.NodeDurableSeq != "5" || n.NodeUnacked == nil || *n.NodeUnacked != 3 || n.CentralContiguous != "2") {
			t.Fatalf("node1 values = %+v", n)
		}
	}

	// node2 adopts the new epoch's checkpoint: its acknowledgement falls to the
	// restored seq 1, and seq 2 and 3 return to its outbox with their old times.
	observe(env.node2, env.inc2, began.Add(90*time.Second), 2, `{"last_durable_event_seq":"3","central_acked_through":"1","unacked_event_count":2,"oldest_unacked_at":"`+
		stamp(frozenAt.Add(-2*time.Minute))+`","ledger_epoch":"`+rec.NewLedgerEpoch.String()+`","blocked_seq":null}`)
	if got := states(report()); got[env.node2] != "fresh/behind/applied" {
		t.Fatalf("node2 after adopting the checkpoint = %s", got[env.node2])
	}

	// A newer desired state for node1 makes its policy wait.
	desired(env.node1, env.inc1, 4)
	r = report()
	want[env.node1] = "fresh/caught_up/behind"
	if got := states(r); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(r.WaitingFor, []string{usage.ReadinessUsage, usage.ReadinessPolicy}) {
		t.Fatalf("node1 behind: states = %v, waiting_for = %v", got, r.WaitingFor)
	}

	// node2 replays seq 2 and 3 in the new epoch and has one new event waiting,
	// and node1 applies generation 4 with its backlog still waiting.
	ingest(env.identity2, presence.NewNullableWithValue(rec.NewLedgerEpoch), env.memberB, env.deviceB, 2, 3)
	observe(env.node2, env.inc2, began.Add(2*time.Minute), 2, `{"last_durable_event_seq":"4","central_acked_through":"3","unacked_event_count":1,"oldest_unacked_at":"`+
		stamp(began.Add(110*time.Second))+`","ledger_epoch":"`+rec.NewLedgerEpoch.String()+`","blocked_seq":null}`)
	observe(env.node1, env.inc1, began.Add(2*time.Minute), 4, "")
	before := readCompleteRecoveryView(t, env)
	r = report()
	if !r.Ready || !r.CompleteRecoveryOK || len(r.WaitingFor) != 0 || r.NodesWaiting != 0 {
		t.Fatalf("all ready = %+v", r)
	}
	if got := readCompleteRecoveryView(t, env); got != before {
		t.Fatalf("report changed state: %+v, want %+v", got, before)
	}

	done, err := env.svc.CompleteRecoveryWithReport(ctx, usage.CompleteRecoveryRequest{Actor: "ops-admin"})
	if err != nil {
		t.Fatalf("CompleteRecovery: %v", err)
	}
	if done.AcceptedWaitingNodes == nil || len(done.AcceptedWaitingNodes) != 0 || done.AcceptedWaitingReason != "" {
		t.Fatalf("completion with every node ready = %+v", done)
	}
	if _, err := env.svc.RecoveryReadiness(ctx); err == nil {
		t.Fatal("RecoveryReadiness after complete-recovery succeeded")
	}
}
