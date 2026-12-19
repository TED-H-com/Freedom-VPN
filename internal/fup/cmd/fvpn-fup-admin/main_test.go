package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

var testNow = time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)

type fakeStore struct {
	admins    map[uuid.UUID]bool
	members   map[uuid.UUID]bool
	overrides []fup.MemberOverride
	setIn     *fup.SetOverrideInput
	revokeIn  *fup.RevokeOverrideInput
	setErr    error
	evalErr   error
	revokeErr error
	// revokeInForce is the override the recompute after a revoke finds in force.
	revokeInForce *uuid.UUID
	recomputeIn   []uuid.UUID
	recomputeErr  error
	mode          api.FairUsePayloadMode
	// adminsErr, isAdminErr, memberErr and overridesErr are what the reads
	// return in place of an answer.
	adminsErr, isAdminErr, memberErr, overridesErr error
}

// recomputeFailed is the error the engine returns when the recompute after a
// committed change fails.
func recomputeFailed(cause error) error { return fmt.Errorf("%w: %w", fup.ErrRecomputeFailed, cause) }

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
func (f *fakeStore) MemberExists(_ context.Context, id uuid.UUID) (bool, error) {
	return f.members[id], f.memberErr
}
func (f *fakeStore) Overrides(context.Context, uuid.UUID) ([]fup.MemberOverride, error) {
	if f.overridesErr != nil {
		return nil, f.overridesErr
	}
	return f.overrides, nil
}
func (f *fakeStore) Set(_ context.Context, in fup.SetOverrideInput) (*fup.MemberOverride, *fup.EvaluationResult, error) {
	f.setIn = &in
	if f.setErr != nil {
		return nil, nil, f.setErr
	}
	ov := &fup.MemberOverride{ID: uuid.New(), MemberID: in.MemberID, DownBps: in.DownBps, UpBps: in.UpBps, Priority: in.Priority,
		ValidFrom: in.ValidFrom, ValidUntil: in.ValidUntil, Reason: in.Reason, ActorID: in.ActorID, CreatedAt: in.Now}
	if f.evalErr != nil {
		return ov, nil, f.evalErr
	}
	return ov, &fup.EvaluationResult{MemberID: in.MemberID, Mode: f.mode, EnforcedState: fup.EnforcedStateOverride, OverrideID: &ov.ID}, nil
}
func (f *fakeStore) Revoke(_ context.Context, in fup.RevokeOverrideInput) (*fup.EvaluationResult, error) {
	f.revokeIn = &in
	if f.revokeErr != nil {
		return nil, f.revokeErr
	}
	return &fup.EvaluationResult{MemberID: in.MemberID, Mode: f.mode, EnforcedState: fup.EnforcedStateNormal, OverrideID: f.revokeInForce}, nil
}
func (f *fakeStore) Recompute(_ context.Context, member, actor uuid.UUID, now time.Time) (*fup.EvaluationResult, error) {
	f.recomputeIn = []uuid.UUID{member, actor}
	if f.recomputeErr != nil {
		return nil, f.recomputeErr
	}
	return &fup.EvaluationResult{MemberID: member, Mode: f.mode, EnforcedState: fup.EnforcedStateNormal, ComputedAt: now}, nil
}

type harness struct {
	store          *fakeStore
	admin, member  uuid.UUID
	stdout, stderr bytes.Buffer
	opened         bool
}

func newHarness() *harness {
	admin, member := uuid.New(), uuid.New()
	return &harness{
		admin: admin, member: member,
		store: &fakeStore{admins: map[uuid.UUID]bool{admin: true}, members: map[uuid.UUID]bool{member: true}, mode: api.FairUsePayloadModeEnforce},
	}
}

func (h *harness) run(args ...string) error {
	h.stdout.Reset()
	h.stderr.Reset()
	open := func(context.Context, string) (store, func(), error) {
		h.opened = true
		return h.store, func() {}, nil
	}
	return run(context.Background(), append([]string{"-config", "/etc/fvpn/control.json"}, args...), &h.stdout, &h.stderr, open,
		func() time.Time { return testNow })
}

func TestRunUsageErrors(t *testing.T) {
	h := newHarness()
	m, a := h.member.String(), h.admin.String()
	set := func(extra ...string) []string {
		return append([]string{"set", "-member", m, "-actor", a, "-down-bps", "50000000", "-up-bps", "20000000", "-priority", "1", "-reason", "support case"}, extra...)
	}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no config", nil, "-config is required"},
		{"no command", []string{}, "a command is required"},
		{"unknown command", []string{"grant"}, `unknown command "grant"`},
		{"admins argument", []string{"admins", "extra"}, `unexpected argument "extra"`},
		{"list without member", []string{"list"}, "list: -member is required"},
		{"list bad member", []string{"list", "-member", "nope"}, "list: -member must be a UUID"},
		{"set without duration", set(), "give exactly one of -for and -until"},
		{"set with both ends", set("-for", "1h", "-until", "2027-01-16T00:00:00Z"), "give exactly one of -for and -until"},
		{"set negative duration", set("-for", "-1h"), "-for must be positive"},
		{"set bad until", set("-until", "tomorrow"), "-until must be an RFC 3339 time"},
		{"set without rate", []string{"set", "-member", m, "-actor", a, "-up-bps", "1", "-for", "1h", "-reason", "x"}, "-down-bps is required"},
		{"set negative rate", set("-for", "1h", "-down-bps", "-5"), "-down-bps must be a whole number"},
		{"set zero rate", set("-for", "1h", "-up-bps", "0"), "-up-bps must be a whole number of bits per second from 1"},
		{"set without priority", []string{"set", "-member", m, "-actor", a, "-down-bps", "1", "-up-bps", "1", "-for", "1h", "-reason", "x"}, "-priority is required"},
		{"set priority not a number", set("-for", "1h", "-priority", "high"), "-priority must be from 0 to 7"},
		{"set rate above the contract", set("-for", "1h", "-up-bps", "9007199254740992"), "-up-bps must be a whole number"},
		{"set priority", set("-for", "1h", "-priority", "8"), "-priority must be from 0 to 7"},
		{"set blank reason", []string{"set", "-member", m, "-actor", a, "-down-bps", "1", "-up-bps", "1", "-priority", "0", "-for", "1h", "-reason", "  "}, "-reason is required"},
		{"set long reason", set("-for", "1h", "-reason", strings.Repeat("r", 501)), "-reason is longer than 500 bytes"},
		{"set nil actor", []string{"set", "-member", m, "-actor", uuid.Nil.String()}, "-actor must be a UUID"},
		{"revoke without override", []string{"revoke", "-member", m, "-actor", a, "-reason", "done"}, "revoke: -override is required"},
		{"recompute without actor", []string{"recompute", "-member", m}, "recompute: -actor is required"},
		{"recompute argument", []string{"recompute", "-member", m, "-actor", a, "now"}, `unexpected argument "now"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h.opened = false
			var err error
			if tc.args == nil {
				err = run(context.Background(), nil, &h.stdout, &h.stderr, nil, time.Now)
			} else {
				err = h.run(tc.args...)
			}
			var u usageError
			if !errors.As(err, &u) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want a usage error containing %q", err, tc.want)
			}
			if h.opened {
				t.Fatal("a usage error opened the database")
			}
		})
	}
}

func TestRunSet(t *testing.T) {
	h := newHarness()
	err := h.run("set", "-member", h.member.String(), "-actor", h.admin.String(), "-down-bps", "50000000", "-up-bps", "20000000",
		"-priority", "1", "-for", "72h", "-reason", "support case 1234")
	if err != nil {
		t.Fatal(err)
	}
	in := h.store.setIn
	if in == nil || in.MemberID != h.member || in.ActorID != h.admin || in.DownBps != 50000000 || in.UpBps != 20000000 || in.Priority != 1 ||
		!in.Now.Equal(testNow) || !in.ValidFrom.Equal(testNow) || !in.ValidUntil.Equal(testNow.Add(72*time.Hour)) || in.Reason != "support case 1234" {
		t.Fatalf("set input = %+v", in)
	}
	var out struct {
		Override struct {
			ID    uuid.UUID `json:"id"`
			State string    `json:"state"`
		} `json:"override"`
		Evaluation fup.EvaluationResult `json:"evaluation"`
	}
	if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", h.stdout.String(), err)
	}
	if out.Override.State != stateActive || out.Evaluation.EnforcedState != fup.EnforcedStateOverride || *out.Evaluation.OverrideID != out.Override.ID {
		t.Fatalf("output = %s", h.stdout.String())
	}
	if h.stderr.Len() != 0 {
		t.Fatalf("stderr = %q in enforce mode", h.stderr.String())
	}

	// -until is taken as given; shadow mode says the override does not shape.
	h.store.mode = api.FairUsePayloadModeShadow
	if err := h.run("set", "-member", h.member.String(), "-actor", h.admin.String(), "-down-bps", "1000000", "-up-bps", "1000000",
		"-priority", "0", "-until", "2027-01-16T05:00:00+02:00", "-reason", "trial"); err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2027, 1, 16, 3, 0, 0, 0, time.UTC); !h.store.setIn.ValidUntil.Equal(want) || h.store.setIn.ValidUntil.Location() != time.UTC {
		t.Fatalf("valid_until = %v, want %v in UTC", h.store.setIn.ValidUntil, want)
	}
	if !strings.Contains(h.stderr.String(), "fair-use mode is shadow") {
		t.Fatalf("stderr = %q, want the shadow note", h.stderr.String())
	}
}

func TestRunSetRefusals(t *testing.T) {
	h := newHarness()
	base := func(actor, member string, extra ...string) []string {
		return append([]string{"set", "-member", member, "-actor", actor, "-down-bps", "1", "-up-bps", "1", "-priority", "2", "-reason", "case"}, extra...)
	}
	stranger := uuid.NewString()
	if err := h.run(base(stranger, h.member.String(), "-for", "1h")...); err == nil || !strings.Contains(err.Error(), "is not an administrator identity") {
		t.Fatalf("unknown actor err = %v", err)
	}
	if err := h.run(base(h.admin.String(), stranger, "-for", "1h")...); err == nil || !strings.Contains(err.Error(), "member "+stranger+" not found") {
		t.Fatalf("unknown member err = %v", err)
	}
	if err := h.run(base(h.admin.String(), h.member.String(), "-until", "2027-01-15T02:59:59Z")...); err == nil || !strings.Contains(err.Error(), "must end in the future") {
		t.Fatalf("past end err = %v", err)
	}
	if h.store.setIn != nil {
		t.Fatalf("a refused set reached the store: %+v", h.store.setIn)
	}

	h.store.setErr = fup.ErrInvalidOverride
	if err := h.run(base(h.admin.String(), h.member.String(), "-for", "1h")...); !errors.Is(err, fup.ErrInvalidOverride) || h.stdout.Len() != 0 {
		t.Fatalf("store refusal err = %v, stdout = %q", err, h.stdout.String())
	}

	// The override is stored but the recompute fails: print it, then fail and
	// point at recompute, naming the recompute's own error once.
	h.store.setErr, h.store.evalErr = nil, recomputeFailed(errors.New("read usage snapshot: connection reset"))
	err := h.run(base(h.admin.String(), h.member.String(), "-for", "1h")...)
	if err == nil || !strings.Contains(err.Error(), "is recorded, but recomputing the member's fair-use state failed: read usage snapshot: connection reset; run recompute") ||
		strings.Count(err.Error(), "recomputing") != 1 {
		t.Fatalf("recompute failure err = %v", err)
	}
	if !strings.Contains(h.stdout.String(), `"override"`) || strings.Contains(h.stdout.String(), `"evaluation"`) {
		t.Fatalf("stdout = %s", h.stdout.String())
	}
}

func TestRunRevoke(t *testing.T) {
	h := newHarness()
	ov := uuid.New()
	args := []string{"revoke", "-member", h.member.String(), "-override", ov.String(), "-actor", h.admin.String(), "-reason", "case closed"}
	if err := h.run(args...); err != nil {
		t.Fatal(err)
	}
	if in := h.store.revokeIn; in == nil || in.OverrideID != ov || in.MemberID != h.member || in.ActorID != h.admin || !in.Now.Equal(testNow) || in.Reason != "case closed" {
		t.Fatalf("revoke input = %+v", h.store.revokeIn)
	}
	if !strings.Contains(h.stdout.String(), `"override_id": "`+ov.String()+`"`) {
		t.Fatalf("stdout = %s", h.stdout.String())
	}
	if h.stderr.Len() != 0 {
		t.Fatalf("stderr = %q with no other override in force", h.stderr.String())
	}

	// An older override comes back into force: say so.
	older := uuid.New()
	h.store.revokeInForce = &older
	if err := h.run(args...); err != nil || !strings.Contains(h.stderr.String(), "override "+older.String()+" is in force") {
		t.Fatalf("err = %v, stderr = %q", err, h.stderr.String())
	}

	h.store.revokeErr = fup.ErrMemberStateNotFound
	if err := h.run(args...); err == nil || !strings.Contains(err.Error(), "has no unrevoked override "+ov.String()) {
		t.Fatalf("not found err = %v", err)
	}

	// The revocation is stored but the recompute fails, here with the engine's
	// state-not-found error: report the revocation, not a missing override.
	h.store.revokeErr = recomputeFailed(fup.ErrMemberStateNotFound)
	err := h.run(args...)
	if err == nil || !strings.Contains(err.Error(), "override "+ov.String()+" is revoked, but recomputing") || !strings.Contains(err.Error(), "run recompute") {
		t.Fatalf("recompute failure err = %v", err)
	}
	if !strings.Contains(h.stdout.String(), `"revoked_at"`) || strings.Contains(h.stdout.String(), `"evaluation"`) {
		t.Fatalf("stdout = %s", h.stdout.String())
	}
}

func TestRunSetNamesTheOverrideItSupersedes(t *testing.T) {
	h := newHarness()
	current := uuid.New()
	h.store.overrides = []fup.MemberOverride{
		{ID: current, ValidFrom: testNow.Add(-time.Hour), ValidUntil: testNow.Add(time.Hour)},
	}
	if err := h.run("set", "-member", h.member.String(), "-actor", h.admin.String(), "-down-bps", "1", "-up-bps", "1",
		"-priority", "1", "-for", "2h", "-reason", "case"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.stderr.String(), "supersedes override "+current.String()) {
		t.Fatalf("stderr = %q", h.stderr.String())
	}
}

func TestRunRecompute(t *testing.T) {
	h := newHarness()
	if err := h.run("recompute", "-member", h.member.String(), "-actor", h.admin.String()); err != nil {
		t.Fatal(err)
	}
	if got := h.store.recomputeIn; len(got) != 2 || got[0] != h.member || got[1] != h.admin || !strings.Contains(h.stdout.String(), `"evaluation"`) {
		t.Fatalf("recompute input = %v, stdout = %s", got, h.stdout.String())
	}
	if err := h.run("recompute", "-member", h.member.String(), "-actor", uuid.NewString()); err == nil || !strings.Contains(err.Error(), "not an administrator") {
		t.Fatalf("unknown actor err = %v", err)
	}
	h.store.recomputeErr = errors.New("no active fair_use policy")
	if err := h.run("recompute", "-member", h.member.String(), "-actor", h.admin.String()); err == nil || !strings.Contains(err.Error(), "no active fair_use policy") {
		t.Fatalf("recompute err = %v", err)
	}
}

func TestRunListStates(t *testing.T) {
	h := newHarness()
	revoked := testNow.Add(-time.Hour)
	h.store.overrides = []fup.MemberOverride{
		{ID: uuid.New(), ValidFrom: testNow.Add(time.Hour), ValidUntil: testNow.Add(2 * time.Hour)},
		{ID: uuid.New(), ValidFrom: testNow.Add(-time.Hour), ValidUntil: testNow.Add(time.Hour)},
		{ID: uuid.New(), ValidFrom: testNow.Add(-2 * time.Hour), ValidUntil: testNow},
		{ID: uuid.New(), ValidFrom: testNow.Add(-2 * time.Hour), ValidUntil: testNow.Add(time.Hour), RevokedAt: &revoked},
		{ID: uuid.New(), ValidFrom: testNow.Add(-3 * time.Hour), ValidUntil: testNow.Add(3 * time.Hour)},
	}
	if err := h.run("list", "-member", h.member.String()); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Overrides []overrideView `json:"overrides"`
	}
	if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range out.Overrides {
		got = append(got, v.State)
	}
	if strings.Join(got, ",") != "scheduled,active,expired,revoked,superseded" {
		t.Fatalf("states = %v", got)
	}
	if err := h.run("list", "-member", uuid.NewString()); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown member err = %v", err)
	}
	if err := h.run("admins"); err != nil || !strings.Contains(h.stdout.String(), h.admin.String()) || !strings.Contains(h.stdout.String(), `"client_scope": "admin"`) {
		t.Fatalf("admins err = %v, stdout = %s", err, h.stdout.String())
	}
}

// TestRunHelp proves -h, before or after the command, asks for the usage
// without opening the database or writing anything; main prints the usage on
// stderr and exits 0.
func TestRunHelp(t *testing.T) {
	h := newHarness()
	for _, args := range [][]string{{"-h"}, {"admins", "-h"}, {"list", "-help"}, {"set", "-member", h.member.String(), "-h"}, {"revoke", "-h"}, {"recompute", "-h"}} {
		h.opened = false
		if err := h.run(args...); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("%q: err = %v, want flag.ErrHelp", args, err)
		}
		if h.opened || h.stdout.Len() != 0 || h.stderr.Len() != 0 {
			t.Fatalf("%q: opened %v, stdout %q, stderr %q", args, h.opened, h.stdout.String(), h.stderr.String())
		}
	}
	if err := run(context.Background(), []string{"-h"}, &h.stdout, &h.stderr, nil, time.Now); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("-h without -config: %v", err)
	}
}
