package installer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPKG01_CheckSaysWhyTheUpdaterJournalCouldNotBeRead keeps the
// updater_journal reason to the step that failed: the journal is missing
// after the updater took its baseline, fvpn-updater status failed or did
// not print JSON, or the journal records no current release.
func TestPKG01_CheckSaysWhyTheUpdaterJournalCouldNotBeRead(t *testing.T) {
	journalReason := func(t *testing.T, env *Env) string {
		t.Helper()
		rep, err := Check(context.Background(), env)
		if err == nil || AsError(err).Exit != ExitDrifted {
			t.Fatalf("check %v %v", err, rep.Drifts)
		}
		for _, line := range strings.Split(rep.Text(), "\n") {
			if strings.HasPrefix(line, "  updater_journal: ") {
				return strings.TrimPrefix(line, "  updater_journal: ")
			}
		}
		t.Fatalf("no updater_journal reason in:\n%s", rep.Text())
		return ""
	}
	setup := func(t *testing.T, seeded bool, status func() ([]byte, error)) *Env {
		t.Helper()
		env, _ := installed(t)
		l := env.Layout
		if seeded {
			if err := os.WriteFile(l.baselineFile(), []byte(`{"status":"seeded"}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if status != nil {
			if err := os.WriteFile(filepath.Join(l.UpdateJournal, "journal.db"), []byte("TEST ONLY journal"), 0o600); err != nil {
				t.Fatal(err)
			}
			next := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if filepath.Base(name) == "fvpn-updater" && len(args) > 0 && args[0] == "status" {
					return status()
				}
				return next(ctx, name, args...)
			}
		}
		return env
	}
	lead := "Check could not read which release the updater serves: "

	t.Run("the journal is missing after the baseline was taken", func(t *testing.T) {
		env := setup(t, true, nil)
		journal := filepath.Join(env.Layout.UpdateJournal, "journal.db")
		if got, want := journalReason(t, env), lead+"the update journal "+journal+" is missing."; got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("fvpn-updater status failed", func(t *testing.T) {
		env := setup(t, false, func() ([]byte, error) { return nil, exitStatus(t, 2) })
		journal := filepath.Join(env.Layout.UpdateJournal, "journal.db")
		want := lead + "fvpn-updater status stopped with exit status 2; run " + env.Layout.updaterBin() + " status --journal " + journal + " to see why."
		if got := journalReason(t, env); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("fvpn-updater status did not print JSON", func(t *testing.T) {
		env := setup(t, false, func() ([]byte, error) { return []byte("TEST ONLY not JSON"), nil })
		journal := filepath.Join(env.Layout.UpdateJournal, "journal.db")
		want := lead + "fvpn-updater status did not print its status as JSON; run " + env.Layout.updaterBin() + " status --journal " + journal + " to see why."
		if got := journalReason(t, env); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("the journal records no current release", func(t *testing.T) {
		env := setup(t, true, func() ([]byte, error) { return []byte(`{"state":"idle"}`), nil })
		journal := filepath.Join(env.Layout.UpdateJournal, "journal.db")
		want := lead + "the update journal " + journal + " records no current release, although the last install or reenroll handed the updater its release."
		if got := journalReason(t, env); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("the JSON form keeps the drift code alone", func(t *testing.T) {
		env := setup(t, false, func() ([]byte, error) { return nil, errors.New("TEST ONLY status refusal") })
		rep, _ := Check(context.Background(), env)
		raw, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "TEST ONLY") || !strings.Contains(string(raw), `"updater_journal"`) {
			t.Fatalf("check JSON %s", raw)
		}
	})
}
