//go:build integration

package worker

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// operationsSeries returns the three operations gauges by status.
func operationsSeries(t *testing.T, metrics *prometheus.Registry) (count, oldest, last map[string]float64) {
	t.Helper()
	return gaugeSeries(t, metrics, "fvpn_worker_operations", "status"),
		gaugeSeries(t, metrics, "fvpn_worker_operations_oldest_update_seconds", "status"),
		gaugeSeries(t, metrics, "fvpn_worker_operations_last_update_timestamp_seconds", "status")
}

// insertOperation writes a pending or running operation that last changed at.
func insertOperation(t *testing.T, pool *pgxpool.Pool, status string, at time.Time) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(t.Context(), `INSERT INTO operations(id,kind,principal,resource_type,resource_id,status,created_at,updated_at) VALUES($1,'test.attention','TEST ONLY','node',$2,$3,$4,$4)`, id, uuid.New(), status, at); err != nil {
		t.Fatal(status, err)
	}
	return id
}

// moveOperation changes an operation's status; the touch trigger sets its
// updated_at to the server's clock.
func moveOperation(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, status string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `UPDATE operations SET status=$2 WHERE id=$1`, id, status); err != nil {
		t.Fatal(status, err)
	}
}

func observeOperations(t *testing.T, d *Dispatcher, metrics *prometheus.Registry) (count, oldest, last map[string]float64) {
	t.Helper()
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	return operationsSeries(t, metrics)
}

// Every attention status has its three series, at 0 with no operation in it.
// The count follows each status, the oldest update age follows the least
// recently changed operation and the last update time the most recently
// changed one; succeeded and superseded operations are never counted, and a
// failed operation that is retried leaves the failed count.
func TestOperationsAttention_CountsEachStatusAndWhenItChanged(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	var existing int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM operations`).Scan(&existing); err != nil || existing != 0 {
		t.Fatal("the test database starts with operations", existing, err)
	}
	count, oldest, last := observeOperations(t, d, metrics)
	for _, status := range OperationAttentionStatuses {
		if v, ok := count[status]; !ok || v != 0 || oldest[status] != 0 || last[status] != 0 {
			t.Fatal("an empty status reads 0", status, count, oldest, last)
		}
	}
	if len(count) != len(OperationAttentionStatuses) || len(oldest) != len(count) || len(last) != len(count) {
		t.Fatal("one series of each gauge for each status", count, oldest, last)
	}

	now := time.Now()
	pendingOld := now.Add(-2 * time.Hour)
	insertOperation(t, pool, "pending", pendingOld)
	insertOperation(t, pool, "pending", now.Add(-time.Minute))
	runningOld := now.Add(-30 * time.Minute)
	insertOperation(t, pool, "running", runningOld)
	toFail := insertOperation(t, pool, "running", now.Add(-3*time.Hour))
	toPartial := insertOperation(t, pool, "running", now.Add(-3*time.Hour))
	toSupersede := insertOperation(t, pool, "pending", now.Add(-5*time.Hour))
	before := time.Now()
	moveOperation(t, pool, toFail, "failed")
	moveOperation(t, pool, toPartial, "partially_succeeded")
	moveOperation(t, pool, toSupersede, "superseded")

	count, oldest, last = observeOperations(t, d, metrics)
	want := map[string]float64{"pending": 2, "running": 1, "failed": 1, "partially_succeeded": 1}
	for status, n := range want {
		if count[status] != n {
			t.Fatal("count", status, count)
		}
	}
	if len(count) != len(want) {
		t.Fatal("a superseded operation has a series", count)
	}
	if !nearAge(oldest["pending"], now.Sub(pendingOld)) || !nearAge(oldest["running"], now.Sub(runningOld)) {
		t.Fatal("oldest update age", oldest)
	}
	if !near(last["pending"], now.Add(-time.Minute), 5*time.Second) || !near(last["running"], runningOld, 5*time.Second) {
		t.Fatal("last update time", last)
	}
	for _, status := range []string{"failed", "partially_succeeded"} {
		if !near(last[status], before, 5*time.Second) || oldest[status] > 10 {
			t.Fatal("a status change is the operation's last update", status, oldest, last)
		}
	}

	// A retried failure leaves failed for running; the running group's last
	// update moves to the retry, and its oldest stays the older operation.
	retried := time.Now()
	moveOperation(t, pool, toFail, "running")
	count, oldest, last = observeOperations(t, d, metrics)
	if count["failed"] != 0 || oldest["failed"] != 0 || last["failed"] != 0 || count["running"] != 2 {
		t.Fatal("after the retry", count, oldest, last)
	}
	if !near(last["running"], retried, 5*time.Second) || !nearAge(oldest["running"], time.Since(runningOld)) {
		t.Fatal("running after the retry", oldest, last)
	}
	if logs.Len() != 0 {
		t.Fatal("a successful read logs nothing", logs.String())
	}
}

// nearAge reports whether an exported age is within a few seconds of want.
func nearAge(got float64, want time.Duration) bool {
	return got >= (want-5*time.Second).Seconds() && got <= (want+5*time.Second).Seconds()
}

// With sequential scans off, the read's plan uses the partial index, so the
// statuses in the read match the index predicate and the read never needs to
// scan the frozen history.
func TestOperationsAttention_ReadUsesThePartialIndex(t *testing.T) {
	pool := dbtest.New(t)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err := tx.QueryRow(t.Context(), `EXPLAIN (FORMAT JSON) `+operationsAttentionSQL).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, `"Index Name": "operations_attention_idx"`) {
		t.Fatal("the operations read does not use operations_attention_idx:", plan)
	}
	var predicate string
	if err := pool.QueryRow(t.Context(), `SELECT pg_get_expr(indpred,indrelid) FROM pg_index WHERE indexrelid='operations_attention_idx'::regclass`).Scan(&predicate); err != nil {
		t.Fatal(err)
	}
	for _, status := range OperationAttentionStatuses {
		if !strings.Contains(predicate, "'"+status+"'") {
			t.Fatal("the index predicate leaves out", status, predicate)
		}
	}
}

// A failed operations read removes only the operations series, keeps the
// backlog, WAL archiver and retention purge series, and logs once for each
// streak of failures; a cancelled read changes nothing.
func TestOperationsAttention_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	d.observeBacklog(t.Context())
	if count, _, _ := operationsSeries(t, metrics); len(count) != len(OperationAttentionStatuses) {
		t.Fatal("first read not exported", count)
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	d.readOperations(cancelled, cancelled)
	if count, _, _ := operationsSeries(t, metrics); len(count) == 0 || logs.Len() != 0 {
		t.Fatal("a cancelled read changed the gauges", logs.String())
	}

	expired, cancelExpired := context.WithTimeout(t.Context(), -time.Second)
	defer cancelExpired()
	for streak := 1; streak <= 2; streak++ {
		for range 2 {
			d.readOperations(t.Context(), expired)
			if count, oldest, last := operationsSeries(t, metrics); len(count)+len(oldest)+len(last) != 0 {
				t.Fatal("a failed read left series", count, oldest, last)
			}
		}
		if _, _, ok := backlogSeries(t, metrics); !ok || len(walSeries(t, metrics)) == 0 || len(purgeSeries(t, metrics)) == 0 {
			t.Fatal("an operations read failure removed the backlog, WAL or purge series")
		}
		if n := strings.Count(logs.String(), "OPERATIONS_READ_FAILED"); n != streak {
			t.Fatalf("streak %d logged %d failures: %s", streak, n, logs.String())
		}
		d.readOperations(t.Context(), t.Context())
		if count, _, _ := operationsSeries(t, metrics); len(count) != len(OperationAttentionStatuses) {
			t.Fatal("not exported after recovery", count)
		}
		if n := strings.Count(logs.String(), "operations read recovered"); n != streak {
			t.Fatalf("streak %d logged %d recoveries: %s", streak, n, logs.String())
		}
	}

	// A pool that cannot connect fails every read, and the log names the
	// condition, not the database error.
	closed, err := pgxpool.NewWithConfig(t.Context(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	d.pool = closed
	for range 2 {
		d.backlogNext.Store(0)
		d.observeBacklog(t.Context())
		if count, _, _ := operationsSeries(t, metrics); len(count) != 0 {
			t.Fatal("a failed read left series", count)
		}
	}
	if n := strings.Count(logs.String(), "OPERATIONS_READ_FAILED"); n != 3 {
		t.Fatalf("a new failure streak logs once: %d: %s", n, logs.String())
	}
	if strings.Contains(logs.String(), `"error"`) {
		t.Fatal("failure log carries the error text", logs.String())
	}
	d.pool = pool
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	if count, _, _ := operationsSeries(t, metrics); len(count) != len(OperationAttentionStatuses) || strings.Count(logs.String(), "operations read recovered") != 3 {
		t.Fatal("recovery", logs.String())
	}
}
