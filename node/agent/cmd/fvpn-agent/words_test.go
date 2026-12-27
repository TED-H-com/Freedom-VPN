package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/internal/agentstore"
)

// rawErrorText is library error text no line here may show.
var rawErrorText = []string{": no such file or directory", ": permission denied", ": is a directory", ": not a directory", "invalid character", "unexpected EOF", "json: cannot", "json: unknown", "agentstore:", "controlclient:", "watchdog:", "agent: "}

func noRawErrorText(t *testing.T, line string) {
	t.Helper()
	for _, raw := range rawErrorText {
		if strings.Contains(strings.TrimPrefix(line, "fvpn-agent: "), raw) {
			t.Fatalf("%q shows library error text %q", line, raw)
		}
	}
}

func TestAT07_RetirementSkipsOnlyAutomaticRun(t *testing.T) {
	open := func(string) (runEngine, error) { return nil, agent.ErrRetiring }
	args := []string{"-config", "test-only"}
	if runWithOpen(args, true, open) != 0 || runWithOpen(args, false, open) == 0 {
		t.Fatal("retirement must suppress daemon retries but refuse a manual step")
	}
	if runWithOpen(args, true, func(string) (runEngine, error) { return nil, fs.ErrPermission }) == 0 {
		t.Fatal("unrelated startup failure suppressed")
	}
}

// An enrollment code that cannot be read is named with its file and what is
// wrong with it. Nothing is sent to control, the configuration is not even
// read and the code itself is never printed.
func Test6_1_EnrollSaysWhyItCannotReadTheEnrollmentCode(t *testing.T) {
	dir := t.TempDir()
	const code = "fvpn-enroll-dGVzdC1vbmx5LXR3by1saW5lcy1vZi1jb2Rl"
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, []byte(body), 0o600))
		return p
	}
	config := filepath.Join(dir, "agent.json") // never written: the code is read first
	for _, tc := range []struct {
		path, why string
	}{
		{filepath.Join(dir, "missing.token"), "there is no file there"},
		{write("empty.token", " \n"), "it is empty"},
		{write("two.token", code+"\n"+code+"\n"), "it holds more than one line; the enrollment code is one line"},
		{dir, "it is a directory, not a file"},
	} {
		var stderr bytes.Buffer
		if got := enroll([]string{"-config", config, "-token-file", tc.path}, &stderr); got != 1 {
			t.Fatalf("%s: exit %d, want 1; stderr %q", tc.path, got, stderr.String())
		}
		want := "fvpn-agent: cannot read the enrollment code from " + tc.path + ": " + tc.why + ". Nothing was sent to control.\n"
		if stderr.String() != want {
			t.Fatalf("stderr %q, want %q", stderr.String(), want)
		}
		if strings.Contains(stderr.String(), code) {
			t.Fatal("stderr repeats the enrollment code")
		}
		noRawErrorText(t, stderr.String())
	}
	if got, want := tokenWords("-", agent.ErrTokenEmpty), "fvpn-agent: cannot read the enrollment code from standard input: it is empty. Nothing was sent to control."; got != want {
		t.Fatalf("stdin: %q, want %q", got, want)
	}
	if got, want := tokenWords("-", io.ErrClosedPipe), "fvpn-agent: cannot read the enrollment code from standard input: it cannot be read. Nothing was sent to control."; got != want {
		t.Fatalf("stdin read: %q, want %q", got, want)
	}
	const file = "/etc/vpn-node/enrollment.token"
	for err, why := range map[error]string{
		&fs.PathError{Op: "open", Path: file, Err: fs.ErrPermission}:                       "this user may not overwrite or remove it",
		&fs.PathError{Op: "write", Path: file, Err: errors.New("no space left on device")}: "it could not be overwritten and removed",
	} {
		want := "fvpn-agent: enrolled, but the enrollment code file at " + file + " is still there: " + why + ". Delete it so the code does not stay on the node."
		if got := neutralizeWords(file, err); got != want {
			t.Fatalf("neutralize: %q, want %q", got, want)
		}
	}
}

// A configuration the agent cannot use names the file and says what is
// wrong: a file that is not there, text that is not JSON, a setting with the
// wrong kind of value or an unknown name, and a value the agent refuses.
// A missing host_reserve_bps keeps its fixed line and exit 64.
func Test17_1_AgentConfigErrorsInWords(t *testing.T) {
	dir := t.TempDir()
	base := map[string]any{}
	raw, err := os.ReadFile(writeRunConfig(t, dir))
	must(t, err)
	must(t, json.Unmarshal(raw, &base))
	n := 0
	edited := func(edit func(map[string]any)) string {
		c := map[string]any{}
		for k, v := range base {
			c[k] = v
		}
		edit(c)
		b, err := json.Marshal(c)
		must(t, err)
		n++
		p := filepath.Join(dir, "edited-"+string(rune('a'+n))+".json")
		must(t, os.WriteFile(p, b, 0o600))
		return p
	}
	text := func(name, body string) string {
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, []byte(body), 0o600))
		return p
	}
	datapath := func(snat string) map[string]any {
		return map[string]any{"member_ingress": "fv-fh", "uplink": "fv-ih", "snat": snat}
	}
	for _, tc := range []struct {
		path, why string
	}{
		{filepath.Join(dir, "missing.json"), "there is no file there"},
		{dir, "it is a directory, not a file"},
		{text("empty.json", "\n"), "it is empty"},
		{text("cut.json", `{"state_dir": `), "it ends before its JSON object does"},
		{text("broken.json", `{"state_dir" 1}`), "it is not valid JSON (at byte 14)"},
		{text("list.json", `[]`), "it must hold one JSON object"},
		{edited(func(c map[string]any) { c["enrollment_token"] = "x" }), `it names a setting this agent does not know ("enrollment_token")`},
		{edited(func(c map[string]any) { c["host_reserve_bps"] = "lots" }), "host_reserve_bps must be a whole number of 0 or more, not text"},
		{edited(func(c map[string]any) { c["host_reserve_bps"] = -5 }), "host_reserve_bps must be a whole number of 0 or more, not -5"},
		{edited(func(c map[string]any) { c["datapath"] = map[string]any{"snat": 5} }), "datapath.snat must be text in quotes, not a number"},
		{edited(func(c map[string]any) { delete(c, "control_url"); delete(c, "trust_bundle") }), "control_url and trust_bundle are not set"},
		{edited(func(c map[string]any) { c["server_ca_file"] = "" }), "server_ca_file is not set"},
		{edited(func(c map[string]any) { c["datapath"] = datapath("2001:db8::1") }), "datapath.snat must be an IPv4 address"},
		{edited(func(c map[string]any) { c["host_v4"] = []string{"192.0.2.1/33"} }), `host_v4 holds "192.0.2.1/33", which is not an address prefix such as 192.0.2.0/24`},
		{edited(func(c map[string]any) { c["agent_release"] = "latest" }), "agent_release must be a pinned version"},
	} {
		code, out, errOut := runStatus(t, "-config", tc.path)
		want := "fvpn-agent: cannot use the configuration at " + tc.path + ": " + tc.why + ".\n"
		if code != 1 || out != "" || errOut != want {
			t.Fatalf("code %d out %q\nerr  %q\nwant %q", code, out, errOut, want)
		}
		noRawErrorText(t, errOut)
	}
	noReserve := edited(func(c map[string]any) { delete(c, "host_reserve_bps") })
	if code, _, errOut := runStatus(t, "-config", noReserve); code != agent.ExitUsage || errOut != hostReserveLine+"\n" {
		t.Fatalf("no reserve: %d %q", code, errOut)
	}
}

// startRig is a configuration whose files the agent can start with, so
// each case breaks one of them.
type startRig struct {
	t   *testing.T
	dir string
	cfg map[string]any
}

func newStartRig(t *testing.T) *startRig {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	srv.Close()
	dir := t.TempDir()
	cfg := map[string]any{}
	raw, err := os.ReadFile(writeRunConfig(t, dir))
	must(t, err)
	must(t, json.Unmarshal(raw, &cfg))
	r := &startRig{t: t, dir: dir, cfg: cfg}
	cfg["boot_id_file"] = r.file("boot_id", uuid.Must(uuid.NewV7()).String()+"\n")
	cfg["trust_bundle"] = r.file("trust.json", string(nodeTrustJSON(t)))
	cfg["server_ca_file"] = r.file("ca.pem", string(ca))
	cfg["current_release_path"] = filepath.Join(dir, "no-current-release")
	return r
}

func (r *startRig) file(name, body string) string {
	p := filepath.Join(r.dir, name)
	must(r.t, os.WriteFile(p, []byte(body), 0o600))
	return p
}

// start writes the configuration with one change and opens the agent as
// run, step and enroll do. It returns the failure line and the step named.
func (r *startRig) start(name string, edit func(map[string]any)) (string, string) {
	r.t.Helper()
	c := map[string]any{"state_dir": filepath.Join(r.dir, name, "state")}
	for k, v := range r.cfg {
		if k != "state_dir" {
			c[k] = v
		}
	}
	edit(c)
	b, err := json.Marshal(c)
	must(r.t, err)
	path := r.file(name+".json", string(b))
	eng, err := open(path)
	if err == nil {
		_ = eng.Close()
		r.t.Fatalf("%s: the agent started", name)
	}
	var stderr bytes.Buffer
	if code := openFailed(&stderr, err); code != 1 {
		r.t.Fatalf("%s: exit %d, want 1", name, code)
	}
	step := ""
	var se *agent.StartError
	if errors.As(err, &se) {
		step = se.Step
	}
	return stderr.String(), step
}

// A file or setting the agent cannot start with is named with its path and
// what is wrong, never with the library's error text.
func Test17_1_AgentStartFailuresInWords(t *testing.T) {
	r := newStartRig(t)
	notDir := r.file("not-a-directory", "")
	newer := filepath.Join(r.dir, "newer")
	s, err := agentstore.Open(filepath.Join(newer, "agent.db"))
	must(t, err)
	must(t, s.Close())
	db, err := sql.Open("sqlite", "file:"+filepath.Join(newer, "agent.db"))
	must(t, err)
	_, err = db.Exec(`PRAGMA user_version = 99`)
	must(t, err)
	must(t, db.Close())
	notRelease := filepath.Join(r.dir, "not-a-release-id")
	must(t, os.MkdirAll(notRelease, 0o700))

	for _, tc := range []struct {
		name, step, want string
		edit             func(map[string]any)
	}{
		{"no-boot-id", agent.StartBootID, "cannot read this boot's id from " + filepath.Join(r.dir, "missing-boot-id") + ": there is no file there",
			func(c map[string]any) { c["boot_id_file"] = filepath.Join(r.dir, "missing-boot-id") }},
		{"bad-boot-id", agent.StartBootID, "the boot id at " + r.file("bad-boot-id", "not-a-boot-id\n") + " is not a UUID",
			func(c map[string]any) { c["boot_id_file"] = filepath.Join(r.dir, "bad-boot-id") }},
		{"no-trust", agent.StartTrustBundle, "cannot read the node trust bundle at " + filepath.Join(r.dir, "missing.json") + " (trust_bundle): there is no file there",
			func(c map[string]any) { c["trust_bundle"] = filepath.Join(r.dir, "missing.json") }},
		{"bad-trust", agent.StartTrustBundle, "the file at " + r.file("bad-trust.json", "this is not a trust bundle") + " (trust_bundle) is not a node trust bundle this agent can read",
			func(c map[string]any) { c["trust_bundle"] = filepath.Join(r.dir, "bad-trust.json") }},
		{"state-under-file", agent.StartDatabase, "cannot open or prepare the agent database at " + filepath.Join(notDir, "state", "agent.db"),
			func(c map[string]any) { c["state_dir"] = filepath.Join(notDir, "state") }},
		{"newer-database", agent.StartDatabase, "the agent database at " + filepath.Join(newer, "agent.db") + " was written by a newer agent release, so this release will not open it",
			func(c map[string]any) { c["state_dir"] = newer }},
		{"no-ca", agent.StartServerCA, "cannot read the control server's CA at " + filepath.Join(r.dir, "missing.pem") + " (server_ca_file): there is no file there",
			func(c map[string]any) { c["server_ca_file"] = filepath.Join(r.dir, "missing.pem") }},
		{"empty-ca", agent.StartServerCA, "the file at " + r.file("text.pem", "not a certificate\n") + " (server_ca_file) holds no PEM certificate",
			func(c map[string]any) { c["server_ca_file"] = filepath.Join(r.dir, "text.pem") }},
		{"ftp-control", agent.StartControlURL, "control_url is not an absolute https or http address",
			func(c map[string]any) { c["control_url"] = "ftp://control.example.invalid" }},
		{"not-a-release", agent.StartRelease, "will not start: this program is not the release that " + notRelease + " and the updater's journal name as current. `fvpn-updater status -text` says which release the journal records",
			func(c map[string]any) { c["current_release_path"] = notRelease }},
		{"timing", "", "cannot start: heartbeat_seconds is out of range",
			func(c map[string]any) { c["heartbeat_seconds"] = 1e10 }},
	} {
		line, step := r.start(tc.name, tc.edit)
		if want := "fvpn-agent: " + tc.want + ".\n"; line != want {
			t.Fatalf("%s:\n got  %q\n want %q", tc.name, line, want)
		}
		if step != tc.step {
			t.Fatalf("%s: step %q, want %q", tc.name, step, tc.step)
		}
		noRawErrorText(t, line)
	}
}

// fvpn-agent status names why it cannot read the agent database.
func Test17_1_AgentStatusSaysWhyTheDatabaseCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeRunConfig(t, dir)
	s, path := openAgentDB(t, dir)
	must(t, s.Close())
	db, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	_, err = db.Exec(`PRAGMA user_version = 99`)
	must(t, err)
	must(t, db.Close())
	code, out, errOut := runStatus(t, "-config", cfgPath)
	want := "fvpn-agent: cannot read the agent database at " + path + ": it was written by a newer agent release, so this release will not read it.\n"
	if code != 1 || out != "" || errOut != want {
		t.Fatalf("newer: %d %q\n%q\nwant %q", code, out, errOut, want)
	}
	if got := databaseWords(&fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission}); got != "this user may not read it" {
		t.Fatalf("permission: %q", got)
	}
}
