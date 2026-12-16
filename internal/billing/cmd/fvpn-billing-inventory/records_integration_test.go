//go:build integration

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/google/uuid"
)

// TestReadRecordsAgainstSchema runs the records queries against the migrated
// schema: stored subscriptions, checkout intents with their plan price and
// member status, and customer mappings, only for the requested provider, and
// the active primary subscriptions of every provider. It then classifies a
// synthetic provider list with what it read: a member's second paid
// subscription is manual while the first is active (TestBILL01).
func TestReadRecordsAgainstSchema(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	open, closed, fresh, elsewhere := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	group, plan, revision := uuid.New(), uuid.New(), uuid.New()
	checkoutOpen, checkoutClosed, portal, otherProvider, checkoutFresh := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO members (id, status) VALUES ($1, 'pending_payment'), ($2, 'closed'), ($3, 'pending_payment'), ($4, 'pending_payment')`, []any{open, closed, fresh, elsewhere}},
		{`INSERT INTO member_groups (id, code, name) VALUES ($1, $2, 'TEST ONLY')`, []any{group, "inventory-" + group.String()[:8]}},
		{`INSERT INTO plans (id, code) VALUES ($1, $2)`, []any{plan, "inventory-" + plan.String()[:8]}},
		{`INSERT INTO plan_revisions (id, plan_id, revision, device_limit, exit_group_ids, provider, provider_price_ref, schema_version, payload)
			VALUES ($1, $2, 1, 3, $3, 'stripe', 'TEST-price', 1, '{}')`, []any{revision, plan, []uuid.UUID{group}}},
		{`INSERT INTO billing_sessions (id, member_id, provider, kind, plan_revision_id, return_url) VALUES
			($1, $5, 'stripe', 'checkout', $7, 'https://portal.example.invalid/billing/return'),
			($2, $6, 'stripe', 'checkout', $7, 'https://portal.example.invalid/billing/return'),
			($3, $5, 'stripe', 'portal', NULL, 'https://portal.example.invalid/billing/return'),
			($4, $5, 'fake', 'checkout', $7, 'https://portal.example.invalid/billing/return'),
			($8, $9, 'stripe', 'checkout', $7, 'https://portal.example.invalid/billing/return')`,
			[]any{checkoutOpen, checkoutClosed, portal, otherProvider, open, closed, revision, checkoutFresh, fresh}},
		{`INSERT INTO billing_customers (id, member_id, provider, external_customer_id) VALUES
			($1, $3, 'stripe', 'TEST-cus-open'), ($2, $3, 'fake', 'TEST-cus-fake')`, []any{uuid.New(), uuid.New(), open}},
		{`INSERT INTO subscriptions (id, member_id, provider, external_subscription_id, external_customer_id, plan_revision_id, provider_status, is_active) VALUES
			($1, $3, 'stripe', 'TEST-sub-stored', 'TEST-cus-open', $4, 'active', true),
			($2, $3, 'fake', 'TEST-sub-fake', 'TEST-cus-fake', $4, 'active', false),
			($5, $6, 'fake', 'TEST-sub-elsewhere', 'TEST-cus-elsewhere', $4, 'active', true)`, []any{uuid.New(), uuid.New(), open, revision, uuid.New(), elsewhere}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	recs, err := readRecords(ctx, pool, "stripe")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs.Subscriptions) != 1 || recs.Subscriptions["TEST-sub-stored"] != (stored{SubscriptionID: "TEST-sub-stored", MemberID: open.String(), CustomerID: "TEST-cus-open", Status: "active"}) {
		t.Fatalf("subscriptions = %+v", recs.Subscriptions)
	}
	if len(recs.Checkouts) != 3 {
		t.Fatalf("checkouts = %+v, want the three stripe checkout intents only", recs.Checkouts)
	}
	if c := recs.Checkouts[checkoutOpen]; c != (checkout{MemberID: open.String(), PriceID: "TEST-price", MemberStatus: "pending_payment"}) {
		t.Fatalf("open checkout = %+v", c)
	}
	if c := recs.Checkouts[checkoutClosed]; c.MemberStatus != "closed" {
		t.Fatalf("closed checkout = %+v", c)
	}
	if len(recs.Customers) != 1 || recs.Customers["TEST-cus-open"] != open.String() || recs.MemberCustomers[open.String()] != "TEST-cus-open" {
		t.Fatalf("customers = %+v / %+v", recs.Customers, recs.MemberCustomers)
	}
	if len(recs.ActivePrimary) != 2 || recs.ActivePrimary[open.String()] != "TEST-sub-stored" || recs.ActivePrimary[elsewhere.String()] != "TEST-sub-elsewhere" {
		t.Fatalf("active primary = %+v, want the active subscriptions of both providers", recs.ActivePrimary)
	}

	subs := []billing.ProviderSubscription{
		{ID: "TEST-sub-stored", CustomerID: "TEST-cus-open", Status: "active", PriceID: "TEST-price", SingleItem: true, CheckoutRef: checkoutOpen.String()},
		{ID: "TEST-sub-new", CustomerID: "TEST-cus-fresh", Status: "active", PriceID: "TEST-price", SingleItem: true, CheckoutRef: checkoutFresh.String()},
		{ID: "TEST-sub-second", CustomerID: "TEST-cus-open", Status: "active", PriceID: "TEST-price", SingleItem: true, CheckoutRef: checkoutOpen.String()},
		{ID: "TEST-sub-closed", CustomerID: "TEST-cus-closed", Status: "active", PriceID: "TEST-price", SingleItem: true, CheckoutRef: checkoutClosed.String()},
		{ID: "TEST-sub-unknown", CustomerID: "TEST-cus-unknown", Status: "active", PriceID: "TEST-price", SingleItem: true, CheckoutRef: uuid.NewString()},
	}
	got := classify(subs, recs, time.Time{}, time.Now().UTC())
	want := map[string]string{"TEST-sub-stored": actionExpected, "TEST-sub-new": actionReplay, "TEST-sub-second": actionManual, "TEST-sub-closed": actionManual, "TEST-sub-unknown": actionManual}
	for _, r := range got.Subscriptions {
		if want[r.SubscriptionID] != r.Action {
			t.Fatalf("%s = %s (%s), want %s", r.SubscriptionID, r.Action, r.Reason, want[r.SubscriptionID])
		}
		if r.SubscriptionID == "TEST-sub-second" && !strings.Contains(r.Reason, "another active subscription (TEST-sub-stored)") {
			t.Fatalf("second subscription reason = %q", r.Reason)
		}
	}
	if got.Summary.Expected != 1 || got.Summary.Replay != 1 || got.Summary.Manual != 3 {
		t.Fatalf("summary = %+v", got.Summary)
	}
}

// TestReadReceivedAgainstSchema runs the inbox query against the migrated
// schema: it maps the requested IDs the inbox holds for the requested provider
// only to their processing status, and asks nothing for an empty list.
func TestReadReceivedAgainstSchema(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	for _, row := range []struct{ source, id, status string }{
		{"stripe", "TEST-evt-delivered", "succeeded"}, {"stripe", billing.RecoveryEventID("TEST-evt-recovered"), "pending"}, {"fake", "TEST-evt-other-provider", "succeeded"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO inbox_events (id, source, external_event_id, payload_hash, encrypted_payload, event_type, processing_status)
			VALUES ($1, $2, $3, $4, '\x00', 'invoice.paid', $5)`, uuid.New(), row.source, row.id, make([]byte, 32), row.status); err != nil {
			t.Fatal(err)
		}
	}
	got, err := readReceived(ctx, pool, "stripe", []string{"TEST-evt-delivered", billing.RecoveryEventID("TEST-evt-delivered"),
		"TEST-evt-recovered", billing.RecoveryEventID("TEST-evt-recovered"), "TEST-evt-other-provider", "TEST-evt-missing"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"TEST-evt-delivered": "succeeded", billing.RecoveryEventID("TEST-evt-recovered"): "pending"}
	if len(got) != len(want) || got["TEST-evt-delivered"] != "succeeded" || got[billing.RecoveryEventID("TEST-evt-recovered")] != "pending" {
		t.Fatalf("received = %v, want %v", got, want)
	}
	if got, err := readReceived(ctx, nil, "stripe", nil); err != nil || len(got) != 0 {
		t.Fatalf("empty list = %v, %v", got, err)
	}
}

// TestReadPlansAgainstSchema runs the price check's plan read against the
// migrated schema: only the requested provider's active priced plans, with
// the configured price_ids narrowing what is offered.
func TestReadPlansAgainstSchema(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	payload := `{"display_name":{"zh-TW":"TEST ONLY"},"price":{"amount_minor":15000,"currency":"TWD","billing_interval":"month","provider":"stripe","provider_price_ref":"x"}}`
	plans := map[string]uuid.UUID{}
	for _, p := range []struct{ code, provider, price string }{
		{"prices-a-offered", "stripe", "TEST-price-a"},
		{"prices-b-outside", "stripe", "TEST-price-b"},
		{"prices-c-other", "fake", "TEST-price-c"},
	} {
		plan, revision := uuid.New(), uuid.New()
		plans[p.code] = plan
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO plans (id, code) VALUES ($1, $2)`, []any{plan, p.code}},
			{`INSERT INTO plan_revisions (id, plan_id, revision, device_limit, provider, provider_price_ref, schema_version, payload)
				VALUES ($1, $2, 1, 3, $3, $4, 1, $5)`, []any{revision, plan, p.provider, p.price, payload}},
			{`UPDATE plans SET resource_version = resource_version + 1, active_revision_id = $2 WHERE id = $1`, []any{plan, revision}},
		} {
			if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	set, err := readPlans(ctx, pool, "stripe", []string{"TEST-price-a", "TEST-price-unused"})
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Candidates) != 2 || set.Candidates[0].Plan.PlanId != plans["prices-a-offered"] || set.Candidates[0].Excluded != "" ||
		set.Candidates[0].Plan.Price.AmountMinor != 15000 || set.Candidates[1].Plan.Code != "prices-b-outside" || set.Candidates[1].Excluded == "" {
		t.Fatalf("plans = %+v", set.Candidates)
	}
	if len(set.PriceIDs) != 2 {
		t.Fatalf("price IDs = %v", set.PriceIDs)
	}
}
