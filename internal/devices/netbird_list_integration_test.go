//go:build integration

package devices

import (
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
)

func TestAT08_NetBirdBindingsListOneKindAndDeployment(t *testing.T) {
	ctx := t.Context()
	store := NetBirdBindings{Pool: dbtest.New(t)}
	observed := time.Now().UTC().Truncate(time.Microsecond)
	hash := strings.Repeat("ab", 32)
	for _, b := range []netbird.Binding{
		{DeploymentID: "TEST-a", Kind: "groups", InternalID: "paid:TEST-plan-1", ExternalID: "TEST-group-1", DesiredHash: hash, LastObservedAt: observed},
		{DeploymentID: "TEST-a", Kind: "groups", InternalID: "resolvers", ExternalID: "TEST-group-2", DesiredHash: hash, LastObservedAt: observed},
		{DeploymentID: "TEST-a", Kind: "groups", InternalID: "paid:TEST-plan-2", ExternalID: "TEST-group-3"},
		{DeploymentID: "TEST-a", Kind: "policies", InternalID: "dns:udp", ExternalID: "TEST-policy-1", DesiredHash: hash, LastObservedAt: observed},
		{DeploymentID: "TEST-b", Kind: "groups", InternalID: "paid:TEST-plan-1", ExternalID: "TEST-group-9", DesiredHash: hash, LastObservedAt: observed},
	} {
		if err := store.Put(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.List(ctx, "TEST-a", "groups")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"paid:TEST-plan-1": "TEST-group-1", "resolvers": "TEST-group-2", "paid:TEST-plan-2": "TEST-group-3"}
	if len(got) != len(want) {
		t.Fatalf("List returned %d bindings, want %d: %+v", len(got), len(want), got)
	}
	for _, b := range got {
		if b.Kind != "groups" || b.DeploymentID != "TEST-a" || want[b.InternalID] != b.ExternalID {
			t.Fatalf("unexpected binding %+v", b)
		}
		if confirmed := !b.LastObservedAt.IsZero(); confirmed != (b.InternalID != "paid:TEST-plan-2") {
			t.Fatalf("binding %q observation = %v", b.InternalID, b.LastObservedAt)
		}
	}
	none, err := store.List(ctx, "TEST-c", "groups")
	if err != nil || len(none) != 0 {
		t.Fatalf("List for an unknown deployment = %v, %v", none, err)
	}
}
