package installer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkReason runs check and returns the words under one drift.
func checkReason(t *testing.T, env *Env, drift string) string {
	t.Helper()
	rep, err := Check(context.Background(), env)
	if err == nil || AsError(err).Exit != ExitDrifted {
		t.Fatalf("check %v %v", err, rep.Drifts)
	}
	for _, line := range strings.Split(rep.Text(), "\n") {
		if strings.HasPrefix(line, "  "+drift+": ") {
			return strings.TrimPrefix(line, "  "+drift+": ")
		}
	}
	t.Fatalf("no %s reason in:\n%s", drift, rep.Text())
	return ""
}

// TestPKG01_CheckSaysWhyItCouldNotUseTheInstallRecord keeps the
// not_installed reason to what check found: no record, one it could not
// read, one that is not JSON, or one that names no release.
func TestPKG01_CheckSaysWhyItCouldNotUseTheInstallRecord(t *testing.T) {
	t.Run("no install has finished", func(t *testing.T) {
		env := baseEnv(t, t.TempDir())
		want := "No install has finished on this machine: " + env.Layout.installedFile() + " is missing. Run install."
		if got := checkReason(t, env, "not_installed"); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
	for _, tc := range []struct {
		name  string
		write func(t *testing.T, path string)
		want  string
	}{
		{"the record is a directory", func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}, "Check cannot read the install record %s: it is a directory, so it cannot tell which release install recorded."},
		{"the record is not JSON", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("TEST ONLY not JSON"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "The install record %s is not JSON, so check cannot tell which release install recorded."},
		{"the record names no release", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte(`{"release_sequence":"1"}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "The install record %s names no release, so check cannot tell which release install recorded."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			path := env.Layout.installedFile()
			tc.write(t, path)
			if got, want := checkReason(t, env, "not_installed"), strings.Replace(tc.want, "%s", path, 1); got != want {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
		})
	}
}

// TestPKG01_CheckSaysWhereTheCurrentLinkLeads names what the current
// release link does instead of leading to the release check expects.
func TestPKG01_CheckSaysWhereTheCurrentLinkLeads(t *testing.T) {
	id := "019a0000-0000-7000-8000-0000000000c1"
	for _, tc := range []struct {
		name string
		set  func(t *testing.T, l Layout) string
	}{
		{"the link is missing", func(t *testing.T, l Layout) string {
			if err := os.Remove(l.CurrentLink); err != nil {
				t.Fatal(err)
			}
			return l.CurrentLink + " is missing; it should lead to release " + id + "."
		}},
		{"the link leads to a missing directory", func(t *testing.T, l Layout) string {
			relink(t, l.CurrentLink, "releases/TEST-ONLY-gone")
			return l.CurrentLink + " leads to releases/TEST-ONLY-gone, which is missing; it should lead to release " + id + "."
		}},
		{"the link leads to another directory", func(t *testing.T, l Layout) string {
			other := filepath.Join(l.ReleasesDir, "TEST-ONLY-other")
			if err := os.Mkdir(other, 0o755); err != nil {
				t.Fatal(err)
			}
			relink(t, l.CurrentLink, "releases/TEST-ONLY-other")
			return l.CurrentLink + " leads to " + other + ", not to release " + id + ". A check while an update runs can see this for a moment, so check again once the update has finished;"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			l := env.Layout
			want := tc.set(t, l) + " `" + l.updaterBin() + " status -journal " + filepath.Join(l.UpdateJournal, "journal.db") + "` says which release the updater switched to."
			if got := checkReason(t, env, "current"); got != want {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
		})
	}
}

func relink(t *testing.T, link, dest string) {
	t.Helper()
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest, link); err != nil {
		t.Fatal(err)
	}
}

// TestPKG01_CheckSaysWhyItCouldNotReadTheUpgradeHandOff names why the
// pending upgrade record could not be used.
func TestPKG01_CheckSaysWhyItCouldNotReadTheUpgradeHandOff(t *testing.T) {
	t.Run("not JSON", func(t *testing.T) {
		env, _ := installed(t)
		path := env.Layout.pendingUpgrade()
		if err := os.WriteFile(path, []byte("TEST ONLY not JSON"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, want := checkReason(t, env, "pending_release"), "The upgrade hand-off "+path+" is not JSON."; got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("a directory", func(t *testing.T) {
		env, _ := installed(t)
		path := env.Layout.pendingUpgrade()
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if got, want := checkReason(t, env, "pending_release"), "The upgrade hand-off "+path+" could not be read: it is a directory."; got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
}
