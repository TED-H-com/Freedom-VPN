package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
	for _, unit := range stopOrder {
		_ = env.services().Stop(ctx, unit)
		_ = env.services().Disable(ctx, unit)
		_ = os.Remove(filepath.Join(l.SystemdDir, unit))
	}
	_ = env.services().DaemonReload(ctx)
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
	return &Result{Status: statusRemoved, Message: msg}, nil
}

// removeStopped adds to a network-object refusal what remove did not do,
// so the operator knows a second run is needed. The refusal's code and exit
// status stay.
func removeStopped(err error, purge bool) error {
	e := AsError(err)
	left := "undo the network namespace, dummy links or IPv4 forwarding the installer set up"
	command := "fvpn-node-install remove"
	if purge {
		left += ", or purge identity, the usage store and the update journal"
		command += " --purge"
	}
	return errf(e.Exit, e.Code, "%s; remove stopped there and did not %s, so run %s again once that is fixed", e.Msg, left, command)
}
