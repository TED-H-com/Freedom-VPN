// Package heldconns counts the database connections one piece of work, such
// as an HTTP request, holds from a pgx pool at the same time.
//
// A request that holds one connection and asks for a second can wait on a
// full pool while it keeps the first, so the most it holds at once bounds how
// many requests a pool of a given size serves without waiting on each other.
// A Tracer installed as the pool's tracer sees every acquire and release; an
// acquire whose context came from Track counts toward that context's Work
// from the moment it starts waiting until the connection is released, or
// until the acquire fails.
package heldconns

import (
	"context"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Tracer is a pgx connection tracer for a pool. Set it as
// pgxpool.Config.ConnConfig.Tracer before the pool is created; pgxpool then
// reports each acquire and release to it. It does nothing for queries.
//
// pgxpool reports no release for a connection taken out of the pool with
// pgxpool.Conn.Hijack, so such a connection stays counted toward its Work;
// TestNoHijackBesideTheTracer keeps Hijack out of code that opens pools.
type Tracer struct {
	held sync.Map // *pgx.Conn -> *Work
}

// NewTracer returns a Tracer that has seen no acquire.
func NewTracer() *Tracer { return &Tracer{} }

var (
	_ pgx.QueryTracer       = (*Tracer)(nil)
	_ pgxpool.AcquireTracer = (*Tracer)(nil)
	_ pgxpool.ReleaseTracer = (*Tracer)(nil)
)

// Work counts the connections one tracked context holds or is waiting for,
// and the most it has held or waited for at once. It is safe for concurrent
// use.
type Work struct {
	mu   sync.Mutex
	held int
	peak int
}

type workKey struct{}

// Track returns a context whose acquires, from a pool traced by a Tracer,
// count toward the returned Work. Contexts derived from it count toward the
// same Work; Track on a tracked context starts a new one.
func Track(ctx context.Context) (context.Context, *Work) {
	w := &Work{}
	return context.WithValue(ctx, workKey{}, w), w
}

// Held is the number of connections the work holds or waits for now.
func (w *Work) Held() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.held
}

// Peak is the most connections the work has held or waited for at the same
// time.
func (w *Work) Peak() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.peak
}

func (w *Work) acquired() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.held++
	w.peak = max(w.peak, w.held)
}

func (w *Work) released() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.held--
}

// TraceAcquireStart counts an acquire on a tracked context toward its Work as
// soon as it starts waiting, so a request that already holds a connection and
// gives up waiting for a second one still reaches a peak of two.
func (*Tracer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	if w, _ := ctx.Value(workKey{}).(*Work); w != nil {
		w.acquired()
	}
	return ctx
}

// TraceAcquireEnd keeps counting a connection handed out on a tracked context
// until the connection is released, and ends the count of an acquire that
// failed. pgxpool calls it with the context TraceAcquireStart returned.
func (t *Tracer) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	w, _ := ctx.Value(workKey{}).(*Work)
	if w == nil {
		return
	}
	if data.Err != nil || data.Conn == nil {
		w.released()
		return
	}
	t.held.Store(data.Conn, w)
}

// TraceRelease ends the count of a connection acquired on a tracked context.
// pgxpool calls it before the connection goes back to the pool, so no other
// acquire can be handed the same connection first.
func (t *Tracer) TraceRelease(_ *pgxpool.Pool, data pgxpool.TraceReleaseData) {
	if v, ok := t.held.LoadAndDelete(data.Conn); ok {
		v.(*Work).released()
	}
}

// TraceQueryStart leaves the context as it is.
func (*Tracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

// TraceQueryEnd does nothing.
func (*Tracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
