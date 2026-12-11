package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRun_ValidationErrors(t *testing.T) {
	var buf bytes.Buffer
	if err := Run(context.Background(), nil, nil, &buf); err == nil {
		t.Fatalf("expected error for missing subcommand")
	}
	if err := Run(context.Background(), nil, []string{"unknown"}, &buf); err == nil || !strings.Contains(err.Error(), "unknown subcommand") {
		t.Fatalf("expected unknown subcommand error, got %v", err)
	}
}

// TestRun_CompleteRecoveryFlagErrors rejects a negative --wait and a blank
// --skip-catch-up reason before touching the ledger.
func TestRun_CompleteRecoveryFlagErrors(t *testing.T) {
	var buf bytes.Buffer
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"complete-recovery", "--actor", "ops-admin", "--wait", "-1s"}, "--wait must not be negative"},
		{[]string{"complete-recovery", "--actor", "ops-admin", "--skip-catch-up", " "}, "--skip-catch-up needs a non-blank reason"},
		{[]string{"complete-recovery", "--actor", "ops-admin", "--skip-catch-up="}, "--skip-catch-up needs a non-blank reason"},
	} {
		if err := Run(context.Background(), nil, tc.args, &buf); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Run %q: error %v, want %q", tc.args, err, tc.want)
		}
	}
	if buf.Len() != 0 {
		t.Fatalf("flag errors wrote output: %q", buf.String())
	}
}
