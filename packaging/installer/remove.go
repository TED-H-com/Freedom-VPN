package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Remove stops and disables the product units and deletes only the nft
// marker table, netns and interfaces this installer created (§6.3). The
// agent's inet fvpn is preserved even on purge (D-116). Identity, the
// usage store and the update journal stay unless purge is set.
func Remove(ctx context.Context, env *Env, purge bool) (*Result, error) {
	if env == nil {
		env = &Env{}
	}
	if err := requireSystemd(env); err != nil {
		return nil, err
	}
	l := env.layout()
	lk, err := tryLock(ctx, l)
	if err != nil {
		if errors.Is(err, errBusy) {
			return nil, lockRefusal(l, err)
		}
		lk = nil
	}
	if lk != nil {
		defer lk.Release()
	}
	// A unit that is still running after its stop keeps using the network
	// objects, identity and state that come after it, so remove stops there.
	for i, unit := range stopOrder {
		stopErr := env.services().Stop(ctx, unit)
		if state, err := env.services().Active(ctx, unit); err == nil && unitRunning(state) {
			return nil, unitStillRunning(unit, state, stopErr, stopOrder[i+1:], purge)
		}
		file := filepath.Join(l.SystemdDir, unit)
		if err := disableUnit(ctx, env, unit); err != nil {
			return nil, errf(ExitFailed, "failed", "disabling %s failed: %s; remove kept its unit file %s so a second run can disable it; %s", unit, unitWords(err), file, removeLeft(stopOrder[i+1:], purge))
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, errf(ExitFailed, "failed", "cannot delete the unit file %s: %s; %s", file, removeWords(err), removeLeft(stopOrder[i+1:], purge))
		}
	}
	// The units are stopped and their files deleted, so a reload that fails
	// leaves only systemd's list of units out of date; remove goes on and
	// says so.
	reloaded := ""
	if err := env.services().DaemonReload(ctx); err != nil {
		reloaded = "; systemd could not reload its unit list: " + unitWords(err) + "; systemctl may still list the removed units until systemctl daemon-reload succeeds"
	}
	if err := removeOwnedNetwork(ctx, env); err != nil {
		return nil, removeStopped(err, purge)
	}
	msg := "removed: units and owned network objects; identity, usage store and update journal kept"
	if purge {
		// Read owned before the install directory goes away.
		if lk != nil {
			_ = lk.Release()
			lk = nil
		}
		for _, p := range []string{
			l.IdentityDir, l.RetiredDir, l.StateDir, l.UpdateJournal,
			l.StagingDir, l.InstallDir, l.OptDir, l.EtcDir, l.LockPath,
		} {
			if err := os.RemoveAll(p); err != nil && !os.IsNotExist(err) {
				return nil, errf(ExitFailed, "failed", "purge could not delete %s: %s; purge stopped at this path and left the ones after it, so run fvpn-node-install remove --purge again once that is fixed", p, removeWords(err))
			}
		}
		_ = os.RemoveAll(l.VarDir)
		msg = "purge: removed identity, usage store and update journal"
	}
	return &Result{Status: statusRemoved, Message: msg + reloaded}, nil
}

// disableUnit disables a stopped unit. A unit whose file is already gone,
// because an earlier run deleted it or the unit was never installed, has
// nothing left to disable, so its error is not a refusal.
func disableUnit(ctx context.Context, env *Env, unit string) error {
	err := env.services().Disable(ctx, unit)
	if err == nil {
		return nil
	}
	if _, serr := os.Lstat(filepath.Join(env.layout().SystemdDir, unit)); errors.Is(serr, os.ErrNotExist) {
		return nil
	}
	return err
}

// unitRunning reports whether systemctl is-active names a state in which
// the unit's program may still be running.
func unitRunning(state string) bool {
	switch state {
	case "active", "activating", "deactivating", "reloading", "refreshing":
		return true
	}
	return false
}

// unitStillRunning says which unit did not stop and what remove left.
func unitStillRunning(unit, state string, stopErr error, after []string, purge bool) error {
	why := ""
	if stopErr != nil {
		why = "the stop failed: " + unitWords(stopErr) + "; "
	}
	return errf(ExitFailed, "failed", "%s is still %s after remove asked systemd to stop it; %s%s", unit, state, why, removeLeft(after, purge))
}

// removeLeft says what remove did not do after it stopped, and how to
// finish. after lists the units it did not reach.
func removeLeft(after []string, purge bool) string {
	parts := []string{}
	if len(after) > 0 {
		parts = append(parts, "did not stop or remove "+andList(after))
	}
	parts = append(parts, "did not undo the network namespace, dummy links or IPv4 forwarding the installer set up")
	command := "fvpn-node-install remove"
	if purge {
		parts = append(parts, "did not purge identity, the usage store or the update journal")
		command += " --purge"
	}
	text := parts[len(parts)-1]
	if len(parts) > 1 {
		text = strings.Join(parts[:len(parts)-1], ", ") + ", and " + text
	}
	return "remove stopped there: it " + text + "; run " + command + " again once that is fixed"
}

// removeStopped adds to a network-object refusal what remove did not do,
// so the operator knows a second run is needed. The refusal's code and exit
// status stay.
func removeStopped(err error, purge bool) error {
	e := AsError(err)
	return errf(e.Exit, e.Code, "%s; %s", e.Msg, removeLeft(nil, purge))
}
