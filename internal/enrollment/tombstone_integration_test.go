//go:build integration

package enrollment_test

import (
	"crypto/sha256"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
)

// Revocation and retirement exist only on enrollment.Service; the HTTP
// handlers call it. Retirement is a tombstone (§5.1, §15.3): the node row, its
// incarnation history, usage ledger rows and audit rows stay, publication is
// disabled, and the operation stays pending until withdrawal is confirmed.
func TestRevokeAndRetireTombstoneKeepsLedgerAndDisablesPublication(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	_, _, revoked, _ := enroll(t, f)
	_, _, retired, _ := enroll(t, f)
	usageHash := sha256.Sum256([]byte("TEST ONLY tombstone usage event"))
	exec(t, f, `INSERT INTO usage_events(node_id,incarnation_id,event_seq,schema_version,payload_hash,record_count) VALUES($1,$2,1,1,$3,0)`,
		retired.Response.NodeId, retired.Response.NodeIncarnationId, usageHash[:])

	version := func(node uuid.UUID) *decstr.U64 {
		t.Helper()
		var text string
		if err := f.pool.QueryRow(ctx, `SELECT resource_version::text FROM nodes WHERE id=$1`, node).Scan(&text); err != nil {
			t.Fatal(err)
		}
		v, err := decstr.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		return &v
	}
	type nodeState struct {
		Lifecycle, Intent, OpKind, OpStatus string
		Retired, IncarnationRevoked         bool
		Usage, Audits, Incarnations         int
	}
	state := func(node uuid.UUID, op uuid.UUID, action string) nodeState {
		t.Helper()
		var s nodeState
		if err := f.pool.QueryRow(ctx, `SELECT n.lifecycle_state::text, e.publication_intent::text, n.retired_at IS NOT NULL,
			bool_and(i.revoked_at IS NOT NULL), count(DISTINCT i.id),
			(SELECT count(*) FROM usage_events u WHERE u.node_id=n.id),
			(SELECT count(*) FROM audit_events a WHERE a.resource='node:'||n.id::text AND a.action=$3 AND a.operation_id=$2),
			(SELECT kind::text FROM operations WHERE id=$2), (SELECT status::text FROM operations WHERE id=$2)
			FROM nodes n JOIN exits e ON e.node_id=n.id JOIN node_incarnations i ON i.node_id=n.id
			WHERE n.id=$1 GROUP BY n.id, e.publication_intent`, node, op, action).
			Scan(&s.Lifecycle, &s.Intent, &s.Retired, &s.IncarnationRevoked, &s.Incarnations, &s.Usage, &s.Audits, &s.OpKind, &s.OpStatus); err != nil {
			t.Fatal(err)
		}
		return s
	}

	revocation, err := f.s.RevokeNode(ctx, command(), revoked.Response.NodeId, version(revoked.Response.NodeId), "TEST ONLY compromised host key")
	if err != nil {
		t.Fatal(err)
	}
	got := state(revoked.Response.NodeId, revocation.OperationID, "node.revoked")
	want := nodeState{Lifecycle: string(api.LifecycleStateRevoked), Intent: string(api.PublicationIntentDisabled), OpKind: string(api.OperationKindNodeRevoke), OpStatus: string(api.OperationStatusPending), IncarnationRevoked: true, Audits: 1, Incarnations: 1}
	if got != want {
		t.Fatalf("revoked node = %+v, want %+v", got, want)
	}

	retirement, err := f.s.RetireNode(ctx, command(), retired.Response.NodeId, version(retired.Response.NodeId), "TEST ONLY decommissioned hardware")
	if err != nil {
		t.Fatal(err)
	}
	got = state(retired.Response.NodeId, retirement.OperationID, "node.retired")
	want = nodeState{Lifecycle: string(api.LifecycleStateRetired), Intent: string(api.PublicationIntentDisabled), OpKind: string(api.OperationKindNodeRetire), OpStatus: string(api.OperationStatusPending), Retired: true, IncarnationRevoked: true, Usage: 1, Audits: 1, Incarnations: 1}
	if got != want {
		t.Fatalf("retired node = %+v, want %+v", got, want)
	}
	if count(t, f, "nodes") != 2 || count(t, f, "exits") != 2 || count(t, f, "usage_events") != 1 {
		t.Fatal("revocation or retirement deleted registry or ledger rows")
	}
	// Neither command emits an event that no worker job handles.
	var unhandled int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type IN ('node.revoked','node.retired')`).Scan(&unhandled); err != nil || unhandled != 0 {
		t.Fatalf("outbox node.revoked/node.retired events = %d (err=%v), want 0", unhandled, err)
	}
}
