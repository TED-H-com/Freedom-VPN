//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	"github.com/TED-H-com/Freedom-VPN/internal/policies"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// TestOverrideCommandsAgainstSchema sets, lists and revokes an override for a
// member in an enforced tier through the database store: the override takes
// the member out of its tier at once and queues a generation change, the
// revoke puts the tier back, both are audited under the administrator, and a
// second revoke finds nothing to end.
func TestOverrideCommandsAgainstSchema(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	admin, member := uuid.New(), uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)
	period := fup.CurrentUTCMonthPeriodID(now)
	pStart, pEnd, err := fup.PeriodBoundsForUTCMonth(period)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", strings.Fields(sql)[0], err)
		}
	}
	exec(`INSERT INTO admin_identities (id, issuer, client_scope, subject) VALUES ($1, 'https://idp.example.com', 'admin', 'TEST-admin')`, admin)
	exec(`INSERT INTO members (id, email, display_name, status) VALUES ($1, 'member@example.com', 'TEST ONLY', 'active')`, member)

	// TEST ONLY tiers: 150 GB of use puts the member in tier 1.
	standard, tight := "Standard", "Tier 1"
	payload := api.FairUsePayload{
		EffectiveAt:     pStart,
		EffectivePeriod: api.FairUsePayloadEffectivePeriodImmediate,
		MinimumRate:     api.RatePair{DownBps: 5_000_000, UpBps: 2_000_000},
		Mode:            api.FairUsePayloadModeEnforce,
		Overrides:       []api.FairUseOverride{},
		Tiers: []api.FairUseTier{
			{ThresholdBytes: 0, DownBps: 100_000_000, UpBps: 50_000_000, Priority: 1, DisplayName: api.LocalizedText{ZhTW: "標準", En: &standard}},
			{ThresholdBytes: 100_000_000_000, DownBps: 25_000_000, UpBps: 10_000_000, Priority: 3, DisplayName: api.LocalizedText{ZhTW: "第一階", En: &tight}},
		},
	}
	payload.AccountingBasis.Measure = api.FairUsePayloadAccountingBasisMeasureTotalBytes
	payload.AccountingBasis.MeteringVersion = api.MeteringVersionForwardAdmissionV1
	payload.AccountingBasis.PeriodType = api.FairUsePayloadAccountingBasisPeriodTypeUtcCalendarMonth
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	code := "override-cli"
	ps := policies.NewStore(pool)
	rev, err := ps.CreateRevision(ctx, policies.CreateRevisionInput{Type: api.PolicyTypeFairUse, Code: &code, SchemaVersion: 1,
		Payload: raw, Reason: "TEST ONLY", ActorID: admin})
	if err != nil {
		t.Fatalf("CreateRevision: %v", err)
	}
	if _, err := ps.ActivateRevision(ctx, policies.ActivateRevisionInput{DefinitionID: rev.DefinitionID, RevisionID: rev.RevisionID,
		ExpectedVersion: "1", Reason: "TEST ONLY", ActorID: admin}); err != nil {
		t.Fatalf("ActivateRevision: %v", err)
	}
	exec(`INSERT INTO usage_rollups (member_id, period, granularity, projection_generation, metering_version,
			upload_bytes, download_bytes, last_observed_at, aggregate_as_of, period_start, period_end)
		VALUES ($1, $2, 'month', 1, 'forward_admission_v1', 50000000000, 100000000000, $3, $3, $4, $5)`, member, period, now, pStart, pEnd)

	s, err := newDBStore(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	clock := now
	cli := func(args ...string) error {
		stdout.Reset()
		stderr.Reset()
		open := func(context.Context, string) (store, func(), error) { return s, func() {}, nil }
		return run(ctx, append([]string{"-config", "control.json"}, args...), &stdout, &stderr, open, func() time.Time { return clock })
	}
	m, a := member.String(), admin.String()

	if err := cli("admins"); err != nil || !strings.Contains(stdout.String(), `"id": "`+a+`"`) {
		t.Fatalf("admins: %v %s", err, stdout.String())
	}
	if err := cli("set", "-member", m, "-actor", uuid.NewString(), "-down-bps", "1", "-up-bps", "1", "-for", "1h", "-reason", "x"); err == nil {
		t.Fatal("set accepted an actor that is not an administrator")
	}

	clock = now.Add(time.Minute)
	if err := cli("set", "-member", m, "-actor", a, "-down-bps", "150000000", "-up-bps", "75000000", "-for", "24h", "-reason", "TEST ONLY support case"); err != nil {
		t.Fatalf("set: %v (stderr %s)", err, stderr.String())
	}
	var set struct {
		Override   overrideView         `json:"override"`
		Evaluation fup.EvaluationResult `json:"evaluation"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &set); err != nil {
		t.Fatal(err)
	}
	ov := set.Override
	if ov.State != stateActive || ov.ActorID != admin || !ov.ValidUntil.Equal(clock.Add(24*time.Hour)) {
		t.Fatalf("override = %+v", ov)
	}
	e := set.Evaluation
	if e.EnforcedState != fup.EnforcedStateOverride || e.OverrideID == nil || *e.OverrideID != ov.ID || !e.GenerationIncremented ||
		e.EnforcedDownBps == nil || *e.EnforcedDownBps != 150_000_000 {
		t.Fatalf("evaluation = %+v", e)
	}

	if err := cli("list", "-member", m); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Overrides []overrideView `json:"overrides"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &list); err != nil || len(list.Overrides) != 1 || list.Overrides[0].ID != ov.ID || list.Overrides[0].State != stateActive {
		t.Fatalf("list = %s, %v", stdout.String(), err)
	}

	clock = now.Add(2 * time.Minute)
	revoke := []string{"revoke", "-member", m, "-override", ov.ID.String(), "-actor", a, "-reason", "TEST ONLY case closed"}
	if err := cli(revoke...); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	var rv struct {
		Evaluation fup.EvaluationResult `json:"evaluation"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &rv); err != nil || rv.Evaluation.EnforcedTierIndex != 1 || rv.Evaluation.OverrideID != nil {
		t.Fatalf("revoke = %s, %v", stdout.String(), err)
	}
	if err := cli(revoke...); err == nil || !strings.Contains(err.Error(), "has no unrevoked override") {
		t.Fatalf("second revoke err = %v", err)
	}
	if err := cli("list", "-member", m); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &list); err != nil || list.Overrides[0].State != stateRevoked || list.Overrides[0].RevokedBy == nil ||
		*list.Overrides[0].RevokedBy != admin || list.Overrides[0].RevocationReason == nil {
		t.Fatalf("list after revoke = %s, %v", stdout.String(), err)
	}

	var audits, queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE actor_type = 'admin' AND actor = $1
		AND action IN ('fup.override.set', 'fup.override.revoked')`, admin.String()).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type = 'fup.member_generation_changed'`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if audits != 2 || queued < 2 {
		t.Fatalf("audit events = %d, generation changes queued = %d", audits, queued)
	}
}
