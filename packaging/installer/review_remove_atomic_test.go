package installer

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestENR03_AtomicFirstBootRefresh(t *testing.T) {
	env, _ := alreadyInstalled(t)
	l := env.Layout
	if _, err := ImagePrepare(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
	writeToken(t, l.firstbootToken())
	path := l.updaterConfig()
	original := hashFile(t, path)
	oldInode := filepath.Join(t.TempDir(), "previous")
	if err := os.Link(path, oldInode); err != nil {
		t.Fatal(err)
	}
	// The existing file is writable, but no new temporary file can be
	// staged. Only restore the directory permission for the retry.
	if err := os.Chmod(l.EtcDir, 0555); err != nil {
		t.Fatal(err)
	}
	blocked := unix.Access(l.EtcDir, unix.W_OK) != nil
	_, err := FirstBoot(t.Context(), env)
	if chmodErr := os.Chmod(l.EtcDir, 0755); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if hashFile(t, oldInode) != original {
		t.Fatal("refreshed the existing inode in place")
	}
	inc := readInc(t, l)
	if blocked {
		if err == nil || hashFile(t, path) != original || fileExists(l.firstbootToken()) || unitActive(t, env.Services, UnitAgent) {
			t.Fatalf("failed publication did not preserve the original: %v", err)
		}
		result, err := FirstBoot(t.Context(), env)
		if err != nil || result.IncarnationID != inc {
			t.Fatalf("retry failed: %v", err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	if hashFile(t, path) == original || hashFile(t, oldInode) != original {
		t.Fatal("updater configuration was not atomically replaced")
	}
}
