//go:build integration

package dnsfeeds

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/policies"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// TestD054_CheckFetchesEachActiveFeedAndStoresNothing runs the threat feed
// check -check-connections makes. A draft revision is not fetched. An active
// one is fetched and judged as a refresh would judge it: against the approved
// digest while no good list is stored, then against the removal bound and the
// last good and approved lists once a refresh has stored one, and outside its
// approval period it is not fetched at all. Every run leaves the stored lists,
// the refresh state (including its lease), the audit log and the outbox as
// they were, and a database it cannot read is named in words.
func TestD054_CheckFetchesEachActiveFeedAndStoresNothing(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	now := time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC)
	body := "a.example.com\nb.example.com\nc.example.com\nd.example.com\n"
	client := localFeed(t, &body)
	var fetches int
	base := client.Transport
	client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		fetches++
		return base.RoundTrip(r)
	})
	payload := testPayload(body, now)
	payload.Attribution.SetNull()
	raw, _ := json.Marshal(payload)
	code := "test-feed"
	ps := policies.NewStore(pool, policies.WithClock(func() time.Time { return now }))
	actor := uuid.New()
	rev, err := ps.CreateRevision(ctx, policies.CreateRevisionInput{Code: &code, Type: api.PolicyTypeThreatFeed, SchemaVersion: 1, Payload: raw, Reason: "TEST ONLY feed", ActorID: actor})
	if err != nil {
		t.Fatal(err)
	}
	if checked, err := Check(ctx, pool, client, DefaultMaxRemovalPercent, now); err != nil || len(checked) != 0 || fetches != 0 {
		t.Fatalf("draft: %v %v, %d fetches", checked, err, fetches)
	}
	if _, err := ps.ActivateRevision(ctx, policies.ActivateRevisionInput{DefinitionID: rev.DefinitionID, RevisionID: rev.RevisionID, ExpectedVersion: "1", Reason: "TEST ONLY approve", ActorID: actor}); err != nil {
		t.Fatal(err)
	}
	stored := func() string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM dns_feed_contents)::text||' contents, '||(SELECT count(*) FROM audit_events)::text||' audit rows, '||(SELECT count(*) FROM outbox_events)::text||' events, state '||coalesce((SELECT string_agg(row_to_json(s)::text,';') FROM dns_feed_refresh_state s),'none')`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	check := func(t *testing.T, removal int, at time.Time, want string, fetched bool) {
		t.Helper()
		before, fetchesBefore := stored(), fetches
		checked, err := Check(ctx, pool, client, removal, at)
		if err != nil || len(checked) != 1 {
			t.Fatalf("Check = %v, %v; want one feed", checked, err)
		}
		if c := checked[0]; c.Revision != rev.RevisionID || c.FeedCode != code || c.Reason != want {
			t.Fatalf("checked %s %q, reason %q; want %s %q, reason %q", c.Revision, c.FeedCode, c.Reason, rev.RevisionID, code, want)
		}
		if got := fetches - fetchesBefore; (got == 1) != fetched || got > 1 {
			t.Fatalf("Check fetched the source %d times", got)
		}
		if after := stored(); after != before {
			t.Fatalf("Check changed what is stored:\nbefore %s\nafter  %s", before, after)
		}
	}

	check(t, DefaultMaxRemovalPercent, now, "", true)
	approved := body
	body = "wrong.example.com\n"
	check(t, DefaultMaxRemovalPercent, now, "content_mismatch", true)
	check(t, DefaultMaxRemovalPercent, payload.ValidUntil, "outside_validity", false)

	// Once a refresh has stored the approved list, changes are bounded.
	body = approved
	s, err := New(pool, Options{Client: client, Clock: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	event, _ := json.Marshal(map[string]string{"revision_id": rev.RevisionID.String()})
	if _, err := s.Handle(ctx, db.ClaimedEvent{OutboxEvent: db.OutboxEvent{ID: uuid.New(), EventType: EventRefresh, SchemaVersion: 1, Payload: event}}); err != nil {
		t.Fatal(err)
	}
	var lastGood *string
	if err := pool.QueryRow(ctx, `SELECT last_good_content FROM dns_feed_refresh_state WHERE feed_revision_id=$1`, rev.RevisionID).Scan(&lastGood); err != nil || lastGood == nil || *lastGood != digest(approved) {
		t.Fatalf("refresh stored %v, %v", lastGood, err)
	}
	body = "a.example.com\nb.example.com\nc.example.com\n"
	check(t, DefaultMaxRemovalPercent, now, "", true)
	check(t, 20, now, "delta_breach", true)
	body = "a.example.com\n"
	check(t, DefaultMaxRemovalPercent, now, "delta_breach", true)

	pool.Close()
	if _, err := Check(ctx, pool, client, DefaultMaxRemovalPercent, now); err == nil || err.Error() != "could not read the active threat feeds from the database" {
		t.Fatalf("closed pool: %v", err)
	}
}
