//go:build integration

package worker

import (
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
)

// A closure reaches the worker as member.entitlement_changed, which takes the
// same handler branch as member.suspended: the dispatcher withdraws the device
// and compiles the exit without the member, as TestAT02_AT04 shows for a
// suspension. Only the external peer read-back is TEST ONLY.
func TestClose_WorkerWithdrawsDeviceAndCompilesExitWithoutMember(t *testing.T) {
	f := newMemberPolicyFixture(t, true)
	ctx := t.Context()
	app, err := Open(ctx, Dependencies{Config: f.config, Pool: f.pool}, f.memberDomain(), nodes())
	if err != nil {
		t.Fatal(err)
	}
	device, err := f.services.HTTP.Devices.AuthorizeDevice(ctx, memberPolicyCommand("system", uuid.New()), f.peer.peer)
	if err != nil {
		t.Fatal(err)
	}
	f.assertCompleted(f.dispatch(app, "device.authorized"), 1, 1, 1)
	f.assertCompleted(f.dispatch(app, "member.entitlement_changed"), 2, 1, 1)
	if !f.peer.peer.Authorized || len(f.peer.peer.Groups) == 0 {
		t.Fatal("peer not granted before close", f.peer.peer)
	}

	var version decstr.U64
	if err = f.pool.QueryRow(ctx, `SELECT resource_version::text FROM members WHERE id=$1`, f.member).Scan(&version); err != nil {
		t.Fatal(err)
	}
	change, err := f.services.HTTP.Members.Close(ctx, memberPolicyCommand("admin", uuid.New()), f.member, &version, "TEST ONLY closure")
	if err != nil || change.OperationID == nil {
		t.Fatal(change, err)
	}
	var closeEvent uuid.UUID
	if err = f.pool.QueryRow(ctx, `SELECT id FROM outbox_events WHERE event_type='member.entitlement_changed' AND aggregate_id=$1 AND aggregate_version=$2 AND delivered_at IS NULL AND payload->>'state'='closed'`, f.member, change.Revision.String()).Scan(&closeEvent); err != nil {
		t.Fatal("close left no member.entitlement_changed event for the worker", err)
	}
	if got := f.dispatch(app, "member.entitlement_changed"); got != closeEvent {
		t.Fatalf("dispatched %s, want the close event %s", got, closeEvent)
	}
	// Generation 3 is signed with no rate policy and no device binding.
	f.assertCompleted(closeEvent, 3, 0, 0)
	if f.peer.peer.Authorized || len(f.peer.peer.Groups) != 0 {
		t.Fatal("closed member's peer still granted", f.peer.peer)
	}
	var netbirdStep string
	if err = f.pool.QueryRow(ctx, `SELECT steps->'netbird'->>'status' FROM operations WHERE id=$1`, *change.OperationID).Scan(&netbirdStep); err != nil || netbirdStep != "succeeded" {
		t.Fatalf("close operation netbird step = %s (%v), want succeeded", netbirdStep, err)
	}
	// The exit is a target of the close with the member absent at generation 3,
	// and the member and device removals stay outstanding until it acknowledges.
	var target bool
	var removals int
	if err = f.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM node_operation_targets WHERE operation_id=$1 AND node_id=$2 AND generation=3 AND NOT subject_present),
		(SELECT count(*) FROM node_subject_removals r WHERE r.node_id=$2 AND r.generation=3 AND ((r.subject_type='member' AND r.subject_id=$3) OR (r.subject_type='device' AND r.subject_id=$4)))`,
		*change.OperationID, f.node, f.member, device.DeviceID).Scan(&target, &removals); err != nil || !target || removals != 2 {
		t.Fatalf("exit target with member absent = %v, outstanding removals = %d (%v); want true, 2", target, removals, err)
	}
}
