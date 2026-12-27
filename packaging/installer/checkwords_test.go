package installer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestPKG01_CheckSaysWhatEachDriftMeansAndRerunRepairsIt breaks a mode,
// a unit file, IPv4 forwarding and a service after a real install. The text
// form names each drift in words, offers the rerun only for what a rerun
// repairs, and the rerun it names leaves check healthy.
func TestPKG01_CheckSaysWhatEachDriftMeansAndRerunRepairsIt(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	id := "019a0000-0000-7000-8000-0000000000c1"
	fx := mustRelease(t, dir, id, "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(l.StateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(l.SystemdDir, UnitWatchdog)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.ProcIPForward, []byte("0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env.Services.(*MemServices).SetActive(UnitAgent, "failed")

	rep, err := Check(context.Background(), env)
	if err == nil || AsError(err).Exit != ExitDrifted {
		t.Fatalf("check %v %v", err, rep.Drifts)
	}
	text := rep.Text()
	rerun := " Running the same install command again, with release " + id + " and the same flags, repairs it."
	for _, want := range []string{
		"drifts: mode " + l.StateDir + ", units, unit " + UnitAgent + " failed, ip_forward\n",
		"  mode " + l.StateDir + ": Directory " + l.StateDir + " has mode 0755; it should be 0700." + rerun + "\n",
		"  units: The unit files in " + l.SystemdDir + " differ from the ones release " + id + " ships: " + UnitWatchdog + " is missing." + rerun + "\n",
		"  unit " + UnitAgent + " failed: " + UnitAgent + " is not running (systemd reports failed). `journalctl -u " + UnitAgent + "` says why.\n",
		"  ip_forward: IPv4 forwarding is off now (" + l.ProcIPForward + " reads 0), so the exit cannot forward member traffic." + rerun + "\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("check text lacks %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "\n  ") != len(rep.Drifts) {
		t.Fatalf("want one line in words for each of %d drifts:\n%s", len(rep.Drifts), text)
	}

	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	for key := range keys {
		if strings.Contains(key, "reason") {
			t.Fatalf("JSON grew a %q key; it keeps the drift codes alone", key)
		}
	}
	if !strings.Contains(string(keys["drifts"]), `"ip_forward"`) || strings.Contains(string(raw), "Running the same install command") {
		t.Fatalf("JSON drifts changed: %s", keys["drifts"])
	}

	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	again, err := Check(context.Background(), env)
	if err != nil {
		t.Fatalf("check after the rerun it named: %v %v", err, again.Drifts)
	}
	if strings.Contains(again.Text(), "\n  ") {
		t.Fatalf("a healthy check printed drift words:\n%s", again.Text())
	}
}

// TestPKG01_CheckOffersNoRerunAfterTheUpdaterSwitched keeps the rerun
// advice to the release install recorded: after the updater has moved the
// node, a rerun with the installed release would write the older units.
func TestPKG01_CheckOffersNoRerunAfterTheUpdaterSwitched(t *testing.T) {
	l := DefaultLayout()
	rep := &CheckReport{
		ReleaseID:     "019a0000-0000-7000-8000-0000000000c2",
		ReleaseSource: "updater_journal",
		InstallRecord: &installedState{ReleaseID: "019a0000-0000-7000-8000-0000000000c1"},
		Drifts:        []string{"units", "ip_forward"},
	}
	status := "`/opt/vpn-node/current/fvpn-updater status -journal /var/lib/vpn-node/update-journal/journal.db`"
	moved := " The updater has moved this node to release 019a0000-0000-7000-8000-0000000000c2 since install, so read " + status + " before you run install again."
	got := driftReasons(rep, l)
	want := []string{
		"units: The unit files in /etc/systemd/system differ from the ones release 019a0000-0000-7000-8000-0000000000c2 ships." + moved,
		"ip_forward: IPv4 forwarding is off, or /etc/sysctl.d/60-fvpn-node.conf is missing or changed, so the exit cannot forward member traffic." + moved,
	}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("reason %d:\n got %q\nwant %q", i, got[i], want[i])
		}
	}
}

// TestPKG01_EveryCheckDriftHasWords reads every drift check.go can add and
// requires words for each, on one line, never the fallback.
func TestPKG01_EveryCheckDriftHasWords(t *testing.T) {
	src, err := os.ReadFile("check.go")
	if err != nil {
		t.Fatal(err)
	}
	samples := []string{
		"platform", "installer_marker", "not_installed", "updater_journal",
		"updater_recovery_required", "directory /var/lib/vpn-node/state",
		"mode /var/lib/vpn-node/state", "units", "current",
		"unit " + UnitAgent + " inactive", "unit " + UnitUpdater + " failed",
		"identity", "ip_forward", "baseline", "baseline_enablement", "pending_release",
		"netbird", "netbird_version", "netbird_daemon",
	}
	sites := regexp.MustCompile(`rep\.Drifts = append\(rep\.Drifts, "([^"]*)"`).FindAllStringSubmatch(string(src), -1)
	if len(sites) < 17 {
		t.Fatalf("found %d drift sites in check.go", len(sites))
	}
	for _, site := range sites {
		covered := false
		for _, s := range samples {
			if s == site[1] || (strings.HasSuffix(site[1], " ") && strings.HasPrefix(s, site[1])) {
				covered = true
			}
		}
		if !covered {
			t.Fatalf("check.go adds drift %q and this test has no sample for it", site[1])
		}
	}
	rep := &CheckReport{
		ReleaseID: "019a0000-0000-7000-8000-0000000000c1", Drifts: samples,
		InstallRecord: &installedState{ReleaseID: "019a0000-0000-7000-8000-0000000000c1"},
		Baseline:      &BaselineResult{Status: "failed"},
		Netbird:       NetbirdStatus{Version: "netbird version 0.81.0\nbuilt somewhere", Daemon: "inactive"},
		Directories:   []DirStatus{{Path: "/var/lib/vpn-node/state", Mode: "0755", Expected: "0700"}},
	}
	got := driftReasons(rep, DefaultLayout())
	if len(got) != len(samples) {
		t.Fatalf("got %d reasons for %d drifts", len(got), len(samples))
	}
	for i, reason := range got {
		if !strings.HasPrefix(reason, samples[i]+": ") || strings.Contains(reason, "without a description") || strings.ContainsAny(reason, "\n\r") {
			t.Fatalf("drift %q: %q", samples[i], reason)
		}
	}
	for _, want := range []string{
		"not_installed: No install has finished on this machine: /etc/vpn-node/installed.json is missing or unreadable. Run install.",
		"identity: This node has no identity: /var/lib/vpn-node/identity/node.json is missing, so the agent cannot sign in to control as this node.",
		`netbird_version: NetBird reports "netbird version 0.81.0 built somewhere"; the node runs NetBird ` + NetBirdPin + " only, and install refuses another version.",
		"netbird_daemon: The NetBird service is not running. `journalctl -u " + UnitNetbird + "` says why.",
	} {
		found := false
		for _, reason := range got {
			found = found || reason == want
		}
		if !found {
			t.Fatalf("no reason %q in:\n%s", want, strings.Join(got, "\n"))
		}
	}
}
