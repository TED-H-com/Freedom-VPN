//go:build integration

package billing

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestQueueSubscriptionReplayBindsThroughStoredCheckout checks the replay a
// post-restore inventory queues: a subscription absent from the database is
// bound to the member of the stored checkout intent its metadata names, a
// second queue of the same subscription is a duplicate, and a subscription
// without checkout proof is refused and stays unbound.
func TestQueueSubscriptionReplayBindsThroughStoredCheckout(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	member := uuid.New()
	if _, err := f.s.Pool.Exec(ctx, `INSERT INTO members(id) VALUES($1)`, member); err != nil {
		t.Fatal(err)
	}
	intent, err := f.s.Checkout(ctx, command("member", member), f.plan, f.s.Config.ReturnURLs[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.FulfillSession(ctx, intent.ID); err != nil {
		t.Fatal(err)
	}
	sub := Subscription{ID: "test-after-restore", CustomerID: "test-customer-after-restore", PriceID: "test-price", Status: "active", CheckoutID: intent.ID}
	invoice := f.invoice
	invoice.ID, invoice.SubscriptionID, invoice.CustomerID = "test-invoice-after-restore", sub.ID, sub.CustomerID
	f.fake.SetState(sub, []Invoice{invoice})

	queued, err := f.s.QueueSubscriptionReplay(ctx, sub.ID)
	if err != nil || queued.Duplicate || queued.ID == uuid.Nil {
		t.Fatalf("queue = %+v, %v", queued, err)
	}
	again, err := f.s.QueueSubscriptionReplay(ctx, sub.ID)
	if err != nil || !again.Duplicate || again.ID != queued.ID {
		t.Fatalf("second queue = %+v, %v; want a duplicate of %s", again, err, queued.ID)
	}
	var dispatches int
	if err = f.s.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type='billing.inbox_received' AND aggregate_id=$1`, queued.ID).Scan(&dispatches); err != nil || dispatches != 1 {
		t.Fatalf("dispatches = %d, %v; want one", dispatches, err)
	}
	if err = f.s.ProcessInbox(ctx, queued.ID); err != nil {
		t.Fatal(err)
	}
	var bound uuid.UUID
	var state, customer string
	if err = f.s.Pool.QueryRow(ctx, `SELECT s.member_id,e.state,c.external_customer_id FROM subscriptions s JOIN entitlements e ON e.member_id=s.member_id JOIN billing_customers c ON c.member_id=s.member_id AND c.provider=s.provider WHERE s.provider='fake' AND s.external_subscription_id=$1`, sub.ID).Scan(&bound, &state, &customer); err != nil {
		t.Fatal(err)
	}
	if bound != member || state != "active" || customer != sub.CustomerID {
		t.Fatalf("bound member %s state %s customer %s", bound, state, customer)
	}

	unproved := Subscription{ID: "test-unproved", CustomerID: "test-customer-unproved", PriceID: "test-price", Status: "active"}
	f.fake.SetState(unproved, nil)
	refused, err := f.s.QueueSubscriptionReplay(ctx, unproved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.ProcessInbox(ctx, refused.ID); !errors.Is(err, ErrAnomaly) {
		t.Fatalf("unproved replay = %v, want ErrAnomaly", err)
	}
	var rows int
	if err = f.s.Pool.QueryRow(ctx, `SELECT count(*) FROM subscriptions WHERE external_subscription_id=$1`, unproved.ID).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("unproved subscription rows = %d, %v", rows, err)
	}

	for _, id := range []string{"", "test\nnewline", strings.Repeat("x", 250)} {
		if _, err := f.s.QueueSubscriptionReplay(ctx, id); !errors.Is(err, ErrPayload) {
			t.Fatalf("queue %q = %v, want ErrPayload", id, err)
		}
	}
}
