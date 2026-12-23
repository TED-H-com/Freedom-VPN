package billing

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
)

// ProviderEvent is one event in the provider's event list, with the routing
// facts post-restore event recovery needs. Recovery never takes a grant from
// the event body: processing a recovered event reads the subscription's
// current state from the provider, as processing any billing event does.
type ProviderEvent struct {
	ID             string    `json:"id"`
	Type           string    `json:"type"`
	Created        time.Time `json:"created"`
	SubscriptionID string    `json:"subscription_id,omitempty"`
	CustomerID     string    `json:"customer_id,omitempty"`
}

// EventRetention is how far back Stripe lists events. Events created earlier
// can no longer be listed.
const EventRetention = 30 * 24 * time.Hour

// recoveredTypes are the event types ParseEvent routes to a subscription or
// customer; the event list asks only for these.
var recoveredTypes = []string{"customer.subscription.*", "invoice.*", "checkout.session.completed", "charge.refunded"}

// maxEventPages bounds the event list at 100,000 events; a longer list fails
// with ErrAnomaly rather than being cut.
const maxEventPages = 1000

// ListEvents reads every event of the configured account and mode created at
// or after since whose type billing processing routes, oldest first. It only
// reads. An event from the other mode fails the whole list. Routing follows
// ParseEvent, and also reads an invoice's top-level subscription, because an
// event keeps the API version it was created with.
func (s *Stripe) ListEvents(ctx context.Context, since time.Time) ([]ProviderEvent, error) {
	type wire struct {
		ID, Type string
		Created  int64
		Live     bool `json:"livemode"`
		Data     struct {
			Object struct {
				ID, Customer, Subscription string
				Parent                     struct {
					SubscriptionDetails struct{ Subscription string } `json:"subscription_details"`
				}
			}
		}
	}
	values := url.Values{"created[gte]": {strconv.FormatInt(since.Unix(), 10)}}
	for _, t := range recoveredTypes {
		values.Add("types[]", t)
	}
	list, err := stripeListPages[wire](ctx, s, "/v1/events", values, maxEventPages)
	if err != nil {
		return nil, err
	}
	out := make([]ProviderEvent, 0, len(list))
	for _, w := range list {
		if w.Live != s.live {
			return nil, &ModeMismatch{Live: s.live}
		}
		if w.Type == "" || w.Created <= 0 {
			return nil, ErrPayload
		}
		o := w.Data.Object
		e := ProviderEvent{ID: w.ID, Type: w.Type, Created: time.Unix(w.Created, 0).UTC(), CustomerID: o.Customer}
		switch {
		case strings.HasPrefix(w.Type, "customer.subscription."):
			e.SubscriptionID = o.ID
		case strings.HasPrefix(w.Type, "invoice."):
			e.SubscriptionID = cmp.Or(o.Parent.SubscriptionDetails.Subscription, o.Subscription)
		case w.Type == "checkout.session.completed":
			e.SubscriptionID = o.Subscription
		}
		for _, id := range []string{e.SubscriptionID, e.CustomerID} {
			if id != "" && !validExternal(id) {
				return nil, ErrPayload
			}
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b ProviderEvent) int {
		return cmp.Or(a.Created.Compare(b.Created), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// recoveryPrefix starts the ID of a synthetic event that QueueEventRecovery
// queues; the provider event ID follows it.
const recoveryPrefix = "recovered:"

// RecoveryEventID is the inbox event ID QueueEventRecovery uses for a
// provider event.
func RecoveryEventID(providerEventID string) string { return recoveryPrefix + providerEventID }

// QueueEventRecovery durably queues one synthetic billing event for a
// provider event a restored inbox does not hold, through the same inbox and
// billing.inbox_received dispatch a webhook uses. It carries only the event's
// subscription and customer, so processing reads the subscription's current
// state exactly as the webhook's processing would have. The synthetic ID
// differs from the provider's event ID, so if the provider still delivers the
// event itself, that delivery is stored and processed as usual instead of
// conflicting with bytes the provider never sent. Queuing the same event again
// returns the existing inbox row with Duplicate set.
func (s *Service) QueueEventRecovery(ctx context.Context, e ProviderEvent) (IngestResult, error) {
	event := Event{ID: RecoveryEventID(e.ID), Type: "reconciliation", SubscriptionID: e.SubscriptionID, CustomerID: e.CustomerID}
	if !validExternal(e.ID) || !validExternal(event.ID) || (e.SubscriptionID == "" && e.CustomerID == "") {
		return IngestResult{}, ErrPayload
	}
	for _, id := range []string{e.SubscriptionID, e.CustomerID} {
		if id != "" && !validExternal(id) {
			return IngestResult{}, ErrPayload
		}
	}
	raw, err := canonjson.Marshal(event)
	if err != nil {
		return IngestResult{}, err
	}
	return s.insertInbox(ctx, event, raw, raw)
}
