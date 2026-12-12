package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// WorkerHoldID is the id of the worker_hold singleton row (migration 00197).
const WorkerHoldID = "00000000-0000-0000-0000-000000000197"

// WorkerHold is the operator hold on outbox claims (§17.4 step 5). While Held
// is true, ClaimOutbox and ClaimOutboxByLedgerMode claim nothing. A job claimed
// before the hold was set still finishes or fails as usual.
type WorkerHold struct {
	Held      bool      `json:"held"`
	Reason    string    `json:"reason"`
	ChangedBy string    `json:"changed_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// rowQuerier is satisfied by a pool, a connection and a transaction.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ReadWorkerHold reads the hold. FOR UPDATE is not taken here; callers that
// change the row lock it themselves.
func ReadWorkerHold(ctx context.Context, q rowQuerier) (WorkerHold, error) {
	var h WorkerHold
	err := q.QueryRow(ctx, `SELECT held, reason, changed_by, updated_at FROM worker_hold WHERE id=$1`, WorkerHoldID).
		Scan(&h.Held, &h.Reason, &h.ChangedBy, &h.UpdatedAt)
	if err != nil {
		return WorkerHold{}, MapError(err)
	}
	h.UpdatedAt = h.UpdatedAt.UTC()
	return h, nil
}
