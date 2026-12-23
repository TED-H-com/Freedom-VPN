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
)

// Test17_1_UsageAdminSaysWhichFileItCouldNotUse runs the command against
// files it cannot use. Each message names the flag or setting that names the
// file and says what is wrong with it, and never the file's path.
func Test17_1_UsageAdminSaysWhichFileItCouldNotUse(t *testing.T) {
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
		{"usage file from the flag", []string{"-config", control("uf.json", ""), "-usage-config", missing}, "cannot open the usage configuration file named by -usage-config: there is no file there"},
		{"no database URL file", []string{"-config", control("d.json", `, "usage_config_file": "`+file("usage.json", `{"signing_config_file": "signing.json", "raw_usage_retention_days": 30, "rollup_retention_months": 12, "audit_retention_days": 180, "projection_batch_size": 100}`)+`"`)}, "cannot read the secret file named in database_url_file: there is no file there"},
		{"database URL file blank", []string{"-config", file("db.json", `{"database_url_file": "`+file("dsn", "\n\n")+`"`+`, "usage_config_file": "`+file("usage.json", `{"signing_config_file": "signing.json", "raw_usage_retention_days": 30, "rollup_retention_months": 12, "audit_retention_days": 180, "projection_batch_size": 100}`)+`"`+`}`)}, "cannot read the secret file named in database_url_file: it holds only spaces and line breaks"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := finish(&stderr, runMain(context.Background(), append(tc.args, "recovery-status"), io.Discard))
			if code != 1 {
				t.Fatalf("exit %d, want 1; stderr %q", code, stderr.String())
			}
			if want := "fvpn-usage-admin: " + tc.want + "\n"; stderr.String() != want {
				t.Fatalf("stderr %q\nwant   %q", stderr.String(), want)
			}
			if strings.Contains(stderr.String(), dir) {
				t.Fatalf("stderr names a path: %q", stderr.String())
			}
		})
	}
}

// Test17_1_UsageAdminExitStatus checks the exit status and message finish gives
// each kind of stop: nothing and -h exit 0, a usage mistake prints itself and
// the usage and exits 2, and anything else prints itself and exits 1.
func Test17_1_UsageAdminExitStatus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		code   int
		stderr string
	}{
		{"none", nil, 0, ""},
		{"help", flag.ErrHelp, 0, usageText + "\n"},
		{"mistake", usageError{msg: "a mistake"}, 2, "fvpn-usage-admin: a mistake\n" + usageText + "\n"},
		{"other", errors.New("something else"), 1, "fvpn-usage-admin: something else\n"},
		{"recovery not ready", &notReadyError{waitingFor: []string{"node usage"}, nodes: 1}, 3, "fvpn-usage-admin: recovery is not ready: waiting for node usage (1 node waiting)\n"},
		{"rebuild pending", &rebuildPendingError{msg: "x"}, 3, "fvpn-usage-admin: projection rebuild is still pending: x\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := finish(&stderr, tc.err); code != tc.code || stderr.String() != tc.stderr {
				t.Fatalf("exit %d, stderr %q; want exit %d, stderr %q", code, stderr.String(), tc.code, tc.stderr)
			}
		})
	}
}
