//go:build integration

package fup

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/policies"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// Test17_1_ComputeSaysNoFairUsePolicyIsActive runs Compute against the
// migrated schema while no fair_use policy has an active revision: first with
// no fair_use policy at all, then with a revision that was created but not
// activated. Both return ErrNoActiveFairUsePolicy, never the driver's "no
// rows" text, and write no member state, audit event or outbox event. Once the
// revision is activated the same Compute succeeds. A policy read that fails
// for another reason, such as a closed pool, is not reported as a missing
// policy.
func Test17_1_ComputeSaysNoFairUsePolicyIsActive(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	engine := NewEngine(pool, nil, nil, nil)
	adminID, memberID := uuid.New(), uuid.New()
	now := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	periodID := "2026-10"
	pStart, pEnd, err := PeriodBoundsForUTCMonth(periodID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO members (id, email, display_name, status) VALUES ($1, 'member@example.com', 'TEST ONLY', 'active')`, memberID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO usage_rollups (member_id, period, granularity, projection_generation, metering_version,
			upload_bytes, download_bytes, last_observed_at, aggregate_as_of, period_start, period_end)
		VALUES ($1, $2, 'month', 1, 'forward_admission_v1', 50000000000, 100000000000, $3, $3, $4, $5)`,
		memberID, periodID, now, pStart, pEnd); err != nil {
		t.Fatal(err)
	}
	counts := func() [3]int {
		t.Helper()
		var c [3]int
		if err := pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM fup_member_states WHERE member_id = $1),
			(SELECT count(*) FROM audit_events WHERE action LIKE 'fup.%'),
			(SELECT count(*) FROM outbox_events WHERE event_type LIKE 'fup.%')`, memberID).Scan(&c[0], &c[1], &c[2]); err != nil {
			t.Fatal(err)
		}
		return c
	}
	before := counts()
	const want = "fup: read member fair_use policy: fup: no fair_use policy revision is active"
	compute := func(stage string) {
		t.Helper()
		eval, err := engine.Compute(ctx, ComputeInput{MemberID: memberID, PeriodID: periodID, Now: now})
		if eval != nil || !errors.Is(err, ErrNoActiveFairUsePolicy) || err.Error() != want {
			t.Fatalf("%s: Compute = %+v, %v; want %q", stage, eval, err, want)
		}
		if got := counts(); got != before {
			t.Fatalf("%s: member states, fair-use audit events and outbox events %v, before %v", stage, got, before)
		}
	}
	compute("no fair_use policy")

	raw, err := json.Marshal(testFairUsePolicy(api.FairUsePayloadModeEnforce))
	if err != nil {
		t.Fatal(err)
	}
	ps := policies.NewStore(pool)
	rev, err := ps.CreateRevision(ctx, policies.CreateRevisionInput{Type: api.PolicyTypeFairUse, Code: strPtr("no-policy-test"),
		SchemaVersion: 1, Payload: raw, Reason: "TEST ONLY", ActorID: adminID})
	if err != nil {
		t.Fatalf("CreateRevision: %v", err)
	}
	compute("revision created, not activated")

	if _, err := ps.ActivateRevision(ctx, policies.ActivateRevisionInput{DefinitionID: rev.DefinitionID, RevisionID: rev.RevisionID,
		ExpectedVersion: "1", Reason: "TEST ONLY", ActorID: adminID}); err != nil {
		t.Fatalf("ActivateRevision: %v", err)
	}
	eval, err := engine.Compute(ctx, ComputeInput{MemberID: memberID, PeriodID: periodID, Now: now})
	if err != nil || eval == nil || eval.PolicyRevisionID != rev.RevisionID {
		t.Fatalf("Compute with the revision active = %+v, %v", eval, err)
	}

	closed, err := pgxpool.NewWithConfig(ctx, pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	if _, err := (&pgMemberPolicyReader{db: closed}).GetMemberFairUsePolicy(ctx, memberID, now); err == nil || errors.Is(err, ErrNoActiveFairUsePolicy) {
		t.Fatalf("policy read on a closed pool = %v; want an error that is not ErrNoActiveFairUsePolicy", err)
	}
}
