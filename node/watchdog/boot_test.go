package watchdog

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/node/internal/agentstore"
	"github.com/google/uuid"
)

// Provide only the live read operations. Any call to a write method fails
// this test, even if the operation's error would have been ignored.
type servingReader struct {
	enforce.Executor
	nft, tc int
}

func (r *servingReader) Output(_ context.Context, name string, args ...string) ([]byte, error) {
	switch name {
	case "nft":
		r.nft++
		return []byte(`{"nftables":[{"table":{"family":"inet","name":"fvpn"}}]}`), nil
	case "tc":
		r.tc++
	}
	return nil, errors.New("TEST ONLY unavailable")
}

func TestAT25_KeepServingOnNetbirdRestart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	now := time.Minute
	w := &Watch{
		BootID:  uuid.New(),
		NowMono: func() (time.Duration, error) { return now, nil },
		Config: Config{
			StateDir: dir, LockPath: filepath.Join(dir, "lock"), HeartbeatPath: filepath.Join(dir, "heartbeat"),
			WatchdogStaleSeconds: 30,
			Datapath:             DatapathConfig{MemberIngress: "fv-fh", Uplink: "fv-ih", SNAT: "192.0.2.37"},
		},
	}
	beat := Beat{BootID: w.BootID, Serving: true, BaselineOK: true, Generation: 3, Mono: now, Wall: time.Now(), PolicyExpires: now + 10*time.Second}
	if err := WriteHeartbeat(w.Config.HeartbeatPath, beat); err != nil {
		t.Fatal(err)
	}
	db, err := agentstore.Open(filepath.Join(dir, "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	member := uuid.New()
	model := enforce.Model{
		Generation: 3, NowMono: now - time.Second,
		Datapath: enforce.Datapath{MemberIngress: "fv-fh", Uplink: "fv-ih", SNAT: netip.MustParseAddr("192.0.2.37")},
	}
	data, err := json.Marshal(map[string]any{"model": model, "assignments": map[uuid.UUID]uint16{member: 42}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMeta(ctx, "retained_applied", string(data)); err != nil {
		t.Fatal(err)
	}
	reader := &servingReader{}
	// First exercise the production verifier. A live failure must reject
	// activation without replacing a fresh serving generation.
	if err := w.BootBaseline(ctx, reader); err == nil || reader.nft != 2 || reader.tc == 0 {
		t.Fatalf("missing live serving checks: %v, reads %d/%d", err, reader.nft, reader.tc)
	}
	// Substitute a successful kernel verdict only. Require the original
	// install sample and class assignments from the live WAL database.
	calls := 0
	verify := func(_ context.Context, ex enforce.Executor, m enforce.Model, classes map[uuid.UUID]uint16) (enforce.ServingEvidence, error) {
		calls++
		if ex != reader || m.Generation != model.Generation || m.NowMono != model.NowMono || classes[member] != 42 {
			t.Fatal("wrong retained generation, install sample or assignments")
		}
		return enforce.ServingEvidence{}, nil
	}
	for _, install := range []bool{false, true} {
		if err := w.confirmEnforcement(ctx, reader, install, verify); err != nil {
			t.Fatal(err)
		}
	}
	expires := func(ctx context.Context, ex enforce.Executor, m enforce.Model, classes map[uuid.UUID]uint16) (enforce.ServingEvidence, error) {
		now = beat.PolicyExpires
		return verify(ctx, ex, m, classes)
	}
	if err := w.confirmEnforcement(ctx, reader, false, expires); err == nil || calls != 3 {
		t.Fatalf("deadline crossed during verification: %v, calls %d", err, calls)
	}
	now = beat.Mono
	beat.Generation++
	if err := WriteHeartbeat(w.Config.HeartbeatPath, beat); err != nil {
		t.Fatal(err)
	}
	if err := w.confirmEnforcement(ctx, reader, false, verify); err == nil || calls != 3 {
		t.Fatal("stale model accepted")
	}
}
