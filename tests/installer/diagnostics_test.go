//go:build installer

package installertest

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/packaging/installer"
)

// Only containers booted with systemd have node units. In particular,
// TestBootstrap executes install.sh on the runner and must never inspect
// the host's services. Collect evidence before removing a failed container.
func cleanupSystemd(t *testing.T, name string) {
	t.Helper()
	t.Cleanup(func() {
		defer func() { _ = exec.Command("docker", "rm", "-fv", name).Run() }()
		if t.Failed() {
			logNodeUnits(t, name)
		}
	})
}

func logNodeUnits(t *testing.T, name string) {
	t.Helper()
	// Best effort under one deadline. status returns nonzero for a failed
	// or inactive unit. Keep stdout in either case, never dump raw stderr.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	run := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "docker", append([]string{"exec", name}, args...)...)
		cmd.WaitDelay = time.Second
		out, err := cmd.Output()
		if err != nil && len(out) == 0 {
			t.Logf("%s %s unavailable: %v", name, args, err)
		}
		return string(out)
	}
	units := []string{
		installer.UnitAgent, installer.UnitNetbirdUp, installer.UnitNetbird, installer.UnitWatchdog,
		installer.UnitRecover, installer.UnitUpdater, installer.UnitTimer, installer.UnitFirstboot,
	}
	list := run("systemctl", "list-units", "fvpn-*", "--all", "--plain", "--no-pager", "--no-legend", "--full")
	t.Logf("%s systemctl list-units 'fvpn-*' --all (unit, load, active, sub)", name)
	for _, line := range strings.Split(list, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 4 && strings.HasPrefix(fields[0], "fvpn-") {
			t.Log(strings.Join(fields[:4], " "))
		}
	}
	const limit = 20
	for _, unit := range units {
		if ctx.Err() != nil {
			t.Log("unit diagnostics deadline reached")
			break
		}
		// status includes process command lines and its own unfiltered
		// journal by default. Extract only manager state and exit evidence.
		status := run("systemctl", "status", unit, "--no-pager", "--full", "--lines=0")
		t.Logf("systemctl status %s: %s", unit, strings.Join(managerState.FindAllString(status, 8), " "))
		tail := run("journalctl", "-u", unit, "--no-pager", "--quiet", "-n", strconv.Itoa(limit), "-o", "short-monotonic")
		t.Logf("journalctl -u %s (last %d, filtered)\n%s", unit, limit, journalSummary(tail, limit))
	}
}

var managerState = regexp.MustCompile(`Loaded: [a-z-]+|Active: [a-z-]+( \([a-z-]+\))?|Result: [a-z-]+|Main PID: [0-9]+|code=(exited|killed|dumped), status=[0-9]+(/[A-Z_]+)?`)

// unitWords can embed the last journal message in an installer error. Keep
// the command and systemd result, leaving journal evidence to logNodeUnits.
// Assertions still consume the original CLI output.
func installerDiagnostic(out string) string {
	prefix, _, echoed := strings.Cut(out, "; the last line ")
	if echoed {
		prefix += " [journal filtered]"
	}
	return strings.NewReplacer(token2, "[filtered]", token1, "[filtered]").Replace(prefix)
}

// Project messages onto known diagnostic phrases. A denylist would miss
// bare credentials, PEM continuation lines, and unlabelled command output.
// Never copy a message, argument, arbitrary attribute or journal prefix.
var journalEvidence = regexp.MustCompile(strings.Join([]string{
	`^\[ *[0-9]+\.[0-9]+\]`,
	`Starting|Started|Stopping|Stopped|Deactivated successfully|Failed to start|Failed with result|Dependency failed|Scheduled restart job|Start request repeated too quickly`,
	`exit-code|start-limit-hit|timed out|code=(exited|killed|dumped), status=[0-9]+|read-only file system|permission denied|no such file or directory|connection refused|address already in use`,
	`level=(INFO|WARN|ERROR)|agent: boot failed|active release identity is inconsistent|identity certificate is unavailable|identity revoked|enrollment failed|enforcement dependency unavailable`,
	`usage store|database belongs to another node incarnation|usage settlement|usage meter|usage upload|usage checkpoint|database is locked`,
	`bootstrap stored|bootstrap empty|bootstrap|was not written within 60 seconds|controlclient: http [0-9]{3}|control request (failed|ended)|BOOTSTRAP_(NOT_READY|EXPIRED|CONSUMED)|IDENTITY_REVOKED`,
	`desired state rejected|desired state|lease rejected|\blease\b|baseline (write|decision|canceled)|watchdog pass (failed|recovered)|heartbeat|updater recover|forwarding stays blocked|member forwarding must stay blocked`,
	`cannot read|cannot start|cannot use the configuration|UPDATE_BUSY|ROLLBACK_FAILED|CHECKPOINT_FAILED|HASH_MISMATCH|VALIDATION_FAILED|STORE_UNAVAILABLE`,
}, "|"))

func journalSummary(raw string, limit int) string {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	var result []string
	for _, line := range lines[max(0, len(lines)-limit):] {
		if line == "" {
			continue
		}
		parts := journalEvidence.FindAllString(line, 10)
		if len(parts) == 0 || len(parts) == 1 && strings.HasPrefix(parts[0], "[") {
			parts = append(parts, "[filtered]")
		}
		result = append(result, strings.Join(parts, " "))
	}
	return strings.Join(result, "\n")
}

func TestSEC02_FilterUnitDiagnostics(t *testing.T) {
	const marker = "DO_NOT_PRINT"
	raw := "Started\n[ 1.0] level=ERROR msg=\"usage store\" err=\"usagestore: database belongs to another node incarnation\"\n" +
		"[ 2.0] Authorization: Bearer " + marker + "\n[ 3.0] setup_key=" + marker + "\n" + marker
	want := "[ 1.0] level=ERROR usage store database belongs to another node incarnation\n[ 2.0] [filtered]\n[ 3.0] [filtered]\n[filtered]"
	if journalSummary(raw, 4) != want {
		t.Fatal("journal filtering lost diagnostic evidence or retained untrusted text")
	}
	status := "Active: failed (Result: exit-code)\nExecStart=/bin/program --token " + marker + " (code=exited, status=1/FAILURE)"
	if strings.Join(managerState.FindAllString(status, 8), " ") != "Active: failed Result: exit-code code=exited, status=1/FAILURE" {
		t.Fatal("status filtering must retain state and exit status only")
	}
	if installerDiagnostic("failed; the last line fvpn-agent.service logged was "+marker) != "failed [journal filtered]" {
		t.Fatal("installer echoed an unfiltered journal line")
	}
}
