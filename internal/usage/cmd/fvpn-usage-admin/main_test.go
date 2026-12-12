package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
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

// TestRun_CompleteRecoveryFlagErrors rejects a negative --wait, a blank
// --skip-catch-up reason, an accepted node that is not an ID or has no reason,
// a reason with no node, and stray arguments, before touching the ledger.
func TestRun_CompleteRecoveryFlagErrors(t *testing.T) {
	var buf bytes.Buffer
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"complete-recovery", "--actor", "ops-admin", "--wait", "-1s"}, "--wait must not be negative"},
		{[]string{"complete-recovery", "--actor", "ops-admin", "--skip-catch-up", " "}, "--skip-catch-up needs a non-blank reason"},
		{[]string{"complete-recovery", "--actor", "ops-admin", "--skip-catch-up="}, "--skip-catch-up needs a non-blank reason"},
		{[]string{"complete-recovery", "--actor", "ops-admin", "--accept-waiting-node", "exit-2"}, "invalid node ID"},
		{[]string{"complete-recovery", "--actor", "ops-admin", "--accept-waiting-node", "6f0f3b2e-8d1c-4b7a-9e55-0c6a2b9d4e11"},
			"--accept-waiting-node needs --accept-waiting-reason"},
		{[]string{"complete-recovery", "--actor", "ops-admin", "--accept-waiting-node", "6f0f3b2e-8d1c-4b7a-9e55-0c6a2b9d4e11",
			"--accept-waiting-reason", " "}, "--accept-waiting-node needs --accept-waiting-reason"},
		{[]string{"complete-recovery", "--actor", "ops-admin", "--accept-waiting-reason", "node replaced"},
			"--accept-waiting-reason needs at least one --accept-waiting-node"},
		{[]string{"complete-recovery", "--actor", "ops-admin", "now"}, "unexpected argument"},
	} {
		if err := Run(context.Background(), nil, tc.args, &buf); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Run %q: error %v, want %q", tc.args, err, tc.want)
		}
	}
	if buf.Len() != 0 {
		t.Fatalf("flag errors wrote output: %q", buf.String())
	}
}

// TestRun_WorkerHoldFlagErrors rejects a hold without an actor or reason, a
// release without an actor, and stray arguments, before touching the database.
func TestRun_WorkerHoldFlagErrors(t *testing.T) {
	var buf bytes.Buffer
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"hold-worker", "--reason", "restore"}, "actor is required"},
		{[]string{"hold-worker", "--actor", "ops-admin"}, "reason is required"},
		{[]string{"hold-worker", "--actor", "ops-admin", "--reason", " "}, "reason is required"},
		{[]string{"hold-worker", "--actor", "ops-admin", "--reason", "restore", "extra"}, "unexpected argument"},
		{[]string{"release-worker"}, "actor is required"},
		{[]string{"release-worker", "--actor", "ops-admin", "now"}, "unexpected argument"},
		{[]string{"hold-worker", "--nope"}, "flag provided but not defined"},
	} {
		if err := Run(context.Background(), nil, tc.args, &buf); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Run %q: error %v, want %q", tc.args, err, tc.want)
		}
	}
	if buf.Len() != 0 {
		t.Fatalf("flag errors wrote output: %q", buf.String())
	}
}

// TestRun_RecoveryStatusFlagErrors rejects stray arguments and flags before
// touching the database.
func TestRun_RecoveryStatusFlagErrors(t *testing.T) {
	var buf bytes.Buffer
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"recovery-status", "now"}, "unexpected argument"},
		{[]string{"recovery-status", "--wait", "1m"}, "flag provided but not defined"},
	} {
		if err := Run(context.Background(), nil, tc.args, &buf); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Run %q: error %v, want %q", tc.args, err, tc.want)
		}
	}
	if buf.Len() != 0 {
		t.Fatalf("flag errors wrote output: %q", buf.String())
	}
}

func TestNotReadyErrorMessage(t *testing.T) {
	for _, tc := range []struct {
		err  notReadyError
		want string
	}{
		{notReadyError{waitingFor: []string{"catch_up"}}, "recovery is not ready: waiting for catch_up"},
		{notReadyError{waitingFor: []string{"usage"}, nodes: 1}, "recovery is not ready: waiting for usage (1 node waiting)"},
		{notReadyError{waitingFor: []string{"replay", "observation", "policy"}, nodes: 3}, "recovery is not ready: waiting for replay, observation, policy (3 nodes waiting)"},
	} {
		if got := tc.err.Error(); got != tc.want {
			t.Fatalf("Error() = %q, want %q", got, tc.want)
		}
	}
}

// TestRun_ProjectionRebuildFlagErrors rejects bad flags and a missing actor or
// reason before touching the database.
func TestRun_ProjectionRebuildFlagErrors(t *testing.T) {
	var buf bytes.Buffer
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"rebuild-projection", "--reason", "totals check"}, "actor is required"},
		{[]string{"rebuild-projection", "--actor", "ops-admin"}, "reason is required"},
		{[]string{"rebuild-projection", "--actor", "ops-admin", "--reason", " "}, "reason is required"},
		{[]string{"rebuild-projection", "--actor", "ops-admin", "--reason", "totals check", "--wait", "-1s"}, "--wait must not be negative"},
		{[]string{"rebuild-projection", "--actor", "ops-admin", "--reason", "totals check", "now"}, "unexpected argument"},
		{[]string{"projection-rebuild-status"}, "invalid --event-id"},
		{[]string{"projection-rebuild-status", "--event-id", "not-a-uuid"}, "invalid --event-id"},
		{[]string{"projection-rebuild-status", "--event-id", "0190d7a0-0000-7000-8000-000000000000", "extra"}, "unexpected argument"},
		{[]string{"projection-rebuild-status", "--wait", "1m"}, "flag provided but not defined"},
	} {
		if err := Run(context.Background(), nil, tc.args, &buf); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Run %q: error %v, want %q", tc.args, err, tc.want)
		}
	}
	if buf.Len() != 0 {
		t.Fatalf("flag errors wrote output: %q", buf.String())
	}
}

// TestProjectionRebuildOutcome maps each state to its exit and says why a
// pending rebuild waits.
func TestProjectionRebuildOutcome(t *testing.T) {
	pending := usage.ProjectionRebuild{State: usage.ProjectionRebuildPending, LedgerMode: "normal"}
	for _, tc := range []struct {
		rb   usage.ProjectionRebuild
		want string
	}{
		{pending, "no worker has claimed it yet"},
		{usage.ProjectionRebuild{State: usage.ProjectionRebuildPending, LedgerMode: "normal", Attempt: 2}, "the worker has claimed it 2 time(s)"},
		{usage.ProjectionRebuild{State: usage.ProjectionRebuildPending, LedgerMode: "frozen", Attempt: 2}, "the ledger is frozen"},
		{usage.ProjectionRebuild{State: usage.ProjectionRebuildPending, LedgerMode: "frozen", WorkerHeld: true}, "the worker hold is set"},
	} {
		if got := rebuildWaitingFor(tc.rb); !strings.Contains(got, tc.want) {
			t.Fatalf("rebuildWaitingFor(%+v) = %q, want %q", tc.rb, got, tc.want)
		}
	}
	if err := projectionRebuildOutcome(pending, false); err != nil {
		t.Fatalf("queued without waiting: %v", err)
	}
	var pendingErr *rebuildPendingError
	if err := projectionRebuildOutcome(pending, true); !errors.As(err, &pendingErr) {
		t.Fatalf("pending after waiting: %v", err)
	}
	if err := projectionRebuildOutcome(usage.ProjectionRebuild{State: usage.ProjectionRebuildDelivered}, true); err != nil {
		t.Fatalf("delivered: %v", err)
	}
	dead := usage.ProjectionRebuild{State: usage.ProjectionRebuildDeadLettered, LastError: "HANDLER_FAILED", ActiveGeneration: 4}
	if err := projectionRebuildOutcome(dead, false); err == nil || errors.As(err, &pendingErr) ||
		!strings.Contains(err.Error(), "dead-lettered") || !strings.Contains(err.Error(), "still 4") {
		t.Fatalf("dead letter: %v", err)
	}
}
