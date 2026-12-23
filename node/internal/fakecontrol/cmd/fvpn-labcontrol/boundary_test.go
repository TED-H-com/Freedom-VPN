package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestENR02_LabControlRefusesNonLabSettings(t *testing.T) {
	for _, tc := range []struct{ dir, admin, setting string }{
		{"", "127.0.0.1:9091", "-dir"},
		{t.TempDir(), "127.0.0.1:9091", "-dir"},
		{"/scratch/w2", "0.0.0.0:9091", "-admin"},
	} {
		if err := checkLab(tc.dir, tc.admin); err == nil || !strings.Contains(err.Error(), tc.setting) || !strings.Contains(err.Error(), "TEST ONLY") {
			t.Fatalf("wrong refusal: %v", err)
		}
	}
	dir := t.TempDir()
	original := filepath.Join(t.TempDir(), "trust.json")
	if err := os.WriteFile(original, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(original, filepath.Join(dir, "trust.json")); err != nil {
		t.Fatal(err)
	}
	if err := writeFixture(dir, "trust.json", []byte("TEST ONLY"), 0600); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(original); err != nil || string(b) != "unchanged" {
		t.Fatal("fixture followed link")
	}
}
