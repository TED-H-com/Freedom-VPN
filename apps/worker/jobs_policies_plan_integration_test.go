//go:build integration

package worker

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/desiredstate"
	policyStore "github.com/TED-H-com/Freedom-VPN/internal/policies"
	"github.com/TED-H-com/Freedom-VPN/internal/policies/policiestest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

// TestPlanActivationLeavesExitStateUnchanged pins why a plan activation needs
// no desired-state compile. An entitlement keeps the plan revision it was
// computed from, so activating a newer plan revision changes no serving
// member's plan rate or exit groups: the stored envelope stays current, and a
// fresh compile signs the same member rate. A member reaches the new revision
// only when its entitlement is recomputed, which emits
// member.entitlement_changed and recompiles the exits that carry it.
func TestPlanActivationLeavesExitStateUnchanged(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	groupID := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO member_groups (id, code, name) VALUES ($1, $2, $2)`, groupID, "plan-"+uuid.NewString()[:8]); err != nil {
		t.Fatalf("insert group: %v", err)
	}
	exit, _ := seedFairUseExit(t, ctx, pool, groupID, api.PublicationIntentPublished)

	adminID := uuid.New()
	store := policyStore.NewStore(pool)
	create := func(typ api.PolicyType, code string, payload any) *policyStore.RevisionRecord {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		rev, err := store.CreateRevision(ctx, policyStore.CreateRevisionInput{
			Type:          typ,
			Code:          &code,
			SchemaVersion: 1,
			Payload:       raw,
			Reason:        "TEST ONLY " + string(typ),
			ActorID:       adminID,
		})
		if err != nil {
			t.Fatalf("CreateRevision %s: %v", typ, err)
		}
		return rev
	}
	activate := func(rev *policyStore.RevisionRecord, expected string) {
		t.Helper()
		if _, err := store.ActivateRevision(ctx, policyStore.ActivateRevisionInput{
			DefinitionID:    rev.DefinitionID,
			RevisionID:      rev.RevisionID,
			ExpectedVersion: expected,
			Reason:          "TEST ONLY activate",
			ActorID:         adminID,
		}); err != nil {
			t.Fatalf("ActivateRevision %s: %v", rev.RevisionID, err)
		}
	}

	fairUse := create(api.PolicyTypeFairUse, "fup-"+uuid.NewString()[:8], testEnforceFairUsePayload())
	// A plan names a DNS profile revision. The profile is created, not
	// activated, so the exit compiles without a published resolver document.
	rules := create(api.PolicyTypeDomainRuleSet, "rules-"+uuid.NewString()[:8], api.DomainRuleSetPayload{Rules: []api.DomainRule{{
		RuleId:            openapi_types.UUID(uuid.New()),
		ProfileId:         presence.NewNullNullable[string](),
		Domain:            "tracker.example.com",
		IncludeSubdomains: true,
		Action:            api.DomainRuleActionBlock,
		Reason:            "admin_rule",
		Revision:          decstr.U64(1),
	}}})
	en := "Standard protection"
	profile := create(api.PolicyTypeDnsProfile, "dns-"+uuid.NewString()[:8], api.DnsProfilePayload{
		ProfileCode:              "standard",
		DisplayName:              api.LocalizedText{ZhTW: "標準防護", En: &en},
		DomainRuleSetRevisionIds: []openapi_types.UUID{openapi_types.UUID(rules.RevisionID)},
		ThreatFeedRevisionIds:    []openapi_types.UUID{},
		BlockResponse:            api.DnsProfilePayloadBlockResponseNxdomain,
		BlockedTtlSeconds:        60,
	})
	// TEST ONLY rates and price: the first plan revision caps above the
	// fair-use tier, the second below it, so the signed rate shows which
	// revision a compile used.
	plan := func(down, up int64) api.PlanPayload {
		standard := "Standard"
		return api.PlanPayload{
			DisplayName:  api.LocalizedText{ZhTW: "標準方案", En: &standard},
			DeviceLimit:  3,
			ExitGroupIds: []openapi_types.UUID{openapi_types.UUID(groupID)},
			Price: api.PlanPrice{
				AmountMinor:      30000,
				Currency:         "TWD",
				BillingInterval:  api.PlanPriceBillingIntervalMonth,
				Provider:         "test-provider",
				ProviderPriceRef: "price_TEST_ONLY_standard",
			},
			RateLimit:            presence.NewNullableWithValue(api.RatePair{DownBps: down, UpBps: up}),
			FairUseRevisionId:    openapi_types.UUID(fairUse.RevisionID),
			DnsProfileRevisionId: openapi_types.UUID(profile.RevisionID),
		}
	}
	planCode := "standard-" + uuid.NewString()[:8]
	first := create(api.PolicyTypePlan, planCode, plan(200_000_000, 100_000_000))
	activate(first, "1")

	memberID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO members (id, email, display_name, status)
		VALUES ($1, $2, 'Plan Member', 'active')`, memberID, memberID.String()+"@example.com"); err != nil {
		t.Fatalf("insert member: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO entitlements (
			member_id, revision, state, plan_revision_id, device_limit,
			valid_from, effective_service_end, admin_suspended, computed_at, projection
		) VALUES (
			$1, 1, 'active', $2, 3,
			$3, $4, false, $3, jsonb_build_object('exit_group_ids', to_jsonb(ARRAY[$5::text]))
		)`, memberID, first.RevisionID, now.Add(-24*time.Hour), now.Add(10*24*time.Hour), groupID.String()); err != nil {
		t.Fatalf("insert entitlement: %v", err)
	}

	compiler := desiredstate.NewCompiler(pool, testFairUseDesiredStateSigner(t))
	services, err := NewPoliciesServices(pool, policiestest.New(t).Policies, compiler)
	if err != nil {
		t.Fatal(err)
	}
	jobCtx := WithPolicies(ctx, services)
	// The fair-use activation sweeps the member and compiles the exit once.
	activate(fairUse, "1")
	if _, err := policyJob(jobCtx, loadLatestOutbox(t, ctx, pool, "policy.activated")); err != nil {
		t.Fatalf("fair_use policy.activated: %v", err)
	}
	assertDesiredGens(t, ctx, pool, map[uuid.UUID]int64{exit: 1})
	// min(plan 200/100 Mbit/s, tier 0 100/50 Mbit/s).
	assertMemberRate(t, ctx, pool, exit, memberID, 1, 0, 100_000_000, 50_000_000)
	var before []byte
	if err := pool.QueryRow(ctx, `SELECT envelope FROM desired_state_envelopes WHERE node_id = $1`, exit).Scan(&before); err != nil {
		t.Fatal(err)
	}

	second := create(api.PolicyTypePlan, planCode, plan(20_000_000, 10_000_000))
	activate(second, "2")
	activated := loadLatestOutbox(t, ctx, pool, "policy.activated")
	var body struct {
		Type       string `json:"type"`
		RevisionID string `json:"revision_id"`
	}
	if err := json.Unmarshal(activated.Payload, &body); err != nil || body.Type != string(api.PolicyTypePlan) || body.RevisionID != second.RevisionID.String() {
		t.Fatalf("latest policy.activated = %s, want the second plan revision", activated.Payload)
	}
	if _, err := policyJob(jobCtx, activated); err != nil {
		t.Fatalf("plan policy.activated: %v", err)
	}
	var active uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT active_revision_id FROM plans WHERE code = $1`, planCode).Scan(&active); err != nil || active != second.RevisionID {
		t.Fatalf("plans.active_revision_id = %s (%v), want %s", active, err, second.RevisionID)
	}

	// The activation compiled nothing and left the stored envelope as it was.
	var after []byte
	if err := pool.QueryRow(ctx, `SELECT envelope FROM desired_state_envelopes WHERE node_id = $1`, exit).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("plan activation rewrote the exit's stored envelope")
	}
	assertDesiredGens(t, ctx, pool, map[uuid.UUID]int64{exit: 1})

	// That envelope is still current: a fresh compile signs the same rate,
	// because the entitlement still names the first plan revision.
	if _, err := compiler.Compile(ctx, exit); err != nil {
		t.Fatalf("compile after plan activation: %v", err)
	}
	assertMemberRate(t, ctx, pool, exit, memberID, 1, 0, 100_000_000, 50_000_000)

	// Moving the entitlement to the second revision is what changes the rate.
	if _, err := pool.Exec(ctx, `UPDATE entitlements SET plan_revision_id = $2, revision = revision + 1 WHERE member_id = $1`, memberID, second.RevisionID); err != nil {
		t.Fatalf("repin entitlement: %v", err)
	}
	if _, err := compiler.Compile(ctx, exit); err != nil {
		t.Fatalf("compile after repin: %v", err)
	}
	assertMemberRate(t, ctx, pool, exit, memberID, 1, 0, 20_000_000, 10_000_000)
}
