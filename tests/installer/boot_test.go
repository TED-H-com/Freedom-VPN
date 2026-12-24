//go:build installer

package installertest

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/packaging/installer"
)

// TestAT25_SystemdBootRecovery queues the packaged jobs together in the
// isolated PID 1. Neither network readiness nor agent startup is immediate.
func TestAT25_SystemdBootRecovery(t *testing.T) {
	for _, tc := range []struct {
		stage, terminal, state, release string
	}{
		{"switched", "locally_succeeded", "succeeded", rel2.ReleaseID},
		{"rolling_back", "rolled_back", "rolled_back", rel1.ReleaseID},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			c := "fvpn-w5-node-installer-boot-" + tc.stage
			startSystemd(t, c)
			stage(t, c)
			url, ca, bundle := startControl(t, c, "--upgrade-health")
			writeStdin(t, c, "/run/w5-token", token1+"\n", "0600")
			r, out, code := doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "/run/w5-token", "--desired-trust", bundle)
			if code != 0 {
				t.Fatalf("install: %d %s", code, out)
			}
			assertBaseline(t, r.Baseline, out)
			mustExec(t, c, "systemctl", "stop", "fvpn-updater.timer", "fvpn-updater.service")
			enableUpgradeProbe(t, c)
			interruptBootUpgrade(t, c, tc.stage)
			before := bootJournal(t, c)
			if before.Stage != tc.stage || before.LastGood == rel2.ReleaseID || before.Recovery {
				t.Fatalf("wrong interruption: %+v", before)
			}
			mustExec(t, c, "test", "-s", "/var/lib/vpn-node/update-journal/forwarding.blocked")
			assertFailedBootBlocksNetbird(t, c)
			queueDelayedBoot(t, c)
			final := bootJournal(t, c)
			if final.Job == "" || final.Job != before.Job || final.Stage != tc.terminal || final.State != tc.state ||
				final.Current != tc.release || final.LastGood != tc.release || final.Recovery {
				t.Fatalf("unexpected final journal: %+v", final)
			}
			for _, check := range []string{"processes", "identity_and_state", "internet_only", "dns_policy", "tunnel_probe"} {
				if final.Health[check] != "passed" {
					t.Fatalf("%s did not pass: %+v", check, final)
				}
			}
			for _, service := range []string{"fvpn-agent", "fvpn-watchdog"} {
				pid := strings.TrimSpace(mustExec(t, c, "systemctl", "show", "-p", "MainPID", "--value", service))
				exe := strings.TrimSpace(mustExec(t, c, "readlink", "/proc/"+pid+"/exe"))
				if exe != "/opt/vpn-node/releases/"+tc.release+"/"+service {
					t.Fatalf("%s runs %s", service, exe)
				}
			}
			// Installer upgrades are unpublished even after verified recovery.
			mustExec(t, c, "test", "-s", "/var/lib/vpn-node/update-journal/forwarding.blocked")
			mustExec(t, c, "systemctl", "start", "fvpn-updater.timer", "fvpn-node-netbird-up.service")
			if check := mustCheck(t, c, 0); check.Status != "healthy" || check.ReleaseID != tc.release {
				t.Fatalf("installer drift after recovery: %+v", check)
			}
			assertNetbirdRestart(t, c)
		})
	}
}

// Only the packaged agent can request a new run here. The timer is stopped
// and the installer hand-off was skipped before applying in a separate process.
func TestAT25_SystemdAbandonedRecovery(t *testing.T) {
	const c = "fvpn-w5-node-installer-abandoned"
	startSystemd(t, c)
	stage(t, c)
	url, ca, bundle := startControl(t, c, "--upgrade-health")
	writeStdin(t, c, "/run/w5-token", token1+"\n", "0600")
	r, out, code := doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "/run/w5-token", "--desired-trust", bundle)
	if code != 0 {
		t.Fatalf("install: %d %s", code, out)
	}
	assertBaseline(t, r.Baseline, out)
	mustExec(t, c, "systemctl", "stop", "fvpn-updater.timer", "fvpn-updater.service")
	enableUpgradeProbe(t, c)
	interruptBootUpgrade(t, c, "checking")
	out, code = runCmd(t, 2*time.Minute, "docker", "exec", c, "sh", "-ec", `
until test -f /run/vpn-node/test-updater-complete; do sleep 1; done
test "$(systemctl show -p ActiveState --value fvpn-updater.timer)" = inactive
systemctl is-active --quiet fvpn-agent.service
`)
	if code != 0 {
		t.Fatalf("agent did not restart the independent updater: %d %s", code, out)
	}
	final := bootJournal(t, c)
	if final.Job == "" || final.Stage != "locally_succeeded" || final.State != "succeeded" || final.Recovery ||
		final.Current != rel2.ReleaseID || final.LastGood != rel2.ReleaseID || final.Health["tunnel_probe"] != "passed" {
		t.Fatalf("abandoned candidate did not pass verification: %+v", final)
	}
}

type bootSnapshot struct {
	Job      string            `json:"job_id"`
	Stage    string            `json:"journal_stage"`
	State    string            `json:"state"`
	Current  string            `json:"current_release_id"`
	LastGood string            `json:"last_good_release_id"`
	Recovery bool              `json:"recovery_required"`
	Health   map[string]string `json:"health"`
}

func bootJournal(t *testing.T, c string) bootSnapshot {
	t.Helper()
	var snap bootSnapshot
	raw := mustExec(t, c, "/opt/vpn-node/current/fvpn-updater", "status", "-config", "/etc/vpn-node/updater.json")
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		t.Fatal(err)
	}
	return snap
}

func interruptBootUpgrade(t *testing.T, c, point string) {
	t.Helper()
	// Keep upgrade at the explicit apply boundary, as in the D-089 case.
	const drop = "/run/systemd/system/fvpn-updater.service.d"
	mustExec(t, c, "mkdir", "-p", drop)
	writeStdin(t, c, drop+"/stage.conf", "[Service]\nExecCondition=/bin/false\n", "0644")
	mustExec(t, c, "systemctl", "daemon-reload")
	next := relIn("2", rel2.ReleaseID)
	// All lock waits and attempts share the original dexec deadline.
	deadline := time.Now().Add(4 * time.Minute)
	run := func(args ...string) (string, int) {
		t.Helper()
		return runCmd(t, time.Until(deadline), "docker", append([]string{"exec", c}, args...)...)
	}
	stageOut, stageCode := stageBootUpgrade(t, run, "/usr/local/bin/fvpn-node-install", "upgrade", "--json",
		"--manifest", next.Manifest, "--artifact", next.Artifact, "--trust", next.Trust)
	var staged installer.Result
	if stageCode != 0 || decodeJSON(stageOut, &staged) != nil || staged.Status != "staged" || staged.ReleaseID != next.ID || staged.RequestID == "" {
		t.Fatalf("stage before %s interruption: exit %d\n%s", point, stageCode, installerDiagnostic(stageOut))
	}
	mustExec(t, c, "rm", drop+"/stage.conf")

	// TEST ONLY: the updater appends the release directory as $1. Kill
	// just the direct apply process at Start, after the durable transition.
	// For rollback, fail the candidate start and interrupt the restored one.
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal([]byte(mustExec(t, c, "cat", "/etc/vpn-node/updater.json")), &cfg); err != nil {
		t.Fatal(err)
	}
	script := `kill -KILL "$PPID"`
	if point == "checking" {
		// Observe success of the independent unit, never start it from the test.
		writeStdin(t, c, drop+"/completion.conf", "[Service]\nExecStartPost=/usr/bin/touch /run/vpn-node/test-updater-complete\n", "0644")
		mustExec(t, c, "systemctl", "daemon-reload")
		// Start the candidate normally, then die on the second Start after
		// the journal reached checking and the challenge was published.
		script = `if [ ! -s /var/lib/vpn-node/update-journal/health-challenge.json ]; then exec systemctl start fvpn-watchdog.service fvpn-agent.service; fi; ` + script
	} else if point == "rolling_back" {
		script = `if [ "$1" = "/opt/vpn-node/releases/` + rel2.ReleaseID + `" ]; then exit 1; fi; ` + script
	}
	start, err := json.Marshal([]string{"/bin/sh", "-c", script, "test-only"})
	if err != nil {
		t.Fatal(err)
	}
	cfg["start_command"] = start
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	writeStdin(t, c, "/run/interrupt.json", string(raw), "0600")
	out, code := dexec(t, c, "/opt/vpn-node/current/fvpn-updater", "apply", "-config", "/run/interrupt.json", "-pending", bootPending)
	if code != 137 {
		t.Fatalf("interrupt %s: exit %d %s", point, code, out)
	}
}

// Simulate loss of the volatile kernel and heartbeat state in this isolated
// PID 1. Deny the real oneshot CAP_NET_ADMIN for the first activation.
func assertFailedBootBlocksNetbird(t *testing.T, c string) {
	t.Helper()
	const drop = "/run/systemd/system/fvpn-baseline.service.d"
	mustExec(t, c, "systemctl", "stop", "fvpn-agent", "fvpn-watchdog", "fvpn-updater-recover", "fvpn-netbird", "fvpn-baseline")
	mustExec(t, c, "rm", "-f", "/run/vpn-node/heartbeat")
	mustExec(t, c, "nft", "delete", "table", "inet", "fvpn")
	mustExec(t, c, "mkdir", "-p", drop)
	writeStdin(t, c, drop+"/deny.conf", "[Service]\nAmbientCapabilities=\nCapabilityBoundingSet=\n", "0644")
	mustExec(t, c, "sh", "-ec", `
systemctl daemon-reload
if systemctl start fvpn-netbird.service; then exit 1; fi
systemctl is-failed --quiet fvpn-baseline.service
test "$(systemctl show -p ActiveState --value fvpn-netbird.service)" = inactive
test "$(systemctl show -p MainPID --value fvpn-netbird.service)" = 0
test ! -S /run/fvpn-netbird/netbird.sock
if nft list table inet fvpn; then exit 1; fi
systemctl reset-failed fvpn-baseline.service
`)
	mustExec(t, c, "rm", drop+"/deny.conf")
	t.Log("AT25 denied the baseline write and systemd blocked NetBird")
}

func assertNetbirdRestart(t *testing.T, c string) {
	t.Helper()
	// No other writer can repair the table or obscure an unexpected rewrite.
	mustExec(t, c, "systemctl", "stop", "fvpn-updater.timer", "fvpn-updater.service", "fvpn-agent", "fvpn-watchdog")
	activation := func() string {
		return mustExec(t, c, "systemctl", "show", "-p", "ActiveEnterTimestampMonotonic", "--value", "fvpn-baseline")
	}
	list := func() string { return mustExec(t, c, "nft", "-j", "list", "table", "inet", "fvpn") }
	started, before := activation(), list()
	mustExec(t, c, "systemctl", "restart", "fvpn-netbird")
	mustExec(t, c, "timeout", "20", "sh", "-ec", "until test -S /run/fvpn-netbird/netbird.sock; do sleep 0.2; done")
	if started != activation() || before != list() {
		t.Fatal("daemon restart ran the baseline again or changed live rules")
	}
	// A successful oneshot cannot authorize a later start on its own.
	mustExec(t, c, "sh", "-ec", `
systemctl stop fvpn-netbird.service
nft delete table inet fvpn
systemctl is-active --quiet fvpn-baseline.service
if systemctl start fvpn-netbird.service; then exit 1; fi
systemctl stop fvpn-netbird.service
test ! -S /run/fvpn-netbird/netbird.sock
if nft list table inet fvpn; then exit 1; fi
`)
	t.Log("AT25 NetBird restart preserved the rules and refused a missing table with an active oneshot")
}

func queueDelayedBoot(t *testing.T, c string) {
	t.Helper()
	mustExec(t, c, "systemctl", "stop", "network-online.target")
	// Delay network readiness past the 45s challenge TTL. After READY,
	// hold the queued start past run's independent 10s contention budget.
	const units = "/run/systemd/system/"
	writeStdin(t, c, units+"fvpn-test-network.service", `[Unit]
Description=TEST ONLY delayed network
Before=network-online.target
[Service]
Type=oneshot
TimeoutStartSec=65s
ExecStart=/usr/bin/sleep 50
RemainAfterExit=yes
`, "0644")
	mustExec(t, c, "mkdir", "-p", units+"fvpn-watchdog.service.d", units+"fvpn-netbird.service.d")
	// Last pre-start command, in NetBird's own sandbox, before the daemon.
	writeStdin(t, c, units+"fvpn-netbird.service.d/observe.conf", `[Service]
ExecStartPre=/bin/sh -ec 'nft -j list ruleset > /run/fvpn-netbird/boot-rules.json'
`, "0644")
	writeStdin(t, c, units+"fvpn-watchdog.service.d/delay.conf", "[Service]\nExecStartPre=/usr/bin/sleep 12\n", "0644")
	mustExec(t, c, "systemctl", "daemon-reload")
	// Join the regular oneshot separately. A rollback can legitimately
	// replace the original queued agent/watchdog starts with stop jobs.
	out, code := runCmd(t, 3*time.Minute, "docker", "exec", c, "sh", "-ec", `
systemctl start --no-block fvpn-test-network.service network-online.target fvpn-netbird.service fvpn-updater-recover.service fvpn-watchdog.service fvpn-agent.service fvpn-updater.service
systemctl start fvpn-updater.service
systemctl is-active --quiet fvpn-updater-recover.service
test "$(systemctl show -p MainPID --value fvpn-updater-recover.service)" = 0
test "$(systemctl show -p Result --value fvpn-updater.service)" = success
systemctl is-active --quiet fvpn-baseline.service
systemctl is-active --quiet fvpn-netbird.service
test "$(systemctl show -p Result --value fvpn-baseline.service)" = success
baseline=$(systemctl show -p ActiveEnterTimestampMonotonic --value fvpn-baseline.service)
test "$baseline" -gt 0
test "$(systemctl show -p ExecMainStartTimestampMonotonic --value fvpn-updater-recover.service)" -ge "$baseline"
test "$(systemctl show -p ExecMainStartTimestampMonotonic --value fvpn-netbird.service)" -ge "$baseline"
network=$(systemctl show -p ActiveEnterTimestampMonotonic --value fvpn-test-network.service)
test "$(systemctl show -p ActiveEnterTimestampMonotonic --value fvpn-updater-recover.service)" -lt "$network"
test "$(systemctl show -p ExecMainStartTimestampMonotonic --value fvpn-agent.service)" -ge "$network"
`)
	if code != 0 {
		t.Fatalf("boot jobs failed: %d %s", code, out)
	}
	raw := mustExec(t, c, "cat", "/run/fvpn-netbird/boot-rules.json")
	model := enforce.Model{Datapath: enforce.Datapath{
		MemberIngress: "fvmb0", Uplink: "fvup0", SNAT: netip.MustParseAddr("192.0.2.1"),
	}}
	if err := enforce.VerifyBaseline([]byte(raw), model); err != nil {
		t.Fatalf("kernel protection before NetBird startup: %v", err)
	}
	t.Log("AT25 kernel drop rules verified before NetBird, baseline completed before recovery and daemon startup")
}
