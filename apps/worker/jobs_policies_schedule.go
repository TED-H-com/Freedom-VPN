package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
)

// fupStaleStatesQuery selects active members whose current-period fair-use
// state no longer matches what Engine.Compute would store now, without a
// current-period fup.evaluate already waiting for them. The active revision is
// chosen as the engine chooses it, and the expected mode is the engine's: shadow
// before the revision's effective_at, otherwise the fup_mode override ($5) or
// the revision's mode. A state is stale when it names another revision or mode,
// when its override has ended or been revoked, or when an unrevoked override's
// window opened after the state was computed. A member with no current-period
// state is selected only while an unrevoked override is in its window, because
// the compiler reads the current period alone. Keyset paging by member.
const fupStaleStatesQuery = `
	WITH active AS (
		SELECT pr.id,
		       CASE WHEN $2 < (pr.payload->>'effective_at')::timestamptz THEN 'shadow'
		            ELSE COALESCE(NULLIF($5::text, ''), pr.payload->>'mode') END AS mode
		FROM policy_definitions pd
		JOIN policy_revisions pr ON pr.id = pd.active_revision_id
		WHERE pd.type = 'fair_use'
		ORDER BY pd.updated_at DESC
		LIMIT 1
	), pending AS (
		SELECT DISTINCT payload->>'member_id' AS member_id
		FROM outbox_events
		WHERE event_type = 'fup.evaluate' AND delivered_at IS NULL AND dead_lettered_at IS NULL
		  AND payload->>'period_id' = $1
	)
	SELECT m.id, s.last_computed_at, a.id
	FROM active a
	CROSS JOIN members m
	LEFT JOIN fup_member_states s ON s.member_id = m.id AND s.period_id = $1
	WHERE m.status = 'active'
	  AND m.id > $3
	  AND NOT EXISTS (SELECT 1 FROM pending p WHERE p.member_id = m.id::text)
	  AND CASE WHEN s.id IS NULL THEN EXISTS (
			SELECT 1 FROM fup_member_overrides o
			WHERE o.member_id = m.id AND o.revoked_at IS NULL
			  AND o.valid_from <= $2 AND o.valid_until > $2
		) ELSE (
			s.policy_revision_id <> a.id
			OR s.mode IS DISTINCT FROM a.mode
			OR s.override_valid_until <= $2
			OR EXISTS (SELECT 1 FROM fup_member_overrides o WHERE o.id = s.override_id AND o.revoked_at IS NOT NULL)
			OR EXISTS (
				SELECT 1 FROM fup_member_overrides o
				WHERE o.member_id = m.id AND o.revoked_at IS NULL
				  AND o.valid_from > s.last_computed_at AND o.valid_from <= $2 AND o.valid_until > $2
			)
		) END
	ORDER BY m.id
	LIMIT $4`

// fupScheduleRuns bounds how often one unchanged state is queued again after
// its scheduled evaluation dead-lettered. A state that changes gets new IDs.
const fupScheduleRuns = 3

// FUPSweepInput selects one sweep page.
type FUPSweepInput struct {
	// After is the member to continue after; uuid.Nil starts from the first.
	After uuid.UUID
	// Limit is the most members selected, fup_batch_size in production.
	Limit int
	// ModeOverride is the engine's fup_mode override, "" when the active
	// revision's mode governs (fup.Engine.ModeOverride).
	ModeOverride string
	Now          time.Time
}

// FUPSweep is the result of one scheduled fair-use sweep page.
type FUPSweep struct {
	// Selected counts the stale members found on this page; Queued counts the
	// fup.evaluate rows inserted (a rerun with unchanged state inserts none).
	Selected, Queued int
	// Next is the member to continue after on the next tick; uuid.Nil restarts
	// from the first member once a page comes back short.
	Next uuid.UUID
	// Recovering is true when the usage ledger is not normal: fup.evaluate
	// waits during recovery, so the sweep queues nothing.
	Recovering bool
}

// ScheduleFUPSweep queues one fup.evaluate per stale member, at most in.Limit
// per call, continuing after in.After. Event IDs derive from the member, period,
// active revision and the state's last_computed_at, so a rerun before the state
// changes queues nothing new and the worker evaluates each state once; only a
// dead-lettered evaluation is queued again, up to fupScheduleRuns times.
func ScheduleFUPSweep(ctx context.Context, pool *pgxpool.Pool, in FUPSweepInput) (FUPSweep, error) {
	if pool == nil || in.Limit < 1 {
		return FUPSweep{}, errors.New("fair-use sweep requires a pool and a positive batch size")
	}
	var normal bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM usage_ledger_state WHERE mode='normal')`).Scan(&normal); err != nil {
		return FUPSweep{}, err
	}
	if !normal {
		return FUPSweep{Next: in.After, Recovering: true}, nil
	}
	now := in.Now.UTC()
	periodID := fup.CurrentUTCMonthPeriodID(now)
	type stale struct {
		member, revision uuid.UUID
		computed         *time.Time
	}
	rows, err := pool.Query(ctx, fupStaleStatesQuery, periodID, now, in.After, in.Limit, in.ModeOverride)
	if err != nil {
		return FUPSweep{}, fmt.Errorf("select stale fair-use states: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stale, error) {
		var s stale
		err := row.Scan(&s.member, &s.computed, &s.revision)
		return s, err
	})
	if err != nil {
		return FUPSweep{}, fmt.Errorf("select stale fair-use states: %w", err)
	}
	out := FUPSweep{Selected: len(found)}
	for _, s := range found {
		computed := ""
		if s.computed != nil {
			computed = s.computed.UTC().Format(time.RFC3339Nano)
		}
		queued, err := enqueueScheduledEvaluation(ctx, pool, s.member, periodID, s.revision, computed)
		if err != nil {
			return FUPSweep{}, fmt.Errorf("queue fup.evaluate for member %s: %w", s.member, err)
		}
		if queued {
			out.Queued++
		}
	}
	if len(found) == in.Limit {
		out.Next = found[len(found)-1].member
	}
	return out, nil
}

func enqueueScheduledEvaluation(ctx context.Context, pool *pgxpool.Pool, member uuid.UUID, periodID string, revision uuid.UUID, computed string) (bool, error) {
	payload, err := canonjson.Marshal(map[string]any{"member_id": member.String(), "period_id": periodID})
	if err != nil {
		return false, err
	}
	for run := range fupScheduleRuns {
		schedule := map[string]any{
			"member_id":        member.String(),
			"period_id":        periodID,
			"revision_id":      revision.String(),
			"last_computed_at": computed,
		}
		if run > 0 {
			schedule["run"] = run
		}
		key, err := canonjson.Marshal(map[string]any{"event": "fup.evaluate", "schedule": schedule})
		if err != nil {
			return false, err
		}
		hash, err := canonjson.Hash(key)
		if err != nil {
			return false, err
		}
		id, _ := uuid.FromBytes(hash[:16])
		id[6] = id[6]&15 | 0x80
		id[8] = id[8]&63 | 0x80
		var queued, deadLettered bool
		err = db.InTx(ctx, pool, db.TxOptions{}, func(tx pgx.Tx) error {
			queued, deadLettered = false, false
			if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,122))`, id.String()); e != nil {
				return e
			}
			e := tx.QueryRow(ctx, `SELECT dead_lettered_at IS NOT NULL FROM outbox_events WHERE id=$1`, id).Scan(&deadLettered)
			if e == nil {
				return nil
			}
			if !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
			queued = true
			return db.EnqueueOutbox(ctx, tx, db.OutboxEvent{ID: id, AggregateID: member, AggregateType: "member", AggregateVersion: "1", EventType: "fup.evaluate", SchemaVersion: 1, Payload: payload})
		})
		if err != nil || queued || !deadLettered {
			return queued, err
		}
	}
	return false, nil
}

// RunFUPSchedule runs a fair-use sweep at start and every fup_sweep_seconds,
// each queuing at most fup_batch_size evaluations. It only enqueues work for
// the policies domain's own fup.evaluate handler. A failed sweep returns to the
// process supervisor, as the other schedules do.
func RunFUPSchedule(ctx context.Context, s *PoliciesServices, logger *slog.Logger) error {
	if s == nil || s.Pool == nil || s.FUPEngine == nil || s.Config.FUPSweepSeconds < 1 || s.Config.FUPBatchSize < 1 {
		return errors.New("fair-use schedule configuration required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	ticker := time.NewTicker(time.Duration(s.Config.FUPSweepSeconds) * time.Second)
	defer ticker.Stop()
	var after uuid.UUID
	for {
		sweep, err := ScheduleFUPSweep(ctx, s.Pool, FUPSweepInput{After: after, Limit: s.Config.FUPBatchSize, ModeOverride: s.FUPEngine.ModeOverride(), Now: time.Now()})
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("fair-use schedule: %w", err)
		}
		if sweep.Queued > 0 {
			logger.Info("fair-use sweep queued evaluations", "queued", sweep.Queued, "selected", sweep.Selected)
		}
		after = sweep.Next
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func policiesRunner(s *PoliciesServices, logger *slog.Logger) Runner {
	// The sweep reads one page, then queues each evaluation in its own short
	// transaction: one connection at a time.
	return Runner{Name: "policies.schedule", Peak: 1, Run: func(ctx context.Context) error { return RunFUPSchedule(ctx, s, logger) }}
}
