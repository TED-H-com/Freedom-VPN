package installer

import (
	"context"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
)

// A marker survives journal rotation and token consumption. Keep separate
// markers so first boot only resumes work it initiated on a prepared image.
func activationPending(path string) (bool, error) {
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, readRefusal(err, "cannot check pending activation at %s", path)
	}
	if !st.Mode().IsRegular() {
		return false, errf(ExitFailed, "failed", "the activation marker %s is not a regular file", path)
	}
	return true, nil
}

func markFirstBootPending(path string) error {
	if err := fsutil.WriteFileAtomic(path, nil, 0o600); err != nil {
		return stepRefusal(err, "cannot record pending first boot at %s", path)
	}
	return nil
}

func baselineActive(ctx context.Context, services ServiceManager) bool {
	state, err := services.Active(ctx, UnitBaseline)
	return err == nil && state == "active"
}

func baselineEnabled(ctx context.Context, services ServiceManager) bool {
	enabled, err := services.Enabled(ctx, UnitBaseline)
	return err == nil && enabled
}

// A skipped oneshot can return a successful start without ever becoming
// active. Confirm it immediately, before any dependent start is submitted.
func startUnit(ctx context.Context, services ServiceManager, unit string) error {
	if err := services.Start(ctx, unit); err != nil {
		return err
	}
	if unit == UnitBaseline && !baselineActive(ctx, services) {
		return errf(ExitFailed, "failed", "cannot confirm that %s completed successfully", unit)
	}
	return nil
}

func checkActivation(ctx context.Context, services ServiceManager) error {
	for _, unit := range expectActive {
		state, err := services.Active(ctx, unit)
		if err != nil || state != "active" {
			return errf(ExitFailed, "failed", "cannot confirm that %s is active after startup", unit)
		}
	}
	return nil
}

func clearActivation(path string) error {
	if err := os.Remove(path); err != nil {
		return stepRefusal(err, "cannot remove the activation marker %s", path)
	}
	if err := fsutil.SyncDir(filepath.Dir(path)); err != nil {
		return stepRefusal(err, "cannot save the removal of the activation marker %s", path)
	}
	return nil
}
