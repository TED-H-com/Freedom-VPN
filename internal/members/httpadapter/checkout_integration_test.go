//go:build integration

package httpadapter_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// BILL01: a member who already pays gets 409 STATE_CONFLICT from a new
// checkout, not a second hosted checkout. The billing portal still opens.
func TestBILL01_SecondCheckoutWhileSubscribedConflictsHTTP(t *testing.T) {
	f := newFixture(t)
	member := f.login("TEST-member", "member")
	checkout, _ := f.checkout(member)
	f.pay(member, checkout, "TEST-paid", f.now.Add(24*time.Hour))
	var sessions int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM billing_sessions WHERE member_id=$1`, member.id).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"plan_id":%q,"return_url":"https://portal.example.invalid/billing/return"}`, f.plan)
	w := f.call(member, "POST", "/api/v1/member/checkout-sessions", body, map[string]string{"Idempotency-Key": uuid.NewString()})
	requireStatus(t, w, 409)
	if code := decode[apiErrorBody](t, w).Error.Code; code != "STATE_CONFLICT" {
		t.Fatalf("second checkout code %q", code)
	}
	var after int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM billing_sessions WHERE member_id=$1`, member.id).Scan(&after); err != nil || after != sessions {
		t.Fatal("refused checkout stored a session", sessions, after, err)
	}
	w = f.call(member, "POST", "/api/v1/member/billing-portal-sessions", `{"return_url":"https://portal.example.invalid/billing/return"}`, map[string]string{"Idempotency-Key": uuid.NewString()})
	requireStatus(t, w, 201)
}
