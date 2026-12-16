//go:build integration

package httpadapter_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// BILL01: a member who already pays gets 409 STATE_CONFLICT from a new
// checkout, not a second hosted checkout, and the refusal writes no session,
// operation or audit row. The billing portal still opens.
func TestBILL01_SecondCheckoutWhileSubscribedConflictsHTTP(t *testing.T) {
	f := newFixture(t)
	member := f.login("TEST-member", "member")
	checkout, _ := f.checkout(member)
	f.pay(member, checkout, "TEST-paid", f.now.Add(24*time.Hour))
	const counts = `SELECT (SELECT count(*) FROM billing_sessions WHERE member_id=$1),(SELECT count(*) FROM operations WHERE kind='checkout.create'),(SELECT count(*) FROM audit_events WHERE action='billing.checkout')`
	var sessions, operations, audits int
	if err := f.pool.QueryRow(t.Context(), counts, member.id).Scan(&sessions, &operations, &audits); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"plan_id":%q,"return_url":"https://portal.example.invalid/billing/return"}`, f.plan)
	w := f.call(member, "POST", "/api/v1/member/checkout-sessions", body, map[string]string{"Idempotency-Key": uuid.NewString()})
	requireStatus(t, w, 409)
	if code := decode[apiErrorBody](t, w).Error.Code; code != "STATE_CONFLICT" {
		t.Fatalf("second checkout code %q", code)
	}
	var afterSessions, afterOperations, afterAudits int
	if err := f.pool.QueryRow(t.Context(), counts, member.id).Scan(&afterSessions, &afterOperations, &afterAudits); err != nil {
		t.Fatal(err)
	}
	if afterSessions != sessions || afterOperations != operations || afterAudits != audits {
		t.Fatalf("refused checkout wrote rows: sessions %d->%d, operations %d->%d, audits %d->%d", sessions, afterSessions, operations, afterOperations, audits, afterAudits)
	}
	w = f.call(member, "POST", "/api/v1/member/billing-portal-sessions", `{"return_url":"https://portal.example.invalid/billing/return"}`, map[string]string{"Idempotency-Key": uuid.NewString()})
	requireStatus(t, w, 201)
}
