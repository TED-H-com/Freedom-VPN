package heldconns

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The tracer's own contract, driven without a database: an acquire counts
// while it waits and stops counting when it fails, even when it names a
// connection; a release of a connection no tracked context holds is ignored;
// and the peak keeps the most held or waited for at once after the count
// falls again.
func TestTracer_PeakIsTheMostHeldAtOnce(t *testing.T) {
	tracer := NewTracer()
	ctx, work := Track(context.Background())
	acquire := func(err error) *pgx.Conn {
		conn := &pgx.Conn{}
		end := tracer.TraceAcquireStart(ctx, nil, pgxpool.TraceAcquireStartData{})
		tracer.TraceAcquireEnd(end, nil, pgxpool.TraceAcquireEndData{Conn: conn, Err: err})
		return conn
	}
	release := func(conn *pgx.Conn) { tracer.TraceRelease(nil, pgxpool.TraceReleaseData{Conn: conn}) }

	failure := errors.New("TEST acquire failure")
	failed := acquire(failure)
	if work.Held() != 0 || work.Peak() != 1 {
		t.Fatalf("after a failed acquire: held %d peak %d, want 0 and 1", work.Held(), work.Peak())
	}
	release(failed)
	release(&pgx.Conn{})
	if work.Held() != 0 {
		t.Fatalf("releases of connections the work never held changed its count to %d", work.Held())
	}

	first := acquire(nil)
	acquire(failure)
	if work.Held() != 1 || work.Peak() != 2 {
		t.Fatalf("one held and a second given up: held %d peak %d, want 1 and 2", work.Held(), work.Peak())
	}
	second := acquire(nil)
	third := acquire(nil)
	release(third)
	release(second)
	release(first)
	release(first)
	fourth := acquire(nil)
	if work.Held() != 1 || work.Peak() != 3 {
		t.Fatalf("after three at once, a repeated release and one more: held %d peak %d, want 1 and 3", work.Held(), work.Peak())
	}
	release(fourth)
	if work.Held() != 0 || work.Peak() != 3 {
		t.Fatalf("after every release: held %d peak %d, want 0 and 3", work.Held(), work.Peak())
	}

	// An acquire on a context that is not tracked counts nothing and is not
	// held for a release.
	other := context.Background()
	conn := &pgx.Conn{}
	tracer.TraceAcquireEnd(tracer.TraceAcquireStart(other, nil, pgxpool.TraceAcquireStartData{}), nil, pgxpool.TraceAcquireEndData{Conn: conn})
	if _, ok := tracer.held.Load(conn); ok || work.Held() != 0 {
		t.Fatalf("an untracked acquire was counted: held %d", work.Held())
	}
}
