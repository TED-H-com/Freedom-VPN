package fup

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

// tierIndexOfStatus is the tier index GetMemberStatus reports, nil when null.
func tierIndexOfStatus(t *testing.T, engine *Engine, memberID uuid.UUID, periodID string) *int {
	t.Helper()
	st, err := engine.GetMemberStatus(context.Background(), memberID, periodID)
	if err != nil {
		t.Fatalf("GetMemberStatus: %v", err)
	}
	if st.TierIndex.IsNull() {
		return nil
	}
	idx, err := st.TierIndex.Get()
	if err != nil {
		t.Fatalf("TierIndex.Get: %v", err)
	}
	return &idx
}

func sameTier(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func tierText(p *int) string {
	if p == nil {
		return "null"
	}
	return strconv.Itoa(*p)
}

func tierOf(i int) *int { return &i }

// The member summary's fair_use_tier_index (§18.1) is the tier the member
// status reports: null until the member is evaluated, null in shadow mode where
// no tier is applied, and the applied tier in enforce mode, 0 included.
func TestFUP03_MemberTierIndexIsTheTierTheMemberStatusReports(t *testing.T) {
	ctx := context.Background()
	periodID := "2026-10"
	now := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		name  string
		mode  api.FairUsePayloadMode
		bytes decstr.U64
		want  *int
	}{
		{name: "shadow_over_tier_1", mode: api.FairUsePayloadModeShadow, bytes: 200_000_000_000, want: nil},
		{name: "enforce_tier_0", mode: api.FairUsePayloadModeEnforce, bytes: 1_000_000_000, want: tierOf(0)},
		{name: "enforce_tier_1", mode: api.FairUsePayloadModeEnforce, bytes: 200_000_000_000, want: tierOf(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			memberID := uuid.New()
			usageR := newFakeUsageReader()
			usageR.set(UsageSnapshot{MemberID: memberID, PeriodID: periodID, TotalBytes: tc.bytes, AggregateAsOf: now})
			polR := &fakePolicyReader{policy: MemberPolicyContext{FairUseRevisionID: uuid.New(), FairUsePolicy: testFairUsePolicy(tc.mode)}}
			engine := NewEngine(nil, usageR, polR, nil)

			got, err := engine.MemberTierIndex(ctx, memberID, periodID)
			if err != nil || got != nil {
				t.Fatalf("before any evaluation: got %s, %v; want null, nil", tierText(got), err)
			}
			if _, err := engine.GetMemberStatus(ctx, memberID, periodID); !errors.Is(err, ErrMemberStateNotFound) {
				t.Fatalf("GetMemberStatus before any evaluation: %v, want ErrMemberStateNotFound", err)
			}

			if _, err := engine.Compute(ctx, ComputeInput{MemberID: memberID, PeriodID: periodID, Now: now}); err != nil {
				t.Fatalf("Compute: %v", err)
			}
			got, err = engine.MemberTierIndex(ctx, memberID, periodID)
			if err != nil {
				t.Fatalf("MemberTierIndex: %v", err)
			}
			if !sameTier(got, tc.want) {
				t.Fatalf("MemberTierIndex = %s, want %s", tierText(got), tierText(tc.want))
			}
			if status := tierIndexOfStatus(t, engine, memberID, periodID); !sameTier(got, status) {
				t.Fatalf("MemberTierIndex = %s, member status tier = %s", tierText(got), tierText(status))
			}
			other, err := engine.MemberTierIndex(ctx, memberID, "2026-09")
			if err != nil || other != nil {
				t.Fatalf("another month: got %s, %v; want null, nil", tierText(other), err)
			}
		})
	}
}

// An empty period is the current UTC month, as for GetMemberStatus.
func TestFUP03_MemberTierIndexEmptyPeriodIsTheCurrentUTCMonth(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	periodID := CurrentUTCMonthPeriodID(now)
	memberID := uuid.New()
	usageR := newFakeUsageReader()
	usageR.set(UsageSnapshot{MemberID: memberID, PeriodID: periodID, TotalBytes: 200_000_000_000, AggregateAsOf: now})
	polR := &fakePolicyReader{policy: MemberPolicyContext{FairUseRevisionID: uuid.New(), FairUsePolicy: testFairUsePolicy(api.FairUsePayloadModeEnforce)}}
	engine := NewEngine(nil, usageR, polR, nil)
	if _, err := engine.Compute(ctx, ComputeInput{MemberID: memberID, PeriodID: periodID, Now: now}); err != nil {
		t.Fatalf("Compute: %v", err)
	}
	got, err := engine.MemberTierIndex(ctx, memberID, "")
	if err != nil || got == nil || *got != 1 {
		t.Fatalf("MemberTierIndex(\"\") = %s, %v; want 1, nil", tierText(got), err)
	}
}
