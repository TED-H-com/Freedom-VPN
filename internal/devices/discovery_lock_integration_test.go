//go:build integration

package devices

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type discoveryQueryHook func(context.Context, *pgx.Conn, pgx.TraceQueryStartData)

func (hook discoveryQueryHook) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	hook(ctx, conn, data)
	return ctx
}

func (discoveryQueryHook) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestAT02_DiscoveryDenialSurvivesWorkerDeadline(t *testing.T) {
	s, member, peers := setupDevices(t)
	ctx := t.Context()
	if _, err := s.AuthorizeDevice(ctx, deviceCommand("system", member), peers[0]); err != nil {
		t.Fatal(err)
	}

	var worker context.Context
	var cancelAttempt context.CancelFunc
	var expiredDuringAudit bool
	cfg := s.Pool.Config()
	cfg.ConnConfig.Tracer = discoveryQueryHook(func(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) {
		if cancelAttempt != nil && strings.HasPrefix(data.SQL, "SELECT b.member_id FROM netbird_user_bindings") {
			cancelAttempt()
		}
		if strings.HasPrefix(data.SQL, "INSERT INTO audit_events") && len(data.Args) > 3 && data.Args[3] == "device.authorize" && worker.Err() == nil {
			// The decision marker has been written but the audit and commit
			// are still outstanding. Let the actual worker deadline expire.
			select {
			case <-worker.Done():
				expiredDuringAudit = ctx.Err() == nil
			case <-ctx.Done():
			}
		}
	})
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Pool: pool, Entitlements: s.Entitlements}
	worker, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, decision := svc.authorizeDevice(worker, deviceCommand("system", member), peers[1], true)
	if !expiredDuringAudit || !errors.Is(worker.Err(), context.DeadlineExceeded) {
		t.Fatalf("worker did not expire during the detached audit: %v", decision)
	}
	var audits, markers int
	hash := sha256.Sum256([]byte("device_limit_reached"))
	if err := s.Pool.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM audit_events WHERE action='device.authorize' AND result='denied' AND after_diff->>'reason'='device_limit_reached'),
 (SELECT count(*) FROM external_bindings WHERE deployment_id=$1 AND external_id=$2 AND desired_hash=$3)`,
		peers[1].DeploymentID, "discovery_decision:peer:"+peers[1].ID, hash[:]).Scan(&audits, &markers); err != nil {
		t.Fatal(err)
	}
	if audits != 1 || markers != 1 || !errors.Is(decision, ErrLimit) {
		t.Fatalf("quota denial after worker deadline: audits=%d markers=%d decision=%v", audits, markers, decision)
	}

	// A canceled worker must not start another authorization or denial.
	if _, err := svc.authorizeDevice(worker, deviceCommand("system", member), peers[1], true); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired worker attempted authorization: %v", err)
	}
	// Cancellation during authorization must still interrupt the read.
	attempt, cancelAttempt := context.WithCancel(ctx)
	defer cancelAttempt()
	if _, err := svc.authorizeDevice(attempt, deviceCommand("system", member), peers[0], true); !errors.Is(err, context.Canceled) {
		t.Fatalf("authorization ignored worker cancellation: %v", err)
	}
}

func TestAT02_DiscoverySavesConnectionsBeforeDecisionLocks(t *testing.T) {
	const issuer = "https://issuer.example.invalid"
	const subject = "TEST-connections"
	env := newD052Env(t, issuer, 2)
	ctx := t.Context()
	member := env.loginMember(issuer, "portal", subject)
	env.grantMember(member, env.revision, time.Hour)
	env.addUpstreamPeer(subject, "a", "100.64.0.11")
	env.addUpstreamPeer(subject, "b", "100.64.0.12")
	if err := env.adapter.Discover(ctx, env.devices); err != nil {
		t.Fatal(err)
	}
	env.upstream.mu.Lock()
	env.upstream.peers["a"]["connected"] = true
	env.upstream.mu.Unlock()

	for _, state := range []string{"first denial in flight", "committed denial to reset"} {
		t.Run(state, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			if _, err := env.pool.Exec(ctx, `DELETE FROM device_peer_observations`); err != nil {
				t.Fatal(err)
			}
			peer := Peer{DeploymentID: env.adapter.DeploymentID, ID: "b"}
			committed := state == "committed denial to reset"
			if committed {
				if err := env.devices.recordDiscoveryDenial(ctx, deviceCommand("system", member), peer, member, ErrUnmapped); err != nil {
					t.Fatal(err)
				}
			}
			holder, err := env.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer holder.Rollback(t.Context())
			if err := lockDiscoveryDecisions(ctx, holder, peer.DeploymentID, "peer:b"); err != nil {
				t.Fatal(err)
			}
			if !committed {
				if err := recordDenialTx(ctx, holder, deviceCommand("system", member), peer, member, "identity_unmapped", true); err != nil {
					t.Fatal(err)
				}
			}

			done := make(chan struct{})
			var pollErr error
			go func() {
				defer close(done)
				pollErr = env.adapter.Discover(ctx, env.devices)
			}()
			defer func() {
				cancel()
				<-done
			}()
			// Observe either completion or an actual wait behind B. In both
			// cases A must already be durable before releasing B's lock.
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			var blocked bool
		wait:
			for !blocked {
				select {
				case <-done:
					break wait
				case <-tick.C:
					if err := holder.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks
 WHERE database=(SELECT oid FROM pg_database WHERE datname=current_database()) AND NOT granted
 AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&blocked); err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			var seen bool
			if err := holder.QueryRow(ctx, `SELECT EXISTS(SELECT FROM device_peer_observations o
 JOIN member_devices d ON d.id=o.device_id WHERE d.peer_id='a' AND o.last_connected_at IS NOT NULL)`).Scan(&seen); err != nil {
				t.Fatal(err)
			}
			if err := holder.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			<-done
			if pollErr != nil {
				t.Fatal(pollErr)
			}
			if !seen || blocked != committed {
				t.Fatalf("before B's lock was released: A recorded=%t, poll waiting=%t", seen, blocked)
			}
		})
	}
}

func TestAT02_DiscoveryBoundsDecisionLocks(t *testing.T) {
	const issuer = "https://issuer.example.invalid"
	const subject = "TEST-lock-budget"
	const inventory = 256
	env := newD052Env(t, issuer, 3)
	ctx := t.Context()
	member := env.loginMember(issuer, "portal", subject)
	peers := make([]string, inventory)
	for i := range peers {
		peers[i] = fmt.Sprintf("known-%03d", i)
		env.addUpstreamPeer(subject, peers[i], fmt.Sprintf("100.64.%d.%d", i/128, i%128+1))
	}
	if _, err := env.pool.Exec(ctx, `INSERT INTO member_devices(member_id,deployment_id,peer_id)
 SELECT $1,$2,unnest($3::text[])`, member, env.adapter.DeploymentID, peers); err != nil {
		t.Fatal(err)
	}

	// Transaction advisory locks accumulate until COMMIT. Inspect the
	// backend from another connection immediately before each commit.
	peak := -1
	cfg := env.pool.Config()
	cfg.ConnConfig.Tracer = discoveryQueryHook(func(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) {
		if !strings.EqualFold(data.SQL, "commit") {
			return
		}
		var held int
		if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks
 WHERE pid=$1 AND locktype='advisory' AND granted`, conn.PgConn().PID()).Scan(&held); err != nil {
			t.Error(err)
		}
		peak = max(peak, held)
	})
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	env.adapter.Pool = pool
	poll := func(denied, want int) {
		t.Helper()
		seedPeerDenials(t, env, peers[:denied])
		peak = -1
		if err := env.adapter.Discover(ctx, env.devices); err != nil {
			t.Fatal(err)
		}
		t.Logf("known=%d denials to reset=%d peak advisory locks=%d", inventory, denied, peak)
		if peak != want {
			t.Errorf("held %d advisory locks, want %d", peak, want)
		}
		sum := sha256.Sum256([]byte(discoveryAdmitted))
		var remaining int
		if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM external_bindings
 WHERE external_id LIKE 'discovery_decision:peer:%' AND desired_hash<>$1`, sum[:]).Scan(&remaining); err != nil || remaining != 0 {
			t.Fatalf("remaining denials=%d err=%v", remaining, err)
		}
	}
	poll(0, 0)
	poll(1, 1)
	poll(inventory, 8)
	poll(0, 0) // Previously denied, now admitted.
}
