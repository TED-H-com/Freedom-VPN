package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestAT30_SweepRequiresTestDatabase(t *testing.T) {
	if os.Getenv("FVPN_SWEEP_TEST_CHILD") == "1" {
		t.Setenv("FVPN_TEST_DATABASE_URL", "")
		os.Exit(run())
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestAT30_SweepRequiresTestDatabase$")
	cmd.Env = []string{"FVPN_SWEEP_TEST_CHILD=1", "FVPN_DATABASE_URL=unused"}
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 2 || !strings.Contains(string(out), "TEST ONLY") || !strings.Contains(string(out), "FVPN_TEST_DATABASE_URL is required") {
		t.Fatalf("%v: %s", err, out)
	}
}
