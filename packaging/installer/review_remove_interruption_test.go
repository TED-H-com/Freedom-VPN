package installer

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPKG01_RetryDoesNotReclaimRenewedForwarding(t *testing.T) {
	env, _ := removalFixture(t)
	l := env.Layout
	st := readOwned(l)
	mustRemove(t, l.sysctlFile())
	st.CreatedLinks = nil
	st.CreatedMarkerTable = false
	st.CreatedNetns = false
	st.CreatedSysctlFile = false
	// Simulate the durable record left by a crash after writing 0 and
	// before confirming the value or saving the cleared claim.
	raw, err := json.Marshal(struct {
		ownedState
		Pending bool `json:"forwarding_cleanup_pending"`
	}{st, true})
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, l.ownedFile(), string(raw))
	writeHostFile(t, l.ProcIPForward, "0\n")
	writeHostFile(t, l.ProcIPForward, "1\n")
	before := hashFile(t, l.ownedFile())
	if _, err := Remove(t.Context(), env, true); err == nil || !strings.Contains(err.Error(), "forwarding") || readTrim(t, l.ProcIPForward) != "1" || hashFile(t, l.ownedFile()) != before || !identityPresent(l) {
		t.Fatalf("retry reclaimed forwarding or lost evidence: %v", err)
	}
	writeHostFile(t, l.ProcIPForward, "0\n")
	if _, err := Remove(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
}

func TestPKG01_ForwardingRequiresDurableCleanupIntent(t *testing.T) {
	env, _ := removalFixture(t)
	l := env.Layout
	st := readOwned(l)
	st.CreatedSysctlFile = false
	blockWithDir(t, l.ownedFile())
	if err := removeForwarding(l, st); err == nil || readTrim(t, l.ProcIPForward) != "1" {
		t.Fatalf("wrote forwarding before recording cleanup intent: %v", err)
	}
}

func TestPKG01_JournalNeverReplaysAmbiguousForwardingWrite(t *testing.T) {
	env := baseEnv(t, t.TempDir())
	l := env.Layout
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := enableForwarding(j, l); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(j.path)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, j.path, strings.Replace(string(raw), `"action": "sysctl"`, `"action": "sysctl", "forwarding_cleanup_pending":true`, 1))
	if err := prepareJournal(env); err == nil || readTrim(t, l.ProcIPForward) != "1" || !fileExists(j.path) {
		t.Fatalf("rollback replayed a possibly completed write: %v", err)
	}
	writeHostFile(t, l.ProcIPForward, "0\n")
	if err := prepareJournal(env); err != nil {
		t.Fatal(err)
	}
}

func TestPKG01_ForwardingCompletionSaveFailsAfterWrite(t *testing.T) {
	env, _ := removalFixture(t)
	l := env.Layout
	st := readOwned(l)
	err := st.restoreForwarding(l, func(progress ownedState) error {
		if !progress.EnabledIPForward {
			if readTrim(t, l.ProcIPForward) != "0" {
				t.Fatal("cleared a claim before confirming the write")
			}
			return os.ErrPermission
		}
		if readTrim(t, l.ProcIPForward) != "1" || !progress.ForwardingCleanupPending {
			t.Fatal("late or missing intent")
		}
		return progress.saveRemaining(l)
	})
	if err != os.ErrPermission || readTrim(t, l.ProcIPForward) != "0" || !readOwned(l).ForwardingCleanupPending {
		t.Fatalf("expected failed final save: %v", err)
	}
	writeHostFile(t, l.ProcIPForward, "1\n")
	if _, err := Remove(t.Context(), env, true); err == nil || readTrim(t, l.ProcIPForward) != "1" || !readOwned(l).ForwardingCleanupPending {
		t.Fatalf("retry turned off renewed forwarding: %v", err)
	}
}

func TestPKG01_RemoveRefusesUnreconciledInstall(t *testing.T) {
	for _, tc := range []struct {
		name  string
		purge bool
	}{
		{"remove", false}, {"purge", true}, {"damaged", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, net := networkStandIn(t)
			l := env.Layout
			j, err := openJournal(env)
			if err != nil {
				t.Fatal(err)
			}
			if err := initIsolation(t.Context(), env, j, "fvmb0", "fvup0"); err != nil {
				t.Fatal(err)
			}
			if err := enableForwarding(j, l); err != nil {
				t.Fatal(err)
			}
			if st := readOwned(l); st.CreatedSysctlFile || st.EnabledIPForward {
				t.Fatal("unexpected final claims")
			}
			if err := env.Services.Start(t.Context(), UnitAgent); err != nil {
				t.Fatal(err)
			}
			if tc.name == "damaged" {
				mustWrite(t, j.path, "{}")
			}
			journal, ownership := hashFile(t, j.path), hashFile(t, l.ownedFile())
			if _, err := Remove(t.Context(), env, tc.purge); err == nil || !strings.Contains(err.Error(), "journal") || hashFile(t, j.path) != journal || hashFile(t, l.ownedFile()) != ownership || !forwardingOn(l) || !net.netns || len(net.links) != 2 || !unitActive(t, env.Services, UnitAgent) {
				t.Fatalf("removal ignored the unfinished install or changed recovery evidence: %v", err)
			}
			if tc.name == "damaged" {
				if err := j.flush(); err != nil {
					t.Fatal(err)
				}
			}
			if err := prepareJournal(env); err != nil || fileExists(l.sysctlFile()) || readTrim(t, l.ProcIPForward) != "0" || net.netns || len(net.links) != 0 {
				t.Fatalf("install recovery failed: %v", err)
			}
			if _, err := Remove(t.Context(), env, tc.purge); err != nil {
				t.Fatal(err)
			}
		})
	}
}
