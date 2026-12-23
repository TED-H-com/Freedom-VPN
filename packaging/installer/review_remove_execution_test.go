package installer

import (
	"context"
	"os"
	"syscall"
	"testing"

	"github.com/google/uuid"
)

func TestPKG01_VerifyBeforeRollbackRestart(t *testing.T) {
	env, req := alreadyInstalled(t)
	l := env.Layout
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Note("stop", UnitAgent, UnitAgent, "interrupted"); err != nil {
		t.Fatal(err)
	}
	if err := env.Services.Stop(t.Context(), UnitAgent); err != nil {
		t.Fatal(err)
	}
	orig, err := os.ReadFile(l.agentBin())
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, l.agentBin(), "TEST ONLY changed")
	if _, err := Install(t.Context(), env, req); err == nil || unitActive(t, env.Services, UnitAgent) {
		t.Fatalf("restarted changed program or accepted it: %v", err)
	}
	mustWrite(t, l.agentBin(), string(orig))
	if _, err := Install(t.Context(), env, req); err != nil || !unitActive(t, env.Services, UnitAgent) {
		t.Fatalf("retry lost restart record: %v", err)
	}
}

func TestPKG01_VerifyBeforeUpdaterExecution(t *testing.T) {
	env, _, _ := seededInstall(t)
	l := env.Layout
	mustWrite(t, l.baselineFile(), `{"status":"seeded"}`)
	mustWrite(t, l.updaterBin(), "TEST ONLY changed")
	next := env.Command
	called := false
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == l.updaterBin() {
			called = true
		}
		return next(ctx, name, args...)
	}
	b := mustRelease(t, t.TempDir(), uuid.NewString(), "2")
	before := upgradeTrees(t, l)
	if _, err := Upgrade(t.Context(), env, b.Manifest, b.Artifact, b.Trust); err == nil || called || before != upgradeTrees(t, l) {
		t.Errorf("upgrade executed=%v or staged with changed updater: %v", called, err)
	}
	called = false
	if _, err := Check(t.Context(), env); err == nil || called {
		t.Errorf("check executed=%v or accepted changed updater: %v", called, err)
	}
}

func TestPKG01_RejectWritableReleaseRoot(t *testing.T) {
	env, req := alreadyInstalled(t)
	cur, _ := readInstalled(env.Layout)
	if err := os.Chmod(env.Layout.releaseDir(cur.ReleaseID), 0777); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(t.Context(), env, req); err == nil {
		t.Fatal("accepted writable release root")
	}
}

func TestPKG01_RejectForeignReleaseOwner(t *testing.T) {
	// Override the detached stat result. No privileged chown is needed.
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !trustedReleaseEntry(info) {
		t.Fatal("rejected private directory")
	}
	info.Sys().(*syscall.Stat_t).Uid++
	if trustedReleaseEntry(info) {
		t.Fatal("accepted foreign owner")
	}
}
