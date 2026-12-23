package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Test17_1_NetBirdInventorySaysWhichFileItCouldNotUse runs the command against
// files it cannot use. Each message names the flag or setting that names the
// file and says what is wrong with it, and never the file's path.
func Test17_1_NetBirdInventorySaysWhichFileItCouldNotUse(t *testing.T) {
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
		{"no node file", []string{"-config", control("n.json", `, "nodes_config_file": "`+missing+`"`)}, "cannot open the node configuration file named in nodes_config_file: there is no file there"},
		{"node file wrong kind", []string{"-config", control("nk.json", `, "nodes_config_file": "`+file("nodes.json", `{"installer_seconds": "900"}`)+`"`)}, "cannot use the node configuration file named in nodes_config_file: installer_seconds must be a whole number, not text"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := finish(&stderr, func() error { _, _, err := openSource(context.Background(), tc.args[1], false); return err }())
			if code != 1 {
				t.Fatalf("exit %d, want 1; stderr %q", code, stderr.String())
			}
			if want := "fvpn-netbird-inventory: " + tc.want + "\n"; stderr.String() != want {
				t.Fatalf("stderr %q\nwant   %q", stderr.String(), want)
			}
			if strings.Contains(stderr.String(), dir) {
				t.Fatalf("stderr names a path: %q", stderr.String())
			}
		})
	}
}
