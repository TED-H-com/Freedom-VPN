package main

import (
	"bytes"
	"log/slog"
	"os"
	"os/exec"
	"testing"
)

func TestAT28_BoundaryServiceNotice(t *testing.T) {
	if os.Getenv("FVPN_TEST_ONLY_SERVICE_CHILD") == "1" {
		os.Args = []string{os.Args[0], "-fixture-command=invalid"}
		if err := run(slog.New(slog.DiscardHandler)); err == nil || err.Error() != "unknown fixture command" {
			t.Fatalf("fixture command: %v", err)
		}
		os.Exit(0)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAT28_BoundaryServiceNotice$")
	cmd.Env = append(os.Environ(), "FVPN_TEST_ONLY_SERVICE_CHILD=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	const want = "TEST ONLY. This service uses simulated data and credentials from the isolated E2E stack.\n"
	if err != nil || len(out) != 0 || stderr.String() != want {
		t.Fatalf("%v stdout=%q stderr=%q, want %q", err, out, &stderr, want)
	}
}
