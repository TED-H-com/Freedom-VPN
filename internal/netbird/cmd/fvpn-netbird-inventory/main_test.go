package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
)

// TEST ONLY synthetic identifiers.
const (
	paidA = "fvpn-paid-aaaaaaaaaaaaaaaaaaaaaaaa"
	paidB = "fvpn-paid-bbbbbbbbbbbbbbbbbbbbbbbb"
)

var (
	restorePoint = time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)
	before       = restorePoint.Add(-time.Hour)
	after        = restorePoint.Add(time.Hour)
)

func peer(id string, created time.Time, groups ...string) netbird.InventoryPeer {
	p := netbird.InventoryPeer{ID: id, Name: "TEST ONLY " + id, IP: "100.64.0.1", CreatedAt: created}
	for i, g := range groups {
		p.Groups = append(p.Groups, netbird.InventoryGroup{ID: "TEST-group-" + string(rune('a'+i)), Name: g})
	}
	return p
}

func route(id, peer string, enabled bool) netbird.InventoryRoute {
	return netbird.InventoryRoute{Route: netbird.Route{ID: id, NetworkID: "TEST-net-" + id, Network: "0.0.0.0/0", Peer: peer, Enabled: enabled}}
}

func currentNode() incarnation {
	return incarnation{NodeID: "TEST-node", IncarnationID: "TEST-inc", Lifecycle: "registered", Current: true}
}

func TestClassifyPeers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		peer   netbird.InventoryPeer
		routes []netbird.InventoryRoute
		dev    *device
		inc    *incarnation
		want   string
		record string
		reason string
	}{
		{name: "authorized device with paid group", peer: peer("p", before, paidA), dev: &device{ID: "d", MemberID: "m", Status: "authorized"}, want: actionExpected, record: "device"},
		{name: "fenced authorized device with paid group", peer: peer("p", before, paidA), dev: &device{ID: "d", Status: "authorized", Fenced: true}, want: actionWithdraw, reason: "fenced"},
		{name: "fenced authorized device without paid group", peer: peer("p", before), dev: &device{ID: "d", Status: "authorized", Fenced: true}, want: actionExpected},
		{name: "pending device without paid group", peer: peer("p", before, "All"), dev: &device{ID: "d", Status: "pending"}, want: actionExpected},
		{name: "pending device with paid group", peer: peer("p", before, paidA), dev: &device{ID: "d", Status: "pending"}, want: actionWithdraw, reason: "pending"},
		{name: "revoked device with paid group", peer: peer("p", before, paidA), dev: &device{ID: "d", Status: "revoked"}, want: actionWithdraw, reason: "revoked"},
		{name: "revoked device without paid group", peer: peer("p", before), dev: &device{ID: "d", Status: "revoked"}, want: actionReview},
		{name: "closed device without paid group", peer: peer("p", before), dev: &device{ID: "d", Status: "closed"}, want: actionReview},
		{name: "authorized device serving a route", peer: peer("p", before, paidA), routes: []netbird.InventoryRoute{route("r", "p", true)}, dev: &device{ID: "d", Status: "authorized"}, want: actionWithdraw, reason: "serves a route"},
		{name: "current node", peer: peer("p", before, "fvpn-node-group"), inc: ptr(currentNode()), want: actionExpected, record: "node"},
		{name: "current node serving an exit", peer: peer("p", before), routes: []netbird.InventoryRoute{route("r", "p", true)}, inc: ptr(currentNode()), want: actionExpected},
		{name: "current node in a paid group", peer: peer("p", before, paidA), inc: ptr(currentNode()), want: actionWithdraw, reason: "paid group"},
		{name: "superseded incarnation serving an exit", peer: peer("p", before), routes: []netbird.InventoryRoute{route("r", "p", true)}, inc: &incarnation{Lifecycle: "registered"}, want: actionWithdraw, reason: "not the node's current incarnation"},
		{name: "superseded incarnation idle", peer: peer("p", before), inc: &incarnation{Lifecycle: "registered"}, want: actionReview},
		{name: "revoked incarnation serving an exit", peer: peer("p", before), routes: []netbird.InventoryRoute{route("r", "p", true)}, inc: &incarnation{Lifecycle: "registered", Current: true, Revoked: true}, want: actionWithdraw, reason: "incarnation is revoked"},
		{name: "retired node serving an exit", peer: peer("p", before), routes: []netbird.InventoryRoute{route("r", "p", true)}, inc: &incarnation{Lifecycle: "retired", Current: true}, want: actionWithdraw, reason: "node is retired"},
		{name: "disabled route does not count as serving", peer: peer("p", before), routes: []netbird.InventoryRoute{route("r", "p", false)}, inc: &incarnation{Lifecycle: "revoked", Current: true}, want: actionReview},
		{name: "unknown peer with paid group", peer: peer("p", after, paidB), want: actionWithdraw, record: "none", reason: "absent from the database"},
		{name: "unknown peer serving a route", peer: peer("p", after), routes: []netbird.InventoryRoute{route("r", "p", true)}, want: actionWithdraw},
		{name: "unknown idle peer", peer: peer("p", after, "All"), want: actionReview, record: "none"},
		{name: "a group that only looks paid is not paid", peer: peer("p", after, "fvpn-paid-short", "fvpn-paid-"+strings.Repeat("x", 25)), want: actionReview},
		{name: "peer recorded twice with paid group", peer: peer("p", before, paidA), dev: &device{ID: "d", Status: "authorized"}, inc: ptr(currentNode()), want: actionWithdraw, record: "node_and_device"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recs := records{Devices: map[string]device{}, Incarnations: map[string]incarnation{}}
			if tc.dev != nil {
				recs.Devices[tc.peer.ID] = *tc.dev
			}
			if tc.inc != nil {
				recs.Incarnations[tc.peer.ID] = *tc.inc
			}
			got := classify(netbird.Inventory{Peers: []netbird.InventoryPeer{tc.peer}, Routes: tc.routes}, recs, restorePoint)
			if len(got.Peers) != 1 {
				t.Fatalf("peers = %d", len(got.Peers))
			}
			p := got.Peers[0]
			if p.Action != tc.want {
				t.Fatalf("action = %s (%s), want %s", p.Action, p.Reason, tc.want)
			}
			if tc.record != "" && p.Record != tc.record {
				t.Fatalf("record = %s, want %s", p.Record, tc.record)
			}
			if tc.reason != "" && !strings.Contains(p.Reason, tc.reason) {
				t.Fatalf("reason = %q, want it to mention %q", p.Reason, tc.reason)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestClassifyRoutes(t *testing.T) {
	recs := records{Devices: map[string]device{"dev": {ID: "d", Status: "authorized"}}, Incarnations: map[string]incarnation{
		"node":    currentNode(),
		"old":     {Lifecycle: "registered"},
		"revoked": {Lifecycle: "revoked", Current: true},
	}}
	grouped := route("grouped", "", true)
	grouped.PeerGroups = []string{"TEST-group"}
	inv := netbird.Inventory{Routes: []netbird.InventoryRoute{
		route("a-current", "node", true),
		route("b-old", "old", true),
		route("c-revoked-disabled", "revoked", false),
		route("d-device", "dev", true),
		route("e-unknown", "ghost", true),
		grouped,
		route("g-nopeer", "", true),
	}}
	want := map[string]string{
		"a-current":          actionExpected,
		"b-old":              actionWithdraw,
		"c-revoked-disabled": actionReview,
		"d-device":           actionWithdraw,
		"e-unknown":          actionWithdraw,
		"grouped":            actionWithdraw,
		"g-nopeer":           actionWithdraw,
	}
	got := classify(inv, recs, time.Time{})
	if len(got.Routes) != len(want) {
		t.Fatalf("routes = %d", len(got.Routes))
	}
	for _, r := range got.Routes {
		if r.Action != want[r.RouteID] {
			t.Errorf("%s: action = %s (%s), want %s", r.RouteID, r.Action, r.Reason, want[r.RouteID])
		}
	}
	for _, r := range got.Routes {
		if r.RouteID == "grouped" && !strings.Contains(r.Reason, "peer groups") {
			t.Errorf("grouped reason = %q", r.Reason)
		}
	}
	if got.Summary.Expected != 1 || got.Summary.Review != 1 || got.Summary.Withdraw != 5 {
		t.Fatalf("summary = %+v", got.Summary)
	}
}

func TestClassifyRestorePointAndOrder(t *testing.T) {
	inv := netbird.Inventory{ObservedAt: after, Peers: []netbird.InventoryPeer{
		peer("z-new", after), peer("a-old", before), peer("m-unknown-time", time.Time{}),
	}}
	got := classify(inv, records{}, restorePoint)
	ids := []string{got.Peers[0].PeerID, got.Peers[1].PeerID, got.Peers[2].PeerID}
	if strings.Join(ids, ",") != "a-old,m-unknown-time,z-new" {
		t.Fatalf("order = %v", ids)
	}
	if a := got.Peers[0].AfterRestorePoint; a == nil || *a {
		t.Fatalf("a-old after = %v", a)
	}
	if got.Peers[1].AfterRestorePoint != nil || got.Peers[1].CreatedAt != "" {
		t.Fatalf("unknown time should leave the mark out: %+v", got.Peers[1])
	}
	if a := got.Peers[2].AfterRestorePoint; a == nil || !*a {
		t.Fatalf("z-new after = %v", a)
	}
	if got.Summary.ObservedAt != after.Format(time.RFC3339) || got.Summary.Peers != 3 || got.Summary.Review != 3 {
		t.Fatalf("summary = %+v", got.Summary)
	}
	if none := classify(inv, records{}, time.Time{}); none.Peers[2].AfterRestorePoint != nil {
		t.Fatal("no restore point should leave the mark out")
	}
}

type fakeSource struct {
	inv      netbird.Inventory
	recs     records
	invErr   error
	recsErr  error
	closed   *bool
	invCalls *int
}

func (f fakeSource) ReadInventory(context.Context) (netbird.Inventory, error) {
	if f.invCalls != nil {
		*f.invCalls++
	}
	return f.inv, f.invErr
}
func (f fakeSource) Records(context.Context) (records, error) { return f.recs, f.recsErr }

func openFake(f fakeSource) opener {
	return func(_ context.Context, configFile string, write bool) (source, func(), error) {
		if write {
			return nil, nil, errors.New("read-only fake opened for writing")
		}
		if configFile != "control.json" {
			return nil, nil, errors.New("unexpected config " + configFile)
		}
		return f, func() {
			if f.closed != nil {
				*f.closed = true
			}
		}, nil
	}
}

func lines(t *testing.T, out string) []map[string]json.RawMessage {
	t.Helper()
	var got []map[string]json.RawMessage
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		if len(m) != 1 {
			t.Fatalf("line %q has %d keys", sc.Text(), len(m))
		}
		got = append(got, m)
	}
	return got
}

func TestRunWritesLinesAndExitStatus(t *testing.T) {
	closed := false
	src := fakeSource{closed: &closed,
		inv: netbird.Inventory{ObservedAt: after, Peers: []netbird.InventoryPeer{
			peer("dev", before, paidA), peer("ghost", after, paidB),
		}, Routes: []netbird.InventoryRoute{route("exit", "node", true)}},
		recs: records{Devices: map[string]device{"dev": {ID: "d", MemberID: "m", Status: "authorized"}},
			Incarnations: map[string]incarnation{"node": currentNode()}},
	}
	var out bytes.Buffer
	err := run(context.Background(), []string{"-config", "control.json", "-restore-point", "2027-01-15T03:00:00Z"}, &out, openFake(src))
	if !errors.Is(err, errFindings) {
		t.Fatalf("err = %v", err)
	}
	if !closed {
		t.Fatal("source not closed")
	}
	got := lines(t, out.String())
	if len(got) != 4 {
		t.Fatalf("lines = %d:\n%s", len(got), out.String())
	}
	var ghost peerResult
	if err := json.Unmarshal(got[1]["peer"], &ghost); err != nil {
		t.Fatal(err)
	}
	if ghost.PeerID != "ghost" || ghost.Action != actionWithdraw || ghost.AfterRestorePoint == nil || !*ghost.AfterRestorePoint || ghost.PaidGroups[0] != paidB {
		t.Fatalf("ghost = %+v", ghost)
	}
	if _, ok := got[2]["route"]; !ok {
		t.Fatalf("third line = %v", got[2])
	}
	var sum summary
	if err := json.Unmarshal(got[3]["summary"], &sum); err != nil {
		t.Fatal(err)
	}
	if sum.Peers != 2 || sum.Routes != 1 || sum.Expected != 2 || sum.Withdraw != 1 {
		t.Fatalf("summary = %+v", sum)
	}
	if strings.Contains(out.String(), "TEST ONLY synthetic token") {
		t.Fatal("output carries a token")
	}
}

func TestRunCleanInventory(t *testing.T) {
	src := fakeSource{inv: netbird.Inventory{Peers: []netbird.InventoryPeer{peer("idle", after)}}}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-config", "control.json"}, &out, openFake(src)); err != nil {
		t.Fatalf("review alone should not fail: %v", err)
	}
	if got := lines(t, out.String()); len(got) != 2 {
		t.Fatalf("lines = %d", len(got))
	}
}

func TestRunUsageAndErrors(t *testing.T) {
	calls := 0
	for _, tc := range []struct {
		name  string
		args  []string
		src   fakeSource
		usage bool
		want  string
	}{
		{name: "no config", args: nil, usage: true, want: "-config is required"},
		{name: "extra argument", args: []string{"-config", "control.json", "extra"}, usage: true, want: "unexpected argument"},
		{name: "bad flag", args: []string{"-nope"}, usage: true},
		{name: "bad restore point", args: []string{"-config", "control.json", "-restore-point", "yesterday"}, usage: true, want: "RFC 3339"},
		{name: "database error", args: []string{"-config", "control.json"}, src: fakeSource{recsErr: errors.New("TEST ONLY db down"), invCalls: &calls}, want: "read database records"},
		{name: "netbird error", args: []string{"-config", "control.json"}, src: fakeSource{invErr: errors.New("TEST ONLY unreachable")}, want: "read NetBird peers and routes"},
		{name: "open error", args: []string{"-config", "other.json"}, want: "unexpected config"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := run(context.Background(), tc.args, &out, openFake(tc.src))
			if err == nil {
				t.Fatal("no error")
			}
			var u usageError
			if errors.As(err, &u) != tc.usage {
				t.Fatalf("usage = %v, err = %v", errors.As(err, &u), err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("output on error: %s", out.String())
			}
		})
	}
	if calls != 0 {
		t.Fatal("NetBird read after a database error")
	}
}

// TestRunHelp proves -h asks for the usage without opening the configuration
// or writing anything; main prints the usage on stderr and exits 0.
func TestRunHelp(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"-help"}, {"-config", "control.json", "-h"}} {
		var out bytes.Buffer
		opened := false
		open := func(context.Context, string, bool) (source, func(), error) {
			opened = true
			return nil, nil, errors.New("TEST ONLY opened")
		}
		if err := run(context.Background(), args, &out, open); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("args %v: err = %v, want flag.ErrHelp", args, err)
		}
		if opened || out.Len() != 0 {
			t.Fatalf("args %v: opened %v, output %q", args, opened, out.String())
		}
	}
}

// TestRunSaysWhyNetBirdRefused proves the line main prints says in words what
// NetBird answered after the step that asked, and keeps the exit statuses.
func TestRunSaysWhyNetBirdRefused(t *testing.T) {
	var out, stderr bytes.Buffer
	err := run(context.Background(), []string{"-config", "control.json"}, &out, openFake(fakeSource{invErr: &netbird.Error{Kind: netbird.Unauthorized, Status: 401}}))
	want := "fvpn-netbird-inventory: read NetBird peers and routes: NetBird did not accept the token in netbird_token_file; it may have expired or been deleted, so create a new access token for the service user and write it to that file (unauthorized, HTTP 401)\n"
	if code := finish(&stderr, err); code != 1 || stderr.String() != want {
		t.Fatalf("exit %d, stderr %q, want 1 and %q", code, stderr.String(), want)
	}
	stderr.Reset()
	err = run(context.Background(), []string{"-config", "control.json"}, &out, openFake(fakeSource{invErr: &netbird.Error{Kind: netbird.Upstream, Status: 503}}))
	if code := finish(&stderr, err); code != 1 || !strings.HasSuffix(stderr.String(), "read NetBird peers and routes: the NetBird management server answered with an error of its own; its log says why (upstream, HTTP 503)\n") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	for _, tc := range []struct {
		err    error
		code   int
		stderr string
	}{
		{nil, 0, ""},
		{flag.ErrHelp, 0, usage + "\n"},
		{usageError{"-config is required"}, 2, "fvpn-netbird-inventory: -config is required\n" + usage + "\n"},
		{errFindings, 3, "fvpn-netbird-inventory: at least one peer or route is marked withdraw\n"},
	} {
		stderr.Reset()
		if code := finish(&stderr, tc.err); code != tc.code || stderr.String() != tc.stderr {
			t.Fatalf("%v: exit %d, stderr %q, want %d and %q", tc.err, code, stderr.String(), tc.code, tc.stderr)
		}
	}
}
