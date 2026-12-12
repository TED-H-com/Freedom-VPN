package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"
)

func eventJSON(id, typ string, created int64, live bool, object string) string {
	return fmt.Sprintf(`{"id":%q,"object":"event","type":%q,"created":%d,"livemode":%t,"pending_webhooks":0,"data":{"object":%s}}`, id, typ, created, live, object)
}

// TestListEventsAsksForRoutedTypesAcrossPages checks that the event list asks
// for events created at or after the given time, of the routed types only,
// follows starting_after, maps each type's subscription and customer the way
// ParseEvent does (an invoice also by its top-level subscription), and returns
// the events oldest first.
func TestListEventsAsksForRoutedTypesAcrossPages(t *testing.T) {
	since := time.Date(2027, 1, 12, 3, 0, 0, 0, time.UTC)
	var queries []string
	s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/events" {
			http.Error(w, "unexpected", http.StatusNotFound)
			return
		}
		queries = append(queries, r.URL.RawQuery)
		q := r.URL.Query()
		if q.Get("created[gte]") != "1799722800" || q.Get("limit") != "100" ||
			!slices.Equal(q["types[]"], []string{"customer.subscription.*", "invoice.*", "checkout.session.completed", "charge.refunded"}) {
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}
		switch q.Get("starting_after") {
		case "":
			fmt.Fprintf(w, `{"object":"list","has_more":true,"data":[%s,%s,%s]}`,
				eventJSON("test-evt-e", "charge.refunded", 1799730000, false, `{"id":"test-charge","object":"charge","customer":"test-customer-c"}`),
				eventJSON("test-evt-d", "checkout.session.completed", 1799729000, false, `{"id":"test-session","object":"checkout.session","customer":"test-customer-b","subscription":"test-sub-b"}`),
				eventJSON("test-evt-c", "invoice.paid", 1799728000, false, `{"id":"test-invoice-old","object":"invoice","customer":"test-customer-a","subscription":"test-sub-old"}`))
		case "test-evt-c":
			fmt.Fprintf(w, `{"object":"list","has_more":false,"data":[%s,%s,%s]}`,
				eventJSON("test-evt-b", "invoice.paid", 1799727000, false, `{"id":"test-invoice","object":"invoice","customer":"test-customer-a","parent":{"subscription_details":{"subscription":"test-sub-a"}}}`),
				eventJSON("test-evt-a2", "customer.subscription.updated", 1799726000, false, `{"id":"test-sub-a","object":"subscription","customer":"test-customer-a"}`),
				eventJSON("test-evt-a1", "customer.subscription.created", 1799726000, false, `{"id":"test-sub-a","object":"subscription","customer":null}`))
		default:
			http.Error(w, "bad cursor", http.StatusBadRequest)
		}
	}))
	events, err := s.ListEvents(context.Background(), since)
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 {
		t.Fatalf("pages read = %d, want 2: %v", len(queries), queries)
	}
	at := func(sec int64) time.Time { return time.Unix(sec, 0).UTC() }
	want := []ProviderEvent{
		{ID: "test-evt-a1", Type: "customer.subscription.created", Created: at(1799726000), SubscriptionID: "test-sub-a"},
		{ID: "test-evt-a2", Type: "customer.subscription.updated", Created: at(1799726000), SubscriptionID: "test-sub-a", CustomerID: "test-customer-a"},
		{ID: "test-evt-b", Type: "invoice.paid", Created: at(1799727000), SubscriptionID: "test-sub-a", CustomerID: "test-customer-a"},
		{ID: "test-evt-c", Type: "invoice.paid", Created: at(1799728000), SubscriptionID: "test-sub-old", CustomerID: "test-customer-a"},
		{ID: "test-evt-d", Type: "checkout.session.completed", Created: at(1799729000), SubscriptionID: "test-sub-b", CustomerID: "test-customer-b"},
		{ID: "test-evt-e", Type: "charge.refunded", Created: at(1799730000), CustomerID: "test-customer-c"},
	}
	got, _ := json.Marshal(events)
	exp, _ := json.Marshal(want)
	if string(got) != string(exp) {
		t.Fatalf("events:\n got %s\nwant %s", got, exp)
	}
}

// TestListEventsRefusesOtherModeAndBadEvents checks that an event from the
// other mode, a missing type or creation time, an unusable routing ID or a
// provider error fails the whole list instead of returning part of it.
func TestListEventsRefusesOtherModeAndBadEvents(t *testing.T) {
	sub := `{"id":"test-sub-a","object":"subscription","customer":"test-customer-a"}`
	for name, body := range map[string]string{
		"live event in test mode":  fmt.Sprintf(`{"has_more":false,"data":[%s]}`, eventJSON("test-evt-a", "customer.subscription.updated", 1799726000, true, sub)),
		"missing type":             fmt.Sprintf(`{"has_more":false,"data":[%s]}`, eventJSON("test-evt-a", "", 1799726000, false, sub)),
		"missing creation time":    fmt.Sprintf(`{"has_more":false,"data":[%s]}`, eventJSON("test-evt-a", "customer.subscription.updated", 0, false, sub)),
		"newline in subscription":  fmt.Sprintf(`{"has_more":false,"data":[%s]}`, eventJSON("test-evt-a", "customer.subscription.updated", 1799726000, false, `{"id":"test\nsub","customer":"test-customer-a"}`)),
		"expanded customer object": fmt.Sprintf(`{"has_more":false,"data":[%s]}`, eventJSON("test-evt-a", "customer.subscription.updated", 1799726000, false, `{"id":"test-sub-a","customer":{"id":"test-customer-a"}}`)),
		"duplicate id":             fmt.Sprintf(`{"has_more":false,"data":[%s,%s]}`, eventJSON("test-evt-a", "customer.subscription.updated", 1799726000, false, sub), eventJSON("test-evt-a", "customer.subscription.updated", 1799726000, false, sub)),
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, body)
			}))
			if events, err := s.ListEvents(context.Background(), time.Unix(1799722800, 0)); err == nil {
				t.Fatalf("list accepted: %+v", events)
			}
		})
	}
	s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"TEST ONLY"}}`, http.StatusUnauthorized)
	}))
	if _, err := s.ListEvents(context.Background(), time.Unix(1799722800, 0)); !errors.Is(err, ErrProvider) {
		t.Fatalf("provider error = %v, want ErrProvider", err)
	}
}
