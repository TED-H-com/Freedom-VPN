package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/google/uuid"
)

// Limit PATH to the stand-in even for a refused or missing manager.
func recoveryManager(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	calls := filepath.Join(dir, "calls")
	script := fmt.Sprintf("#!/bin/sh\necho \"$*\" >> %q\n%s\n", calls, body)
	if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return calls
}

func checkRecoveryRequests(t *testing.T, path string, count int) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) && count == 0 {
		return
	}
	if err != nil || string(raw) != strings.Repeat("--no-block start fvpn-updater.service\n", count) {
		t.Fatalf("want %d independent updater requests, got %q, err %v", count, raw, err)
	}
}

func runRecoveryChild(t *testing.T, e *Engine) {
	t.Helper()
	e.recoverOnce(t.Context())
	if job := e.recoverJob; job != nil {
		f51Done(t, job.done)
		e.recoverOnce(t.Context())
	}
}

func TestD155_IndependentUpdaterRequest(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		wantLog       int
	}{
		{"accepted", "exit 0", 0},
		{"refused", "exit 1", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			manager := recoveryManager(t, tc.command)
			f49RecoverCommand(t, r, "exit 3")
			runRecoveryChild(t, r.eng)
			checkRecoveryRequests(t, manager, 0)

			calls := f49RecoverCommand(t, r, "exit 4")
			for i := 0; i < 10; i++ {
				r.clock.Advance(time.Second)
				runRecoveryChild(t, r.eng)
				if r.eng.recovered || !r.eng.recoverBlocked {
					t.Fatal("pending work did not keep the agent blocked")
				}
				checkRecoveryRequests(t, manager, 1)
			}
			if f49Calls(t, calls) != 10 {
				t.Fatal("request throttle delayed journal rechecks")
			}
			r.clock.Advance(time.Minute)
			runRecoveryChild(t, r.eng)
			checkRecoveryRequests(t, manager, 2)
			if n := strings.Count(r.log.String(), "cannot request independent updater"); n != tc.wantLog {
				t.Fatalf("request failure logged %d times, want %d", n, tc.wantLog)
			}
		})
	}
}

func TestD155_SlowUpdaterRequestDoesNotBlockAgent(t *testing.T) {
	r := newRig(t)
	fifo := filepath.Join(r.dir, "manager")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	entered := filepath.Join(r.dir, "entered")
	manager := recoveryManager(t, fmt.Sprintf("echo call >> %q\nread -r reply < %q", entered, fifo))
	f49RecoverCommand(t, r, "exit 4")
	r.eng.recoverOnce(t.Context())
	if f49WaitCalls(t, entered, 1) != 1 {
		t.Fatal("service manager was not called")
	}
	// The manager is still waiting for a reply. A Step must not join it.
	r.eng.recoverOnce(t.Context())
	job := r.eng.recoverJob
	if job == nil || r.eng.recovered || !r.eng.recoverBlocked {
		t.Fatal("agent waited for the manager or released forwarding")
	}
	checkRecoveryRequests(t, manager, 1)
	r.eng.stopRecovery()
	if !job.interrupted {
		t.Fatal("shutdown did not cancel the outstanding request")
	}
}

func TestD155_LegacyUpdaterRejectsAgentFlag(t *testing.T) {
	for _, state := range []string{"idle", "open", "blocked"} {
		t.Run(state, func(t *testing.T) {
			r := newRig(t)
			manager := recoveryManager(t, "exit 0")
			// The previous parser rejects unknown flags before opening the
			// journal. A retry without -agent could act on the transaction.
			calls := f49RecoverCommand(t, r, `
[ "$1" = recover ] || exit 1
shift
while [ "$#" -gt 0 ]; do
    case "$1" in
        -config) shift 2 ;;
        *) exit 64 ;;
    esac
done
exit 0`)
			cfg := r.eng.cfg
			lay := updater.Layout{
				Releases: filepath.Join(r.dir, "releases"), Current: cfg.CurrentReleasePath,
				Identity: cfg.IdentityDir, State: cfg.StateDir, Journal: cfg.JournalDir,
				Lock: cfg.LockPath, Staging: filepath.Join(r.dir, "staging"), Trust: cfg.TrustBundle,
			}
			raw, err := json.Marshal(updater.Config{
				Layout: lay, NodeID: uuid.New(), IncarnationID: uuid.New(),
				Platform:     updater.Platform{OSID: "ubuntu", OSVersion: "24.04", Architecture: "amd64", UpdaterVersion: "1.0.0"},
				ReleaseTrust: lay.Trust, DesiredTrust: lay.Trust, DesiredState: cfg.DesiredStatePath,
				MeterCheckpoint: filepath.Join(lay.State, "meter.checkpoint"),
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(cfg.UpdaterConfig, raw, 0600); err != nil {
				t.Fatal(err)
			}
			j, err := updatejournal.Open(lay.Journal, updatejournal.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer j.Close()
			switch state {
			case "open":
				if _, _, err := j.ClaimJob(t.Context(), updatejournal.Job{JobID: "job", Attempt: 1, Generation: 1,
					ReleaseID: "candidate", ManifestSHA256: "aa", IntentJSON: []byte(`{}`)}); err != nil {
					t.Fatal(err)
				}
				if _, err := j.BeginTxn(t.Context(), updatejournal.Txn{TxnID: "txn", JobID: "job", Attempt: 1,
					Generation: 1, ReleaseID: "candidate", ManifestSHA256: "aa"}); err != nil {
					t.Fatal(err)
				}
			case "blocked":
				if err := j.SetGate(t.Context(), updatejournal.GateRecord{ForwardingBlocked: true, TerminalOutcome: updatejournal.OutcomeRecoveryRequired}); err != nil {
					t.Fatal(err)
				}
			}
			runRecoveryChild(t, r.eng)
			if r.eng.recovered != (state != "open") || r.eng.recoverBlocked != (state != "idle") || f49Calls(t, calls) != 1 {
				t.Fatalf("legacy parser: recovered=%v blocked=%v calls=%d", r.eng.recovered, r.eng.recoverBlocked, f49Calls(t, calls))
			}
			if state == "open" {
				checkRecoveryRequests(t, manager, 1)
				if txn, err := j.ActiveTxn(t.Context()); err != nil || txn.Stage != updatejournal.StagePrepared {
					t.Fatalf("agent changed the transaction: %s, %v", txn.Stage, err)
				}
			} else {
				checkRecoveryRequests(t, manager, 0)
			}
		})
	}
}
