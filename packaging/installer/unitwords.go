package installer

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// unitWords says what systemd did when a unit step failed: the systemctl
// command and how it ended, why systemd says the unit stopped, and the last
// line the unit logged (§6.3). An error from another service manager is
// kept as it is.
func unitWords(err error) string {
	var u *unitError
	if !errors.As(err, &u) {
		var e *Error
		if errors.As(err, &e) {
			return e.Msg
		}
		return oneLine(err.Error())
	}
	why := resultWords(u.Unit, u.Result)
	var w string
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		w = u.Command + " did not finish in time"
		if u.Unit != "" && why == "" {
			w += "; systemctl status " + u.Unit + " shows what systemd is still doing"
		}
	case errors.Is(err, context.Canceled):
		w = u.Command + " was stopped before it finished"
	case why != "":
		// The result says why, so the line systemctl printed adds nothing.
		w = childWords(u.Command, "", u.Err)
	default:
		w = childWords(u.Command, "systemctl", u.Err)
	}
	if why != "" {
		w += "; systemd says " + why
	}
	if u.LastLog != "" {
		w += fmt.Sprintf("; the last line %s logged was %s", u.Unit, strconv.Quote(u.LastLog))
	}
	return w
}

// resultWords says in words what systemd's Result property records for a
// unit that did not start. The bounded NetBird start can time out while
// systemd still reports success, so report that observation too.
func resultWords(unit, result string) string {
	switch result {
	case "":
		return ""
	case "success":
		if unit == UnitNetbirdUp {
			return "Result=success at the time of the check"
		}
		return ""
	case "exit-code":
		return "the unit's program exited with an error"
	case "signal":
		return "the unit's program was ended by a signal"
	case "core-dump":
		return "the unit's program crashed"
	case "timeout":
		return "the unit did not finish starting in time"
	case "start-limit-hit":
		return "the unit failed to start too many times in a row, so systemd stopped trying; systemctl reset-failed " + unit + " lets it try again"
	case "resources":
		return "systemd could not set the unit up, for example because a directory, file or user it needs is missing"
	case "oom-kill":
		return "the system ran out of memory and stopped the unit"
	case "watchdog":
		return "the unit stopped answering systemd's watchdog"
	case "exec-condition":
		return "the unit's start condition was not met"
	case "protocol":
		return "the unit did not tell systemd it was ready in the way its unit file says"
	default:
		return "the unit ended with the result " + plainValue(result)
	}
}

// lastLine is the last line of s that is not blank, cut to 200 bytes.
func lastLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return cutLine(line)
		}
	}
	return ""
}

// cutLine cuts a quoted output line to 200 bytes without splitting a
// character.
func cutLine(line string) string {
	const max = 200
	if len(line) <= max {
		return line
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return line[:cut] + "..."
}

// startRefusal says that unit did not start after the node enrolled, and
// which units after it in the start order were not started.
func startRefusal(unit, enrolled string, err error) error {
	rest := []string{}
	for i, u := range startOrder {
		if u == unit {
			rest = append(rest, startOrder[i+1:]...)
			break
		}
	}
	msg := fmt.Sprintf("starting %s failed: %s; %s", unit, unitWords(err), enrolled)
	switch len(rest) {
	case 0:
	case 1:
		msg += ", but " + rest[0] + " was not started"
	default:
		msg += ", but " + andList(rest) + " were not started"
	}
	return errf(ExitFailed, "failed", "%s; journalctl -u %s says why %s did not start", msg, unit, unit)
}
