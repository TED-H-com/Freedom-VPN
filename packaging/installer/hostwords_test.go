package installer

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// nftFake answers the nft calls of the marker steps: list prints ruleset,
// and fail names the one command (its arguments joined) that exits 1.
type nftFake struct {
	ruleset string
	fail    string
	calls   []string
}

func (f *nftFake) command(_ context.Context, _ string, args ...string) ([]byte, error) {
	line := strings.Join(args, " ")
	f.calls = append(f.calls, line)
	if line == f.fail || (f.fail != "" && strings.HasPrefix(line, f.fail+" ")) {
		return nil, exec.Command("sh", "-c", "exit 1").Run()
	}
	if line == "-j list ruleset" {
		return []byte(f.ruleset), nil
	}
	return nil, nil
}

func markerWithout(extra string) string {
	return strings.TrimSuffix(markerFixture, "]}") + "," + extra + "]}"
}

func Test6_3_MarkerRefusalSaysWhatIsInTheWay(t *testing.T) {
	l := DefaultLayout()
	keep := func(table string) string {
		return "; the installer changes no nft objects it did not create, and nft list table inet " + table + " shows what is there"
	}
	notJSON := "nft -j list ruleset printed something that is not an nftables ruleset in JSON" + keep("fvpn_install")
	for _, tc := range []struct {
		name, raw, want string
	}{
		{"invalid JSON", "not json", notJSON},
		{"missing listing", `{}`, notJSON},
		{"an object that is not JSON", `{"nftables":[{"chain":"owner"}]}`, notJSON},
		{"foreign owner", strings.Replace(markerFixture, ownerComment, "operator-owned", 1),
			"chain owner in table inet fvpn_install does not carry the installer's comment managed-by=fvpn-node-install, so the installer did not create it" + keep("fvpn_install")},
		{"base chain", strings.Replace(markerFixture, `"handle":1`, `"handle":1,"type":"filter","hook":"forward","prio":0`, 1),
			"chain owner in table inet fvpn_install has hook, prio and type set, and the installer's marker chain sets none of these" + keep("fvpn_install")},
		{"nonempty", markerWithout(`{"rule":{"family":"inet","table":"fvpn_install","chain":"owner","expr":[{"accept":null}]}}`),
			"chain owner in table inet fvpn_install holds a rule, and the installer's marker chain is empty" + keep("fvpn_install")},
		{"extra set", markerWithout(`{"set":{"family":"inet","table":"fvpn_install","name":"other"}}`),
			"table inet fvpn_install, the installer's marker, holds a set that the installer did not create" + keep("fvpn_install")},
		{"extra chain", markerWithout(`{"chain":{"family":"inet","table":"fvpn_install","name":"other","handle":3}}`),
			"table inet fvpn_install, the installer's marker, holds a chain named other that the installer did not create" + keep("fvpn_install")},
		{"empty unowned table", `{"nftables":[{"table":{"family":"inet","name":"fvpn_install"}}]}`,
			"table inet fvpn_install has no chain owner, so the installer did not create it" + keep("fvpn_install")},
		{"owner chain twice", markerWithout(`{"chain":{"family":"inet","table":"fvpn_install","name":"owner","handle":4,"comment":"managed-by=fvpn-node-install"}}`),
			"nft -j list ruleset lists chain owner in table inet fvpn_install more than once" + keep("fvpn_install")},
		{"owner chain without its table", `{"nftables":[{"chain":{"family":"inet","table":"fvpn_install","name":"owner","handle":1,"comment":"managed-by=fvpn-node-install"}}]}`,
			"nft -j list ruleset lists chain owner in table inet fvpn_install but not the table itself" + keep("fvpn_install")},
		{"legacy hook", `{"nftables":[` + strings.Replace(legacyFixture, `"handle":2`, `"handle":2,"hook":"input"`, 1) + `]}`,
			"chain owner in table inet fvpn has hook set, and the installer's marker chain sets none of these" + keep("fvpn")},
		{"legacy rule", `{"nftables":[` + legacyFixture + `,{"rule":{"family":"inet","table":"fvpn","chain":"owner"}}]}`,
			"chain owner in table inet fvpn holds a rule, and the installer's marker chain is empty" + keep("fvpn")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseMarker([]byte(tc.raw), l)
			e := AsError(err)
			if e == nil || e.Exit != ExitFailed || e.Code != "NFT_MARKER" {
				t.Fatalf("got %v", err)
			}
			if e.Msg != tc.want {
				t.Fatalf("got  %q\nwant %q", e.Msg, tc.want)
			}
		})
	}
	if _, err := parseMarker([]byte(`{"nftables":[`+strings.TrimPrefix(strings.TrimSuffix(markerFixture, "]}"), `{"nftables":[`)+`]}`), l); err != nil {
		t.Fatalf("the installer's own marker was refused: %v", err)
	}
	for kind, want := range map[string]string{"set": "a set", "element": "an element", "": "an object with no kind", "ct helper": "a ct helper", "x\ny": `a "x\ny"`} {
		if got := nftObject(kind); got != want {
			t.Fatalf("nftObject(%q) = %q, want %q", kind, got, want)
		}
	}
}

func Test6_3_MarkerStepsSayWhatNftDid(t *testing.T) {
	ctx := context.Background()
	shown := "; the line above from nft says why"
	run := func(t *testing.T, f *nftFake, step func(*Env) error) string {
		t.Helper()
		env := baseEnv(t, t.TempDir())
		env.Command = f.command
		err := step(env)
		if err == nil {
			t.Fatalf("the step succeeded; calls %q", f.calls)
		}
		return err.Error()
	}
	reconcile := func(env *Env) error { return reconcileMarker(ctx, env) }
	remove := func(env *Env) error { return removeMarker(ctx, env) }
	empty := `{"nftables":[]}`
	both := markerWithout(legacyFixture)
	for _, tc := range []struct {
		name string
		f    *nftFake
		step func(*Env) error
		want string
	}{
		{"the ruleset cannot be read", &nftFake{ruleset: empty, fail: "-j list ruleset"}, reconcile,
			"NFT_MARKER: cannot read the nftables ruleset: nft -j list ruleset stopped with exit status 1, so the installer cannot tell whether its marker table inet fvpn_install is there"},
		{"the marker cannot be created", &nftFake{ruleset: empty, fail: "create table inet fvpn_install"}, reconcile,
			"failed: cannot create the installer's marker table inet fvpn_install: nft create table inet fvpn_install stopped with exit status 1" + shown},
		{"the created marker is not listed", &nftFake{ruleset: empty}, reconcile,
			"NFT_MARKER: nft create table inet fvpn_install finished, but nft -j list ruleset does not list the table"},
		{"the older marker cannot be removed", &nftFake{ruleset: both, fail: "delete chain inet fvpn owner"}, reconcile,
			"failed: cannot remove the empty chain owner an older installer left in table inet fvpn: nft delete chain inet fvpn owner stopped with exit status 1" + shown},
		{"the removed older marker is still listed", &nftFake{ruleset: both}, reconcile,
			"NFT_MARKER: nft delete chain inet fvpn owner finished, but nft -j list ruleset still lists the chain"},
		{"the marker cannot be deleted", &nftFake{ruleset: markerFixture, fail: "delete table inet fvpn_install"}, remove,
			"failed: cannot delete the installer's marker table inet fvpn_install: nft delete table inet fvpn_install stopped with exit status 1" + shown},
		{"the deleted marker is still listed", &nftFake{ruleset: markerFixture}, remove,
			"NFT_MARKER: nft delete table inet fvpn_install finished, but nft -j list ruleset still lists the table"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := run(t, tc.f, tc.step); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}

	t.Run("check names the marker problem", func(t *testing.T) {
		env := baseEnv(t, t.TempDir())
		base := env.Command
		env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if filepath.Base(name) == "nft" {
				return []byte("not json"), nil
			}
			return base(ctx, name, args...)
		}
		rep, _ := Check(ctx, env)
		var reason string
		for _, r := range driftReasons(rep, env.layout()) {
			if strings.HasPrefix(r, "installer_marker: ") {
				reason = r
			}
		}
		want := "installer_marker: The installer could not confirm its ownership marker: nft -j list ruleset printed something that is not an nftables ruleset in JSON; the installer changes no nft objects it did not create, and nft list table inet fvpn_install shows what is there."
		if reason != want {
			t.Fatalf("got  %q\nwant %q", reason, want)
		}
	})
}

func Test6_3_InstallSaysWhyForwardingCouldNotBeTurnedOn(t *testing.T) {
	undone := "; install undid the changes this run had made"
	install := func(t *testing.T, env *Env, dir string) error {
		t.Helper()
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		return err
	}

	t.Run("a file where the sysctl directory should be", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.layout()
		if err := os.MkdirAll(filepath.Dir(l.SysctlDir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(l.SysctlDir, []byte("not a directory\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		want := "failed: cannot create the directory " + l.SysctlDir + " for the setting that keeps IPv4 forwarding on: a file is where a directory should be" + undone
		if got := refusalText(t, install(t, env, dir), ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("no forwarding control", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.layout()
		if err := os.Remove(l.ProcIPForward); err != nil {
			t.Fatal(err)
		}
		want := "UNSUPPORTED_PLATFORM: cannot read the IPv4 forwarding control " + l.ProcIPForward + ": there is no such file, and the exit needs IPv4 forwarding to carry member traffic" + undone
		if got := refusalText(t, install(t, env, dir), ExitPlatform); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if _, err := os.Lstat(l.sysctlFile()); !os.IsNotExist(err) {
			t.Fatalf("the forwarding drop-in is still there after the rollback: %v", err)
		}
	})

	t.Run("a forwarding control with another value", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.layout()
		if err := os.WriteFile(l.ProcIPForward, []byte("2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		want := "failed: the IPv4 forwarding control " + l.ProcIPForward + " holds 2, not 0 or 1, so the installer does not change it" + undone
		if got := refusalText(t, install(t, env, dir), ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if raw, err := os.ReadFile(l.ProcIPForward); err != nil || string(raw) != "2\n" {
			t.Fatalf("the forwarding control changed: %q, %v", raw, err)
		}
	})

	for v, want := range map[string]string{"": "nothing", "2": "2", "1 0": "1 0", "x\ty": `"x\ty"`, strings.Repeat("9", 50): strings.Repeat("9", 40) + "..."} {
		if got := forwardValue(v); got != want {
			t.Fatalf("forwardValue(%q) = %q, want %q", v, got, want)
		}
	}
}

// seedFake answers the updater's seed probe and seed run; everything else
// goes to base.
func seedFake(env *Env, probe, seed func() ([]byte, error)) {
	base := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if filepath.Base(name) == "fvpn-updater" && len(args) > 0 && args[0] == "seed" {
			if len(args) == 2 && args[1] == "--help" {
				return probe()
			}
			return seed()
		}
		return base(ctx, name, args...)
	}
}

func seedHelp() ([]byte, error) {
	return []byte("Usage of seed:\n  -manifest string\n  -tree string\n"), nil
}

func Test6_3_SeedBaselineSaysWhyTheUpdaterHasNoBaseline(t *testing.T) {
	kept := "; the installed release stays in place, and check --json baseline shows what the updater printed. Correct the problem and rerun install with the same release"
	exit1 := func(out string) func() ([]byte, error) {
		return func() ([]byte, error) { return []byte(out), exec.Command("sh", "-c", "exit 1").Run() }
	}

	install := func(t *testing.T, probe, seed func() ([]byte, error)) (Layout, error) {
		t.Helper()
		dir := t.TempDir()
		env := baseEnv(t, dir)
		seedFake(env, probe, seed)
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		l := env.layout()
		// A baseline refusal comes after the install finished, so the
		// release stays.
		if _, serr := os.Stat(l.installedFile()); serr != nil {
			t.Fatalf("the install record is missing: %v", serr)
		}
		if _, serr := filepath.EvalSymlinks(l.CurrentLink); serr != nil {
			t.Fatalf("the current link is missing: %v", serr)
		}
		return l, err
	}

	t.Run("the probe fails", func(t *testing.T) {
		l, err := install(t, exit1("TEST ONLY probe output\n"), seedHelp)
		want := "baseline_failed: updater seed probe failed: " + l.updaterBin() + " seed --help stopped with exit status 1, so the installer cannot tell whether this updater can record the installed release" + kept
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("the updater cannot be run", func(t *testing.T) {
		var bin string
		probe := func() ([]byte, error) {
			return nil, &fs.PathError{Op: "fork/exec", Path: bin, Err: syscall.ENOENT}
		}
		dir := t.TempDir()
		env := baseEnv(t, dir)
		bin = env.layout().updaterBin()
		seedFake(env, probe, seedHelp)
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		want := "baseline_failed: updater seed probe failed: cannot run " + bin + ": there is no such file, so the installer cannot tell whether this updater can record the installed release" + kept
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("the seed fails", func(t *testing.T) {
		l, err := install(t, seedHelp, exit1("\nfvpn-updater: seed: TEST ONLY the tree differs from the manifest\nsecond line\n"))
		want := "baseline_failed: updater seed failed: " + l.updaterBin() + " seed stopped with exit status 1, saying \"fvpn-updater: seed: TEST ONLY the tree differs from the manifest\"" + kept
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		// The e2e failure classifier keys on these words.
		if !strings.Contains(err.Error(), "updater seed failed") {
			t.Fatalf("lost the step words: %q", err)
		}
		if b := readBaseline(l); b.Status != "failed" || b.Seed == nil || b.Seed.ExitCode != 1 {
			t.Fatalf("baseline record %+v", b)
		}
	})

	t.Run("the seed prints nothing", func(t *testing.T) {
		l, err := install(t, seedHelp, exit1(""))
		want := "baseline_failed: updater seed failed: " + l.updaterBin() + " seed stopped with exit status 1" + kept
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	current := func(t *testing.T, link func(Layout, string)) (Layout, error) {
		t.Helper()
		dir := t.TempDir()
		env := baseEnv(t, dir)
		seedFake(env, seedHelp, func() ([]byte, error) { return nil, nil })
		l := env.layout()
		if err := os.MkdirAll(filepath.Dir(l.baselineFile()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(l.CurrentLink), 0o755); err != nil {
			t.Fatal(err)
		}
		link(l, dir)
		_, err := seedBaseline(context.Background(), env)
		return l, err
	}

	t.Run("no current link", func(t *testing.T) {
		l, err := current(t, func(Layout, string) {})
		want := "baseline_failed: cannot follow the current release link " + l.CurrentLink + ": there is no such file, so the updater has no release to record" + kept
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("a current link outside the releases", func(t *testing.T) {
		var tree string
		l, err := current(t, func(l Layout, dir string) {
			tree = filepath.Join(dir, "elsewhere", "019a0000-0000-7000-8000-0000000000c1")
			if err := os.MkdirAll(tree, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tree, l.CurrentLink); err != nil {
				t.Fatal(err)
			}
		})
		resolved, rerr := filepath.EvalSymlinks(tree)
		if rerr != nil {
			t.Fatal(rerr)
		}
		want := "baseline_failed: the current release link " + l.CurrentLink + " points to " + resolved + ", which is not a release directory in " + l.ReleasesDir + ", so the updater does not record it" + kept
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	if got := firstLine("\n  \n first \nsecond"); got != "first" {
		t.Fatalf("firstLine = %q", got)
	}
	if got := firstLine(strings.Repeat("a", 250)); got != strings.Repeat("a", 200)+"..." {
		t.Fatalf("firstLine cut = %q", got)
	}
}
