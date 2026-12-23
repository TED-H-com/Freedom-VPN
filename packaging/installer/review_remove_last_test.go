package installer

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestENR03_ConsumedTokenBlocksCommittedRetry(t *testing.T) {
	env, token := installed(t)
	l := env.Layout
	next := env.Command
	calls := 0
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == l.agentBin() && args[0] == "enroll" {
			calls++
			if err := writeFakeIdentity(l); err != nil {
				t.Fatal(err)
			}
			return nil, exitStatus(t, 1)
		}
		return next(ctx, name, args...)
	}
	if _, err := Reenroll(t.Context(), env, token); err == nil || !fileExists(token) {
		t.Fatal("missing failure after identity commit")
	}
	inc := readInc(t, l)
	for _, arg := range []string{token + ".other", token} {
		if _, err := Reenroll(t.Context(), env, arg); err == nil || !strings.Contains(err.Error(), "token") || !fileExists(reenrollmentPath(l)) || !fileExists(token) || unitActive(t, env.Services, UnitAgent) {
			t.Fatalf("reported completion with readable token: %v", err)
		}
	}
	mustRemove(t, token)
	if r, err := Reenroll(t.Context(), env, token); err != nil || r.IncarnationID != inc || calls != 1 || fileExists(reenrollmentPath(l)) {
		t.Fatalf("could not finish after cleanup: %v", err)
	}
}

func TestPKG01_RejectRecoveryFIFO(t *testing.T) {
	for _, op := range []string{"remove", "purge", "upgrade", "rollback"} {
		t.Run(op, func(t *testing.T) {
			env, req := alreadyInstalled(t)
			l := env.Layout
			cur, _ := readInstalled(l)
			path := l.journalFile()
			if op == "upgrade" || op == "rollback" {
				path = l.releaseManifest(cur.ReleaseID)
			}
			if op == "rollback" {
				j, err := openJournal(env)
				if err != nil {
					t.Fatal(err)
				}
				if err := j.Note("stop", UnitAgent, UnitAgent, ""); err != nil {
					t.Fatal(err)
				}
			}
			mustRemove(t, path)
			observeFIFO(t, path, func() error {
				switch op {
				case "upgrade":
					_, err := Upgrade(t.Context(), env, req.ManifestPath, req.ArtifactPath, req.TrustPath)
					return err
				case "rollback":
					return prepareJournal(env)
				default:
					_, err := Remove(t.Context(), env, op == "purge")
					return err
				}
			})
			if !fileExists(path) || !identityPresent(l) {
				t.Fatal("lost evidence")
			}
		})
	}
}

func TestPKG01_RemoveEmptyAndLockFailure(t *testing.T) {
	for _, purge := range []bool{false, true} {
		env := baseEnv(t, t.TempDir())
		res, err := Remove(t.Context(), env, purge)
		if err != nil || res.Status != statusRemoved || !strings.Contains(res.Text(), "nothing is installed") || joinedCalls(env) != "" {
			t.Errorf("empty host purge=%t: %v %v", purge, res, err)
		}
	}
	// Taking the lock for a previous command does not install a node.
	empty := baseEnv(t, t.TempDir())
	held, err := tryLock(t.Context(), empty.Layout)
	if err != nil {
		t.Fatal(err)
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	if res, err := Remove(t.Context(), empty, true); err != nil || !strings.Contains(res.Text(), "nothing is installed") || joinedCalls(empty) != "" {
		t.Errorf("old lock mistaken for installation: %v", err)
	}
	env, _ := installed(t)
	l := env.Layout
	mustRemove(t, l.LockPath)
	if err := os.Mkdir(l.LockPath, 0700); err != nil {
		t.Fatal(err)
	}
	_, err = Remove(t.Context(), env, false)
	if err == nil || AsError(err).Exit != ExitFailed || !strings.Contains(err.Error(), "directory") || !strings.Contains(err.Error(), "retry") || !identityPresent(l) {
		t.Errorf("unhelpful lock refusal: %v", err)
	}
	if err := os.Remove(l.LockPath); err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(t.Context(), env, false); err != nil {
		t.Fatal(err)
	}
}

func TestENR03_ReplacementTokenSurvives(t *testing.T) {
	env, token := installed(t)
	l := env.Layout
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name != l.agentBin() || args[0] != "enroll" {
			return next(ctx, name, args...)
		}
		if err := writeFakeIdentity(l); err != nil {
			t.Fatal(err)
		}
		// The agent removed the consumed token, and another delivery now
		// occupies the same path before the installer receives its exit.
		mustWrite(t, token+".later", "TEST ONLY replacement")
		return nil, os.Rename(token+".later", token)
	}
	if _, err := Reenroll(t.Context(), env, token); err == nil || !fileExists(reenrollmentPath(l)) || readTrim(t, token) != "TEST ONLY replacement" {
		t.Fatalf("replacement lost or ignored: %v", err)
	}
}
