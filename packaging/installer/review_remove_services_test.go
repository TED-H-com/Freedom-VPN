package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPKG01_StopAndQueryFailure(t *testing.T) {
	for _, op := range []string{"remove", "image-prepare", "reenroll"} {
		for _, file := range []string{"present", "deleted"} {
			t.Run(op+"/"+file, func(t *testing.T) {
				env, token := installed(t)
				l := env.Layout
				unitPath := filepath.Join(l.SystemdDir, UnitAgent)
				unit, err := os.ReadFile(unitPath)
				if err != nil {
					t.Fatal(err)
				}
				if file == "deleted" {
					if err := os.Remove(unitPath); err != nil {
						t.Fatal(err)
					}
				}
				key := filepath.Join(l.IdentityDir, "key.pem")
				before := hashFile(t, key)
				usage := l.usageDB()
				if err := os.WriteFile(usage, []byte("TEST ONLY\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				failing := true
				disabled := false
				next := env.Command
				env.Services = systemdManager{env: env}
				inactive := exitStatus(t, 3)
				active := map[string]bool{}
				env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
					if name == "systemctl" {
						switch strings.Join(args, " ") {
						case "stop " + UnitAgent, "is-active " + UnitAgent:
							if failing {
								return nil, errors.New("TEST ONLY manager unavailable")
							}
						case "disable " + UnitAgent:
							disabled = true
							fallthrough
						case "start " + UnitAgent, "enable " + UnitAgent:
							if !fileExists(unitPath) {
								return nil, errors.New("TEST ONLY missing unit")
							}
						case "show --property=LoadState --value " + UnitAgent:
							return []byte("not-found\n"), nil
						}
						switch args[0] {
						case "start", "stop":
							active[args[1]] = args[0] == "start"
						case "is-active":
							if active[args[1]] {
								return []byte("active\n"), nil
							}
							return []byte("inactive\n"), inactive
						}
					}
					return next(ctx, name, args...)
				}
				run := func() error {
					var err error
					switch op {
					case "remove":
						_, err = Remove(t.Context(), env, true)
					case "image-prepare":
						_, err = ImagePrepare(t.Context(), env, true)
					case "reenroll":
						_, err = Reenroll(t.Context(), env, token)
					}
					return err
				}
				if err := run(); err == nil || !strings.Contains(err.Error(), UnitAgent) {
					t.Fatalf("unconfirmed stop accepted or unnamed: %v", err)
				}
				if disabled || hashFile(t, key) != before || !fileExists(usage) || !fileExists(token) ||
					fileExists(l.RetiredDir) || fileExists(unitPath) != (file == "present") || !forwardingOn(l) {
					t.Fatal("continued cleanup after an unconfirmed stop")
				}
				failing = false
				if file == "deleted" && op != "remove" {
					if err := run(); err == nil || !strings.Contains(err.Error(), UnitAgent) || hashFile(t, key) != before || !fileExists(usage) || !fileExists(token) || fileExists(l.RetiredDir) {
						t.Fatalf("missing agent unit did not prevent destructive changes: %v", err)
					}
					if err := os.WriteFile(unitPath, unit, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if err := run(); err != nil {
					t.Fatalf("retry: %v", err)
				}
			})
		}
	}
}

func TestPKG01_ActivePreservesQueryFailure(t *testing.T) {
	unavailable := errors.New("TEST ONLY manager unavailable")
	for _, tc := range []struct {
		state string
		err   error
	}{
		{"", unavailable}, {"inactive", unavailable}, {"", nil}, {"unknown", nil},
	} {
		env := &Env{Command: func(context.Context, string, ...string) ([]byte, error) {
			return []byte(tc.state), tc.err
		}}
		_, err := (systemdManager{env}).Active(t.Context(), UnitAgent)
		if err == nil || (tc.err != nil && !errors.Is(err, tc.err)) {
			t.Errorf("query %q, %v returned %v", tc.state, tc.err, err)
		}
	}
}

func TestPKG01_MissingFileDoesNotProveUnitAbsent(t *testing.T) {
	env, _ := installed(t)
	if err := os.Remove(filepath.Join(env.Layout.SystemdDir, UnitAgent)); err != nil {
		t.Fatal(err)
	}
	useSystemd(t, env, unitFake{fail: "systemctl disable " + UnitAgent, err: exitStatus(t, 1), noRead: true})
	if _, err := Remove(t.Context(), env, true); err == nil || !identityPresent(env.Layout) {
		t.Fatalf("purge accepted a failed disable without evidence of unit absence: %v", err)
	}
}

func TestPKG01_DamagedServiceStateIsNotInactive(t *testing.T) {
	env := baseEnv(t, t.TempDir())
	l := env.Layout
	blockWithFile(t, l.servicesFile())
	before := hashFile(t, l.servicesFile())
	env.Services = &fileServices{path: l.servicesFile()}
	if _, err := Remove(t.Context(), env, true); err == nil {
		t.Fatal("purge discarded unreadable service state")
	}
	if hashFile(t, l.servicesFile()) != before {
		t.Fatal("stop overwrote unreadable service state")
	}
}
