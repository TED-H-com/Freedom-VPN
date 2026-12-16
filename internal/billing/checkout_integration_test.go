//go:build integration

package billing

import (
	"context"
	"errors"
	"testing"
)

// A member whose primary subscription is still active cannot start a second
// checkout: the subscription it would create could never bind, so the member
// would only pay twice. The refusal leaves no session, operation or audit, and
// it lasts exactly as long as the subscription counts as active, including a
// canceled subscription whose paid period has not ended. Once nothing remains
// active, checkout opens again and the new subscription binds.
func TestBILL01_CheckoutRefusedWhileSubscriptionIsActive(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	refused := func(step string) {
		t.Helper()
		var sessions, operations, audits int
		if err := f.s.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM billing_sessions WHERE member_id=$1),(SELECT count(*) FROM operations WHERE kind='checkout.create'),(SELECT count(*) FROM audit_events WHERE action='billing.checkout')`, f.member).Scan(&sessions, &operations, &audits); err != nil {
			t.Fatal(err)
		}
		_, err := f.s.Checkout(ctx, command("member", f.member), f.plan, f.s.Config.ReturnURLs[0])
		if !errors.Is(err, ErrSubscribed) {
			t.Fatalf("%s: checkout err = %v, want ErrSubscribed", step, err)
		}
		var afterSessions, afterOperations, afterAudits int
		if err = f.s.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM billing_sessions WHERE member_id=$1),(SELECT count(*) FROM operations WHERE kind='checkout.create'),(SELECT count(*) FROM audit_events WHERE action='billing.checkout')`, f.member).Scan(&afterSessions, &afterOperations, &afterAudits); err != nil {
			t.Fatal(err)
		}
		if afterSessions != sessions || afterOperations != operations || afterAudits != audits {
			t.Fatalf("%s: refused checkout left sessions %d->%d operations %d->%d audits %d->%d", step, sessions, afterSessions, operations, afterOperations, audits, afterAudits)
		}
	}
	active := func(external string) bool {
		t.Helper()
		var v bool
		if err := f.s.Pool.QueryRow(ctx, `SELECT is_active FROM subscriptions WHERE provider='fake' AND external_subscription_id=$1`, external).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	// An incomplete first subscription is already active.
	refused("incomplete")

	f.deliver(t, Event{ID: "paid", Type: "invoice.paid", SubscriptionID: f.subscription.ID})
	if p := f.projection(t); p.State != "active" {
		t.Fatal(p.State)
	}
	refused("active")

	// Canceled, but the paid period is still running: the member keeps service
	// and the subscription stays active.
	f.subscription.Status = "canceled"
	f.fake.SetState(f.subscription, []Invoice{f.invoice})
	f.deliver(t, Event{ID: "canceled", Type: "customer.subscription.deleted", SubscriptionID: f.subscription.ID})
	if p := f.projection(t); !p.Allows(f.now) || !active(f.subscription.ID) {
		t.Fatal("canceled subscription lost its paid period", p.State)
	}
	refused("canceled with a paid period left")

	// A full refund removes the last service period, so nothing is active.
	f.invoice.Refunds = []Refund{{ID: "refund", AmountMinor: f.invoice.AmountMinor, Currency: f.invoice.Currency, Status: "succeeded"}}
	f.fake.SetState(f.subscription, []Invoice{f.invoice})
	f.deliver(t, Event{ID: "refunded", Type: "charge.refunded", CustomerID: f.subscription.CustomerID})
	if p := f.projection(t); p.Allows(f.now) || active(f.subscription.ID) {
		t.Fatal("refunded canceled subscription still active", p.State)
	}

	intent, err := f.s.Checkout(ctx, command("member", f.member), f.plan, f.s.Config.ReturnURLs[0])
	if err != nil {
		t.Fatal("checkout after the subscription ended", err)
	}
	second := Subscription{ID: "second-subscription", CustomerID: f.subscription.CustomerID, PriceID: f.subscription.PriceID, Status: "active", CheckoutID: intent.ID}
	invoice := f.invoice
	invoice.ID, invoice.SubscriptionID, invoice.Refunds = "second-invoice", second.ID, nil
	f.fake.SetState(second, []Invoice{invoice})
	f.deliver(t, Event{ID: "second-paid", Type: "invoice.paid", SubscriptionID: second.ID})
	if p := f.projection(t); p.State != "active" || !p.Allows(f.now) {
		t.Fatal("second subscription did not bind", p.State)
	}
	if active(f.subscription.ID) || !active(second.ID) {
		t.Fatal("active flags after the second subscription")
	}
	refused("second subscription active")
}
