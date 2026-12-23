package installer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/nodelock"
)

var errBusy = nodelock.ErrBusy

// The shared lock uses the kernel boot id first. A configured boot_id is
// only a fallback; an absent updater config is normal during initial install.
func tryLock(ctx context.Context, l Layout) (*nodelock.Lock, error) {
	var cfg struct {
		BootID string `json:"boot_id"`
	}
	if raw, err := os.ReadFile(l.updaterConfig()); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	return nodelock.AcquireWithBootID(ctx, l.LockPath, 1, 0, cfg.BootID)
}

// The updater needs the shared lock when services start. Retain a separate
// installer lock across that handoff, including activation and rollback.
// The runtime directory survives service stops and is outside the purge set.
func lockInstaller(ctx context.Context, l Layout) (operation, shared *nodelock.Lock, err error) {
	path := filepath.Join(l.RunDir, "installer.lock")
	if err := os.MkdirAll(l.RunDir, 0o755); err != nil {
		return nil, nil, stepRefusal(err, "cannot create %s, restore access to the runtime directory and retry", l.RunDir)
	}
	opLayout := l
	opLayout.LockPath = path
	operation, err = tryLock(ctx, opLayout)
	if errors.Is(err, errBusy) {
		return nil, nil, errf(ExitBusy, "busy", "another installer operation holds %s. Retry when it has finished", path)
	}
	if err != nil {
		return nil, nil, stepRefusal(err, "cannot take the installer lock %s, check the runtime directory and retry", path)
	}
	shared, err = tryLock(ctx, l)
	if err != nil {
		_ = operation.Release()
		return nil, nil, lockRefusal(l, err)
	}
	return operation, shared, nil
}

// Oneshots take the update lock themselves. Keep the outer operation lock
// throughout rollback. A caller continuing with install or upgrade must
// reacquire the update lock and reread release evidence after any restart.
func recoverJournal(ctx context.Context, env *Env, lk **nodelock.Lock) error {
	released := false
	err := prepareJournalForRestart(ctx, env, func() error {
		released = true
		return (*lk).Release()
	})
	if err != nil || !released {
		return err
	}
	*lk, err = tryLock(ctx, env.layout())
	if err != nil {
		return lockRefusal(env.layout(), err)
	}
	return nil
}
