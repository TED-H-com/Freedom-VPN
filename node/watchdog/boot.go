package watchdog

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/node/internal/agentstore"
	"github.com/TED-H-com/Freedom-VPN/node/internal/nodelock"
	"github.com/google/uuid"
)

// BootBaseline runs before updater recovery takes the node lock. Unlike a
// periodic pass it cannot skip contention, or accept a table by name alone.
func (w *Watch) BootBaseline(ctx context.Context, ex enforce.Executor) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	lock, err := nodelock.TryAcquire(w.Config.LockPath)
	if err != nil {
		return &StepError{Step: StepLock, Err: err}
	}
	defer lock.Release()
	return w.confirmEnforcement(ctx, ex, true, enforce.VerifyServing)
}

// VerifyEnforcement is the read-only NetBird start check. The updater can
// hold the lock until the tunnel passes its health check. Never wait for it
// here, and never change the live rules or renew a timeout on daemon restart.
func (w *Watch) VerifyEnforcement(ctx context.Context, ex enforce.Executor) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return w.confirmEnforcement(ctx, ex, false, enforce.VerifyServing)
}

type servingVerifier func(context.Context, enforce.Executor, enforce.Model, map[uuid.UUID]uint16) (enforce.ServingEvidence, error)

func (w *Watch) confirmEnforcement(ctx context.Context, ex enforce.Executor, install bool, verify servingVerifier) error {
	dp, err := w.Config.datapath()
	if err != nil {
		return &StepError{Step: StepDatapath, Err: err}
	}
	if w.BootID == uuid.Nil || ex == nil {
		return errors.New("watchdog: missing boot id or executor")
	}
	raw, err := ex.Output(ctx, "nft", "-j", "list", "ruleset")
	if err == nil && enforce.VerifyBaseline(raw, enforce.Model{Datapath: dp}) == nil {
		return ctx.Err()
	}

	// Re-read after the kernel read, under the writer lock when installing.
	// A fresh serving or pending-adoption receipt protects retained rules
	// against replacement. Only confirmed serving permits a daemon start.
	reason, beat, _ := w.heartbeatDecision()
	if reason == "" && (beat.Serving || beat.Reason == AdoptionPending) {
		if !beat.Serving || beat.Generation == 0 {
			return errors.New("watchdog: serving rules await verification")
		}
		retained, err := w.retainedRules(ctx, dp, beat)
		if err != nil {
			return err
		}
		if _, err := verify(ctx, ex, retained.Model, retained.Assignments); err != nil {
			return err
		}
		reason, current, _ := w.heartbeatDecision()
		if reason != "" || !current.Serving || current.Generation != beat.Generation {
			return errors.New("watchdog: serving heartbeat changed during verification")
		}
		return ctx.Err()
	}
	if !install {
		return errors.New("watchdog: no verified baseline or serving rules")
	}
	// ApplyBaseline includes the post-commit listing and VerifyBaseline.
	if err := enforce.ApplyBaseline(ctx, ex, dp); err != nil {
		return &StepError{Step: StepBaseline, Err: err}
	}
	return ctx.Err()
}

// Match the agent's retained_applied record. It supplies the installed model
// for live nft, timeout and tc verification, never a grant of authorization.
type retainedRules struct {
	Model       enforce.Model        `json:"model"`
	Assignments map[uuid.UUID]uint16 `json:"assignments"`
}

func (w *Watch) retainedRules(ctx context.Context, dp enforce.Datapath, beat Beat) (retainedRules, error) {
	path := agentstore.DefaultPath
	if w.Config.StateDir != "" {
		path = filepath.Join(w.Config.StateDir, "agent.db")
	}
	store, err := agentstore.OpenReadOnly(path)
	if err != nil {
		return retainedRules{}, err
	}
	defer store.Close()
	var retained retainedRules
	raw, ok, err := store.Meta(ctx, "retained_applied")
	if err != nil || !ok || json.Unmarshal([]byte(raw), &retained) != nil ||
		retained.Model.Generation != beat.Generation || retained.Model.Datapath != dp ||
		retained.Model.NowMono <= 0 || retained.Model.NowMono > beat.Mono || retained.Assignments == nil {
		return retainedRules{}, errors.New("watchdog: no matching installed model")
	}
	return retained, nil
}
