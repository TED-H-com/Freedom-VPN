package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDNS01_BootstrapConfinesCredentials(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("FVPN_NETLAB", "")
	const state = "deploy/dev/adguard/.state"
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	reject := func(dir string) {
		t.Helper()
		if err := run(dir, "upstream:5353"); err == nil || !strings.Contains(err.Error(), "--state-dir") {
			t.Fatalf("unexpected result: %v", err)
		}
	}
	other := t.TempDir()
	reject(other)
	cred := filepath.Join(state, "credentials.json")
	if err := os.Symlink(filepath.Join(other, "credentials.json"), cred); err != nil {
		t.Fatal(err)
	}
	reject(state)
	if err := os.Remove(cred); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cred, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	reject(state)
	if err := os.Remove(cred); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := run(state, "upstream:5353"); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FVPN_NETLAB", "1")
	if err := checkState(other); err != nil {
		t.Fatal(err)
	}
	reject(filepath.Join(state, "resolver1"))
}
