package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
)

// Remove stops and disables the product units and deletes only the nft
// marker table, netns and interfaces this installer created (§6.3). The
// agent's inet fvpn is preserved even on purge (D-116). Identity, the
// usage store and the update journal stay unless purge is set.
func Remove(ctx context.Context, env *Env, purge bool) (*Result, error) {
	if env == nil {
		env = &Env{}
	}
	l := env.layout()
	if _, err := os.Lstat(l.VarDir); errors.Is(err, os.ErrNotExist) && purgeTailOnly(l) {
		return &Result{Status: statusRemoved, Message: "nothing is installed"}, nil
	}
	if err := requireSystemd(env); err != nil {
		return nil, err
	}
	operation, lk, err := lockInstaller(ctx, l)
	if err != nil {
		return nil, err
	}
	defer operation.Release()
	defer lk.Release()
	if err := checkBootOwner(ctx, env); err != nil {
		return nil, err
	}
	if err := requireFinishedPreview(l); err != nil {
		return nil, err
	}
	if !purge {
		if err := requireNoReenrollment(l); err != nil {
			return nil, err
		}
	}
	// A previous lock acquisition can leave update.lock and its parent
	// without any installation. Do not issue service or network commands.
	if _, err := os.Lstat(l.InstallDir); errors.Is(err, os.ErrNotExist) && purgeTailOnly(l) {
		return &Result{Status: statusRemoved, Message: "nothing is installed"}, nil
	}
	journal, err := readInstallJournal(l)
	if err != nil {
		return nil, err
	}
	if journal.Phase == "open" {
		return nil, errf(ExitFailed, "failed", "the install journal %s is still open. Rerun the interrupted install to reconcile its changes before retrying remove", l.journalFile())
	}
	// Older purges removed owned.json and journal.json in unspecified
	// order. Only finish local cleanup if all preceding steps are evident.
	if purge && journal.Phase == "committed" && purgeTailOnly(l) {
		_ = lk.Release()
		return finishPurge(l, "")
	}
	if _, err := loadOwned(l); err != nil {
		return nil, err
	}
	// A unit that is still running after its stop keeps using the network
	// objects, identity and state that come after it, so remove stops there.
	for i, unit := range stopOrder {
		if unit == UnitBaseline {
			if err := checkBootOwner(ctx, env); err != nil {
				return nil, err
			}
			if _, err := os.Lstat(l.baselineUnit()); os.IsNotExist(err) {
				continue
			}
		}
		state, stopErr, queryErr := stopAndCheck(ctx, env.services(), unit)
		if queryErr != nil {
			return nil, errf(ExitFailed, "failed", "cannot confirm that %s stopped: %s; %s", unit, unitWords(queryErr), removeLeft(stopOrder[i+1:], purge))
		}
		if unitRunning(state) {
			return nil, unitStillRunning(unit, state, stopErr, stopOrder[i+1:], purge)
		}
		file := filepath.Join(l.SystemdDir, unit)
		if err := disableUnit(ctx, env, unit); err != nil {
			if _, statErr := os.Lstat(file); errors.Is(statErr, os.ErrNotExist) {
				return nil, errf(ExitFailed, "failed", "disabling %s failed: %s; %s", unit, unitWords(err), removeLeft(stopOrder[i+1:], purge))
			}
			return nil, errf(ExitFailed, "failed", "disabling %s failed: %s; remove kept its unit file %s so a second run can disable it; %s", unit, unitWords(err), file, removeLeft(stopOrder[i+1:], purge))
		}
		if unit == UnitBaseline {
			if err := checkBootOwner(ctx, env); err != nil {
				return nil, err
			}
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
	if err := removeBootFiles(l); err != nil {
		return nil, err
	}
	if err := removeOwnedNetwork(ctx, env); err != nil {
		return nil, removeStopped(err, purge)
	}
	if !purge {
		marker := filepath.Join(l.VarDir, "firstboot.pending")
		if pending, err := activationPending(marker); err != nil {
			return nil, err
		} else if pending {
			enrolled, err := enrollmentCommitted(ctx, l)
			if err != nil {
				return nil, err
			}
			if enrolled {
				if err := clearActivation(marker); err != nil {
					return nil, err
				}
			}
		}
	}
	msg := "removed: units and owned network objects; identity, usage store and update journal kept"
	if purge {
		_ = lk.Release()
		for _, p := range purgePaths(l) {
			if err := os.RemoveAll(p); err != nil && !os.IsNotExist(err) {
				return nil, errf(ExitFailed, "failed", "purge could not delete %s: %s; purge stopped at this path and left the ones after it, so run fvpn-node-install remove --purge again once that is fixed", p, removeWords(err))
			}
		}
		return finishPurge(l, reloaded)
	}
	return &Result{Status: statusRemoved, Message: msg + reloaded}, nil
}

// A deleted unit file alone says nothing about a unit still loaded by
// systemd. Ignore a failed disable only if systemd confirms absence too.
func disableUnit(ctx context.Context, env *Env, unit string) error {
	if unit == UnitBaseline {
		if err := checkBootOwner(ctx, env); err != nil {
			return err
		}
	}
	services := env.services()
	err := services.Disable(ctx, unit)
	if err == nil {
		return nil
	}
	if _, serr := os.Lstat(filepath.Join(env.layout().SystemdDir, unit)); errors.Is(serr, os.ErrNotExist) {
		if _, ok := services.(systemdManager); ok {
			out, queryErr := env.output(ctx, "systemctl", "show", "--property=LoadState", "--value", unit)
			if queryErr == nil && strings.TrimSpace(string(out)) == "not-found" {
				return nil
			}
		}
		return errf(ExitFailed, "failed", "%s; the unit file is missing but its absence from systemd could not be confirmed", unitWords(err))
	}
	return err
}

// After a stop, a cancelled oneshot can be failed instead of inactive.
// Every other state leaves the stop unconfirmed.
func unitRunning(state string) bool {
	return state != "inactive" && state != "failed"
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
	if e.Code == "NFT_MARKER" {
		return errf(e.Exit, e.Code, "%s; %s", e.Msg, removeLeft(nil, purge))
	}
	// Earlier steps may already have retired some of the claims.
	command := "fvpn-node-install remove"
	left := "remove stopped before it finished undoing the network changes"
	if purge {
		command += " --purge"
		left += " and did not purge identity, the usage store or the update journal"
	}
	return errf(e.Exit, e.Code, "%s; %s; run %s again once that is fixed", e.Msg, left, command)
}

func purgePaths(l Layout) []string {
	// Keep the binding until its identity and state are gone. Remove it
	// before retiring the install directory so a retry cannot overlook it.
	return []string{l.IdentityDir, l.RetiredDir, l.StateDir, l.UpdateJournal, l.StagingDir, l.OptDir, l.EtcDir, reenrollmentPath(l)}
}

func purgeTailOnly(l Layout) bool {
	paths := append(purgePaths(l), l.ownedFile())
	for _, unit := range requiredUnits {
		paths = append(paths, filepath.Join(l.SystemdDir, unit))
	}
	for _, p := range paths {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	return true
}

func finishPurge(l Layout, reloaded string) (*Result, error) {
	// Retire the journal durably before deleting the cleared ownership
	// record. A retry can then distinguish this from lost live claims.
	if err := os.Remove(l.journalFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, stepRefusal(err, "cannot retire the install journal. Restore access and rerun remove --purge")
	}
	if err := fsutil.SyncDir(l.InstallDir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, stepRefusal(err, "cannot save journal removal. Restore access and rerun remove --purge")
	}
	for _, p := range []string{l.InstallDir, l.LockPath, l.VarDir} {
		if err := os.RemoveAll(p); err != nil {
			return nil, stepRefusal(err, "cannot finish deleting %s. Restore access and rerun remove --purge", p)
		}
	}
	return &Result{Status: statusRemoved, Message: "purge: removed identity, usage store and update journal" + reloaded}, nil
}
