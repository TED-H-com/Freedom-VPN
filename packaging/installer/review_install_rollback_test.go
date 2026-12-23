package installer

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type rollbackServices struct {
	*failingServices
	uncertain bool
}

func (s *rollbackServices) Active(ctx context.Context, unit string) (string, error) {
	if unit == UnitAgent && s.uncertain {
		return "unknown", nil
	}
	return s.MemServices.Active(ctx, unit)
}

func TestPKG01_InstallRollbackProtectsWatchdog(t *testing.T) {
	for _, failure := range []string{"stop failed", "unknown state"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			s := &rollbackServices{failingServices: &failingServices{MemServices: NewMemServices(), start: UnitNetbird}}
			if failure == "stop failed" {
				s.stop = UnitAgent
			} else {
				s.uncertain = true
			}
			env.Services = s
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			_, err := Install(t.Context(), env, req)
			if err == nil || !strings.Contains(err.Error(), UnitNetbird) || !strings.Contains(err.Error(), UnitAgent) || strings.Contains(err.Error(), "install stopped the services") {
				t.Errorf("inaccurate service rollback report: %v", err)
			}
			if !unitActive(t, s, UnitWatchdog) {
				t.Error("watchdog stopped before confirming agent inactivity")
			}
			raw, err := os.ReadFile(env.Layout.journalFile())
			var journal journalFile
			if err != nil || json.Unmarshal(raw, &journal) != nil || journal.Phase != "open" || journal.Undone {
				t.Fatal("failed service rollback was marked complete")
			}
			s.stop, s.uncertain = "", false
			if err := prepareJournal(env); err != nil {
				t.Fatal(err)
			}
			for _, unit := range startOrder {
				if unitActive(t, s, unit) {
					t.Fatalf("retry left %s running", unit)
				}
			}
		})
	}
}

func TestPKG01_InstallRollbackRetriesRestart(t *testing.T) {
	env := baseEnv(t, t.TempDir())
	s := &failingServices{MemServices: NewMemServices(), start: UnitAgent}
	env.Services = s
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Note("stop", UnitAgent, UnitAgent, "stopped"); err != nil {
		t.Fatal(err)
	}
	if err := j.Rollback(t.Context()); err == nil || !strings.Contains(err.Error(), UnitAgent) {
		t.Errorf("lost restart failure: %v", err)
	}
	s.start = ""
	if err := prepareJournal(env); err != nil || !unitActive(t, s, UnitAgent) {
		t.Fatalf("did not retry failed restart: %v", err)
	}
}
