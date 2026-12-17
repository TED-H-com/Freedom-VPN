package startcheck

import (
	"bytes"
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
