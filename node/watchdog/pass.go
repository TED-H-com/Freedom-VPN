package watchdog

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"time"
)

// Causes of a baseline decision. Each pass that installs the fail-closed
// baseline logs one of these as its cause.
const (
	CauseClockUnavailable       = "clock_unavailable"
	CauseHeartbeatUnreadable    = "heartbeat_unreadable"
	CauseBootChanged            = "boot_changed"
	CauseHeartbeatInFuture      = "heartbeat_in_future"
	CauseHeartbeatStale         = "heartbeat_stale"
	CauseBaselineUnverified     = "baseline_unverified"
	CausePolicyExpired          = "policy_expired"
	CauseServingWithoutDeadline = "serving_without_deadline"
	CauseBaselineUnreadable     = "baseline_unreadable"
	CauseBaselineMissing        = "baseline_missing"
)

// Causes lists every baseline decision cause, in the order they are checked.
var Causes = []string{
	CauseClockUnavailable, CauseHeartbeatUnreadable, CauseBootChanged, CauseHeartbeatInFuture,
	CauseHeartbeatStale, CauseBaselineUnverified, CausePolicyExpired, CauseServingWithoutDeadline,
	CauseBaselineUnreadable, CauseBaselineMissing,
}

// Outcome is what one pass did.
type Outcome string

// Outcomes of a pass. Check reports OutcomeHealthy or OutcomeWouldWrite.
const (
	OutcomeNotRun          Outcome = "not_run"
	OutcomeLockBusy        Outcome = "lock_busy"
	OutcomeHealthy         Outcome = "healthy"
	OutcomeCanceled        Outcome = "canceled"
	OutcomeBaselineWritten Outcome = "baseline_written"
	OutcomeBaselineFailed  Outcome = "baseline_failed"
	OutcomeWouldWrite      Outcome = "would_write"
)

// Pass is what one pass, or one Check, found. Cause is empty when the
// heartbeat and the kernel baseline are healthy. Beat and Mono are the last
// reading the pass decided on.
type Pass struct {
	Outcome Outcome
	Cause   string
	Beat    Beat
	Mono    time.Duration
}

// Steps a pass can fail at before or while it writes.
const (
	StepEnforcer = "enforcer"
	StepDatapath = "datapath"
	StepLock     = "lock"
	StepBaseline = "baseline"
)

// StepError names the step of a pass that failed. Err is kept for errors.Is
// and errors.As; its text is never logged.
type StepError struct {
	Step string
	Err  error
}

func (e *StepError) Error() string { return "watchdog: " + e.Step + ": " + e.Err.Error() }

func (e *StepError) Unwrap() error { return e.Err }

// ErrorKind names an error without its text: missing, permission_denied or
// failed.
func ErrorKind(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "missing"
	case errors.Is(err, fs.ErrPermission):
		return "permission_denied"
	default:
		return "failed"
	}
}

// notePass logs a failed pass once, by its step and the kind of its error,
// and logs once when passes succeed again. last is the previous failure's
// key; the returned key is passed to the next call. A baseline write that
// failed is also logged by the write itself.
func (w *Watch) notePass(err error, last string) string {
	log := w.Log
	if log == nil {
		log = slog.Default()
	}
	if err == nil {
		if last != "" {
			log.Info("watchdog pass recovered", "writer", "watchdog")
		}
		return ""
	}
	step := "unknown"
	var se *StepError
	if errors.As(err, &se) {
		step = se.Step
	}
	kind := ErrorKind(err)
	key := step + "/" + kind
	if key != last {
		log.Warn("watchdog pass failed", "writer", "watchdog", "step", step, "kind", kind)
	}
	return key
}

// Check reads what a pass would decide now. It takes no lock and writes
// nothing: it reads the heartbeat, the monotonic clock and, through
// BaselinePresent, whether table inet fvpn exists.
func (w *Watch) Check(ctx context.Context) (Pass, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if w.Enforce == nil {
		return Pass{Outcome: OutcomeNotRun}, &StepError{Step: StepEnforcer, Err: errors.New("watchdog: no enforcer")}
	}
	if _, err := w.Config.datapath(); err != nil {
		return Pass{Outcome: OutcomeNotRun}, &StepError{Step: StepDatapath, Err: err}
	}
	reason, beat, mono := w.baselineDecision(ctx)
	p := Pass{Outcome: OutcomeHealthy, Cause: reason, Beat: beat, Mono: mono}
	if reason != "" {
		p.Outcome = OutcomeWouldWrite
	}
	return p, nil
}
