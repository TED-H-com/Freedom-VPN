package netbird

import (
	"context"
	"slices"
	"testing"
	"time"
)

// listlessStore hides MemoryBindingStore.List.
type listlessStore struct{ BindingStore }

func TestAT08_KnownPaidGroupsFeedsBootstrapAccess(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	first, e := c.EnsurePaidGroup(ctx, "TEST-plan-b")
	require(t, e)
	second, e := c.EnsurePaidGroup(ctx, "TEST-plan-a")
	require(t, e)
	// A write the adapter never read back is not a paid group yet.
	require(t, c.store.Put(ctx, Binding{DeploymentID: c.deployment, Kind: "groups", InternalID: "paid:TEST-plan-c", ExternalID: "TEST-unconfirmed"}))
	// Another deployment's paid group is not this deployment's.
	require(t, c.store.Put(ctx, Binding{DeploymentID: "TEST other", Kind: "groups", InternalID: "paid:TEST-plan-a", ExternalID: "TEST-other", DesiredHash: "x", LastObservedAt: time.Now().UTC()}))

	got, e := c.KnownPaidGroups(ctx)
	require(t, e)
	want := []string{first, second}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("KnownPaidGroups = %v, want %v", got, want)
	}

	a := AccessConfig{PaidGroupIDs: got, ResolverPeerIDs: []string{"TEST-device"}, ResolverIPs: []string{"100.64.0.11"}, OpsPorts: []string{"22"}}
	require(t, c.BootstrapAccess(ctx, a))
	// The resolver group BootstrapAccess created is not a paid group.
	again, e := c.KnownPaidGroups(ctx)
	require(t, e)
	if !slices.Equal(again, want) {
		t.Fatalf("KnownPaidGroups after bootstrap = %v, want %v", again, want)
	}
	for _, ns := range f.objects["dns/nameservers"] {
		if groups := ids(ns["groups"]); !slices.Equal(groups, want) {
			t.Fatalf("nameserver group distributes to %v, want %v", groups, want)
		}
	}
}

func TestAT08_KnownPaidGroupsNeedsAListingStore(t *testing.T) {
	_, c := newFake(t)
	c.store = listlessStore{c.store}
	if _, e := c.KnownPaidGroups(context.Background()); !IsKind(e, Invalid) {
		t.Fatalf("KnownPaidGroups without List = %v, want Invalid", e)
	}
}
