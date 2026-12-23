package main

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
)

func TestAT28_BoundaryServiceNotice(t *testing.T) {
	if os.Getenv("FVPN_TEST_ONLY_SERVICE_CHILD") == "1" {
		os.Args = os.Args[:1]
		main()
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAT28_BoundaryServiceNotice$")
	cmd.Env = append(os.Environ(), "FVPN_TEST_ONLY_SERVICE_CHILD=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	const want = "TEST ONLY. This service uses simulated data and credentials from the isolated E2E stack.\n" +
		"fvpn-e2e-idp: cert, key and secret files are required\n"
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 2 || len(out) != 0 || stderr.String() != want {
		t.Fatalf("%v stdout=%q stderr=%q, want %q", err, out, &stderr, want)
	}
}
