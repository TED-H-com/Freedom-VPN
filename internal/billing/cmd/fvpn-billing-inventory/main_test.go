package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/google/uuid"
)

// TEST ONLY synthetic identifiers.
var (
	checkoutA    = uuid.MustParse("0190c2a2-7a4e-7cc0-8000-00000000000a")
	checkoutB    = uuid.MustParse("0190c2a2-7a4e-7cc0-8000-00000000000b")
	restorePoint = time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)
	before       = restorePoint.Add(-time.Hour)
	after        = restorePoint.Add(time.Hour)
	now          = restorePoint.Add(48 * time.Hour)
)

func sub(id, status string, ref uuid.UUID) billing.ProviderSubscription {
	p := billing.ProviderSubscription{ID: id, CustomerID: "TEST-cus-" + id, Status: status, PriceID: "TEST-price", Created: after, SingleItem: true}
	if ref != uuid.Nil {
		p.CheckoutRef = ref.String()
	}
	return p
}

func emptyRecords() records {
	return records{Subscriptions: map[string]stored{}, Checkouts: map[uuid.UUID]checkout{}, Customers: map[string]string{}, MemberCustomers: map[string]string{}, ActivePrimary: map[string]string{}}
}

func withCheckout() records {
	r := emptyRecords()
	r.Checkouts[checkoutA] = checkout{MemberID: "TEST-member-a", PriceID: "TEST-price", MemberStatus: "pending_payment"}
	return r
}

func TestClassifySubscriptions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		sub    billing.ProviderSubscription
		recs   func() records
		want   string
		record string
		member string
		reason string
	}{
		{name: "stored subscription", sub: sub("s", "active", checkoutA), recs: func() records {
			r := emptyRecords()
			r.Subscriptions["s"] = stored{SubscriptionID: "s", MemberID: "TEST-member-a", CustomerID: "TEST-cus-s", Status: "active"}
			return r
		}, want: actionExpected, record: "subscription", member: "TEST-member-a"},
		{name: "stored with another customer", sub: sub("s", "active", checkoutA), recs: func() records {
			r := emptyRecords()
			r.Subscriptions["s"] = stored{MemberID: "TEST-member-a", CustomerID: "TEST-cus-other", Status: "active"}
			return r
		}, want: actionReview, record: "subscription", reason: "another provider customer"},
		{name: "absent with stored checkout", sub: sub("s", "active", checkoutA), recs: withCheckout, want: actionReplay, record: "none", member: "TEST-member-a"},
		{name: "absent canceled with stored checkout", sub: sub("s", "canceled", checkoutA), recs: withCheckout, want: actionReplay, member: "TEST-member-a"},
		{name: "absent and never paid", sub: sub("s", "incomplete_expired", checkoutA), recs: withCheckout, want: actionReview, reason: "never completed"},
		{name: "absent without checkout metadata", sub: sub("s", "active", uuid.Nil), recs: withCheckout, want: actionManual, reason: "no fvpn_checkout_id"},
		{name: "absent with malformed checkout metadata", sub: func() billing.ProviderSubscription {
			p := sub("s", "active", uuid.Nil)
			p.CheckoutRef = "TEST-not-a-uuid"
			return p
		}(), recs: withCheckout, want: actionManual, reason: "not a checkout ID"},
		{name: "absent with checkout after the restore point", sub: sub("s", "active", checkoutB), recs: withCheckout, want: actionManual, reason: "not in the database"},
		{name: "absent with another price", sub: func() billing.ProviderSubscription {
			p := sub("s", "active", checkoutA)
			p.PriceID = "TEST-price-other"
			return p
		}(), recs: withCheckout, want: actionManual, member: "TEST-member-a", reason: "price differs"},
		{name: "absent with several items", sub: func() billing.ProviderSubscription {
			p := sub("s", "active", checkoutA)
			p.SingleItem = false
			return p
		}(), recs: withCheckout, want: actionManual, reason: "exactly one item"},
		{name: "absent without customer", sub: func() billing.ProviderSubscription {
			p := sub("s", "active", checkoutA)
			p.CustomerID = ""
			return p
		}(), recs: withCheckout, want: actionManual, reason: "no provider customer"},
		{name: "absent for a closed member", sub: sub("s", "active", checkoutA), recs: func() records {
			r := withCheckout()
			c := r.Checkouts[checkoutA]
			c.MemberStatus = "closed"
			r.Checkouts[checkoutA] = c
			return r
		}, want: actionManual, member: "TEST-member-a", reason: "closed"},
		{name: "absent with member mapped to another customer", sub: sub("s", "active", checkoutA), recs: func() records {
			r := withCheckout()
			r.MemberCustomers["TEST-member-a"] = "TEST-cus-other"
			r.Customers["TEST-cus-other"] = "TEST-member-a"
			return r
		}, want: actionManual, member: "TEST-member-a", reason: "another provider customer"},
		{name: "absent with customer mapped to another member", sub: sub("s", "active", checkoutA), recs: func() records {
			r := withCheckout()
			r.Customers["TEST-cus-s"] = "TEST-member-b"
			r.MemberCustomers["TEST-member-b"] = "TEST-cus-s"
			return r
		}, want: actionManual, member: "TEST-member-a", reason: "mapped to another member"},
		{name: "absent with customer mapped to the checkout's member", sub: sub("s", "active", checkoutA), recs: func() records {
			r := withCheckout()
			r.Customers["TEST-cus-s"] = "TEST-member-a"
			r.MemberCustomers["TEST-member-a"] = "TEST-cus-s"
			return r
		}, want: actionReplay, member: "TEST-member-a"},
		{name: "absent while the member has another active subscription", sub: sub("s", "active", checkoutA), recs: func() records {
			r := withCheckout()
			r.ActivePrimary["TEST-member-a"] = "s-first"
			return r
		}, want: actionManual, member: "TEST-member-a", reason: "another active subscription (s-first)"},
		{name: "absent while another member has an active subscription", sub: sub("s", "active", checkoutA), recs: func() records {
			r := withCheckout()
			r.ActivePrimary["TEST-member-b"] = "s-first"
			return r
		}, want: actionReplay, member: "TEST-member-a"},
		{name: "manual names the customer's member", sub: sub("s", "active", uuid.Nil), recs: func() records {
			r := emptyRecords()
			r.Customers["TEST-cus-s"] = "TEST-member-c"
			return r
		}, want: actionManual, member: "TEST-member-c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classify([]billing.ProviderSubscription{tc.sub}, tc.recs(), time.Time{}, now)
			if len(got.Subscriptions) != 1 {
				t.Fatalf("results = %+v", got.Subscriptions)
			}
			r := got.Subscriptions[0]
			if r.Action != tc.want {
				t.Fatalf("action = %s (%s), want %s", r.Action, r.Reason, tc.want)
			}
			if tc.record != "" && r.Record != tc.record {
				t.Fatalf("record = %s, want %s", r.Record, tc.record)
			}
			if tc.member != "" && r.MemberID != tc.member {
				t.Fatalf("member = %q, want %q", r.MemberID, tc.member)
			}
			if !strings.Contains(r.Reason, tc.reason) {
				t.Fatalf("reason %q does not contain %q", r.Reason, tc.reason)
			}
			if r.AfterRestorePoint != nil {
				t.Fatal("restore point marked without -restore-point")
			}
		})
	}
}

// TestClassifyStoredMissingAtProviderAndOrder checks the ordering, the restore
// point mark, the stored rows Stripe does not list and the summary counts.
func TestClassifyStoredMissingAtProviderAndOrder(t *testing.T) {
	recs := withCheckout()
	recs.Subscriptions["b-stored"] = stored{MemberID: "TEST-member-b", CustomerID: "TEST-cus-b-stored", Status: "active"}
	recs.Subscriptions["z-gone"] = stored{MemberID: "TEST-member-z", CustomerID: "TEST-cus-z", Status: "canceled"}
	recs.Subscriptions["y-gone"] = stored{MemberID: "TEST-member-y", CustomerID: "TEST-cus-y", Status: "active"}
	old := sub("b-stored", "active", uuid.Nil)
	old.Created = before
	subs := []billing.ProviderSubscription{sub("c-manual", "active", uuid.Nil), sub("a-replay", "trialing", checkoutA), old}
	got := classify(subs, recs, restorePoint, now)
	var ids, acts []string
	for _, r := range got.Subscriptions {
		ids = append(ids, r.SubscriptionID)
		acts = append(acts, r.Action)
	}
	if strings.Join(ids, ",") != "a-replay,b-stored,c-manual,y-gone,z-gone" {
		t.Fatalf("order = %v", ids)
	}
	if strings.Join(acts, ",") != "replay,expected,manual,review,review" {
		t.Fatalf("actions = %v", acts)
	}
	if a := got.Subscriptions[0].AfterRestorePoint; a == nil || !*a {
		t.Fatal("subscription created after the restore point is not marked")
	}
	if a := got.Subscriptions[1].AfterRestorePoint; a == nil || *a {
		t.Fatal("subscription created before the restore point is marked")
	}
	if r := got.Subscriptions[3]; r.Record != "subscription" || r.MemberID != "TEST-member-y" || !strings.Contains(r.Reason, "does not include it") {
		t.Fatalf("stored row Stripe does not list: %+v", r)
	}
	want := summary{ObservedAt: "2027-01-17T03:00:00Z", Provider: 3, Stored: 3, Expected: 1, Review: 2, Replay: 1, Manual: 1}
	if got.Summary != want {
		t.Fatalf("summary = %+v, want %+v", got.Summary, want)
	}
}

type fakeSource struct {
	subs     []billing.ProviderSubscription
	recs     records
	subsErr  error
	recsErr  error
	queueErr error
	failAt   map[string]error // a queue of this subscription or event ID fails with its error
	queued   *[]string
	seen     map[string]bool // subscriptions queued before, reported as duplicates

	events      []billing.ProviderEvent
	eventsErr   error
	since       *time.Time // the time ListEvents was asked for
	received    map[string]string
	receivedErr error
	asked       *[]string // inbox IDs Received was asked about

	plans     planSet
	plansErr  error
	prices    map[string]billing.ProviderPrice // a price absent here is missing at the provider
	priceErr  error
	priceRead *[]string // price IDs FetchPrice was asked for
}

func (f fakeSource) ListSubscriptions(context.Context) ([]billing.ProviderSubscription, error) {
	return f.subs, f.subsErr
}
func (f fakeSource) Records(context.Context) (records, error) { return f.recs, f.recsErr }
func (f fakeSource) QueueReplay(_ context.Context, id string) (billing.IngestResult, error) {
	if f.queued != nil {
		*f.queued = append(*f.queued, id)
	}
	if f.queueErr != nil {
		return billing.IngestResult{}, f.queueErr
	}
	if err := f.failAt[id]; err != nil {
		return billing.IngestResult{}, err
	}
	return billing.IngestResult{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(id)), Duplicate: f.seen[id]}, nil
}

func (f fakeSource) ListEvents(_ context.Context, since time.Time) ([]billing.ProviderEvent, error) {
	if f.since != nil {
		*f.since = since
	}
	return f.events, f.eventsErr
}
func (f fakeSource) Received(_ context.Context, ids []string) (map[string]string, error) {
	if f.asked != nil {
		*f.asked = append(*f.asked, ids...)
	}
	return f.received, f.receivedErr
}
func (f fakeSource) QueueEvent(_ context.Context, e billing.ProviderEvent) (billing.IngestResult, error) {
	if f.queued != nil {
		*f.queued = append(*f.queued, e.ID)
	}
	if f.queueErr != nil {
		return billing.IngestResult{}, f.queueErr
	}
	if err := f.failAt[e.ID]; err != nil {
		return billing.IngestResult{}, err
	}
	return billing.IngestResult{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(e.ID)), Duplicate: f.seen[e.ID]}, nil
}

func (f fakeSource) Plans(context.Context) (planSet, error) { return f.plans, f.plansErr }
func (f fakeSource) FetchPrice(_ context.Context, id string) (billing.ProviderPrice, error) {
	if f.priceRead != nil {
		*f.priceRead = append(*f.priceRead, id)
	}
	if f.priceErr != nil {
		return billing.ProviderPrice{}, f.priceErr
	}
	p, ok := f.prices[id]
	if !ok {
		return billing.ProviderPrice{}, billing.ErrNoSuchPrice
	}
	return p, nil
}

func openFake(f fakeSource, gotConfig *string) opener {
	return func(_ context.Context, configFile string, replay bool) (source, func(), error) {
		*gotConfig = configFile
		if replay {
			*gotConfig += " replay"
		}
		return f, func() {}, nil
	}
}

func TestRunWritesLinesAndExitStatus(t *testing.T) {
	var cfg string
	var out bytes.Buffer
	f := fakeSource{subs: []billing.ProviderSubscription{sub("a", "active", checkoutA), sub("b", "active", uuid.Nil)}, recs: withCheckout()}
	err := run(context.Background(), []string{"-config", "/etc/fvpn/control.json", "-restore-point", "2027-01-15T03:00:00Z"}, &out, openFake(f, &cfg))
	if !errors.Is(err, errFindings) {
		t.Fatalf("err = %v, want findings", err)
	}
	if cfg != "/etc/fvpn/control.json" {
		t.Fatalf("config = %q", cfg)
	}
	var lines []map[string]json.RawMessage
	sc := bufio.NewScanner(&out)
	for sc.Scan() {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		lines = append(lines, m)
	}
	if len(lines) != 3 || lines[0]["subscription"] == nil || lines[1]["subscription"] == nil || lines[2]["summary"] == nil {
		t.Fatalf("lines = %v", lines)
	}
	var first result
	if err := json.Unmarshal(lines[0]["subscription"], &first); err != nil {
		t.Fatal(err)
	}
	if first.SubscriptionID != "a" || first.Action != actionReplay || first.AfterRestorePoint == nil || !*first.AfterRestorePoint || first.CheckoutID != checkoutA.String() {
		t.Fatalf("first line = %+v", first)
	}
	var s summary
	if err := json.Unmarshal(lines[2]["summary"], &s); err != nil {
		t.Fatal(err)
	}
	if s.Replay != 1 || s.Manual != 1 || s.Provider != 2 {
		t.Fatalf("summary = %+v", s)
	}
}

func TestRunCleanInventory(t *testing.T) {
	var cfg string
	var out bytes.Buffer
	recs := emptyRecords()
	recs.Subscriptions["a"] = stored{MemberID: "TEST-member-a", CustomerID: "TEST-cus-a", Status: "active"}
	f := fakeSource{subs: []billing.ProviderSubscription{sub("a", "active", checkoutA), sub("b", "incomplete_expired", uuid.Nil)}, recs: recs}
	if err := run(context.Background(), []string{"-config", "c.json"}, &out, openFake(f, &cfg)); err != nil {
		t.Fatalf("err = %v, want nil for only expected and review lines\n%s", err, out.String())
	}
}

func TestRunUsageAndErrors(t *testing.T) {
	var cfg string
	for _, args := range [][]string{nil, {"-config"}, {"-config", "c.json", "extra"}, {"-config", "c.json", "-restore-point", "yesterday"}, {"-nope"}} {
		var u usageError
		if err := run(context.Background(), args, &bytes.Buffer{}, openFake(fakeSource{}, &cfg)); !errors.As(err, &u) {
			t.Fatalf("args %v: err = %v, want usage error", args, err)
		}
	}
	boom := errors.New("TEST ONLY failure")
	for _, f := range []fakeSource{{recsErr: boom, recs: emptyRecords()}, {subsErr: boom, recs: emptyRecords()}} {
		var out bytes.Buffer
		err := run(context.Background(), []string{"-config", "c.json"}, &out, openFake(f, &cfg))
		if !errors.Is(err, boom) || errors.Is(err, errFindings) {
			t.Fatalf("err = %v, want the source failure", err)
		}
		if out.Len() != 0 {
			t.Fatalf("output written after a failure: %s", out.String())
		}
	}
	openErr := func(context.Context, string, bool) (source, func(), error) { return nil, nil, boom }
	if err := run(context.Background(), []string{"-config", "c.json"}, &bytes.Buffer{}, openErr); !errors.Is(err, boom) {
		t.Fatalf("open failure = %v", err)
	}
}

// TestRunReplayQueuesOnlyReplayLines checks that -replay opens the source for
// replay, queues exactly the replay lines, reports each queue and a duplicate,
// and still exits 3 because nothing is bound until the worker runs.
func TestRunReplayQueuesOnlyReplayLines(t *testing.T) {
	recs := withCheckout()
	recs.Checkouts[checkoutB] = checkout{MemberID: "TEST-member-b", PriceID: "TEST-price", MemberStatus: "active"}
	recs.Subscriptions["d-stored"] = stored{MemberID: "TEST-member-d", CustomerID: "TEST-cus-d-stored", Status: "active"}
	var queued []string
	f := fakeSource{recs: recs, queued: &queued, seen: map[string]bool{"b-replay": true}, subs: []billing.ProviderSubscription{
		sub("a-replay", "active", checkoutA), sub("b-replay", "past_due", checkoutB), sub("c-manual", "active", uuid.Nil), sub("d-stored", "active", uuid.Nil),
	}}
	var cfg string
	var out bytes.Buffer
	err := run(context.Background(), []string{"-config", "c.json", "-replay"}, &out, openFake(f, &cfg))
	if !errors.Is(err, errFindings) {
		t.Fatalf("err = %v, want findings while replays are only queued", err)
	}
	if cfg != "c.json replay" {
		t.Fatalf("source opened as %q, want replay", cfg)
	}
	if strings.Join(queued, ",") != "a-replay,b-replay" {
		t.Fatalf("queued = %v", queued)
	}
	results := map[string]result{}
	var s summary
	sc := bufio.NewScanner(&out)
	for sc.Scan() {
		var line struct {
			Subscription *result  `json:"subscription"`
			Summary      *summary `json:"summary"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatal(err)
		}
		if line.Subscription != nil {
			results[line.Subscription.SubscriptionID] = *line.Subscription
		}
		if line.Summary != nil {
			s = *line.Summary
		}
	}
	if r := results["a-replay"]; !r.Queued || r.AlreadyQueued || r.InboxID == "" {
		t.Fatalf("a-replay = %+v", r)
	}
	if r := results["b-replay"]; !r.Queued || !r.AlreadyQueued {
		t.Fatalf("b-replay = %+v, want a duplicate queue", r)
	}
	if r := results["c-manual"]; r.Queued || r.InboxID != "" {
		t.Fatalf("manual line queued: %+v", r)
	}
	if r := results["d-stored"]; r.Queued {
		t.Fatalf("stored line queued: %+v", r)
	}
	if s.Queued != 2 || s.Replay != 2 || s.Manual != 1 || s.Expected != 1 {
		t.Fatalf("summary = %+v", s)
	}
}

// TestRunWithoutReplayQueuesNothing checks that the default run never queues.
func TestRunWithoutReplayQueuesNothing(t *testing.T) {
	var queued []string
	var cfg string
	f := fakeSource{recs: withCheckout(), queued: &queued, subs: []billing.ProviderSubscription{sub("a", "active", checkoutA)}}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-config", "c.json"}, &out, openFake(f, &cfg)); !errors.Is(err, errFindings) {
		t.Fatalf("err = %v", err)
	}
	if len(queued) != 0 || cfg != "c.json" || strings.Contains(out.String(), "queued") {
		t.Fatalf("queued %v, opened %q, output %s", queued, cfg, out.String())
	}
}

// TestRunReplayFailurePrintsNothing checks that a queue failure stops the run
// before any line is printed.
func TestRunReplayFailurePrintsNothing(t *testing.T) {
	boom := errors.New("TEST ONLY queue failure")
	var cfg string
	f := fakeSource{recs: withCheckout(), queueErr: boom, subs: []billing.ProviderSubscription{sub("a", "active", checkoutA)}}
	var out bytes.Buffer
	err := run(context.Background(), []string{"-config", "c.json", "-replay"}, &out, openFake(f, &cfg))
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "queue replay for a") {
		t.Fatalf("err = %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("output after a queue failure: %s", out.String())
	}
}

// TestRunHelp proves -h asks for the usage without opening the configuration
// or writing anything; main prints the usage on stderr and exits 0.
func TestRunHelp(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"-help"}, {"-config", "c.json", "-events", "-h"}} {
		var cfg string
		var out bytes.Buffer
		if err := run(context.Background(), args, &out, openFake(fakeSource{}, &cfg)); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("args %v: err = %v, want flag.ErrHelp", args, err)
		}
		if cfg != "" || out.Len() != 0 {
			t.Fatalf("args %v: opened %q, output %q", args, cfg, out.String())
		}
	}
}

// TestBILL01_InventorySaysWhyStripeRefused checks that a failed Stripe call
// reaches stderr in plain words with the status Stripe answered with, under
// the step that made it, and that each outcome keeps its exit status.
func TestBILL01_InventorySaysWhyStripeRefused(t *testing.T) {
	var cfg string
	plans := planSet{Candidates: []billing.CheckoutCandidate{candidate("basic", "TEST-price-basic", 15000, "")}}
	for _, tc := range []struct {
		name string
		args []string
		f    fakeSource
		want string
	}{
		{"subscriptions refused", nil, fakeSource{recs: emptyRecords(), subsErr: &billing.ProviderFailure{Status: 401}},
			"fvpn-billing-inventory: read Stripe subscriptions: Stripe did not accept the API key in api_key_file; it may have been deleted or replaced in the Stripe Dashboard, so write the account's current key to that file (HTTP 401)\n"},
		{"Stripe not reached", nil, fakeSource{recs: emptyRecords(), subsErr: &billing.ProviderFailure{}},
			"fvpn-billing-inventory: read Stripe subscriptions: no answer came from Stripe; check that this host can reach api.stripe.com over HTTPS and trusts its certificate (no answer)\n"},
		{"price from the other mode", []string{"-prices"}, fakeSource{plans: plans, priceErr: &billing.ModeMismatch{Live: true}},
			"fvpn-billing-inventory: read Stripe price TEST-price-basic for plan basic: Stripe answered with test-mode objects, but live_mode is true in the members configuration; the key in api_key_file is a test-mode key, so write a live-mode key to that file or set live_mode to false\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := run(context.Background(), append([]string{"-config", "c.json"}, tc.args...), &bytes.Buffer{}, openFake(tc.f, &cfg))
			var stderr bytes.Buffer
			if code := finish(&stderr, err); code != 1 || stderr.String() != tc.want {
				t.Fatalf("exit %d, stderr:\n%q\nwant exit 1 and\n%q", code, stderr.String(), tc.want)
			}
		})
	}
	for _, tc := range []struct {
		err   error
		code  int
		usage bool
	}{
		{nil, 0, false},
		{flag.ErrHelp, 0, true},
		{usageError{"-config is required"}, 2, true},
		{errFindings, 3, false},
		{errPriceFindings, 3, false},
	} {
		var stderr bytes.Buffer
		if code := finish(&stderr, tc.err); code != tc.code || strings.Contains(stderr.String(), usage) != tc.usage {
			t.Fatalf("%v: exit %d, stderr %q", tc.err, code, stderr.String())
		}
	}
}
