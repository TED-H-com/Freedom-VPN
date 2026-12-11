//go:build integration

package worker

import (
	"crypto/ed25519"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	memberscore "github.com/TED-H-com/Freedom-VPN/internal/members"
	"github.com/TED-H-com/Freedom-VPN/internal/members/httpadapter"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	usageledger "github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// catchUpRow is one recovery catch-up outbox row as the test sees it.
type catchUpRow struct {
	ID    uuid.UUID
	Type  string
	Run   string
	After string
}

func catchUpRows(t *testing.T, pool *pgxpool.Pool, recovery uuid.UUID) []catchUpRow {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT id, event_type, payload->>'run_id', coalesce(payload->>'after','')
		FROM outbox_events WHERE payload->>'recovery_id' = $1::text ORDER BY created_at, id`, recovery)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []catchUpRow
	for rows.Next() {
		var r catchUpRow
		if err := rows.Scan(&r.ID, &r.Type, &r.Run, &r.After); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func catchUpTypes(rows []catchUpRow) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Type)
	}
	return out
}

func catchUpDeliver(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `UPDATE outbox_events SET delivered_at = clock_timestamp() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

func catchUpDeadLetter(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `UPDATE outbox_events SET dead_lettered_at = clock_timestamp(), last_error_code = 'TEST_ONLY', available_at = 'infinity' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

func catchUpBeginRecovery(t *testing.T, pool *pgxpool.Pool) (*usageledger.Service, uuid.UUID) {
	t.Helper()
	var seed [ed25519.SeedSize]byte
	seed[0] = 7
	svc, err := usageledger.NewService(usageledger.Config{Pool: pool, LedgerEpochSigner: usageledger.NewLedgerEpochSigner("TEST ONLY epoch key", ed25519.NewKeyFromSeed(seed[:]))})
	if err != nil {
		t.Fatal(err)
	}
	state, err := svc.BeginRecovery(t.Context(), usageledger.RecoveryRequest{Actor: "TEST ONLY actor", Reason: "TEST ONLY restore", RestoredTo: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return svc, state.RecoveryID
}

func catchUpEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestRecoveryCatchUp_BillingThenMembers proves that while the usage ledger is
// reconciling under an open recovery record, the member schedule runs one full
// billing reconcile and then, only after every page of it is delivered, one
// full member sweep, both tagged with the recovery id (§17.4 step 5). Each
// step is enqueued once however often the schedule ticks, a run that ends in a
// dead letter is replaced by a fresh run, and nothing is enqueued outside a
// recovery.
func TestRecoveryCatchUp_BillingThenMembers(t *testing.T) {
	pool := dbtest.New(t)
	s := &membersruntime.Services{HTTP: httpadapter.Services{Members: &memberscore.Service{Pool: pool}}, ReconcileInterval: time.Hour, DeviceInterval: time.Hour}
	tick := func() {
		t.Helper()
		if err := scheduleRecoveryCatchUp(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	countTagged := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM outbox_events WHERE payload ? 'recovery_id'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Normal mode, and reconciling without a recovery record: nothing.
	tick()
	recoverySetMode(t, pool, "reconciling")
	tick()
	recoverySetMode(t, pool, "normal")
	if n := countTagged(); n != 0 {
		t.Fatalf("catch-up rows outside a recovery: %d", n)
	}

	_, rec := catchUpBeginRecovery(t, pool)

	// The schedule cycle that runs at worker start queues the billing run.
	if err := memberScheduleCycle(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	rows := catchUpRows(t, pool, rec)
	if got := catchUpTypes(rows); !catchUpEqual(got, []string{"billing.reconcile"}) {
		t.Fatalf("after the start cycle: %v, want one billing.reconcile", got)
	}
	tick()
	tick()
	rows = catchUpRows(t, pool, rec)
	if got := catchUpTypes(rows); !catchUpEqual(got, []string{"billing.reconcile"}) {
		t.Fatalf("after more ticks: %v, want still one billing.reconcile", got)
	}
	billing1 := rows[0]

	// The billing handler queues its next page before its first is delivered:
	// the run is still pending, so no member sweep yet.
	if err := enqueueMemberWork(t.Context(), s, "billing.reconcile", scheduledPage{Run: uuid.MustParse(billing1.Run), After: uuid.New(), Recovery: rec}); err != nil {
		t.Fatal(err)
	}
	catchUpDeliver(t, pool, billing1.ID)
	tick()
	rows = catchUpRows(t, pool, rec)
	if got := catchUpTypes(rows); !catchUpEqual(got, []string{"billing.reconcile", "billing.reconcile"}) {
		t.Fatalf("with a billing page pending: %v, want only the two billing pages", got)
	}

	// Last billing page delivered: one member sweep, however often it ticks.
	catchUpDeliver(t, pool, rows[1].ID)
	tick()
	tick()
	rows = catchUpRows(t, pool, rec)
	if got := catchUpTypes(rows); !catchUpEqual(got, []string{"billing.reconcile", "billing.reconcile", "members.reconcile"}) {
		t.Fatalf("after billing finished: %v, want one members.reconcile after it", got)
	}
	members1 := rows[2]

	// A member sweep that dead-letters is replaced by a new run.
	catchUpDeadLetter(t, pool, members1.ID)
	tick()
	tick()
	rows = catchUpRows(t, pool, rec)
	if got := catchUpTypes(rows); !catchUpEqual(got, []string{"billing.reconcile", "billing.reconcile", "members.reconcile", "members.reconcile"}) {
		t.Fatalf("after members dead letter: %v, want a second members.reconcile", got)
	}
	members2 := rows[3]
	if members2.Run == members1.Run || members2.After != uuid.Nil.String() {
		t.Fatalf("replacement run %q (after %q) must be a new run from the first member", members2.Run, members2.After)
	}

	// Both steps done: nothing more.
	catchUpDeliver(t, pool, members2.ID)
	tick()
	if n := len(catchUpRows(t, pool, rec)); n != 4 {
		t.Fatalf("after catch-up finished: %d rows, want 4", n)
	}

	// A new recovery starts its own catch-up; a dead-lettered billing run is
	// replaced before any member sweep is queued.
	svc2, rec2 := catchUpBeginRecovery(t, pool)
	tick()
	rows = catchUpRows(t, pool, rec2)
	if got := catchUpTypes(rows); !catchUpEqual(got, []string{"billing.reconcile"}) {
		t.Fatalf("second recovery: %v, want one billing.reconcile", got)
	}
	catchUpDeadLetter(t, pool, rows[0].ID)
	// Outside reconciling mode the schedule adds nothing, even for an open record.
	recoverySetMode(t, pool, "normal")
	tick()
	if got := catchUpTypes(catchUpRows(t, pool, rec2)); !catchUpEqual(got, []string{"billing.reconcile"}) {
		t.Fatalf("in normal mode with an open record: %v, want no new run", got)
	}
	recoverySetMode(t, pool, "reconciling")
	tick()
	rows = catchUpRows(t, pool, rec2)
	if got := catchUpTypes(rows); !catchUpEqual(got, []string{"billing.reconcile", "billing.reconcile"}) || rows[0].Run == rows[1].Run {
		t.Fatalf("after billing dead letter: %+v, want a second billing run", rows)
	}

	// Finish this catch-up too, then complete the recovery: the schedule stops
	// adding catch-up work.
	catchUpDeliver(t, pool, rows[1].ID)
	tick()
	rows = catchUpRows(t, pool, rec2)
	if got := catchUpTypes(rows); !catchUpEqual(got, []string{"billing.reconcile", "billing.reconcile", "members.reconcile"}) {
		t.Fatalf("second recovery after billing finished: %v", got)
	}
	// complete-recovery reads the same runs: it waits for the member sweep.
	err := svc2.CompleteRecovery(t.Context(), "TEST ONLY actor")
	if ae := (*apierr.Error)(nil); !errors.As(err, &ae) || ae.Code != apierr.StateConflict || ae.Details["waiting_for"] != "catch_up" ||
		!strings.Contains(ae.Message, "members.reconcile is running") {
		t.Fatalf("complete-recovery with the member sweep pending: %v, want a catch-up refusal", err)
	}
	catchUpDeliver(t, pool, rows[2].ID)
	if err := svc2.CompleteRecovery(t.Context(), "TEST ONLY actor"); err != nil {
		t.Fatal(err)
	}
	before := countTagged()
	tick()
	if n := countTagged(); n != before {
		t.Fatalf("catch-up rows after complete-recovery: %d, want %d", n, before)
	}
}
