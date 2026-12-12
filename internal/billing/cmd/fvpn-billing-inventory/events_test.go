package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
)

func fixClock(t *testing.T, at time.Time) {
	t.Helper()
	old := clock
	clock = func() time.Time { return at }
	t.Cleanup(func() { clock = old })
}

func ev(id, typ string, sub, customer string) billing.ProviderEvent {
	return billing.ProviderEvent{ID: id, Type: typ, Created: after, SubscriptionID: sub, CustomerID: customer}
}

// storedSubscription is a records set with one stored subscription.
func storedSubscription() records {
	r := emptyRecords()
	r.Subscriptions["TEST-sub-stored"] = stored{MemberID: "TEST-member-a", CustomerID: "TEST-cus-stored", Status: "active"}
	return r
}

// missedEvents covers each mark: received and processed under its own ID or
// its recovery ID, received but not processed, and absent with each kind of
// routing.
func missedEvents() []billing.ProviderEvent {
	return []billing.ProviderEvent{
		ev("TEST-evt-1", "invoice.paid", "TEST-sub-stored", "TEST-cus-stored"),
		ev("TEST-evt-2", "customer.subscription.updated", "TEST-sub-stored", "TEST-cus-stored"),
		ev("TEST-evt-3", "invoice.payment_failed", "TEST-sub-stored", "TEST-cus-stored"),
		ev("TEST-evt-4", "customer.subscription.created", "TEST-sub-new", "TEST-cus-new"),
		ev("TEST-evt-5", "charge.refunded", "", "TEST-cus-stored"),
		ev("TEST-evt-6", "charge.refunded", "", "TEST-cus-unknown"),
		ev("TEST-evt-7", "invoice.paid", "", ""),
		ev("TEST-evt-8", "invoice.paid", "TEST-sub-stored", "TEST-cus-stored"),
	}
}

func receivedSome() map[string]string {
	return map[string]string{"TEST-evt-1": "succeeded", billing.RecoveryEventID("TEST-evt-2"): "succeeded", "TEST-evt-8": "failed"}
}

func TestClassifyEvents(t *testing.T) {
	got := classifyEvents(missedEvents(), storedSubscription(), receivedSome())
	want := []struct{ id, inbox, action, reason string }{
		{"TEST-evt-1", inboxEvent, actionExpected, "processed"},
		{"TEST-evt-2", inboxRecovered, actionExpected, "processed"},
		{"TEST-evt-3", inboxNone, actionReplay, "its subscription is stored"},
		{"TEST-evt-4", inboxNone, actionReview, "subscription inventory"},
		{"TEST-evt-5", inboxNone, actionReplay, "its customer has stored subscriptions"},
		{"TEST-evt-6", inboxNone, actionReview, "no stored subscription"},
		{"TEST-evt-7", inboxNone, actionReview, "names no subscription or customer"},
		{"TEST-evt-8", inboxEvent, actionPending, "has not succeeded"},
	}
	if len(got.Events) != len(want) {
		t.Fatalf("events = %+v", got.Events)
	}
	for i, w := range want {
		r := got.Events[i]
		if r.EventID != w.id || r.Inbox != w.inbox || r.Action != w.action || !strings.Contains(r.Reason, w.reason) {
			t.Fatalf("line %d = %+v, want %+v", i, r, w)
		}
	}
	if got.Events[7].InboxStatus != "failed" || got.Events[0].InboxStatus != "succeeded" || got.Events[2].InboxStatus != "" {
		t.Fatalf("inbox status = %+v", got.Events)
	}
	if s := got.Summary; s.Provider != 8 || s.Expected != 2 || s.Pending != 1 || s.Replay != 2 || s.Review != 3 {
		t.Fatalf("summary = %+v", s)
	}
}

func eventLines(t *testing.T, out *bytes.Buffer) ([]eventResult, eventSummary) {
	t.Helper()
	var lines []eventResult
	var s eventSummary
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		var line struct {
			Event   *eventResult  `json:"event"`
			Summary *eventSummary `json:"summary"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		switch {
		case line.Event != nil:
			lines = append(lines, *line.Event)
		case line.Summary != nil:
			s = *line.Summary
		default:
			t.Fatalf("unexpected line %q", sc.Text())
		}
	}
	return lines, s
}

// TestRunEventsQueuesOnlyReplayLines checks that -events -replay lists from
// three days before the restore point, asks the inbox for each event's own and
// recovery IDs, queues exactly the replay lines, reports a duplicate queue, and
// exits 3 because the queued events are not processed yet.
func TestRunEventsQueuesOnlyReplayLines(t *testing.T) {
	fixClock(t, now)
	var since time.Time
	var asked, queued []string
	var cfg string
	f := fakeSource{recs: storedSubscription(), events: missedEvents(), received: receivedSome(), since: &since, asked: &asked,
		queued: &queued, seen: map[string]bool{"TEST-evt-5": true}}
	var out bytes.Buffer
	err := run(context.Background(), []string{"-config", "c.json", "-restore-point", "2027-01-15T03:00:00Z", "-events", "-replay"}, &out, openFake(f, &cfg))
	if !errors.Is(err, errEventFindings) {
		t.Fatalf("err = %v, want event findings", err)
	}
	if cfg != "c.json replay" {
		t.Fatalf("source opened as %q, want replay", cfg)
	}
	if !since.Equal(restorePoint.Add(-72 * time.Hour)) {
		t.Fatalf("listed from %s, want three days before the restore point", since)
	}
	if len(asked) != 16 || asked[0] != "TEST-evt-1" || asked[1] != "recovered:TEST-evt-1" {
		t.Fatalf("inbox asked about %v", asked)
	}
	if strings.Join(queued, ",") != "TEST-evt-3,TEST-evt-5" {
		t.Fatalf("queued = %v", queued)
	}
	lines, s := eventLines(t, &out)
	if len(lines) != 8 {
		t.Fatalf("lines = %+v", lines)
	}
	if r := lines[2]; !r.Queued || r.AlreadyQueued || r.InboxID == "" || r.Created != stamp(after) || r.SubscriptionID != "TEST-sub-stored" {
		t.Fatalf("TEST-evt-3 = %+v", r)
	}
	if r := lines[4]; !r.Queued || !r.AlreadyQueued {
		t.Fatalf("TEST-evt-5 = %+v, want a duplicate queue", r)
	}
	for _, i := range []int{0, 1, 3, 5, 6, 7} {
		if lines[i].Queued || lines[i].InboxID != "" {
			t.Fatalf("line %d queued: %+v", i, lines[i])
		}
	}
	if s.Queued != 2 || s.Replay != 2 || s.Expected != 2 || s.Pending != 1 || s.Review != 3 || s.Provider != 8 ||
		s.RestorePoint != "2027-01-15T03:00:00Z" || s.ListedFrom != "2027-01-12T03:00:00Z" || s.ObservedAt != stamp(now) {
		t.Fatalf("summary = %+v", s)
	}
}

// TestRunEventsWithoutReplayQueuesNothing checks that the default run opens
// the source read-only, queues nothing, and exits 0 when nothing is marked
// replay.
func TestRunEventsWithoutReplayQueuesNothing(t *testing.T) {
	fixClock(t, now)
	var queued []string
	var cfg string
	f := fakeSource{recs: storedSubscription(), events: missedEvents(), received: receivedSome(), queued: &queued}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-config", "c.json", "-restore-point", "2027-01-15T03:00:00Z", "-events"}, &out, openFake(f, &cfg)); !errors.Is(err, errEventFindings) {
		t.Fatalf("err = %v", err)
	}
	if len(queued) != 0 || cfg != "c.json" || strings.Contains(out.String(), `"queued":`) {
		t.Fatalf("queued %v, opened %q, output %s", queued, cfg, out.String())
	}
	clean := fakeSource{recs: storedSubscription(), received: receivedSome(), events: []billing.ProviderEvent{
		ev("TEST-evt-1", "invoice.paid", "TEST-sub-stored", "TEST-cus-stored"), ev("TEST-evt-4", "customer.subscription.created", "TEST-sub-new", "TEST-cus-new"),
	}}
	out.Reset()
	if err := run(context.Background(), []string{"-config", "c.json", "-restore-point", "2027-01-15T03:00:00Z", "-events"}, &out, openFake(clean, &cfg)); err != nil {
		t.Fatalf("err = %v, want nil for only expected and review lines\n%s", err, out.String())
	}
	if lines, _ := eventLines(t, &out); len(lines) != 2 {
		t.Fatalf("lines = %+v", lines)
	}
}

// TestRunEventsPendingIsAFinding checks that an event still waiting in the
// inbox keeps exit status 3, so a rerun after -replay succeeds only once the
// worker has processed what was queued.
func TestRunEventsPendingIsAFinding(t *testing.T) {
	fixClock(t, now)
	var cfg string
	f := fakeSource{recs: storedSubscription(), events: []billing.ProviderEvent{ev("TEST-evt-3", "invoice.paid", "TEST-sub-stored", "TEST-cus-stored")},
		received: map[string]string{billing.RecoveryEventID("TEST-evt-3"): "pending"}}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-config", "c.json", "-restore-point", "2027-01-15T03:00:00Z", "-events"}, &out, openFake(f, &cfg)); !errors.Is(err, errEventFindings) {
		t.Fatalf("err = %v, want findings for a pending event", err)
	}
	lines, s := eventLines(t, &out)
	if len(lines) != 1 || lines[0].Action != actionPending || lines[0].Inbox != inboxRecovered || lines[0].InboxStatus != "pending" || s.Pending != 1 {
		t.Fatalf("lines %+v summary %+v", lines, s)
	}
	f.received[billing.RecoveryEventID("TEST-evt-3")] = "succeeded"
	out.Reset()
	if err := run(context.Background(), []string{"-config", "c.json", "-restore-point", "2027-01-15T03:00:00Z", "-events"}, &out, openFake(f, &cfg)); err != nil {
		t.Fatalf("err = %v once processed", err)
	}
}

// TestRunEventsRestorePointLimits checks that -events needs a restore point
// in the past, refuses one beyond Stripe's 30-day event list before opening the
// source, and starts the list at the oldest listable event when three days
// before the restore point is older than that.
func TestRunEventsRestorePointLimits(t *testing.T) {
	fixClock(t, now)
	var cfg string
	for _, args := range [][]string{
		{"-config", "c.json", "-events"},
		{"-config", "c.json", "-events", "-restore-point", now.Add(time.Minute).Format(time.RFC3339)},
	} {
		var u usageError
		if err := run(context.Background(), args, &bytes.Buffer{}, openFake(fakeSource{}, &cfg)); !errors.As(err, &u) {
			t.Fatalf("args %v: err = %v, want usage error", args, err)
		}
	}
	cfg = ""
	old := now.Add(-billing.EventRetention - time.Minute).Format(time.RFC3339)
	err := run(context.Background(), []string{"-config", "c.json", "-events", "-restore-point", old}, &bytes.Buffer{}, openFake(fakeSource{}, &cfg))
	if err == nil || !strings.Contains(err.Error(), "30 days") || cfg != "" {
		t.Fatalf("old restore point: err = %v, opened %q", err, cfg)
	}
	var since time.Time
	recent := now.Add(-29 * 24 * time.Hour)
	var out bytes.Buffer
	f := fakeSource{recs: emptyRecords(), since: &since}
	if err := run(context.Background(), []string{"-config", "c.json", "-events", "-restore-point", recent.Format(time.RFC3339)}, &out, openFake(f, &cfg)); err != nil {
		t.Fatal(err)
	}
	if !since.Equal(now.Add(-billing.EventRetention)) {
		t.Fatalf("listed from %s, want %s", since, now.Add(-billing.EventRetention))
	}
	if _, s := eventLines(t, &out); s.ListedFrom != stamp(since) || s.Provider != 0 {
		t.Fatalf("summary = %+v", s)
	}
}

// TestRunEventsFailuresPrintNothing checks that a source or queue failure
// stops the run before any line is printed.
func TestRunEventsFailuresPrintNothing(t *testing.T) {
	fixClock(t, now)
	boom := errors.New("TEST ONLY failure")
	for name, f := range map[string]fakeSource{
		"records": {recsErr: boom, recs: emptyRecords(), events: missedEvents()},
		"events":  {eventsErr: boom, recs: emptyRecords()},
		"inbox":   {receivedErr: boom, recs: emptyRecords(), events: missedEvents()},
		"queue":   {queueErr: boom, recs: storedSubscription(), events: missedEvents(), received: map[string]string{}},
	} {
		t.Run(name, func(t *testing.T) {
			var cfg string
			var out bytes.Buffer
			err := run(context.Background(), []string{"-config", "c.json", "-restore-point", "2027-01-15T03:00:00Z", "-events", "-replay"}, &out, openFake(f, &cfg))
			if !errors.Is(err, boom) || errors.Is(err, errEventFindings) {
				t.Fatalf("err = %v, want the failure", err)
			}
			if name == "queue" && !strings.Contains(err.Error(), "queue recovery for TEST-evt-1") {
				t.Fatalf("err = %v", err)
			}
			if out.Len() != 0 {
				t.Fatalf("output after a failure: %s", out.String())
			}
		})
	}
}
