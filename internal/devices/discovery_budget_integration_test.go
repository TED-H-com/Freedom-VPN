//go:build integration

package devices

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type discoveryCounter struct{ calls atomic.Int64 }

func (c *discoveryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.calls.Add(1)
	return ctx
}
func (*discoveryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestAT02_KnownPeersUseConstantDatabaseCalls(t *testing.T) {
	const issuer = "https://issuer.example.invalid"
	const subject = "TEST-known"
	env := newD052Env(t, issuer, 3)
	ctx := t.Context()
	m := env.loginMember(issuer, "portal", subject)
	cfg := env.pool.Config()
	tracer := &discoveryCounter{}
	cfg.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	env.adapter.Pool = pool
	add := func(n int) {
		t.Helper()
		peer := fmt.Sprintf("known-%02d", n)
		env.addUpstreamPeer(subject, peer, fmt.Sprintf("100.64.0.%d", n+1))
		if _, err := env.pool.Exec(ctx, `INSERT INTO member_devices(member_id,deployment_id,peer_id) VALUES($1,$2,$3)`, m, env.adapter.DeploymentID, peer); err != nil {
			t.Fatal(err)
		}
	}
	poll := func() int64 {
		t.Helper()
		tracer.calls.Store(0)
		if err := env.adapter.Discover(ctx, env.devices); err != nil {
			t.Fatal(err)
		}
		return tracer.calls.Load()
	}
	add(1)
	poll()
	single := poll()
	for n := 2; n <= 32; n++ {
		add(n)
	}
	many := poll()
	t.Logf("pgx calls 1 peer=%d 32 peers=%d", single, many)
	if single == 0 || many != single {
		t.Fatalf("known peers increased query count from %d to %d", single, many)
	}
}
