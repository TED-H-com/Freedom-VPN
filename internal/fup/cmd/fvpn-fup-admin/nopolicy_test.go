package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/fup"
)

const (
	noPolicyWords = "no fair-use policy is active, so there are no tiers to place the member in"
	activateWords = "activate a fair-use policy on the admin portal's Plans & Fair Use page, then "
)

// noActivePolicy is the error the engine's Compute returns while no fair_use
// policy revision is active.
func noActivePolicy() error {
	return fmt.Errorf("fup: read member fair_use policy: %w", fup.ErrNoActiveFairUsePolicy)
}

// Test17_1_FupAdminSaysNoFairUsePolicyIsActive runs set, revoke and
// recompute while no fair_use policy revision is active, and checks what
// finish prints: that no policy is active in words, in place of the engine's
// text, and that the policy must be activated before recompute can apply the
// change. Set and revoke say that the change is recorded; recompute says that
// nothing was changed. The error each command returns still matches the
// engine's ErrNoActiveFairUsePolicy.
func Test17_1_FupAdminSaysNoFairUsePolicyIsActive(t *testing.T) {
	ov := uuid.New()
	// setWant is what set prints, naming the override it printed on stdout.
	setWant := func(h *harness) string {
		var out struct {
			Override struct {
				ID uuid.UUID `json:"id"`
			} `json:"override"`
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil || out.Override.ID == uuid.Nil {
			t.Fatalf("stdout %q does not print the recorded override: %v", h.stdout.String(), err)
		}
		return "override " + out.Override.ID.String() + " is recorded, but recomputing the member's fair-use state failed: " +
			noPolicyWords + "; " + activateWords + "run recompute for this member to apply it"
	}
	for _, tc := range []struct {
		name string
		args func(h *harness) []string
		fail func(s *fakeStore)
		want func(h *harness) string
	}{
		{
			name: "set",
			args: setArgs,
			fail: func(s *fakeStore) { s.evalErr = recomputeFailed(noActivePolicy()) },
			want: setWant,
		},
		{
			name: "set, wrapped once more",
			args: setArgs,
			fail: func(s *fakeStore) { s.evalErr = fmt.Errorf("TEST ONLY store: %w", recomputeFailed(noActivePolicy())) },
			want: setWant,
		},
		{
			name: "revoke",
			args: func(h *harness) []string {
				return []string{"revoke", "-member", h.member.String(), "-override", ov.String(), "-actor", h.admin.String(), "-reason", "done"}
			},
			fail: func(s *fakeStore) { s.revokeErr = recomputeFailed(noActivePolicy()) },
			want: func(*harness) string {
				return "override " + ov.String() + " is revoked, but recomputing the member's fair-use state failed: " +
					noPolicyWords + "; " + activateWords + "run recompute for this member to apply the revocation"
			},
		},
		{
			name: "recompute",
			args: func(h *harness) []string {
				return []string{"recompute", "-member", h.member.String(), "-actor", h.admin.String()}
			},
			fail: func(s *fakeStore) { s.recomputeErr = noActivePolicy() },
			want: func(*harness) string {
				return noPolicyWords + "; nothing was changed; " + activateWords + "run recompute again"
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness()
			tc.fail(h.store)
			err := h.run(tc.args(h)...)
			if !errors.Is(err, fup.ErrNoActiveFairUsePolicy) {
				t.Fatalf("err %v does not match ErrNoActiveFairUsePolicy", err)
			}
			var stderr bytes.Buffer
			if code := finish(&stderr, err); code != 1 {
				t.Fatalf("exit %d; want 1; stderr %q", code, stderr.String())
			}
			if want := "fvpn-fup-admin: " + tc.want(h) + "\n"; stderr.String() != want {
				t.Fatalf("stderr\n%q\nwant\n%q", stderr.String(), want)
			}
			for _, raw := range []string{"fup:", "fair_use", "no rows"} {
				if strings.Contains(stderr.String(), raw) {
					t.Fatalf("stderr %q repeats the engine's text %q", stderr.String(), raw)
				}
			}
		})
	}
}

// Test17_1_FupAdminKeepsOtherRecomputeFailuresAsTheyAre checks that a
// recompute failure other than a missing fair_use policy gets no step to
// activate a policy.
func Test17_1_FupAdminKeepsOtherRecomputeFailuresAsTheyAre(t *testing.T) {
	h := newHarness()
	h.store.evalErr = recomputeFailed(errors.New("fup: read usage snapshot: TEST ONLY"))
	err := h.run(setArgs(h)...)
	if err == nil || errors.Is(err, fup.ErrNoActiveFairUsePolicy) ||
		!strings.HasSuffix(err.Error(), "failed: fup: read usage snapshot: TEST ONLY; run recompute for this member to apply it") {
		t.Fatalf("set err = %v", err)
	}
	h = newHarness()
	h.store.recomputeErr = errors.New("fup: read usage snapshot: TEST ONLY")
	err = h.run("recompute", "-member", h.member.String(), "-actor", h.admin.String())
	if err == nil || strings.Contains(err.Error(), "Plans & Fair Use") || !strings.HasPrefix(err.Error(), "fup: read usage snapshot: TEST ONLY") {
		t.Fatalf("recompute err = %v", err)
	}
}
