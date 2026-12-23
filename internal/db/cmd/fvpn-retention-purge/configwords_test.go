package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Test17_1_RetentionPurgeSaysWhichFileItCouldNotUse runs the command against
// files it cannot use. Each message names the flag or setting that names the
// file and says what is wrong with it, and never the file's path.
func Test17_1_RetentionPurgeSaysWhichFileItCouldNotUse(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.json")
	file := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	control := func(name, settings string) string {
		return file(name, `{"database_url_file": "`+missing+`"`+settings+`}`)
	}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no control.json", []string{"-config", missing}, "cannot open the configuration file named by -config: there is no file there"},
		{"control.json not JSON", []string{"-config", file("bad.json", "{database_url_file}")}, "cannot use the configuration file named by -config: it is not valid JSON (at byte 2)"},
		{"control.json names an unknown setting", []string{"-config", file("typo.json", `{"database_url_fil": "x"}`)}, `cannot use the configuration file named by -config: it names a setting this file does not take ("database_url_fil")`},
		{"no usage file", []string{"-config", control("u.json", `, "usage_config_file": "`+missing+`"`)}, "cannot open the usage configuration file named in usage_config_file: there is no file there"},
		{"no database URL file", []string{"-config", control("d.json", `, "usage_config_file": "`+file("usage.json", `{"signing_config_file": "signing.json", "raw_usage_retention_days": 30, "rollup_retention_months": 12, "audit_retention_days": 180, "projection_batch_size": 100}`)+`"`)}, "cannot read the secret file named in database_url_file: there is no file there"},
		{"database URL file empty", []string{"-config", file("db.json", `{"database_url_file": "`+file("dsn", "")+`"`+`, "usage_config_file": "`+file("usage.json", `{"signing_config_file": "signing.json", "raw_usage_retention_days": 30, "rollup_retention_months": 12, "audit_retention_days": 180, "projection_batch_size": 100}`)+`"`+`}`)}, "cannot read the secret file named in database_url_file: it is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := finish(&stderr, run(context.Background(), tc.args, io.Discard, time.Now(), openPool))
			if code != 1 {
				t.Fatalf("exit %d, want 1; stderr %q", code, stderr.String())
			}
			if want := "fvpn-retention-purge: " + tc.want + "\n"; stderr.String() != want {
				t.Fatalf("stderr %q\nwant   %q", stderr.String(), want)
			}
			if strings.Contains(stderr.String(), dir) {
				t.Fatalf("stderr names a path: %q", stderr.String())
			}
		})
	}
}

// Test17_1_RetentionPurgeExitStatus checks the exit status and message finish gives
// each kind of stop: nothing and -h exit 0, a usage mistake prints itself and
// the usage and exits 2, and anything else prints itself and exits 1.
func Test17_1_RetentionPurgeExitStatus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		code   int
		stderr string
	}{
		{"none", nil, 0, ""},
		{"help", flag.ErrHelp, 0, usageText + "\n"},
		{"mistake", usageError{msg: "a mistake"}, 2, "fvpn-retention-purge: a mistake\n" + usageText + "\n"},
		{"other", errors.New("something else"), 1, "fvpn-retention-purge: something else\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := finish(&stderr, tc.err); code != tc.code || stderr.String() != tc.stderr {
				t.Fatalf("exit %d, stderr %q; want exit %d, stderr %q", code, stderr.String(), tc.code, tc.stderr)
			}
		})
	}
}
