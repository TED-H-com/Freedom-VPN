//go:build integration

package worker

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/desiredstate"
	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	policyStore "github.com/TED-H-com/Freedom-VPN/internal/policies"
	"github.com/TED-H-com/Freedom-VPN/internal/policies/policiestest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// fupSweepWorld holds TEST ONLY members, fair-use revisions and an engine with
// a clock the test controls.
type fupSweepWorld struct {
	t        *testing.T
	pool     *pgxpool.Pool
	services *PoliciesServices
	store    *policyStore.Store
	actor    uuid.UUID
	defID    uuid.UUID
	members  []uuid.UUID // active, sorted
	inactive uuid.UUID
}

func newFUPSweepWorld(t *testing.T, pool *pgxpool.Pool, active int) *fupSweepWorld {
	t.Helper()
	services, err := NewPoliciesServices(pool, policiestest.New(t).Policies, nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &fupSweepWorld{t: t, pool: pool, services: services, store: policyStore.NewStore(pool), actor: uuid.New()}
	for range active {
		w.members = append(w.members, w.member("active"))
	}
	slices.SortFunc(w.members, func(a, b uuid.UUID) int { return compareUUID(a, b) })
	w.inactive = w.member("pending_payment")
	return w
}

func compareUUID(a, b uuid.UUID) int {
	for i := range a {
		if a[i] != b[i] {
			return int(a[i]) - int(b[i])
		}
	}
	return 0
}

func (w *fupSweepWorld) member(status string) uuid.UUID {
	w.t.Helper()
	id := uuid.New()
	if _, err := w.pool.Exec(w.t.Context(), `INSERT INTO members (id, email, display_name, status) VALUES ($1, $2, 'TEST ONLY sweep member', $3)`, id, id.String()+"@example.com", status); err != nil {
		w.t.Fatalf("insert member: %v", err)
	}
	return id
}

// activate creates and activates a fair_use revision; the first call creates
// the definition and later calls add revisions to it.
func (w *fupSweepWorld) activate(effectiveAt time.Time) uuid.UUID {
	w.t.Helper()
	ctx := w.t.Context()
	p := testEnforceFairUsePayload()
	p.EffectiveAt = effectiveAt.UTC()
	payload, err := json.Marshal(p)
	if err != nil {
		w.t.Fatal(err)
	}
	in := policyStore.CreateRevisionInput{Type: api.PolicyTypeFairUse, SchemaVersion: 1, Payload: payload, Reason: "TEST ONLY sweep revision", ActorID: w.actor}
	if w.defID == uuid.Nil {
		code := "fup-sweep-" + uuid.NewString()[:8]
		in.Code = &code
	} else {
		def := w.defID
		in.DefinitionID = &def
	}
	rev, err := w.store.CreateRevision(ctx, in)
	if err != nil {
		w.t.Fatalf("CreateRevision: %v", err)
	}
	w.defID = rev.DefinitionID
	var version string
	if err := w.pool.QueryRow(ctx, `SELECT resource_version::text FROM policy_definitions WHERE id = $1`, w.defID).Scan(&version); err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.store.ActivateRevision(ctx, policyStore.ActivateRevisionInput{DefinitionID: w.defID, RevisionID: rev.RevisionID, ExpectedVersion: version, Reason: "TEST ONLY activate", ActorID: w.actor}); err != nil {
		w.t.Fatalf("ActivateRevision: %v", err)
	}
	return rev.RevisionID
}

func (w *fupSweepWorld) computeAll(now time.Time) {
	w.t.Helper()
	for _, m := range append(slices.Clone(w.members), w.inactive) {
		if m == uuid.Nil {
			continue
		}
		if _, err := w.services.FUPEngine.Compute(w.t.Context(), fup.ComputeInput{MemberID: m, Now: now}); err != nil {
			w.t.Fatalf("Compute %s: %v", m, err)
		}
	}
}

// sweep runs one page with the engine's current fup_mode override, as the
// policies.schedule runner does.
func (w *fupSweepWorld) sweep(after uuid.UUID, limit int, now time.Time) (FUPSweep, error) {
	return ScheduleFUPSweep(w.t.Context(), w.pool, FUPSweepInput{After: after, Limit: limit, ModeOverride: w.services.FUPEngine.ModeOverride(), Now: now})
}

// sweepAll pages from the first member until a page comes back short and
// returns the members whose fup.evaluate this pass inserted.
func (w *fupSweepWorld) sweepAll(limit int, now time.Time) []uuid.UUID {
	w.t.Helper()
	before := w.pendingMembers()
	var after uuid.UUID
	for range 100 {
		sweep, err := w.sweep(after, limit, now)
		if err != nil {
			w.t.Fatalf("ScheduleFUPSweep: %v", err)
		}
		if sweep.Selected > limit || sweep.Queued > sweep.Selected {
			w.t.Fatalf("sweep page out of bounds: %+v", sweep)
		}
		if after = sweep.Next; after == uuid.Nil {
			break
		}
	}
	var out []uuid.UUID
	for _, m := range w.pendingMembers() {
		if !slices.Contains(before, m) {
			out = append(out, m)
		}
	}
	return out
}

func (w *fupSweepWorld) pendingMembers() []uuid.UUID {
	w.t.Helper()
	rows, err := w.pool.Query(w.t.Context(), `SELECT aggregate_id FROM outbox_events WHERE event_type='fup.evaluate' AND delivered_at IS NULL AND dead_lettered_at IS NULL ORDER BY aggregate_id`)
	if err != nil {
		w.t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		w.t.Fatal(err)
	}
	return ids
}

func (w *fupSweepWorld) deliverAll() {
	w.t.Helper()
	if _, err := w.pool.Exec(w.t.Context(), `UPDATE outbox_events SET delivered_at=clock_timestamp() WHERE event_type='fup.evaluate' AND delivered_at IS NULL`); err != nil {
		w.t.Fatal(err)
	}
}

func sameMembers(t *testing.T, label string, got, want []uuid.UUID) {
	t.Helper()
	g, wnt := slices.Clone(got), slices.Clone(want)
	slices.SortFunc(g, compareUUID)
	slices.SortFunc(wnt, compareUUID)
	if !slices.Equal(g, wnt) {
		t.Fatalf("%s: queued %v, want %v", label, g, wnt)
	}
}

// sweepBase is a time far enough from a UTC month boundary that every
// relative time below falls in the same accounting period.
func sweepBase(t *testing.T) time.Time {
	now := time.Now().UTC().Truncate(time.Second)
	start, end, err := fup.PeriodBoundsForUTCMonth(fup.CurrentUTCMonthPeriodID(now))
	if err != nil {
		t.Fatal(err)
	}
	if now.Sub(start) < 6*time.Hour || end.Sub(now) < 6*time.Hour {
		t.Skip("TEST ONLY windows would cross a UTC month boundary")
	}
	return now
}

// TestFUPSweep_RevisionChange covers a fair_use activation that leaves every
// stored state under the previous revision: the sweep pages through every
// active member, skips members that are not active or already have an
// evaluation waiting, and the real handler clears the staleness.
func TestFUPSweep_RevisionChange(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	base := sweepBase(t)
	w := newFUPSweepWorld(t, pool, 5)

	w.activate(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	w.computeAll(base.Add(-time.Hour))
	if got := w.sweepAll(2, base); len(got) != 0 {
		t.Fatalf("fresh states queued %v", got)
	}

	r2 := w.activate(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	first, err := w.sweep(uuid.Nil, 2, base)
	if err != nil {
		t.Fatal(err)
	}
	if first.Selected != 2 || first.Queued != 2 || first.Next != w.members[1] {
		t.Fatalf("first page: %+v", first)
	}
	sameMembers(t, "first page", w.pendingMembers(), w.members[:2])
	// Restarting from the first member while the first page waits skips the
	// members that already have an evaluation queued.
	restart, err := w.sweep(uuid.Nil, 2, base)
	if err != nil {
		t.Fatal(err)
	}
	if restart.Selected != 2 || restart.Queued != 2 || restart.Next != w.members[3] {
		t.Fatalf("restarted page: %+v", restart)
	}
	sameMembers(t, "rest", w.sweepAll(2, base), w.members[4:])
	if got := w.sweepAll(2, base); len(got) != 0 {
		t.Fatalf("pending members queued again: %v", got)
	}

	var ev struct {
		ID      uuid.UUID
		Agg     uuid.UUID
		AggType string
		Payload map[string]string
	}
	if err := pool.QueryRow(ctx, `SELECT id, aggregate_id, aggregate_type, payload FROM outbox_events WHERE event_type='fup.evaluate' AND aggregate_id=$1`, w.members[0]).Scan(&ev.ID, &ev.Agg, &ev.AggType, &ev.Payload); err != nil {
		t.Fatal(err)
	}
	if ev.AggType != "member" || ev.Payload["member_id"] != w.members[0].String() || ev.Payload["period_id"] != fup.CurrentUTCMonthPeriodID(base) || len(ev.Payload) != 2 {
		t.Fatalf("scheduled event: %+v", ev)
	}
	// The handler that serves usage-driven evaluations takes the scheduled row.
	jobCtx := WithPolicies(ctx, w.services)
	if _, err := policyJob(jobCtx, loadLatestOutboxFor(t, pool, w.members[0])); err != nil {
		t.Fatalf("fup.evaluate: %v", err)
	}
	var rev uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT policy_revision_id FROM fup_member_states WHERE member_id=$1 AND period_id=$2`, w.members[0], fup.CurrentUTCMonthPeriodID(base)).Scan(&rev); err != nil || rev != r2 {
		t.Fatalf("evaluated state revision=%s want %s err=%v", rev, r2, err)
	}

	// Delivered without a recompute: the same states are selected again but
	// their event IDs already exist, so nothing new is queued.
	w.deliverAll()
	again, err := w.sweep(uuid.Nil, 10, base)
	if err != nil {
		t.Fatal(err)
	}
	if again.Selected != 4 || again.Queued != 0 || again.Next != uuid.Nil {
		t.Fatalf("unchanged states after delivery: %+v", again)
	}

	// After a recompute under the active revision nothing is stale.
	w.computeAll(base.Add(time.Minute))
	if got := w.sweepAll(2, base.Add(2*time.Minute)); len(got) != 0 {
		t.Fatalf("recomputed states queued %v", got)
	}

	// fup.evaluate waits during recovery, so the sweep queues nothing then.
	w.activate(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if _, err := pool.Exec(ctx, `UPDATE usage_ledger_state SET mode='frozen', mode_reason='TEST ONLY', changed_by='TEST ONLY'`); err != nil {
		t.Fatal(err)
	}
	held, err := w.sweep(w.members[2], 10, base.Add(3*time.Minute))
	if err != nil || !held.Recovering || held.Selected != 0 || held.Next != w.members[2] {
		t.Fatalf("recovery sweep: %+v err=%v", held, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE usage_ledger_state SET mode='normal', mode_reason='', changed_by='TEST ONLY'`); err != nil {
		t.Fatal(err)
	}
	sameMembers(t, "after recovery", w.sweepAll(10, base.Add(3*time.Minute)), w.members)
}

// TestFUPSweep_EffectiveAtAndOverrides covers states computed in shadow before
// the revision took effect, an override that expired, and an override whose
// window opened after the last computation.
func TestFUPSweep_EffectiveAtAndOverrides(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	base := sweepBase(t).Add(-4 * time.Hour)
	w := newFUPSweepWorld(t, pool, 4)

	w.activate(base.Add(time.Hour))
	w.computeAll(base.Add(time.Minute))
	var mode string
	if err := pool.QueryRow(ctx, `SELECT mode FROM fup_member_states WHERE member_id=$1`, w.members[0]).Scan(&mode); err != nil || mode != "shadow" {
		t.Fatalf("state before effective_at: mode=%q err=%v", mode, err)
	}
	if got := w.sweepAll(10, base.Add(30*time.Minute)); len(got) != 0 {
		t.Fatalf("before effective_at queued %v", got)
	}
	sameMembers(t, "effective_at passed", w.sweepAll(10, base.Add(61*time.Minute)), w.members)
	w.deliverAll()
	w.computeAll(base.Add(62 * time.Minute))
	if err := pool.QueryRow(ctx, `SELECT mode FROM fup_member_states WHERE member_id=$1`, w.members[0]).Scan(&mode); err != nil || mode != "enforce" {
		t.Fatalf("state after effective_at: mode=%q err=%v", mode, err)
	}

	setAt := base.Add(63 * time.Minute)
	if _, _, err := w.services.FUPEngine.SetOverride(ctx, fup.SetOverrideInput{MemberID: w.members[1], DownBps: 1_000_000, UpBps: 1_000_000, Priority: 2, ValidFrom: setAt, ValidUntil: base.Add(2 * time.Hour), Reason: "TEST ONLY expiring override", ActorID: w.actor, Now: setAt}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.services.FUPEngine.SetOverride(ctx, fup.SetOverrideInput{MemberID: w.members[2], DownBps: 2_000_000, UpBps: 2_000_000, Priority: 2, ValidFrom: base.Add(3 * time.Hour), ValidUntil: base.Add(4 * time.Hour), Reason: "TEST ONLY later override", ActorID: w.actor, Now: setAt}); err != nil {
		t.Fatal(err)
	}
	var until *time.Time
	if err := pool.QueryRow(ctx, `SELECT override_valid_until FROM fup_member_states WHERE member_id=$1`, w.members[1]).Scan(&until); err != nil || until == nil {
		t.Fatalf("override state: until=%v err=%v", until, err)
	}
	if got := w.sweepAll(10, base.Add(90*time.Minute)); len(got) != 0 {
		t.Fatalf("overrides inside their windows queued %v", got)
	}
	sameMembers(t, "override expired", w.sweepAll(10, base.Add(2*time.Hour)), w.members[1:2])
	w.deliverAll()
	if _, err := w.services.FUPEngine.Compute(ctx, fup.ComputeInput{MemberID: w.members[1], Now: base.Add(2*time.Hour + time.Minute)}); err != nil {
		t.Fatal(err)
	}
	sameMembers(t, "later override opened", w.sweepAll(10, base.Add(3*time.Hour+time.Minute)), w.members[2:3])

	// A revoked override that has not opened yet queues nothing.
	if _, _, err := w.services.FUPEngine.SetOverride(ctx, fup.SetOverrideInput{MemberID: w.members[3], DownBps: 3_000_000, UpBps: 3_000_000, Priority: 2, ValidFrom: base.Add(3*time.Hour + 30*time.Minute), ValidUntil: base.Add(4 * time.Hour), Reason: "TEST ONLY revoked override", ActorID: w.actor, Now: base.Add(3*time.Hour + 2*time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE fup_member_overrides SET revoked_at=clock_timestamp(), revoked_by=$2, revocation_reason='TEST ONLY' WHERE member_id=$1`, w.members[3], w.actor); err != nil {
		t.Fatal(err)
	}
	w.deliverAll()
	if got := w.sweepAll(10, base.Add(3*time.Hour+31*time.Minute)); slices.Contains(got, w.members[3]) {
		t.Fatalf("revoked override queued %v", got)
	}
}

// TestFUPSweep_NoStateRevokedModeAndRetries covers a member with no
// current-period state but an open override, a stored override that was
// revoked, a fup_mode override change, the period filter on waiting
// evaluations, and a dead-lettered evaluation queued again a bounded number
// of times.
func TestFUPSweep_NoStateRevokedModeAndRetries(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	base := sweepBase(t)
	w := newFUPSweepWorld(t, pool, 3)
	jobCtx := WithPolicies(ctx, w.services)
	periodID := fup.CurrentUTCMonthPeriodID(base)
	evaluate := func(m uuid.UUID) {
		t.Helper()
		if _, err := policyJob(jobCtx, loadLatestOutboxFor(t, pool, m)); err != nil {
			t.Fatalf("fup.evaluate %s: %v", m, err)
		}
	}
	storedOverride := func(m uuid.UUID) *uuid.UUID {
		t.Helper()
		var id *uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT override_id FROM fup_member_states WHERE member_id=$1 AND period_id=$2`, m, periodID).Scan(&id); err != nil {
			t.Fatalf("state %s: %v", m, err)
		}
		return id
	}

	// An open override for a member that has no state yet. With no active
	// fair_use revision there is nothing to evaluate against.
	overrideID := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fup_member_overrides (id, member_id, down_bps, up_bps, priority, valid_from, valid_until, reason, actor_id) VALUES ($1, $2, 1000000, 1000000, 2, $3, $4, 'TEST ONLY override before any state', $5)`, overrideID, w.members[0], base.Add(-time.Hour), base.Add(3*time.Hour), w.actor); err != nil {
		t.Fatal(err)
	}
	if got := w.sweepAll(10, base); len(got) != 0 {
		t.Fatalf("no active fair_use revision queued %v", got)
	}
	w.activate(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	sameMembers(t, "no state, override open", w.sweepAll(10, base), w.members[:1])
	evaluate(w.members[0])
	if got := storedOverride(w.members[0]); got == nil || *got != overrideID {
		t.Fatalf("override after evaluation = %v, want %s", got, overrideID)
	}
	w.deliverAll()
	if got := w.sweepAll(10, base); len(got) != 0 {
		t.Fatalf("evaluated override queued %v", got)
	}

	// A revoke whose own recompute never ran leaves the state naming the
	// revoked override.
	if _, err := pool.Exec(ctx, `UPDATE fup_member_overrides SET revoked_at=clock_timestamp(), revoked_by=$2, revocation_reason='TEST ONLY' WHERE id=$1`, overrideID, w.actor); err != nil {
		t.Fatal(err)
	}
	sameMembers(t, "stored override revoked", w.sweepAll(10, base), w.members[:1])
	evaluate(w.members[0])
	if got := storedOverride(w.members[0]); got != nil {
		t.Fatalf("override after revoke = %s, want none", got)
	}
	w.deliverAll()

	// A fup_mode override change makes every stored mode stale, both ways.
	w.computeAll(base.Add(time.Minute))
	if got := w.sweepAll(10, base.Add(2*time.Minute)); len(got) != 0 {
		t.Fatalf("fresh enforce states queued %v", got)
	}
	w.services.FUPEngine.SetModeOverride("shadow")
	sameMembers(t, "fup_mode shadow", w.sweepAll(10, base.Add(2*time.Minute)), w.members)
	w.deliverAll()
	w.computeAll(base.Add(3 * time.Minute))
	if got := w.sweepAll(10, base.Add(4*time.Minute)); len(got) != 0 {
		t.Fatalf("states computed under fup_mode shadow queued %v", got)
	}
	w.services.FUPEngine.SetModeOverride("")
	sameMembers(t, "fup_mode cleared", w.sweepAll(10, base.Add(4*time.Minute)), w.members)

	// A dead-lettered scheduled evaluation is queued again under a new ID, three
	// runs in all for one unchanged state.
	m := w.members[1]
	var seen []uuid.UUID
	for run := range 3 {
		ev := loadLatestOutboxFor(t, pool, m)
		if slices.Contains(seen, ev.ID) {
			t.Fatalf("run %d reused event %s", run, ev.ID)
		}
		seen = append(seen, ev.ID)
		if _, err := pool.Exec(ctx, `UPDATE outbox_events SET dead_lettered_at = clock_timestamp(), last_error_code = 'TEST_ONLY', available_at = 'infinity' WHERE id = $1`, ev.ID); err != nil {
			t.Fatal(err)
		}
		got := w.sweepAll(10, base.Add(4*time.Minute))
		if run < 2 {
			sameMembers(t, "dead-lettered evaluation", got, []uuid.UUID{m})
		} else if len(got) != 0 {
			t.Fatalf("evaluation queued again after three runs: %v", got)
		}
	}
	page, err := w.sweep(uuid.Nil, 10, base.Add(4*time.Minute))
	if err != nil || page.Selected != 1 || page.Queued != 0 {
		t.Fatalf("exhausted runs: %+v err=%v", page, err)
	}

	// An evaluation waiting for another period does not stand in for this one.
	other := fup.CurrentUTCMonthPeriodID(base.AddDate(0, -1, 0))
	if _, err := pool.Exec(ctx, `UPDATE outbox_events SET payload = jsonb_set(payload, '{period_id}', to_jsonb($2::text)) WHERE event_type='fup.evaluate' AND aggregate_id=$1 AND delivered_at IS NULL AND dead_lettered_at IS NULL`, w.members[2], other); err != nil {
		t.Fatal(err)
	}
	page, err = w.sweep(uuid.Nil, 10, base.Add(4*time.Minute))
	if err != nil || page.Selected != 2 || page.Queued != 0 {
		t.Fatalf("other-period evaluation: %+v err=%v", page, err)
	}
}

// TestFUPSweep_EnforceToShadowRecompilesExits covers a member whose stored
// state leaves enforce for shadow without a generation change: the scheduled
// evaluation recompiles the exit that carries the member.
func TestFUPSweep_EnforceToShadowRecompilesExits(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	base := sweepBase(t)
	group := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO member_groups (id, code, name) VALUES ($1, $2, $2)`, group, "sweep-"+uuid.NewString()[:8]); err != nil {
		t.Fatal(err)
	}
	exit, _ := seedFairUseExit(t, ctx, pool, group, api.PublicationIntentPublished)
	services, err := NewPoliciesServices(pool, policiestest.New(t).Policies, desiredstate.NewCompiler(pool, testFairUseDesiredStateSigner(t)))
	if err != nil {
		t.Fatal(err)
	}
	w := &fupSweepWorld{t: t, pool: pool, services: services, store: policyStore.NewStore(pool), actor: uuid.New()}
	m := w.member("active")
	w.members = []uuid.UUID{m}
	if _, err := pool.Exec(ctx, `
		INSERT INTO entitlements (
			member_id, revision, state, plan_revision_id, device_limit,
			valid_from, effective_service_end, admin_suspended, computed_at, projection
		) VALUES (
			$1, 1, 'active', $2, 3,
			$3, $4, false, $3, jsonb_build_object('exit_group_ids', to_jsonb(ARRAY[$5::text]))
		)`, m, insertFairUsePlan(t, ctx, pool), base.Add(-24*time.Hour), base.Add(10*24*time.Hour), group.String()); err != nil {
		t.Fatalf("insert entitlement: %v", err)
	}
	jobCtx := WithPolicies(ctx, services)

	w.activate(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if _, err := policyJob(jobCtx, loadLatestOutbox(t, ctx, pool, "policy.activated")); err != nil {
		t.Fatalf("policy.activated: %v", err)
	}
	assertDesiredGens(t, ctx, pool, map[uuid.UUID]int64{exit: 1})
	assertMemberRate(t, ctx, pool, exit, m, 1, 0, 100_000_000, 50_000_000)

	// A revision that takes effect in an hour, activated without its inline
	// sweep: the stored state still says enforce.
	w.activate(base.Add(time.Hour))
	sameMembers(t, "shadow revision", w.sweepAll(10, base), w.members)
	if _, err := policyJob(jobCtx, loadLatestOutboxFor(t, pool, m)); err != nil {
		t.Fatalf("fup.evaluate: %v", err)
	}
	var mode, gen string
	if err := pool.QueryRow(ctx, `SELECT mode, generation::text FROM fup_member_states WHERE member_id=$1 AND period_id=$2`, m, fup.CurrentUTCMonthPeriodID(base)).Scan(&mode, &gen); err != nil || mode != "shadow" || gen != "1" {
		t.Fatalf("state after evaluation mode=%q generation=%s err=%v, want shadow at generation 1", mode, gen, err)
	}
	assertDesiredGens(t, ctx, pool, map[uuid.UUID]int64{exit: 2})
	if got := envelopeMemberMode(t, ctx, pool, exit, m); got != api.MemberRatePolicyModeShadow {
		t.Fatalf("exit envelope mode = %q, want shadow", got)
	}
}

// TestFUPSweep_RunnerPagesWithModeOverride runs the policies.schedule runner:
// it sweeps at start, carries its cursor to the next tick, and uses the
// engine's fup_mode override.
func TestFUPSweep_RunnerPagesWithModeOverride(t *testing.T) {
	pool := dbtest.New(t)
	base := sweepBase(t)
	w := newFUPSweepWorld(t, pool, 3)
	w.activate(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	w.computeAll(base.Add(-time.Minute))
	w.services.FUPEngine.SetModeOverride("shadow")
	w.services.Config.FUPSweepSeconds = 1
	w.services.Config.FUPBatchSize = 2

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- policiesRunner(w.services, nil).Run(ctx) }()
	deadline := time.Now().Add(15 * time.Second)
	for len(w.pendingMembers()) < len(w.members) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("runner returned %v", err)
	}
	sameMembers(t, "runner", w.pendingMembers(), w.members)
}

func envelopeMemberMode(t *testing.T, ctx context.Context, pool *pgxpool.Pool, nodeID, memberID uuid.UUID) api.MemberRatePolicyMode {
	t.Helper()
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT envelope FROM desired_state_envelopes WHERE node_id = $1`, nodeID).Scan(&raw); err != nil {
		t.Fatalf("envelope %s: %v", nodeID, err)
	}
	var env api.DesiredStateEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	for _, pol := range env.Signed.MemberRatePolicies {
		if uuid.UUID(pol.MemberId) == memberID {
			return pol.Mode
		}
	}
	t.Fatalf("node %s envelope has no rate policy for %s", nodeID, memberID)
	return ""
}

func loadLatestOutboxFor(t *testing.T, pool *pgxpool.Pool, member uuid.UUID) (ev db.ClaimedEvent) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `
		SELECT id, aggregate_id, aggregate_type, aggregate_version::text, event_type, schema_version, payload
		FROM outbox_events WHERE event_type='fup.evaluate' AND aggregate_id=$1
		ORDER BY created_at DESC, id DESC LIMIT 1`, member).Scan(
		&ev.ID, &ev.AggregateID, &ev.AggregateType, &ev.AggregateVersion, &ev.EventType, &ev.SchemaVersion, &ev.Payload,
	); err != nil {
		t.Fatal(err)
	}
	return ev
}

// fupSweepBudgetCase seeds stale states for the policies.schedule peak check.
func fupSweepBudgetCase(t *testing.T, size int) (*pgxpool.Pool, func(context.Context) (string, error), *budgetTrace) {
	base := dbtest.New(t)
	w := newFUPSweepWorld(t, base, 3)
	now := time.Now().UTC()
	w.activate(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	w.computeAll(now.Add(-time.Minute))
	w.activate(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	tr := &budgetTrace{}
	pool := budgetPool(t, base, max(1, size), tr)
	return pool, func(ctx context.Context) (string, error) {
		sweep, err := ScheduleFUPSweep(ctx, pool, FUPSweepInput{Limit: 64, Now: now})
		if err == nil && sweep.Queued != len(w.members) {
			t.Fatalf("budget sweep: %+v", sweep)
		}
		return "sweep", err
	}, tr
}
