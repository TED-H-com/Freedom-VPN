//go:build integration

package devices

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestAT02_DiscoveryKeepsKnownConnectionOnUnmappedAuditFailure(t *testing.T) {
	const issuer = "https://issuer.example.invalid"
	const subject = "TEST-connected"
	env := newD052Env(t, issuer, 2)
	ctx := t.Context()
	member := env.loginMember(issuer, "portal", subject)
	env.grantMember(member, env.revision, time.Hour)
	env.addUpstreamPeer(subject, "known", "100.64.0.49")
	if err := env.adapter.Discover(ctx, env.devices); err != nil {
		t.Fatal(err)
	}
	env.addUpstreamPeer("TEST-unmapped", "unmapped", "100.64.0.50")
	env.upstream.mu.Lock()
	env.upstream.peers["known"]["connected"] = true
	delete(env.upstream.users, "TEST-unmapped")
	env.upstream.mu.Unlock()
	// Reject only the peer decision, independently of identity audit writes.
	if _, err := env.pool.Exec(ctx, `ALTER TABLE external_bindings ADD CONSTRAINT test_peer_failure
 CHECK (external_id <> 'discovery_decision:peer:unmapped')`); err != nil {
		t.Fatal(err)
	}
	var pgErr *pgconn.PgError
	if err := env.adapter.Discover(ctx, env.devices); !errors.As(err, &pgErr) || pgErr.ConstraintName != "test_peer_failure" {
		t.Fatalf("expected peer audit failure for retry, got %v", err)
	}
	var seen bool
	if err := env.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM device_peer_observations o
 JOIN member_devices d ON d.id=o.device_id WHERE d.peer_id='known' AND o.last_connected_at IS NOT NULL)`).Scan(&seen); err != nil || !seen {
		t.Fatalf("lost the known peer's connection on audit failure: seen=%v err=%v", seen, err)
	}
}

type disappearingPeerAdapter struct {
	*NetBirdAdapter
	upstream *d052UpstreamFake
}

func (a disappearingPeerAdapter) ObservePeer(ctx context.Context, deployment, id string) (Peer, error) {
	// Remove the new peer between the poll and the admission inventory read.
	a.upstream.mu.Lock()
	delete(a.upstream.peers, "vanished")
	a.upstream.mu.Unlock()
	return a.NetBirdAdapter.ObservePeer(ctx, deployment, id)
}

func TestAT02_DiscoveryKeepsKnownConnectionOnAdmissionFailure(t *testing.T) {
	const issuer = "https://issuer.example.invalid"
	const subject = "TEST-connected"
	env := newD052Env(t, issuer, 2)
	ctx := t.Context()
	member := env.loginMember(issuer, "portal", subject)
	env.grantMember(member, env.revision, time.Hour)
	env.addUpstreamPeer(subject, "known", "100.64.0.47")
	if err := env.adapter.Discover(ctx, env.devices); err != nil {
		t.Fatal(err)
	}

	env.addUpstreamPeer(subject, "vanished", "100.64.0.48")
	env.upstream.mu.Lock()
	env.upstream.peers["known"]["connected"] = true
	env.upstream.peers["vanished"]["connected"] = true
	env.upstream.mu.Unlock()
	env.devices.Adapter = disappearingPeerAdapter{env.adapter, env.upstream}
	if err := env.adapter.Discover(ctx, env.devices); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("admission error = %v, want db.ErrNotFound for retry", err)
	}
	var count int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM device_peer_observations o
 JOIN member_devices d ON d.id=o.device_id WHERE d.peer_id='known' AND o.last_connected_at IS NOT NULL`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("lost the known peer's connection when the new peer disappeared")
	}
}

func TestAT02_DiscoveryRecordsOnlyVerifiedConnectedPeers(t *testing.T) {
	const issuer = "https://issuer.example.invalid"
	const subject = "TEST-verified"
	env := newD052Env(t, issuer, 3)
	ctx := t.Context()
	m := env.loginMember(issuer, "portal-v1", subject)
	env.grantMember(m, env.revision, 2*time.Hour)
	env.addUpstreamPeer(subject, "active", "100.64.0.45")
	env.addUpstreamPeer(subject, "idle", "100.64.0.46")
	env.upstream.peers["active"]["connected"] = true
	discover := func() {
		t.Helper()
		if err := env.adapter.Discover(ctx, env.devices); err != nil {
			t.Fatal(err)
		}
	}
	read := func() time.Time {
		t.Helper()
		var at time.Time
		var peer string
		var count int
		if err := env.pool.QueryRow(ctx, `SELECT peer_id,last_connected_at,count(*) OVER() FROM device_peer_observations JOIN member_devices ON member_devices.id=device_id`).Scan(&peer, &at, &count); err != nil {
			t.Fatal(err)
		}
		if count != 1 || peer != "active" || at.IsZero() {
			t.Fatalf("observation %s %d %s", peer, count, at)
		}
		return at
	}
	discover()
	initial := read()
	env.upstream.mu.Lock()
	env.upstream.peers["active"]["connected"] = false
	env.upstream.mu.Unlock()
	discover()
	if !read().Equal(initial) {
		t.Fatal("disconnected peer advanced observation")
	}
	future := initial.Add(time.Minute)
	for _, peer := range []netbird.Peer{
		{ID: "active", UserID: "TEST-other", Connected: true},
		{ID: "active", UserID: subject, Connected: true, Ephemeral: true},
	} {
		if err := env.adapter.recordConnections(ctx, []netbird.Peer{peer}, map[string]bool{peer.UserID: true}, future); err != nil {
			t.Fatal(err)
		}
		if !read().Equal(initial) {
			t.Fatal("unverified peer advanced timestamp")
		}
	}
	active := netbird.Peer{ID: "active", UserID: subject, Connected: true}
	if err := env.adapter.recordConnections(ctx, []netbird.Peer{active}, map[string]bool{subject: false}, future); err != nil {
		t.Fatal(err)
	}
	if !read().Equal(initial) {
		t.Fatal("blocked identity attributed")
	}
	for _, when := range []time.Time{future, initial} {
		if err := env.adapter.recordConnections(ctx, []netbird.Peer{active}, map[string]bool{subject: true}, when); err != nil {
			t.Fatal(err)
		}
		if !read().Equal(future) {
			t.Fatal("late snapshot moved time backwards")
		}
	}
}
