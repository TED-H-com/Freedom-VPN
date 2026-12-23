package installer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPKG01_ReplayDeletedUnit(t *testing.T) {
	for _, status := range []int{1, 4} {
		env := baseEnv(t, t.TempDir())
		useSystemd(t, env, unitFake{})
		l := env.Layout
		unit := filepath.Join(l.SystemdDir, UnitAgent)
		j, err := openJournal(env)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(l.SystemdDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := j.Note("reload", "", "", ""); err != nil {
			t.Fatal(err)
		}
		if err := j.WriteFile(unit, []byte("TEST ONLY"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := j.Note("enable", UnitAgent, UnitAgent, "previously disabled"); err != nil {
			t.Fatal(err)
		}
		// Crash after disable and unlink, before saving progress or reloading.
		if err := os.Remove(unit); err != nil {
			t.Fatal(err)
		}
		next := env.Command
		env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name == "systemctl" && args[0] == "is-enabled" {
				out := "Failed to get unit file state: No such file or directory"
				if status == 4 {
					out = "not-found\n"
				}
				return []byte(out), exitStatus(t, status)
			}
			return next(ctx, name, args...)
		}
		if err := prepareJournal(env); err != nil || fileExists(l.journalFile()) || fileExists(unit) {
			t.Errorf("missing unit (exit %d) stranded rollback: %v", status, err)
		}
	}
}

func TestAT07_ReenrollmentAndOpenInstall(t *testing.T) {
	for _, cmd := range []string{"reenroll", "install", "upgrade"} {
		t.Run(cmd, func(t *testing.T) {
			env, token := installed(t)
			l := env.Layout
			old := readInc(t, l)
			j, err := openJournal(env)
			if err != nil {
				t.Fatal(err)
			}
			if err := j.Note("write", l.agentConfig(), "", ""); err != nil {
				t.Fatal(err)
			}
			if cmd == "reenroll" {
				_, err := Reenroll(t.Context(), env, token)
				if err == nil || !strings.Contains(err.Error(), "install") || !fileExists(token) || readInc(t, l) != old {
					t.Fatalf("started retirement during open install: %v", err)
				}
				return
			}
			if err := markReenrollment(l, testPublicOrigin, ""); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "2"))
			if cmd == "upgrade" {
				_, err = Upgrade(t.Context(), env, req.ManifestPath, req.ArtifactPath, req.TrustPath)
			} else {
				_, err = Install(t.Context(), env, req)
			}
			if err == nil || !strings.Contains(err.Error(), "reenroll") || !fileExists(l.agentConfig()) || !fileExists(l.journalFile()) {
				t.Fatalf("replayed before protecting pending request: %v", err)
			}
		})
	}
}

func TestPKG01_RollbackBeforeNetbirdVersion(t *testing.T) {
	for _, fault := range []string{"exit", "wrong version"} {
		t.Run(fault, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			next, look := env.Command, env.LookPath
			present := false
			removes := 0
			env.LookPath = func(name string) (string, error) {
				if name == "netbird" && !present {
					return "", os.ErrNotExist
				}
				return look(name)
			}
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name == "apt-get" {
					switch args[0] {
					case "install":
						present = true
					case "remove":
						removes++
						if removes == 1 {
							return nil, exitStatus(t, 100)
						}
						present = false
					}
				}
				if name == "netbird" && args[0] == "version" && removes < 2 {
					if fault == "exit" {
						return nil, exitStatus(t, 1)
					}
					return []byte("0.81.0"), nil
				}
				return next(ctx, name, args...)
			}
			if _, err := Install(t.Context(), env, req); err == nil || !present || removes != 1 {
				t.Errorf("failed verification left no removal attempt: %v", err)
			}
			f, err := readInstallJournal(env.Layout)
			if err != nil || f.Phase != "open" {
				t.Errorf("lost rollback evidence: %s %v", f.Phase, err)
			}
			if _, err := Install(t.Context(), env, req); err != nil || removes != 2 || !present {
				t.Errorf("retry did not recover before version check: %v", err)
			}
		})
	}
}

func TestPKG01_LegacyPackageIntent(t *testing.T) {
	env := baseEnv(t, t.TempDir())
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Note("package", "netbird", "netbird", ""); err != nil {
		t.Fatal(err)
	}
	next := env.Command
	state := "installed"
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		switch name {
		case "apt-get":
			t.Fatal("unconfirmed ownership must not remove a package")
		case "dpkg-query":
			if state == "error" {
				return nil, exitStatus(t, 2)
			}
			return []byte("dpkg\tinstalled\nnetbird\t" + state + "\n"), nil
		}
		return next(ctx, name, args...)
	}
	for _, state = range []string{"installed", "error", "half-installed", "config-files"} {
		err := prepareJournal(env)
		if state == "config-files" {
			if err != nil || fileExists(env.Layout.journalFile()) {
				t.Fatalf("removed package blocked recovery: %v", err)
			}
		} else if err == nil || !fileExists(env.Layout.journalFile()) {
			t.Fatalf("lost evidence for %s", state)
		}
	}
}
