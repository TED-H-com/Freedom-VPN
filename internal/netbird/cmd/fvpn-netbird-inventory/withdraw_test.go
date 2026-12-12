package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// TEST ONLY synthetic identities.
var (
	adminID = uuid.MustParse("00000000-0000-4000-8000-0000000000a1")
	nodeID  = "00000000-0000-4000-8000-0000000000b1"
	devID   = "00000000-0000-4000-8000-0000000000c1"
)

// fakeNetBird is a changer whose NetBird state the withdrawals edit in place,
// so the report read after the changes shows them.
type fakeNetBird struct {
	inv         netbird.Inventory
	recs        records
	write       bool
	withdrawErr error
	disableErr  error
	auditErr    error
	calls       []string
	entries     []audit.Entry
}

func (f *fakeNetBird) ReadInventory(context.Context) (netbird.Inventory, error) {
	f.calls = append(f.calls, "read")
	return f.inv, nil
}
func (f *fakeNetBird) Records(context.Context) (records, error) { return f.recs, nil }
func (f *fakeNetBird) IsAdmin(_ context.Context, id uuid.UUID) (bool, error) {
	return id == adminID, nil
}
func (f *fakeNetBird) WithdrawPaidGroups(_ context.Context, peer string) ([]string, error) {
	f.calls = append(f.calls, "withdraw "+peer)
	if f.withdrawErr != nil {
		return nil, f.withdrawErr
	}
	var left []string
	for i, p := range f.inv.Peers {
		if p.ID != peer {
			continue
		}
		var keep []netbird.InventoryGroup
		for _, g := range p.Groups {
			if netbird.IsPaidGroupName(g.Name) {
				left = append(left, g.Name)
			} else {
				keep = append(keep, g)
			}
		}
		f.inv.Peers[i].Groups = keep
	}
	slices.Sort(left)
	return left, nil
}
func (f *fakeNetBird) DisableRoute(_ context.Context, route string) (bool, error) {
	f.calls = append(f.calls, "disable "+route)
	if f.disableErr != nil {
		return false, f.disableErr
	}
	for i, r := range f.inv.Routes {
		if r.ID == route {
			was := r.Enabled
			f.inv.Routes[i].Enabled = false
			return was, nil
		}
	}
	return false, errors.New("TEST ONLY no such route")
}
func (f *fakeNetBird) Audit(_ context.Context, e audit.Entry) error {
	if _, err := audit.NewEvent(e); err != nil {
		return err
	}
	f.entries = append(f.entries, e)
	return f.auditErr
}

func openChanger(f *fakeNetBird) opener {
	return func(_ context.Context, configFile string, write bool) (source, func(), error) {
		f.write = write
		return f, func() {}, nil
	}
}

// restored is a restored database's view: a fenced device and a revoked node
// incarnation, plus a peer it never heard of.
func restored() *fakeNetBird {
	inv := netbird.Inventory{ObservedAt: after, Peers: []netbird.InventoryPeer{
		peer("fenced", before, paidA, "All"),
		peer("ghost", after, paidA, paidB),
		peer("ok", before, paidA),
		peer("oldnode", before),
	}, Routes: []netbird.InventoryRoute{route("exit-old", "oldnode", true), route("exit-ghost", "ghost", true)}}
	return &fakeNetBird{inv: inv, recs: records{
		Devices: map[string]device{
			"fenced": {ID: devID, MemberID: "m", Status: "authorized", Fenced: true},
			"ok":     {ID: "d2", MemberID: "m", Status: "authorized"},
		},
		Incarnations: map[string]incarnation{"oldnode": {NodeID: nodeID, IncarnationID: "i", Lifecycle: "registered", Revoked: true, Current: true}},
	}}
}

func withdrawArgs(extra ...string) []string {
	return append([]string{"-config", "control.json", "-actor", adminID.String(), "-reason", "TEST ONLY post-restore withdrawal"}, extra...)
}

func TestWithdrawalChangesAuditsAndReportsAgain(t *testing.T) {
	f := restored()
	var out bytes.Buffer
	err := run(context.Background(), withdrawArgs("-withdraw-peer", "ghost", "-withdraw-peer", "fenced", "-withdraw-peer", "ghost",
		"-disable-route", "exit-old", "-disable-route", "exit-ghost"), &out, openChanger(f))
	if err != nil {
		t.Fatalf("err = %v\n%s", err, out.String())
	}
	if !f.write {
		t.Fatal("source not opened for writing")
	}
	want := []string{"read", "withdraw fenced", "withdraw ghost", "disable exit-ghost", "disable exit-old", "read"}
	if !slices.Equal(f.calls, want) {
		t.Fatalf("calls = %v, want %v", f.calls, want)
	}
	got := lines(t, out.String())
	// 2 withdrawn, 2 disabled, 4 peers, 2 routes, 1 summary.
	if len(got) != 11 {
		t.Fatalf("lines = %d:\n%s", len(got), out.String())
	}
	var ghost withdrawnLine
	if err := json.Unmarshal(got[1]["withdrawn"], &ghost); err != nil {
		t.Fatal(err)
	}
	if ghost.PeerID != "ghost" || !slices.Equal(ghost.PaidGroups, []string{paidA, paidB}) {
		t.Fatalf("ghost line = %+v", ghost)
	}
	var old disabledLine
	if err := json.Unmarshal(got[3]["disabled"], &old); err != nil {
		t.Fatal(err)
	}
	if old.RouteID != "exit-old" || !old.Changed || old.PeerID != "oldnode" {
		t.Fatalf("route line = %+v", old)
	}
	var sum summary
	if err := json.Unmarshal(got[10]["summary"], &sum); err != nil {
		t.Fatal(err)
	}
	if sum.Withdraw != 0 || sum.Expected != 2 || sum.Review != 4 {
		t.Fatalf("summary after the changes = %+v", sum)
	}

	if len(f.entries) != 4 {
		t.Fatalf("audit entries = %d", len(f.entries))
	}
	for _, e := range f.entries {
		if e.Actor.ID != adminID || e.Actor.Type != api.AuditEventActorTypeAdmin || e.Result != api.AuditEventResultSucceeded {
			t.Fatalf("entry = %+v", e)
		}
		if e.After["reason"] != "TEST ONLY post-restore withdrawal" {
			t.Fatalf("reason = %v", e.After["reason"])
		}
	}
	fenced := f.entries[0]
	if fenced.Action != actionWithdrawPaidGroups || fenced.Resource.Type != api.ResourceTypeMemberDevice || fenced.Resource.Id.String() != devID {
		t.Fatalf("fenced entry = %+v", fenced)
	}
	if g := f.entries[1]; g.Resource.Type != api.ResourceTypeFleetConfig || g.After["peer_id"] != "ghost" {
		t.Fatalf("ghost entry = %+v", g)
	}
	if r := f.entries[3]; r.Action != actionDisableRoute || r.Resource.Type != api.ResourceTypeNode || r.Resource.Id.String() != nodeID {
		t.Fatalf("route entry = %+v", r)
	}
	before, afterDiff, err := audit.Diff(fenced.Before, fenced.After, fenced.Fields...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(before), paidA) || !strings.Contains(string(afterDiff), `"paid_groups":[]`) || !strings.Contains(string(afterDiff), `"withdrawn_paid_groups":["`+paidA+`"]`) {
		t.Fatalf("diff = %s -> %s", before, afterDiff)
	}
}

func TestWithdrawalLeavesWhatIsStillMarkedWithdraw(t *testing.T) {
	f := restored()
	var out bytes.Buffer
	err := run(context.Background(), withdrawArgs("-withdraw-peer", "ghost"), &out, openChanger(f))
	if !errors.Is(err, errFindings) {
		t.Fatalf("err = %v", err)
	}
	got := lines(t, out.String())
	var sum summary
	if err := json.Unmarshal(got[len(got)-1]["summary"], &sum); err != nil {
		t.Fatal(err)
	}
	// The fenced device, the revoked node and both routes are still withdraw,
	// and so is ghost, which left its paid groups but still serves exit-ghost.
	if sum.Withdraw != 5 {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestWithdrawalRefusesBeforeAnyChange(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "expected peer", args: []string{"-withdraw-peer", "ghost", "-withdraw-peer", "ok"}, want: "peer ok is marked expected"},
		{name: "unknown peer", args: []string{"-withdraw-peer", "nobody"}, want: "peer nobody is not in NetBird"},
		{name: "peer marked for routes only", args: []string{"-withdraw-peer", "oldnode"}, want: "holds no paid group; it is marked withdraw for its routes TEST-net-exit-old"},
		{name: "unknown route", args: []string{"-disable-route", "nothing"}, want: "route nothing is not in NetBird"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := restored()
			var out bytes.Buffer
			err := run(context.Background(), withdrawArgs(tc.args...), &out, openChanger(f))
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "nothing was changed") {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if slices.ContainsFunc(f.calls, func(c string) bool { return c != "read" }) || len(f.entries) != 0 || out.Len() != 0 {
				t.Fatalf("changed something: calls %v, entries %d, out %q", f.calls, len(f.entries), out.String())
			}
		})
	}
	f := restored()
	f.inv.Routes[0].Enabled = false
	f.inv.Peers[3].Groups = nil
	err := run(context.Background(), withdrawArgs("-disable-route", "exit-old"), &bytes.Buffer{}, openChanger(f))
	if err == nil || !strings.Contains(err.Error(), "route exit-old is marked review") {
		t.Fatalf("disabled route: %v", err)
	}
}

func TestWithdrawalNeedsAnAdministrator(t *testing.T) {
	f := restored()
	err := run(context.Background(), []string{"-config", "control.json", "-actor", uuid.NewString(), "-reason", "TEST ONLY", "-withdraw-peer", "ghost"}, &bytes.Buffer{}, openChanger(f))
	if err == nil || !strings.Contains(err.Error(), "not an administrator identity") {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestWithdrawalFailureIsAuditedAndStops(t *testing.T) {
	f := restored()
	f.withdrawErr = &netbird.Error{Kind: netbird.Unconfirmed}
	var out bytes.Buffer
	err := run(context.Background(), withdrawArgs("-withdraw-peer", "fenced", "-disable-route", "exit-old"), &out, openChanger(f))
	if err == nil || !strings.Contains(err.Error(), "withdraw peer fenced") || !strings.Contains(err.Error(), "unconfirmed") {
		t.Fatalf("err = %v", err)
	}
	if slices.Contains(f.calls, "disable exit-old") {
		t.Fatal("run went on after a failure")
	}
	if len(f.entries) != 1 || f.entries[0].Result != api.AuditEventResultFailed || f.entries[0].After["error_kind"] != "unconfirmed" {
		t.Fatalf("entries = %+v", f.entries)
	}
	if out.Len() != 0 {
		t.Fatalf("out = %q", out.String())
	}

	f = restored()
	f.auditErr = errors.New("TEST ONLY audit insert failed")
	out.Reset()
	err = run(context.Background(), withdrawArgs("-withdraw-peer", "fenced", "-withdraw-peer", "ghost"), &out, openChanger(f))
	if err == nil || !strings.Contains(err.Error(), "write audit event for peer fenced") {
		t.Fatalf("err = %v", err)
	}
	if slices.Contains(f.calls, "withdraw ghost") {
		t.Fatal("run went on after the audit write failed")
	}
}

func TestWithdrawalFlags(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "actor without a change", args: []string{"-config", "control.json", "-actor", adminID.String()}, want: "go with -withdraw-peer"},
		{name: "reason without a change", args: []string{"-config", "control.json", "-reason", "x"}, want: "go with -withdraw-peer"},
		{name: "no actor", args: []string{"-config", "control.json", "-reason", "x", "-withdraw-peer", "p"}, want: "-actor is required"},
		{name: "bad actor", args: []string{"-config", "control.json", "-actor", "admin", "-reason", "x", "-disable-route", "r"}, want: "administrator identity UUID"},
		{name: "nil actor", args: []string{"-config", "control.json", "-actor", uuid.Nil.String(), "-reason", "x", "-disable-route", "r"}, want: "administrator identity UUID"},
		{name: "blank reason", args: []string{"-config", "control.json", "-actor", adminID.String(), "-reason", "  ", "-disable-route", "r"}, want: "-reason is required"},
		{name: "long reason", args: []string{"-config", "control.json", "-actor", adminID.String(), "-reason", strings.Repeat("x", maxReason+1), "-disable-route", "r"}, want: "longer than 500"},
		{name: "empty peer", args: []string{"-config", "control.json", "-withdraw-peer", ""}, want: "must not be empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := restored()
			err := run(context.Background(), tc.args, &bytes.Buffer{}, openChanger(f))
			var u usageError
			if !errors.As(err, &u) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want usage error %q", err, tc.want)
			}
			if len(f.calls) != 0 {
				t.Fatalf("calls = %v", f.calls)
			}
		})
	}
	// A read-only run opens the source read-only.
	f := restored()
	_ = run(context.Background(), []string{"-config", "control.json"}, &bytes.Buffer{}, openChanger(f))
	if f.write {
		t.Fatal("read-only run opened for writing")
	}
}
