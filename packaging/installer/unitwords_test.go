package installer

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"unicode/utf8"
)

// unitFake is what systemd answers: the one systemctl line that fails, the
// Result systemd records for the unit and the unit's journal. With noRead
// the result and the journal cannot be read.
type unitFake struct {
	fail     string
	err      error
	result   string
	log      string
	noRead   bool
	noActive bool
}

// useSystemd makes env control units through systemctl, as on a real host,
// and has systemd answer as f says. Other commands run as before.
func useSystemd(t *testing.T, env *Env, f unitFake) {
	t.Helper()
	next := env.Command
	active := make(map[string]bool)
	env.Services = systemdManager{env: env}
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		line := name + " " + strings.Join(args, " ")
		switch {
		case line == f.fail:
			return nil, f.err
		case name == "systemctl" && len(args) == 2 && (args[0] == "start" || args[0] == "stop"):
			active[args[1]] = args[0] == "start"
		case strings.HasPrefix(line, "systemctl is-active "):
			if active[args[1]] {
				return []byte("active\n"), nil
			}
			if f.noActive {
				return nil, nil
			}
			// The stop succeeded. A blank response cannot confirm that.
			return []byte("inactive\n"), nil
		case strings.HasPrefix(line, "systemctl show ") || strings.HasPrefix(line, "journalctl "):
			if f.noRead {
				return nil, exitStatus(t, 1)
			}
			if strings.HasPrefix(line, "systemctl show --property=LoadState ") {
				return []byte("not-found\n"), nil
			}
			if strings.HasPrefix(line, "journalctl ") {
				return []byte(f.log), nil
			}
			return []byte(f.result + "\n"), nil
		}
		if next == nil {
			return nil, nil
		}
		return next(ctx, name, args...)
	}
}

func Test6_3_UnitStepsSayWhatSystemdDid(t *testing.T) {
	killed := exec.Command("sh", "-c", "kill -9 $$").Run()
	if killed == nil {
		t.Fatal("sh was not killed")
	}
	log := "fvpn-agent: starting\nfvpn-agent: cannot open /etc/vpn-node/agent.json: permission denied\n\n"
	logged := `; the last line ` + UnitAgent + ` logged was "fvpn-agent: cannot open /etc/vpn-node/agent.json: permission denied"`
	for _, tc := range []struct {
		name string
		f    unitFake
		step func(context.Context, ServiceManager) error
		want string
	}{
		{"a stop that systemctl refuses", unitFake{fail: "systemctl stop " + UnitAgent, err: exitStatus(t, 1)},
			func(ctx context.Context, s ServiceManager) error { return s.Stop(ctx, UnitAgent) },
			"systemctl stop " + UnitAgent + " stopped with exit status 1; the line above from systemctl says why"},
		{"a reload that systemctl refuses", unitFake{fail: "systemctl daemon-reload", err: exitStatus(t, 1)},
			func(ctx context.Context, s ServiceManager) error { return s.DaemonReload(ctx) },
			"systemctl daemon-reload stopped with exit status 1; the line above from systemctl says why"},
		{"an enable that systemctl refuses", unitFake{fail: "systemctl enable " + UnitAgent, err: exitStatus(t, 1)},
			func(ctx context.Context, s ServiceManager) error { return s.Enable(ctx, UnitAgent) },
			"systemctl enable " + UnitAgent + " stopped with exit status 1; the line above from systemctl says why"},
		{"a program that exits with an error", unitFake{fail: "systemctl start " + UnitAgent, err: exitStatus(t, 1), result: "exit-code", log: log},
			func(ctx context.Context, s ServiceManager) error { return s.Start(ctx, UnitAgent) },
			"systemctl start " + UnitAgent + " stopped with exit status 1; systemd says the unit's program exited with an error" + logged},
		{"a unit that failed too often", unitFake{fail: "systemctl start " + UnitAgent, err: exitStatus(t, 1), result: "start-limit-hit"},
			func(ctx context.Context, s ServiceManager) error { return s.Start(ctx, UnitAgent) },
			"systemctl start " + UnitAgent + " stopped with exit status 1; systemd says the unit failed to start too many times in a row, so systemd stopped trying; systemctl reset-failed " + UnitAgent + " lets it try again"},
		{"a result the installer does not know", unitFake{fail: "systemctl start " + UnitAgent, err: exitStatus(t, 1), result: "TEST-ONLY-result"},
			func(ctx context.Context, s ServiceManager) error { return s.Start(ctx, UnitAgent) },
			"systemctl start " + UnitAgent + " stopped with exit status 1; systemd says the unit ended with the result TEST-ONLY-result"},
		{"a start whose result and log cannot be read", unitFake{fail: "systemctl start " + UnitAgent, err: exitStatus(t, 1), noRead: true},
			func(ctx context.Context, s ServiceManager) error { return s.Start(ctx, UnitAgent) },
			"systemctl start " + UnitAgent + " stopped with exit status 1; the line above from systemctl says why"},
		{"systemctl ended by a signal", unitFake{fail: "systemctl start " + UnitAgent, err: killed, noRead: true},
			func(ctx context.Context, s ServiceManager) error { return s.Start(ctx, UnitAgent) },
			"systemctl start " + UnitAgent + " was stopped by a signal before it finished"},
		{"a stop that does not finish in time", unitFake{fail: "systemctl stop " + UnitAgent, err: context.DeadlineExceeded},
			func(ctx context.Context, s ServiceManager) error { return stopForBinaryReplace(ctx, s, UnitAgent) },
			"systemctl stop " + UnitAgent + " did not finish in time; systemctl status " + UnitAgent + " shows what systemd is still doing"},
		{"a stop cut short", unitFake{fail: "systemctl stop " + UnitAgent, err: context.Canceled},
			func(ctx context.Context, s ServiceManager) error { return s.Stop(ctx, UnitAgent) },
			"systemctl stop " + UnitAgent + " was stopped before it finished"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &Env{}
			useSystemd(t, env, tc.f)
			err := tc.step(context.Background(), env.services())
			if err == nil {
				t.Fatal("the step succeeded")
			}
			if got := unitWords(err); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}

	t.Run("another service manager's words are kept", func(t *testing.T) {
		if got := unitWords(errors.New("TEST ONLY refusal\nsecond line")); got != "TEST ONLY refusal second line" {
			t.Fatalf("got %q", got)
		}
		if got := unitWords(errf(ExitFailed, "failed", "TEST ONLY installer refusal")); got != "TEST ONLY installer refusal" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("every result systemd records has words", func(t *testing.T) {
		for _, r := range []string{"exit-code", "signal", "core-dump", "timeout", "start-limit-hit", "resources", "oom-kill", "watchdog", "exec-condition", "protocol"} {
			if w := resultWords(UnitAgent, r); w == "" || strings.Contains(w, "ended with the result") {
				t.Errorf("%s: %q", r, w)
			}
		}
		for _, r := range []string{"", "success"} {
			if w := resultWords(UnitAgent, r); w != "" {
				t.Errorf("%q: %q", r, w)
			}
		}
	})

	t.Run("the quoted log line is cut without splitting a character", func(t *testing.T) {
		long := "a" + strings.Repeat("é", 150)
		got := lastLine("first\n" + long + "\n  \n")
		if !utf8.ValidString(got) || !strings.HasSuffix(got, "...") || len(got) > 203 || !strings.HasPrefix(long, strings.TrimSuffix(got, "...")) {
			t.Fatalf("got %q", got)
		}
		if got := lastLine("\n\n"); got != "" {
			t.Fatalf("a blank log gave %q", got)
		}
		if got := firstLine("  " + long); got != lastLine(long) {
			t.Fatalf("first and last line cut differently: %q", got)
		}
	})
}

func Test6_3_InstallSaysWhatSystemdDidWithTheUnits(t *testing.T) {

	t.Run("a reload that systemctl refuses", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		useSystemd(t, env, unitFake{fail: "systemctl daemon-reload", err: exitStatus(t, 1)})
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		want := "failed: reloading systemd after installing the units failed: systemctl daemon-reload stopped with exit status 1; the line above from systemctl says why" +
			"; undoing the changes this run had made also failed: cannot reload the restored units: systemctl daemon-reload stopped with exit status 1; the line above from systemctl says why. Restore systemd access and retry install; the install journal " + env.Layout.journalFile() + " lists each change"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		j, err := readInstallJournal(env.Layout)
		if err != nil || j.Phase != "open" || j.Undone {
			t.Fatal("reload failure did not remain retryable")
		}
		services := NewMemServices()
		env.Services = services
		if err := prepareJournal(env); err != nil || services.Reloads != 1 {
			t.Fatalf("retry did not reload the restored units: %v", err)
		}
	})

	t.Run("a unit whose program exits with an error", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		useSystemd(t, env, unitFake{fail: "systemctl start " + UnitAgent, err: exitStatus(t, 1), result: "exit-code", noActive: true,
			log: "fvpn-agent: cannot read /etc/vpn-node/agent.json: TEST ONLY reason\n"})
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		got := refusalText(t, err, ExitFailed)
		want := "failed: starting " + UnitAgent + " failed: systemctl start " + UnitAgent + " stopped with exit status 1; systemd says the unit's program exited with an error" +
			`; the last line ` + UnitAgent + ` logged was "fvpn-agent: cannot read /etc/vpn-node/agent.json: TEST ONLY reason"` +
			// The command stand-in gives no is-active result. The watchdog
			// must stay up until rollback can confirm the agent stopped.
			"; journalctl -u " + UnitAgent + " says why; the release stays installed, but stopping the services this run had started also failed: kept " +
			UnitWatchdog + " running because " + UnitAgent + " could not be confirmed stopped; run install again to retry the unfinished rollback"
		if got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		// The end-to-end failure classifier keys on these words.
		if !strings.Contains(got, "starting "+UnitAgent+" failed") {
			t.Fatalf("the refusal lost the start step: %q", got)
		}
	})
}

func Test6_2_ReenrollAndFirstBootSayWhichServicesDidNotStart(t *testing.T) {
	failed := " failed: systemctl start " + UnitAgent + " stopped with exit status 1; systemd says the unit's program exited with an error"

	t.Run("reenroll", func(t *testing.T) {
		env, token := installed(t)
		useSystemd(t, env, unitFake{fail: "systemctl start " + UnitAgent, err: exitStatus(t, 1), result: "exit-code"})
		_, err := Reenroll(context.Background(), env, token)
		want := "failed: starting " + UnitAgent + failed + "; the node enrolled with its new identity, but " +
			UnitNetbird + ", " + UnitNetbirdUp + " and " + UnitTimer + " were not started; journalctl -u " + UnitAgent + " says why " + UnitAgent + " did not start. " + wantReenrollmentRecovery
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	prepared := func(t *testing.T) *Env {
		env, _ := installed(t)
		if _, err := ImagePrepare(context.Background(), env, true); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(env.Layout.MachineID, []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		writeToken(t, env.Layout.firstbootToken())
		return env
	}

	t.Run("first boot cannot enable a unit", func(t *testing.T) {
		env := prepared(t)
		useSystemd(t, env, unitFake{fail: "systemctl enable " + UnitAgent, err: exitStatus(t, 1)})
		_, err := FirstBoot(context.Background(), env)
		want := "failed: enabling " + UnitAgent + " failed: systemctl enable " + UnitAgent + " stopped with exit status 1; the line above from systemctl says why; the node enrolled, but first boot stopped before starting its services"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("first boot cannot start the last unit", func(t *testing.T) {
		env := prepared(t)
		useSystemd(t, env, unitFake{fail: "systemctl start " + UnitTimer, err: exitStatus(t, 1), result: "exit-code"})
		_, err := FirstBoot(context.Background(), env)
		want := "failed: starting " + UnitTimer + " failed: systemctl start " + UnitTimer + " stopped with exit status 1; systemd says the unit's program exited with an error; the node enrolled; journalctl -u " + UnitTimer + " says why " + UnitTimer + " did not start"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("image prepare cannot enable first boot", func(t *testing.T) {
		env, _ := installed(t)
		useSystemd(t, env, unitFake{fail: "systemctl enable " + UnitFirstboot, err: exitStatus(t, 1)})
		_, err := ImagePrepare(context.Background(), env, true)
		want := "failed: enabling " + UnitFirstboot + " failed: systemctl enable " + UnitFirstboot + " stopped with exit status 1; the line above from systemctl says why; image-prepare removed the node's identity, but a clone of this disk does not enroll at its first boot until " + UnitFirstboot + " is enabled"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
}
