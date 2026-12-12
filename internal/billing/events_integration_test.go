//go:build integration

package billing

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// TestQueueEventRecoverySyncsThroughTheInbox checks the recovery a
// post-restore event check queues: a missed event for a stored subscription
// is queued once under its synthetic ID, processing reads the subscription's
// current state, the provider's own late delivery of the same event is still
// stored and processed instead of conflicting, a customer-only event syncs the
// customer's subscriptions, and an event without routing is refused.
func TestQueueEventRecoverySyncsThroughTheInbox(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	missed := ProviderEvent{ID: "test-evt-missed", Type: "invoice.paid", Created: f.now, SubscriptionID: f.subscription.ID, CustomerID: f.subscription.CustomerID}

	queued, err := f.s.QueueEventRecovery(ctx, missed)
	if err != nil || queued.Duplicate || queued.ID == uuid.Nil {
		t.Fatalf("queue = %+v, %v", queued, err)
	}
	again, err := f.s.QueueEventRecovery(ctx, missed)
	if err != nil || !again.Duplicate || again.ID != queued.ID {
		t.Fatalf("second queue = %+v, %v; want a duplicate of %s", again, err, queued.ID)
	}
	var external, kind, ref string
	if err = f.s.Pool.QueryRow(ctx, `SELECT external_event_id,event_type,subscription_ref FROM inbox_events WHERE id=$1`, queued.ID).Scan(&external, &kind, &ref); err != nil {
		t.Fatal(err)
	}
	if external != "recovered:test-evt-missed" || external != RecoveryEventID(missed.ID) || kind != "reconciliation" || ref != f.subscription.ID {
		t.Fatalf("inbox row = %q %q %q", external, kind, ref)
	}
	var dispatches int
	if err = f.s.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type='billing.inbox_received' AND aggregate_id=$1`, queued.ID).Scan(&dispatches); err != nil || dispatches != 1 {
		t.Fatalf("dispatches = %d, %v; want one", dispatches, err)
	}
	if err = f.s.ProcessInbox(ctx, queued.ID); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = f.s.Pool.QueryRow(ctx, `SELECT provider_status FROM subscriptions WHERE id=$1`, f.sub).Scan(&status); err != nil || status != "active" {
		t.Fatalf("subscription status = %q, %v; want the provider's current active state", status, err)
	}

	// The provider's own delivery of the recovered event carries other bytes.
	late, err := json.Marshal(Event{ID: missed.ID, Type: missed.Type, SubscriptionID: missed.SubscriptionID})
	if err != nil {
		t.Fatal(err)
	}
	delivered, err := f.s.Ingest(ctx, late, f.fake.Sign(late))
	if err != nil || delivered.Duplicate || delivered.ID == queued.ID {
		t.Fatalf("late delivery = %+v, %v; want a new inbox row", delivered, err)
	}
	if err = f.s.ProcessInbox(ctx, delivered.ID); err != nil {
		t.Fatal(err)
	}

	refund, err := f.s.QueueEventRecovery(ctx, ProviderEvent{ID: "test-evt-refund", Type: "charge.refunded", Created: f.now, CustomerID: f.subscription.CustomerID})
	if err != nil || refund.Duplicate {
		t.Fatalf("customer-only queue = %+v, %v", refund, err)
	}
	if err = f.s.ProcessInbox(ctx, refund.ID); err != nil {
		t.Fatal(err)
	}
	var failed int
	if err = f.s.Pool.QueryRow(ctx, `SELECT count(*) FROM inbox_events WHERE processing_status<>'succeeded'`).Scan(&failed); err != nil || failed != 0 {
		t.Fatalf("inbox rows not succeeded = %d, %v", failed, err)
	}

	for name, e := range map[string]ProviderEvent{
		"no id":                   {Type: "invoice.paid", SubscriptionID: f.subscription.ID},
		"no routing":              {ID: "test-evt-none", Type: "invoice.paid"},
		"newline in subscription": {ID: "test-evt-bad", Type: "invoice.paid", SubscriptionID: "test\nsub"},
		"newline in customer":     {ID: "test-evt-bad", Type: "charge.refunded", CustomerID: "test\ncustomer"},
	} {
		if _, err := f.s.QueueEventRecovery(ctx, e); !errors.Is(err, ErrPayload) {
			t.Fatalf("%s: queue = %v, want ErrPayload", name, err)
		}
	}
}
