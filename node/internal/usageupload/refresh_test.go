package usageupload

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/node/internal/usagestore"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
)

// refreshRig is an idle node: two events, both acknowledged in epoch A.
type refreshRig struct {
	mu    sync.Mutex
	now   time.Time
	start time.Time
	slept []time.Duration
	store *usagestore.Store
	priv  ed25519.PrivateKey
}

func (r *refreshRig) clock() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

func (r *refreshRig) sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now.Sub(r.start) > 2*time.Hour {
		// A broken refresh would otherwise idle forever.
		return errors.New("refresh rig: idle for two hours")
	}
	r.slept = append(r.slept, d)
	r.now = r.now.Add(d)
	return nil
}

func (r *refreshRig) checkpoint(t *testing.T, epoch uuid.UUID, highest uint64, recovery bool) []byte {
	t.Helper()
	cp := api.UsageCheckpoint{
		LedgerEpoch: epoch, IssuedAt: r.clock(),
		HighestContiguousSeq: decstr.U64(highest), MaxSeenSeq: decstr.U64(highest),
		MissingRanges:    []api.SeqRange{},
		RecoveryRecordId: presence.NewNullNullable[uuid.UUID](),
		NodeId:           upNode, NodeIncarnationId: upInc,
	}
	if recovery {
		cp.RecoveryRecordId = presence.NewNullableWithValue(uuid.MustParse("33333333-3333-4333-8333-333333333333"))
	}
	env, err := envelope.Sign(cp, r.priv, "recovery-test")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := env.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newRefreshRig(t *testing.T) *refreshRig {
	t.Helper()
	now := time.Date(2026, 10, 28, 18, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	trust, err := envelope.NewNodeTrustStore(envelope.TrustedKey{
		KeyID: "recovery-test", PublicKey: pub,
		Purposes:  []envelope.Purpose{envelope.PurposeRecovery},
		NotBefore: now.Add(-time.Hour),
		NotAfter:  now.Add(24 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	r := &refreshRig{now: now, start: now, priv: priv}
	r.store = seed(t, 2, usagestore.Options{Trust: trust, Now: r.clock})
	if err := r.store.ApplyCheckpoint(context.Background(), r.checkpoint(t, epochA, 2, false), now); err != nil {
		t.Fatal(err)
	}
	h, err := r.store.Head(context.Background())
	if err != nil || h.LedgerEpoch != epochA || h.AckedThrough != 2 {
		t.Fatalf("idle node not set up: %+v %v", h, err)
	}
	return r
}

func (r *refreshRig) uploader(t *testing.T, tr Transport) *Uploader {
	t.Helper()
	u, err := New(Config{Store: r.store, Transport: tr, Sleep: r.sleep, Now: r.clock, Interval: time.Minute, Rand: func() float64 { return 0.5 }})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// TestIdleRefreshReplaysAfterRestore: a node with nothing to send learns a
// new ledger epoch from the idle checkpoint refresh, not only from traffic,
// and its lost events go back to central on the next batch.
func TestIdleRefreshReplaysAfterRestore(t *testing.T) {
	r := newRefreshRig(t)
	epochB := uuid.MustParse("44444444-4444-4444-8444-444444444444")
	restored := r.checkpoint(t, epochB, 0, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var gets []time.Time
	tr := &fakeTR{
		getFn: func() (int, []byte, error) {
			gets = append(gets, r.clock())
			return 200, restored, nil
		},
		postFn: func(string, []byte) (int, []byte, time.Duration, error) {
			cancel()
			return 503, nil, 0, nil
		},
	}
	u := r.uploader(t, tr)
	// The post cancels the run, so Run returns that batch's 503.
	if err := u.Run(ctx); err == nil || ctx.Err() == nil {
		t.Fatalf("Run: %v", err)
	}
	if len(gets) != 1 {
		t.Fatalf("checkpoint reads = %d, want 1", len(gets))
	}
	if idle := gets[0].Sub(r.start); idle < DefaultCheckpointRefresh {
		t.Fatalf("refresh after %v idle, want at least %v", idle, DefaultCheckpointRefresh)
	}
	if u.NeedsRestore() {
		t.Fatal("a successful refresh left a restore pending")
	}
	h, err := r.store.Head(context.Background())
	if err != nil || h.LedgerEpoch != epochB || h.AckedThrough != 0 {
		t.Fatalf("refresh did not adopt the restored epoch: %+v %v", h, err)
	}
	posts := tr.calls()
	if len(posts) != 1 {
		t.Fatalf("posts = %d, want 1", len(posts))
	}
	body := string(posts[0].body)
	if !strings.Contains(body, epochB.String()) || !strings.Contains(body, `"event_seq":"1"`) || !strings.Contains(body, `"event_seq":"2"`) {
		t.Fatalf("replay batch does not carry both lost events in the new epoch: %s", body)
	}
}

// TestIdleRefreshQuietWithinPeriod: an idle node reads the checkpoint once
// per period, and a same-epoch checkpoint changes nothing.
func TestIdleRefreshQuietWithinPeriod(t *testing.T) {
	r := newRefreshRig(t)
	same := r.checkpoint(t, epochA, 2, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gets := 0
	tr := &fakeTR{
		getFn: func() (int, []byte, error) {
			gets++
			if gets == 3 {
				cancel()
			}
			return 200, same, nil
		},
		postFn: func(string, []byte) (int, []byte, time.Duration, error) {
			t.Error("idle node posted a batch")
			return 500, nil, 0, nil
		},
	}
	u := r.uploader(t, tr)
	if err := u.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run: %v", err)
	}
	if idle := r.clock().Sub(r.start); idle < 3*DefaultCheckpointRefresh || idle > 3*DefaultCheckpointRefresh+3*time.Minute {
		t.Fatalf("three refreshes took %v of idle time", idle)
	}
	h, err := r.store.Head(context.Background())
	if err != nil || h.LedgerEpoch != epochA || h.AckedThrough != 2 {
		t.Fatalf("same-epoch refresh changed the store: %+v %v", h, err)
	}
}

// TestIdleRefreshFailureWaitsForNextPeriod: a failed refresh does not set
// NeedsRestore, so the agent step does not fetch on every tick, and Run
// keeps going.
func TestIdleRefreshFailureWaitsForNextPeriod(t *testing.T) {
	r := newRefreshRig(t)
	lower := r.checkpoint(t, epochA, 1, false) // same epoch, lower ACK
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gets := 0
	var u *Uploader
	tr := &fakeTR{
		getFn: func() (int, []byte, error) {
			gets++
			if gets > 1 && u.NeedsRestore() {
				t.Errorf("refresh %d: the failed refresh before it asked the agent for a restore", gets)
			}
			switch gets {
			case 1:
				return 503, []byte("busy"), nil
			case 2:
				return 200, lower, nil
			}
			cancel()
			return 404, nil, nil
		},
		postFn: func(string, []byte) (int, []byte, time.Duration, error) {
			t.Error("idle node posted a batch")
			return 500, nil, 0, nil
		},
	}
	u = r.uploader(t, tr)
	if err := u.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run: %v", err)
	}
	if gets != 3 {
		t.Fatalf("checkpoint reads = %d, want 3", gets)
	}
	if u.NeedsRestore() {
		t.Fatal("a failed idle refresh asked the agent for a restore")
	}
	h, err := r.store.Head(context.Background())
	if err != nil || h.LedgerEpoch != epochA || h.AckedThrough != 2 {
		t.Fatalf("a refused checkpoint changed the store: %+v %v", h, err)
	}
}

// TestRefreshWaitsAfterRestoreAndUploads: Restore at startup and a sent
// batch both restart the refresh period.
func TestRefreshWaitsAfterRestoreAndUploads(t *testing.T) {
	r := newRefreshRig(t)
	tr := &fakeTR{getFn: func() (int, []byte, error) { return 404, nil, nil }}
	u := r.uploader(t, tr)
	if u.refreshDue() {
		t.Fatal("refresh due at construction")
	}
	r.now = r.now.Add(DefaultCheckpointRefresh)
	if !u.refreshDue() {
		t.Fatal("refresh not due after a full idle period")
	}
	if err := u.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	if u.refreshDue() {
		t.Fatal("refresh due right after Restore")
	}
	r.now = r.now.Add(DefaultCheckpointRefresh - time.Second)
	u.lastSend = r.now
	r.now = r.now.Add(2 * time.Second)
	if u.refreshDue() {
		t.Fatal("refresh due right after an upload")
	}
}
