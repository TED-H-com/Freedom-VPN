//go:build integration

package enrollment_test

import (
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/nodes"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/nodestest"
	"github.com/TED-H-com/Freedom-VPN/internal/pki/pkitest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

func TestAT07_ReinstallInvalidatesServingAndUpdateEvidence(t *testing.T) {
	ctx := t.Context()
	r, initial, report := nodestest.BaselineObservation(t, "../../contracts/examples/valid/ObservationReport.json")
	node, old := report.NodeId, report.NodeIncarnationId
	a, b := uuid.New(), uuid.New()
	f := fixture{pool: r.Pool}
	exec(t, f, `INSERT INTO releases(id,version,release_sequence,manifest_schema_version,manifest,manifest_hash,signature,signing_key_ref,component_versions)
		SELECT id,v,seq,1,'{}',sha256(convert_to(v,'UTF8')),repeat('x',64)::bytea,'test','{}'
		FROM (VALUES ($1::uuid,'a',1),($2::uuid,'b',2)) AS versions(id,v,seq)`, a, b)
	exec(t, f, `UPDATE fleet_config SET supported_release_policy='allowlist',supported_release_ids=ARRAY[$1::uuid],resource_version=resource_version+1`, a)
	exec(t, f, `UPDATE nodes SET desired_config_generation=8, applied_config_generation=8, update_generation=5,
		current_release_id=$2,last_good_release_id=$2,desired_release_id=$2, provisioning_state='ready',
		control_status='online',data_health='healthy',safety_status='passed',member_forwarding_observed=true,
		last_seen_at=now(),last_observed_at=now()+interval '1 minute',observed_exit_ipv4='192.0.2.1',
		latest_checks='[{}]',recent_errors='[{}]',drift='[{}]',resource_version=resource_version+1 WHERE id=$1`, node, a)
	exec(t, f, `UPDATE exits SET publication_intent='published',publication_observed='active',resource_version=resource_version+1 WHERE node_id=$1`, node)
	exec(t, f, `WITH batch AS (
		INSERT INTO update_batches(operation_id,target_release_id,scope,created_by,target_count,generation)
		VALUES ($1,$2,'all_nodes','test',1,5) RETURNING id
	), target AS (
		INSERT INTO update_targets(batch_id,node_id,incarnation_at_snapshot,execution_incarnation_id,target_generation)
		SELECT id,$3,$4,$4,5 FROM batch RETURNING id
	), job AS (
		INSERT INTO update_jobs(target_id,attempt,execution_incarnation_id,generation,state,actual_release_id,issued_at,last_result_at,last_observed_at)
		SELECT id,1,$4,5,'already_current',$2,now()-interval '1 minute',now(),now() FROM target RETURNING id,target_id
	)
	INSERT INTO fleet_node_state(node_id,current_target_id,current_job_id,observation_incarnation_id,observation_seq,observed_update_generation,last_observed_at,received_at)
	SELECT $3,target_id,id,$4,9,5,now(),now() FROM job`, initial.OperationID, a, node, old)
	if _, err := r.Pool.Exec(ctx, `UPDATE nodes SET applied_config_generation=0,resource_version=resource_version+1 WHERE id=$1`, node); err == nil {
		t.Fatal("same incarnation reset its applied generation")
	}
	before, err := r.Fleet.NodeVersionView(ctx, node)
	if err != nil || !before.ReleaseServiceable || before.Unconfirmed {
		t.Fatal("missing old version evidence", err)
	}
	d, _, err := r.Nodes.GetNode(ctx, node)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Enrollment.RevokeNode(ctx, command(), node, &d.ResourceVersion, "TEST ONLY reinstall"); err != nil {
		t.Fatal(err)
	}
	created, err := r.Enrollment.CreateEnrollment(ctx, command(), api.EnrollmentCreateRequest{Delivery: api.EnrollmentDeliveryInstaller, NodeId: &node})
	if err != nil {
		t.Fatal(err)
	}
	request, _ := pkitest.Request(t)
	if _, err = r.Enrollment.Enroll(ctx, nullableValue(created.Token), request); err != nil {
		t.Fatal(err)
	}
	check := func(first bool) {
		t.Helper()
		d, _, err := r.Nodes.GetNode(ctx, node)
		if err != nil {
			t.Fatal(err)
		}
		if d.ConfigGeneration.Desired != 9 || nullableValue(d.Releases.DesiredReleaseId) != a || d.PublicationIntent != "disabled" {
			t.Error("lost stable desired state")
		}
		if !d.ConfigGeneration.Applied.IsNull() || !d.Releases.CurrentReleaseId.IsNull() || !d.Releases.LastGoodReleaseId.IsNull() || !d.Update.IsNull() {
			t.Error("inherited applied configuration or release evidence")
		}
		forwarding, _ := d.MemberForwardingObserved.Get()
		if d.ProvisioningState == "ready" || d.SafetyStatus == "passed" || d.DataHealth == "healthy" || forwarding || d.PublicationObserved == "active" || !d.ObservedExitIpv4.IsNull() || len(d.Drift) != 0 {
			t.Error("inherited operational evidence")
		}
		if first && (d.ControlStatus != "offline" || !d.LastSeenAt.IsNull() || !d.MemberForwardingObserved.IsNull() || len(d.Checks)+len(d.RecentErrors) != 0) {
			t.Error("inherited previous heartbeat")
		}
		if !first && (d.LastSeenAt.IsNull() || d.ControlStatus != "online" || d.MemberForwardingObserved.IsNull()) {
			t.Error("replacement heartbeat ignored")
		}
		list, err := r.Nodes.ListNodes(ctx, nodes.ListNodesParams{})
		if err != nil || len(list.Items) != 1 || !list.Items[0].ConfigGeneration.Applied.IsNull() || !list.Items[0].Update.IsNull() {
			t.Error("list reports stale evidence", err)
		}
		v, err := r.Fleet.NodeVersionView(ctx, node)
		if err != nil || v.ReleaseServiceable || !v.Unconfirmed || v.CurrentReleaseID != nil || v.LastGoodReleaseID != nil || v.LastResultAt != nil || v.ObservedGeneration != nil || first != (v.LastObservedAt == nil) {
			t.Error("replacement inherited fleet confirmation", err)
		}
	}
	check(true)
	report.NodeIncarnationId = request.NodeIncarnationId
	report.CurrentReleaseId.Set(b)
	report.AppliedConfigGeneration.SetNull()
	report.SafetyStatus = "unknown"
	report.ProvisioningState = "applying"
	report.Checks = []api.NodeCheck{}
	if _, err = r.Nodes.SubmitObservation(ctx, node, request.NodeIncarnationId, report); err != nil {
		t.Fatal(err)
	}
	check(false)
	var retained bool
	if err = r.Pool.QueryRow(ctx, `SELECT update_generation=5 AND EXISTS(SELECT FROM update_jobs WHERE execution_incarnation_id=$2 AND state='already_current') FROM nodes WHERE id=$1`, node, old).Scan(&retained); err != nil || !retained {
		t.Fatal("lost historical job or update counter", err)
	}
}
