package billing

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

// cardSeeds are Stripe-shaped events with card metadata in the places the
// minimizer removes it from.
var cardSeeds = []string{
	`{"id":"evt_1","type":"charge.refunded","data":{"object":{"id":"ch_1","payment_method_details":{"card":{"brand":"visa","last4":"4242"}}}}}`,
	`{"id":"evt_2","type":"invoice.paid","data":{"object":{"id":"in_1","source":{"object":"card","brand":"visa","exp_year":2030}}}}`,
	`{"id":"evt_3","type":"customer.subscription.updated","data":{"object":{"id":"sub_1","items":[{"price":{"unit_amount":500}}],"fingerprint":"abc"}}}`,
	`{"id":"evt_4","type":"invoice.paid","data":{"object":{"id":"in_2","amount_paid":1250}}}`,
}

// FuzzAT03_MinimizedPayloadHoldsNoCardData feeds the minimizer the bytes of a
// webhook body. When it keeps a payload, what it keeps is JSON in which no
// member, repeated or not, holds card metadata or a credential, and keeping it
// again changes nothing.
func FuzzAT03_MinimizedPayloadHoldsNoCardData(f *testing.F) {
	for _, seed := range cardSeeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		out, err := minimizePayload(raw)
		if err != nil {
			return
		}
		if !json.Valid(out) {
			t.Fatalf("kept a payload that is not JSON: %q", out)
		}
		if what := cardDataIn(out); what != "" {
			t.Fatalf("kept %s in %q", what, out)
		}
		again, err := minimizePayload(out)
		if err != nil || !bytes.Equal(again, out) {
			t.Fatalf("minimizing the kept payload again gave %q, %v", again, err)
		}
	})
}

// A repeated member is the one place a JSON decoder that keeps the last value
// shows the minimizer less than the stored bytes hold. Such a payload is
// refused, so card data in the first copy is never stored.
func TestAT03_RepeatedMemberCannotHideCardData(t *testing.T) {
	for _, raw := range []string{
		`{"id":"evt_1","data":{"object":{"card":{"brand":"visa","last4":"4242"}}},"data":{"object":{}}}`,
		`{"id":"evt_1","data":{"object":{"id":"ch_1","card_number":"4242424242424242","card_number":null}}}`,
		`{"id":"evt_1","data":{"object":{}}} {"card":{"last4":"4242"}}`,
	} {
		if out, err := minimizePayload([]byte(raw)); !errors.Is(err, ErrPayload) {
			t.Errorf("minimizePayload(%s) = %q, %v; want ErrPayload", raw, out, err)
		}
	}
	for _, seed := range cardSeeds {
		out, err := minimizePayload([]byte(seed))
		if err != nil {
			t.Fatalf("minimizePayload(%s): %v", seed, err)
		}
		if what := cardDataIn(out); what != "" {
			t.Fatalf("kept %s in %s", what, out)
		}
	}
}

// cardDataIn walks every member of every object in raw, repeated members
// included, and names the first one that holds card metadata or a credential.
func cardDataIn(raw []byte) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var walk func(depth int) string
	walk = func(depth int) string {
		tok, err := dec.Token()
		if err != nil || depth > 10000 {
			return "an unreadable value"
		}
		switch tok {
		case json.Delim('{'):
			for dec.More() {
				key, err := dec.Token()
				if err != nil {
					return "an unreadable member"
				}
				name, _ := key.(string)
				switch {
				case nameIn(name, "card", "payment_method_details", "last4", "fingerprint"):
					return "member " + name
				case nameIn(name, "card_number", "cvc", "cvv", "pan", "webhook_secret", "api_key", "authorization"):
					var v any
					if err := dec.Decode(&v); err != nil || v != nil {
						return "member " + name
					}
					continue
				case nameIn(name, "object"):
					// "object" names a card object when its value is "card",
					// and holds the event's own object in data.object, which
					// is walked like any other value.
					var v json.RawMessage
					if err := dec.Decode(&v); err != nil {
						return "an unreadable member"
					}
					var str string
					if json.Unmarshal(v, &str) == nil {
						if strings.EqualFold(str, "card") {
							return "a card object"
						}
						continue
					}
					if what := cardDataIn(v); what != "" {
						return what
					}
					continue
				}
				if what := walk(depth + 1); what != "" {
					return what
				}
			}
		case json.Delim('['):
			for dec.More() {
				if what := walk(depth + 1); what != "" {
					return what
				}
			}
		default:
			return ""
		}
		if _, err := dec.Token(); err != nil {
			return "an unclosed value"
		}
		return ""
	}
	if what := walk(0); what != "" {
		return what
	}
	if _, err := dec.Token(); err != io.EOF {
		return "a second value"
	}
	return ""
}

// The fuzz target found a card object whose "object" member was spelled in
// another case. The minimizer matches that name, and "number", in any case,
// as it already matched the names it removes.
func TestAT03_CardObjectMatchedInAnyCase(t *testing.T) {
	out, err := minimizePayload([]byte(`{"id":"evt_1","data":{"object":{"id":"ch_1","source":{"oBjeCt":"card","brand":"visa"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"data":{"object":{"id":"ch_1","source":null}},"id":"evt_1"}`; string(out) != want {
		t.Fatalf("minimized %s, want %s", out, want)
	}
	for _, raw := range []string{
		`{"id":"evt_1","data":{"object":{"source":{"OBJECT":"card","Number":"4242424242424242"}}}}`,
		`{"id":"evt_1","data":{"object":{"card":{"NUMBER":"4242424242424242"}}}}`,
	} {
		if out, err := minimizePayload([]byte(raw)); !errors.Is(err, ErrPayload) {
			t.Errorf("minimizePayload(%s) = %q, %v; want ErrPayload", raw, out, err)
		}
	}
}

// An independent review of the scrub found two more ways card details could be
// kept: a payload that was itself a card object, whose scrubbed form was
// discarded, and member names that match a card name only under Unicode case
// folding, such as "laſt4" with a long s.
func TestAT03_ReviewFoundCardDataKept(t *testing.T) {
	for _, raw := range []string{
		`{"object":"card","brand":"visa","exp_month":12,"exp_year":2030,"last4":"4242"}`,
		`[{"object":"card","exp_month":12}]`,
		`{"id":"evt_1","data":{"object":{"webhook_\u017fecret":"x"}}}`,
		`{"id":"evt_1","data":{"object":{"source":{"object":"CARD","Number":"4242424242424242"}}}}`,
		`null`,
	} {
		if out, err := minimizePayload([]byte(raw)); !errors.Is(err, ErrPayload) && cardDataIn(out) != "" {
			t.Errorf("minimizePayload(%s) = %s, %v; kept %s", raw, out, err, cardDataIn(out))
		}
	}
	for raw, want := range map[string]string{
		`{"id":"evt_1","data":{"object":{"id":"ch_1","payment_method_detail\u017f":{"card_present":{"exp_month":12}}}}}`: `{"data":{"object":{"id":"ch_1"}},"id":"evt_1"}`,
		`{"id":"evt_1","data":{"object":{"id":"pm_1","la\u017ft4":"4242","source":{"object":"Card"}}}}`:                  `{"data":{"object":{"id":"pm_1","source":null}},"id":"evt_1"}`,
	} {
		out, err := minimizePayload([]byte(raw))
		if err != nil || string(out) != want {
			t.Errorf("minimizePayload(%s) = %s, %v; want %s", raw, out, err, want)
		}
	}
	for _, raw := range []string{`{"object":"card","exp_month":12}`, `null`} {
		if out, err := minimizePayload([]byte(raw)); !errors.Is(err, ErrPayload) {
			t.Errorf("minimizePayload(%s) = %s, %v; want ErrPayload", raw, out, err)
		}
	}
}
