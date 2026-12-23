// Package startcheck prints the result of a central service's startup checks
// on its settings, the files they name and the connections a start makes, one
// line per check, for the -check-config and -check-connections flags of
// fvpn-control and fvpn-worker.
package startcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
)

// Result is one check: the setting it covers and, when it failed, why. A
// non-empty Skip says why the check did not apply. Note is printed after a
// check that passed but leaves something for the operator to know. Later is
// set on a check of a connection the program's start does not make: the
// program still starts when it fails, and Later says what does not work
// meanwhile, such as "its jobs that call NetBird fail". A failed check
// without Later stops the start.
type Result struct {
	Setting     string
	Skip        string
	Err         error
	Note        string
	Later       string
	BillingLive *bool // from the checked members file only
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

const databaseSetting = "database_url_file"

func readDatabaseURL(path string, opts db.OpenOptions) (*db.Prepared, error) {
	dsn, err := config.ReadSecretSetting(databaseSetting, path)
	if err != nil {
		return nil, err
	}
	prepared, err := db.Prepare(dsn, opts)
	if err != nil {
		return nil, &config.SettingError{Name: databaseSetting, Err: err}
	}
	return prepared, nil
}

// StartupDatabaseURL warns once on a direct start. Packaged units run the
// stricter offline check before starting either service.
func StartupDatabaseURL(path string, log *slog.Logger, opts db.OpenOptions) (*db.Prepared, error) {
	prepared, err := readDatabaseURL(path, opts)
	if err == nil && prepared.UnverifiedNetworkTransport() {
		log.Warn(db.UnverifiedTransportWarning)
	}
	return prepared, err
}

// DatabaseURL rejects unverified remote transport for both check modes,
// including the worker's second read before opening the feed inventory.
func DatabaseURL(path string, opts db.OpenOptions) (*db.Prepared, error) {
	prepared, err := readDatabaseURL(path, opts)
	if err == nil && prepared.UnverifiedNetworkTransport() {
		return nil, &config.SettingError{Name: databaseSetting, Err: errors.New(db.UnverifiedTransportWarning)}
	}
	return prepared, err
}

// Database skips only an already reported failure. Revalidate the file for
// the actual dial because it may have been replaced after the offline check.
func Database(ctx context.Context, databaseURLFile string, offline ...Result) Result {
	for _, r := range offline {
		if r.Setting == databaseSetting && r.Err != nil {
			return Skipped("database", "database_url_file did not pass its check")
		}
	}
	prepared, err := DatabaseURL(databaseURLFile, db.OpenOptions{})
	if err != nil {
		return Result{Setting: databaseSetting, Err: err}
	}
	return Run("database", func() error { return prepared.Ping(ctx) })
}

// Report keeps stdout machine-readable for successful offline checks. The
// per-setting report goes to diagnostics in that case. Connection checks and
// failed checks always print the report to stdout, with no startup log.
func Report(out, diagnostics io.Writer, program string, results []Result, notChecked string, connections bool, failed error) error {
	var live *bool
	var first string
	for _, r := range results {
		if r.Err != nil && first == "" {
			first = r.Setting
		}
		if r.BillingLive != nil {
			live = r.BillingLive
		}
	}
	notice := "Read-only check. Nothing was changed."
	if live != nil {
		if *live {
			notice += " live_mode=true enables real payments. Live payments have not been field-tested."
		} else {
			notice += " TEST ONLY payments (live_mode=false). Use a separate test database and key directory."
		}
	}
	switch program {
	case "fvpn-control":
		notice += " Checking oidc_issuer does not verify a real sign-in."
	case "fvpn-worker":
		notice += " Check each threat feed with its provider before deployment."
	}
	if notChecked == "" {
		notChecked = notice
	} else {
		notChecked += "\n" + notice
	}
	if first == "" && !connections {
		if live == nil {
			return &config.SettingError{Name: "members_config_file", Err: failed}
		}
		if _, err := Write(diagnostics, program, results, notChecked); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{
			"time": time.Now().UTC(), "level": "INFO", "msg": "local configuration checks passed",
			"billing_live": *live, "notice": notice,
		})
	}
	if _, err := Write(out, program, results, notChecked); err != nil {
		return err
	}
	if first != "" {
		return &config.SettingError{Name: first, Err: failed}
	}
	return nil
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
// The count says whether program starts: a failed check without Later stops
// it, and each failed check with Later lets it start but says what does not
// work until that check passes, each Later once, separated by semicolons. It
// returns how many checks failed.
func Write(w io.Writer, program string, results []Result, notChecked string) (int, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s configuration check\n", program)
	failed, ran, stopping := 0, 0, 0
	var later []string
	for _, r := range results {
		switch {
		case r.Skip != "":
			fmt.Fprintf(&b, "skip  %s: %s\n", r.Setting, r.Skip)
		case r.Err != nil:
			failed++
			ran++
			if r.Later == "" {
				stopping++
			} else if !slices.Contains(later, r.Later) {
				later = append(later, r.Later)
			}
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
	switch {
	case failed == 0:
		fmt.Fprintf(&b, "All %d checks passed.\n", ran)
	case stopping == failed:
		fmt.Fprintf(&b, "%d of %d checks failed; %s does not start until they pass.\n", failed, ran, program)
	case stopping == 0:
		fmt.Fprintf(&b, "%d of %d checks failed; %s starts, but until %s, %s.\n", failed, ran, program, passes(failed, "it passes", "they pass"), strings.Join(later, "; "))
	default:
		fmt.Fprintf(&b, "%d of %d checks failed; %s does not start until %s, and until %s, %s.\n", failed, ran, program,
			passes(stopping, "1 of them passes", fmt.Sprintf("%d of them pass", stopping)), passes(failed-stopping, "the other passes", "the others pass"), strings.Join(later, "; "))
	}
	if notChecked != "" {
		fmt.Fprintf(&b, "%s\n", notChecked)
	}
	_, err := io.WriteString(w, b.String())
	return failed, err
}

// passes is one when n is 1 and many otherwise.
func passes(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
