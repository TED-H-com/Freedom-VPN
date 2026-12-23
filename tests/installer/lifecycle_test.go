//go:build installer

package installertest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/packaging/installer"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

// Both callers have stopped the agent. Keep the whole-file comparison at
// the last quiescent point, before the real agent adopts the ledger. D-105
// retirement then changes SQLite pages, potentially through the WAL.
func observeReenrollment(t *testing.T, c string, first nodeIdentity) func(string) {
	t.Helper()
	const db = "/var/lib/vpn-node/state/usage.db"
	const dir = "/run/systemd/system/fvpn-agent.service.d"
	const dropIn = dir + "/observe-usage.conf"
	const observed = "/run/vpn-node/usage-before-start.sha256"
	type snapshot struct {
		Node, Current, Origin string
		Last, Ack             decstr.U64
		Events                map[decstr.U64]string
	}
	stream := func(id nodeIdentity) snapshot {
		t.Helper()
		raw := mustExec(t, c, "/usr/local/bin/fvpn-w5-control", "--usage-stream", first.Inc)
		var s snapshot
		if err := json.Unmarshal([]byte(raw), &s); err != nil || s.Events == nil || s.Ack > s.Last {
			t.Fatal("invalid usage stream snapshot")
		}
		if s.Node != id.Node || s.Current != id.Inc || s.Origin != first.Inc {
			t.Fatal("usage ledger has the wrong node, current incarnation or origin")
		}
		return s
	}
	before := mustExec(t, c, "sha256sum", db)
	original := stream(first)
	mustExec(t, c, "mkdir", "-p", dir)
	// RuntimeDirectoryPreserve=yes keeps the first observation across restarts.
	mustExec(t, c, "rm", "-f", observed)
	writeStdin(t, c, dropIn, "[Service]\nExecStartPre=/bin/sh -c 'test -e "+observed+" || sha256sum "+db+" > "+observed+"'\n", "0644")
	mustExec(t, c, "systemctl", "daemon-reload")
	return func(inc string) {
		t.Helper()
		if mustExec(t, c, "cat", observed) != before {
			t.Fatal("reenroll changed the usage store before agent startup")
		}
		mustExec(t, c, "rm", dropIn)
		mustExec(t, c, "systemctl", "daemon-reload")
		mustExec(t, c, "rm", observed)
		next := readIdentity(t, c)
		if next.Node != first.Node || next.Inc == first.Inc || next.Inc != inc {
			t.Fatal("reenroll did not issue a new incarnation of the same node")
		}
		retired := stream(next)
		if retired.Last != original.Last || retired.Ack < original.Ack {
			t.Fatal("retired usage last sequence changed or ACK regressed")
		}
		// A handoff ACK permits purging only the contiguous acknowledged prefix.
		for seq, digest := range original.Events {
			if seq > retired.Ack && retired.Events[seq] != digest {
				t.Fatalf("unacknowledged usage event %s missing or altered", seq)
			}
		}
	}
}

func testENR06Runtime(t *testing.T, c string) {
	t.Helper()
	const socket = "/run/fvpn-netbird/netbird.sock"
	mustExec(t, c, "test", "-S", socket)
	mustExec(t, c, "test", "!", "-S", "/var/run/netbird.sock")
	waitPath(t, c, "/run/vpn-node/heartbeat")
	inode := mustExec(t, c, "stat", "-c", "%i", "/run/vpn-node")
	for _, unit := range []string{"fvpn-agent", "fvpn-watchdog", "fvpn-updater", "fvpn-updater-recover", "fvpn-netbird"} {
		if unit == "fvpn-agent" {
			testAT07AgentStop(t, c, false)
		} else {
			mustExec(t, c, "systemctl", "stop", unit)
		}
		if unit == "fvpn-netbird" {
			mustExec(t, c, "test", "!", "-e", socket)
		}
		if got := mustExec(t, c, "stat", "-c", "%i", "/run/vpn-node"); got != inode {
			t.Fatalf("%s stop replaced shared runtime directory", unit)
		}
		mustExec(t, c, "systemctl", "start", unit)
	}
	testAT07AgentStop(t, c, true)
	mustExec(t, c, "systemctl", "start", "fvpn-node-netbird-up")
	mustExec(t, c, "test", "-S", socket)
	mustExec(t, c, "systemctl", "is-active", "fvpn-netbird", "fvpn-agent", "fvpn-watchdog")
	mustExec(t, c, "/usr/lib/fvpn-tests/netbird", "status", "--daemon-addr", "unix://"+socket)
	mustCheck(t, c, 0)
	logs := mustExec(t, c, "journalctl", "-u", "fvpn-netbird", "-u", "fvpn-agent", "--no-pager")
	if strings.Contains(logs, "read-only file system") {
		t.Fatal("ENR-06 read-only-path diagnostic returned")
	}
	t.Log("ENR-06: real NetBird socket bound; enrollment -> services active -> check healthy; shared runtime survives all consumer stop/start cycles")
	t.Log("F9-01: packaged ProtectSystem=strict unit binds /run/fvpn-netbird/netbird.sock; no /var/run/netbird.sock or bind: read-only file system failure")
}

func seededStatus(t *testing.T, c, releaseID string) string {
	t.Helper()
	raw := mustExec(t, c, "/opt/vpn-node/current/fvpn-updater", "status", "--config", "/etc/vpn-node/updater.json")
	var st struct {
		Current string          `json:"current_release_id"`
		Seed    json.RawMessage `json:"seeded_baseline"`
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil || st.Current != releaseID || len(st.Seed) == 0 {
		t.Fatalf("real seeded baseline: %s, %v", raw, err)
	}
	return string(st.Seed)
}

func TestD089_SeedRefusalKeepsInstalledTreeAndJournal(t *testing.T) {
	const c = "fvpn-w5-node-installer-seed-refusal"
	startSystemd(t, c)
	stage(t, c)
	url, ca, bundle := startControl(t, c)
	writeStdin(t, c, "/run/w5-token", token1+"\n", "0600")
	r, out, code := doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "/run/w5-token")
	if code != 0 {
		t.Fatalf("install: %d %s", code, installerDiagnostic(out))
	}
	assertBaseline(t, r.Baseline, out)
	before := seededStatus(t, c, rel1.ReleaseID)
	key := sha(t, c, "/var/lib/vpn-node/identity/key.pem")
	_, out, code = doInstall(t, c, relIn("2", rel2.ReleaseID), url, ca, bundle, "")
	if code != installer.ExitFailed || !strings.Contains(out, "baseline_failed") {
		t.Fatalf("different journal seed: %d %s", code, installerDiagnostic(out))
	}
	if got := strings.TrimSpace(mustExec(t, c, "readlink", "/opt/vpn-node/current")); got != "releases/"+rel2.ReleaseID {
		t.Fatal("seed refusal rolled back the completed installation")
	}
	if before != seededStatus(t, c, rel1.ReleaseID) || key != sha(t, c, "/var/lib/vpn-node/identity/key.pem") {
		t.Fatal("seed refusal changed established journal or identity")
	}
	check := mustCheck(t, c, installer.ExitDrifted)
	if check.Baseline.Status != "failed" || check.Baseline.Seed == nil ||
		!strings.Contains(check.Baseline.Seed.Stderr, "seed refused: current release differs from journal") ||
		!strings.Contains(strings.Join(check.Drifts, ","), "current") {
		t.Fatalf("seed refusal diagnostics: %+v", check)
	}
	t.Log("real seed refused different journal; installed tree kept; original baseline and identity unchanged; check reports baseline/current drift")
}
