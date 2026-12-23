package installer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func Test6_3_InstallNamesTheFileStepItCouldNotFinish(t *testing.T) {
	const id = "019a0000-0000-7000-8000-0000000000c1"

	fresh := func(t *testing.T) (*Env, InstallRequest) {
		t.Helper()
		dir := t.TempDir()
		env := baseEnv(t, dir)
		return env, mustReq(t, dir, mustRelease(t, dir, id, "1"))
	}
	rerun := func(t *testing.T) (*Env, InstallRequest) {
		t.Helper()
		env, req := fresh(t)
		if _, err := Install(context.Background(), env, req); err != nil {
			t.Fatal(err)
		}
		return env, req
	}
	writeJournal := func(t *testing.T, env *Env, body string) string {
		t.Helper()
		path := env.Layout.journalFile()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("an install journal that cannot be read", func(t *testing.T) {
		env, req := fresh(t)
		journal := env.Layout.journalFile()
		blockWithDir(t, journal)
		_, err := Install(context.Background(), env, req)
		want := "failed: cannot read the install journal " + journal + ": it is a directory. Restore the original regular file and retry the same command"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("an earlier run whose changes cannot be undone", func(t *testing.T) {
		env, req := fresh(t)
		journal := writeJournal(t, env, `{"phase":"open","commit":0,"records":[{"action":"write","path":"/nonexistent-TEST-ONLY/file","prev":"absent"}]}`)
		_, err := Install(context.Background(), env, req)
		want := "failed: an earlier run stopped part way, and undoing its changes failed: rollback refused to remove or restore /nonexistent-TEST-ONLY/file: it is outside the installer layout; the install journal " + journal + " lists each change"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("an earlier run's journal that cannot be moved aside", func(t *testing.T) {
		env, req := fresh(t)
		journal := writeJournal(t, env, `{"phase":"open","commit":0,"records":[]}`)
		dest := filepath.Join(env.Layout.InstallDir, "journal-"+installerTestNow().UTC().Format("20060102T150405.000000000Z")+".json")
		blockWithDir(t, dest)
		_, err := Install(context.Background(), env, req)
		want := "failed: cannot move the install journal " + journal + " to " + dest + ": something else is already at that path; the changes of the earlier run that stopped part way were undone first"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("a rerun cannot put the updater's copy of the archive in place", func(t *testing.T) {
		env, req := rerun(t)
		kept, err := filepath.Glob(filepath.Join(env.Layout.StagingDir, "*.tar.zst"))
		if err != nil || len(kept) != 1 {
			t.Fatalf("kept archives %v %v", kept, err)
		}
		blockWithDir(t, kept[0])
		_, err = Install(context.Background(), env, req)
		want := "failed: cannot move the copy of the release archive into place at " + kept[0] + ": something else is already at that path"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("a rerun cannot write the release manifest", func(t *testing.T) {
		env, req := rerun(t)
		manifest := env.Layout.releaseManifest(id)
		blockWithDir(t, manifest)
		_, err := Install(context.Background(), env, req)
		want := "failed: cannot write the release manifest " + manifest + ": something else is already at that path"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("the prompted token cannot be kept, and the refusal never shows it", func(t *testing.T) {
		dir := t.TempDir()
		blockWithFile(t, filepath.Join(dir, "tmp"))
		folder := filepath.Join(dir, "tmp", "enroll")
		const token = "TEST-ONLY-prompted-token-value"
		_, err := writeTokenTemp(folder, token)
		got := refusalText(t, err, ExitFailed)
		want := "failed: cannot keep the enrollment token typed at the prompt in a private file in " + folder + ": a file is where a directory should be"
		if got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if strings.Contains(got, token) {
			t.Fatal("the refusal carries the token")
		}
	})

	t.Run("the enrollment address cannot be recorded", func(t *testing.T) {
		dir := t.TempDir()
		l := DefaultLayout().WithRoot(dir)
		if err := os.MkdirAll(filepath.Dir(l.EtcDir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "missing-TEST-ONLY"), l.EtcDir); err != nil {
			t.Fatal(err)
		}
		err := recordEnrollURL(l, "https://enroll.example.invalid")
		want := "failed: cannot create the directory " + l.EtcDir + ": something else is already at that path"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
}

func Test6_2_ReenrollSaysTheAgentEnrolledWhenItCannotRecordTheAddress(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	req.ControlURL = testAgentOrigin
	if _, err := Install(context.Background(), env, req); err != nil {
		t.Fatal(err)
	}
	etc := env.Layout.EtcDir
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		out, err := next(ctx, name, args...)
		if strings.HasSuffix(name, "fvpn-agent") && len(args) > 0 && args[0] == "enroll" && err == nil {
			// After the agent enrolled, leave a link to nowhere where the
			// settings directory was, so recording the address fails.
			if mvErr := os.Rename(etc, etc+".TEST-ONLY"); mvErr != nil {
				t.Fatal(mvErr)
			}
			if lnErr := os.Symlink(filepath.Join(dir, "missing-TEST-ONLY"), etc); lnErr != nil {
				t.Fatal(lnErr)
			}
		}
		return out, err
	}
	token := filepath.Join(dir, "token-re")
	writeToken(t, token)
	_, err := ReenrollAt(context.Background(), env, token, testPublicOrigin)
	want := "failed: cannot create the directory " + etc + ": something else is already at that path; the agent has enrolled with its new identity, but the updater settings do not name it yet, so the node's services were not started. " + wantReenrollmentRecovery
	if got := refusalText(t, err, ExitFailed); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	for _, unit := range startOrder {
		if state, _ := env.services().Active(context.Background(), unit); state == "active" {
			t.Fatalf("%s was started after the address could not be recorded", unit)
		}
	}
}
