//go:build integration

package devices

import (
	"context"
	"crypto/sha256"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pause after PostgreSQL has rolled back the authorization (transaction or
// savepoint), before discovery can write the quota denial.
type discoveryRollbackGate struct {
	once   sync.Once
	paused chan uint32
	resume chan struct{}
}

func (*discoveryRollbackGate) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (g *discoveryRollbackGate) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryEndData) {
	if data.CommandTag.String() == "ROLLBACK" {
		g.once.Do(func() {
			g.paused <- conn.PgConn().PID()
			select {
			case <-g.resume:
			case <-ctx.Done():
			}
		})
	}
}

func TestAT02_DiscoveryOrdersDenialBeforeConcurrentAdmission(t *testing.T) {
	const issuer = "https://issuer.example.invalid"
	const subject = "TEST-order"
	env := newD052Env(t, issuer, 1)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	member := env.loginMember(issuer, "portal", subject)
	env.grantMember(member, env.revision, time.Hour)
	env.addUpstreamPeer(subject, "holder", "100.64.0.64")
	if err := env.adapter.Discover(ctx, env.devices); err != nil {
		t.Fatal(err)
	}
	var holder uuid.UUID
	if err := env.pool.QueryRow(ctx, `SELECT id FROM member_devices WHERE peer_id='holder'`).Scan(&holder); err != nil {
		t.Fatal(err)
	}
	env.addUpstreamPeer(subject, "candidate", "100.64.0.63")

	gate := &discoveryRollbackGate{paused: make(chan uint32, 1), resume: make(chan struct{})}
	cfg := env.pool.Config()
	cfg.ConnConfig.Tracer = gate
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	resume := sync.OnceFunc(func() { close(gate.resume) })
	defer resume()
	poll := func(s *Service) <-chan error {
		done := make(chan error, 1)
		go func() { done <- env.adapter.Discover(ctx, s) }()
		return done
	}
	first := poll(&Service{Pool: pool, Entitlements: env.engine, Adapter: env.adapter})
	var pid uint32
	select {
	case pid = <-gate.paused:
	case err := <-first:
		t.Fatalf("first poll did not roll back a quota denial: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := env.devices.RevokeDevice(ctx, deviceCommand("member", member), holder); err != nil {
		t.Fatal(err)
	}
	second := poll(env.devices)
	// Wait for the next poll to either commit (the old race) or actually
	// block behind the first one. No sleep is used to infer lock ownership.
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
wait:
	for {
		select {
		case err := <-second:
			if err != nil {
				t.Fatal(err)
			}
			second = nil
			break wait
		case <-tick.C:
			var blocked bool
			if err := env.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks
 WHERE database=(SELECT oid FROM pg_database WHERE datname=current_database())
 AND NOT granted AND $1::int = ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked); err != nil {
				t.Fatal(err)
			}
			if blocked {
				break wait
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	resume()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if second != nil {
		if err := <-second; err != nil {
			t.Fatal(err)
		}
	}

	var admitted, correctResource bool
	sum := sha256.Sum256([]byte(discoveryAdmitted))
	if err := env.pool.QueryRow(ctx, `SELECT b.desired_hash=$1,
 (SELECT count(*)=1 AND bool_and(resource=$2) FROM audit_events
 WHERE action='device.authorize' AND after_diff->>'reason'='device_limit_reached')
 FROM external_bindings b JOIN member_devices d ON d.deployment_id=b.deployment_id
 AND b.external_id='discovery_decision:peer:' || d.peer_id
 WHERE d.peer_id='candidate' AND d.status='authorized'`, sum[:], "member:"+member.String()).Scan(&admitted, &correctResource); err != nil {
		t.Fatal(err)
	}
	if !admitted || !correctResource {
		t.Fatalf("stale denial after admission: decision admitted=%t, quota denial attributed to member=%t", admitted, correctResource)
	}
}
