//go:build integration

package billing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
)

// A Stripe event billing does not route is stored as its identity alone,
// while the digest still covers the bytes Stripe signed; a routed event keeps
// its object. Processing the stored identity acknowledges the event without a
// provider call.
func TestAT03_UnroutedStripeEventStoresOnlyItsIdentity(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	stripe, secret := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected provider call %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	s, err := NewService(f.s.Pool, stripe, f.s.Vault, f.s.Entitlements, TestConfig())
	if err != nil {
		t.Fatal(err)
	}
	stored := func(id string) (payload []byte, hash []byte, status string) {
		t.Helper()
		var encrypted []byte
		if err := s.Pool.QueryRow(ctx, `SELECT encrypted_payload,payload_hash,processing_status FROM inbox_events WHERE source='stripe' AND external_event_id=$1`, id).Scan(&encrypted, &hash, &status); err != nil {
			t.Fatal(err)
		}
		payload, err := s.Vault.Open(encrypted, aad("stripe", id))
		if err != nil {
			t.Fatal(err)
		}
		return payload, hash, status
	}

	raw := []byte(`{"id":"evt_unrouted","object":"event","api_version":"` + StripeAPIVersion + `","created":1,"data":{"object":{"id":"src_test","object":"source","customer":"cus_test","owner":{"name":"Test Owner"},"exp_month":12,"exp_year":2030},"previous_attributes":{"exp_month":11,"exp_year":2029}},"livemode":false,"pending_webhooks":1,"request":{"id":null,"idempotency_key":null},"type":"customer.source.updated"}`)
	first, err := s.Ingest(ctx, raw, signature(secret, raw, f.now))
	if err != nil || first.Duplicate {
		t.Fatal(first, err)
	}
	payload, hash, _ := stored("evt_unrouted")
	want := `{"id":"evt_unrouted","object":"event","api_version":"` + StripeAPIVersion + `","created":1,"livemode":false,"type":"customer.source.updated"}`
	if string(payload) != want {
		t.Fatalf("stored %s, want %s", payload, want)
	}
	if digest, _ := payloadHash(raw); !bytes.Equal(hash, digest) {
		t.Fatal("digest does not cover the signed bytes")
	}
	again, err := s.Ingest(ctx, raw, signature(secret, raw, f.now))
	if err != nil || !again.Duplicate || again.ID != first.ID {
		t.Fatalf("redelivery: %+v, %v", again, err)
	}
	if worked, err := s.ProcessOne(ctx); err != nil || !worked {
		t.Fatalf("process worked=%v err=%v", worked, err)
	}
	if _, _, status := stored("evt_unrouted"); status != "succeeded" {
		t.Fatalf("status %s", status)
	}
	changed := bytes.Replace(raw, []byte(`"exp_year":2030`), []byte(`"exp_year":2031`), 1)
	if _, err = s.Ingest(ctx, changed, signature(secret, changed, f.now)); !errors.Is(err, db.ErrIdempotencyConflict) {
		t.Fatalf("changed body under the same event ID: %v", err)
	}

	// Card data makes the minimized copy sort its members, which would swap
	// the two spellings of type; the stored identity keeps Stripe's order, so
	// the worker reads the same unrouted type.
	carded := []byte(`{"type":"invoice.paid","TYPE":"customer.source.updated","id":"evt_carded","livemode":false,"card":{"last4":"4242"}}`)
	if _, err = s.Ingest(ctx, carded, signature(secret, carded, f.now)); err != nil {
		t.Fatal(err)
	}
	if payload, _, _ := stored("evt_carded"); string(payload) != `{"type":"invoice.paid","TYPE":"customer.source.updated","id":"evt_carded","livemode":false}` {
		t.Fatalf("stored %s", payload)
	}
	if worked, err := s.ProcessOne(ctx); err != nil || !worked {
		t.Fatalf("process worked=%v err=%v", worked, err)
	}
	if _, _, status := stored("evt_carded"); status != "succeeded" {
		t.Fatalf("status %s", status)
	}

	routed := []byte(fmt.Sprintf(`{"id":"evt_routed","object":"event","api_version":%q,"created":1,"data":{"object":{"id":"in_test","object":"invoice","customer":"cus_test","parent":{"subscription_details":{"subscription":"sub_test"}}}},"livemode":false,"type":"invoice.payment_failed"}`, StripeAPIVersion))
	if _, err = s.Ingest(ctx, routed, signature(secret, routed, f.now)); err != nil {
		t.Fatal(err)
	}
	if payload, _, _ := stored("evt_routed"); !bytes.Equal(payload, routed) {
		t.Fatalf("routed event stored %s, want its original bytes", payload)
	}
}
