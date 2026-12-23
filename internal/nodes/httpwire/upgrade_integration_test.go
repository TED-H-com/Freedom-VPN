//go:build integration

package httpwire_test

import (
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/exits"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// Simulate the previous worker serializing steps again during rollout.
func (f *fixture) dropInstallation(op uuid.UUID) {
	f.t.Helper()
	f.sql(`UPDATE operations SET steps=steps #- '{agent_policy,incarnation_id}' WHERE id=$1`, op)
}

func (f *fixture) expectInstallation(op, incarnation uuid.UUID) {
	f.t.Helper()
	var bound bool
	if err := f.r.Pool.QueryRow(f.t.Context(), `SELECT coalesce(steps #>> '{agent_policy,incarnation_id}'=$2,false) FROM operations WHERE id=$1`, op, incarnation.String()).Scan(&bound); err != nil || !bound {
		f.t.Error("missing operation installation", err)
	}
}

func (f *fixture) policyChange(node uuid.UUID, body map[string]any) api.Operation {
	f.t.Helper()
	path := "/api/v1/admin/nodes/" + node.String()
	detail := f.call("GET", path, nil, nil, nil)
	decode[api.NodeDetail](f.t, detail, 200)

	return decode[api.Operation](f.t, f.call("PATCH", path, body, nil, map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": detail.Header().Get("ETag")}), 202)
}

func (f *fixture) exitID(node uuid.UUID) uuid.UUID {
	f.t.Helper()
	var exitID uuid.UUID
	if err := f.r.Pool.QueryRow(f.t.Context(), `SELECT id FROM exits WHERE node_id=$1`, node).Scan(&exitID); err != nil {
		f.t.Fatal(err)
	}
	return exitID
}

func (f *fixture) installedRoute(node uuid.UUID) *exits.FakeNetBirdAdapter {
	f.t.Helper()
	nb := exits.NewFakeNetBirdAdapter()
	nb.InjectRouteState(f.exitID(node), exits.ObservedExitState{Exists: true, Enabled: true, ExternalID: "TEST ONLY route"})
	return nb
}

func TestAT08_QueuedPublicationAcrossUpgrade(t *testing.T) {
	for _, intent := range []api.PublicationIntent{api.PublicationIntentPublished, api.PublicationIntentDisabled, api.PublicationIntentUnpublished} {
		t.Run(string(intent), func(t *testing.T) {
			f, enrolled, cert, _, _ := publicationFixture(t)
			publish := intent == api.PublicationIntentPublished
			nb := exits.NewFakeNetBirdAdapter()
			if !publish {
				f.sql(`UPDATE exits SET publication_intent='published',resource_version=resource_version+1 WHERE node_id=$1`, enrolled.NodeId)
				nb = f.installedRoute(enrolled.NodeId)
			}
			op := f.publicationCommand(enrolled.NodeId, intent)
			f.acknowledgePublication(enrolled, cert, publish)
			f.dropInstallation(op.OperationId)
			f.publicationDispatch(f.publicationDispatcher(nb, 3), op.OperationId)
			state, err := nb.ReadExitState(t.Context(), "TEST ONLY", f.exitID(enrolled.NodeId), "")
			if got := f.publicationOperation(op.OperationId); got.Status != api.OperationStatusSucceeded || err != nil || state.Exists != publish || state.Enabled != publish {
				t.Fatalf("%s, exists=%t enabled=%t err=%v", got.Status, state.Exists, state.Enabled, err)
			}
			f.expectInstallation(op.OperationId, enrolled.NodeIncarnationId)
		})
	}
}

func TestAT13_UnverifiableDisableRequeuesCurrentIntent(t *testing.T) {
	f, enrolled, _, _, _ := servingFixture(t)
	nb := f.installedRoute(enrolled.NodeId)
	op := f.publicationCommand(enrolled.NodeId, api.PublicationIntentDisabled)
	// This work predates the current installation. Its route evidence cannot
	// establish anything about the route in management today.
	f.sql(`INSERT INTO node_incarnations(node_id,public_key_fingerprint,os,arch,created_at,revoked_at) VALUES($1,$2,'linux','amd64',now()-interval '3 hours',now()-interval '1 hour')`, enrolled.NodeId, make([]byte, 32))
	f.sql(`UPDATE operations SET created_at=now()-interval '2 hours',steps=jsonb_set(steps #- '{agent_policy,incarnation_id}','{netbird_route_readback,status}','"succeeded"'),observed_refs='{"netbird_route_readback":"previous"}' WHERE id=$1`, op.OperationId)
	d := f.publicationDispatcher(nb, 3)
	f.publicationDispatch(d, op.OperationId)
	if got := f.publicationOperation(op.OperationId); got.Status != api.OperationStatusSuperseded {
		t.Fatal(got.Status)
	}
	var next uuid.UUID
	if err := f.r.Pool.QueryRow(t.Context(), `SELECT id FROM operations WHERE resource_id=$1 AND kind='node.disable' AND status='pending' AND observed_refs='{}' AND steps #>> '{netbird_route_readback,status}'='pending'`, enrolled.NodeId).Scan(&next); err != nil {
		t.Fatal("missing fresh withdrawal", err)
	}
	f.expectInstallation(next, enrolled.NodeIncarnationId)
	f.publicationDispatch(d, next)
	state, err := nb.ReadExitState(t.Context(), "TEST ONLY", f.exitID(enrolled.NodeId), "")
	if got := f.publicationOperation(next); err != nil || state.Exists || state.Enabled || got.Status != api.OperationStatusPartiallySucceeded {
		t.Fatal("withdrawal evidence", got.Status, state, err)
	}
}

func TestAT13_ObservationAfterLegacyStepRewrite(t *testing.T) {
	f, enrolled, cert, _, _ := servingFixture(t)
	update := f.policyChange(enrolled.NodeId, map[string]any{"capacity": map[string]any{"down_bps": 100000000, "up_bps": 100000000, "member_down_bps_cap": nil, "member_up_bps_cap": nil}})
	op := f.publicationCommand(enrolled.NodeId, api.PublicationIntentDisabled)
	f.sql(`UPDATE nodes SET control_status='offline',member_forwarding_observed=true,resource_version=resource_version+1 WHERE id=$1`, enrolled.NodeId)
	f.publicationDispatch(f.publicationDispatcher(f.installedRoute(enrolled.NodeId), 2), op.OperationId)
	if got := f.publicationOperation(op.OperationId); got.Status != api.OperationStatusPartiallySucceeded {
		t.Fatal(got.Status)
	}
	f.dropInstallation(op.OperationId)
	f.dropInstallation(update.OperationId)
	f.acknowledgePublication(enrolled, cert, false)
	for _, id := range []uuid.UUID{op.OperationId, update.OperationId} {
		if got := f.publicationOperation(id); got.Status != api.OperationStatusSucceeded {
			t.Errorf("%s still %s", got.Kind, got.Status)
		} else {
			f.expectInstallation(id, enrolled.NodeIncarnationId)
		}
	}
}

func TestAT06_PolicyBeforeFirstEnrollment(t *testing.T) {
	f, _, _, _, _ := publicationFixture(t)
	created := f.create(nil)
	node := created.Enrollment.NodeId
	group := uuid.New()
	f.sql(`INSERT INTO member_groups(id,code,name) VALUES($1,'TEST ONLY pre-enrollment','TEST ONLY pre-enrollment')`, group)
	update := f.policyChange(node, map[string]any{"capacity": map[string]any{"down_bps": 100000000, "up_bps": 100000000, "member_down_bps_cap": nil, "member_up_bps_cap": nil}})
	groups := f.policyChange(node, map[string]any{"member_group_ids": []uuid.UUID{group}})
	_, enrolled, cert := f.enroll(created)
	f.expectInstallation(update.OperationId, enrolled.NodeIncarnationId)
	f.expectInstallation(groups.OperationId, enrolled.NodeIncarnationId)
	f.dropInstallation(update.OperationId)
	f.acknowledgePublication(enrolled, cert, false)
	if got := f.publicationOperation(groups.OperationId); got.Status != api.OperationStatusSucceeded {
		t.Fatal(got.Status)
	}
	if got := f.publicationOperation(update.OperationId); got.Status != api.OperationStatusSucceeded {
		t.Fatal(got.Status)
	}
	f.expectInstallation(update.OperationId, enrolled.NodeIncarnationId)
}

func TestAT07_UnboundWorkAtReinstall(t *testing.T) {
	f, enrolled, _, _, _ := servingFixture(t)
	node := enrolled.NodeId
	op := f.publicationCommand(node, api.PublicationIntentDisabled)
	f.dropInstallation(op.OperationId)
	path := "/api/v1/admin/nodes/" + node.String()
	detail := f.call("GET", path, nil, nil, nil)
	decode[api.Operation](t, f.call("POST", path+"/revoke", map[string]string{"reason": "TEST ONLY replace"}, nil, map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": detail.Header().Get("ETag")}), 202)
	_, next, _ := f.enroll(f.create(&node))
	if got := f.publicationOperation(op.OperationId); got.Status != api.OperationStatusSuperseded {
		t.Fatal(got.Status)
	}
	var fresh uuid.UUID
	if err := f.r.Pool.QueryRow(t.Context(), `SELECT id FROM operations WHERE resource_id=$1 AND kind='node.disable' AND status='pending' AND observed_refs='{}'`, node).Scan(&fresh); err != nil {
		t.Fatal("current intent not queued at reinstall", err)
	}
	f.expectInstallation(fresh, next.NodeIncarnationId)
}

func TestAT07_UnboundWorkOnReplacementReport(t *testing.T) {
	f, enrolled, cert, _, _ := publicationFixture(t)
	node := enrolled.NodeId
	update := f.policyChange(node, map[string]any{"clear_capacity": true})
	op := f.publicationCommand(node, api.PublicationIntentPublished)
	// Simulate an old service whose clock was ahead. The database records
	// when these events were queued, before the replacement was installed.
	f.sql(`INSERT INTO node_incarnations(node_id,public_key_fingerprint,os,arch,created_at,revoked_at) VALUES($1,$2,'linux','amd64',now()-interval '3 hours',now()-interval '1 hour')`, node, make([]byte, 32))
	f.sql(`UPDATE outbox_events SET created_at=now()-interval '2 hours' WHERE aggregate_id=$1 AND event_type IN ('node.updated','node.publication_changed')`, node)
	f.dropInstallation(update.OperationId)
	f.dropInstallation(op.OperationId)
	f.sql(`UPDATE operations SET status='running',steps=jsonb_set(steps,'{netbird_route_readback,status}','"succeeded"'),observed_refs='{"netbird_route_readback":"previous"}' WHERE id=$1`, op.OperationId)
	f.acknowledgePublication(enrolled, cert, false)
	for _, id := range []uuid.UUID{op.OperationId, update.OperationId} {
		if got := f.publicationOperation(id); got.Status != api.OperationStatusSuperseded {
			t.Errorf("%s still %s", got.Kind, got.Status)
		}
	}
	var fresh uuid.UUID
	if err := f.r.Pool.QueryRow(t.Context(), `SELECT id FROM operations WHERE resource_id=$1 AND kind='node.publish' AND status='pending' AND observed_refs='{}'`, node).Scan(&fresh); err != nil {
		t.Fatal("missing fresh publication", err)
	}
	f.expectInstallation(fresh, enrolled.NodeIncarnationId)
}

func TestAT13_UnboundOperationsOnWorkerReplay(t *testing.T) {
	f, enrolled, _, _, _ := servingFixture(t)
	node := enrolled.NodeId
	update := f.policyChange(node, map[string]any{"clear_capacity": true})
	f.dropInstallation(update.OperationId)
	f.r.Config.ReconcileSeconds = 60
	nb := f.installedRoute(node)
	d := f.publicationDispatcher(nb, 2)
	f.sql(`UPDATE outbox_events SET available_at=clock_timestamp() WHERE event_type='node.updated' AND payload->>'operation_id'=$1`, update.OperationId.String())
	if worked, err := d.Once(t.Context()); err != nil || !worked {
		t.Fatal("update not dispatched", worked, err)
	}
	op := f.publicationCommand(node, api.PublicationIntentDisabled)
	f.sql(`UPDATE nodes SET control_status='offline',member_forwarding_observed=true,resource_version=resource_version+1 WHERE id=$1`, node)
	f.publicationDispatch(d, op.OperationId)
	f.dropInstallation(op.OperationId)
	// The previous process finished the withdrawal but lost the delivery ACK.
	f.sql(`INSERT INTO outbox_events(aggregate_type,aggregate_id,aggregate_version,event_type,schema_version,payload) SELECT aggregate_type,aggregate_id,aggregate_version,event_type,schema_version,payload FROM outbox_events WHERE payload->>'operation_id'=$1`, op.OperationId.String())
	f.publicationDispatch(d, op.OperationId)
	if got := f.publicationOperation(op.OperationId); got.Status != api.OperationStatusPartiallySucceeded || nb.WithdrawCalls() != 1 {
		t.Fatal(got.Status, nb.WithdrawCalls())
	}
	f.expectInstallation(update.OperationId, enrolled.NodeIncarnationId)
	f.expectInstallation(op.OperationId, enrolled.NodeIncarnationId)
}
