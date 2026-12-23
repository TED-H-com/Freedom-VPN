package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Test17_1_MemberAdminSaysWhichFileItCouldNotUse runs the command against
// files it cannot use. Each message names the flag or setting that names the
// file and says what is wrong with it, and never the file's path.
func Test17_1_MemberAdminSaysWhichFileItCouldNotUse(t *testing.T) {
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
		{"no member file", []string{"-config", control("m.json", `, "members_config_file": "`+missing+`", "oidc_issuer": "https://idp.example.com"`)}, "cannot open the member configuration file named in members_config_file: there is no file there"},
		{"member file empty", []string{"-config", control("me.json", `, "members_config_file": "`+file("members.json", "")+`", "oidc_issuer": "https://idp.example.com"`)}, "cannot use the member configuration file named in members_config_file: it is empty"},
		{"no database URL file", []string{"-config", control("d.json", `, "oidc_issuer": "https://idp.example.com", "members_config_file": "`+stripeMembers(t, dir)+`"`)}, "cannot read the secret file named in database_url_file: there is no file there"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := finish(&stderr, func() error { _, _, err := openStore(context.Background(), tc.args[1]); return err }())
			if code != 1 {
				t.Fatalf("exit %d, want 1; stderr %q", code, stderr.String())
			}
			if want := "fvpn-member-admin: " + tc.want + "\n"; stderr.String() != want {
				t.Fatalf("stderr %q\nwant   %q", stderr.String(), want)
			}
			if strings.Contains(stderr.String(), dir) {
				t.Fatalf("stderr names a path: %q", stderr.String())
			}
		})
	}
}

// Test17_1_MemberAdminExitStatus checks the exit status and message finish gives
// each kind of stop: nothing and -h exit 0, a usage mistake prints itself and
// the usage and exits 2, and anything else prints itself and exits 1.
func Test17_1_MemberAdminExitStatus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		code   int
		stderr string
	}{
		{"none", nil, 0, ""},
		{"help", flag.ErrHelp, 0, usage + "\n"},
		{"mistake", usageError{msg: "a mistake"}, 2, "fvpn-member-admin: a mistake\n" + usage + "\n"},
		{"other", errors.New("something else"), 1, "fvpn-member-admin: something else\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := finish(&stderr, tc.err); code != tc.code || stderr.String() != tc.stderr {
				t.Fatalf("exit %d, stderr %q; want exit %d, stderr %q", code, stderr.String(), tc.code, tc.stderr)
			}
		})
	}
}

// stripeMembers writes a members configuration from the documented example
// whose Stripe key and webhook secret files exist, TEST ONLY.
func stripeMembers(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile("../../../../docs/members/config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(dir, "TEST-ONLY-payment-api-key")
	hook := filepath.Join(dir, "TEST-ONLY-webhook-secret")
	for _, p := range []string{key, hook} {
		if err := os.WriteFile(p, []byte("TEST-ONLY\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m["api_key_file"] = key
	m["webhook_secret_files"] = []string{hook}
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "members-ok.json")
	if err := os.WriteFile(p, out, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}
