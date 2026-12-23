//go:build integration

package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Read the server's reply so COMMIT has executed, then lose the reply
// before the command sees it. All read-back uses a separate pool.
type lostCommit struct {
	io.Reader
	committing atomic.Bool
}

func (c *lostCommit) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	c.committing.Store(strings.EqualFold(q.SQL, "commit"))
	return ctx
}
func (*lostCommit) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (c *lostCommit) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	if n > 0 && c.committing.Load() {
		return 0, io.ErrUnexpectedEOF
	}
	return n, err
}

func Test17_4_LostCommitRequiresReadBack(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	svc, err := usage.NewService(usage.Config{Pool: pool})
	if err != nil {
		t.Fatal(err)
	}
	lost := func(args ...string) string {
		t.Helper()
		cfg := pool.Config()
		c := new(lostCommit)
		cfg.ConnConfig.Tracer = c
		cfg.ConnConfig.BuildFrontend = func(r io.Reader, w io.Writer) *pgproto3.Frontend {
			c.Reader = r
			return pgproto3.NewFrontend(c, w)
		}
		p, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		client, err := usage.NewService(usage.Config{Pool: p})
		if err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		fault := Run(ctx, client, args, io.Discard)
		if code := finish(&stderr, fault); code != 1 || !strings.Contains(stderr.String(), lostWords) {
			t.Fatalf("exit %d, %s", code, stderr.String())
		}
		return stderr.String()
	}
	actor := uuid.NewString()
	if _, err = svc.HoldWorker(ctx, actor, "TEST ONLY initial"); err != nil {
		t.Fatal(err)
	}
	release := lost("release-worker", "--actor", actor)
	if h, err := svc.WorkerHold(ctx); err != nil || h.Held {
		t.Fatal("release did not commit", err)
	}
	next, err := svc.HoldWorker(ctx, uuid.NewString(), "TEST ONLY new recovery")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(release, "again is safe") || !strings.Contains(release, "changed_by") || !strings.Contains(release, "updated_at") || !strings.Contains(release, "do not retry") {
		t.Errorf("unsafe advice for newer hold: %s", release)
	}
	if h, err := svc.WorkerHold(ctx); err != nil || h != next {
		t.Fatal("read-back changed the new hold", err)
	}
	if _, err = svc.ReleaseWorker(ctx, next.ChangedBy, "TEST ONLY done"); err != nil {
		t.Fatal(err)
	}

	rebuild := lost("rebuild-projection", "--actor", actor, "--reason", "TEST ONLY totals")
	var id uuid.UUID
	if err = pool.QueryRow(ctx, `SELECT (after_diff->>'outbox_event_id')::uuid FROM audit_events WHERE action='usage_ledger.queue_projection_rebuild' AND after_diff->>'actor'=$1`, actor).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.RebuildProjection(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE outbox_events SET attempt=1,delivered_at=clock_timestamp(),delivery_receipt='usage_projection_generation:2' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"do not retry", "usage_ledger.queue_projection_rebuild", "outbox_event_id", "projection-rebuild-status --event-id"} {
		if !strings.Contains(rebuild, word) || strings.Contains(rebuild, "again is safe") {
			t.Errorf("unsafe advice for a delivered event: %s", rebuild)
			break
		}
	}
	var out bytes.Buffer
	if err = Run(ctx, svc, []string{"projection-rebuild-status", "--event-id", id.String()}, &out); err != nil || !strings.Contains(out.String(), "delivered") {
		t.Fatal("rebuild read-back", err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type=$1`, usage.ProjectionRebuildEvent).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate rebuild", err)
	}
}
