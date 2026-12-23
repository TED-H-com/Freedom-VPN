//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/db/grants"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	"github.com/TED-H-com/Freedom-VPN/internal/policies"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

var runtimeRole = regexp.MustCompile(`\bfvpn_(control|worker|recovery|retention|backup)\b`)

// controlPool applies db/grants/runtime.sql to cluster-unique stand-ins for the
// runtime roles and returns a pool whose sessions run as the fvpn_control
// stand-in, so the commands run with the grants production gives them. If the
// test user cannot create roles, it returns pool itself.
func controlPool(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	var canCreate bool
	if err := pool.QueryRow(ctx, `SELECT rolsuper OR rolcreaterole FROM pg_roles WHERE rolname = current_user`).Scan(&canCreate); err != nil {
		t.Fatal(err)
	}
	if !canCreate {
		t.Log("the test database user cannot create roles; running as that user instead of fvpn_control")
		return pool
	}
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(b)
	var names []string
	for _, r := range append(slices.Clone(grants.Roles), "fvpn_backup") {
		names = append(names, pgx.Identifier{r + "_" + suffix}.Sanitize())
	}
	t.Cleanup(func() {
		list := strings.Join(names, ", ")
		if _, err := pool.Exec(context.Background(), "DROP OWNED BY "+list); err != nil {
			t.Errorf("drop owned by test roles: %v", err)
		}
		if _, err := pool.Exec(context.Background(), "DROP ROLE IF EXISTS "+list); err != nil {
			t.Errorf("drop test roles: %v", err)
		}
	})
	for _, n := range names {
		if _, err := pool.Exec(ctx, "CREATE ROLE "+n+" NOLOGIN"); err != nil {
			t.Fatalf("create role: %v", err)
		}
	}
	if err := grants.ApplySQL(ctx, pool, runtimeRole.ReplaceAllString(grants.RuntimeSQL, "${0}_"+suffix)); err != nil {
		t.Fatalf("apply runtime.sql: %v", err)
	}
	cfg := pool.Config()
	role := pgx.Identifier{"fvpn_control_" + suffix}.Sanitize()
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET ROLE "+role)
		return err
	}
	rp, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rp.Close)
	return rp
}

// TestOverrideCommandsAgainstSchema runs the commands as fvpn_control against
// the migrated schema. With no active fair_use policy the recompute fails, and
// set and revoke say the change is recorded. With a policy, an override takes a
// member in an enforced tier out of it at once and queues a generation change;
// a newer override supersedes it, revoking the newer one puts the older one back,
// revoking that restores the tier, and every change is audited under the
// administrator.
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

	exec(`INSERT INTO usage_rollups (member_id, period, granularity, projection_generation, metering_version,
			upload_bytes, download_bytes, last_observed_at, aggregate_as_of, period_start, period_end)
		VALUES ($1, $2, 'month', 1, 'forward_admission_v1', 50000000000, 100000000000, $3, $3, $4, $5)`, member, period, now, pStart, pEnd)

	cp := controlPool(t, pool)
	s, err := newDBStore(cp, "")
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
	type listOut struct {
		Overrides []overrideView `json:"overrides"`
	}
	var list listOut
	decodeList := func(b []byte, v *listOut) error { *v = listOut{}; return json.Unmarshal(b, v) }
	states := func() string {
		t.Helper()
		if err := cli("list", "-member", m); err != nil {
			t.Fatal(err)
		}
		if err := decodeList(stdout.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, v := range list.Overrides {
			got = append(got, v.State)
		}
		return strings.Join(got, ",")
	}
	type setOut struct {
		Override   overrideView          `json:"override"`
		Evaluation *fup.EvaluationResult `json:"evaluation"`
	}
	set := func(down string, d time.Duration) setOut {
		t.Helper()
		if err := cli("set", "-member", m, "-actor", a, "-down-bps", down, "-up-bps", "75000000", "-priority", "1",
			"-for", d.String(), "-reason", "TEST ONLY support case"); err != nil {
			t.Fatalf("set: %v (stderr %s)", err, stderr.String())
		}
		var out setOut
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	revoke := func(id uuid.UUID) []string {
		return []string{"revoke", "-member", m, "-override", id.String(), "-actor", a, "-reason", "TEST ONLY case closed"}
	}
	type evalOut struct {
		Evaluation fup.EvaluationResult `json:"evaluation"`
	}
	var rv evalOut
	// Decode into fresh values: omitted fields such as override_id must not keep
	// an earlier command's value.
	decodeEval := func(b []byte, v *evalOut) error { *v = evalOut{}; return json.Unmarshal(b, v) }

	if err := cli("admins"); err != nil || !strings.Contains(stdout.String(), `"id": "`+a+`"`) || !strings.Contains(stdout.String(), `"client_scope": "admin"`) {
		t.Fatalf("admins: %v %s", err, stdout.String())
	}
	if err := cli("set", "-member", m, "-actor", uuid.NewString(), "-down-bps", "1", "-up-bps", "1", "-priority", "1", "-for", "1h", "-reason", "x"); err == nil {
		t.Fatal("set accepted an actor that is not an administrator")
	}

	// No active fair_use policy: recompute changes nothing; set and revoke
	// record the change and say that recompute waits for a policy.
	said := func(err error) string {
		var b bytes.Buffer
		finish(&b, err)
		return b.String()
	}
	const noPolicy = "no fair-use policy is active, so there are no tiers to place the member in; "
	const activate = "activate a fair-use policy on the admin portal's Plans & Fair Use page, then "
	clock = now.Add(time.Minute)
	err = cli("recompute", "-member", m, "-actor", a)
	if got, want := said(err), "fvpn-fup-admin: "+noPolicy+"nothing was changed; "+activate+"run recompute again\n"; got != want {
		t.Fatalf("recompute without a policy\n%q\nwant\n%q", got, want)
	}
	if stdout.Len() != 0 {
		t.Fatalf("recompute without a policy stdout = %s", stdout.String())
	}
	var stateRows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM fup_member_states WHERE member_id = $1`, member).Scan(&stateRows); err != nil || stateRows != 0 {
		t.Fatalf("fair-use states after recompute without a policy = %d, %v", stateRows, err)
	}
	err = cli("set", "-member", m, "-actor", a, "-down-bps", "150000000", "-up-bps", "75000000", "-priority", "1", "-for", "1h", "-reason", "TEST ONLY")
	var early setOut
	if jerr := json.Unmarshal(stdout.Bytes(), &early); jerr != nil || early.Override.ID == uuid.Nil || early.Evaluation != nil {
		t.Fatalf("set without a policy stdout = %s, %v", stdout.String(), jerr)
	}
	if got, want := said(err), "fvpn-fup-admin: override "+early.Override.ID.String()+" is recorded, but recomputing the member's fair-use state failed: "+
		noPolicy+activate+"run recompute for this member to apply it\n"; got != want {
		t.Fatalf("set without a policy\n%q\nwant\n%q", got, want)
	}
	if got := states(); got != "active" {
		t.Fatalf("states after set without a policy = %s", got)
	}
	err = cli(revoke(early.Override.ID)...)
	if got, want := said(err), "fvpn-fup-admin: override "+early.Override.ID.String()+" is revoked, but recomputing the member's fair-use state failed: "+
		noPolicy+activate+"run recompute for this member to apply the revocation\n"; got != want {
		t.Fatalf("revoke without a policy\n%q\nwant\n%q", got, want)
	}
	if got := states(); got != "revoked" {
		t.Fatalf("states after revoke without a policy = %s", got)
	}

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
	clock = now.Add(2 * time.Minute)
	if err := cli("recompute", "-member", m, "-actor", a); err != nil {
		t.Fatalf("recompute: %v", err)
	}
	if err := decodeEval(stdout.Bytes(), &rv); err != nil || rv.Evaluation.EnforcedTierIndex != 1 || rv.Evaluation.OverrideID != nil {
		t.Fatalf("recompute = %s, %v", stdout.String(), err)
	}

	clock = now.Add(3 * time.Minute)
	b := set("150000000", 24*time.Hour)
	if b.Override.State != stateActive || b.Override.ActorID != admin || !b.Override.ValidUntil.Equal(clock.Add(24*time.Hour)) {
		t.Fatalf("override = %+v", b.Override)
	}
	if e := b.Evaluation; e == nil || e.EnforcedState != fup.EnforcedStateOverride || e.OverrideID == nil || *e.OverrideID != b.Override.ID ||
		!e.GenerationIncremented || e.EnforcedDownBps == nil || *e.EnforcedDownBps != 150_000_000 {
		t.Fatalf("evaluation = %+v", e)
	}

	clock = now.Add(4 * time.Minute)
	c := set("120000000", time.Hour)
	if !strings.Contains(stderr.String(), "supersedes override "+b.Override.ID.String()) {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if e := c.Evaluation; e == nil || e.OverrideID == nil || *e.OverrideID != c.Override.ID || e.EnforcedDownBps == nil || *e.EnforcedDownBps != 120_000_000 {
		t.Fatalf("evaluation = %+v", e)
	}
	if got := states(); got != "active,superseded,revoked" {
		t.Fatalf("states with two overrides = %s", got)
	}

	clock = now.Add(5 * time.Minute)
	if err := cli(revoke(c.Override.ID)...); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if !strings.Contains(stderr.String(), "override "+b.Override.ID.String()+" is in force") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if err := decodeEval(stdout.Bytes(), &rv); err != nil || rv.Evaluation.OverrideID == nil || *rv.Evaluation.OverrideID != b.Override.ID ||
		rv.Evaluation.EnforcedDownBps == nil || *rv.Evaluation.EnforcedDownBps != 150_000_000 {
		t.Fatalf("revoke = %s, %v", stdout.String(), err)
	}
	if err := cli(revoke(c.Override.ID)...); err == nil || !strings.Contains(err.Error(), "has no unrevoked override") {
		t.Fatalf("second revoke err = %v", err)
	}

	clock = now.Add(6 * time.Minute)
	if err := cli(revoke(b.Override.ID)...); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := decodeEval(stdout.Bytes(), &rv); err != nil || rv.Evaluation.EnforcedTierIndex != 1 || rv.Evaluation.OverrideID != nil {
		t.Fatalf("revoke = %s, %v", stdout.String(), err)
	}
	if got := states(); got != "revoked,revoked,revoked" {
		t.Fatalf("states after revoking all = %s", got)
	}
	if list.Overrides[1].RevokedBy == nil || *list.Overrides[1].RevokedBy != admin || list.Overrides[1].RevocationReason == nil {
		t.Fatalf("list after revoke = %s", stdout.String())
	}

	var audits, queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE actor_type = 'admin' AND actor = $1
		AND action IN ('fup.override.set', 'fup.override.revoked')`, admin.String()).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type = 'fup.member_generation_changed'`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if audits != 6 || queued < 4 {
		t.Fatalf("audit events = %d, generation changes queued = %d", audits, queued)
	}

	// A configured fup_mode reaches the engine, as in fvpn-control.
	shadow, err := newDBStore(cp, "shadow")
	if err != nil {
		t.Fatal(err)
	}
	s = shadow
	if err := cli("recompute", "-member", m, "-actor", a); err != nil {
		t.Fatalf("recompute in shadow mode: %v", err)
	}
	if err := decodeEval(stdout.Bytes(), &rv); err != nil || rv.Evaluation.Mode != api.FairUsePayloadModeShadow {
		t.Fatalf("recompute in shadow mode = %s, %v", stdout.String(), err)
	}
}
