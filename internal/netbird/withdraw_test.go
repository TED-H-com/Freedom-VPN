package netbird

import (
	"context"
	"slices"
	"testing"
)

// TEST ONLY: a paid group the restored database holds no binding for.
const unboundPaid = "fvpn-paid-cccccccccccccccccccccccc"

// members is a group's peers list as NetBird returns it.
func members(peers ...string) []any {
	out := []any{}
	for _, p := range peers {
		out = append(out, map[string]any{"id": p, "name": "TEST ONLY peer"})
	}
	return out
}

func TestWithdrawPaidGroupsRemovesOnlyThePeer(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	a, e := c.EnsurePaidGroup(ctx, "TEST-plan-a")
	require(t, e)
	b, e := c.EnsurePaidGroup(ctx, "TEST-plan-b")
	require(t, e)
	require(t, c.ApplyDeviceAuthorization(ctx, testDevice(), []string{a, b}))
	f.objects["groups"][a]["peers"] = members("TEST-device", "TEST-device-b")
	f.objects["groups"]["TEST-unbound"] = decodeObject(object{"id": "TEST-unbound", "name": unboundPaid, "peers": []any{object{"id": "TEST-device"}}, "resources": []any{}})
	f.objects["groups"]["TEST-all"]["peers"] = members("TEST-device", "TEST-device-b")

	left, e := c.WithdrawPaidGroups(ctx, "TEST-device")
	require(t, e)
	names := []string{stringField(f.objects["groups"][a], "name"), stringField(f.objects["groups"][b], "name"), unboundPaid}
	slices.Sort(names)
	if !slices.Equal(left, names) {
		t.Fatalf("left = %v, want %v", left, names)
	}
	for _, id := range []string{a, b, "TEST-unbound"} {
		if slices.Contains(ids(f.objects["groups"][id]["peers"]), "TEST-device") {
			t.Fatalf("peer still in paid group %s", id)
		}
	}
	if got := ids(f.objects["groups"][a]["peers"]); !slices.Equal(got, []string{"TEST-device-b"}) {
		t.Fatalf("other member of the paid group changed: %v", got)
	}
	if got := ids(f.objects["groups"]["TEST-all"]["peers"]); !slices.Equal(got, []string{"TEST-device", "TEST-device-b"}) {
		t.Fatalf("non-paid group changed: %v", got)
	}
	if _, ok := f.objects["peers"]["TEST-device"]; !ok {
		t.Fatal("peer deleted")
	}

	writes := f.writeCount()
	left, e = c.WithdrawPaidGroups(ctx, "TEST-device")
	require(t, e)
	if left != nil || f.writeCount() != writes {
		t.Fatalf("repeat withdrawal: left = %v, writes %d -> %d", left, writes, f.writeCount())
	}
	if _, e = c.WithdrawPaidGroups(ctx, ""); !IsKind(e, Invalid) {
		t.Fatalf("empty peer: %v", e)
	}
}

func TestWithdrawPaidGroupsUnconfirmedWrite(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	f.objects["groups"]["TEST-unbound"] = decodeObject(object{"id": "TEST-unbound", "name": unboundPaid, "peers": []any{object{"id": "TEST-device"}}, "resources": []any{}})
	f.stale = "groups"
	if _, e := c.WithdrawPaidGroups(ctx, "TEST-device"); !IsKind(e, Unconfirmed) {
		t.Fatalf("a write NetBird did not keep was accepted: %v", e)
	}
}

func TestAT07_WithdrawRevokedRouteRechecksOwnership(t *testing.T) {
	f, c := newFake(t)
	ctx := t.Context()
	g, err := c.EnsurePaidGroup(ctx, "TEST-plan")
	require(t, err)
	exit := testExit(g)
	route, err := c.PublishExit(ctx, exit)
	require(t, err)
	writes := f.writeCount()
	// Management can change the route after the worker checks its owner.
	f.objects["routes"][route.ID]["peer"] = "TEST-replacement"
	if err = c.WithdrawRevokedRoute(ctx, exit.ExitID, route.ID, route.Peer); !IsKind(err, Conflict) || f.writeCount() != writes {
		t.Fatalf("changed owner: error = %v, writes = %d", err, f.writeCount()-writes)
	}
	f.objects["routes"][route.ID]["peer"] = route.Peer
	if err = c.WithdrawRevokedRoute(ctx, exit.ExitID, "", ""); !IsKind(err, Conflict) || f.writeCount() != writes {
		t.Fatalf("route appeared: error = %v, writes = %d", err, f.writeCount()-writes)
	}
	require(t, c.WithdrawRevokedRoute(ctx, exit.ExitID, route.ID, route.Peer))
	require(t, c.WithdrawRevokedRoute(ctx, exit.ExitID, "", ""))
	if f.writeCount() != writes+1 || len(f.objects["routes"]) != 0 || len(f.objects["policies"]) != 1 {
		t.Fatal("expected only the revoked route to be deleted, once")
	}
}

func TestDisableRouteKeepsTheRestOfTheRoute(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	g, e := c.EnsurePaidGroup(ctx, "TEST-plan")
	require(t, e)
	route, e := c.PublishExit(ctx, testExit(g))
	require(t, e)
	before := projection("routes", f.objects["routes"][route.ID])

	changed, e := c.DisableRoute(ctx, route.ID)
	require(t, e)
	if !changed {
		t.Fatal("enabled route reported unchanged")
	}
	after := projection("routes", f.objects["routes"][route.ID])
	if after["enabled"] != false {
		t.Fatal("route still enabled")
	}
	before["enabled"] = false
	wh, _ := hash(before)
	ah, _ := hash(after)
	if wh != ah {
		t.Fatalf("other route fields changed:\nbefore %v\nafter  %v", before, after)
	}

	writes := f.writeCount()
	changed, e = c.DisableRoute(ctx, route.ID)
	require(t, e)
	if changed || f.writeCount() != writes {
		t.Fatal("disabled route written again")
	}
	// The binding is kept, so publishing the exit again turns the route back on.
	again, e := c.PublishExit(ctx, testExit(g))
	require(t, e)
	if again.ID != route.ID || !again.Enabled {
		t.Fatalf("republished route = %+v", again)
	}
}

func TestDisableRouteWithoutBinding(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	f.objects["routes"]["TEST-stale"] = decodeObject(object{"id": "TEST-stale", "network_id": "TEST ONLY stale exit", "description": "TEST ONLY",
		"network": "0.0.0.0/0", "peer": "TEST-device", "groups": []any{"TEST-all"}, "enabled": true, "masquerade": true, "metric": 9999,
		"keep_route": false, "skip_auto_apply": false, "access_control_groups": []any{}, "domains": nil})
	changed, e := c.DisableRoute(ctx, "TEST-stale")
	require(t, e)
	if !changed || f.objects["routes"]["TEST-stale"]["enabled"] != false || f.objects["routes"]["TEST-stale"]["masquerade"] != true {
		t.Fatalf("route = %v", f.objects["routes"]["TEST-stale"])
	}
	if _, e = c.DisableRoute(ctx, "TEST-missing"); !IsKind(e, NotFound) {
		t.Fatalf("missing route: %v", e)
	}
	if _, e = c.DisableRoute(ctx, ""); !IsKind(e, Invalid) {
		t.Fatalf("empty route: %v", e)
	}
	f.objects["routes"]["TEST-stale"]["enabled"] = true
	f.stale = "routes"
	if _, e = c.DisableRoute(ctx, "TEST-stale"); !IsKind(e, Unconfirmed) {
		t.Fatalf("a write NetBird did not keep was accepted: %v", e)
	}
}

func TestRouteRequestLeavesOutEmptyAlternatives(t *testing.T) {
	r := routeRequest(object{"peer": "", "peer_groups": []any{"TEST-g"}, "network": "", "domains": []any{"example.com"}, "groups": []any{}, "enabled": false})
	if _, ok := r["peer"]; ok {
		t.Fatal("empty peer sent")
	}
	if _, ok := r["network"]; ok {
		t.Fatal("empty network sent")
	}
	if len(ids(r["peer_groups"])) != 1 || len(ids(r["domains"])) != 1 {
		t.Fatalf("request = %v", r)
	}
	if _, ok := r["groups"]; !ok {
		t.Fatal("distribution groups dropped")
	}
	r = routeRequest(object{"peer": "TEST-p", "peer_groups": []any{}, "network": "0.0.0.0/0", "domains": []any{}})
	if _, ok := r["peer_groups"]; ok {
		t.Fatal("empty peer_groups sent")
	}
	if _, ok := r["domains"]; ok {
		t.Fatal("empty domains sent")
	}
}
