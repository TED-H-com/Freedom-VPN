//go:build integration

package billing

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

// A checkout URL handed out before the member's subscription became active
// must stop working once it is: a subscription it created could never bind, so
// paying it would only charge the member twice. Once the subscription syncs,
// the worker asks the provider to expire every checkout the member could still
// pay and marks it ended. The paid session that created the subscription is
// marked ended without an audit row; each one actually expired gets one. A
// provider failure fails the inbox event, which closes them on retry. Until
// then, no URL is handed out again and a reserved checkout is never created at
// the provider.
func TestBILL01_OlderCheckoutClosesOnceSubscribed(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	member := uuid.New()
	if _, err := f.s.Pool.Exec(ctx, `INSERT INTO members(id) VALUES($1)`, member); err != nil {
		t.Fatal(err)
	}
	returnURL := f.s.Config.ReturnURLs[0]
	first, err := f.s.Checkout(ctx, command("member", member), f.plan, returnURL)
	if err != nil {
		t.Fatal(err)
	}
	secondCommand := command("member", member)
	second, err := f.s.Checkout(ctx, secondCommand, f.plan, returnURL)
	if err != nil || second.ID == first.ID || second.CheckoutURL == "" {
		t.Fatal("second checkout", second, err)
	}
	reserved, err := f.s.ReserveCheckout(ctx, command("member", member), f.plan, returnURL)
	if err != nil {
		t.Fatal(err)
	}
	external := func(id uuid.UUID) string {
		t.Helper()
		var v *string
		if err := f.s.Pool.QueryRow(ctx, `SELECT external_session_id FROM billing_sessions WHERE id=$1`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		if v == nil {
			return ""
		}
		return *v
	}
	payable := func(id uuid.UUID) bool {
		t.Helper()
		var v bool
		if err := f.s.Pool.QueryRow(ctx, `SELECT expires_at>clock_timestamp() FROM billing_sessions WHERE id=$1`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	closedAudits := func() []string {
		t.Helper()
		rows, err := f.s.Pool.Query(ctx, `SELECT after_diff->>'session_id' FROM audit_events WHERE action='billing.checkout_closed' ORDER BY occurred_at,id`)
		if err != nil {
			t.Fatal(err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	firstExternal, secondExternal := external(first.ID), external(second.ID)
	if firstExternal == "" || secondExternal == "" || external(reserved.ID) != "" {
		t.Fatal("provider sessions before the subscription", firstExternal, secondExternal)
	}

	// The member pays the first checkout. The provider is down when the worker
	// tries to expire the second one.
	sub := Subscription{ID: "first-subscription", CustomerID: "new-customer", PriceID: "test-price", Status: "active", CheckoutID: first.ID}
	invoice := f.invoice
	invoice.ID, invoice.SubscriptionID, invoice.CustomerID = "first-invoice", sub.ID, sub.CustomerID
	f.fake.SetState(sub, []Invoice{invoice})
	f.fake.FailExpire(ErrProvider)
	raw, err := json.Marshal(Event{ID: "first-paid", Type: "invoice.paid", SubscriptionID: sub.ID})
	if err != nil {
		t.Fatal(err)
	}
	ingested, err := f.s.Ingest(ctx, raw, f.fake.Sign(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.ProcessInbox(ctx, ingested.ID); !errors.Is(err, ErrProvider) {
		t.Fatal("expire failure did not fail the event", err)
	}
	var state string
	if err = f.s.Pool.QueryRow(ctx, `SELECT state FROM entitlements WHERE member_id=$1`, member).Scan(&state); err != nil || state != "active" {
		t.Fatal("subscription sync did not commit before the expire pass", state, err)
	}
	if !payable(second.ID) || f.fake.CheckoutEnded(secondExternal) != "" {
		t.Fatal("second checkout closed although the provider failed")
	}
	// Even before the retry, the open URL is never handed out again: not to a
	// read of the session and not to a replay of the request that created it.
	if _, err = f.s.SessionResult(ctx, secondCommand.Actor, second.ID); !errors.Is(err, ErrSubscribed) {
		t.Fatal("session result after subscribing", err)
	}
	if _, err = f.s.Checkout(ctx, secondCommand, f.plan, returnURL); !errors.Is(err, ErrSubscribed) {
		t.Fatal("checkout replay after subscribing", err)
	}

	f.fake.FailExpire(nil)
	if err = f.s.ProcessInbox(ctx, ingested.ID); err != nil {
		t.Fatal("retry", err)
	}
	if got := f.fake.CheckoutEnded(firstExternal); got != CheckoutComplete {
		t.Fatal("paid checkout", got)
	}
	if got := f.fake.CheckoutEnded(secondExternal); got != CheckoutExpired {
		t.Fatal("second checkout at the provider", got)
	}
	if payable(first.ID) || payable(second.ID) {
		t.Fatal("ended checkouts still listed as payable")
	}
	if got := closedAudits(); len(got) != 1 || got[0] != second.ID.String() {
		t.Fatal("closed checkout audits", got)
	}

	// A later event finds nothing left to close.
	f.deliver(t, Event{ID: "first-paid-again", Type: "invoice.paid", SubscriptionID: sub.ID})
	if got := closedAudits(); len(got) != 1 {
		t.Fatal("closed checkout audits after a later event", got)
	}

	// The reserved checkout is refused before any provider session exists.
	if err = f.s.FulfillSession(ctx, reserved.ID); !errors.Is(err, ErrSubscribed) {
		t.Fatal("reserved checkout fulfilled after subscribing", err)
	}
	var fulfillment, step string
	if err = f.s.Pool.QueryRow(ctx, `SELECT s.fulfillment_state,o.steps->'provider'->>'status' FROM billing_sessions s JOIN operations o ON o.id=s.operation_id WHERE s.id=$1`, reserved.ID).Scan(&fulfillment, &step); err != nil {
		t.Fatal(err)
	}
	if external(reserved.ID) != "" || fulfillment != "failed" || step != "failed" {
		t.Fatal("reserved checkout after refusal", external(reserved.ID), fulfillment, step)
	}
}
