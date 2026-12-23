package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestENR02_BoundaryTestMode(t *testing.T) {
	if os.Getenv("FVPN_TEST_ONLY_AGENT_CHILD") == "1" {
		os.Args = append(os.Args[:1], flag.Args()...)
		main()
		return
	}
	dir := t.TempDir()
	path := writeRunConfig(t, dir)
	raw, err := os.ReadFile(path)
	must(t, err)
	var cfg map[string]any
	must(t, json.Unmarshal(raw, &cfg))
	// Stop at the first startup read, before enrollment or any system work.
	boot := filepath.Join(dir, "missing-boot-id")
	cfg["boot_id_file"] = boot
	const notice = "TEST ONLY. test_mode requires isolated state_dir, identity_dir, journal_dir and test_timing_path.\n"
	failure := "fvpn-agent: cannot read this boot's id from " + boot + ": there is no file there.\n"
	for _, tc := range []struct {
		enabled bool
		reserve int
		exit    int
		want    string
	}{
		{false, 1000000, 1, failure},
		{true, 1000000, 1, notice + failure},
		{true, 0, 64, hostReserveLine + "\n"},
	} {
		cfg["test_mode"], cfg["host_reserve_bps"] = tc.enabled, tc.reserve
		raw, err := json.Marshal(cfg)
		must(t, err)
		must(t, os.WriteFile(path, raw, 0600))
		for _, name := range []string{"enroll", "run", "step"} {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestENR02_BoundaryTestMode$", "--", name, "-config", path)
			cmd.Env = append(os.Environ(), "FVPN_TEST_ONLY_AGENT_CHILD=1")
			if name == "enroll" {
				cmd.Args = append(cmd.Args, "-token-file", "-")
				cmd.Stdin = strings.NewReader("TEST ONLY\n")
			}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.exit || len(out) != 0 || stderr.String() != tc.want {
				t.Fatalf("%s test_mode=%t: %v stdout=%q stderr=%q, want %q", name, tc.enabled, err, out, &stderr, tc.want)
			}
		}
	}
}
