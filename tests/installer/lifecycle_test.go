//go:build installer

package installertest

import (
	"encoding/json"
	"path"
	"slices"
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
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatalf("decode updater status: %v", err)
	}
	if st.Current != releaseID {
		t.Fatalf("updater current release: want %q, got %q", releaseID, st.Current)
	}
	if len(st.Seed) == 0 || string(st.Seed) == "null" {
		t.Fatal("updater status has no seeded baseline")
	}
	return string(st.Seed)
}

// Same-release marker reconciliation rotates the install journal before seed.
// Two committed journals can have identical bytes, so require a new name.
func expectJournalRotation(t *testing.T, c, journal string) func() {
	t.Helper()
	history := func() map[string]string {
		t.Helper()
		files := mustExec(t, c, "find", path.Dir(journal), "-maxdepth", "1", "-type", "f", "-name", "journal-*.json")
		hashes := make(map[string]string)
		for _, file := range strings.Fields(files) {
			hashes[file] = sha(t, c, file)
		}
		return hashes
	}
	before, prior := sha(t, c, journal), history()
	return func() {
		t.Helper()
		after := history()
		for file, digest := range prior {
			if after[file] != digest {
				t.Errorf("earlier journal %s: before %s, after %q", file, digest, after[file])
			}
		}
		found := false
		for file, digest := range after {
			if _, existed := prior[file]; !existed && digest == before {
				found = true
			}
		}
		if !found {
			t.Errorf("missing rotated install journal: before %s, archives before %v, after %v", before, prior, after)
		}
		var current struct {
			Phase   string            `json:"phase"`
			Commit  int               `json:"commit"`
			Undone  bool              `json:"undone"`
			Records []json.RawMessage `json:"records"`
		}
		if err := json.Unmarshal([]byte(mustExec(t, c, "cat", journal)), &current); err != nil {
			t.Fatalf("decode new install journal: %v", err)
		}
		if current.Phase != "committed" || current.Undone || current.Commit != len(current.Records) {
			t.Errorf("new install journal is not committed: phase=%q undone=%t commit=%d records=%d", current.Phase, current.Undone, current.Commit, len(current.Records))
		}
	}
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
	const keyFile = "/var/lib/vpn-node/identity/key.pem"
	const journal = "/var/lib/vpn-node/install/journal.json"
	const receipt = "/var/lib/vpn-node/install/baseline.json"
	const updater = "/etc/vpn-node/updater.json"
	const agent = "/opt/vpn-node/current/fvpn-agent"
	current := func() string { return strings.TrimSpace(mustExec(t, c, "readlink", "/opt/vpn-node/current")) }
	link, key, seed := current(), sha(t, c, keyFile), seededStatus(t, c, rel1.ReleaseID)
	if link != "releases/"+rel1.ReleaseID {
		t.Fatalf("initial current link: want releases/%s, got %q", rel1.ReleaseID, link)
	}
	journalHash, receiptHash, program := sha(t, c, journal), sha(t, c, receipt), sha(t, c, agent)
	same := func(item, before, after string) {
		t.Helper()
		if before != after {
			t.Errorf("%s changed: before %q, after %q", item, before, after)
		}
	}
	unchanged := func() {
		t.Helper()
		same("current link", link, current())
		same("agent SHA-256", program, sha(t, c, agent))
		same("updater seeded baseline", seed, seededStatus(t, c, rel1.ReleaseID))
		same("identity key SHA-256", key, sha(t, c, keyFile))
	}
	_, out, code = doInstall(t, c, relIn("2", rel2.ReleaseID), url, ca, bundle, "")
	if code != installer.ExitFailed || !strings.Contains(out, "installed_state") || !strings.Contains(out, "use upgrade") || strings.Contains(out, "baseline_failed") {
		t.Fatalf("different journal release: %d %s", code, installerDiagnostic(out))
	}
	unchanged()
	same("install journal SHA-256", journalHash, sha(t, c, journal))
	same("seed receipt SHA-256", receiptHash, sha(t, c, receipt))
	mustExec(t, c, "test", "!", "-e", "/opt/vpn-node/releases/"+rel2.ReleaseID)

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
	checkRotation := expectJournalRotation(t, c, journal)
	_, out, code = doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "")
	writeStdin(t, c, updater, original, "0644")
	if code != installer.ExitFailed || !strings.Contains(out, "baseline_failed") {
		t.Fatalf("same-release seed refusal: %d %s", code, installerDiagnostic(out))
	}
	unchanged()
	checkRotation()
	check := mustCheck(t, c, installer.ExitDrifted)
	if check.Baseline == nil || check.Baseline.Seed == nil {
		t.Fatal("check omitted the failed seed command")
	}
	if check.Baseline.Status != "failed" {
		t.Errorf("check baseline status: want failed, got %q", check.Baseline.Status)
	}
	if cmd := check.Baseline.Seed; cmd.ExitCode != 1 || !strings.Contains(cmd.Stderr, "seed release is revoked") {
		t.Errorf("expected revocation refusal, seed exited %d with stderr %q", cmd.ExitCode, installerDiagnostic(cmd.Stderr))
	}
	if !slices.Contains(check.Drifts, "baseline") {
		t.Errorf("missing baseline drift in %q", check.Drifts)
	}
	checkRotation = expectJournalRotation(t, c, journal)
	r, out, code = doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "")
	if code != 0 {
		t.Fatalf("seed retry: %d %s", code, installerDiagnostic(out))
	}
	assertBaseline(t, r.Baseline, out)
	unchanged()
	checkRotation()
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
	state, status := dexec(t, c, "systemctl", "is-active", up)
	state = strings.TrimSpace(state)
	jobs, jobStatus := dexec(t, c, "systemctl", "list-jobs", "--no-legend", "--no-pager", "--full")
	t.Logf("after cancellation is-active exited %d with %q", status, state)
	t.Logf("list-jobs exited %d with %q", jobStatus, strings.TrimSpace(jobs))
	if code != installer.ExitFailed || !strings.Contains(out, up) || !strings.Contains(out, "did not finish in time") || !strings.Contains(out, "start job was stopped") {
		t.Fatalf("stalled start: %d %s", code, installerDiagnostic(out))
	}
	if state != "inactive" && state != "failed" {
		t.Fatalf("NetBird unit did not stop: %q", state)
	}
	if jobStatus != 0 || strings.Contains(jobs, up) {
		t.Fatalf("could not confirm that %s has no queued job", up)
	}
	// The drop-in changes only start behavior. Keep the observed state
	// intact for remove, which stops and disables the unit without starting it.
	out, code = dexec(t, c, "/usr/local/bin/fvpn-node-install", "remove")
	t.Logf("remove exited %d with %q", code, installerDiagnostic(out))
	if code != 0 {
		t.Fatal("remove failed after cancelling the NetBird start")
	}
}
