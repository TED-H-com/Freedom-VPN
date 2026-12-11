package usage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// RecoveryCatchUpSteps is the member work a recovery reruns before
// complete-recovery, in order (§17.4 step 5): a full billing reconcile, then a
// full member sweep queued only after the billing run finished. The worker's
// member schedule queues each step as one run of outbox rows whose payload
// carries recovery_id and run_id; complete-recovery waits for both.
var RecoveryCatchUpSteps = []string{"billing.reconcile", "members.reconcile"}

// Catch-up step states reported by complete-recovery.
const (
	CatchUpDone         = "done"
	CatchUpNotQueued    = "not_queued"
	CatchUpRunning      = "running"
	CatchUpDeadLettered = "dead_lettered"
	CatchUpSkipped      = "skipped"
)

// CatchUpStep is the state of one catch-up step for the active recovery.
type CatchUpStep struct {
	EventType   string     `json:"event_type"`
	Status      string     `json:"status"`
	RunID       string     `json:"run_id,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	PendingRows int        `json:"pending_rows,omitempty"`
}

type catchUpRun struct {
	id            string
	done          bool
	pending       int
	firstCreated  time.Time
	lastDelivered *time.Time
}

// recoveryCatchUpInTx reports each step for the recovery. A step is done when
// one of its runs has every row delivered; the member sweep counts only if
// that run was first queued after the billing run finished. The second result
// is false while any step is not done.
func recoveryCatchUpInTx(ctx context.Context, tx pgx.Tx, recovery uuid.UUID) ([]CatchUpStep, bool, error) {
	steps := make([]CatchUpStep, 0, len(RecoveryCatchUpSteps))
	var after *time.Time
	allDone := true
	for _, eventType := range RecoveryCatchUpSteps {
		runs, err := catchUpRunsInTx(ctx, tx, eventType, recovery)
		if err != nil {
			return nil, false, err
		}
		step := CatchUpStep{EventType: eventType, Status: CatchUpNotQueued}
		var seen bool
		for _, r := range runs {
			if after != nil && r.firstCreated.Before(*after) {
				continue // queued before the previous step finished: not this step's run
			}
			seen = true
			switch {
			case r.done && (step.Status != CatchUpDone || r.lastDelivered.Before(*step.FinishedAt)):
				step.Status, step.RunID, step.FinishedAt, step.PendingRows = CatchUpDone, r.id, r.lastDelivered, 0
			case step.Status != CatchUpDone && r.pending > 0:
				step.Status = CatchUpRunning
				step.PendingRows += r.pending
			}
		}
		if seen && step.Status == CatchUpNotQueued {
			step.Status = CatchUpDeadLettered
		}
		if step.Status != CatchUpDone {
			allDone = false
		}
		steps = append(steps, step)
		after = step.FinishedAt
		if after == nil {
			// Later steps cannot have started yet; report them as not queued.
			for _, rest := range RecoveryCatchUpSteps[len(steps):] {
				steps = append(steps, CatchUpStep{EventType: rest, Status: CatchUpNotQueued})
			}
			break
		}
	}
	return steps, allDone, nil
}

func catchUpRunsInTx(ctx context.Context, tx pgx.Tx, eventType string, recovery uuid.UUID) ([]catchUpRun, error) {
	rows, err := tx.Query(ctx, `
		SELECT payload->>'run_id',
		       bool_and(delivered_at IS NOT NULL),
		       count(*) FILTER (WHERE delivered_at IS NULL AND dead_lettered_at IS NULL),
		       min(created_at),
		       max(delivered_at)
		FROM outbox_events
		WHERE event_type = $1 AND payload->>'recovery_id' = $2::text
		GROUP BY payload->>'run_id'
		ORDER BY min(created_at), payload->>'run_id'
	`, eventType, recovery)
	if err != nil {
		return nil, fmt.Errorf("usage: read recovery catch-up runs: %w", err)
	}
	defer rows.Close()
	var runs []catchUpRun
	for rows.Next() {
		var r catchUpRun
		if err := rows.Scan(&r.id, &r.done, &r.pending, &r.firstCreated, &r.lastDelivered); err != nil {
			return nil, fmt.Errorf("usage: scan recovery catch-up run: %w", err)
		}
		runs = append(runs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("usage: read recovery catch-up runs: %w", err)
	}
	return runs, nil
}

// deadLettersSinceInTx counts outbox rows dead-lettered since the recovery
// began, by event type. complete-recovery reports them and does not wait:
// there is no redrive tool, and the member sweep repairs member and device
// syncs that failed before it ran.
func deadLettersSinceInTx(ctx context.Context, tx pgx.Tx, since time.Time) (map[string]int, error) {
	rows, err := tx.Query(ctx, `
		SELECT event_type, count(*) FROM outbox_events
		WHERE dead_lettered_at >= $1
		GROUP BY event_type ORDER BY event_type
	`, since)
	if err != nil {
		return nil, fmt.Errorf("usage: count dead letters since recovery: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			return nil, fmt.Errorf("usage: scan dead letter count: %w", err)
		}
		out[t] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("usage: count dead letters since recovery: %w", err)
	}
	return out, nil
}

// catchUpNotFinishedError explains the first unfinished step.
func catchUpNotFinishedError(steps []CatchUpStep) error {
	var b strings.Builder
	b.WriteString("recovery catch-up has not finished: ")
	for _, st := range steps {
		if st.Status == CatchUpDone {
			continue
		}
		switch st.Status {
		case CatchUpRunning:
			fmt.Fprintf(&b, "%s is running (%d rows pending)", st.EventType, st.PendingRows)
		case CatchUpDeadLettered:
			fmt.Fprintf(&b, "every %s run ended in a dead letter; the worker queues a new run on its next member schedule tick", st.EventType)
		default:
			if st.EventType == RecoveryCatchUpSteps[0] {
				fmt.Fprintf(&b, "%s is not queued yet; the worker queues it while the ledger is reconciling, so check that the worker is running", st.EventType)
			} else {
				fmt.Fprintf(&b, "%s is not queued yet; the worker queues it once the previous step has finished", st.EventType)
			}
		}
		break
	}
	b.WriteString(". To complete without it, pass a reason to skip the catch-up; the reason is audited")
	return apierr.New(apierr.StateConflict, b.String()).
		WithDetail("waiting_for", "catch_up").
		WithDetail("catch_up", steps)
}
