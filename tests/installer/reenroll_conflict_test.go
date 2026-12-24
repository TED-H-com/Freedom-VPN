//go:build installer

package installertest

import (
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/packaging/installer"
)

func TestAT07_SystemdWrongNodeRecovery(t *testing.T) {
	const c = "fvpn-w5-node-installer-other-node"
	const token = "/run/w5-reenroll"
	const other = "TEST-ONLY-other-node"
	startSystemd(t, c)
	stage(t, c)
	writeStdin(t, c, token, other+"\n", "0600")
	url, ca, bundle := startControl(t, c, "--other-node-token-file", token)
	writeStdin(t, c, "/run/w5-token", token1+"\n", "0600")
	if _, out, code := doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "/run/w5-token"); code != 0 {
		t.Fatalf("install %d %s", code, installerDiagnostic(out))
	}
	first := readIdentity(t, c)
	mustExec(t, c, "systemctl", "stop", "fvpn-agent")
	retained := observeReenrollment(t, c, first)
	args := []string{"/usr/local/bin/fvpn-node-install", "reenroll", "--json", "--token-file", token, "--enroll-url", url}
	start := time.Now()
	out, code := dexec(t, c, args...)
	elapsed := time.Since(start)
	// Allow for release hashing, HTTPS, disk sync and unit shutdown on CI.
	if code != installer.ExitFailed || elapsed > 12*time.Second || !strings.Contains(out, "another node") ||
		!strings.Contains(out, "same token file path and original enrollment address") ||
		!strings.Contains(out, "remove --purge") || strings.Contains(out, other) {
		t.Fatalf("wrong-node refusal exit %d after %v", code, elapsed)
	}
	if readIdentity(t, c).Node == first.Node {
		t.Fatal("fixture did not issue another node")
	}
	mustExec(t, c, "test", "!", "-e", token)
	mustExec(t, c, "test", "-s", "/var/lib/vpn-node/reenroll.pending")
	mustExec(t, c, "test", "!", "-e", "/var/lib/vpn-node/identity/setup.key")
	// Exercise the independent systemd job as well, including its real
	// dependency and the agent's refusal to bootstrap the other node.
	mustExec(t, c, "systemctl", "start", "fvpn-baseline", "fvpn-agent", "fvpn-netbird")
	start = time.Now()
	_, code = dexec(t, c, "systemctl", "start", "fvpn-node-netbird-up")
	wait := time.Since(start)
	mustExec(t, c, "systemctl", "stop", "fvpn-node-netbird-up", "fvpn-agent")
	if code == 0 || wait > 5*time.Second {
		t.Fatalf("setup wait exit %d after %v", code, wait)
	}
	mustExec(t, c, "test", "!", "-e", "/var/lib/vpn-node/identity/setup.key")
	writeStdin(t, c, token, token2+"\n", "0600")
	out, code = dexec(t, c, args...)
	if code != 0 || strings.Contains(out, token2) {
		t.Fatalf("corrected retry exit %d", code)
	}
	last := readIdentity(t, c)
	if last.Node != first.Node || last.Inc == first.Inc {
		t.Fatal("recovery did not restore the original node")
	}
	retained(last.Inc)
	mustExec(t, c, "test", "!", "-e", "/var/lib/vpn-node/reenroll.pending")
	mustExec(t, c, "test", "-s", "/var/lib/vpn-node/identity/setup.key")
	mustCheck(t, c, 0)
	t.Logf("wrong node rejected in %v, systemd setup wait rejected in %v, corrected retry healthy", elapsed, wait)
}
