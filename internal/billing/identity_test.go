package billing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

// An event billing does not route keeps only the members that identify it:
// none of the object's data, such as a card's expiry in previous_attributes,
// reaches storage.
func TestAT03_EventIdentityKeepsOnlyIdentifyingMembers(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{
			"customer.source.updated",
			`{"id":"evt_test","object":"event","api_version":"v","created":1,"data":{"object":{"id":"src_test","object":"source","exp_month":12,"exp_year":2030},"previous_attributes":{"exp_month":11,"exp_year":2029}},"livemode":false,"pending_webhooks":1,"request":{"id":null,"idempotency_key":null},"type":"customer.source.updated"}`,
			`{"id":"evt_test","object":"event","api_version":"v","created":1,"livemode":false,"type":"customer.source.updated"}`,
		},
		{
			// Names match as Go's decoder matches them, and order is kept, so
			// the copy the decoder reads last is still the one read last.
			"case variants",
			`{"ID":"evt_a","Data":{"object":{"exp_month":1}},"id":"evt_b","TYPE":"x.y","LiveMode":true}`,
			`{"ID":"evt_a","id":"evt_b","TYPE":"x.y","LiveMode":true}`,
		},
		{"no identity members", `{"data":{"object":{}}}`, `{}`},
		{
			// A member that identifies the event keeps only a plain value.
			"values of another kind",
			`{"id":"evt_a","object":{"exp_month":11},"Created":{"exp_year":2029},"type":["x"],"livemode":"true","api_version":1,"created":-1.5e3,"LIVEMODE":false}`,
			`{"id":"evt_a","created":-1.5e3,"LIVEMODE":false}`,
		},
	} {
		got, err := eventIdentity([]byte(tc.in))
		if err != nil || string(got) != tc.want {
			t.Fatalf("%s: got %s, %v; want %s", tc.name, got, err, tc.want)
		}
	}
	for _, in := range []string{`[]`, `"event"`, `null`, `{"id":`, ``} {
		if got, err := eventIdentity([]byte(in)); !errors.Is(err, ErrPayload) {
			t.Fatalf("%q: got %s, %v; want ErrPayload", in, got, err)
		}
	}
}

// Stripe marks the event types billing processes as routed, and parses an
// event it does not route from the identity Ingest keeps.
func TestAT03_StripeRoutesOnlyProcessedEventTypes(t *testing.T) {
	s, _ := stripeTest(t, nil)
	for _, tc := range []struct {
		kind   string
		routed bool
	}{
		{"invoice.paid", true}, {"invoice.payment_failed", true}, {"customer.subscription.updated", true},
		{"checkout.session.completed", true}, {"charge.refunded", true},
		{"customer.source.updated", false}, {"issuing_card.updated", false}, {"payment_method.attached", false}, {"charge.succeeded", false},
	} {
		raw := []byte(fmt.Sprintf(`{"id":"evt_test","object":"event","type":%q,"created":1,"api_version":%q,"livemode":false,"data":{"object":{"id":"obj_test","customer":"cus_test","card_present":{"exp_month":12}},"previous_attributes":{"exp_month":11}}}`, tc.kind, StripeAPIVersion))
		e, err := s.ParseEvent(raw)
		if err != nil || e.Routed != tc.routed {
			t.Fatalf("%s: routed=%v, %v; want routed=%v", tc.kind, e.Routed, err, tc.routed)
		}
		if tc.routed {
			continue
		}
		identity, err := eventIdentity(raw)
		if err != nil {
			t.Fatal(err)
		}
		again, err := s.ParseEvent(identity)
		if err != nil || again != e {
			t.Fatalf("%s: identity %s parses as %+v, %v; want %+v", tc.kind, identity, again, err, e)
		}
	}
	// The minimized copy of a payload that held card data has its members
	// sorted, so a type repeated in another case would swap which copy the
	// decoder reads. The identity comes from the signed bytes and keeps the
	// order Stripe sent.
	raw := []byte(`{"type":"invoice.paid","TYPE":"customer.source.updated","id":"evt_a","livemode":false,"card":{"last4":"4242"}}`)
	minimized, err := minimizePayload(raw)
	if err != nil || bytes.Equal(minimized, raw) {
		t.Fatalf("minimized %s, %v", minimized, err)
	}
	e, err := s.ParseEvent(raw)
	if err != nil || e.Routed || e.Type != "customer.source.updated" {
		t.Fatalf("%+v, %v", e, err)
	}
	identity, err := eventIdentity(raw)
	if err != nil || string(identity) != `{"type":"invoice.paid","TYPE":"customer.source.updated","id":"evt_a","livemode":false}` {
		t.Fatalf("identity %s, %v", identity, err)
	}
	if again, err := s.ParseEvent(identity); err != nil || again != e {
		t.Fatalf("identity parses as %+v, %v; want %+v", again, err, e)
	}
}

// Whatever the payload, the identity Ingest keeps is a JSON object of
// identifying members only, and keeping it again changes nothing.
func FuzzAT03_EventIdentityKeepsOnlyIdentity(f *testing.F) {
	f.Add([]byte(`{"id":"evt_test","object":"event","type":"customer.source.updated","data":{"previous_attributes":{"exp_month":11}},"livemode":false}`))
	f.Add([]byte(`{"ID":"a","Data":{},"id":"b","TYPE":"x"}`))
	f.Add([]byte(`[{"id":"a"}]`))
	f.Fuzz(func(t *testing.T, payload []byte) {
		identity, err := eventIdentity(payload)
		trimmed := bytes.TrimSpace(payload)
		if json.Valid(payload) && len(trimmed) > 0 && trimmed[0] == '{' && err != nil {
			t.Fatalf("object %q refused: %v", payload, err)
		}
		if err != nil {
			return
		}
		var members map[string]json.RawMessage
		if !json.Valid(identity) || json.Unmarshal(identity, &members) != nil {
			t.Fatalf("identity %q of %q is not a JSON object", identity, payload)
		}
		for name, value := range members {
			if !identityMember(name, value) {
				t.Fatalf("identity %q keeps member %q", identity, name)
			}
			if !json.Valid(value) || value[0] == '{' || value[0] == '[' {
				t.Fatalf("identity %q keeps %q with value %s", identity, name, value)
			}
		}
		if again, err := eventIdentity(identity); err != nil || !bytes.Equal(again, identity) {
			t.Fatalf("identity %q changes to %q, %v", identity, again, err)
		}
	})
}
