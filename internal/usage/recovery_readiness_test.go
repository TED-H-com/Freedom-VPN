package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

func outbox(t *testing.T, raw string) *api.UsageOutboxStatus {
	t.Helper()
	var u api.UsageOutboxStatus
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatalf("decode outbox %s: %v", raw, err)
	}
	return &u
}

// placeholder is the outbox the agent sends when its usage store cannot be read.
const placeholder = `{"acked_archive_bytes":"0","blocked_seq":null,"central_acked_through":"0","last_durable_event_seq":"0",` +
	`"ledger_epoch":null,"meter_epoch_id":null,"oldest_unacked_at":null,"unacked_event_count":0,"unacked_payload_bytes":"0"}`

func TestNodeReadinessStates(t *testing.T) {
	cutoff := time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)
	before, after := cutoff.Add(-time.Minute), cutoff.Add(time.Minute)
	gen := func(v uint64) *uint64 { return &v }
	caughtUp := `{"last_durable_event_seq":"40","central_acked_through":"40","unacked_event_count":0,"blocked_seq":null}`
	ready := nodeReadinessRow{
		cutoff: cutoff, observedAt: &after, applied: gen(7), desired: 7,
		usageOutbox: outbox(t, caughtUp), usageAt: &after, contiguous: 40, maxSeen: 40,
	}
	with := func(f func(*nodeReadinessRow)) nodeReadinessRow {
		r := ready
		f(&r)
		return r
	}
	cases := []struct {
		name                       string
		row                        nodeReadinessRow
		observation, usage, policy string
		waiting                    []string
	}{
		{"ready", ready, ObservationFresh, UsageCaughtUp, PolicyApplied, []string{}},
		{"never observed", with(func(r *nodeReadinessRow) { r.observedAt, r.applied, r.usageOutbox, r.usageAt = nil, nil, nil, nil }),
			ObservationPending, UsageNoReport, PolicyUnknown, []string{ReadinessObservation, ReadinessUsage, ReadinessPolicy}},
		{"observed only before the cutoff", with(func(r *nodeReadinessRow) { r.observedAt, r.usageAt = &before, &before }),
			ObservationPending, UsageNoReport, PolicyUnknown, []string{ReadinessObservation, ReadinessUsage, ReadinessPolicy}},
		{"observed at the cutoff", with(func(r *nodeReadinessRow) { r.observedAt, r.usageAt = &cutoff, &cutoff }),
			ObservationPending, UsageNoReport, PolicyUnknown, []string{ReadinessObservation, ReadinessUsage, ReadinessPolicy}},
		{"fresh observation without a usage block", with(func(r *nodeReadinessRow) { r.usageOutbox, r.usageAt = nil, nil }),
			ObservationFresh, UsageNoReport, PolicyApplied, []string{ReadinessUsage}},
		{"usage block older than the cutoff", with(func(r *nodeReadinessRow) { r.usageAt = &before }),
			ObservationFresh, UsageNoReport, PolicyApplied, []string{ReadinessUsage}},
		{"restore lost events the node had handed over", with(func(r *nodeReadinessRow) { r.contiguous, r.maxSeen = 25, 25 }),
			ObservationFresh, UsageBehind, PolicyApplied, []string{ReadinessUsage}},
		{"node purged its archive of events the restore lost", with(func(r *nodeReadinessRow) {
			r.usageOutbox = outbox(t, `{"last_durable_event_seq":"0","central_acked_through":"40","unacked_event_count":0,"meter_epoch_id":null}`)
			r.contiguous, r.maxSeen = 25, 25
		}), ObservationFresh, UsageBehind, PolicyApplied, []string{ReadinessUsage}},
		{"purged archive central still holds", with(func(r *nodeReadinessRow) {
			r.usageOutbox = outbox(t, `{"last_durable_event_seq":"0","central_acked_through":"40","unacked_event_count":0}`)
		}), ObservationFresh, UsageCaughtUp, PolicyApplied, []string{}},
		{"live backlog newer than the cutoff", with(func(r *nodeReadinessRow) {
			r.usageOutbox = outbox(t, `{"last_durable_event_seq":"48","central_acked_through":"40","unacked_event_count":8,"oldest_unacked_at":"`+
				after.Format(time.RFC3339Nano)+`"}`)
		}), ObservationFresh, UsageCaughtUp, PolicyApplied, []string{}},
		{"adopted checkpoint returned lost events to the outbox", with(func(r *nodeReadinessRow) {
			r.usageOutbox = outbox(t, `{"last_durable_event_seq":"40","central_acked_through":"25","unacked_event_count":15,"oldest_unacked_at":"`+
				before.Format(time.RFC3339Nano)+`"}`)
			r.contiguous, r.maxSeen = 25, 25
		}), ObservationFresh, UsageBehind, PolicyApplied, []string{ReadinessUsage}},
		{"unacknowledged event made at the cutoff", with(func(r *nodeReadinessRow) {
			r.usageOutbox = outbox(t, `{"last_durable_event_seq":"41","central_acked_through":"40","unacked_event_count":1,"oldest_unacked_at":"`+
				cutoff.Format(time.RFC3339Nano)+`"}`)
		}), ObservationFresh, UsageBehind, PolicyApplied, []string{ReadinessUsage}},
		{"unacknowledged events without a time", with(func(r *nodeReadinessRow) {
			r.usageOutbox = outbox(t, `{"last_durable_event_seq":"41","central_acked_through":"40","unacked_event_count":1,"oldest_unacked_at":null}`)
		}), ObservationFresh, UsageBehind, PolicyApplied, []string{ReadinessUsage}},
		{"unreadable usage store", with(func(r *nodeReadinessRow) { r.usageOutbox = outbox(t, placeholder) }),
			ObservationFresh, UsageUnreadable, PolicyApplied, []string{ReadinessUsage}},
		{"unreadable usage store and a stream central never saw", with(func(r *nodeReadinessRow) {
			r.usageOutbox = outbox(t, placeholder)
			r.contiguous, r.maxSeen = 0, 0
		}), ObservationFresh, UsageCaughtUp, PolicyApplied, []string{}},
		{"central has a gap", with(func(r *nodeReadinessRow) { r.contiguous, r.maxSeen = 25, 40 }),
			ObservationFresh, UsageGap, PolicyApplied, []string{ReadinessUsage}},
		{"blocked sequence", with(func(r *nodeReadinessRow) {
			r.usageOutbox = outbox(t, `{"last_durable_event_seq":"40","blocked_seq":"38","unacked_event_count":3}`)
		}), ObservationFresh, UsageBlocked, PolicyApplied, []string{ReadinessUsage}},
		{"central ahead of the report", with(func(r *nodeReadinessRow) { r.contiguous, r.maxSeen = 45, 45 }),
			ObservationFresh, UsageCaughtUp, PolicyApplied, []string{}},
		{"empty store and an empty stream", with(func(r *nodeReadinessRow) {
			r.usageOutbox = outbox(t, `{"last_durable_event_seq":"0","unacked_event_count":0}`)
			r.contiguous, r.maxSeen = 0, 0
		}), ObservationFresh, UsageCaughtUp, PolicyApplied, []string{}},
		{"policy behind", with(func(r *nodeReadinessRow) { r.applied = gen(6) }),
			ObservationFresh, UsageCaughtUp, PolicyBehind, []string{ReadinessPolicy}},
		{"policy ahead of every stored generation", with(func(r *nodeReadinessRow) { r.applied = gen(9) }),
			ObservationFresh, UsageCaughtUp, PolicyAhead, []string{ReadinessPolicy}},
		{"open generation hold", with(func(r *nodeReadinessRow) { r.generationHold = true }),
			ObservationFresh, UsageCaughtUp, PolicyGenerationHold, []string{ReadinessPolicy}},
		{"no desired state stored and nothing applied", with(func(r *nodeReadinessRow) { r.applied, r.desired = gen(0), 0 }),
			ObservationFresh, UsageCaughtUp, PolicyApplied, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := nodeReadiness(tc.row)
			if n.Usage == UsageUnreadable && (n.NodeDurableSeq != "" || n.NodeAckedThrough != "" || n.NodeUnacked != nil) {
				t.Fatalf("unreadable report shows node values %+v", n)
			}
			if n.Observation != tc.observation || n.Usage != tc.usage || n.Policy != tc.policy {
				t.Fatalf("states = %s/%s/%s, want %s/%s/%s", n.Observation, n.Usage, n.Policy, tc.observation, tc.usage, tc.policy)
			}
			if !reflect.DeepEqual(n.WaitingFor, tc.waiting) {
				t.Fatalf("waiting_for = %v, want %v", n.WaitingFor, tc.waiting)
			}
		})
	}
}

func TestBuildRecoveryReadinessSummary(t *testing.T) {
	cutoff := time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)
	after := cutoff.Add(time.Minute)
	seven := uint64(7)
	readyRow := nodeReadinessRow{
		nodeID: uuid.New(), incarnationID: uuid.New(), lifecycle: "registered", cutoff: cutoff,
		observedAt: &after, applied: &seven, desired: 7, usageAt: &after,
		usageOutbox: outbox(t, `{"last_durable_event_seq":"3","unacked_event_count":0}`), contiguous: 3, maxSeen: 3,
	}
	pending := nodeReadinessRow{nodeID: uuid.New(), incarnationID: uuid.New(), lifecycle: "registered", cutoff: cutoff, desired: 4}
	state := LedgerState{Mode: LedgerModeReconciling, LedgerEpoch: uuid.New()}
	recovery := uuid.New()
	done := []CatchUpStep{{EventType: "billing.reconcile", Status: CatchUpDone}, {EventType: "members.reconcile", Status: CatchUpDone}}

	r := buildRecoveryReadiness(state, recovery, cutoff, nil, done, true, []nodeReadinessRow{readyRow})
	if !r.Ready || !r.CompleteRecoveryOK || len(r.WaitingFor) != 0 || r.NodesWaiting != 0 || r.OpenReplayStreams == nil {
		t.Fatalf("all ready = %+v", r)
	}
	if n := r.Nodes[0]; n.DesiredGeneration != "7" || n.AppliedGeneration != "7" || n.NodeDurableSeq != "3" ||
		n.NodeAckedThrough != "0" || n.NodeUnacked == nil || *n.NodeUnacked != 0 || n.NodeOldestUnacked != nil {
		t.Fatalf("node values = %+v", r.Nodes[0])
	}

	open := []openReplayStream{{NodeID: uuid.New(), HighestContiguousSeq: "1", MaxSeenSeq: "3"}}
	r = buildRecoveryReadiness(state, recovery, cutoff, open, done[:1], false, []nodeReadinessRow{readyRow, pending})
	want := []string{ReadinessReplay, ReadinessCatchUp, ReadinessObservation, ReadinessUsage, ReadinessPolicy}
	if r.Ready || r.CompleteRecoveryOK || !reflect.DeepEqual(r.WaitingFor, want) || r.NodesWaiting != 1 || r.OpenReplayStreamCount != 1 {
		t.Fatalf("waiting = %+v", r)
	}

	// complete-recovery waits for a pending node too.
	r = buildRecoveryReadiness(state, recovery, cutoff, nil, done, true, []nodeReadinessRow{pending})
	if r.Ready || r.CompleteRecoveryOK || r.NodesWaiting != 1 {
		t.Fatalf("node pending = %+v", r)
	}

	many := make([]openReplayStream, maxReportedOpenStreams+3)
	r = buildRecoveryReadiness(state, recovery, cutoff, many, done, true, nil)
	if len(r.OpenReplayStreams) != maxReportedOpenStreams || r.OpenReplayStreamCount != len(many) {
		t.Fatalf("open streams listed %d of %d", len(r.OpenReplayStreams), r.OpenReplayStreamCount)
	}
	raw, err := json.Marshal(r)
	if err != nil || !strings.Contains(string(raw), `"nodes":[]`) || !strings.Contains(string(raw), `"waiting_for":["replay"]`) {
		t.Fatalf("JSON = %s, %v", raw, err)
	}
}

// TestSplitWaitingNodes keeps ready nodes out of both lists, and puts each
// waiting node in the accepted list only when the operator named it.
func TestSplitWaitingNodes(t *testing.T) {
	cutoff := time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)
	after := cutoff.Add(time.Minute)
	seven := uint64(7)
	ready := nodeReadinessRow{
		nodeID: uuid.New(), incarnationID: uuid.New(), lifecycle: "registered", cutoff: cutoff,
		observedAt: &after, applied: &seven, desired: 7, usageAt: &after,
		usageOutbox: outbox(t, `{"last_durable_event_seq":"3","unacked_event_count":0}`), contiguous: 3, maxSeen: 3,
	}
	behind := ready
	behind.nodeID, behind.incarnationID, behind.desired = uuid.New(), uuid.New(), 8
	pending := nodeReadinessRow{nodeID: uuid.New(), incarnationID: uuid.New(), lifecycle: "registered", cutoff: cutoff, desired: 4}
	rows := []nodeReadinessRow{ready, behind, pending}

	refused, accepted := splitWaitingNodes(rows, nil)
	want := []WaitingNode{
		{NodeID: behind.nodeID, NodeIncarnationID: behind.incarnationID, WaitingFor: []string{ReadinessPolicy}},
		{NodeID: pending.nodeID, NodeIncarnationID: pending.incarnationID, WaitingFor: []string{ReadinessObservation, ReadinessUsage, ReadinessPolicy}},
	}
	if !reflect.DeepEqual(refused, want) || accepted == nil || len(accepted) != 0 {
		t.Fatalf("nothing accepted: refused %+v, accepted %+v", refused, accepted)
	}

	// Naming a ready node accepts nothing; naming a waiting one moves it.
	refused, accepted = splitWaitingNodes(rows, map[uuid.UUID]bool{ready.nodeID: true, pending.nodeID: true})
	if !reflect.DeepEqual(refused, want[:1]) || !reflect.DeepEqual(accepted, want[1:]) {
		t.Fatalf("pending accepted: refused %+v, accepted %+v", refused, accepted)
	}
	refused, accepted = splitWaitingNodes(rows, map[uuid.UUID]bool{behind.nodeID: true, pending.nodeID: true})
	if refused == nil || len(refused) != 0 || !reflect.DeepEqual(accepted, want) {
		t.Fatalf("all accepted: refused %+v, accepted %+v", refused, accepted)
	}
}

// TestNodesNotCaughtUpError names the first nodes in its message, lists at
// most maxReportedOpenStreams in its details, and counts them all.
func TestNodesNotCaughtUpError(t *testing.T) {
	waiting := make([]WaitingNode, maxReportedOpenStreams+2)
	for i := range waiting {
		waiting[i] = WaitingNode{NodeID: uuid.New(), NodeIncarnationID: uuid.New(), WaitingFor: []string{ReadinessUsage}}
	}
	err := nodesNotCaughtUpError(waiting)
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Code != apierr.StateConflict {
		t.Fatalf("error = %v, want STATE_CONFLICT", err)
	}
	listed, _ := ae.Details["waiting_nodes"].([]WaitingNode)
	if ae.Details["waiting_for"] != "nodes" || ae.Details["waiting_node_count"] != len(waiting) || len(listed) != maxReportedOpenStreams {
		t.Fatalf("details = %v", ae.Details)
	}
	msg := err.Error()
	if !strings.Contains(msg, fmt.Sprintf("%d serving nodes have not caught up", len(waiting))) ||
		!strings.Contains(msg, "node "+waiting[0].NodeID.String()+" waits for usage") ||
		strings.Contains(msg, waiting[maxStreamsInMessage].NodeID.String()) ||
		!strings.Contains(msg, fmt.Sprintf("and %d more", len(waiting)-maxStreamsInMessage)) {
		t.Fatalf("message = %s", msg)
	}
	one := nodesNotCaughtUpError(waiting[:1]).Error()
	if !strings.Contains(one, "1 serving node has not caught up") || strings.Contains(one, "more") {
		t.Fatalf("one node message = %s", one)
	}
}
