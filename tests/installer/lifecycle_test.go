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
	const journal = "/var/lib/vpn-node/install/journal.json"
	const receipt = "/var/lib/vpn-node/install/baseline.json"
	const updater = "/etc/vpn-node/updater.json"
	const agent = "/opt/vpn-node/current/fvpn-agent"
	journalHash, receiptHash, program := sha(t, c, journal), sha(t, c, receipt), sha(t, c, agent)
	unchanged := func() {
		t.Helper()
		if strings.TrimSpace(mustExec(t, c, "readlink", "/opt/vpn-node/current")) != "releases/"+rel1.ReleaseID || sha(t, c, agent) != program || sha(t, c, journal) != journalHash ||
			before != seededStatus(t, c, rel1.ReleaseID) || key != sha(t, c, "/var/lib/vpn-node/identity/key.pem") {
			t.Fatal("refusal changed the installed release, install journal, updater seed or identity")
		}
	}
	_, out, code = doInstall(t, c, relIn("2", rel2.ReleaseID), url, ca, bundle, "")
	if code != installer.ExitFailed || !strings.Contains(out, "installed_state") || !strings.Contains(out, "use upgrade") || strings.Contains(out, "baseline_failed") {
		t.Fatalf("different journal release: %d %s", code, installerDiagnostic(out))
	}
	unchanged()
	mustExec(t, c, "test", "!", "-e", "/opt/vpn-node/releases/"+rel2.ReleaseID)
	if sha(t, c, receipt) != receiptHash {
		t.Fatal("refused release reached the seed step")
	}

	// The same-release fast path reaches the installed updater. Have that
	// updater refuse its current release using the lab revocation list.
	original := mustExec(t, c, "cat", updater)
	var config map[string]json.RawMessage
	if err := json.Unmarshal([]byte(original), &config); err != nil {
		t.Fatal(err)
	}
	config["revoked_release_ids"], _ = json.Marshal([]string{rel1.ReleaseID})
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	writeStdin(t, c, updater, string(raw), "0644")
	_, out, code = doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "")
	writeStdin(t, c, updater, original, "0644")
	if code != installer.ExitFailed || !strings.Contains(out, "baseline_failed") {
		t.Fatalf("same-release seed refusal: %d %s", code, installerDiagnostic(out))
	}
	unchanged()
	check := mustCheck(t, c, installer.ExitDrifted)
	if check.Baseline.Status != "failed" || check.Baseline.Seed == nil || !strings.Contains(check.Baseline.Seed.Stderr, "seed release is revoked") ||
		!strings.Contains(strings.Join(check.Drifts, ","), "baseline") {
		t.Fatal("missing updater refusal or baseline drift")
	}
	r, out, code = doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "")
	if code != 0 {
		t.Fatalf("seed retry: %d %s", code, installerDiagnostic(out))
	}
	assertBaseline(t, r.Baseline, out)
	unchanged()
}

// A legacy crash after unlink and a stalled oneshot exercise real systemd
// in one installation. Neither problem should leave remove locked out.
func TestPKG01_ReplayAndCancelStart(t *testing.T) {
	const c = "fvpn-w5-node-installer-start-replay"
	startSystemd(t, c)
	stage(t, c)
	url, ca, bundle := startControl(t, c)
	const unit = "fvpn-agent.service"
	const file = "/etc/systemd/system/" + unit
	const evidence = "/var/lib/vpn-node/install"
	mustExec(t, c, "mkdir", "-m", "0700", "-p", evidence)
	writeStdin(t, c, file, "[Service]\nExecStart=/bin/true\n[Install]\nWantedBy=multi-user.target\n", "0644")
	mustExec(t, c, "systemctl", "daemon-reload")
	mustExec(t, c, "systemctl", "enable", unit)
	mustExec(t, c, "systemctl", "disable", unit)
	mustExec(t, c, "rm", file)
	out, code := dexec(t, c, "systemctl", "is-enabled", unit)
	t.Logf("is-enabled after unlink exited %d with %q", code, strings.TrimSpace(out))
	if code == 0 {
		t.Fatal("removed unit still enabled")
	}
	writeStdin(t, c, evidence+"/journal.json", `{"phase":"open","records":[
		{"action":"reload"},
		{"action":"write","path":"/etc/systemd/system/fvpn-agent.service","prev":"absent"},
		{"action":"enable","path":"fvpn-agent.service","data":"fvpn-agent.service","prev":"absent"}]}`, "0600")

	const up = "fvpn-node-netbird-up.service"
	const overrides = "/run/systemd/system/" + up + ".d"
	mustExec(t, c, "mkdir", "-p", overrides)
	writeStdin(t, c, overrides+"/stall.conf", "[Service]\nExecStart=\nExecStart=/bin/sleep infinity\nTimeoutStartSec=infinity\n", "0644")
	writeStdin(t, c, "/run/w5-token", token1+"\n", "0600")
	_, out, code = doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "/run/w5-token")
	if code != installer.ExitFailed || !strings.Contains(out, up) || !strings.Contains(out, "did not finish in time") || !strings.Contains(out, "start job was stopped") {
		t.Fatalf("stalled start: %d %s", code, installerDiagnostic(out))
	}
	state, status := dexec(t, c, "systemctl", "is-active", up)
	jobs := mustExec(t, c, "systemctl", "list-jobs", "--no-legend", "--no-pager")
	t.Logf("after cancellation is-active exited %d with %q", status, strings.TrimSpace(state))
	if strings.TrimSpace(state) != "inactive" || strings.Contains(jobs, up) {
		t.Fatal("NetBird start job survived installer failure")
	}
	mustExec(t, c, "/usr/local/bin/fvpn-node-install", "remove")
}
