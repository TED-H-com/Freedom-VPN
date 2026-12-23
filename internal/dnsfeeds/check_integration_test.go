//go:build integration

package dnsfeeds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/dnspolicy"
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

// Check must release comparison lists between downloads, including when a
// source stalls. Use a real inventory larger than one metadata page.
func TestD054_CheckBoundsLiveSnapshots(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	const feeds = 33
	entries := make([]dnspolicy.SourceEntry, 7600)
	var body strings.Builder
	for i := range entries {
		domain := fmt.Sprintf("test%04d.example.invalid", i)
		entries[i] = dnspolicy.SourceEntry{Domain: domain, IncludeSubdomains: true}
		body.WriteString(domain + "\n")
	}
	data, err := json.Marshal(entries)
	if err != nil || len(data) < 450*1024 || len(data) > MaxEmbeddedFeedBytes {
		t.Fatalf("snapshot bytes %d: %v", len(data), err)
	}
	ps := policies.NewStore(pool, policies.WithClock(func() time.Time { return now }))
	actor := uuid.New()
	p := testPayload(body.String(), now)
	p.MaxSizeBytes = 1 << 20
	p.Attribution.SetNull()
	for i := range feeds {
		p.FeedCode = fmt.Sprintf("test-%03d", i)
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		rev, err := ps.CreateRevision(ctx, policies.CreateRevisionInput{Code: &p.FeedCode, Type: api.PolicyTypeThreatFeed, SchemaVersion: 1, Payload: raw, Reason: "TEST ONLY feed", ActorID: actor})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ps.ActivateRevision(ctx, policies.ActivateRevisionInput{DefinitionID: rev.DefinitionID, RevisionID: rev.RevisionID, ExpectedVersion: "1", Reason: "TEST ONLY approve", ActorID: actor}); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `WITH content AS (
			INSERT INTO dns_feed_contents(feed_revision_id,content_sha256,size_bytes,rule_count,entries,parse_metrics,fetched_at,kind)
			VALUES ($1,$2,$3,$4,$5,'{}',$6,'approved_snapshot')
			RETURNING feed_revision_id,content_sha256)
			INSERT INTO dns_feed_refresh_state(feed_revision_id,last_good_content)
			SELECT feed_revision_id,content_sha256 FROM content`, rev.RevisionID, p.ContentSha256, body.Len(), len(entries), data, now); err != nil {
			t.Fatal(err)
		}
	}
	state := func() string {
		t.Helper()
		var sum string
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM dns_feed_contents)::text||':'||string_agg(row_to_json(s)::text,',' ORDER BY feed_revision_id) FROM dns_feed_refresh_state s`).Scan(&sum); err != nil {
			t.Fatal(err)
		}
		return sum
	}
	before := state()
	live := func() uint64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	baseline := live()
	calls := 0
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 || calls == feeds {
			if pool.Stat().AcquiredConns() != 0 {
				t.Error("held database connection during fetch")
			}
			if heap := live(); heap > baseline+12<<20 {
				t.Errorf("download %d retains %d additional heap bytes", calls, heap-baseline)
			}
		}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
	})}
	result, err := Check(ctx, pool, client, DefaultMaxRemovalPercent, now)
	if err != nil || len(result) != feeds || calls != feeds {
		t.Fatalf("results %d, requests %d: %v", len(result), calls, err)
	}
	for i, c := range result {
		if c.FeedCode != fmt.Sprintf("test-%03d", i) || c.Reason != "http_status" || !strings.Contains(c.Words(), "HTTP status") {
			t.Fatalf("wrong report at %d", i)
		}
	}
	slow, cancel := context.WithCancel(ctx)
	defer cancel()
	client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		time.AfterFunc(50*time.Millisecond, cancel)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	if _, err := Check(slow, pool, client, DefaultMaxRemovalPercent, now); !errors.Is(err, context.Canceled) || calls != feeds+1 {
		t.Fatalf("cancellation: %v after %d calls", err, calls)
	}
	if state() != before {
		t.Error("check modified feed state")
	}
}

// Swapping codes across a page boundary must neither duplicate the first
// definition nor hide the last. Each definition stays active throughout.
func TestD054_CheckPaginatesAcrossRevisionActivation(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	ps := policies.NewStore(pool, policies.WithClock(func() time.Time { return now }))
	actor := uuid.New()
	type definition struct {
		id      uuid.UUID
		version string
	}
	revisions := map[uuid.UUID]uuid.UUID{}
	activate := func(d *definition, code string) {
		t.Helper()
		p := testPayload("example.invalid\n", now)
		p.FeedCode = code
		p.Attribution.SetNull()
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		input := policies.CreateRevisionInput{Type: api.PolicyTypeThreatFeed, SchemaVersion: 1, Payload: raw, Reason: "TEST ONLY feed", ActorID: actor}
		if d.id == uuid.Nil {
			input.Code = &code
			d.version = "1"
		} else {
			input.DefinitionID = &d.id
		}
		rev, err := ps.CreateRevision(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		active, err := ps.ActivateRevision(ctx, policies.ActivateRevisionInput{DefinitionID: rev.DefinitionID, RevisionID: rev.RevisionID, ExpectedVersion: d.version, Reason: "TEST ONLY approve", ActorID: actor})
		if err != nil {
			t.Fatal(err)
		}
		d.id = rev.DefinitionID
		d.version = active.ResourceVersion.String()
		revisions[rev.RevisionID] = d.id
	}
	defs := make([]definition, feedPageSize+1)
	for i := range defs {
		activate(&defs[i], fmt.Sprintf("test-%03d", i))
	}
	calls := 0
	client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			activate(&defs[0], "zzz-forward")
			activate(&defs[len(defs)-1], "aaa-back")
		}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
	})}
	report, err := Check(ctx, pool, client, DefaultMaxRemovalPercent, now)
	if err != nil || len(report) != len(defs) || calls != len(defs) {
		t.Fatalf("%d results, %d requests: %v", len(report), calls, err)
	}
	seen := map[uuid.UUID]bool{}
	for i, c := range report {
		if id := revisions[c.Revision]; id == uuid.Nil || seen[id] {
			t.Fatal("missing or duplicate feed definition after activation")
		} else {
			seen[id] = true
		}
		if i > 0 && report[i-1].FeedCode > c.FeedCode {
			t.Fatal("unordered feed report")
		}
	}
}
