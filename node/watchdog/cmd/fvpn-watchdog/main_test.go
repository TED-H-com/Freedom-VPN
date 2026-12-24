package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/node/internal/nodelock"
	"github.com/TED-H-com/Freedom-VPN/node/watchdog"
	"github.com/google/uuid"
)

const testNow = 20 * time.Minute

type testEnforcer struct {
	present bool
	readErr error
	err     error
	calls   int
}

func (e *testEnforcer) Baseline(context.Context, enforce.Datapath) error {
	e.calls++
	return e.err
}

func (e *testEnforcer) BaselinePresent(context.Context) (bool, error) { return e.present, e.readErr }

type cmdRig struct {
	dir, config, heartbeat, lock, boot string
	bootID                             uuid.UUID
	enf                                *testEnforcer
}

func newCmdRig(t *testing.T) *cmdRig {
	t.Helper()
	dir := t.TempDir()
	r := &cmdRig{dir: dir, config: filepath.Join(dir, "agent.json"), heartbeat: filepath.Join(dir, "heartbeat"),
		lock: filepath.Join(dir, "node.lock"), boot: filepath.Join(dir, "boot_id"), bootID: uuid.New(),
		enf: &testEnforcer{present: true}}
	r.writeConfig(t, `{"state_dir":"`+dir+`","lock_path":"`+r.lock+`","heartbeat_path":"`+r.heartbeat+`","boot_id_file":"`+r.boot+
		`","watchdog_stale_seconds":30,"datapath":{"member_ingress":"fv-fh","uplink":"fv-ih","snat":"192.0.2.37"}}`)
	if err := os.WriteFile(r.boot, []byte(r.bootID.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *cmdRig) writeConfig(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(r.config, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// beat writes a heartbeat the agent wrote age ago.
func (r *cmdRig) beat(t *testing.T, age time.Duration, edit func(*watchdog.Beat)) {
	t.Helper()
	b := watchdog.Beat{BootID: r.bootID, Mono: testNow - age, Wall: time.Unix(1_700_000_000, 0),
		PolicyExpires: testNow + time.Hour, BaselineOK: true, Serving: true, Generation: 4, Reason: "serving"}
	if edit != nil {
		edit(&b)
	}
	if err := watchdog.WriteHeartbeat(r.heartbeat, b); err != nil {
		t.Fatal(err)
	}
}

func (r *cmdRig) run(cmd string, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := command(context.Background(), cmd, args, &stdout, &stderr, deps{
		enforce: r.enf,
		mono:    func() (time.Duration, error) { return testNow, nil },
		log:     slog.New(slog.NewJSONHandler(io.Discard, nil)),
	})
	return code, stdout.String(), stderr.String()
}

func Test16_3_WatchdogUsageAndStartFailuresInWords(t *testing.T) {
	r := newCmdRig(t)
	const usageText = "usage: fvpn-watchdog run|once|check|boot-baseline|verify-enforcement -config path\n       fvpn-watchdog version\n"
	for _, args := range [][]string{nil, {"-config"}, {"-nope"}, {"-config", r.config, "extra"}} {
		if code, out, errOut := r.run("check", args...); code != 2 || out != "" || errOut != usageText {
			t.Fatalf("%q: exit %d stdout %q stderr %q", args, code, out, errOut)
		}
	}

	missing := filepath.Join(r.dir, "absent.json")
	cases := []struct{ body, want string }{
		{"", "fvpn-watchdog: cannot use the configuration at " + missing + ": there is no file there.\n"},
		{`{"datapath": }`, "fvpn-watchdog: cannot use the configuration at " + r.config + ": it is not valid JSON (at byte 14).\n"},
		{`[]`, "fvpn-watchdog: cannot use the configuration at " + r.config + ": it holds a JSON array, not an object.\n"},
		{`{"watchdog_stale_seconds":"30"}`, "fvpn-watchdog: cannot use the configuration at " + r.config +
			": setting watchdog_stale_seconds cannot hold the JSON string found there.\n"},
		{`{"datapath":{"member_ingress":"fv-fh","uplink":"fv-ih"}}`, "fvpn-watchdog: cannot use the configuration at " + r.config +
			": datapath is incomplete: datapath.snat is not set.\n"},
	}
	for _, c := range cases {
		path := missing
		if c.body != "" {
			r.writeConfig(t, c.body)
			path = r.config
		}
		code, out, errOut := r.run("once", "-config", path)
		if code != 1 || out != "" || errOut != c.want {
			t.Fatalf("%s: exit %d stdout %q stderr %q, want %q", c.body, code, out, errOut, c.want)
		}
	}

	r = newCmdRig(t)
	if err := os.Remove(r.boot); err != nil {
		t.Fatal(err)
	}
	want := "fvpn-watchdog: cannot read this boot's id from " + r.boot +
		": there is no file there. Without it the watchdog cannot tell this boot's heartbeat from an earlier one.\n"
	if code, _, errOut := r.run("run", "-config", r.config); code != 1 || errOut != want {
		t.Fatalf("missing boot id: exit %d stderr %q", code, errOut)
	}
	if err := os.WriteFile(r.boot, []byte("not a uuid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want = strings.Replace(want, "there is no file there", "it does not hold a boot id", 1)
	if code, _, errOut := r.run("check", "-config", r.config); code != 1 || errOut != want {
		t.Fatalf("bad boot id: exit %d stderr %q", code, errOut)
	}
	if r.enf.calls != 0 {
		t.Fatalf("a failed start wrote rules %d times", r.enf.calls)
	}
}

func Test16_3_WatchdogCheckSaysWhatItWouldDo(t *testing.T) {
	r := newCmdRig(t)
	r.beat(t, 2*time.Second, nil)
	code, out, errOut := r.run("check", "-config", r.config)
	want := "heartbeat: The agent wrote it 2 s ago; the watchdog treats it as stale after 30 s. It reports generation 4, serving members, the fail-closed baseline confirmed, and a policy deadline in 1 h.\n" +
		"decision: The heartbeat is fresh and the fail-closed baseline is in place, so the watchdog leaves the rules as they are.\n"
	if code != 0 || out != want || errOut != "" {
		t.Fatalf("healthy: exit %d\n%s\n%s", code, out, errOut)
	}

	r.beat(t, 75*time.Second, nil)
	held, err := nodelock.TryAcquire(r.lock)
	if err != nil {
		t.Fatal(err)
	}
	code, out, _ = r.run("check", "-config", r.config)
	held.Release()
	want = "heartbeat: The agent wrote it 1 min 15 s ago; the watchdog treats it as stale after 30 s. It reports generation 4, serving members, the fail-closed baseline confirmed, and a policy deadline in 1 h.\n" +
		"decision: The watchdog installs the fail-closed baseline on each pass while the agent last wrote its heartbeat 1 min 15 s ago, longer than watchdog_stale_seconds (30).\n"
	if code != 0 || out != want {
		t.Fatalf("stale: exit %d\n%s", code, out)
	}

	if err := os.Remove(r.heartbeat); err != nil {
		t.Fatal(err)
	}
	code, out, _ = r.run("check", "-config", r.config)
	want = "heartbeat: There is no agent heartbeat at " + r.heartbeat + " (the agent is not running, or has not written one since this boot).\n" +
		"decision: The watchdog installs the fail-closed baseline on each pass while there is no agent heartbeat at " + r.heartbeat +
		" (the agent is not running, or has not written one since this boot).\n"
	if code != 0 || out != want {
		t.Fatalf("no heartbeat: exit %d\n%s", code, out)
	}

	r.beat(t, 2*time.Second, func(b *watchdog.Beat) { b.Serving, b.PolicyExpires = false, 0 })
	r.enf.present = false
	code, out, _ = r.run("check", "-config", r.config)
	want = "heartbeat: The agent wrote it 2 s ago; the watchdog treats it as stale after 30 s. It reports generation 4, not serving members, the fail-closed baseline confirmed, and no policy deadline.\n" +
		"decision: The watchdog installs the fail-closed baseline on each pass while table inet fvpn is missing from nftables.\n"
	if code != 0 || out != want {
		t.Fatalf("missing table: exit %d\n%s", code, out)
	}

	r.writeConfig(t, `{"heartbeat_path":"`+r.heartbeat+`","boot_id_file":"`+r.boot+
		`","datapath":{"member_ingress":"fv-fh","uplink":"fv-ih","snat":"192.0.2.300"}}`)
	code, out, errOut = r.run("check", "-config", r.config)
	if code != 1 || out != "" || errOut != "fvpn-watchdog: datapath.snat in the configuration is not an IP address, so the watchdog cannot build the fail-closed baseline.\n" {
		t.Fatalf("bad snat: exit %d %q %q", code, out, errOut)
	}
	if r.enf.calls != 0 {
		t.Fatalf("check wrote rules %d times", r.enf.calls)
	}
}

func Test16_3_WatchdogOnceSaysWhatItDid(t *testing.T) {
	r := newCmdRig(t)
	r.beat(t, 2*time.Second, nil)
	code, out, errOut := r.run("once", "-config", r.config)
	if code != 0 || errOut != "" || out != "fvpn-watchdog: The agent's heartbeat is fresh and the fail-closed baseline is in place, so the watchdog left the rules as they are.\n" || r.enf.calls != 0 {
		t.Fatalf("healthy: exit %d %q %q calls=%d", code, out, errOut, r.enf.calls)
	}

	r.beat(t, 2*time.Second, func(b *watchdog.Beat) { b.PolicyExpires = testNow - 90*time.Second })
	code, out, _ = r.run("once", "-config", r.config)
	want := "fvpn-watchdog: Installed the fail-closed baseline because the serving policy's deadline passed 1 min 30 s ago. Member forwarding stays off until the agent applies serving rules again.\n"
	if code != 0 || out != want || r.enf.calls != 1 {
		t.Fatalf("expired: exit %d %q calls=%d", code, out, r.enf.calls)
	}

	held, err := nodelock.TryAcquire(r.lock)
	if err != nil {
		t.Fatal(err)
	}
	code, out, _ = r.run("once", "-config", r.config)
	held.Release()
	want = "fvpn-watchdog: Another program holds the node lock at " + r.lock + " (the agent applying rules, the updater or the installer), so this pass skipped its check and changed nothing.\n"
	if code != 0 || out != want || r.enf.calls != 1 {
		t.Fatalf("busy: exit %d %q calls=%d", code, out, r.enf.calls)
	}

	r.enf.err = errors.New("nft: Operation not permitted")
	r.beat(t, 2*time.Second, func(b *watchdog.Beat) { b.BootID = uuid.New() })
	code, out, errOut = r.run("once", "-config", r.config)
	want = "fvpn-watchdog: Tried to install the fail-closed baseline because the agent wrote its heartbeat during an earlier boot, and the write failed. Check that nft is installed and that this runs with CAP_NET_ADMIN; the watchdog service tries again on its next pass.\n"
	if code != 1 || out != "" || errOut != want || r.enf.calls != 2 {
		t.Fatalf("failed write: exit %d %q %q calls=%d", code, out, errOut, r.enf.calls)
	}
	if strings.Contains(errOut, "Operation not permitted") {
		t.Fatal("once printed the enforcer's error text")
	}

	file := filepath.Join(r.dir, "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(file, "node.lock")
	r.writeConfig(t, `{"lock_path":"`+lock+`","heartbeat_path":"`+r.heartbeat+`","boot_id_file":"`+r.boot+
		`","datapath":{"member_ingress":"fv-fh","uplink":"fv-ih","snat":"192.0.2.37"}}`)
	code, out, errOut = r.run("once", "-config", r.config)
	want = "fvpn-watchdog: Cannot take the node lock at " + lock + ": it could not be created, opened or locked. This pass read nothing and changed no rule.\n"
	if code != 1 || out != "" || errOut != want || r.enf.calls != 2 {
		t.Fatalf("lock under a file: exit %d %q %q", code, out, errOut)
	}
}

func Test16_3_EveryBaselineCauseHasWords(t *testing.T) {
	cfg := watchdog.Config{HeartbeatPath: filepath.Join(t.TempDir(), "heartbeat"), WatchdogStaleSeconds: 30}
	seen := map[string]string{}
	for _, cause := range watchdog.Causes {
		p := watchdog.Pass{Outcome: watchdog.OutcomeWouldWrite, Cause: cause, Mono: testNow,
			Beat: watchdog.Beat{Mono: testNow - 45*time.Second, PolicyExpires: testNow - time.Second, Generation: 9}}
		words := causeWords(cfg, p)
		if strings.Contains(words, "no words for") || strings.Contains(words, cause) {
			t.Fatalf("%s: %q", cause, words)
		}
		if other, dup := seen[words]; dup {
			t.Fatalf("%s and %s share the words %q", cause, other, words)
		}
		seen[words] = cause
		lines := checkLines(cfg, p)
		if strings.Count(lines, "\n") != 2 || !strings.Contains(lines, "decision: The watchdog installs the fail-closed baseline") {
			t.Fatalf("%s check lines:\n%s", cause, lines)
		}
		written := passWords(cfg, watchdog.Pass{Outcome: watchdog.OutcomeBaselineWritten, Cause: cause, Mono: p.Mono, Beat: p.Beat})
		if !strings.Contains(written, words) {
			t.Fatalf("%s: once words %q", cause, written)
		}
	}
	if got := causeWords(cfg, watchdog.Pass{Cause: "new_cause"}); got != `of a cause it has no words for ("new_cause")` {
		t.Fatalf("unknown cause: %q", got)
	}
	for d, want := range map[time.Duration]string{
		-time.Second: "0 s", 59 * time.Second: "59 s", time.Minute: "1 min", 61 * time.Second: "1 min 1 s",
		time.Hour: "1 h", 90 * time.Minute: "1 h 30 min",
	} {
		if got := span(d); got != want {
			t.Fatalf("span(%v) = %q, want %q", d, got, want)
		}
	}
}
