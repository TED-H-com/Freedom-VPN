package installer

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPKG01_CheckNamesTheUnitFilesThatDiffer keeps the units reason to
// the files check found: missing, changed or unreadable in the systemd
// directory, or a release copy it could not read.
func TestPKG01_CheckNamesTheUnitFilesThatDiffer(t *testing.T) {
	const id = "019a0000-0000-7000-8000-0000000000c1"
	remove := func(t *testing.T, path string) {
		t.Helper()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	change := func(t *testing.T, path string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString("# TEST ONLY local change\n"); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		breakIt func(t *testing.T, l Layout)
		want    func(l Layout) string
	}{
		{"one file is missing", func(t *testing.T, l Layout) {
			remove(t, filepath.Join(l.SystemdDir, UnitAgent))
		}, func(Layout) string { return UnitAgent + " is missing" }},
		{"two files are missing", func(t *testing.T, l Layout) {
			remove(t, filepath.Join(l.SystemdDir, UnitWatchdog))
			remove(t, filepath.Join(l.SystemdDir, UnitTimer))
		}, func(Layout) string { return UnitWatchdog + " and " + UnitTimer + " are missing" }},
		{"a file was changed", func(t *testing.T, l Layout) {
			change(t, filepath.Join(l.SystemdDir, UnitUpdater))
		}, func(Layout) string { return UnitUpdater + " was changed" }},
		{"missing and changed", func(t *testing.T, l Layout) {
			remove(t, filepath.Join(l.SystemdDir, UnitNetbird))
			change(t, filepath.Join(l.SystemdDir, UnitAgent))
			change(t, filepath.Join(l.SystemdDir, UnitRecover))
		}, func(Layout) string {
			return UnitNetbird + " is missing; " + UnitAgent + " and " + UnitRecover + " were changed"
		}},
		{"a file cannot be read", func(t *testing.T, l Layout) {
			path := filepath.Join(l.SystemdDir, UnitNetbirdUp)
			remove(t, path)
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
		}, func(Layout) string { return UnitNetbirdUp + " could not be read: it is a directory" }},
		{"the release copy is missing", func(t *testing.T, l Layout) {
			remove(t, filepath.Join(l.unitSourceDir(id), UnitFirstboot))
		}, func(Layout) string {
			return "the release's copy of " + UnitFirstboot + " could not be read: there is no such file"
		}},
		{"the release unit folder is missing", func(t *testing.T, l Layout) {
			if err := os.RemoveAll(l.unitSourceDir(id)); err != nil {
				t.Fatal(err)
			}
		}, func(l Layout) string { return "the release's unit folder " + l.unitSourceDir(id) + " is missing" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			l := env.Layout
			tc.breakIt(t, l)
			want := "The unit files in " + l.SystemdDir + " differ from the ones release " + id + " ships: " + tc.want(l) + "." + hostRerun
			if got := checkReason(t, env, "units"); got != want {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
		})
	}
}
