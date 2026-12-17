// Package startcheck prints the result of a central service's startup checks
// on its settings and the files they name, one line per setting, for the
// -check-config flag of fvpn-control and fvpn-worker.
package startcheck

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Result is one check: the setting it covers and, when it failed, why. A
// non-empty Skip says why the check did not apply.
type Result struct {
	Setting string
	Skip    string
	Err     error
}

// Run runs check for setting. A panic in check is a failure, not a crash, so
// one broken file cannot hide the results of the checks after it.
func Run(setting string, check func() error) (r Result) {
	r.Setting = setting
	defer func() {
		if p := recover(); p != nil {
			r.Err = errors.New("the check stopped unexpectedly")
		}
	}()
	r.Err = check()
	return r
}

// Skipped records a check that did not apply, with the reason.
func Skipped(setting, reason string) Result { return Result{Setting: setting, Skip: reason} }

// DetailRunes bounds the reason printed for one failed check.
const DetailRunes = 300

// Detail is the one-line reason printed for err: control characters and line
// breaks become spaces, runs of space collapse, and it stops at DetailRunes.
func Detail(err error) string {
	if err == nil {
		return ""
	}
	fields := strings.FieldsFunc(err.Error(), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
	s := strings.Join(fields, " ")
	if utf8.RuneCountInString(s) > DetailRunes {
		s = string([]rune(s)[:DetailRunes]) + "..."
	}
	if s == "" {
		s = "failed"
	}
	return s
}

// Write prints a heading naming program, one line per result, a count of the
// failures and notChecked, the line that says what the check does not reach.
// It returns how many checks failed.
func Write(w io.Writer, program string, results []Result, notChecked string) (int, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s configuration check\n", program)
	failed, ran := 0, 0
	for _, r := range results {
		switch {
		case r.Skip != "":
			fmt.Fprintf(&b, "skip  %s: %s\n", r.Setting, r.Skip)
		case r.Err != nil:
			failed++
			ran++
			// A loader's error often names the setting itself; say it once.
			fmt.Fprintf(&b, "FAIL  %s: %s\n", r.Setting, strings.TrimPrefix(Detail(r.Err), r.Setting+": "))
		default:
			ran++
			fmt.Fprintf(&b, "ok    %s\n", r.Setting)
		}
	}
	if failed == 0 {
		fmt.Fprintf(&b, "All %d checks passed.\n", ran)
	} else {
		fmt.Fprintf(&b, "%d of %d checks failed; %s does not start until they pass.\n", failed, ran, program)
	}
	if notChecked != "" {
		fmt.Fprintf(&b, "%s\n", notChecked)
	}
	_, err := io.WriteString(w, b.String())
	return failed, err
}
