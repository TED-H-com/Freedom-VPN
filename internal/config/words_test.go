package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

// writeFile writes body to name under dir and returns its path.
func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// The words name the flag or setting that names the file and say what is
// wrong with it; the error text itself stays the loader's fixed text.
func Test17_1_ConfigWordsNameTheFileAndSayWhy(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.json")
	notDir := filepath.Join(writeFile(t, dir, "plain", "{}"), "control.json")
	load := func(p string) error { _, err := Load(p); return err }
	cases := []struct {
		name, text, words string
		err               func() error
	}{
		{"no file", "cannot open configuration", "cannot open the configuration file named by -config: there is no file there",
			func() error { return load(missing) }},
		{"path through a file", "cannot open configuration", "cannot open the configuration file named by -config: part of its path is a file, not a directory",
			func() error { return load(notDir) }},
		{"directory", "invalid configuration file", "cannot use the configuration file named by -config: it is a directory, not a file",
			func() error { return load(dir) }},
		{"empty", "invalid configuration file", "cannot use the configuration file named by -config: it is empty",
			func() error { return load(writeFile(t, dir, "empty.json", " \n")) }},
		{"cut short", "invalid configuration file", "cannot use the configuration file named by -config: it ends before its JSON object does",
			func() error {
				return load(writeFile(t, dir, "short.json", `{"public_origin": "https://vpn.example.com"`))
			}},
		{"not JSON", "invalid configuration file", "cannot use the configuration file named by -config: it is not valid JSON (at byte 2)",
			func() error { return load(writeFile(t, dir, "bad.json", "{x}")) }},
		{"not an object", "invalid configuration file", "cannot use the configuration file named by -config: it must hold one JSON object",
			func() error { return load(writeFile(t, dir, "list.json", "[]")) }},
		{"wrong kind", "invalid configuration file", "cannot use the configuration file named by -config: worker_concurrency must be a whole number, not text",
			func() error { return load(writeFile(t, dir, "kind.json", `{"worker_concurrency": "eight"}`)) }},
		{"wrong number", "invalid configuration file", "cannot use the configuration file named by -config: worker_concurrency must be a whole number, not a number",
			func() error { return load(writeFile(t, dir, "frac.json", `{"worker_concurrency": 8.5}`)) }},
		{"nested", "invalid configuration file", "cannot use the configuration file named by -config: ingress_rate.burst must be a whole number, not true or false",
			func() error { return load(writeFile(t, dir, "nested.json", `{"ingress_rate": {"burst": true}}`)) }},
		{"unknown setting", "invalid configuration file", `cannot use the configuration file named by -config: it names a setting this file does not take ("databse_url_file")`,
			func() error { return load(writeFile(t, dir, "typo.json", `{"databse_url_file": "/etc/x"}`)) }},
		{"unknown name that is not a setting's", "invalid configuration file", "cannot use the configuration file named by -config: it names a setting this file does not take",
			func() error { return load(writeFile(t, dir, "url.json", `{"https://vpn.example.com/x": 1}`)) }},
		{"pointer setting", "invalid configuration file", "cannot use the configuration file named by -config: public_origin_tls_check_seconds must be a whole number, not text",
			func() error { return load(writeFile(t, dir, "ptr.json", `{"public_origin_tls_check_seconds": "1h"}`)) }},
		{"text setting", "invalid configuration file", "cannot use the configuration file named by -config: public_origin must be text in quotes, not a number",
			func() error { return load(writeFile(t, dir, "text.json", `{"public_origin": 443}`)) }},
		{"true or false setting", "invalid configuration file", "cannot use the configuration file named by -config: migrate_on_start must be true or false, not text",
			func() error { return load(writeFile(t, dir, "bool.json", `{"migrate_on_start": "yes"}`)) }},
		{"list for a number", "invalid configuration file", "cannot use the configuration file named by -config: worker_concurrency must be a whole number, not a list",
			func() error { return load(writeFile(t, dir, "arr.json", `{"worker_concurrency": [8]}`)) }},
		{"second object", "trailing configuration data", "cannot use the configuration file named by -config: something follows its JSON object; the file must hold that one object and nothing after it",
			func() error { return load(writeFile(t, dir, "two.json", "{}\n{}")) }},
		{"junk after", "trailing configuration data", "cannot use the configuration file named by -config: something follows its JSON object; the file must hold that one object and nothing after it",
			func() error { return load(writeFile(t, dir, "junk.json", "{} ]")) }},
		{"policies", "policies_config_file: cannot open policies configuration", "cannot open the policies configuration file named in policies_config_file: there is no file there",
			func() error { _, err := LoadPolicies(missing); return err }},
		{"usage", "usage_config_file: invalid usage configuration file", "cannot use the usage configuration file named in usage_config_file: it is not valid JSON (at byte 1)",
			func() error { _, err := LoadUsage(writeFile(t, dir, "usage.json", "}")); return err }},
		{"usage trailing", "usage_config_file: trailing usage configuration data", "cannot use the usage configuration file named in usage_config_file: something follows its JSON object; the file must hold that one object and nothing after it",
			func() error { _, err := LoadUsage(writeFile(t, dir, "usage2.json", "{} 1")); return err }},
		{"members", "members_config_file: cannot open member configuration", "cannot open the member configuration file named in members_config_file: there is no file there",
			func() error { _, err := LoadMembersForIssuer(missing, "https://idp.example.com"); return err }},
		{"members alone", "invalid member configuration", "cannot use the member configuration file named in members_config_file: it is empty",
			func() error { _, err := LoadMembers(writeFile(t, dir, "members.json", "")); return err }},
		{"dns", "cannot open dns configuration", "cannot open the DNS configuration file named in dns_config_file: there is no file there",
			func() error { _, err := LoadDNS(missing); return err }},
		{"nodes", "node configuration required", "cannot open the node configuration file named in nodes_config_file: there is no file there",
			func() error { _, err := LoadNodes(missing); return err }},
		{"nodes kind", "invalid node configuration", "cannot use the node configuration file named in nodes_config_file: release_origins must be a list, not text",
			func() error {
				_, err := LoadNodes(writeFile(t, dir, "nodes.json", `{"release_origins": "https://releases.example.com"}`))
				return err
			}},
		{"dns", "invalid dns configuration", "cannot use the DNS configuration file named in dns_config_file: it is a directory, not a file",
			func() error { _, err := LoadDNS(dir); return err }},
		{"dns trailing", "trailing dns configuration", "cannot use the DNS configuration file named in dns_config_file: something follows its JSON object; the file must hold that one object and nothing after it",
			func() error { _, err := LoadDNS(writeFile(t, dir, "dns.json", "{}{}")); return err }},
		{"secret", "cannot read secret file", "cannot read the secret file named in database_url_file: there is no file there",
			func() error { _, err := ReadSecretSetting("database_url_file", missing); return err }},
		{"secret directory", "cannot read secret file", "cannot read the secret file named in database_url_file: it is a directory, not a file",
			func() error { _, err := ReadSecretSetting("database_url_file", dir); return err }},
		{"secret empty", "empty secret file", "cannot read the secret file named in database_url_file: it is empty",
			func() error {
				_, err := ReadSecretSetting("database_url_file", writeFile(t, dir, "s0", ""))
				return err
			}},
		{"secret blank", "empty secret file", "cannot read the secret file named in database_url_file: it holds only spaces and line breaks",
			func() error {
				_, err := ReadSecretSetting("database_url_file", writeFile(t, dir, "s1", " \n\t\n"))
				return err
			}},
		{"secret unnamed", "cannot read secret file", "cannot read a secret file: there is no file there",
			func() error { _, err := ReadSecret(missing); return err }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.err()
			if err == nil {
				t.Fatal("loaded")
			}
			if err.Error() != tc.text {
				t.Fatalf("Error() = %q, want the fixed %q", err.Error(), tc.text)
			}
			if got := Words(err); got != tc.words {
				t.Fatalf("Words = %q\nwant      %q", got, tc.words)
			}
		})
	}
}

// A file over the loader's limit says so, not that its JSON ends early.
func Test17_1_ConfigWordsSayAFileIsTooLarge(t *testing.T) {
	dir := t.TempDir()
	big := `{"release_origins": ["` + strings.Repeat("a", 70000) + `"]}`
	_, err := LoadNodes(writeFile(t, dir, "nodes.json", big))
	if want := "cannot use the node configuration file named in nodes_config_file: it is larger than 65537 bytes, the most this file may hold"; Words(err) != want {
		t.Fatalf("Words = %q", Words(err))
	}
	_, err = LoadPolicies(writeFile(t, dir, "policies.json", `{"x": "`+strings.Repeat("a", 1<<20)+`"}`))
	if want := "cannot use the policies configuration file named in policies_config_file: it is larger than 1 MiB, the most this file may hold"; Words(err) != want {
		t.Fatalf("Words = %q", Words(err))
	}
	// Within the limit, the same cut-short file says it ends early.
	_, err = LoadNodes(writeFile(t, dir, "short.json", `{"release_origins": ["a"`))
	if want := "cannot use the node configuration file named in nodes_config_file: it ends before its JSON object does"; Words(err) != want {
		t.Fatalf("Words = %q", Words(err))
	}
}

// Root reads every file, so the refused read is built here.
func Test17_1_ConfigWordsSayWhyAFileCannotBeRead(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.EACCES}, "this user may not read it"},
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.ENOENT}, "there is no file there"},
		{&fs.PathError{Op: "read", Path: "x", Err: syscall.EISDIR}, "it is a directory, not a file"},
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.ENOTDIR}, "part of its path is a file, not a directory"},
		{&fs.PathError{Op: "read", Path: "x", Err: syscall.EIO}, "it cannot be read"},
	} {
		e := fileFailed("cannot read secret file", "secret", "oidc_secret_file", stepOpen, tc.err, nil, 0)
		if got, want := Words(e), "cannot read the secret file named in oidc_secret_file: "+tc.want; got != want {
			t.Errorf("%v: Words = %q, want %q", tc.err, got, want)
		}
		d := fileFailed("invalid dns configuration", "DNS configuration", "dns_config_file", stepDecode, tc.err, nil, 1<<20)
		if got, want := Words(d), "cannot use the DNS configuration file named in dns_config_file: "+tc.want; got != want {
			t.Errorf("%v: Words = %q, want %q", tc.err, got, want)
		}
	}
	// An open that failed some other way still says it could not be read,
	// not that the file holds the wrong settings.
	e := fileFailed("cannot open dns configuration", "DNS configuration", "dns_config_file", stepOpen, errors.New("x"), nil, 1<<20)
	if got, want := Words(e), "cannot open the DNS configuration file named in dns_config_file: it cannot be read"; got != want {
		t.Errorf("Words = %q, want %q", got, want)
	}
}

// Words rewrites each file failure inside a wrapped or joined error and
// leaves the rest of the text as it was.
func Test17_1_ConfigWordsKeepTheRestOfTheText(t *testing.T) {
	dir := t.TempDir()
	_, open := LoadNodes(filepath.Join(dir, "absent.json"))
	_, secret := ReadSecretSetting("database_url_file", filepath.Join(dir, "absent"))
	err := errors.Join(fmt.Errorf("start: %w", open), secret, errors.New("cannot open configuration"))
	want := "start: cannot open the node configuration file named in nodes_config_file: there is no file there\n" +
		"cannot read the secret file named in database_url_file: there is no file there\n" +
		"cannot open configuration"
	if got := Words(err); got != want {
		t.Fatalf("Words = %q\nwant      %q", got, want)
	}
	if got := WordsIn("fvpn-x: "+open.Error(), open); got != "fvpn-x: cannot open the node configuration file named in nodes_config_file: there is no file there" {
		t.Fatalf("WordsIn = %q", got)
	}
	if Words(nil) != "" || Words(errors.New("database_url_file required")) != "database_url_file required" {
		t.Fatal("Words changed an error that is not a file failure")
	}
	// A SettingError naming another setting keeps its own name.
	other := &SettingError{Name: "signing_config_file", Err: secret}
	if got := Words(other); got != "signing_config_file: cannot read the secret file named in database_url_file: there is no file there" {
		t.Fatalf("Words = %q", got)
	}
	// A file a command took from its own flag is named by that flag.
	_, usage := LoadUsage(filepath.Join(dir, "absent.json"))
	named := NamedBy(usage, "-usage-config")
	if named.Error() != usage.Error() || Words(named) != "cannot open the usage configuration file named by -usage-config: there is no file there" {
		t.Fatalf("NamedBy: %q, %q", named.Error(), Words(named))
	}
	if Words(usage) != "cannot open the usage configuration file named in usage_config_file: there is no file there" {
		t.Fatalf("NamedBy changed the error it was given: %q", Words(usage))
	}
	if got := Words(NamedBy(open, "-nodes")); got != "cannot open the node configuration file named by -nodes: there is no file there" {
		t.Fatalf("NamedBy = %q", got)
	}
	if plain := errors.New("x"); NamedBy(plain, "-y") != plain {
		t.Fatal("NamedBy changed an error that is not a file failure")
	}
	var fe *FileError
	if !errors.As(open, &fe) || fe.Setting() != "nodes_config_file" {
		t.Fatal("FileError does not name its setting")
	}
	if errors.Is(open, fs.ErrNotExist) {
		t.Fatal("FileError unwraps to its cause, so a caller could print the library text")
	}
}

// Neither the fixed text nor the words carry the file's path, what it holds
// or a library's own error text.
func TestSEC02_ConfigWordsNeverPrintThePathOrTheContents(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "SECRETDIR")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var errs []error
	_, e := Load(writeFile(t, dir, "a.json", `{"database_url_file": "postgres-SECRETVALUE"} {"x": 1}`))
	errs = append(errs, e)
	_, e = Load(writeFile(t, dir, "b.json", `{"worker_concurrency": 12345678901234567890123}`))
	errs = append(errs, e)
	_, e = Load(writeFile(t, dir, "c.json", `{"database_url_file": SECRETVALUE}`))
	errs = append(errs, e)
	_, e = LoadDNS(filepath.Join(dir, "absent.json"))
	errs = append(errs, e)
	_, e = Load(writeFile(t, dir, "d.json", `{"postgres://admin:SECRETVALUE@db.example.com/fvpn": 1}`))
	errs = append(errs, e)
	_, e = Load(writeFile(t, dir, "e.json", `{"Database_URL_SECRET": 1}`))
	errs = append(errs, e)
	_, e = ReadSecretSetting("database_url_file", filepath.Join(dir, "absent"))
	errs = append(errs, e)
	for _, err := range errs {
		for _, s := range []string{err.Error(), Words(err)} {
			for _, bad := range []string{"SECRET", "12345", "json:", "open /", "no such file", "invalid character"} {
				if strings.Contains(s, bad) {
					t.Errorf("%q carries %q", s, bad)
				}
			}
		}
	}
}

// Test17_1_ConfigWordsNameKindsAndSettings checks the words for each kind of
// JSON value, and which unknown names the words repeat.
func Test17_1_ConfigWordsNameKindsAndSettings(t *testing.T) {
	var n *int
	for _, tc := range []struct {
		t    reflect.Type
		want string
	}{
		{nil, "another kind of value"},
		{reflect.TypeOf(n), "a whole number"},
		{reflect.TypeOf(""), "text in quotes"},
		{reflect.TypeOf(int64(0)), "a whole number"},
		{reflect.TypeOf(uint16(0)), "a whole number of 0 or more"},
		{reflect.TypeOf(1.5), "a number"},
		{reflect.TypeOf(true), "true or false"},
		{reflect.TypeOf([]string{}), "a list"},
		{reflect.TypeOf([2]int{}), "a list"},
		{reflect.TypeOf(struct{}{}), "an object"},
		{reflect.TypeOf(map[string]int{}), "an object"},
		{reflect.TypeOf(make(chan int)), "another kind of value"},
	} {
		if got := kindWords(tc.t); got != tc.want {
			t.Errorf("kindWords(%v) = %q, want %q", tc.t, got, tc.want)
		}
	}
	for v, want := range map[string]string{
		"string": "text", "number": "a number", "number 1.5": "a number", "number -3": "a number",
		"bool": "true or false", "array": "a list", "object": "an object", "null": "another kind of value",
	} {
		if got := valueWords(v); got != want {
			t.Errorf("valueWords(%q) = %q, want %q", v, got, want)
		}
	}
	for name, want := range map[string]bool{
		"database_url_fil": true, "size_limit": true, "dns_v2_file": true, "z": true, "_x": true,
		strings.Repeat("a", 64): true, strings.Repeat("a", 65): false,
		"": false, "2fa": false, "Database": false, "a-b": false, "a.b": false, "a:b": false, "a/b": false, "a b": false, "日本": false,
	} {
		if got := settingName(name); got != want {
			t.Errorf("settingName(%q) = %v, want %v", name, got, want)
		}
	}
}
