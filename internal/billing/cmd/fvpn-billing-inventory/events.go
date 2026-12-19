package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/jackc/pgx/v5"
)

// eventLookback is how long before the restore point the event check starts.
// Stripe retries a failed live-mode webhook delivery for up to three days, so
// an event created that long before the restore point may have reached the
// lost database only after it.
const eventLookback = 72 * time.Hour

// actionPending marks an event the inbox holds but has not processed
// successfully yet.
const actionPending = "pending"

// Where an event's inbox row came from.
const (
	inboxNone      = "none"
	inboxEvent     = "event"
	inboxRecovered = "recovered"
)

type eventResult struct {
	EventID        string `json:"event_id"`
	Type           string `json:"type"`
	Created        string `json:"created"`
	SubscriptionID string `json:"subscription_id,omitempty"`
	CustomerID     string `json:"customer_id,omitempty"`
	Inbox          string `json:"inbox"`
	InboxStatus    string `json:"inbox_status,omitempty"`
	Action         string `json:"action"`
	Reason         string `json:"reason"`
	Queued         bool   `json:"queued,omitempty"`
	AlreadyQueued  bool   `json:"already_queued,omitempty"`
	InboxID        string `json:"inbox_id,omitempty"`

	event billing.ProviderEvent
}

type eventSummary struct {
	ObservedAt   string `json:"observed_at"`
	RestorePoint string `json:"restore_point"`
	ListedFrom   string `json:"listed_from"`
	Provider     int    `json:"provider_events"`
	Expected     int    `json:"expected"`
	Pending      int    `json:"pending"`
	Review       int    `json:"review"`
	Replay       int    `json:"replay"`
	Queued       int    `json:"queued,omitempty"`
}

type eventReport struct {
	Events  []eventResult
	Summary eventSummary
}

// runEvents compares the provider's events since eventLookback before the
// restore point with the inbox, queues the replay lines with -replay, and
// prints one line per event, oldest first, then the summary. A failure before
// printing prints nothing.
func runEvents(ctx context.Context, src source, point, now time.Time, replay bool, stdout io.Writer) error {
	from := point.Add(-eventLookback)
	if earliest := now.Add(-billing.EventRetention); from.Before(earliest) {
		from = earliest
	}
	recs, err := src.Records(ctx)
	if err != nil {
		return fmt.Errorf("read database records: %w", db.Advise(err, ""))
	}
	events, err := src.ListEvents(ctx, from)
	if err != nil {
		return fmt.Errorf("read Stripe events: %w", err)
	}
	ids := make([]string, 0, 2*len(events))
	for _, e := range events {
		ids = append(ids, e.ID, billing.RecoveryEventID(e.ID))
	}
	received, err := src.Received(ctx, ids)
	if err != nil {
		return fmt.Errorf("read the billing inbox: %w", db.Advise(err, ""))
	}
	report := classifyEvents(events, recs, received)
	report.Summary.ObservedAt, report.Summary.RestorePoint, report.Summary.ListedFrom = stamp(now), stamp(point), stamp(from)
	if replay {
		// As for subscriptions: queue everything before printing, and rely on
		// idempotent queuing for a rerun after a failure.
		for i, r := range report.Events {
			if r.Action != actionReplay {
				continue
			}
			res, err := src.QueueEvent(ctx, r.event)
			if err != nil {
				return fmt.Errorf("queue recovery for %s: %w", r.EventID, queueAdvice(err, report.Summary.Queued, recoveryWords))
			}
			report.Events[i].Queued, report.Events[i].InboxID, report.Events[i].AlreadyQueued = true, res.ID.String(), res.Duplicate
			report.Summary.Queued++
		}
	}
	enc := json.NewEncoder(stdout)
	for _, r := range report.Events {
		if err := enc.Encode(map[string]eventResult{"event": r}); err != nil {
			return err
		}
	}
	if err := enc.Encode(map[string]eventSummary{"summary": report.Summary}); err != nil {
		return err
	}
	if report.Summary.Replay > 0 || report.Summary.Pending > 0 {
		return errEventFindings
	}
	return nil
}

// classifyEvents marks each event, keeping the provider list's order. An event
// counts as received when the inbox holds its own ID or the ID an earlier
// recovery queued it under; received maps those IDs to their processing
// status.
func classifyEvents(events []billing.ProviderEvent, recs records, received map[string]string) eventReport {
	customers := map[string]bool{}
	for _, st := range recs.Subscriptions {
		customers[st.CustomerID] = true
	}
	out := eventReport{Summary: eventSummary{Provider: len(events)}}
	for _, e := range events {
		r := eventResult{EventID: e.ID, Type: e.Type, Created: stamp(e.Created), SubscriptionID: e.SubscriptionID,
			CustomerID: e.CustomerID, Inbox: inboxNone, event: e}
		_, stored := recs.Subscriptions[e.SubscriptionID]
		if status, ok := received[e.ID]; ok {
			r.Inbox, r.InboxStatus = inboxEvent, status
		} else if status, ok := received[billing.RecoveryEventID(e.ID)]; ok {
			r.Inbox, r.InboxStatus = inboxRecovered, status
		}
		switch {
		case r.Inbox != inboxNone && r.InboxStatus == "succeeded":
			r.Action, r.Reason = actionExpected, "in the inbox and processed"
		case r.Inbox != inboxNone:
			r.Action, r.Reason = actionPending, "in the inbox, but its processing has not succeeded yet"
		case e.SubscriptionID != "" && stored:
			r.Action, r.Reason = actionReplay, "absent from the inbox; its subscription is stored, so processing reads the subscription's current state"
		case e.SubscriptionID != "":
			r.Action, r.Reason = actionReview, "absent from the inbox; it names a subscription the database does not hold, which the subscription inventory (without -events) marks and can bind"
		case e.CustomerID != "" && customers[e.CustomerID]:
			r.Action, r.Reason = actionReplay, "absent from the inbox; its customer has stored subscriptions, so processing reads each one's current state"
		case e.CustomerID != "":
			r.Action, r.Reason = actionReview, "absent from the inbox; its customer has no stored subscription, so processing it would bind or grant nothing"
		default:
			r.Action, r.Reason = actionReview, "absent from the inbox; it names no subscription or customer, so processing it would change nothing"
		}
		switch r.Action {
		case actionExpected:
			out.Summary.Expected++
		case actionPending:
			out.Summary.Pending++
		case actionReplay:
			out.Summary.Replay++
		case actionReview:
			out.Summary.Review++
		}
		out.Events = append(out.Events, r)
	}
	return out
}

// readReceived maps each of the given external event IDs the inbox holds for
// one provider to its processing status, in one read-only transaction.
func readReceived(ctx context.Context, pool queryer, provider string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	rows, err := tx.Query(ctx, `SELECT external_event_id, processing_status FROM inbox_events WHERE source = $1 AND external_event_id = ANY($2)`, provider, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = status
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}
