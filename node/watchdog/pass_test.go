package watchdog

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/node/internal/nodelock"
)

// failingEnforcer reports the baseline present as told and fails every write.
type failingEnforcer struct {
	present bool
	err     error
	calls   int
}

func (f *failingEnforcer) Baseline(context.Context, enforce.Datapath) error {
	f.calls++
	return f.err
}

func (f *failingEnforcer) BaselinePresent(context.Context) (bool, error) { return f.present, nil }

func Test16_3_PassSaysWhatItDid(t *testing.T) {
	ctx := context.Background()

	w, x, _, _ := watchRig(t)
	p, err := w.Pass(ctx)
	if err != nil || p.Outcome != OutcomeHealthy || p.Cause != "" || x.calls != 0 {
		t.Fatalf("healthy pass: %+v %v calls=%d", p, err, x.calls)
	}

	w, x, b, _ := watchRig(t)
	b.Mono -= 31 * 1e9
	if err := WriteHeartbeat(w.Config.HeartbeatPath, b); err != nil {
		t.Fatal(err)
	}
	p, err = w.Pass(ctx)
	if err != nil || p.Outcome != OutcomeBaselineWritten || p.Cause != CauseHeartbeatStale || x.calls != 1 {
		t.Fatalf("stale pass: %+v %v calls=%d", p, err, x.calls)
	}
	if p.Beat.Generation != b.Generation || p.Mono <= p.Beat.Mono {
		t.Fatalf("stale pass reading: %+v", p)
	}

	w, _, b, _ = watchRig(t)
	sentinel := errors.New("nft: exit status 1")
	f := &failingEnforcer{present: true, err: sentinel}
	w.Enforce = f
	b.BaselineOK = false
	if err := WriteHeartbeat(w.Config.HeartbeatPath, b); err != nil {
		t.Fatal(err)
	}
	p, err = w.Pass(ctx)
	var se *StepError
	if p.Outcome != OutcomeBaselineFailed || p.Cause != CauseBaselineUnverified || f.calls != 1 ||
		!errors.As(err, &se) || se.Step != StepBaseline || !errors.Is(err, sentinel) {
		t.Fatalf("failed write: %+v %v calls=%d", p, err, f.calls)
	}

	w, x, b, _ = watchRig(t)
	w.Config.LockPath = filepath.Join(t.TempDir(), "node.lock")
	held, err := nodelock.TryAcquire(w.Config.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	b.Mono -= 31 * 1e9
	if err := WriteHeartbeat(w.Config.HeartbeatPath, b); err != nil {
		t.Fatal(err)
	}
	p, err = w.Pass(ctx)
	held.Release()
	if err != nil || p.Outcome != OutcomeLockBusy || p.Cause != "" || x.calls != 0 {
		t.Fatalf("busy lock: %+v %v calls=%d", p, err, x.calls)
	}

	w, x, _, _ = watchRig(t)
	w.Config.Datapath.SNAT = "not-an-address"
	p, err = w.Pass(ctx)
	if p.Outcome != OutcomeNotRun || !errors.As(err, &se) || se.Step != StepDatapath || x.calls != 0 {
		t.Fatalf("bad snat: %+v %v", p, err)
	}

	w, x, _, _ = watchRig(t)
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.Config.LockPath = filepath.Join(file, "node.lock")
	p, err = w.Pass(ctx)
	if p.Outcome != OutcomeNotRun || !errors.As(err, &se) || se.Step != StepLock || x.calls != 0 {
		t.Fatalf("lock under a file: %+v %v", p, err)
	}
	if ErrorKind(err) != "failed" {
		t.Fatalf("lock under a file: kind %q", ErrorKind(err))
	}

	w, _, _, _ = watchRig(t)
	w.Enforce = nil
	p, err = w.Pass(ctx)
	if p.Outcome != OutcomeNotRun || !errors.As(err, &se) || se.Step != StepEnforcer {
		t.Fatalf("no enforcer: %+v %v", p, err)
	}
}

func Test16_3_CheckNeverLocksOrWrites(t *testing.T) {
	ctx := context.Background()
	w, x, b, _ := watchRig(t)
	w.Config.LockPath = filepath.Join(t.TempDir(), "node.lock")
	held, err := nodelock.TryAcquire(w.Config.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()

	p, err := w.Check(ctx)
	if err != nil || p.Outcome != OutcomeHealthy || p.Cause != "" || x.calls != 0 {
		t.Fatalf("healthy check: %+v %v calls=%d", p, err, x.calls)
	}

	b.Mono -= 31 * 1e9
	if err := WriteHeartbeat(w.Config.HeartbeatPath, b); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(w.Config.HeartbeatPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err = w.Check(ctx)
	if err != nil || p.Outcome != OutcomeWouldWrite || p.Cause != CauseHeartbeatStale || x.calls != 0 {
		t.Fatalf("stale check: %+v %v calls=%d", p, err, x.calls)
	}
	after, err := os.ReadFile(w.Config.HeartbeatPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("check changed the heartbeat: %v", err)
	}

	x.present = 0
	b.Mono += 31 * 1e9
	if err := WriteHeartbeat(w.Config.HeartbeatPath, b); err != nil {
		t.Fatal(err)
	}
	p, err = w.Check(ctx)
	if err != nil || p.Outcome != OutcomeWouldWrite || p.Cause != CauseBaselineMissing || x.calls != 0 {
		t.Fatalf("missing table check: %+v %v calls=%d", p, err, x.calls)
	}

	w.Config.Datapath.SNAT = "192.0.2.300"
	var se *StepError
	if _, err := w.Check(ctx); !errors.As(err, &se) || se.Step != StepDatapath {
		t.Fatalf("bad snat check: %v", err)
	}
}

func Test16_3_RunLogsAFailedPassOnceUntilItRecovers(t *testing.T) {
	w, _, _, log := watchRig(t)
	secret := "/var/lib/vpn-node/private-detail"
	failed := &StepError{Step: StepBaseline, Err: errors.New("nft: " + secret)}

	last := w.notePass(failed, "")
	last = w.notePass(failed, last)
	last = w.notePass(&StepError{Step: StepLock, Err: &os.PathError{Op: "open", Path: secret, Err: os.ErrPermission}}, last)
	last = w.notePass(nil, last)
	last = w.notePass(nil, last)
	if last != "" {
		t.Fatalf("key after recovery: %q", last)
	}

	out := log.String()
	if strings.Contains(out, secret) || strings.Contains(out, "nft:") {
		t.Fatalf("log carries error text: %s", out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	want := []string{
		`"msg":"watchdog pass failed","writer":"watchdog","step":"baseline","kind":"failed"`,
		`"msg":"watchdog pass failed","writer":"watchdog","step":"lock","kind":"permission_denied"`,
		`"msg":"watchdog pass recovered","writer":"watchdog"`,
	}
	if len(lines) != len(want) {
		t.Fatalf("log lines %d, want %d:\n%s", len(lines), len(want), out)
	}
	for i, line := range lines {
		if !strings.Contains(line, want[i]) {
			t.Fatalf("line %d = %s, want it to hold %s", i, line, want[i])
		}
	}
}

func Test16_3_LoadConfigNamesMissingDatapathSettings(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct{ body, want string }{
		{`{"datapath":{"member_ingress":"fv-fh","uplink":"fv-ih"}}`,
			"watchdog: datapath is incomplete: datapath.snat is not set"},
		{`{"datapath":{"uplink":"fv-ih"}}`,
			"watchdog: datapath is incomplete: datapath.member_ingress and datapath.snat are not set"},
		{`{}`,
			"watchdog: datapath is incomplete: datapath.member_ingress, datapath.uplink and datapath.snat are not set"},
	} {
		path := filepath.Join(dir, "agent.json")
		if err := os.WriteFile(path, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil || err.Error() != c.want {
			t.Fatalf("%s: %v, want %q", c.body, err, c.want)
		}
	}
	path := filepath.Join(dir, "agent.json")
	if err := os.WriteFile(path, []byte(`{"datapath":{"member_ingress":"fv-fh","uplink":"fv-ih","snat":"192.0.2.37"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil || c.WatchdogStaleSeconds != 30 || c.WatchdogIntervalSeconds != 10 || c.LockPath != nodelock.DefaultPath {
		t.Fatalf("complete config: %+v %v", c, err)
	}
}
