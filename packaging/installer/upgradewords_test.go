package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/google/uuid"
)

// startFails is the service manager with one unit that does not start.
type startFails struct {
	*MemServices
	unit string
	err  error
}

func (s startFails) Start(ctx context.Context, unit string) error {
	if unit == s.unit {
		return s.err
	}
	return s.MemServices.Start(ctx, unit)
}

func Test13_4_UpgradeSaysWhyItStopped(t *testing.T) {
	const curID = "019a0000-0000-7000-8000-0000000000d1"
	const newID = "019a0000-0000-7000-8000-0000000000d2"
	installed := func(t *testing.T) (*Env, string) {
		t.Helper()
		dir := t.TempDir()
		env := baseEnv(t, dir)
		if _, err := Install(t.Context(), env, mustReq(t, dir, mustRelease(t, dir, curID, "10"))); err != nil {
			t.Fatal(err)
		}
		return env, dir
	}
	refusal := func(t *testing.T, err error, code, want string) {
		t.Helper()
		got := AsError(err)
		if got == nil || got.Exit != ExitFailed || got.Code != code || got.Msg != want {
			t.Fatalf("refusal:\n got %+v\nwant %s: %s", got, code, want)
		}
	}
	stopped := func(why string) string {
		return "cannot tell which release this node runs: " + why + "; upgrade stopped before staging anything"
	}
	upgrade := func(t *testing.T, env *Env, dir, id, seq string) (*Result, error) {
		t.Helper()
		fx := mustRelease(t, dir, id, seq)
		return Upgrade(t.Context(), env, fx.Manifest, fx.Artifact, fx.Trust)
	}

	t.Run("lower sequence", func(t *testing.T) {
		env, dir := installed(t)
		_, err := upgrade(t, env, dir, newID, "9")
		refusal(t, err, "DOWNGRADE", "release "+newID+" has sequence 9, lower than sequence 10 of the installed release "+curID+"; the installer never moves a node back to an older release")
	})
	t.Run("same sequence, other release", func(t *testing.T) {
		env, dir := installed(t)
		_, err := upgrade(t, env, dir, newID, "10")
		refusal(t, err, "DOWNGRADE", "release "+newID+" has sequence 10, the same as the installed release "+curID+"; only a release with a higher sequence can replace it")
	})
	t.Run("install of a lower sequence", func(t *testing.T) {
		env, dir := installed(t)
		_, err := Install(t.Context(), env, mustReq(t, dir, mustRelease(t, dir, newID, "9")))
		refusal(t, err, "DOWNGRADE", "release "+newID+" has sequence 9, lower than sequence 10 of the installed release "+curID+"; the installer never moves a node back to an older release")
	})
	t.Run("same release, other manifest", func(t *testing.T) {
		env, _ := installed(t)
		cur, _ := readInstalled(env.Layout)
		other, err := buildReleaseFixtureAt(filepath.Join(t.TempDir(), "other"), unitDir(t), curID, "10", map[string][]byte{
			"fvpn-agent": []byte("#!/bin/sh\n# TEST ONLY other build\nexit 0\n"), "fvpn-updater": []byte("#!/bin/sh\nexit 0\n"),
			"fvpn-watchdog": []byte("#!/bin/sh\nexit 0\n"), "fvpn-node-install": []byte("#!/bin/sh\nexit 0\n"),
		}, installerTestNow())
		if err != nil {
			t.Fatal(err)
		}
		_, err = Upgrade(t.Context(), env, other.Manifest, other.Artifact, other.Trust)
		refusal(t, err, "IMMUTABLE", "release "+curID+" is already installed from the manifest with SHA-256 "+cur.ManifestSHA256+", and this manifest has SHA-256 "+other.SHA+"; a release keeps the one signed manifest it was installed from, so use that manifest or a newer release")
	})

	for _, tc := range []struct {
		name  string
		spoil func(t *testing.T, l Layout)
		why   func(l Layout) string
	}{
		{"no install record", func(t *testing.T, l Layout) { mustRemove(t, l.installedFile()) },
			func(l Layout) string { return "cannot read " + l.installedFile() + ": there is no such file" }},
		{"install record not JSON", func(t *testing.T, l Layout) { mustWrite(t, l.installedFile(), "TEST ONLY not json") },
			func(l Layout) string { return l.installedFile() + " is not valid JSON" }},
		{"install record without a release", func(t *testing.T, l Layout) { mustWrite(t, l.installedFile(), `{"release_sequence":"10"}`) },
			func(l Layout) string { return l.installedFile() + " names no release" }},
		{"install record with a broken sequence", func(t *testing.T, l Layout) {
			cur, _ := readInstalled(l)
			cur.ReleaseSequence = "ten"
			raw, _ := json.Marshal(cur)
			mustWrite(t, l.installedFile(), string(raw))
		}, func(l Layout) string {
			return l.installedFile() + " records release sequence ten, which is not a whole number"
		}},
		{"install record with a broken release ID", func(t *testing.T, l Layout) {
			cur, _ := readInstalled(l)
			cur.ReleaseID = "ten!"
			raw, _ := json.Marshal(cur)
			mustWrite(t, l.installedFile(), string(raw))
			// The link must still name the record's release to reach the ID check.
			if err := os.MkdirAll(l.releaseDir(cur.ReleaseID), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := fsutil.SwitchSymlink(l.CurrentLink, "releases/"+cur.ReleaseID); err != nil {
				t.Fatal(err)
			}
		}, func(l Layout) string { return l.installedFile() + ` names release "ten!", which is not a release ID` }},
		{"no current link", func(t *testing.T, l Layout) { mustRemove(t, l.CurrentLink) },
			func(l Layout) string {
				return "cannot follow the current release link " + l.CurrentLink + ": there is no such file"
			}},
		{"current link moved and no journal", func(t *testing.T, l Layout) {
			if err := os.MkdirAll(l.releaseDir(newID), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := fsutil.SwitchSymlink(l.CurrentLink, "releases/"+newID); err != nil {
				t.Fatal(err)
			}
		}, func(l Layout) string {
			return "the update journal " + filepath.Join(l.UpdateJournal, "journal.db") + " is missing"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, dir := installed(t)
			tc.spoil(t, env.Layout)
			before := stagingTrees(t, env.Layout)
			res, err := upgrade(t, env, dir, "019a0000-0000-7000-8000-0000000000d3", "11")
			refusal(t, err, "installed_state", stopped(tc.why(env.Layout)))
			if res != nil || stagingTrees(t, env.Layout) != before {
				t.Fatal("a refusal staged something")
			}
		})
	}

	t.Run("no updater settings", func(t *testing.T) {
		env, dir := installed(t)
		mustRemove(t, env.Layout.updaterConfig())
		res, err := upgrade(t, env, dir, newID, "11")
		refusal(t, err, "updater_failed", "release "+newID+" is staged, but the updater settings "+env.Layout.updaterConfig()+" cannot be used: there is no such file, so the updater was not started; the updater applies the staged release on its next run once those settings are back")
		if res == nil || res.Status != statusStaged || res.Message != "staged; the updater was not started because its settings "+env.Layout.updaterConfig()+" cannot be used" {
			t.Fatalf("result: %+v", res)
		}
	})
	t.Run("updater run fails", func(t *testing.T) {
		env, dir := installed(t)
		env.Services = startFails{MemServices: NewMemServices(), unit: UnitUpdater, err: errors.New("TEST ONLY unit refusal")}
		res, err := upgrade(t, env, dir, newID, "11")
		refusal(t, err, "updater_failed", "release "+newID+" is staged, but starting fvpn-updater.service failed: TEST ONLY unit refusal; fvpn-updater status says what the updater did with the release")
		if res == nil || res.Status != statusStaged || res.Message != "staged; the updater run did not succeed; fvpn-updater status says what it did with the release" {
			t.Fatalf("result: %+v", res)
		}
	})
	t.Run("staging directory is a file", func(t *testing.T) {
		env, dir := installed(t)
		if err := os.RemoveAll(env.Layout.StagingDir); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, env.Layout.StagingDir, "TEST ONLY")
		_, err := upgrade(t, env, dir, newID, "11")
		refusal(t, err, "failed", "release "+newID+" was not staged: cannot create the staging directory "+env.Layout.StagingDir+": a file is where a directory should be")
	})
}

func Test13_4_UpgradeWordsNameTheCause(t *testing.T) {
	l := DefaultLayout().WithRoot("/srv/node")
	journal := "/srv/node/var/lib/vpn-node/update-journal/journal.db"
	see := "; run " + l.updaterBin() + " status --journal " + journal + " to see why"
	var syntax error = &json.SyntaxError{}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"status exits", exitStatus(t, 3), "fvpn-updater status stopped with exit status 3" + see},
		{"status not run", &exec.Error{Name: l.updaterBin(), Err: exec.ErrNotFound}, "cannot run " + l.updaterBin() + ": it could not be started"},
		{"status binary missing", &fs.PathError{Op: "fork/exec", Path: l.updaterBin(), Err: syscall.ENOENT}, "cannot run " + l.updaterBin() + ": there is no such file"},
		{"journal missing", &fs.PathError{Op: "lstat", Path: journal, Err: syscall.ENOENT}, "the update journal " + journal + " is missing"},
		{"journal unreadable", &fs.PathError{Op: "lstat", Path: journal, Err: syscall.EACCES}, "cannot read the update journal " + journal + ": permission denied"},
		{"status not JSON", fmt.Errorf("decode: %w", syntax), "fvpn-updater status did not print its status as JSON" + see},
		{"status release not an ID", errStatusRelease, "fvpn-updater status names a current release that is not a release ID" + see},
		{"other", errors.New("TEST ONLY"), "fvpn-updater status could not read the update journal" + see},
	} {
		if got := updaterStatusWords(l, journal, tc.err); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
	for err, want := range map[error]string{
		syscall.EACCES:          "permission denied",
		syscall.ENOSPC:          "the disk is full",
		syscall.EROFS:           "the file system is read-only",
		syscall.ENOTDIR:         "a file is where a directory should be",
		syscall.EISDIR:          "it is a directory",
		syscall.ENOENT:          "a directory in its path is missing",
		syscall.EEXIST:          "something else is already at that path",
		errors.New("TEST ONLY"): "it could not be written",
	} {
		if got := writeWords(&fs.PathError{Op: "mkdir", Path: "/srv/x", Err: err}); got != want {
			t.Errorf("writeWords(%v) = %q, want %q", err, got, want)
		}
	}
	if got := downgradeWords("weird id\n", "1\x00", uuid.Nil.String(), "0"); !strings.Contains(got, `"1\x00"`) || !strings.Contains(got, `"weird id\n"`) {
		t.Errorf("host values are not quoted: %s", got)
	}
}

// stagingTrees hashes the staging and releases directories.
func stagingTrees(t *testing.T, l Layout) string {
	t.Helper()
	var sums []string
	for _, path := range []string{l.StagingDir, l.ReleasesDir} {
		sum, err := fsutil.TreeHash(path)
		if err != nil {
			t.Fatal(err)
		}
		sums = append(sums, sum)
	}
	return strings.Join(sums, " ")
}

func mustRemove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
