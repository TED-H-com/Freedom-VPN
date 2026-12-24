package installer

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAT25_NetbirdRequiresVerifiedBaseline(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(unitDir(t), name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if UnitBaseline != "fvpn-baseline.service" || !slices.Contains(requiredUnits, UnitBaseline) ||
		!slices.Contains(expectActive, UnitBaseline) || startOrder[0] != UnitBaseline ||
		slices.Index(stopOrder, UnitBaseline) <= slices.Index(stopOrder, UnitNetbird) {
		t.Fatal("baseline ownership or service ordering changed")
	}
	daemon := read(UnitNetbird)
	for _, line := range []string{
		"Requires=" + UnitBaseline, "After=network-online.target " + UnitBaseline,
		"ExecStartPre=/opt/vpn-node/current/fvpn-watchdog verify-enforcement -config /etc/vpn-node/agent.json",
		"ProtectSystem=strict", "ReadWritePaths=-/var/lib/netbird -/etc/netbird /run/fvpn-netbird",
	} {
		if !strings.Contains(daemon, "\n"+line+"\n") {
			t.Errorf("NetBird missing %q", line)
		}
	}
	baseline := read(UnitBaseline)
	for _, line := range []string{
		"Type=oneshot", "RemainAfterExit=yes", "Before=" + UnitRecover + " " + UnitWatchdog + " " + UnitAgent,
		"ExecStart=/opt/vpn-node/current/fvpn-watchdog boot-baseline -config /etc/vpn-node/agent.json",
		"ProtectSystem=strict", "ProtectHome=yes", "PrivateTmp=yes", "NoNewPrivileges=yes",
		"CapabilityBoundingSet=CAP_NET_ADMIN", "AmbientCapabilities=CAP_NET_ADMIN",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(baseline, "\n"+line+"\n") {
			t.Errorf("baseline missing %q", line)
		}
	}
	for _, key := range []string{"Condition", "SuccessExitStatus=", "ExecCondition=", "ExecStop=", "ExecStart=-"} {
		if strings.Contains(baseline, "\n"+key) {
			t.Errorf("baseline can be skipped or undone via %q", key)
		}
	}
}

type bootServices struct {
	*recordingServices
	fault string
}

func (s *bootServices) Start(ctx context.Context, unit string) error {
	if unit == UnitBaseline && s.fault != "" {
		if s.fault == "refused" {
			return systemdRefusal(unit)
		}
		s.SetActive(unit, s.fault)
		return nil
	}
	return s.recordingServices.Start(ctx, unit)
}

func TestPKG01_BaselineFailureBlocksNetbird(t *testing.T) {
	for _, fault := range []string{"refused", "inactive", "activating", "failed"} {
		t.Run(fault, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			s := &bootServices{&recordingServices{MemServices: NewMemServices()}, fault}
			env.Services = s
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			_, err := Install(t.Context(), env, req)
			calls := s.take()
			if err == nil || !strings.Contains(err.Error(), UnitBaseline) || slices.Contains(calls, "start "+UnitNetbird) {
				t.Fatalf("baseline %s allowed activation, error %v, calls %v", fault, err, calls)
			}
			s.fault = ""
			if _, err := Install(t.Context(), env, req); err != nil {
				t.Fatal(err)
			}
			calls = s.take()
			if len(calls) == 0 || calls[0] != "start "+UnitBaseline || !slices.Contains(calls, "start "+UnitNetbird) {
				t.Fatalf("retry did not start the baseline before recovery and NetBird: %v", calls)
			}
		})
	}
}

func TestPKG01_UpgradeInstallsBootProtection(t *testing.T) {
	env, _ := alreadyInstalled(t)
	ctx := t.Context()
	l := env.layout()
	s := &failingServices{MemServices: env.Services.(*MemServices), enable: UnitBaseline}
	env.Services = s
	// Reproduce the previous installer layout while the daemon stays up.
	gate := filepath.Join(l.SystemdDir, UnitBaseline)
	daemon := filepath.Join(l.SystemdDir, UnitNetbird)
	const old = "[Unit]\nAfter=network-online.target\nWants=network-online.target\n"
	if err := os.Remove(gate); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(daemon, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(ctx, UnitBaseline); err != nil {
		t.Fatal(err)
	}
	if err := s.Disable(ctx, UnitBaseline); err != nil {
		t.Fatal(err)
	}
	fx := mustRelease(t, t.TempDir(), uuid.NewString(), "2")
	if _, err := Upgrade(ctx, env, fx.Manifest, fx.Artifact, fx.Trust); err == nil || !strings.Contains(err.Error(), UnitBaseline) {
		t.Fatalf("upgrade did not require enablement of boot protection: %v", err)
	}
	for _, p := range []string{gate, l.pendingUpgrade()} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("failed migration left %s", p)
		}
	}
	if raw, err := os.ReadFile(daemon); err != nil || string(raw) != old {
		t.Fatal("failed migration did not restore NetBird")
	}
	s.enable = ""
	result, err := Upgrade(ctx, env, fx.Manifest, fx.Artifact, fx.Trust)
	if err != nil || result.Status != statusStaged {
		t.Fatalf("migration failed: %v", err)
	}
	enabled, err := s.Enabled(ctx, UnitBaseline)
	if err != nil || !enabled || !unitsMatch(l, fx.ReleaseID) || !unitActive(t, s, UnitNetbird) {
		t.Fatal("upgrade did not install the boot dependency or interrupted the daemon")
	}
}

func TestPKG01_BaselineDriftAndRepair(t *testing.T) {
	env, req := alreadyInstalled(t)
	s := env.Services.(*MemServices)
	s.SetActive(UnitBaseline, "activating")
	report, _ := Check(t.Context(), env)
	if report.Status != statusDrifted || !slices.Contains(report.Drifts, "unit "+UnitBaseline+" activating") {
		t.Fatalf("unfinished protection passed check: %v", report.Drifts)
	}
	s.SetActive(UnitBaseline, "inactive")
	result, err := Install(t.Context(), env, req)
	if err != nil || result.Status != statusRepaired || !unitActive(t, s, UnitBaseline) {
		t.Fatalf("gate was not repaired: %v", err)
	}
	if err := s.Disable(t.Context(), UnitBaseline); err != nil {
		t.Fatal(err)
	}
	report, _ = Check(t.Context(), env)
	if report.Status != statusDrifted || !slices.Contains(report.Drifts, "baseline_enablement") {
		t.Fatalf("disabled protection passed check: %v", report.Drifts)
	}
	result, err = Install(t.Context(), env, req)
	if err != nil || result.Status != statusRepaired || !baselineEnabled(t.Context(), s) {
		t.Fatalf("boot enablement was not repaired: %v", err)
	}
}

func TestPKG01_HistoricalBootUnitsAreComparisonOnly(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	units := t.TempDir()
	for _, unit := range requiredUnits {
		if unit != UnitBaseline {
			mustWrite(t, filepath.Join(units, unit), "[Unit]\nDescription=TEST ONLY previous release\n")
		}
	}
	bins := make(map[string][]byte)
	for _, name := range []string{"fvpn-agent", "fvpn-watchdog", "fvpn-updater", "fvpn-node-install"} {
		bins[name] = []byte("#!/bin/sh\nexit 0\n")
	}
	fx, err := buildReleaseFixtureAt(dir, units, uuid.NewString(), "1", bins, installerTestNow())
	if err != nil {
		t.Fatal(err)
	}
	v, err := VerifyArchive(fx.Manifest, fx.Artifact, fx.Trust, "amd64", env.now())
	if err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(dir, "tree-1")
	if err := verifyRelease(fx.Artifact, tree, "amd64", v, env.layout(), false); err != nil {
		t.Fatalf("historical release could not be verified for migration: %v", err)
	}
	if err := extractRelease(fx.Artifact, tree, "amd64", v, env.layout()); err == nil || !strings.Contains(err.Error(), UnitBaseline) {
		t.Fatalf("accepted an incomplete candidate: %v", err)
	}
	mustWrite(t, filepath.Join(tree, "lib", "systemd", UnitNetbird), "changed")
	if err := verifyRelease(fx.Artifact, tree, "amd64", v, env.layout(), false); err == nil {
		t.Fatal("accepted a changed historical release")
	}
}
