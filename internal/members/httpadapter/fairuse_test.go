package httpadapter

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/google/uuid"
)

type fakeTiers struct {
	idx    *int
	err    error
	member uuid.UUID
	period string
}

func (f *fakeTiers) MemberTierIndex(_ context.Context, memberID uuid.UUID, periodID string) (*int, error) {
	f.member, f.period = memberID, periodID
	return f.idx, f.err
}

// TestFUP03_MemberSummaryReportsTheAppliedFairUseTier proves that the member
// summary behind the admin member list and member page (§18.1) reports the tier
// the fair-use policy applies for the summary's own month, reports none when no
// tier applies, and fails rather than report none when the tier cannot be read.
func TestFUP03_MemberSummaryReportsTheAppliedFairUseTier(t *testing.T) {
	ctx := context.Background()
	member := uuid.New()
	usage := func() api.MemberUsageSummary {
		return api.MemberUsageSummary{PeriodId: "2026-10", TotalBytes: 7, FairUseTierIndex: presence.NewNullNullable[int]()}
	}
	two := 2
	zero := 0

	for _, tc := range []struct {
		name string
		idx  *int
		want string
	}{
		{"tier 2", &two, "2"},
		{"tier 0", &zero, "0"},
		{"no tier", nil, "null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tiers := &fakeTiers{idx: tc.idx}
			got, err := withFairUseTier(ctx, &Services{FairUse: tiers}, member, usage())
			if err != nil {
				t.Fatal(err)
			}
			if tiers.member != member || tiers.period != "2026-10" {
				t.Fatalf("read the tier of %s for %q, want %s for 2026-10", tiers.member, tiers.period, member)
			}
			if s := tierString(got.FairUseTierIndex); s != tc.want {
				t.Fatalf("fair_use_tier_index = %s, want %s", s, tc.want)
			}
			if got.TotalBytes != 7 || got.PeriodId != "2026-10" {
				t.Fatalf("the rest of the usage summary changed: %+v", got)
			}
		})
	}

	t.Run("no reader", func(t *testing.T) {
		got, err := withFairUseTier(ctx, &Services{}, member, usage())
		if err != nil || tierString(got.FairUseTierIndex) != "null" {
			t.Fatalf("got %s, %v; want null, nil", tierString(got.FairUseTierIndex), err)
		}
	})

	t.Run("read fails", func(t *testing.T) {
		failure := errors.New("TEST ONLY fair-use state unavailable")
		_, err := withFairUseTier(ctx, &Services{FairUse: &fakeTiers{idx: &two, err: failure}}, member, usage())
		if !errors.Is(err, failure) {
			t.Fatalf("err = %v, want the read failure", err)
		}
	})
}

func tierString(n presence.Nullable[int]) string {
	if n.IsNull() {
		return "null"
	}
	v, err := n.Get()
	if err != nil {
		return "unset"
	}
	return strconv.Itoa(v)
}
