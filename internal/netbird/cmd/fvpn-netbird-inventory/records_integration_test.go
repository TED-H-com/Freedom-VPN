//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/google/uuid"
)

// TestReadRecordsAgainstSchema runs the records query against the migrated
// schema: devices with their fence, node incarnations with their node's state,
// and only rows of the configured deployment. It then classifies a synthetic
// inventory with what it read.
func TestReadRecordsAgainstSchema(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	member := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO members (id, email, display_name, status) VALUES ($1, $2, $2, 'active')`, member, member.String()+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	// Authorized devices need a current entitlement that allows them.
	group, plan, planRev := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO member_groups (id, code, name) VALUES ($1, $2, $2)`, []any{group, "inventory-" + group.String()[:8]}},
		{`INSERT INTO plans (id, code) VALUES ($1, $2)`, []any{plan, "inventory-" + plan.String()[:8]}},
		{`INSERT INTO plan_revisions (id, plan_id, revision, device_limit, exit_group_ids, schema_version, payload)
			VALUES ($1, $2, 1, 3, $3, 1, '{"rate_limit":{"down_bps":100000000,"up_bps":50000000}}')`, []any{planRev, plan, []uuid.UUID{group}}},
		{`INSERT INTO entitlements (member_id, revision, state, plan_revision_id, device_limit, valid_from, effective_service_end, admin_suspended, projection)
			VALUES ($1, 2, 'active', $2, 3, $3, $4, false, jsonb_build_object('exit_group_ids', to_jsonb(ARRAY[$5::text])))`,
			[]any{member, planRev, now.Add(-24 * time.Hour), now.Add(14 * 24 * time.Hour), group.String()}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	device := func(deployment, peer, status string, fence bool) uuid.UUID {
		t.Helper()
		id := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO member_devices (id, member_id, deployment_id, peer_id, name, status, authorized_at)
			VALUES ($1, $2, $3, $4, 'TEST ONLY', $5, $6)`, id, member, deployment, peer, status, now); err != nil {
			t.Fatal(err)
		}
		if fence {
			if _, err := pool.Exec(ctx, `INSERT INTO device_authorization_fences (device_id, fenced_at) VALUES ($1, $2)`, id, now); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	open := device("TEST-deployment", "peer-open", "authorized", false)
	fenced := device("TEST-deployment", "peer-fenced", "authorized", true)
	device("TEST-other", "peer-elsewhere", "authorized", false)

	node := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO nodes (id, lifecycle_state) VALUES ($1, 'registered')`, node); err != nil {
		t.Fatal(err)
	}
	incarnation := func(peer string, fill byte, revoked bool) uuid.UUID {
		t.Helper()
		id := uuid.New()
		fp := make([]byte, 32)
		for i := range fp {
			fp[i] = fill
		}
		var revokedAt *time.Time
		if revoked {
			revokedAt = &now
		}
		var deployment, peerID *string
		if peer != "" {
			d := "TEST-deployment"
			deployment, peerID = &d, &peer
		}
		if _, err := pool.Exec(ctx, `INSERT INTO node_incarnations (id, node_id, public_key_fingerprint, deployment_id, peer_id, os, arch, revoked_at)
			VALUES ($1, $2, $3, $4, $5, 'ubuntu', 'amd64', $6)`, id, node, fp, deployment, peerID, revokedAt); err != nil {
			t.Fatal(err)
		}
		return id
	}
	old := incarnation("peer-old", 0x01, true)
	current := incarnation("peer-current", 0x02, false)
	incarnation("", 0x03, true) // never enrolled in NetBird: no peer, not read
	if _, err := pool.Exec(ctx, `UPDATE nodes SET current_incarnation_id = $2, resource_version = resource_version + 1 WHERE id = $1`, node, current); err != nil {
		t.Fatal(err)
	}

	recs, err := readRecords(ctx, pool, "TEST-deployment")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs.Devices) != 2 || len(recs.Incarnations) != 2 {
		t.Fatalf("records = %+v", recs)
	}
	if d := recs.Devices["peer-open"]; d.ID != open.String() || d.MemberID != member.String() || d.Status != "authorized" || d.Fenced {
		t.Fatalf("open device = %+v", d)
	}
	if d := recs.Devices["peer-fenced"]; d.ID != fenced.String() || !d.Fenced {
		t.Fatalf("fenced device = %+v", d)
	}
	if i := recs.Incarnations["peer-current"]; i.NodeID != node.String() || i.IncarnationID != current.String() || !i.Current || i.Revoked || i.Lifecycle != "registered" {
		t.Fatalf("current incarnation = %+v", i)
	}
	if i := recs.Incarnations["peer-old"]; i.IncarnationID != old.String() || i.Current || !i.Revoked {
		t.Fatalf("old incarnation = %+v", i)
	}

	paid := "fvpn-paid-" + "cccccccccccccccccccccccc"
	inv := netbird.Inventory{
		Peers: []netbird.InventoryPeer{
			peer("peer-open", now, paid), peer("peer-fenced", now, paid), peer("peer-current", now),
			peer("peer-old", now), peer("peer-elsewhere", now, paid),
		},
		Routes: []netbird.InventoryRoute{route("exit-current", "peer-current", true), route("exit-old", "peer-old", true)},
	}
	got := classify(inv, recs, time.Time{})
	want := map[string]string{
		"peer-open": actionExpected, "peer-fenced": actionWithdraw, "peer-current": actionExpected,
		"peer-old": actionWithdraw, "peer-elsewhere": actionWithdraw,
	}
	for _, p := range got.Peers {
		if p.Action != want[p.PeerID] {
			t.Errorf("%s: %s (%s), want %s", p.PeerID, p.Action, p.Reason, want[p.PeerID])
		}
	}
	if got.Routes[0].Action != actionExpected || got.Routes[1].Action != actionWithdraw {
		t.Fatalf("routes = %+v", got.Routes)
	}

	// Reading changed nothing.
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM member_devices`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("member_devices = %d, %v", n, err)
	}
}
