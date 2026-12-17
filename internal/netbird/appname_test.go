package netbird

import (
	"context"
	"testing"
)

// TestEXIT02_RouteNetworkIDIsTheNamePortalShowsMembers pins the network ID a
// published exit's route carries. NetBird lists an exit by this ID, not by
// the display name in the route description, so the member exits page and
// the admin node page compute the same name from the exit ID
// (apps/portal/src/lib/appExitName.ts). The portal test pins the same
// example; change both together.
func TestEXIT02_RouteNetworkIDIsTheNamePortalShowsMembers(t *testing.T) {
	_, c := newFake(t)
	ctx := context.Background()
	g, err := c.EnsurePaidGroup(ctx, "TEST-plan")
	require(t, err)
	x := testExit(g)
	x.ExitID = "caba5aec-4b2b-432c-9512-211a7b3e96db"
	x.Description = "Tokyo 1"
	route, err := c.PublishExit(ctx, x)
	require(t, err)
	const want = "fvpn-exit-525d4b183cc1becbd640b559"
	if route.NetworkID != want {
		t.Fatalf("route network ID = %q, want %q (the portal shows members this name)", route.NetworkID, want)
	}
	x.Description = "Tokyo 1 renamed"
	route, err = c.PublishExit(ctx, x)
	require(t, err)
	if route.NetworkID != want {
		t.Fatalf("a renamed exit changed its network ID to %q", route.NetworkID)
	}
}
