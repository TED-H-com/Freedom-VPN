package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func subscriptionJSON(id, status string, live bool, items string, meta string) string {
	return fmt.Sprintf(`{"id":%q,"object":"subscription","customer":"test-customer-%s","status":%q,"created":1767225600,"cancel_at_period_end":false,"livemode":%t,"metadata":%s,"items":%s}`, id, id, status, live, meta, items)
}

const oneItem = `{"has_more":false,"data":[{"price":{"id":"test-price"},"quantity":1}]}`

// TestListSubscriptionsReadsEveryStatusAcrossPages checks that the full list
// asks for every status, follows starting_after, and maps the facts binding
// needs, including item shapes that binding refuses.
func TestListSubscriptionsReadsEveryStatusAcrossPages(t *testing.T) {
	var queries []string
	s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/subscriptions" {
			http.Error(w, "unexpected", http.StatusNotFound)
			return
		}
		queries = append(queries, r.URL.RawQuery)
		q := r.URL.Query()
		if q.Get("status") != "all" || q.Get("limit") != "100" {
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}
		switch q.Get("starting_after") {
		case "":
			fmt.Fprintf(w, `{"object":"list","has_more":true,"data":[%s,%s]}`,
				subscriptionJSON("test-sub-a", "active", false, oneItem, `{"fvpn_checkout_id":"0190c2a2-7a4e-7cc0-8000-000000000001"}`),
				subscriptionJSON("test-sub-b", "canceled", false, `{"has_more":false,"data":[{"price":{"id":"test-price"},"quantity":2}]}`, `{}`))
		case "test-sub-b":
			fmt.Fprintf(w, `{"object":"list","has_more":false,"data":[%s,%s]}`,
				subscriptionJSON("test-sub-c", "incomplete_expired", false, `{"has_more":true,"data":[{"price":{"id":"test-price"},"quantity":1}]}`, `{}`),
				subscriptionJSON("test-sub-d", "past_due", false, `{"has_more":false,"data":[]}`, `{}`))
		default:
			http.Error(w, "bad cursor", http.StatusBadRequest)
		}
	}))
	subs, err := s.ListSubscriptions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 {
		t.Fatalf("pages read = %d, want 2: %v", len(queries), queries)
	}
	want := []ProviderSubscription{
		{ID: "test-sub-a", CustomerID: "test-customer-test-sub-a", Status: "active", PriceID: "test-price", Created: time.Unix(1767225600, 0).UTC(), CheckoutRef: "0190c2a2-7a4e-7cc0-8000-000000000001", SingleItem: true},
		{ID: "test-sub-b", CustomerID: "test-customer-test-sub-b", Status: "canceled", PriceID: "test-price", Created: time.Unix(1767225600, 0).UTC()},
		{ID: "test-sub-c", CustomerID: "test-customer-test-sub-c", Status: "incomplete_expired", PriceID: "test-price", Created: time.Unix(1767225600, 0).UTC()},
		{ID: "test-sub-d", CustomerID: "test-customer-test-sub-d", Status: "past_due", Created: time.Unix(1767225600, 0).UTC()},
	}
	got, _ := json.Marshal(subs)
	exp, _ := json.Marshal(want)
	if string(got) != string(exp) {
		t.Fatalf("subscriptions:\n got %s\nwant %s", got, exp)
	}
}

// TestListSubscriptionsRefusesOtherModeAndProviderErrors checks that a
// subscription from the other mode, a duplicate ID or a provider error fails
// the whole list instead of returning part of it.
func TestListSubscriptionsRefusesOtherModeAndProviderErrors(t *testing.T) {
	for name, body := range map[string]string{
		"live subscription in test mode": fmt.Sprintf(`{"has_more":false,"data":[%s]}`, subscriptionJSON("test-sub-a", "active", true, oneItem, `{}`)),
		"missing status":                 fmt.Sprintf(`{"has_more":false,"data":[%s]}`, subscriptionJSON("test-sub-a", "", false, oneItem, `{}`)),
		"duplicate id":                   fmt.Sprintf(`{"has_more":false,"data":[%s,%s]}`, subscriptionJSON("test-sub-a", "active", false, oneItem, `{}`), subscriptionJSON("test-sub-a", "active", false, oneItem, `{}`)),
		"has more without data":          `{"has_more":true,"data":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, body)
			}))
			if subs, err := s.ListSubscriptions(context.Background()); err == nil {
				t.Fatalf("list accepted: %+v", subs)
			}
		})
	}
	s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"TEST ONLY"}}`, http.StatusUnauthorized)
	}))
	if _, err := s.ListSubscriptions(context.Background()); !errors.Is(err, ErrProvider) {
		t.Fatalf("provider error = %v, want ErrProvider", err)
	}
}
