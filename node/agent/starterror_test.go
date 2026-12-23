package agent

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// An enrollment code file that holds nothing, or more than one line, is
// named as such so fvpn-agent can say which; the code is never in the error.
func Test6_1_ReadTokenNamesWhatIsWrongWithTheCode(t *testing.T) {
	dir := t.TempDir()
	const code = "fvpn-enroll-dGVzdC1vbmx5LXR3by1saW5lcw"
	for body, want := range map[string]error{
		"":                       ErrTokenEmpty,
		" \n\t\n":                ErrTokenEmpty,
		code + "\n" + code:       ErrTokenLines,
		code + "\r\n" + code:     ErrTokenLines,
		"\n" + code + "\nmore\n": ErrTokenLines,
	} {
		path := filepath.Join(dir, "token")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := ReadToken(path)
		if !errors.Is(err, want) || got != "" {
			t.Fatalf("%q: %q %v, want %v", body, got, err, want)
		}
	}
	if _, err := ReadToken(filepath.Join(dir, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
}

// Start names the step that failed and the file it read; the error text is
// the underlying error's, unchanged.
func Test17_1_StartNamesTheStepThatFailed(t *testing.T) {
	cfg := Config{BootIDFile: filepath.Join(t.TempDir(), "boot_id")}
	_, err := Start(Options{Config: cfg})
	var se *StartError
	if !errors.As(err, &se) || se.Step != StartBootID || se.Path != cfg.BootIDFile || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing boot id: %#v", err)
	}
	if err.Error() != se.Err.Error() {
		t.Fatalf("text %q changed from %q", err.Error(), se.Err.Error())
	}
}

// Required settings that are empty are named, in name order.
func Test17_1_LoadConfigNamesEmptyRequiredSettings(t *testing.T) {
	for in, want := range map[[3]string]string{
		{"", "ca.pem", "trust.json"}:   "agent: control_url is not set",
		{"https://c", "", ""}:          "agent: server_ca_file and trust_bundle are not set",
		{"", "", ""}:                   "agent: control_url, server_ca_file and trust_bundle are not set",
		{"https://c", "ca.pem", "t.j"}: "",
	} {
		err := requireSet(map[string]string{"control_url": in[0], "server_ca_file": in[1], "trust_bundle": in[2]})
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Fatalf("%q: %q, want %q", in, got, want)
		}
	}
}
