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

// SendBatch bypasses TraceQueryStart. Count each submitted statement, even
// when several fit into the same network round trip.
func (c *discoveryCounter) TraceBatchStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceBatchStartData) context.Context {
	c.calls.Add(int64(data.Batch.Len()))
	return ctx
}
func (*discoveryCounter) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (*discoveryCounter) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

func seedPeerDenials(t *testing.T, env *d052Env, peers []string) {
	t.Helper()
	ctx := t.Context()
	if err := pgx.BeginFunc(ctx, env.pool, func(tx pgx.Tx) error {
		for _, id := range peers {
			if _, err := noteDiscoveryDecision(ctx, tx, env.adapter.DeploymentID, "peer:"+id, "identity_unmapped"); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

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
	var peers []string
	add := func(n int) {
		t.Helper()
		peer := fmt.Sprintf("known-%02d", n)
		peers = append(peers, peer)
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
	seedPeerDenials(t, env, peers)
	singleReset := poll()
	for n := 2; n <= 32; n++ {
		add(n)
	}
	many := poll()
	seedPeerDenials(t, env, peers)
	manyReset := poll()
	t.Logf("pgx calls with denials to reset 1 peer=%d 32 peers=%d", singleReset, manyReset)
	if singleReset == 0 || manyReset != singleReset {
		t.Errorf("resetting denials increased query count from %d to %d", singleReset, manyReset)
	}
	t.Logf("pgx calls 1 peer=%d 32 peers=%d", single, many)
	if single == 0 || many != single {
		t.Fatalf("known peers increased query count from %d to %d", single, many)
	}
}
