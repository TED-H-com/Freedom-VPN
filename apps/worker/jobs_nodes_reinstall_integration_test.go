//go:build integration

package worker

import (
	"errors"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/enrollment"
	"github.com/TED-H-com/Freedom-VPN/internal/exits"
	nodelib "github.com/TED-H-com/Freedom-VPN/internal/nodes"
	"github.com/TED-H-com/Freedom-VPN/internal/pki/pkitest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

func replaceDiscoveredNode(t *testing.T, f *discoveryWorker) uuid.UUID {
	t.Helper()
	created, err := f.r.Enrollment.CreateEnrollment(t.Context(), enrollment.Command{Principal: "admin:" + uuid.NewString(), Key: uuid.New()}, api.EnrollmentCreateRequest{Delivery: api.EnrollmentDeliveryInstaller, NodeId: &f.report.NodeId})
	if err != nil {
		t.Fatal(err)
	}
	token, err := created.Token.Get()
	if err != nil {
		t.Fatal(err)
	}
	req, _ := pkitest.Request(t)
	if _, err = f.r.Enrollment.Enroll(t.Context(), token, req); err != nil {
		t.Fatal(err)
	}
	return req.NodeIncarnationId
}

func TestAT07_DelayedRevocationRouteOwner(t *testing.T) {
	for _, owner := range []string{"replacement", "revoked", "unknown"} {
		t.Run(owner, func(t *testing.T) {
			ctx := t.Context()
			f := newDiscoveryWorker(t)
			f.fake.useKey("TEST-peer")
			f.dispatch(t, "node.peer.discover")
			route := exits.NewFakeNetBirdAdapter()
			const kind = "node.publication_changed"
			f.app.dispatcher.registry[kind] = NodeJobs(f.r, f.client, nil, 2, route)[kind]
			f.revoke(t)
			var exitID uuid.UUID
			if err := f.r.Pool.QueryRow(ctx, "SELECT id FROM exits WHERE node_id=$1", f.report.NodeId).Scan(&exitID); err != nil {
				t.Fatal(err)
			}
			route.InjectRouteState(exitID, exits.ObservedExitState{Exists: true, Enabled: true, PeerID: "TEST-peer", ExternalID: "TEST-route"})
			route.SetWithdrawError(errors.New("TEST ONLY connection lost"))
			event := f.dispatch(t, kind)
			route.SetWithdrawError(nil)
			next := replaceDiscoveredNode(t, f)
			if _, err := f.r.Pool.Exec(ctx, "UPDATE node_incarnations SET deployment_id=$1,peer_id='TEST-replacement' WHERE id=$2", f.r.Config.NetBirdDeployment, next); err != nil {
				t.Fatal(err)
			}
			if owner != "revoked" {
				if _, err := f.r.Pool.Exec(ctx, "UPDATE exits SET publication_intent='published',publication_observed='active',resource_version=resource_version+1 WHERE id=$1", exitID); err != nil {
					t.Fatal(err)
				}
				route.InjectRouteState(exitID, exits.ObservedExitState{Exists: true, Enabled: true, PeerID: "TEST-" + owner, ExternalID: "TEST-route"})
			}
			calls := route.WithdrawCalls()
			if f.dispatch(t, kind) != event {
				t.Fatal("expected retry")
			}
			var status, observed, cleanup string
			var delivered bool
			if err := f.r.Pool.QueryRow(ctx, `SELECT o.status,e.publication_observed,o.steps->'netbird_identity_cleanup'->>'status',x.delivered_at IS NOT NULL
   FROM outbox_events x JOIN operations o ON o.id=(x.payload->>'operation_id')::uuid JOIN exits e ON e.node_id=o.resource_id WHERE x.id=$1`, event).Scan(&status, &observed, &cleanup, &delivered); err != nil {
				t.Fatal(err)
			}
			st, err := route.ReadExitState(ctx, f.r.Config.NetBirdDeployment, exitID, "TEST-route")
			if err != nil {
				t.Fatal(err)
			}
			if owner == "revoked" {
				if st.Exists || route.WithdrawCalls() != calls+1 {
					t.Error("revoked route retained")
				}
			} else if !st.Exists || !st.Enabled || route.WithdrawCalls() != calls || observed != "active" {
				t.Errorf("retry touched another route: observed=%s enabled=%t", observed, st.Enabled)
			}
			if owner == "unknown" {
				if delivered || status != "failed" {
					t.Error("unverified owner treated as successful withdrawal")
				}
				return
			}
			f.fake.mu.Lock()
			defer f.fake.mu.Unlock()
			if status != "partially_succeeded" || cleanup != "succeeded" || !delivered || !f.fake.peerDeleted || f.fake.key["revoked"] != true {
				t.Fatalf("old identity cleanup %s, operation %s, delivered %v", cleanup, status, delivered)
			}
		})
	}
}

func TestAT07_ReplacementCannotConfirmWithdrawal(t *testing.T) {
	for _, when := range []string{"before worker", "after worker"} {
		t.Run(when, func(t *testing.T) {
			f := newDiscoveryWorker(t)
			ctx := t.Context()
			f.revoke(t)
			event := f.event(t, "node.publication_changed")
			var opID uuid.UUID
			if err := f.r.Pool.QueryRow(ctx, `SELECT (payload->>'operation_id')::uuid FROM outbox_events WHERE id=$1`, event).Scan(&opID); err != nil {
				t.Fatal(err)
			}
			if when == "after worker" {
				f.dispatch(t, "node.publication_changed")
			}
			next := replaceDiscoveredNode(t, f)
			d, _, err := f.r.Nodes.GetNode(ctx, f.report.NodeId)
			if err != nil {
				t.Fatal(err)
			}
			r := f.report
			r.ReportId, r.NodeIncarnationId, r.ObservedAt = uuid.New(), next, r.ObservedAt.Add(time.Second)
			r.AppliedConfigGeneration.Set(d.ConfigGeneration.Desired)
			r.MemberForwardingEnabled = false
			if _, err = f.r.Nodes.SubmitObservation(ctx, r.NodeId, next, r); err != nil {
				t.Fatal(err)
			}
			if when == "before worker" {
				f.dispatch(t, "node.publication_changed")
			}
			op, err := nodelib.GetOperation(ctx, f.r.Pool, opID)
			if err != nil {
				t.Fatal(err)
			}
			if op.Status != api.OperationStatusPartiallySucceeded || !op.ObservedGeneration.IsNull() {
				t.Errorf("replacement confirmed old revoke: %s", op.Status)
			}
			for _, s := range op.Steps {
				if s.Name == nodelib.StepAgentPolicy && (s.Status != api.OperationStepStatusFailed || !s.ObservedAt.IsNull()) {
					t.Error("agent evidence from replacement")
				}
			}
		})
	}
}

func TestAT07_ReinstallSupersedesOldPublication(t *testing.T) {
	ctx := t.Context()
	f := newDiscoveryWorker(t)
	old := f.report.NodeIncarnationId
	node := f.report.NodeId
	tx, err := f.r.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	// A service clock ahead of the database must not put completion
	// before creation when the installation changes.
	op, err := nodelib.CreateOperation(ctx, tx, nodelib.CreateOperationParams{
		Kind: nodelib.OpKindPublish, ResourceID: node, Now: time.Now().UTC().Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The old worker has read back the route but has no successful probe yet.
	if _, err = tx.Exec(ctx, `UPDATE operations SET status='running',
 steps=jsonb_set(steps,'{netbird_route_readback}',steps->'netbird_route_readback' ||
 jsonb_build_object('status','succeeded','observed_ref','netbird_route_readback','observed_at',now())),
 observed_refs=observed_refs||'{"netbird_route_readback":"TEST ONLY previous route"}'::jsonb WHERE id=$1`, op.OperationId); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	f.revoke(t)
	next := replaceDiscoveredNode(t, f)
	// New intent can match the old intent. That cannot re-authorize the old job.
	if _, err = f.r.Pool.Exec(ctx, `UPDATE exits SET publication_intent='published',resource_version=resource_version+1 WHERE node_id=$1`, node); err != nil {
		t.Fatal(err)
	}
	d, _, err := f.r.Nodes.GetNode(ctx, node)
	if err != nil {
		t.Fatal(err)
	}
	r := f.report
	r.NodeIncarnationId = next
	r.AppliedConfigGeneration.Set(d.ConfigGeneration.Desired)
	if _, err = f.r.Nodes.SubmitObservation(ctx, node, next, r); err != nil {
		t.Fatal(err)
	}
	var status, policy, inc string
	if err = f.r.Pool.QueryRow(ctx, `SELECT status,steps->'agent_policy'->>'status',coalesce(steps->'agent_policy'->>'incarnation_id','') FROM operations WHERE id=$1`, op.OperationId).Scan(&status, &policy, &inc); err != nil {
		t.Fatal(err)
	}
	if status != "superseded" || policy != "pending" || inc != old.String() {
		t.Errorf("old publish status=%s policy=%s bound=%t", status, policy, inc == old.String())
	}
	adapter := exits.NewFakeNetBirdAdapter()
	op, err = exits.NewService(f.r.Pool, nil, adapter).ExecuteOperation(ctx, op.OperationId)
	if err != nil || op.Status != api.OperationStatusSuperseded || adapter.PublishCalls() != 0 {
		t.Errorf("obsolete publish ran: %s %v", op.Status, err)
	}
}
