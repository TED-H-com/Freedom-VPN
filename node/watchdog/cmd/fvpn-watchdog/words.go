package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/watchdog"
)

// configWords says why the configuration file cannot be used, without the
// loader's error text unless it is the watchdog's own sentence.
func configWords(err error) string {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	var pathErr *fs.PathError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "there is no file there"
	case errors.Is(err, fs.ErrPermission):
		return "this user may not read it"
	case errors.As(err, &syntax):
		return fmt.Sprintf("it is not valid JSON (at byte %d)", syntax.Offset)
	case errors.As(err, &typ) && typ.Field == "":
		return fmt.Sprintf("it holds a JSON %s, not an object", typ.Value)
	case errors.As(err, &typ):
		return fmt.Sprintf("setting %s cannot hold the JSON %s found there", typ.Field, typ.Value)
	case errors.As(err, &pathErr):
		return "it cannot be read"
	}
	return strings.TrimPrefix(err.Error(), "watchdog: ")
}

// bootIDWords says why the boot id cannot be read.
func bootIDWords(err error) string {
	var pathErr *fs.PathError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "there is no file there"
	case errors.Is(err, fs.ErrPermission):
		return "this user may not read it"
	case errors.As(err, &pathErr):
		return "it cannot be read"
	}
	return "it does not hold a boot id"
}

// stepWords says which step stopped a pass or a check before it decided.
func stepWords(cfg watchdog.Config, err error) string {
	var se *watchdog.StepError
	if !errors.As(err, &se) {
		return "The check failed."
	}
	switch se.Step {
	case watchdog.StepDatapath:
		return "datapath.snat in the configuration is not an IP address, so the watchdog cannot build the fail-closed baseline."
	case watchdog.StepLock:
		var why string
		switch watchdog.ErrorKind(err) {
		case "missing":
			why = "a directory on its path is missing"
		case "permission_denied":
			why = "this user may not open it"
		default:
			why = "it could not be created, opened or locked"
		}
		return fmt.Sprintf("Cannot take the node lock at %s: %s. This pass read nothing and changed no rule.", cfg.LockPath, why)
	case watchdog.StepEnforcer:
		return "No way to read or write nftables was set up."
	}
	return fmt.Sprintf("The %s step failed.", se.Step)
}

// passFailureWords says what a failed once did.
func passFailureWords(cfg watchdog.Config, p watchdog.Pass, err error) string {
	if p.Outcome == watchdog.OutcomeBaselineFailed {
		return "Tried to install the fail-closed baseline because " + causeWords(cfg, p) +
			", and the write failed. Check that nft is installed and that this runs with CAP_NET_ADMIN; the watchdog service tries again on its next pass."
	}
	return stepWords(cfg, err)
}

// passWords says what a successful once did.
func passWords(cfg watchdog.Config, p watchdog.Pass) string {
	switch p.Outcome {
	case watchdog.OutcomeHealthy:
		return "The agent's heartbeat is fresh and the fail-closed baseline is in place, so the watchdog left the rules as they are."
	case watchdog.OutcomeLockBusy:
		return fmt.Sprintf("Another program holds the node lock at %s (the agent applying rules, the updater or the installer), so this pass skipped its check and changed nothing.", cfg.LockPath)
	case watchdog.OutcomeCanceled:
		return "The agent refreshed its heartbeat just before the write, so the watchdog left the rules as they are."
	case watchdog.OutcomeBaselineWritten:
		return "Installed the fail-closed baseline because " + causeWords(cfg, p) +
			". Member forwarding stays off until the agent applies serving rules again."
	}
	return fmt.Sprintf("The pass ended with an outcome it has no words for (%s).", quoted(string(p.Outcome)))
}

// causeWords says why the watchdog installs, or would install, the baseline.
func causeWords(cfg watchdog.Config, p watchdog.Pass) string {
	switch p.Cause {
	case watchdog.CauseClockUnavailable:
		return "this machine's monotonic clock could not be read"
	case watchdog.CauseHeartbeatUnreadable:
		if heartbeatMissing(cfg) {
			return fmt.Sprintf("there is no agent heartbeat at %s (the agent is not running, or has not written one since this boot)", cfg.HeartbeatPath)
		}
		return fmt.Sprintf("the agent heartbeat at %s cannot be read or is damaged", cfg.HeartbeatPath)
	case watchdog.CauseBootChanged:
		return "the agent wrote its heartbeat during an earlier boot"
	case watchdog.CauseHeartbeatInFuture:
		return "the heartbeat's clock reading is ahead of this machine's monotonic clock"
	case watchdog.CauseHeartbeatStale:
		return fmt.Sprintf("the agent last wrote its heartbeat %s ago, longer than watchdog_stale_seconds (%d)",
			span(p.Mono-p.Beat.Mono), cfg.WatchdogStaleSeconds)
	case watchdog.CauseBaselineUnverified:
		return "the agent has not confirmed that its fail-closed baseline is installed"
	case watchdog.CausePolicyExpired:
		return fmt.Sprintf("the serving policy's deadline passed %s ago", span(p.Mono-p.Beat.PolicyExpires))
	case watchdog.CauseServingWithoutDeadline:
		return "the agent reports serving members with no policy deadline"
	case watchdog.CauseBaselineUnreadable:
		return "nftables could not be read to see whether table inet fvpn is there"
	case watchdog.CauseBaselineMissing:
		return "table inet fvpn is missing from nftables"
	}
	return fmt.Sprintf("of a cause it has no words for (%s)", quoted(p.Cause))
}

// checkLines is the read-only check: what the heartbeat says and what the
// watchdog would do now.
func checkLines(cfg watchdog.Config, p watchdog.Pass) string {
	var b strings.Builder
	switch p.Cause {
	case watchdog.CauseClockUnavailable:
		b.WriteString("clock: This machine's monotonic clock could not be read.\n")
	case watchdog.CauseHeartbeatUnreadable:
		b.WriteString("heartbeat: " + capital(causeWords(cfg, p)) + ".\n")
	case watchdog.CauseBootChanged:
		fmt.Fprintf(&b, "heartbeat: The agent wrote it during an earlier boot, generation %d.\n", p.Beat.Generation)
	case watchdog.CauseHeartbeatInFuture:
		fmt.Fprintf(&b, "heartbeat: Its clock reading is %s ahead of this machine's monotonic clock.\n", span(p.Beat.Mono-p.Mono))
	default:
		fmt.Fprintf(&b, "heartbeat: The agent wrote it %s ago; the watchdog treats it as stale after %d s. It reports generation %d, %s, %s, and %s.\n",
			span(p.Mono-p.Beat.Mono), cfg.WatchdogStaleSeconds, p.Beat.Generation,
			choose(p.Beat.Serving, "serving members", "not serving members"),
			choose(p.Beat.BaselineOK, "the fail-closed baseline confirmed", "the fail-closed baseline not confirmed"),
			deadlineWords(p))
	}
	if p.Outcome == watchdog.OutcomeHealthy {
		b.WriteString("decision: The heartbeat is fresh and the fail-closed baseline is in place, so the watchdog leaves the rules as they are.\n")
	} else {
		b.WriteString("decision: The watchdog installs the fail-closed baseline on each pass while " + causeWords(cfg, p) + ".\n")
	}
	return b.String()
}

func deadlineWords(p watchdog.Pass) string {
	switch {
	case p.Beat.PolicyExpires <= 0:
		return "no policy deadline"
	case p.Beat.PolicyExpires > p.Mono:
		return "a policy deadline in " + span(p.Beat.PolicyExpires-p.Mono)
	}
	return "a policy deadline that passed " + span(p.Mono-p.Beat.PolicyExpires) + " ago"
}

func heartbeatMissing(cfg watchdog.Config) bool {
	_, err := os.Stat(cfg.HeartbeatPath)
	return errors.Is(err, fs.ErrNotExist)
}

// span writes a duration in whole seconds, minutes and hours.
func span(d time.Duration) string {
	s := int64(d.Round(time.Second) / time.Second)
	if s < 0 {
		s = 0
	}
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s < 3600 && s%60 == 0:
		return fmt.Sprintf("%d min", s/60)
	case s < 3600:
		return fmt.Sprintf("%d min %d s", s/60, s%60)
	case s%3600/60 == 0:
		return fmt.Sprintf("%d h", s/3600)
	}
	return fmt.Sprintf("%d h %d min", s/3600, s%3600/60)
}

func choose(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// quoted shows a value the watchdog has no words for on one line, cut at 80
// characters.
func quoted(s string) string {
	r := []rune(s)
	if len(r) > 80 {
		s = string(r[:80]) + "..."
	}
	return fmt.Sprintf("%q", s)
}
