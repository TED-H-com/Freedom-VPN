package billing

import (
	"context"
	"net/url"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
)

// ProviderSubscription is one subscription in the provider's full list, with
// the facts the post-restore inventory compares with the restored rows. Binding
// a new subscription (bindSubscription) needs exactly one item of quantity one,
// a checkout reference in server-owned metadata and a customer ID.
type ProviderSubscription struct {
	ID                string    `json:"id"`
	CustomerID        string    `json:"customer_id"`
	Status            string    `json:"status"`
	PriceID           string    `json:"price_id,omitempty"`
	Created           time.Time `json:"created"`
	CancelAtPeriodEnd bool      `json:"cancel_at_period_end"`
	// CheckoutRef is the raw fvpn_checkout_id metadata; the caller parses it.
	CheckoutRef string `json:"checkout_ref,omitempty"`
	// SingleItem is true when the subscription has exactly one item of
	// quantity one and the provider returned the whole item list.
	SingleItem bool `json:"single_item"`
}

// maxSubscriptionPages bounds the full subscription list at 100,000
// subscriptions; a longer list fails with ErrAnomaly rather than being cut.
const maxSubscriptionPages = 1000

// ListSubscriptions reads every subscription of the configured account and
// mode, in every status, including canceled and incomplete ones. It only
// reads. A subscription from the other mode fails the whole list.
func (s *Stripe) ListSubscriptions(ctx context.Context) ([]ProviderSubscription, error) {
	type wire struct {
		ID, Customer, Status string
		Created              int64
		Cancel               bool `json:"cancel_at_period_end"`
		Live                 bool `json:"livemode"`
		Metadata             map[string]string
		Items                struct {
			HasMore bool `json:"has_more"`
			Data    []struct {
				Price    struct{ ID string }
				Quantity int
			}
		}
	}
	list, err := stripeListPages[wire](ctx, s, "/v1/subscriptions", url.Values{"status": {"all"}}, maxSubscriptionPages)
	if err != nil {
		return nil, err
	}
	out := make([]ProviderSubscription, 0, len(list))
	for _, w := range list {
		if w.Live != s.live {
			return nil, &ModeMismatch{Live: s.live}
		}
		if w.Status == "" {
			return nil, ErrAnomaly
		}
		p := ProviderSubscription{ID: w.ID, CustomerID: w.Customer, Status: w.Status, CancelAtPeriodEnd: w.Cancel,
			CheckoutRef: w.Metadata["fvpn_checkout_id"]}
		if w.Created > 0 {
			p.Created = time.Unix(w.Created, 0).UTC()
		}
		if len(w.Items.Data) > 0 {
			p.PriceID = w.Items.Data[0].Price.ID
		}
		p.SingleItem = !w.Items.HasMore && len(w.Items.Data) == 1 && w.Items.Data[0].Quantity == 1
		out = append(out, p)
	}
	return out, nil
}

// replayPrefix starts the ID of a synthetic event that QueueSubscriptionReplay
// queues; the subscription ID follows it.
const replayPrefix = "inventory:"

// QueueSubscriptionReplay durably queues one synthetic billing event for a
// provider subscription, for a subscription that a restored database does not
// hold. Processing it fetches the subscription's current state and binds it
// through the stored checkout intent its metadata names, exactly as a webhook
// for it would; without that proof processing records an anomaly and binds
// nothing. The event ID is stable per subscription, so queuing the same
// subscription again returns the existing inbox row with Duplicate set.
func (s *Service) QueueSubscriptionReplay(ctx context.Context, subscriptionID string) (IngestResult, error) {
	event := Event{ID: replayPrefix + subscriptionID, Type: "reconciliation", SubscriptionID: subscriptionID}
	if !validExternal(subscriptionID) || !validExternal(event.ID) {
		return IngestResult{}, ErrPayload
	}
	raw, err := canonjson.Marshal(event)
	if err != nil {
		return IngestResult{}, err
	}
	return s.insertInbox(ctx, event, raw, raw)
}
