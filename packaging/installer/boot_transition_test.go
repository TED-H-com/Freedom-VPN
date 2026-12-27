package installer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPKG01_CustomBaselineIsNeverClaimed(t *testing.T) {
	for _, op := range []string{"install", "upgrade", "repair", "remove", "purge", "replaced"} {
		t.Run(op, func(t *testing.T) {
			ctx := t.Context()
			dir := t.TempDir()
			env := baseEnv(t, dir)
			if op == "upgrade" || op == "repair" || op == "replaced" {
				env, _ = alreadyInstalled(t)
			}
			l := env.Layout
			if err := os.MkdirAll(l.SystemdDir, 0755); err != nil {
				t.Fatal(err)
			}
			unit := filepath.Join(l.SystemdDir, UnitBaseline)
			if op == "upgrade" || op == "repair" {
				stripBootInstall(t, l)
			}
			const custom = "[Unit]\nDescription=TEST ONLY administrator service\n"
			mustWrite(t, unit, custom)
			s := &recordingServices{MemServices: env.Services.(*MemServices)}
			env.Services = s
			s.SetActive(UnitBaseline, "active")
			if err := s.Enable(ctx, UnitBaseline); err != nil {
				t.Fatal(err)
			}
			var err error
			switch op {
			case "install":
				_, err = Install(ctx, env, mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1")))
			case "repair":
				fx := mustRelease(t, dir, uuid.NewString(), "2")
				_, err = RepairBoot(ctx, env, fx.Manifest, fx.Artifact, fx.Trust)
			case "upgrade":
				fx := mustRelease(t, dir, uuid.NewString(), "2")
				_, err = Upgrade(ctx, env, fx.Manifest, fx.Artifact, fx.Trust)
			default:
				_, err = Remove(ctx, env, op == "purge")
			}
			got, _ := readRegular(unit)
			enabled, _ := s.Enabled(ctx, UnitBaseline)
			if err == nil || !strings.Contains(err.Error(), UnitBaseline) || len(s.take()) != 0 || !enabled || !unitActive(t, s, UnitBaseline) || string(got) != custom {
				t.Fatalf("custom unit was not protected, error %v", err)
			}
		})
	}
}

func stripBootInstall(t *testing.T, l Layout) {
	t.Helper()
	for _, name := range []string{filepath.Join(l.SystemdDir, UnitBaseline), filepath.Join(l.OptDir, "fvpn-boot-watchdog"), filepath.Join(l.InstallDir, "boot-ownership.json")} {
		if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func TestAT07_PreflightBeforeIdentityStop(t *testing.T) {
	for _, op := range []string{"image", "reenroll"} {
		t.Run(op, func(t *testing.T) {
			env, token := installed(t)
			l := env.Layout
			original := readInc(t, l)
			stripBootInstall(t, l)
			s := &recordingServices{MemServices: env.Services.(*MemServices)}
			env.Services = s
			var err error
			if op == "image" {
				_, err = ImagePrepare(t.Context(), env, true)
			} else {
				_, err = Reenroll(t.Context(), env, token)
			}
			if err == nil || !strings.Contains(err.Error(), UnitBaseline) || len(s.take()) != 0 || !unitActive(t, s, UnitAgent) || !unitActive(t, s, UnitNetbird) || !fileExists(token) || readInc(t, l) != original || fileExists(reenrollmentPath(l)) {
				t.Fatalf("late refusal: %v", err)
			}
		})
	}
}

func TestAT25_PendingWriteFailureKeepsBootGate(t *testing.T) {
	env, _ := alreadyInstalled(t)
	l := env.Layout
	stripBootInstall(t, l)
	mustWrite(t, filepath.Join(l.SystemdDir, UnitNetbird), "[Unit]\nAfter=network-online.target\n")
	s := env.Services.(*MemServices)
	s.SetActive(UnitBaseline, "inactive")
	if err := s.Disable(t.Context(), UnitBaseline); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(l.pendingUpgrade(), 0700); err != nil {
		t.Fatal(err)
	}
	fx := mustRelease(t, t.TempDir(), uuid.NewString(), "2")
	target, _ := os.Readlink(l.CurrentLink)
	if _, err := Upgrade(t.Context(), env, fx.Manifest, fx.Artifact, fx.Trust); err == nil || !strings.Contains(err.Error(), l.pendingUpgrade()) {
		t.Fatalf("expected pending write fault: %v", err)
	}
	if got, _ := os.Readlink(l.CurrentLink); got != target || !unitActive(t, s, UnitNetbird) || !baselineEnabled(t.Context(), s) {
		t.Fatal("handoff disturbed current or lost protection")
	}
	assertStableGate(t, l)
}

func assertStableGate(t *testing.T, l Layout) {
	t.Helper()
	for unit, cmd := range map[string]string{UnitNetbird: "verify-enforcement", UnitBaseline: "boot-baseline"} {
		body, err := readRegular(filepath.Join(l.SystemdDir, unit))
		if err != nil || !strings.Contains(string(body), filepath.Join(l.OptDir, "fvpn-boot-watchdog")+" "+cmd+" ") {
			t.Fatalf("%s does not use a stable checker", unit)
		}
	}
	for _, p := range []string{filepath.Join(l.OptDir, "fvpn-boot-watchdog"), filepath.Join(l.InstallDir, "boot-ownership.json")} {
		if !fileExists(p) {
			t.Fatalf("missing %s", p)
		}
	}
}

func TestAT07_RepairBlockedBootTransition(t *testing.T) {
	ctx := t.Context()
	env, token := installed(t)
	l := env.Layout
	s := &failingServices{MemServices: env.Services.(*MemServices), start: UnitBaseline}
	env.Services = s
	if _, err := Reenroll(ctx, env, token); err == nil || !strings.Contains(err.Error(), UnitBaseline) || fileExists(token) {
		t.Fatalf("did not reach blocked activation: %v", err)
	}
	identity := readInc(t, l)
	pending, err := readRegular(reenrollmentPath(l))
	if err != nil {
		t.Fatal(err)
	}
	// Restore the exact pair the previous installer created from absence.
	stripBootInstall(t, l)
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range []string{UnitBaseline, UnitNetbird} {
		raw, err := readRegular(filepath.Join(unitDir(t), unit))
		if err != nil {
			t.Fatal(err)
		}
		old := strings.ReplaceAll(string(raw), DefaultLayout().bootHelper(), "/opt/vpn-node/current/fvpn-watchdog")
		if err := j.WriteFile(filepath.Join(l.SystemdDir, unit), []byte(rewriteUnit(old, l)), 0644); err != nil {
			t.Fatal(err)
		}
		j.file.Records[len(j.file.Records)-1].Data = "" // legacy journal
	}
	if err := j.Finish(); err != nil {
		t.Fatal(err)
	}
	fx := mustRelease(t, t.TempDir(), uuid.NewString(), "2")
	if _, err := Reenroll(ctx, env, token); err == nil || !strings.Contains(err.Error(), "--repair-boot-only") {
		t.Fatalf("legacy resume not refused: %v", err)
	}
	if _, err := Upgrade(ctx, env, fx.Manifest, fx.Artifact, fx.Trust); err == nil {
		t.Fatal("pending identity permitted ordinary upgrade")
	}
	// Matching filenames and bytes cannot substitute for a creation record.
	if err := os.Remove(l.journalFile()); err != nil {
		t.Fatal(err)
	}
	if _, err := RepairBoot(ctx, env, fx.Manifest, fx.Artifact, fx.Trust); err == nil || !strings.Contains(err.Error(), "ownership") {
		t.Fatalf("unclaimed legacy pair was adopted: %v", err)
	}
	if err := j.flush(); err != nil {
		t.Fatal(err)
	}
	if err := s.Disable(ctx, UnitBaseline); err != nil {
		t.Fatal(err)
	}
	s.enable = UnitBaseline
	if _, err := RepairBoot(ctx, env, fx.Manifest, fx.Artifact, fx.Trust); err == nil || !strings.Contains(err.Error(), "enabling") {
		t.Fatalf("did not exercise repair rollback: %v", err)
	}
	s.enable = ""
	result, err := RepairBoot(ctx, env, fx.Manifest, fx.Artifact, fx.Trust)
	if err != nil || result.Status != "boot_repaired" {
		t.Fatalf("boot repair: %v", err)
	}
	assertStableGate(t, l)
	if got, err := readRegular(reenrollmentPath(l)); err != nil || !bytes.Equal(got, pending) || readInc(t, l) != identity || fileExists(token) || fileExists(l.pendingUpgrade()) || unitActive(t, s, UnitNetbird) || unitActive(t, s, UnitAgent) {
		t.Fatal("repair changed pending state, identity or services")
	}
	s.start = ""
	if _, err := Reenroll(ctx, env, token); err != nil {
		t.Fatal(err)
	}
	if readInc(t, l) != identity || fileExists(reenrollmentPath(l)) || strings.Count(joinedCalls(env), "fvpn-agent enroll") != 2 || !unitActive(t, s, UnitNetbird) {
		t.Fatal("did not resume the committed enrollment exactly once")
	}
}

func TestAT07_UnsupportedBootProtocolRefusedEarly(t *testing.T) {
	for _, op := range []string{"image", "reenroll"} {
		t.Run(op, func(t *testing.T) {
			env, token := installed(t)
			l := env.Layout
			original := readInc(t, l)
			s := &recordingServices{MemServices: env.Services.(*MemServices)}
			env.Services = s
			cmd := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name == l.bootHelper() {
					return nil, os.ErrInvalid
				}
				return cmd(ctx, name, args...)
			}
			var err error
			if op == "image" {
				_, err = ImagePrepare(t.Context(), env, true)
			} else {
				_, err = Reenroll(t.Context(), env, token)
			}
			if err == nil || !strings.Contains(err.Error(), "does not support") || len(s.take()) != 0 || !fileExists(token) || readInc(t, l) != original {
				t.Fatalf("incompatible checker was not refused early: %v", err)
			}
		})
	}
}

func TestPKG01_BootFilesRollbackAndRemoval(t *testing.T) {
	for _, purge := range []bool{true, false} {
		env, _ := alreadyInstalled(t)
		l := env.Layout
		previous := map[string][]byte{}
		for _, path := range []string{l.bootHelper(), l.bootOwnership(), l.baselineUnit(), filepath.Join(l.SystemdDir, UnitNetbird)} {
			b, err := readRegular(path)
			if err != nil {
				t.Fatal(err)
			}
			previous[path] = b
		}
		if err := os.Mkdir(l.pendingUpgrade(), 0700); err != nil {
			t.Fatal(err)
		}
		fx := bootRelease(t, unitDir(t), "2", []byte("#!/bin/sh\n# TEST ONLY newer checker\nexit 0\n"))
		if _, err := Upgrade(t.Context(), env, fx.Manifest, fx.Artifact, fx.Trust); err == nil || !strings.Contains(err.Error(), l.pendingUpgrade()) {
			t.Fatalf("did not reach pending write: %v", err)
		}
		for path, want := range previous {
			if got, err := readRegular(path); err != nil || !bytes.Equal(want, got) {
				t.Fatalf("rollback lost %s", path)
			}
		}
		if err := requireBootUnits(t.Context(), env); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(l.pendingUpgrade()); err != nil {
			t.Fatal(err)
		}
		if _, err := Remove(t.Context(), env, purge); err != nil {
			t.Fatal(err)
		}
		for path := range previous {
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatalf("removal left %s", path)
			}
		}
	}
}

func bootRelease(t *testing.T, units, seq string, watchdog []byte) ReleaseFixture {
	t.Helper()
	script := []byte("#!/bin/sh\nexit 0\n")
	fx, err := buildReleaseFixtureAt(t.TempDir(), units, uuid.NewString(), seq, map[string][]byte{
		"fvpn-agent": script, "fvpn-updater": script, "fvpn-watchdog": watchdog, "fvpn-node-install": script,
	}, installerTestNow())
	if err != nil {
		t.Fatal(err)
	}
	return fx
}

// An administrator replaces the fragment during a service operation. The
// next step must re-check it rather than relying on the initial preflight.
type replacingBaselineServices struct {
	*MemServices
	at, path string
}

func (s *replacingBaselineServices) Stop(ctx context.Context, unit string) error {
	if err := s.MemServices.Stop(ctx, unit); err != nil {
		return err
	}
	if unit == UnitBaseline && s.at == "stop" {
		return os.WriteFile(s.path, []byte("custom"), 0644)
	}
	return nil
}
func (s *replacingBaselineServices) Disable(ctx context.Context, unit string) error {
	if err := s.MemServices.Disable(ctx, unit); err != nil {
		return err
	}
	if unit == UnitBaseline && s.at == "disable" {
		return os.WriteFile(s.path, []byte("custom"), 0644)
	}
	return nil
}

func TestPKG01_BootClaimRechecked(t *testing.T) {
	for _, at := range []string{"stop", "disable", "rollback"} {
		t.Run(at, func(t *testing.T) {
			ctx := t.Context()
			env, _ := alreadyInstalled(t)
			l := env.Layout
			path := l.baselineUnit()
			s := &replacingBaselineServices{env.Services.(*MemServices), at, path}
			env.Services = s
			var err error
			if at == "rollback" {
				j, e := openJournal(env)
				if e != nil {
					t.Fatal(e)
				}
				body, e := readRegular(path)
				if e != nil {
					t.Fatal(e)
				}
				if e := j.WriteFile(path, body, 0644); e != nil {
					t.Fatal(e)
				}
				mustWrite(t, path, "custom")
				err = j.Rollback(ctx)
			} else {
				_, err = Remove(ctx, env, true)
			}
			body, _ := readRegular(path)
			enabled, _ := s.Enabled(ctx, UnitBaseline)
			if err == nil || !strings.Contains(err.Error(), UnitBaseline) || string(body) != "custom" || enabled != (at != "disable") || !fileExists(l.bootOwnership()) {
				t.Fatalf("lost replacement after %s: %v", at, err)
			}
		})
	}
}

func TestPKG01_BootRepairCrashKeepsIdentity(t *testing.T) {
	ctx := t.Context()
	env, token := installed(t)
	l := env.Layout
	identity := readInc(t, l)
	// Interruption after publishing the helper, before its new claim.
	j, err := openOperationJournal(env, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.WriteFile(l.bootHelper(), []byte("TEST ONLY interrupted write"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Reenroll(ctx, env, token); err == nil {
		t.Fatal("open repair allowed reenrollment")
	}
	fx := mustRelease(t, t.TempDir(), uuid.NewString(), "2")
	if _, err := RepairBoot(ctx, env, fx.Manifest, fx.Artifact, fx.Trust); err != nil {
		t.Fatal(err)
	}
	if err := requireBootUnits(ctx, env); err != nil {
		t.Fatal(err)
	}
	if readInc(t, l) != identity || !fileExists(token) || fileExists(l.pendingUpgrade()) {
		t.Fatal("repair changed identity or requested a switch")
	}
}

func TestPKG01_BootFragmentConflicts(t *testing.T) {
	// The manager is injected. These states must fail before any local file
	// lookup and never issue a mutating command.
	for _, reply := range []string{
		"LoadState=loaded\nFragmentPath=/run/systemd/system/" + UnitBaseline + "\n",
		"LoadState=masked\n",
		"LoadState=not-found\nDropInPaths=/run/systemd/system/" + UnitBaseline + ".d/custom.conf\n",
		"LoadState=loaded\nFragmentPath=" + DefaultLayout().baselineUnit() + "\nNeedDaemonReload=yes\n",
		"",
	} {
		env := &Env{}
		env.Services = systemdManager{env}
		env.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name != "systemctl" || len(args) != 3 || args[0] != "show" || args[2] != UnitBaseline {
				t.Fatal("unexpected command")
			}
			return []byte(reply), nil
		}
		if checkBaselineFragment(t.Context(), env) == nil {
			t.Fatal("accepted a conflicting or unknown unit")
		}
	}
}
