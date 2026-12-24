package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// stuckServices is a MemServices whose stop of one unit can fail and leave
// the unit in a state the test picks.
type stuckServices struct {
	*MemServices
	unit     string
	stopErr  error
	state    string
	queryErr error
}

func (s *stuckServices) Stop(ctx context.Context, unit string) error {
	if unit != s.unit {
		return s.MemServices.Stop(ctx, unit)
	}
	s.SetActive(unit, s.state)
	return s.stopErr
}

func (s *stuckServices) Active(ctx context.Context, unit string) (string, error) {
	if unit == s.unit && s.queryErr != nil {
		return s.state, s.queryErr
	}
	return s.MemServices.Active(ctx, unit)
}

func Test6_3_RemoveStopsAtAUnitThatIsStillRunning(t *testing.T) {
	notReached := "fvpn-netbird.service, fvpn-watchdog.service, fvpn-updater-recover.service, fvpn-baseline.service and fvpn-node-firstboot.service"
	for _, tc := range []struct {
		name    string
		stopErr error
		state   string
		purge   bool
		want    string
	}{
		{"stop refused and the unit is still active", errors.New("TEST ONLY stop refusal"), "active", true,
			"failed: fvpn-agent.service is still active after remove asked systemd to stop it; the stop failed: TEST ONLY stop refusal; remove stopped there: it did not stop or remove " + notReached + ", did not undo the network namespace, dummy links or IPv4 forwarding the installer set up, and did not purge identity, the usage store or the update journal; run fvpn-node-install remove --purge again once that is fixed"},
		{"stop returned but the unit is still stopping", nil, "deactivating", false,
			"failed: fvpn-agent.service is still deactivating after remove asked systemd to stop it; remove stopped there: it did not stop or remove " + notReached + ", and did not undo the network namespace, dummy links or IPv4 forwarding the installer set up; run fvpn-node-install remove again once that is fixed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			mem := env.Services.(*MemServices)
			env.Services = &stuckServices{MemServices: mem, unit: UnitAgent, stopErr: tc.stopErr, state: tc.state}
			_, err := Remove(context.Background(), env, tc.purge)
			if got := refusalText(t, err, ExitFailed); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
			l := env.Layout
			if _, err := os.Stat(filepath.Join(l.SystemdDir, UnitTimer)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the timer's unit file before the stuck unit was kept: %v", err)
			}
			for _, unit := range []string{UnitAgent, UnitNetbird, UnitFirstboot} {
				if _, err := os.Stat(filepath.Join(l.SystemdDir, unit)); err != nil {
					t.Fatalf("%s unit file was deleted after remove stopped: %v", unit, err)
				}
			}
			if !identityPresent(l) {
				t.Fatal("remove went on to delete identity under a running agent")
			}
		})
	}

	t.Run("a unit that is not running after a refused stop does not stop remove", func(t *testing.T) {
		env, _ := installed(t)
		mem := env.Services.(*MemServices)
		env.Services = &stuckServices{MemServices: mem, unit: UnitRecover, stopErr: errors.New("TEST ONLY unit not loaded"), state: "inactive"}
		res, err := Remove(context.Background(), env, false)
		if err != nil || res.Status != statusRemoved {
			t.Fatalf("remove: %+v %v", res, err)
		}
	})

	t.Run("a unit file that cannot be deleted", func(t *testing.T) {
		env, _ := installed(t)
		file := filepath.Join(env.Layout.SystemdDir, UnitWatchdog)
		blockWithDir(t, file)
		_, err := Remove(context.Background(), env, false)
		want := "failed: cannot delete the unit file " + file + ": it is a directory that is not empty; remove stopped there: it did not stop or remove fvpn-updater-recover.service, fvpn-baseline.service and fvpn-node-firstboot.service, and did not undo the network namespace, dummy links or IPv4 forwarding the installer set up; run fvpn-node-install remove again once that is fixed"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("running states", func(t *testing.T) {
		for state, want := range map[string]bool{
			"active": true, "activating": true, "deactivating": true, "reloading": true, "refreshing": true,
			"inactive": false, "failed": false, "maintenance": true, "unknown": true, "": true, "unrecognized": true,
		} {
			if got := unitRunning(state); got != want {
				t.Errorf("unitRunning(%q) = %t, want %t", state, got, want)
			}
		}
	})
}
