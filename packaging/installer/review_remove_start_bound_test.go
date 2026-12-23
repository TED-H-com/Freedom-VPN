package installer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
)

func TestPKG01_NetbirdStartDeadline(t *testing.T) {
	for _, mode := range []string{"install", "firstboot"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			l := env.Layout
			run := func() (*Result, error) { return Install(t.Context(), env, req) }
			if mode == "firstboot" {
				if _, err := run(); err != nil {
					t.Fatal(err)
				}
				if _, err := ImagePrepare(t.Context(), env, true); err != nil {
					t.Fatal(err)
				}
				writeToken(t, l.firstbootToken())
				run = func() (*Result, error) { return FirstBoot(t.Context(), env) }
			}
			result, reason := "timeout", "systemd says the unit did not finish starting in time"
			if mode == "firstboot" {
				// A still-activating unit can have no failure recorded yet.
				result, reason = "success", "systemd says Result=success"
			}
			useSystemd(t, env, unitFake{result: result, log: "earlier line\nTEST ONLY client timed out\n"})
			next := env.Command
			var bounded, stopped, checked bool
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				switch name + " " + strings.Join(args, " ") {
				case "systemctl start " + UnitNetbirdUp:
					d, ok := ctx.Deadline()
					bounded = ok && time.Until(d) <= 120*time.Second && time.Until(d) > 60*time.Second
					return nil, context.DeadlineExceeded
				case "systemctl show --property=Result --value " + UnitNetbirdUp, "journalctl -u " + UnitNetbirdUp + " --no-pager -n 40 -o cat":
					if d, ok := ctx.Deadline(); !ok || time.Until(d) > 5*time.Second || stopped {
						t.Fatal("start diagnostics must be bounded and read before stop")
					}
				case "systemctl stop " + UnitNetbirdUp:
					if op, _, err := lockInstaller(t.Context(), l); err == nil || AsError(err).Exit != ExitBusy {
						t.Fatalf("operation lock dropped before stop: %v %v", op, err)
					}
					stopped = true
				case "systemctl is-active " + UnitNetbirdUp:
					if stopped {
						checked = true
					}
				}
				return next(ctx, name, args...)
			}
			_, err := run()
			if err == nil || !bounded || !checked || !strings.Contains(err.Error(), UnitNetbirdUp) || !strings.Contains(err.Error(), "retry") {
				t.Fatalf("bounded=%v stopped=%v checked=%v err=%v", bounded, stopped, checked, err)
			}
			for _, want := range []string{"did not finish in time", reason, "TEST ONLY client timed out", "start job was stopped"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("missing %q in %v", want, err)
				}
			}
			if _, err := Remove(t.Context(), env, false); err != nil {
				t.Fatalf("lock stranded: %v", err)
			}
		})
	}
}

func TestPKG01_NetbirdQuickStartFailure(t *testing.T) {
	for _, tc := range []struct {
		name, outcome string
		noActive      bool
	}{
		{"stopped", "start job was stopped", false},
		{"unconfirmed", "Run systemctl stop " + UnitNetbirdUp, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := baseEnv(t, t.TempDir())
			useSystemd(t, env, unitFake{
				fail: "systemctl start " + UnitNetbirdUp, err: exitStatus(t, 1),
				result: "exit-code", log: "earlier line\nTEST ONLY setup key expired\n", noActive: tc.noActive,
			})
			err := env.services().Start(t.Context(), UnitNetbirdUp)
			if err == nil {
				t.Fatal("failed start was accepted")
			}
			msg := unitWords(err)
			for _, want := range []string{"systemctl start " + UnitNetbirdUp, "systemd says the unit's program exited with an error", `the last line ` + UnitNetbirdUp + ` logged was "TEST ONLY setup key expired"`, tc.outcome, "retry"} {
				if !strings.Contains(msg, want) {
					t.Errorf("missing %q in %s", want, msg)
				}
			}
		})
	}
}

func TestPKG01_NetbirdUpBoundsClient(t *testing.T) {
	env, _ := alreadyInstalled(t)
	l := env.Layout
	key := filepath.Join(l.IdentityDir, "setup.key")
	if err := os.WriteFile(key, []byte("TEST ONLY"), 0600); err != nil {
		t.Fatal(err)
	}
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name != "netbird" || args[0] != "up" {
			t.Fatal("unexpected invocation")
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Error("unbounded NetBird client")
			return nil, nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if err := NetbirdUp(t.Context(), env); err == nil || time.Since(start) != 60*time.Second {
			t.Fatalf("elapsed %v error %v", time.Since(start), err)
		}
	})
}

func TestPKG01_KilledStartReportsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		stopped := false
		env := &Env{Command: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			switch name + " " + strings.Join(args, " ") {
			case "systemctl start " + UnitNetbirdUp:
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("unbounded start")
				}
				<-ctx.Done()
				// CommandContext may report the killed process instead of ctx.Err().
				return nil, os.ErrProcessDone
			case "systemctl show --property=Result --value " + UnitNetbirdUp, "journalctl -u " + UnitNetbirdUp + " --no-pager -n 40 -o cat":
				return nil, os.ErrPermission
			case "systemctl stop " + UnitNetbirdUp:
				stopped = true
			case "systemctl is-active " + UnitNetbirdUp:
				return []byte("inactive\n"), nil
			default:
				t.Fatal("unexpected command")
			}
			return nil, nil
		}}
		err := env.services().Start(t.Context(), UnitNetbirdUp)
		if err == nil || !stopped || time.Since(start) != 120*time.Second || !strings.Contains(unitWords(err), "did not finish in time") || !strings.Contains(unitWords(err), "start job was stopped") {
			t.Fatalf("stop=%t elapsed=%v err=%v", stopped, time.Since(start), err)
		}
	})
}
