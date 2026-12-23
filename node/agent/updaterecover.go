package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/updater"
)

// recoverRetryInterval is the minimum between child starts, including busy
// exits and interruptions. Lock-only deferrals do not spawn a process.
const recoverRetryInterval = time.Second

// Keep quick unit failures from exhausting systemd's start limit. Journal
// checks retain their own cadence even when the timer is the only fallback.
const recoverRequestInterval = time.Minute

// Only the first pass waits for the fast path. Later Steps poll the result
// without waiting, so the agent can supply the independent updater's checkpoint/attestation.
const recoverFastWait = 250 * time.Millisecond

type recoveryJob struct {
	cancel        context.CancelFunc
	done          chan struct{}
	code          int // published by closing done; only Boot/Step applies it
	requested     bool
	requestFailed bool
	interrupted   bool
}

func (e *Engine) recoverOnce(ctx context.Context) {
	if e.recovered {
		return
	}
	if e.cfg.UpdaterRecover == "" {
		e.recovered = true
		return
	}
	e.recoverBlocked = true
	if e.runCtx != nil && e.runCtx.Err() != nil {
		return // a stop request is not recovery failure evidence
	}
	e.recoverMu.Lock()
	defer e.recoverMu.Unlock()
	if e.recoverClosed {
		return
	}
	if e.recoverJob != nil {
		select {
		case <-e.recoverJob.done:
			e.finishRecovery()
		default:
		}
		return
	}
	if e.cfg.UpdaterConfig == "" {
		e.recovered = true
		return
	}
	// This precheck also supports an updater whose live-busy exit predates 3.
	if ctx.Err() != nil || e.clock.Mono() < e.recoverRetryAt || e.updateLockHeld() {
		return
	}
	parent := e.runCtx
	if parent == nil {
		parent = context.Background()
	}
	// An interrupted check supplies no evidence. Stay blocked and retry.
	childCtx, cancel := context.WithTimeout(parent, 90*time.Second)
	job := &recoveryJob{cancel: cancel, done: make(chan struct{})}
	e.recoverJob = job
	e.recoverRetryAt = e.clock.Mono() + recoverRetryInterval
	command, config := e.cfg.UpdaterRecover, e.cfg.UpdaterConfig
	mayRequest := e.clock.Mono() >= e.recoverRequestAt
	requesting := make(chan struct{})
	go func() {
		defer close(job.done)
		defer cancel()
		cmd := exec.CommandContext(childCtx, command, "recover", "-agent", "-config", config)
		// An updater may be waiting on its own helper. Cancel the child group
		// as well as the updater, and reap the direct child with Run/Wait.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			if errors.Is(err, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return err
		}
		var err error
		if e.runRecovery != nil {
			err = e.runRecovery(childCtx, cmd)
		} else {
			err = cmd.Run()
		}
		if err != nil {
			job.code = 1
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				job.code = exit.ExitCode()
			}
		}
		if job.code == 64 && childCtx.Err() == nil {
			job.code = compatibleRecovery(childCtx, config)
		}
		if job.code == updater.ExitAgentPending && mayRequest && childCtx.Err() == nil {
			close(requesting)
			job.requested = true
			job.requestFailed = updater.RequestRecovery(childCtx) != nil
		}
		job.interrupted = childCtx.Err() != nil
	}()
	timer := time.NewTimer(recoverFastWait)
	defer timer.Stop()
	select {
	case <-job.done:
		e.finishRecovery()
	case <-requesting:
		// Do not spend even the fast-path budget on the service manager.
	case <-ctx.Done():
		// The local Boot/Step budget is not the child's lifetime. A real
		// stop cancels runCtx, or Close cancels and joins explicitly.
	case <-timer.C:
	}
}

// Older parsers reject -agent with usage status 64 before doing any work.
// Use this agent's linked updater with the same configuration and lock.
// Never retry plain recover, which could act on a newly opened transaction.
func compatibleRecovery(ctx context.Context, path string) int {
	cfg, err := updater.LoadConfig(path)
	if err != nil {
		return 1
	}
	eng, err := cfg.Engine()
	if err != nil {
		return 1
	}
	defer eng.Close()
	return updater.ExitCode(eng.RecoverAgent(ctx))
}

// Called only by Boot/Step with recoverMu held. No background goroutine
// mutates engine decision fields or touches its stores.
func (e *Engine) finishRecovery() {
	job := e.recoverJob
	e.recoverJob = nil
	if job.interrupted {
		return
	} // interrupted recovery supplies no failure evidence
	if job.requested {
		e.recoverRequestAt = e.clock.Mono() + recoverRequestInterval
		if job.requestFailed && !e.recoverRequestLogged {
			e.log.Warn("cannot request independent updater; forwarding stays blocked pending retry or timer")
			e.recoverRequestLogged = true
		}
	}
	if job.code == updater.ExitBusy || job.code == updater.ExitAgentPending {
		return
	}
	e.recovered = true
	e.recoverBlocked = job.code != 0
	if job.code != 0 && job.code != 2 {
		e.log.Error("updater recover", "err", "forwarding stays blocked")
	}
}

func (e *Engine) stopRecovery() {
	e.recoverMu.Lock()
	defer e.recoverMu.Unlock()
	e.recoverClosed = true
	if job := e.recoverJob; job != nil {
		job.cancel()
		<-job.done
	}
}
