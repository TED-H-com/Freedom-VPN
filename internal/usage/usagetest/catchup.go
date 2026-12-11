package usagetest

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
)

// CompleteRecoveryCatchUp records, TEST ONLY, delivered catch-up runs
// (usage.RecoveryCatchUpSteps, in order) for the active recovery, as the
// worker's member schedule and job handlers would. Tests that complete a
// recovery without running the worker call it after begin-recovery.
//
// Every step is recorded in one transaction, so a reader polling
// complete-recovery sees either no step or all of them, never the first
// step alone.
func CompleteRecoveryCatchUp(t testing.TB, pool *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	var recovery uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT r.id FROM usage_ledger_state l
		JOIN usage_ledger_epochs e ON e.id = l.current_epoch
		JOIN usage_recovery_records r ON r.id = e.recovery_record_id
		WHERE r.status = 'reconciling'`).Scan(&recovery); err != nil {
		t.Fatalf("TEST ONLY catch-up: read active recovery: %v", err)
	}
	// Each step is queued after the previous one was delivered: step i is
	// created 2*(n-i) seconds ago and delivered one second later.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("TEST ONLY catch-up: begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for i, eventType := range usage.RecoveryCatchUpSteps {
		run := uuid.New()
		payload, err := json.Marshal(map[string]string{
			"run_id": run.String(), "after": uuid.Nil.String(), "recovery_id": recovery.String(),
		})
		if err != nil {
			t.Fatalf("TEST ONLY catch-up: payload: %v", err)
		}
		ago := 2 * (len(usage.RecoveryCatchUpSteps) - i)
		if _, err := tx.Exec(ctx, `
			INSERT INTO outbox_events (aggregate_id, aggregate_type, aggregate_version, event_type, schema_version,
			                           payload, created_at, available_at, delivered_at, delivery_receipt)
			VALUES ($1, 'member_maintenance', 1, $2, 1, $3::jsonb,
			        clock_timestamp() - make_interval(secs => $4::int),
			        clock_timestamp() - make_interval(secs => $4::int),
			        clock_timestamp() - make_interval(secs => $4::int - 1),
			        'TEST ONLY catch-up')
		`, run, eventType, string(payload), ago); err != nil {
			t.Fatalf("TEST ONLY catch-up: insert %s: %v", eventType, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("TEST ONLY catch-up: commit: %v", err)
	}
}
