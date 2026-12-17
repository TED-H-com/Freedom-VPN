// Package startcheck prints the result of a central service's startup checks
// on its settings, the files they name and the connections a start makes, one
// line per check, for the -check-config and -check-connections flags of
// fvpn-control and fvpn-worker.
package startcheck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
)

// Result is one check: the setting it covers and, when it failed, why. A
// non-empty Skip says why the check did not apply. Note is printed after a
// check that passed but leaves something for the operator to know.
type Result struct {
	Setting string
	Skip    string
	Err     error
	Note    string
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

// Database connects once to the database databaseURLFile names, as a start
// does before it serves, and closes the connection. It reads and writes
// nothing. A URL file that cannot be read is reported by its own check, so
// this one is skipped. A connection that passes but can leave this host
// without verified TLS carries the warning a start logs.
func Database(ctx context.Context, databaseURLFile string) Result {
	dsn, err := config.ReadSecret(databaseURLFile)
	if err != nil {
		return Skipped("database", "database_url_file did not pass its check")
	}
	r := Run("database", func() error { return db.Ping(ctx, dsn, db.DefaultConnectTimeout) })
	if r.Err == nil {
		if unverified, e := db.UnverifiedNetworkTransport(dsn); e == nil && unverified {
			r.Note = db.UnverifiedTransportWarning
		}
	}
	return r
}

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
		case r.Note != "":
			ran++
			fmt.Fprintf(&b, "ok    %s: %s\n", r.Setting, Detail(errors.New(r.Note)))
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
