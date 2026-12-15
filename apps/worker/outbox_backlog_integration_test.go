//go:build integration

package worker

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

func backlogDispatcher(t *testing.T, pool *pgxpool.Pool) (*Dispatcher, *prometheus.Registry, *bytes.Buffer) {
	t.Helper()
	metrics := prometheus.NewRegistry()
	var logs bytes.Buffer
	d, err := New(pool, nil, Config{Concurrency: 1, Attempts: 3, Lease: time.Minute, JobTimeout: time.Second, Poll: time.Second, Backoff: time.Second, MaxBackoff: time.Second}, metrics, slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return d, metrics, &logs
}

// backlogSeries returns the two backlog gauges; ok is false when neither is exported.
func backlogSeries(t *testing.T, metrics *prometheus.Registry) (due, oldest float64, ok bool) {
	t.Helper()
	d := gaugeSeries(t, metrics, "fvpn_worker_outbox_due")
	o := gaugeSeries(t, metrics, "fvpn_worker_outbox_oldest_due_seconds")
	if len(d) != len(o) || len(d) > 1 {
		t.Fatalf("backlog series: due %v, oldest %v", d, o)
	}
	return d[""], o[""], len(d) == 1
}

func enqueueAt(t *testing.T, pool *pgxpool.Pool, at time.Time) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if err := db.InTx(t.Context(), pool, db.TxOptions{}, func(tx pgx.Tx) error {
		return db.EnqueueOutbox(t.Context(), tx, db.OutboxEvent{ID: id, AggregateType: "member", AggregateID: uuid.New(), AggregateVersion: "1", EventType: "test.backlog", SchemaVersion: 1, Payload: []byte(`{}`), AvailableAt: at})
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestOutboxBacklog_CountsDueEventsAndTheOldestAge(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, _ := backlogDispatcher(t, pool)
	var baseline int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM outbox_events WHERE delivered_at IS NULL`).Scan(&baseline); err != nil {
		t.Fatal(err)
	}
	if baseline != 0 {
		t.Fatalf("a fresh database holds %d undelivered events", baseline)
	}
	// With nothing due, a claim pass exports zero for both: absent is reserved for a failed read.
	if worked, err := d.Once(t.Context()); worked || err != nil {
		t.Fatal(worked, err)
	}
	if due, oldest, ok := backlogSeries(t, metrics); !ok || due != 0 || oldest != 0 {
		t.Fatal("empty backlog", due, oldest, ok)
	}

	now := time.Now()
	enqueueAt(t, pool, now.Add(-2*time.Minute))
	enqueueAt(t, pool, now.Add(-10*time.Second))
	enqueueAt(t, pool, now.Add(time.Hour)) // waiting out a retry delay: not due yet
	delivered := enqueueAt(t, pool, now.Add(-time.Hour))
	dead := enqueueAt(t, pool, now.Add(-time.Hour))
	claimed := enqueueAt(t, pool, now.Add(-time.Minute))
	// TEST ONLY: mark one delivered, dead-letter one as the dispatcher does, and lease one.
	if _, err := pool.Exec(t.Context(), `UPDATE outbox_events SET delivered_at=clock_timestamp() WHERE id=$1`, delivered); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE outbox_events SET dead_lettered_at=clock_timestamp(),last_error_code='HANDLER_FAILED',available_at='infinity' WHERE id=$1`, dead); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE outbox_events SET lease_owner='test',lease_token=gen_random_uuid(),lease_until=clock_timestamp()+interval '1 minute' WHERE id=$1`, claimed); err != nil {
		t.Fatal(err)
	}

	// The next read is not due yet, so this pass reads nothing.
	d.backlogNext.Store(int64(time.Since(d.started) + time.Hour))
	d.observeBacklog(t.Context())
	if due, _, _ := backlogSeries(t, metrics); due != 0 {
		t.Fatal("read again before the interval", due)
	}
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	due, oldest, ok := backlogSeries(t, metrics)
	// Due: the two past events and the claimed one; not the delayed, delivered or dead-lettered events.
	if !ok || due != 3 {
		t.Fatal("due count", due, ok)
	}
	if oldest < 120 || oldest > 120+60 {
		t.Fatal("oldest due age", oldest)
	}
}

func TestOutboxBacklog_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	d.observeBacklog(t.Context())
	if _, _, ok := backlogSeries(t, metrics); !ok {
		t.Fatal("first read not exported")
	}

	// Shutdown: a read cancelled with its context changes nothing and logs nothing.
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	d.backlogNext.Store(0)
	d.observeBacklog(cancelled)
	if _, _, ok := backlogSeries(t, metrics); !ok || logs.Len() != 0 {
		t.Fatal("a cancelled read changed the gauges", ok, logs.String())
	}

	closed, err := pgxpool.NewWithConfig(t.Context(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	d.pool = closed
	for range 2 {
		d.backlogNext.Store(0)
		d.observeBacklog(t.Context())
		if _, _, ok := backlogSeries(t, metrics); ok {
			t.Fatal("a failed read left the series")
		}
	}
	if n := strings.Count(logs.String(), "OUTBOX_BACKLOG_READ_FAILED"); n != 1 {
		t.Fatalf("failure logged %d times: %s", n, logs.String())
	}
	// The log names the condition, not the database error.
	if strings.Contains(logs.String(), `"error"`) {
		t.Fatal("failure log carries the error text", logs.String())
	}

	d.pool = pool
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	if _, _, ok := backlogSeries(t, metrics); !ok || !strings.Contains(logs.String(), "outbox backlog read recovered") {
		t.Fatal("recovery", ok, logs.String())
	}
	// A claim pass reads the backlog first; a new failure streak logs again.
	d.pool = closed
	d.backlogNext.Store(0)
	if _, err := d.Once(t.Context()); err == nil {
		t.Fatal("a closed pool cannot claim either")
	}
	if n := strings.Count(logs.String(), "OUTBOX_BACKLOG_READ_FAILED"); n != 2 {
		t.Fatalf("a new failure streak logs again: %d", n)
	}
}

// backlogReads counts executions of the backlog statement on a pool.
type backlogReads struct{ n atomic.Int32 }

func (c *backlogReads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if data.SQL == outboxBacklogSQL {
		c.n.Add(1)
	}
	return ctx
}
func (c *backlogReads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestOutboxBacklog_ReadsAtMostOncePerIntervalAcrossClaimLoops(t *testing.T) {
	base := dbtest.New(t)
	reads := &backlogReads{}
	cfg := base.Config()
	cfg.ConnConfig.Tracer = reads
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	d, metrics, _ := backlogDispatcher(t, pool)
	enqueueAt(t, pool, time.Now().Add(-time.Second))

	// Eight claim loops reach a due read at the same moment; one of them reads.
	start := make(chan struct{})
	done := make(chan struct{})
	for range 8 {
		go func() {
			defer func() { done <- struct{}{} }()
			<-start
			d.observeBacklog(t.Context())
		}()
	}
	close(start)
	for range 8 {
		<-done
	}
	if n := reads.n.Load(); n != 1 {
		t.Fatalf("%d backlog reads for one interval", n)
	}
	if due, _, ok := backlogSeries(t, metrics); !ok || due != 1 {
		t.Fatal("due count", due, ok)
	}

	// A poll interval longer than 15 seconds spaces the reads by the poll interval.
	d.config.Poll = time.Minute
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	if got, want := time.Duration(d.backlogNext.Load()), time.Since(d.started)+time.Minute; got > want || got < want-5*time.Second {
		t.Fatal("next read after a one-minute poll", got, want)
	}
	if n := reads.n.Load(); n != 2 {
		t.Fatalf("%d backlog reads after two intervals", n)
	}
}

// backlogReadAge returns the backlog read age, which is always exported.
func backlogReadAge(t *testing.T, metrics *prometheus.Registry) float64 {
	t.Helper()
	a := gaugeSeries(t, metrics, "fvpn_worker_outbox_backlog_read_age_seconds")
	v, ok := a[""]
	if len(a) != 1 || !ok {
		t.Fatalf("backlog read age series: %v", a)
	}
	return v
}

// ageBacklogRead moves the last successful backlog read back by the given time.
func ageBacklogRead(d *Dispatcher, by time.Duration) {
	d.backlogReadAge.mu.Lock()
	d.backlogReadAge.at = d.backlogReadAge.at.Add(-by)
	d.backlogReadAge.mu.Unlock()
}

// The read age counts from startup, is 0 at each successful read and grows by
// the worker's own clock after it, through cancelled and failed reads, so a
// worker whose reads stop or keep failing cannot keep showing a fresh backlog.
func TestOutboxBacklog_ReadAgeGrowsUntilTheNextSuccessfulRead(t *testing.T) {
	pool := dbtest.New(t)
	started := time.Now()
	d, metrics, _ := backlogDispatcher(t, pool)
	// since is the real time that has passed since t0, the most an age may
	// have grown beyond what the test moved it.
	since := func(t0 time.Time) float64 { return time.Since(t0).Seconds() }

	// Before any read the age counts from startup.
	if age := backlogReadAge(t, metrics); age < 0 || age > since(started) {
		t.Fatal("read age before the first read", age)
	}
	ageBacklogRead(d, time.Minute)
	if age := backlogReadAge(t, metrics); age < 60 || age > 60+since(started) {
		t.Fatal("read age a minute after startup with no read", age)
	}

	read := time.Now()
	d.observeBacklog(t.Context())
	if age := backlogReadAge(t, metrics); age > since(read) {
		t.Fatal("read age just after a read", age)
	}

	// Reads stop coming: the age grows with the time since the last read.
	ageBacklogRead(d, time.Minute)
	if age := backlogReadAge(t, metrics); age < 60 || age > 60+since(read) {
		t.Fatal("read age a minute after the read", age)
	}

	// A read cancelled by shutdown leaves the age growing.
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	d.backlogNext.Store(0)
	d.observeBacklog(cancelled)
	if age := backlogReadAge(t, metrics); age < 60 {
		t.Fatal("a cancelled read reset the read age", age)
	}

	// Failed reads remove the backlog series but leave the age growing.
	closed, err := pgxpool.NewWithConfig(t.Context(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	d.pool = closed
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	if _, _, ok := backlogSeries(t, metrics); ok {
		t.Fatal("a failed read left the backlog series")
	}
	ageBacklogRead(d, time.Minute)
	if age := backlogReadAge(t, metrics); age < 120 || age > 120+since(read) {
		t.Fatal("read age through a failed read", age)
	}

	// The next successful read, here from a claim pass, starts the age again.
	d.pool = pool
	d.backlogNext.Store(0)
	read = time.Now()
	if _, err := d.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if age := backlogReadAge(t, metrics); age > since(read) {
		t.Fatal("read age after a successful read", age)
	}
}
