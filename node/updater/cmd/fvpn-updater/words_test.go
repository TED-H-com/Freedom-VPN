package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/google/uuid"
)

// rawErrorText is library and package error text that must not reach an
// operator in place of words.
var rawErrorText = []string{
	": no such file or directory", ": permission denied", ": is a directory", ": not a directory",
	"invalid character", "unexpected EOF", "json: cannot", "json: unknown", "updater: ", "updatejournal: ", "invalid UUID",
	"tls: ", "x509: ", "SQL logic error", "file is not a database",
}

func noRawErrorText(t *testing.T, line string) {
	t.Helper()
	body := strings.TrimPrefix(line, "fvpn-updater: ")
	for _, raw := range rawErrorText {
		if strings.Contains(body, raw) {
			t.Errorf("line %q carries raw error text %q", line, raw)
		}
	}
}

// wordsRig is a configuration that loads and builds an engine. Each case
// changes one part of it.
type wordsRig struct {
	root, cfgPath, trust string
	cfg                  map[string]any
}

func newWordsRig(t *testing.T) *wordsRig {
	t.Helper()
	root := t.TempDir()
	trust := filepath.Join(root, "trust.json")
	writeCLITrust(t, trust)
	lay := updater.Layout{
		Releases: filepath.Join(root, "opt", "releases"),
		Current:  filepath.Join(root, "opt", "current"),
		Identity: filepath.Join(root, "var", "identity"),
		State:    filepath.Join(root, "var", "state"),
		Journal:  filepath.Join(root, "var", "journal"),
		Lock:     filepath.Join(root, "var", "update.lock"),
		Staging:  filepath.Join(root, "var", "staging"),
		Trust:    trust,
	}
	cfgPath := filepath.Join(root, "updater.json")
	writeCLIConfig(t, cfgPath, lay, trust, filepath.Join(root, "desired-state.json"), uuid.Must(uuid.NewV7()))
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	r := &wordsRig{root: root, cfgPath: cfgPath, trust: trust}
	if err := json.Unmarshal(raw, &r.cfg); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *wordsRig) write(t *testing.T) {
	t.Helper()
	b, err := json.Marshal(r.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.cfgPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *wordsRig) file(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(r.root, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (r *wordsRig) run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	if out.Len() != 0 {
		t.Errorf("stdout %q", &out)
	}
	return code, errb.String()
}

func Test17_1_UpdaterConfigErrorsInWords(t *testing.T) {
	cases := []struct {
		name string
		// edit changes the rig and returns the configuration path to use.
		edit func(t *testing.T, r *wordsRig) string
		want string
	}{
		{"missing", func(t *testing.T, r *wordsRig) string { return filepath.Join(r.root, "missing.json") },
			"there is no file there"},
		{"directory", func(t *testing.T, r *wordsRig) string { return r.root }, "it is a directory, not a file"},
		{"empty", func(t *testing.T, r *wordsRig) string { return r.file(t, "c.json", "") }, "it is empty"},
		{"truncated", func(t *testing.T, r *wordsRig) string { return r.file(t, "c.json", `{"node_id"`) },
			"it ends before its JSON object does"},
		{"broken", func(t *testing.T, r *wordsRig) string { return r.file(t, "c.json", `{"node_id" 1}`) },
			"it is not valid JSON (at byte 12)"},
		{"two values", func(t *testing.T, r *wordsRig) string {
			raw, err := os.ReadFile(r.cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			return r.file(t, "c.json", string(raw)+"\n{}")
		}, "it holds more than one JSON value"},
		{"not an object", func(t *testing.T, r *wordsRig) string { return r.file(t, "c.json", "[]") },
			"it must hold one JSON object"},
		{"text setting holds a number", func(t *testing.T, r *wordsRig) string {
			r.cfg["release_trust"] = 5
			r.write(t)
			return r.cfgPath
		}, "release_trust must be text in quotes, not a number"},
		{"id holds a number", func(t *testing.T, r *wordsRig) string {
			r.cfg["node_id"] = -7
			r.write(t)
			return r.cfgPath
		}, "node_id must be text in quotes, not a number"},
		{"flag holds text", func(t *testing.T, r *wordsRig) string {
			r.cfg["revoked"] = "yes"
			r.write(t)
			return r.cfgPath
		}, "revoked must be true or false, not text"},
		{"nested setting", func(t *testing.T, r *wordsRig) string {
			r.cfg["platform"].(map[string]any)["os_id"] = true
			r.write(t)
			return r.cfgPath
		}, "platform.os_id must be text in quotes, not true or false"},
		{"id is not a UUID", func(t *testing.T, r *wordsRig) string {
			r.cfg["incarnation_id"] = "not-an-id"
			r.write(t)
			return r.cfgPath
		}, "node_id, incarnation_id, boot_id or revoked_release_ids holds something that is not a UUID"},
		{"unknown setting", func(t *testing.T, r *wordsRig) string {
			r.cfg["colour"] = "blue"
			r.write(t)
			return r.cfgPath
		}, `it names a setting this updater does not know ("colour")`},
		{"unknown setting not repeated", func(t *testing.T, r *wordsRig) string {
			r.cfg["192.0.2.7"] = 1
			r.write(t)
			return r.cfgPath
		}, "it names a setting this updater does not know"},
		{"ids not set", func(t *testing.T, r *wordsRig) string {
			delete(r.cfg, "node_id")
			delete(r.cfg, "incarnation_id")
			r.write(t)
			return r.cfgPath
		}, "node_id and incarnation_id are not set"},
		{"platform incomplete", func(t *testing.T, r *wordsRig) string {
			p := r.cfg["platform"].(map[string]any)
			delete(p, "os_version")
			p["architecture"] = ""
			r.write(t)
			return r.cfgPath
		}, "platform.os_version and platform.architecture are not set"},
		{"files not set", func(t *testing.T, r *wordsRig) string {
			delete(r.cfg, "release_trust")
			delete(r.cfg, "desired_state")
			delete(r.cfg, "meter_checkpoint")
			r.write(t)
			return r.cfgPath
		}, "release_trust, desired_state and meter_checkpoint are not set"},
		{"meter wait", func(t *testing.T, r *wordsRig) string {
			r.cfg["meter_checkpoint_wait_ms"] = 400000
			r.write(t)
			return r.cfgPath
		}, "meter_checkpoint_wait_ms must be a whole number from 0 to 300000"},
		{"origin", func(t *testing.T, r *wordsRig) string {
			r.cfg["allowed_artifact_origins"] = []string{"https://example.com/releases"}
			r.write(t)
			return r.cfgPath
		}, "each allowed_artifact_origins entry must be scheme://host or scheme://host:port, with nothing after it"},
		{"probe", func(t *testing.T, r *wordsRig) string {
			r.cfg["probe_peer"] = map[string]any{"peer_id": "probe", "source_v4": "192.0.2.9"}
			r.write(t)
			return r.cfgPath
		}, "probe_peer is incomplete or malformed: it needs a peer_id, an IPv4 source_v4 and one to four destinations, each with an IPv4 addr_v4, a port and a proto of tcp or udp"},
		{"mtls pair", func(t *testing.T, r *wordsRig) string {
			r.cfg["mtls_cert"] = filepath.Join(r.root, "node.crt")
			r.write(t)
			return r.cfgPath
		}, "mtls_cert and mtls_key must both be set, or both left empty"},
		{"result url scheme", func(t *testing.T, r *wordsRig) string {
			r.cfg["result_url"] = "http://control.example.com/api/v1/agent/update-results"
			r.write(t)
			return r.cfgPath
		}, "result_url must start with https://"},
		{"result url address", func(t *testing.T, r *wordsRig) string {
			r.cfg["result_url"] = "https://100.64.0.1/api/v1/agent/update-results"
			r.write(t)
			return r.cfgPath
		}, "result_url names a private, shared or link-local address that the updater may not send to"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newWordsRig(t)
			path := tc.edit(t, r)
			code, got := r.run(t, "run", "-config", path)
			want := "fvpn-updater: cannot use the configuration at " + path + ": " + tc.want + ".\n"
			if code != 1 || got != want {
				t.Fatalf("exit %d\n got %q\nwant %q", code, got, want)
			}
			noRawErrorText(t, got)
			if strings.Contains(got, "192.0.2.") || strings.Contains(got, "not-an-id") || strings.Contains(got, "blue") {
				t.Fatalf("line repeats a value from the file: %q", got)
			}
		})
	}
}

func Test17_1_UpdaterNamesTheFileASettingNames(t *testing.T) {
	cases := []struct {
		name string
		edit func(t *testing.T, r *wordsRig) string // returns the expected line
	}{
		{"release trust missing", func(t *testing.T, r *wordsRig) string {
			p := filepath.Join(r.root, "release-trust.json")
			r.cfg["release_trust"] = p
			return "cannot read the release trust bundle at " + p + " (release_trust): there is no file there"
		}},
		{"desired trust not a bundle", func(t *testing.T, r *wordsRig) string {
			p := r.file(t, "desired-trust.json", "not a trust bundle")
			r.cfg["desired_trust"] = p
			return "the file at " + p + " (desired_trust) is not a node trust bundle this updater can read"
		}},
		{"client certificate missing", func(t *testing.T, r *wordsRig) string {
			c, k := filepath.Join(r.root, "node.crt"), filepath.Join(r.root, "node.key")
			r.cfg["mtls_cert"], r.cfg["mtls_key"] = c, k
			return "cannot read the client certificate at " + c + " (mtls_cert): there is no file there"
		}},
		{"client key missing", func(t *testing.T, r *wordsRig) string {
			c, k := r.file(t, "node.crt", "not a certificate"), filepath.Join(r.root, "node.key")
			r.cfg["mtls_cert"], r.cfg["mtls_key"] = c, k
			return "cannot read the client key at " + k + " (mtls_key): there is no file there"
		}},
		{"client pair not PEM", func(t *testing.T, r *wordsRig) string {
			c, k := r.file(t, "node.crt", "not a certificate"), r.file(t, "node.key", "not a key")
			r.cfg["mtls_cert"], r.cfg["mtls_key"] = c, k
			return "the files at " + c + " (mtls_cert) and " + k + " (mtls_key) are not a PEM certificate and its matching private key"
		}},
		{"server CA missing", func(t *testing.T, r *wordsRig) string {
			p := filepath.Join(r.root, "ca.pem")
			r.cfg["mtls_ca"] = p
			return "cannot read the control server's CA at " + p + " (mtls_ca): there is no file there"
		}},
		{"server CA holds no certificate", func(t *testing.T, r *wordsRig) string {
			p := r.file(t, "ca.pem", "not a certificate")
			r.cfg["mtls_ca"] = p
			return "the file at " + p + " (mtls_ca) holds no PEM certificate"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newWordsRig(t)
			want := "fvpn-updater: " + tc.edit(t, r) + ".\n"
			r.write(t)
			for _, cmd := range []string{"run", "recover"} {
				code, got := r.run(t, cmd, "-config", r.cfgPath)
				if code != 1 || got != want {
					t.Fatalf("%s: exit %d\n got %q\nwant %q", cmd, code, got, want)
				}
				noRawErrorText(t, got)
			}
			if _, err := os.Stat(filepath.Join(r.root, "var", "journal")); !os.IsNotExist(err) {
				t.Fatalf("a refused start created the journal directory: %v", err)
			}
		})
	}
}

func Test17_1_UpdaterFlushSaysItNeedsResultURL(t *testing.T) {
	r := newWordsRig(t)
	code, got := r.run(t, "flush", "-config", r.cfgPath)
	want := "fvpn-updater: flush sends results to control, and the configuration at " + r.cfgPath + " has no result_url.\n"
	if code != 1 || got != want {
		t.Fatalf("exit %d\n got %q\nwant %q", code, got, want)
	}
}

func Test17_1_UpdaterStatusSaysWhyTheJournalCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	j, err := updatejournal.Open(filepath.Join(dir, "good"), updatejournal.Options{})
	if err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(j.Dir(), updatejournal.FileName)
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	file := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	newer := filepath.Join(dir, "newer.db")
	db, err := sql.Open("sqlite", newer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE meta (k TEXT); PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.db")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, path, want string
	}{
		{"missing", filepath.Join(dir, "missing", updatejournal.FileName), "there is no file there"},
		{"directory", dir, "it is not a regular file"},
		{"symbolic link", link, "it is not a regular file"},
		{"part of the path is a file", filepath.Join(good, updatejournal.FileName), "part of its path is a file, not a directory"},
		{"empty", file("empty.db", ""), "it is not an update journal (it has no journal schema)"},
		{"not a database", file("text.db", strings.Repeat("not a database\n", 20)), "it is not an update journal this release can read"},
		{"newer", newer, "it was written by a newer updater release, so this release will not read it"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, text := range [][]string{nil, {"-text"}} {
				var out, errb bytes.Buffer
				args := append([]string{"status", "-journal", tc.path}, text...)
				code := run(args, &out, &errb)
				want := "fvpn-updater: cannot read the update journal at " + tc.path + ": " + tc.want + ".\n"
				if code != 1 || out.Len() != 0 || errb.String() != want {
					t.Fatalf("%v: exit %d stdout %q\n got %q\nwant %q", args, code, &out, &errb, want)
				}
				noRawErrorText(t, errb.String())
			}
		})
	}
	if os.Geteuid() != 0 {
		locked := file("locked.db", "")
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		var out, errb bytes.Buffer
		if code := run([]string{"status", "-journal", locked}, &out, &errb); code != 1 ||
			errb.String() != "fvpn-updater: cannot read the update journal at "+locked+": this user may not read it.\n" {
			t.Fatalf("unreadable journal: exit %d %q", code, &errb)
		}
	}
	r := newWordsRig(t)
	r.cfg["layout"].(map[string]any)["journal"] = filepath.Join(dir, "missing")
	delete(r.cfg, "node_id")
	r.write(t)
	code, got := r.run(t, "status", "-config", r.cfgPath)
	if want := "fvpn-updater: cannot use the configuration at " + r.cfgPath + ": node_id is not set.\n"; code != 1 || got != want {
		t.Fatalf("status -config: exit %d\n got %q\nwant %q", code, got, want)
	}
}

func Test17_1_UpdaterProbeAndBootWordsNameNoValue(t *testing.T) {
	for reason, want := range map[string]string{
		"denied_destination":             "a probe_peer destination is in a range that members may never reach",
		"node_source":                    "probe_peer's source_v4 is one of this node's own addresses",
		"node_destination":               "a probe_peer destination is one of this node's own addresses",
		"control_destination":            "a probe_peer destination is the control server",
		"resolver_destination":           "a probe_peer destination is one of the DNS resolvers the agent uses",
		"agent_config_unavailable":       "probe_peer is checked against the agent configuration (agent_config), and that file cannot be read",
		"node_addresses_unavailable":     "probe_peer is checked against this node's own addresses, and they cannot be listed",
		"control_addresses_unavailable":  "probe_peer is checked against the control server's addresses, and they cannot be looked up",
		"resolver_addresses_unavailable": "probe_peer is checked against the DNS resolvers' addresses, and they cannot be looked up",
		"":                               "probe_peer is not a probe this updater accepts",
	} {
		if got := probeWords(reason); got != want {
			t.Errorf("%q: got %q want %q", reason, got, want)
		}
	}
	if got := configWords(updater.ErrBootIDRequired); got != "this boot's id cannot be read from the kernel and boot_id is not set" {
		t.Errorf("boot id: %q", got)
	}
	for detail, want := range map[string]string{
		"artifact url":          "result_url is not an absolute https address",
		"artifact url host":     "result_url names a cloud metadata address, which the updater never contacts",
		"artifact url loopback": "result_url names a loopback address, which only the TEST ONLY allow_loopback setting permits",
	} {
		if got := resultURLWords(detail); got != want {
			t.Errorf("%q: got %q want %q", detail, got, want)
		}
	}
}
