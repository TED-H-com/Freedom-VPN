package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

var testNow = time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)

type fakeStore struct {
	admins  map[uuid.UUID]bool
	members map[uuid.UUID]*memberView
	closeIn *closeInput
	// closeErr is returned by Close; afterConflict, when set, is the member a
	// read after the conflict returns.
	closeErr      error
	afterConflict *memberView
	operation     uuid.UUID
	// adminsErr, isAdminErr and memberErr are what the reads return in place
	// of an answer.
	adminsErr, isAdminErr, memberErr error
}

func (f *fakeStore) Admins(context.Context) ([]adminIdentity, error) {
	if f.adminsErr != nil {
		return nil, f.adminsErr
	}
	out := []adminIdentity{}
	for id := range f.admins {
		out = append(out, adminIdentity{ID: id, Issuer: "https://idp.example.com", ClientScope: "admin", Subject: "admin-1", CreatedAt: testNow})
	}
	return out, nil
}
func (f *fakeStore) IsAdmin(_ context.Context, id uuid.UUID) (bool, error) {
	return f.admins[id], f.isAdminErr
}
func (f *fakeStore) Member(_ context.Context, id uuid.UUID) (*memberView, error) {
	if f.memberErr != nil {
		return nil, f.memberErr
	}
	if f.closeIn != nil && f.afterConflict != nil {
		return f.afterConflict, nil
	}
	return f.members[id], nil
}
func (f *fakeStore) Close(_ context.Context, in closeInput) (closeResult, error) {
	f.closeIn = &in
	if f.closeErr != nil {
		return closeResult{}, f.closeErr
	}
	op := f.operation
	return closeResult{OperationID: &op, Revision: 7}, nil
}

type fixture struct {
	store          *fakeStore
	admin, member  uuid.UUID
	opened         bool
	stdout, stderr bytes.Buffer
}

func newFixture(subs ...subscriptionView) *fixture {
	f := &fixture{admin: uuid.New(), member: uuid.New()}
	if subs == nil {
		subs = []subscriptionView{}
	}
	f.store = &fakeStore{
		admins: map[uuid.UUID]bool{f.admin: true},
		members: map[uuid.UUID]*memberView{f.member: {
			ID: f.member, Status: "active", ResourceVersion: 4, CreatedAt: testNow, AuthorizedDevices: 2,
			Entitlement:   &entitlementView{State: "active", Revision: 6, ComputedAt: testNow},
			Subscriptions: subs,
		}},
		operation: uuid.New(),
	}
	return f
}

func (f *fixture) run(args ...string) error {
	f.stdout.Reset()
	f.stderr.Reset()
	open := func(_ context.Context, configFile string) (store, func(), error) {
		if configFile != "/etc/fvpn/control.json" {
			return nil, nil, errors.New("unexpected configuration file " + configFile)
		}
		f.opened = true
		return f.store, func() {}, nil
	}
	return run(context.Background(), append([]string{"-config", "/etc/fvpn/control.json"}, args...), &f.stdout, &f.stderr, open)
}

func (f *fixture) closeArgs(extra ...string) []string {
	args := []string{"close", "-member", f.member.String(), "-actor", f.admin.String(), "-version", "4", "-reason", "Member asked to close the account"}
	return append(args, extra...)
}

func TestUsageErrorsOpenNothing(t *testing.T) {
	f := newFixture()
	m, a := f.member.String(), f.admin.String()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "a command is required"},
		{[]string{"delete"}, `unknown command "delete"`},
		{[]string{"admins", "extra"}, `unexpected argument "extra"`},
		{[]string{"show"}, "show: -member is required"},
		{[]string{"show", "-member", "nope"}, "show: -member must be a UUID"},
		{[]string{"show", "-member", uuid.Nil.String()}, "show: -member must be a UUID"},
		{[]string{"close", "-actor", a, "-version", "4", "-reason", "r"}, "close: -member is required"},
		{[]string{"close", "-member", m, "-version", "4", "-reason", "r"}, "close: -actor is required"},
		{[]string{"close", "-member", m, "-actor", a, "-reason", "r"}, "close: -version is required"},
		{[]string{"close", "-member", m, "-actor", a, "-version", "0", "-reason", "r"}, "close: -version must be"},
		{[]string{"close", "-member", m, "-actor", a, "-version", "4.0", "-reason", "r"}, "close: -version must be"},
		{[]string{"close", "-member", m, "-actor", a, "-version", "-1", "-reason", "r"}, "close: -version must be"},
		{[]string{"close", "-member", m, "-actor", a, "-version", "4"}, "close: -reason is required"},
		{[]string{"close", "-member", m, "-actor", a, "-version", "4", "-reason", "  "}, "close: -reason is required"},
		{[]string{"close", "-member", m, "-actor", a, "-version", "4", "-reason", strings.Repeat("x", 501)}, "longer than 500 characters"},
		{[]string{"close", "-member", m, "-actor", a, "-version", "4", "-reason", strings.Repeat("é", 501)}, "longer than 500 characters"},
		{[]string{"close", "-member", m, "-actor", a, "-version", "4", "-reason", "r", "now"}, `unexpected argument "now"`},
	} {
		err := f.run(tc.args...)
		var u usageError
		if !errors.As(err, &u) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want a usage error containing %q", tc.args, err, tc.want)
		}
	}
	if f.opened {
		t.Fatal("a usage error opened the database")
	}
	if err := run(context.Background(), []string{"show"}, &f.stdout, &f.stderr, nil); err == nil || !strings.Contains(err.Error(), "-config is required") {
		t.Fatalf("missing -config: %v", err)
	}
}

func TestAdminsAndShow(t *testing.T) {
	f := newFixture(subscriptionView{ID: uuid.New(), Provider: "stripe", ProviderStatus: "canceled", Primary: true})
	if err := f.run("admins"); err != nil {
		t.Fatal(err)
	}
	var admins struct{ Admins []adminIdentity }
	if err := json.Unmarshal(f.stdout.Bytes(), &admins); err != nil || len(admins.Admins) != 1 || admins.Admins[0].ID != f.admin {
		t.Fatalf("admins: %s %v", f.stdout.String(), err)
	}
	if err := f.run("show", "-member", f.member.String()); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(f.stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["member_id"] != f.member.String() || got["status"] != "active" || got["resource_version"] != "4" || got["authorized_devices"] != float64(2) {
		t.Fatalf("show: %s", f.stdout.String())
	}
	if e := got["entitlement"].(map[string]any); e["state"] != "active" || e["revision"] != "6" {
		t.Fatalf("show entitlement: %s", f.stdout.String())
	}
	if s := got["subscriptions"].([]any); len(s) != 1 || s[0].(map[string]any)["provider_status"] != "canceled" {
		t.Fatalf("show subscriptions: %s", f.stdout.String())
	}
	for _, field := range []string{"email", "display_name", "notes"} {
		if _, ok := got[field]; ok {
			t.Errorf("show prints %s", field)
		}
	}
	other := uuid.New()
	if err := f.run("show", "-member", other.String()); err == nil || err.Error() != "member "+other.String()+" not found" {
		t.Fatalf("unknown member: %v", err)
	}
}

func TestCloseRefusesBeforeChangingAnything(t *testing.T) {
	stranger := uuid.New()
	f := newFixture()
	if err := f.run("close", "-member", f.member.String(), "-actor", stranger.String(), "-version", "4", "-reason", "r"); err == nil ||
		!strings.Contains(err.Error(), "actor "+stranger.String()+" is not an administrator identity") {
		t.Fatalf("non-administrator: %v", err)
	}
	other := uuid.New()
	if err := f.run("close", "-member", other.String(), "-actor", f.admin.String(), "-version", "4", "-reason", "r"); err == nil ||
		err.Error() != "member "+other.String()+" not found" {
		t.Fatalf("unknown member: %v", err)
	}
	args := f.closeArgs()
	args[6] = "3"
	if err := f.run(args...); err == nil || !strings.Contains(err.Error(), "is at resource_version 4, not 3") || !strings.Contains(err.Error(), "-version 4") {
		t.Fatalf("stale version: %v", err)
	}
	if f.store.closeIn != nil {
		t.Fatal("Close ran after a refusal")
	}
}

func TestCloseRefusesWhileTheProviderCanCharge(t *testing.T) {
	for _, status := range []string{"active", "trialing", "past_due", "unpaid", "paused", "incomplete"} {
		live := uuid.New()
		f := newFixture(
			subscriptionView{ID: uuid.New(), Provider: "stripe", ProviderStatus: "canceled"},
			subscriptionView{ID: live, Provider: "stripe", ProviderStatus: status, Primary: true, Active: true, CancelAtPeriodEnd: true},
		)
		err := f.run(f.closeArgs()...)
		if err == nil || !strings.Contains(err.Error(), live.String()+" (stripe status "+status+")") || !strings.Contains(err.Error(), "cancel it in the provider's dashboard") {
			t.Fatalf("%s: %v", status, err)
		}
		if f.store.closeIn != nil || f.stdout.Len() != 0 {
			t.Fatalf("%s: Close ran or printed a result", status)
		}
	}
}

func TestCloseClosesAndReports(t *testing.T) {
	f := newFixture(
		subscriptionView{ID: uuid.New(), Provider: "stripe", ProviderStatus: "canceled"},
		subscriptionView{ID: uuid.New(), Provider: "stripe", ProviderStatus: "incomplete_expired"},
	)
	if err := f.run(f.closeArgs()...); err != nil {
		t.Fatal(err)
	}
	want := closeInput{Member: f.member, Actor: f.admin, Version: 4, Reason: "Member asked to close the account"}
	if f.store.closeIn == nil || *f.store.closeIn != want {
		t.Fatalf("Close input %+v, want %+v", f.store.closeIn, want)
	}
	var got map[string]any
	if err := json.Unmarshal(f.stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["member_id"] != f.member.String() || got["status"] != "closed" || got["operation_id"] != f.store.operation.String() ||
		got["entitlement_revision"] != "7" || got["replayed"] != false {
		t.Fatalf("close output: %s", f.stdout.String())
	}
	if !strings.Contains(f.stderr.String(), "member "+f.member.String()+" is closed; the worker withdraws its devices from NetBird") {
		t.Fatalf("close note: %s", f.stderr.String())
	}
}

// TestCloseCountsReasonCharacters checks the reason limit the way
// members.Service.Close counts it: in characters, not bytes.
func TestCloseCountsReasonCharacters(t *testing.T) {
	f := newFixture(subscriptionView{ID: uuid.New(), Provider: "stripe", ProviderStatus: "canceled"})
	reason := strings.Repeat("é", 500)
	if err := f.run("close", "-member", f.member.String(), "-actor", f.admin.String(), "-version", "4", "-reason", reason); err != nil {
		t.Fatal(err)
	}
	if f.store.closeIn == nil || f.store.closeIn.Reason != reason {
		t.Fatalf("Close input %+v", f.store.closeIn)
	}
}

func TestCloseOfAClosedMemberChangesNothing(t *testing.T) {
	f := newFixture(subscriptionView{ID: uuid.New(), Provider: "stripe", ProviderStatus: "active"})
	closed := testNow.Add(-time.Hour)
	m := f.store.members[f.member]
	m.Status, m.ClosedAt, m.ResourceVersion = "closed", &closed, 9
	if err := f.run(f.closeArgs()...); err != nil {
		t.Fatal(err)
	}
	if f.store.closeIn != nil {
		t.Fatal("Close ran for a closed member")
	}
	var got map[string]any
	if err := json.Unmarshal(f.stdout.Bytes(), &got); err != nil || got["status"] != "closed" || got["closed_at"] != closed.Format(time.RFC3339) {
		t.Fatalf("closed output: %s %v", f.stdout.String(), err)
	}
	if !strings.Contains(f.stderr.String(), "was already closed; nothing changed") {
		t.Fatalf("closed note: %s", f.stderr.String())
	}
}

func TestCloseReportsAConcurrentChange(t *testing.T) {
	f := newFixture()
	f.store.closeErr = db.ErrVersionConflict
	changed := *f.store.members[f.member]
	changed.ResourceVersion = decstr.U64(5)
	f.store.afterConflict = &changed
	err := f.run(f.closeArgs()...)
	if err == nil || !strings.Contains(err.Error(), "is at resource_version 5, not 4") {
		t.Fatalf("concurrent change: %v", err)
	}
	if f.stdout.Len() != 0 {
		t.Fatalf("printed a result: %s", f.stdout.String())
	}
	f = newFixture()
	f.store.closeErr = errors.New("connection reset")
	if err := f.run(f.closeArgs()...); err == nil || err.Error() != "connection reset" {
		t.Fatalf("other error: %v", err)
	}
}

// TestHelpAsksForTheUsage proves -h, before or after the command, asks for the
// usage without opening the database or writing anything; main prints the
// usage on stderr and exits 0.
func TestHelpAsksForTheUsage(t *testing.T) {
	f := newFixture()
	for _, args := range [][]string{{"-h"}, {"-help"}, {"admins", "-h"}, {"show", "-h"}, {"close", "-member", f.member.String(), "-help"}} {
		if err := f.run(args...); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("%q: got %v, want flag.ErrHelp", args, err)
		}
		if f.opened || f.stdout.Len() != 0 || f.stderr.Len() != 0 {
			t.Fatalf("%q: opened %v, stdout %q, stderr %q", args, f.opened, f.stdout.String(), f.stderr.String())
		}
	}
	if err := run(context.Background(), []string{"-h"}, &f.stdout, &f.stderr, nil); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("-h without -config: %v", err)
	}
}
