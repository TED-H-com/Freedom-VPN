package startcheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
)

// TestAPI01_WritePrintsOneLinePerSettingAndCountsFailures checks the printed
// form: a heading, ok, skip and FAIL lines in order, the count, then what the
// check does not reach. A setting the error already names is said once.
func TestAPI01_WritePrintsOneLinePerSettingAndCountsFailures(t *testing.T) {
	results := []Result{
		Run("database_url_file", func() error { return nil }),
		Skipped("oidc_secret_file", "not set"),
		Run("nodes_config_file", func() error {
			return &config.SettingError{Name: "nodes_config_file", Err: errors.New("node configuration required")}
		}),
		Run("usage_config_file", func() error { panic("TEST ONLY broken loader") }),
	}
	var out bytes.Buffer
	failed, err := Write(&out, "fvpn-test", results, "Not checked: TEST ONLY.")
	if err != nil {
		t.Fatal(err)
	}
	want := "fvpn-test configuration check\n" +
		"ok    database_url_file\n" +
		"skip  oidc_secret_file: not set\n" +
		"FAIL  nodes_config_file: node configuration required\n" +
		"FAIL  usage_config_file: the check stopped unexpectedly\n" +
		"2 of 3 checks failed; fvpn-test does not start until they pass.\n" +
		"Not checked: TEST ONLY.\n"
	if failed != 2 || out.String() != want {
		t.Fatalf("failed = %d, output:\n%s\nwant:\n%s", failed, out.String(), want)
	}
	out.Reset()
	if failed, err = Write(&out, "fvpn-test", results[:2], ""); err != nil || failed != 0 || !strings.HasSuffix(out.String(), "All 1 checks passed.\n") {
		t.Fatalf("failed = %d, err = %v, output:\n%s", failed, err, out.String())
	}
}

// TestAPI01_WriteSaysWhetherAFailedCheckStopsTheStart counts a failed check
// with Later as one the program starts without: the count says the program
// starts and what does not work, or, beside a check that stops the start,
// how many stop it. The same Later from two checks is said once; a passing or
// skipped check with Later changes nothing.
func TestAPI01_WriteSaysWhetherAFailedCheckStopsTheStart(t *testing.T) {
	refused := errors.New("TEST ONLY refused")
	later := func(setting string, err error) Result {
		r := Run(setting, func() error { return err })
		r.Later = "TEST ONLY jobs fail"
		return r
	}
	stops := Run("database", func() error { return refused })
	for _, tc := range []struct {
		name    string
		results []Result
		want    string
	}{
		{"only later", []Result{later("A", refused), later("B", nil), {Setting: "C", Skip: "TEST ONLY", Later: "TEST ONLY other"}},
			"1 of 2 checks failed; fvpn-test starts, but until it passes, TEST ONLY jobs fail.\n"},
		{"two later", []Result{later("A", refused), later("B", refused)},
			"2 of 2 checks failed; fvpn-test starts, but until they pass, TEST ONLY jobs fail.\n"},
		{"two different later", []Result{later("A", refused), {Setting: "B", Err: refused, Later: "TEST ONLY other jobs fail"}, later("C", refused)},
			"3 of 3 checks failed; fvpn-test starts, but until they pass, TEST ONLY jobs fail; TEST ONLY other jobs fail.\n"},
		{"one of each", []Result{stops, later("A", refused)},
			"2 of 2 checks failed; fvpn-test does not start until 1 of them passes, and until the other passes, TEST ONLY jobs fail.\n"},
		{"two stop, two later", []Result{stops, stops, later("A", refused), later("B", refused)},
			"4 of 4 checks failed; fvpn-test does not start until 2 of them pass, and until the others pass, TEST ONLY jobs fail.\n"},
		{"only stopping", []Result{stops, later("A", nil)},
			"1 of 2 checks failed; fvpn-test does not start until they pass.\n"},
	} {
		var out bytes.Buffer
		failed, err := Write(&out, "fvpn-test", tc.results, "")
		if err != nil || !strings.HasSuffix(out.String(), "\n"+tc.want) {
			t.Fatalf("%s: failed = %d, err = %v, output:\n%s\nwant it to end with %q", tc.name, failed, err, out.String(), tc.want)
		}
		if strings.Count(out.String(), "TEST ONLY refused") != failed {
			t.Fatalf("%s: output:\n%s", tc.name, out.String())
		}
	}
}

// TestAPI01_DetailIsOneBoundedLine keeps a loader's reason on its line: line
// breaks and control characters become one space, and a long reason stops at
// DetailRunes.
func TestAPI01_DetailIsOneBoundedLine(t *testing.T) {
	if got := Detail(errors.New("first\nsecond\r\n\tthird\x1b[31m")); got != "first second third [31m" {
		t.Fatalf("Detail = %q", got)
	}
	long := Detail(errors.New(strings.Repeat("錯", DetailRunes+50)))
	if utf8.RuneCountInString(long) != DetailRunes+3 || !strings.HasSuffix(long, "...") {
		t.Fatalf("Detail kept %d runes", utf8.RuneCountInString(long))
	}
	if Detail(nil) != "" || Detail(errors.New(" \n")) != "failed" {
		t.Fatal("Detail of nil or blank")
	}
}

func TestAT28_LocalReportPreservesBillingModeAndSettingLines(t *testing.T) {
	for _, live := range []bool{false, true} {
		var out, diagnostics bytes.Buffer
		results := []Result{{Setting: "members_config_file", BillingLive: &live}}
		if err := Report(&out, &diagnostics, "fvpn-test", results, "", false, errors.New("failed")); err != nil {
			t.Fatal(err)
		}
		var record struct {
			Msg    string
			Live   *bool `json:"billing_live"`
			Notice string
		}
		if err := json.Unmarshal(out.Bytes(), &record); err != nil || record.Msg != "local configuration checks passed" || record.Live == nil || *record.Live != live {
			t.Fatalf("invalid success record: %s", out.String())
		}
		mode := "TEST ONLY payments (live_mode=false)"
		if live {
			mode = "live_mode=true enables real payments"
		}
		if !strings.Contains(record.Notice, "Nothing was changed") || !strings.Contains(record.Notice, mode) {
			t.Fatalf("missing mode or read-only notice: %q", record.Notice)
		}
		if diagnostics.String() != "fvpn-test configuration check\nok    members_config_file\nAll 1 checks passed.\n"+record.Notice+"\n" {
			t.Fatalf("missing setting report: %s", diagnostics.String())
		}
	}
}

type rejectingOutput struct{ err error }

func (w rejectingOutput) Write([]byte) (int, error) { return 0, w.err }

func TestAT28_LocalReportPropagatesStdoutFailure(t *testing.T) {
	live := false
	results := []Result{{Setting: "members_config_file", BillingLive: &live}}
	var diagnostics bytes.Buffer
	full := errors.New("TEST ONLY output full")
	err := Report(rejectingOutput{full}, &diagnostics, "fvpn-control", results, "", false, errors.New("check failed"))
	if !errors.Is(err, full) || !strings.Contains(diagnostics.String(), "ok    members_config_file") {
		t.Fatalf("got %v, want stdout error after setting lines", err)
	}
}
