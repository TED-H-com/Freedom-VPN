package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type recoveryServices struct {
	*MemServices
	env                     *Env
	failEnable, failDisable string
	starts                  []string
}

func (s *recoveryServices) Start(ctx context.Context, unit string) error {
	s.starts = append(s.starts, unit)
	if unit == UnitUpdater || unit == UnitRecover || unit == UnitBaseline {
		lk, err := tryLock(ctx, s.env.Layout)
		if err != nil {
			return err
		}
		defer lk.Release()
	}
	return s.MemServices.Start(ctx, unit)
}
func (s *recoveryServices) Enable(ctx context.Context, unit string) error {
	if unit == s.failEnable {
		return errors.New("TEST ONLY enable failure")
	}
	return s.MemServices.Enable(ctx, unit)
}
func (s *recoveryServices) Disable(ctx context.Context, unit string) error {
	if unit == s.failDisable {
		return errors.New("TEST ONLY disable failure")
	}
	return s.MemServices.Disable(ctx, unit)
}

func TestPKG01_RollbackRestartsOnlyActiveOutsideUpdateLock(t *testing.T) {
	env, _ := alreadyInstalled(t)
	s := &recoveryServices{MemServices: env.Services.(*MemServices), env: env, failEnable: UnitNetbird}
	s.enabled[UnitNetbird] = false
	s.SetActive(UnitUpdater, "active")
	s.SetActive(UnitNetbirdUp, "inactive")
	env.Services = s
	dir := t.TempDir()
	req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "2"))
	if _, err := Install(t.Context(), env, req); err == nil || !strings.Contains(err.Error(), "enabling") {
		t.Fatalf("missed enable fault: %v", err)
	}
	j, err := readInstallJournal(env.Layout)
	if err != nil || !j.Undone || !unitActive(t, s, UnitRecover) || !unitActive(t, s, UnitUpdater) || unitActive(t, s, UnitFirstboot) || unitActive(t, s, UnitNetbirdUp) {
		t.Fatalf("rollback incomplete or restarted previously inactive unit: %v, starts %v", err, s.starts)
	}
	if len(s.starts) == 0 || s.starts[0] != UnitBaseline || !unitActive(t, s, UnitBaseline) {
		t.Fatalf("rollback restarted services before the baseline: %v", s.starts)
	}
	// Also simulate interruption before the lock-taking restart itself.
	retry, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := retry.Note("stop", UnitRecover, UnitRecover, "stopped"); err != nil {
		t.Fatal(err)
	}
	s.SetActive(UnitRecover, "inactive")
	s.failEnable = ""
	if _, err := Install(t.Context(), env, req); err != nil {
		t.Fatalf("could not finish interrupted restart: %v", err)
	}
}

func TestPKG01_RollbackKeepsProtectionForExistingAgent(t *testing.T) {
	env, req := alreadyInstalled(t)
	l := env.Layout
	s := &failingServices{MemServices: env.Services.(*MemServices), start: UnitNetbird}
	env.Services = s
	s.SetActive(UnitWatchdog, "inactive")
	s.SetActive(UnitNetbird, "inactive")
	mustRemove(t, filepath.Join(l.SystemdDir, UnitNetbird))
	_, err := Install(t.Context(), env, req)
	if err == nil || !strings.Contains(err.Error(), UnitNetbird) {
		t.Fatalf("missing start failure: %v", err)
	}
	j, err := readInstallJournal(l)
	if err != nil || !j.Undone || !unitActive(t, s, UnitAgent) || !unitActive(t, s, UnitWatchdog) {
		t.Fatalf("rollback stranded watchdog or journal: %v", err)
	}
	s.start = ""
	if _, err := Install(t.Context(), env, req); err != nil {
		t.Fatal(err)
	}
}

func TestPKG01_ConcurrentInstallCannotRotateJournal(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
	called := false
	env.Services = &serviceStartHook{env.Services, func() {
		called = true
		before := hashFile(t, env.Layout.journalFile())
		if _, err := Install(t.Context(), env, req); err == nil || AsError(err).Exit != ExitBusy {
			t.Fatalf("second install: %v", err)
		}
		if hashFile(t, env.Layout.journalFile()) != before {
			t.Fatal("concurrent install changed open journal")
		}
	}}
	if _, err := Install(t.Context(), env, req); err != nil || !called {
		t.Fatalf("first install: %v", err)
	}
}

func TestPKG01_RestoreEnablementAfterEnrollment(t *testing.T) {
	for _, fault := range []string{"late conflict", "updater write", "disable"} {
		t.Run(fault, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			s := &recoveryServices{MemServices: env.Services.(*MemServices), env: env}
			env.Services = s
			if err := s.Enable(t.Context(), UnitTimer); err != nil {
				t.Fatal(err)
			}
			if fault == "disable" {
				s.failDisable = UnitAgent
			}
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			next := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				out, err := next(ctx, name, args...)
				if name == l.agentBin() && args[0] == "enroll" && err == nil {
					if fault == "updater write" {
						blockWithDir(t, l.updaterConfig())
					} else {
						writeHostFile(t, l.sysctlFile(), "net.ipv4.ip_forward = 0\n")
					}
				}
				return out, err
			}
			if _, err := Install(t.Context(), env, req); err == nil || fileExists(req.TokenFile) {
				t.Fatalf("late failure missing: %v", err)
			}
			if fault == "disable" {
				j, err := readInstallJournal(l)
				if err != nil || j.Undone || !s.enabled[UnitAgent] {
					t.Fatal("disable failure lost")
				}
				s.failDisable = ""
				if err := prepareJournal(env); err != nil {
					t.Fatal(err)
				}
			}
			for _, unit := range requiredUnits {
				if s.enabled[unit] != (unit == UnitTimer) {
					t.Errorf("incorrect prior enablement for %s", unit)
				}
			}
			if s.Reloads < 2 || fileExists(filepath.Join(l.SystemdDir, UnitAgent)) {
				t.Fatal("did not restore and reload unit files")
			}
		})
	}
}

func TestPKG01_IndependentRollbackAndPackageOwnership(t *testing.T) {
	for _, fault := range []string{"install", "remove", "sysctl"} {
		t.Run(fault, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			j, err := openJournal(env)
			if err != nil {
				t.Fatal(err)
			}
			if fault == "sysctl" {
				if err := enableForwarding(j, l); err != nil {
					t.Fatal(err)
				}
				mustRemove(t, l.ProcIPForward)
				blockWithDir(t, l.ProcIPForward)
				if err := j.Rollback(t.Context()); err == nil || fileExists(l.sysctlFile()) {
					t.Fatal("failed live restoration stranded persistent forwarding")
				}
				if err := os.RemoveAll(l.ProcIPForward); err != nil {
					t.Fatal(err)
				}
				mustWrite(t, l.ProcIPForward, "1\n")
				if err := prepareJournal(env); err != nil || readTrim(t, l.ProcIPForward) != "0" {
					t.Fatalf("lost live cleanup: %v", err)
				}
				return
			}
			for _, p := range []string{l.Keyring, l.AptList} {
				if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
					t.Fatal(err)
				}
				mustWrite(t, p, "TEST ONLY original")
			}
			look := env.LookPath
			env.LookPath = func(name string) (string, error) {
				if name == "netbird" {
					return "", os.ErrNotExist
				}
				return look(name)
			}
			next := env.Command
			removes := 0
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name == "apt-get" {
					if args[0] == "install" && fault == "install" {
						return nil, errors.New("TEST ONLY install")
					}
					if args[0] == "remove" {
						removes++
						if removes == 1 {
							return nil, errors.New("TEST ONLY remove")
						}
					}
				}
				return next(ctx, name, args...)
			}
			installed, err := ensureNetbird(t.Context(), env, j)
			if (err == nil) != (fault == "remove") || installed != (fault == "remove") {
				t.Fatalf("unexpected install result: %v", err)
			}
			err = j.Rollback(t.Context())
			if fault == "install" && (err != nil || removes != 0) {
				t.Error("removed package without confirmed installation")
			}
			for _, p := range []string{l.Keyring, l.AptList} {
				if readTrim(t, p) != "TEST ONLY original" {
					t.Errorf("did not restore %s", filepath.Base(p))
				}
			}
			if fault == "remove" {
				if err == nil || j.file.Undone {
					t.Fatal("lost package removal error")
				}
				if err := prepareJournal(env); err != nil || removes != 2 {
					t.Fatalf("did not retry package removal: %v", err)
				}
			}
		})
	}
}

func TestPKG01_UnitEnablementNeedsEvidence(t *testing.T) {
	for _, tc := range []struct {
		state       string
		exit        int
		want, known bool
	}{
		{"enabled", 0, true, true}, {"disabled", 1, false, true}, {"masked", 1, false, false}, {"disabled", 5, false, false}, {"", 0, false, false},
	} {
		env := &Env{Command: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if _, ok := ctx.Deadline(); !ok || name != "systemctl" || args[0] != "is-enabled" {
				t.Fatal("unbounded or unexpected service query")
			}
			if tc.exit != 0 {
				return []byte(tc.state), exitStatus(t, tc.exit)
			}
			return []byte(tc.state), nil
		}}
		got, err := (systemdManager{env}).Enabled(t.Context(), UnitAgent)
		if (err == nil) != tc.known || got != tc.want {
			t.Errorf("query %q/%d reported %v, %v", tc.state, tc.exit, got, err)
		}
	}
}
