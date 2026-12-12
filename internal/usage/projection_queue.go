package usage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// ProjectionRebuildEvent is the outbox event the worker runs as RebuildProjection.
const ProjectionRebuildEvent = "usage.projection_rebuild"

// Projection rebuild states reported by ProjectionRebuildStatus.
const (
	ProjectionRebuildPending      = "pending"
	ProjectionRebuildDelivered    = "delivered"
	ProjectionRebuildDeadLettered = "dead_lettered"
)

// ProjectionRebuild is one queued usage.projection_rebuild outbox event.
type ProjectionRebuild struct {
	EventID uuid.UUID `json:"event_id"`
	// AlreadyQueued is true when a rebuild was still pending and no second one
	// was queued.
	AlreadyQueued bool      `json:"already_queued"`
	QueuedAt      time.Time `json:"queued_at"`
	State         string    `json:"state"`
	// Attempt counts the worker's claims of the event so far.
	Attempt     int        `json:"attempt"`
	DeliveredAt *time.Time `json:"delivered_at,omitempty"`
	Receipt     string     `json:"receipt,omitempty"`
	// LastError is the dead-letter error code.
	LastError string `json:"last_error,omitempty"`
	// LedgerMode is the ledger mode at the read. The worker holds this event
	// while the ledger is frozen or reconciling.
	LedgerMode string `json:"ledger_mode"`
	// WorkerHeld is the operator worker hold; while it is set no worker
	// claims the event.
	WorkerHeld bool `json:"worker_held"`
	// ActiveGeneration is the member usage projection generation readers use.
	ActiveGeneration uint64 `json:"active_generation"`
}

// QueueProjectionRebuild queues one usage.projection_rebuild outbox event. The
// worker runs it as RebuildProjection: it projects every committed sample into
// a new generation, checks that the new totals equal the samples, and only
// then switches readers to it (§10.9, §15.4). A rebuild that is still pending
// is returned with AlreadyQueued instead of a second one. The request and the
// reason are audited in the same transaction.
func (s *Service) QueueProjectionRebuild(ctx context.Context, actor, reason string) (ProjectionRebuild, error) {
	actor, reason = strings.TrimSpace(actor), strings.TrimSpace(reason)
	if actor == "" {
		return ProjectionRebuild{}, apierr.Validation("actor is required", apierr.FieldError{Field: "/actor", Reason: "required"})
	}
	if reason == "" {
		return ProjectionRebuild{}, apierr.Validation("reason is required", apierr.FieldError{Field: "/reason", Reason: "required"})
	}
	var out ProjectionRebuild
	err := db.InTx(ctx, s.pool, db.TxOptions{}, func(tx pgx.Tx) error {
		// Two operators asking at once get one event.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, ProjectionRebuildEvent); err != nil {
			return fmt.Errorf("usage: lock projection rebuild queue: %w", err)
		}
		var pending uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM outbox_events
			WHERE event_type = $1 AND delivered_at IS NULL AND dead_lettered_at IS NULL
			ORDER BY created_at, id LIMIT 1`, ProjectionRebuildEvent).Scan(&pending)
		switch {
		case err == nil:
			out, err = s.projectionRebuildInTx(ctx, tx, pending)
			out.AlreadyQueued = true
			return err
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("usage: find pending projection rebuild: %w", err)
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"actor": actor, "reason": reason})
		if err := db.EnqueueOutbox(ctx, tx, db.OutboxEvent{
			ID:               id,
			AggregateID:      uuid.MustParse(ledgerStateSingletonID),
			AggregateType:    "usage_ledger",
			AggregateVersion: "1",
			EventType:        ProjectionRebuildEvent,
			SchemaVersion:    1,
			Payload:          payload,
		}); err != nil {
			return fmt.Errorf("usage: queue projection rebuild: %w", err)
		}
		if out, err = s.projectionRebuildInTx(ctx, tx, id); err != nil {
			return err
		}
		actID, actType := auditActor(actor)
		after, _ := json.Marshal(map[string]any{
			"usage_ledger_id":   ledgerStateSingletonID,
			"outbox_event_id":   id.String(),
			"active_generation": fmt.Sprint(out.ActiveGeneration),
			"ledger_mode":       out.LedgerMode,
			"reason":            reason,
			"actor":             actor,
		})
		if err := db.AppendAudit(ctx, tx, db.AuditEvent{
			Actor:         actID,
			ActorType:     actType,
			Action:        "usage_ledger.queue_projection_rebuild",
			Resource:      string(api.ResourceTypeFleetConfig) + ":" + fleetConfigSingletonID,
			Result:        string(api.AuditEventResultSucceeded),
			SchemaVersion: 1,
			Before:        []byte(`{}`),
			After:         after,
		}); err != nil {
			return fmt.Errorf("usage: append queue_projection_rebuild audit: %w", err)
		}
		return nil
	})
	if err != nil {
		return ProjectionRebuild{}, err
	}
	return out, nil
}

// ProjectionRebuildStatus reads one usage.projection_rebuild event, with the
// ledger mode and the active projection generation. An ID that names no such
// event is NOT_FOUND.
func (s *Service) ProjectionRebuildStatus(ctx context.Context, id uuid.UUID) (ProjectionRebuild, error) {
	var out ProjectionRebuild
	err := db.InTx(ctx, s.pool, db.TxOptions{TxOptions: pgx.TxOptions{AccessMode: pgx.ReadOnly}}, func(tx pgx.Tx) error {
		var err error
		out, err = s.projectionRebuildInTx(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) projectionRebuildInTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ProjectionRebuild, error) {
	out := ProjectionRebuild{EventID: id}
	var (
		delivered, dead *time.Time
		receipt, code   *string
	)
	err := tx.QueryRow(ctx, `SELECT created_at, attempt, delivered_at, delivery_receipt, dead_lettered_at, last_error_code
		FROM outbox_events WHERE id = $1 AND event_type = $2`, id, ProjectionRebuildEvent).
		Scan(&out.QueuedAt, &out.Attempt, &delivered, &receipt, &dead, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProjectionRebuild{}, apierr.New(apierr.ResourceNotFound, "no usage.projection_rebuild outbox event has this ID")
	}
	if err != nil {
		return ProjectionRebuild{}, fmt.Errorf("usage: read projection rebuild: %w", err)
	}
	out.QueuedAt = out.QueuedAt.UTC()
	switch {
	case delivered != nil:
		out.State = ProjectionRebuildDelivered
		t := delivered.UTC()
		out.DeliveredAt = &t
	case dead != nil:
		out.State = ProjectionRebuildDeadLettered
	default:
		out.State = ProjectionRebuildPending
	}
	if receipt != nil {
		out.Receipt = *receipt
	}
	if code != nil {
		out.LastError = *code
	}
	state, err := s.getLedgerStateInTx(ctx, tx)
	if err != nil {
		return ProjectionRebuild{}, err
	}
	out.LedgerMode = string(state.Mode)
	hold, err := db.ReadWorkerHold(ctx, tx)
	if err != nil {
		return ProjectionRebuild{}, fmt.Errorf("usage: read worker hold: %w", err)
	}
	out.WorkerHeld = hold.Held
	var gen string
	if err := tx.QueryRow(ctx, `SELECT generation::text FROM usage_projection_generations
		WHERE projection_name = $1 AND state = 'active'`, ProjectionNameMemberUsage).Scan(&gen); err != nil {
		return ProjectionRebuild{}, fmt.Errorf("usage: read active projection generation: %w", err)
	}
	if out.ActiveGeneration, err = parseNumericUint64(gen); err != nil {
		return ProjectionRebuild{}, err
	}
	return out, nil
}
