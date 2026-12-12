//go:build integration

package devices

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
)

// TestClose_WithdrawsNetBirdAccessKeepsUserAndPeers drives a member closure
// through the same path as a suspension: members.Service.Close publishes a
// member.entitlement_changed outbox event, and SyncMember (the NetBird step
// the worker runs for that event) takes every device out of the paid access
// groups. The NetBird user and peers, and the control plane's mapping to
// them, stay; the member leaves the serving set and keeps no open overlay
// binding, so exits stop forwarding for it.
func TestClose_WithdrawsNetBirdAccessKeepsUserAndPeers(t *testing.T) {
	issuer := "https://issuer.example.invalid"
	env := newD052Env(t, issuer, 3)
	ctx := t.Context()

	member := env.loginMember(issuer, "portal", "subject-close")
	env.grantMember(member, env.revision, 2*time.Hour)
	peers := []string{"peer-close-1", "peer-close-2"}
	env.addUpstreamPeer("subject-close", peers[0], "100.64.0.121")
	env.addUpstreamPeer("subject-close", peers[1], "100.64.0.122")
	if err := env.adapter.Discover(ctx, env.devices); err != nil {
		t.Fatal(err)
	}
	if err := env.devices.SyncMember(ctx, member); err != nil {
		t.Fatal(err)
	}
	for _, peer := range peers {
		if !env.upstream.peerAuthorized(peer) {
			t.Fatalf("%s not in a paid access group before close", peer)
		}
	}
	serving := func() bool {
		t.Helper()
		rows, err := entitlement.ListServingMembersForGroups(ctx, env.pool, []uuid.UUID{env.group}, env.now)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(rows, func(m entitlement.ServingMember) bool { return m.MemberID == member })
	}
	if !serving() {
		t.Fatal("member not serving before close")
	}
	mappings := func() (users, external int) {
		t.Helper()
		if err := env.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM netbird_user_bindings WHERE member_id=$1),(SELECT count(*) FROM external_bindings WHERE provider='netbird' AND external_id=ANY($2))`, member, []string{"users:subject-close", "peers:" + peers[0], "peers:" + peers[1]}).Scan(&users, &external); err != nil {
			t.Fatal(err)
		}
		return users, external
	}
	usersBefore, externalBefore := mappings()
	if usersBefore != 1 || externalBefore != 1+len(peers) {
		t.Fatalf("NetBird mappings before close = %d users, %d external bindings", usersBefore, externalBefore)
	}
	var eventsBefore int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type='member.entitlement_changed' AND aggregate_id=$1`, member).Scan(&eventsBefore); err != nil {
		t.Fatal(err)
	}

	// As in F-06, close one microsecond after admission so the clamped
	// binding interval has ended at the fixture clock.
	env.now = env.now.Add(time.Microsecond)
	env.engine.Now = func() time.Time { return env.now }
	m, err := env.members.Get(ctx, entitlement.Actor{ID: uuid.New(), Role: "admin"}, member)
	if err != nil {
		t.Fatal(err)
	}
	cmd := entitlement.Command{Actor: entitlement.Actor{ID: uuid.New(), Role: "admin", RequestID: uuid.New()}, Key: uuid.New()}
	change, err := env.members.Close(ctx, cmd, member, &m.ResourceVersion, "TEST ONLY closure")
	if err != nil || change.OperationID == nil {
		t.Fatal(change, err)
	}

	// The outbox carries what the worker's member.entitlement_changed handler
	// checks: this member, the closing revision, already current in entitlements,
	// and the old exit groups so their exits are recompiled.
	var total int
	if err = env.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type='member.entitlement_changed' AND aggregate_id=$1`, member).Scan(&total); err != nil || total != eventsBefore+1 {
		t.Fatalf("close enqueued %d member.entitlement_changed events, want 1 (%v)", total-eventsBefore, err)
	}
	var version string
	var raw []byte
	if err = env.pool.QueryRow(ctx, `SELECT aggregate_version,payload FROM outbox_events WHERE event_type='member.entitlement_changed' AND aggregate_id=$1 AND delivered_at IS NULL AND dead_lettered_at IS NULL ORDER BY created_at DESC,id DESC LIMIT 1`, member).Scan(&version, &raw); err != nil {
		t.Fatal(err)
	}
	var event entitlement.Projection
	if err = json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event.MemberID != member || event.Revision != change.Revision || version != change.Revision.String() || event.State != "closed" || event.Allows(env.now) || !slices.Contains(event.ExitGroups, env.group) {
		t.Fatalf("close event %s, want member %s revision %s state closed with group %s", raw, member, change.Revision, env.group)
	}
	var current decstr.U64
	if err = env.pool.QueryRow(ctx, `SELECT revision::text FROM entitlements WHERE member_id=$1`, member).Scan(&current); err != nil || current != change.Revision {
		t.Fatalf("entitlement revision %s, want %s (%v)", current, change.Revision, err)
	}
	opState := func() (netbird, nodes string) {
		t.Helper()
		if err := env.pool.QueryRow(ctx, `SELECT steps->'netbird'->>'status',steps->'nodes'->>'status' FROM operations WHERE id=$1`, *change.OperationID).Scan(&netbird, &nodes); err != nil {
			t.Fatal(err)
		}
		return netbird, nodes
	}
	if netbird, nodes := opState(); netbird != "pending" || nodes != "pending" {
		t.Fatalf("close operation before sync = netbird %s, nodes %s", netbird, nodes)
	}

	// The worker's NetBird step for member.entitlement_changed.
	if err = env.devices.SyncMember(ctx, member); err != nil {
		t.Fatal(err)
	}
	for _, peer := range peers {
		if env.upstream.peerAuthorized(peer) {
			t.Errorf("closed member's %s is still in a paid access group", peer)
		}
	}
	env.upstream.mu.Lock()
	_, userKept := env.upstream.users["subject-close"]
	peersKept := 0
	for _, peer := range peers {
		if _, ok := env.upstream.peers[peer]; ok {
			peersKept++
		}
	}
	env.upstream.mu.Unlock()
	if !userKept || peersKept != len(peers) {
		t.Errorf("close deleted NetBird objects: user kept %v, %d of %d peers kept", userKept, peersKept, len(peers))
	}
	if users, external := mappings(); users != usersBefore || external != externalBefore {
		t.Errorf("NetBird mappings after close = %d users, %d external bindings; want %d, %d", users, external, usersBefore, externalBefore)
	}
	var withdrawn int
	if err = env.pool.QueryRow(ctx, `SELECT count(*) FROM member_devices d JOIN device_authorization_observations o ON o.device_id=d.id
		WHERE d.member_id=$1 AND d.status='closed' AND NOT o.observed_authorized AND o.observed_version=d.resource_version AND o.observed_entitlement_revision=$2::numeric`, member, change.Revision.String()).Scan(&withdrawn); err != nil || withdrawn != len(peers) {
		t.Errorf("%d closed devices observed withdrawn at revision %s, want %d (%v)", withdrawn, change.Revision, len(peers), err)
	}
	// The NetBird step completes on read-back; the nodes step is the compile's.
	if netbird, nodes := opState(); netbird != "succeeded" || nodes != "pending" {
		t.Errorf("close operation after sync = netbird %s, nodes %s; want succeeded, pending", netbird, nodes)
	}

	// Exits: the member is out of the single serving predicate that policy,
	// lease and exit readers share, and no overlay binding is open (F-06).
	if serving() {
		t.Error("closed member is still in the serving set")
	}
	var open int
	if err = env.pool.QueryRow(ctx, `SELECT count(*) FROM device_bindings WHERE member_id=$1 AND valid_from<=$2 AND valid_until>$2`, member, env.now).Scan(&open); err != nil || open != 0 {
		t.Errorf("closed member has %d open device_bindings (%v)", open, err)
	}
}
