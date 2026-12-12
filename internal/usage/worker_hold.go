package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// HoldWorker sets the operator worker hold (§17.4 step 5). While it is set, no
// worker claims outbox work in any ledger mode, so a worker started before the
// operator has re-applied recorded withdrawals, or started at boot, does
// nothing until ReleaseWorker. Holding an already held worker replaces the
// reason. The change and its audit event commit together.
func (s *Service) HoldWorker(ctx context.Context, actor, reason string) (db.WorkerHold, error) {
	if strings.TrimSpace(actor) == "" {
		return db.WorkerHold{}, apierr.Validation("actor is required", apierr.FieldError{Field: "/actor", Reason: "required"})
	}
	if strings.TrimSpace(reason) == "" {
		return db.WorkerHold{}, apierr.Validation("reason is required", apierr.FieldError{Field: "/reason", Reason: "required"})
	}
	return s.setWorkerHold(ctx, true, actor, reason, "worker.hold")
}

// ReleaseWorker clears the operator worker hold. Workers that are running claim
// again on their next poll. Releasing a worker that is not held changes nothing
// and appends no audit event.
func (s *Service) ReleaseWorker(ctx context.Context, actor, reason string) (db.WorkerHold, error) {
	if strings.TrimSpace(actor) == "" {
		return db.WorkerHold{}, apierr.Validation("actor is required", apierr.FieldError{Field: "/actor", Reason: "required"})
	}
	return s.setWorkerHold(ctx, false, actor, reason, "worker.release")
}

func (s *Service) setWorkerHold(ctx context.Context, held bool, actor, reason, action string) (db.WorkerHold, error) {
	var out db.WorkerHold
	err := db.InTx(ctx, s.pool, db.TxOptions{}, func(tx pgx.Tx) error {
		before, err := lockWorkerHoldInTx(ctx, tx)
		if err != nil {
			return err
		}
		if !held && !before.Held {
			out = before
			return nil
		}
		out, err = writeWorkerHoldInTx(ctx, tx, before, held, actor, reason, action, nil)
		return err
	})
	if err != nil {
		return db.WorkerHold{}, err
	}
	return out, nil
}

// WorkerHold reads the worker hold as it stands.
func (s *Service) WorkerHold(ctx context.Context) (db.WorkerHold, error) {
	return db.ReadWorkerHold(ctx, s.pool)
}

// holdWorkerForRecoveryInTx sets the worker hold in the transaction that moves
// the ledger out of normal operation after a restore (FreezeIngest, or a direct
// BeginRecovery), so a worker that systemd starts with the restored database,
// before the operator has re-applied the recorded withdrawals, claims nothing
// (§17.4 step 5). It runs only where the D-095 desired-state hold is installed.
// A hold that is already set keeps its reason and writes nothing. Release stays
// an explicit operator step (ReleaseWorker).
func holdWorkerForRecoveryInTx(ctx context.Context, tx pgx.Tx, actor, reason, setBy string) error {
	before, err := lockWorkerHoldInTx(ctx, tx)
	if err != nil {
		return err
	}
	if before.Held {
		return nil
	}
	_, err = writeWorkerHoldInTx(ctx, tx, before, true, actor, RecoveryWorkerHoldReason(reason), "worker.hold", map[string]any{"set_by": setBy})
	return err
}

// RecoveryWorkerHoldReason is the reason stored on a worker hold that
// FreezeIngest or a direct BeginRecovery set: the ledger reason, prefixed.
func RecoveryWorkerHoldReason(reason string) string {
	return "held for restore recovery: " + reason
}

func lockWorkerHoldInTx(ctx context.Context, tx pgx.Tx) (db.WorkerHold, error) {
	var before db.WorkerHold
	if err := tx.QueryRow(ctx, `SELECT held, reason, changed_by, updated_at FROM worker_hold WHERE id=$1 FOR UPDATE`, db.WorkerHoldID).
		Scan(&before.Held, &before.Reason, &before.ChangedBy, &before.UpdatedAt); err != nil {
		return db.WorkerHold{}, fmt.Errorf("usage: lock worker hold: %w", db.MapError(err))
	}
	before.UpdatedAt = before.UpdatedAt.UTC()
	return before, nil
}

func writeWorkerHoldInTx(ctx context.Context, tx pgx.Tx, before db.WorkerHold, held bool, actor, reason, action string, extra map[string]any) (db.WorkerHold, error) {
	var out db.WorkerHold
	stored := reason
	if !held {
		stored = ""
	}
	if err := tx.QueryRow(ctx, `UPDATE worker_hold SET held=$2, reason=$3, changed_by=$4 WHERE id=$1
			RETURNING held, reason, changed_by, updated_at`, db.WorkerHoldID, held, stored, actor).
		Scan(&out.Held, &out.Reason, &out.ChangedBy, &out.UpdatedAt); err != nil {
		return db.WorkerHold{}, fmt.Errorf("usage: set worker hold: %w", db.MapError(err))
	}
	out.UpdatedAt = out.UpdatedAt.UTC()
	after := map[string]any{"worker_hold_id": db.WorkerHoldID, "held": held, "reason": reason, "actor": actor}
	for k, v := range extra {
		after[k] = v
	}
	beforeBytes, _ := json.Marshal(map[string]any{"held": before.Held, "reason": before.Reason})
	afterBytes, _ := json.Marshal(after)
	actID, actType := auditActor(actor)
	if err := db.AppendAudit(ctx, tx, db.AuditEvent{
		Actor:         actID,
		ActorType:     actType,
		Action:        action,
		Resource:      string(api.ResourceTypeFleetConfig) + ":" + fleetConfigSingletonID,
		Result:        string(api.AuditEventResultSucceeded),
		SchemaVersion: 1,
		Before:        beforeBytes,
		After:         afterBytes,
	}); err != nil {
		return db.WorkerHold{}, fmt.Errorf("usage: append %s audit: %w", action, err)
	}
	return out, nil
}
