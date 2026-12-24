package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func Test6_3_ImagePrepareStopsAtAUnitThatIsStillRunning(t *testing.T) {
	notReady := "; " + imageNotReady
	for _, tc := range []struct {
		name    string
		unit    string
		stopErr error
		state   string
		want    string
	}{
		{"stop refused and the agent is still active", UnitAgent, errors.New("TEST ONLY stop refusal"), "active",
			"failed: fvpn-agent.service is still active after image-prepare asked systemd to stop it; the stop failed: TEST ONLY stop refusal; image-prepare stopped there: it did not stop fvpn-netbird.service, fvpn-watchdog.service, fvpn-updater-recover.service, fvpn-baseline.service and fvpn-node-firstboot.service, and did not delete any generated file or empty the machine ID" + notReady},
		{"the last unit is still stopping", UnitFirstboot, nil, "deactivating",
			"failed: fvpn-node-firstboot.service is still deactivating after image-prepare asked systemd to stop it; image-prepare stopped there: it did not delete any generated file or empty the machine ID" + notReady},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			mem := env.Services.(*MemServices)
			env.Services = &stuckServices{MemServices: mem, unit: tc.unit, stopErr: tc.stopErr, state: tc.state}
			_, err := ImagePrepare(context.Background(), env, true)
			if got := refusalText(t, err, ExitFailed); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
			if !identityPresent(env.Layout) {
				t.Fatal("image-prepare deleted the identity under a running unit")
			}
		})
	}

	t.Run("a unit that is not running after a refused stop does not stop image-prepare", func(t *testing.T) {
		env, _ := installed(t)
		mem := env.Services.(*MemServices)
		env.Services = &stuckServices{MemServices: mem, unit: UnitRecover, stopErr: errors.New("TEST ONLY unit not loaded"), state: "inactive"}
		res, err := ImagePrepare(context.Background(), env, true)
		if err != nil || res.Status != statusPrepared {
			t.Fatalf("image-prepare: %+v %v", res, err)
		}
	})
}

func Test6_3_ImagePrepareStopsWhenAMemberUnitStaysEnabled(t *testing.T) {
	env, _ := installed(t)
	useSystemd(t, env, unitFake{fail: "systemctl disable " + UnitAgent, err: exitStatus(t, 1)})
	_, err := ImagePrepare(context.Background(), env, true)
	want := "failed: disabling " + UnitAgent + " failed: systemctl disable " + UnitAgent + " stopped with exit status 1; the line above from systemctl says why; a clone of this disk would start " + UnitAgent + " at its first boot before it enrolls; " + imageNotReady
	if got := refusalText(t, err, ExitFailed); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func Test6_3_RemoveStopsWhenAUnitCannotBeDisabled(t *testing.T) {
	t.Run("the unit file is still there", func(t *testing.T) {
		env, _ := installed(t)
		useSystemd(t, env, unitFake{fail: "systemctl disable " + UnitAgent, err: exitStatus(t, 1)})
		_, err := Remove(context.Background(), env, false)
		file := filepath.Join(env.Layout.SystemdDir, UnitAgent)
		want := "failed: disabling " + UnitAgent + " failed: systemctl disable " + UnitAgent + " stopped with exit status 1; the line above from systemctl says why; remove kept its unit file " + file + " so a second run can disable it; remove stopped there: it did not stop or remove fvpn-netbird.service, fvpn-watchdog.service, fvpn-updater-recover.service, fvpn-baseline.service and fvpn-node-firstboot.service, and did not undo the network namespace, dummy links or IPv4 forwarding the installer set up; run fvpn-node-install remove again once that is fixed"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("the unit file of the unit that stayed enabled was deleted: %v", err)
		}
		if _, err := os.Stat(filepath.Join(env.Layout.SystemdDir, UnitTimer)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the timer's unit file before that unit was kept: %v", err)
		}
	})

	t.Run("an earlier run already deleted the unit file", func(t *testing.T) {
		env, _ := installed(t)
		if err := os.Remove(filepath.Join(env.Layout.SystemdDir, UnitAgent)); err != nil {
			t.Fatal(err)
		}
		useSystemd(t, env, unitFake{fail: "systemctl disable " + UnitAgent, err: exitStatus(t, 1)})
		res, err := Remove(context.Background(), env, false)
		if err != nil || res.Status != statusRemoved {
			t.Fatalf("remove: %+v %v", res, err)
		}
	})
}

func Test6_3_RemoveSaysWhenSystemdCouldNotReloadItsUnits(t *testing.T) {
	reload := "; systemd could not reload its unit list: systemctl daemon-reload stopped with exit status 1; the line above from systemctl says why; systemctl may still list the removed units until systemctl daemon-reload succeeds"
	for _, tc := range []struct {
		name  string
		purge bool
		want  string
	}{
		{"remove", false, "removed: units and owned network objects; identity, usage store and update journal kept" + reload},
		{"purge", true, "purge: removed identity, usage store and update journal" + reload},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			useSystemd(t, env, unitFake{fail: "systemctl daemon-reload", err: exitStatus(t, 1)})
			res, err := Remove(context.Background(), env, tc.purge)
			if err != nil || res.Status != statusRemoved {
				t.Fatalf("remove: %+v %v", res, err)
			}
			if res.Message != tc.want {
				t.Fatalf("got  %q\nwant %q", res.Message, tc.want)
			}
		})
	}
}

func Test6_2_ReenrollStopsAtAUnitThatIsStillRunning(t *testing.T) {
	env, token := installed(t)
	key := hashFile(t, filepath.Join(env.Layout.IdentityDir, "key.pem"))
	mem := env.Services.(*MemServices)
	env.Services = &stuckServices{MemServices: mem, unit: UnitAgent, stopErr: errors.New("TEST ONLY stop refusal"), state: "active"}
	_, err := Reenroll(context.Background(), env, token)
	want := "failed: fvpn-agent.service is still active after reenroll asked systemd to stop it; the stop failed: TEST ONLY stop refusal; reenroll stopped there: it did not stop fvpn-netbird.service, fvpn-watchdog.service, fvpn-updater-recover.service, fvpn-baseline.service and fvpn-node-firstboot.service, and did not move the identity, so the node keeps its old identity; fvpn-updater.timer, fvpn-updater.service and fvpn-node-netbird-up.service stay stopped until reenroll succeeds or they are started again"
	if got := refusalText(t, err, ExitFailed); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if hashFile(t, filepath.Join(env.Layout.IdentityDir, "key.pem")) != key {
		t.Fatal("reenroll moved the identity under a running agent")
	}
	if entries, err := os.ReadDir(env.Layout.RetiredDir); err == nil && len(entries) > 0 {
		t.Fatalf("reenroll made a retired identity folder: %v", entries)
	}
	if _, err := os.Stat(token); err != nil {
		t.Fatal("the token file was not kept")
	}

	t.Run("the first unit is still running", func(t *testing.T) {
		env, token := installed(t)
		mem := env.Services.(*MemServices)
		env.Services = &stuckServices{MemServices: mem, unit: UnitTimer, state: "deactivating"}
		_, err := Reenroll(context.Background(), env, token)
		want := "failed: fvpn-updater.timer is still deactivating after reenroll asked systemd to stop it; reenroll stopped there: it did not stop fvpn-updater.service, fvpn-node-netbird-up.service, fvpn-agent.service, fvpn-netbird.service, fvpn-watchdog.service, fvpn-updater-recover.service, fvpn-baseline.service and fvpn-node-firstboot.service, and did not move the identity, so the node keeps its old identity"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("a refused stop of a unit that is no longer running goes on", func(t *testing.T) {
		env, token := installed(t)
		mem := env.Services.(*MemServices)
		env.Services = &stuckServices{MemServices: mem, unit: UnitRecover, stopErr: errors.New("TEST ONLY unit not loaded"), state: "inactive"}
		if _, err := Reenroll(context.Background(), env, token); err != nil {
			t.Fatal(err)
		}
	})
}
