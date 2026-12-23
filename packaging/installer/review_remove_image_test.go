package installer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestENR03_ImageRefusesRetiredIdentity(t *testing.T) {
	env, token := installed(t)
	l := env.Layout
	if _, err := Reenroll(t.Context(), env, token); err != nil {
		t.Fatal(err)
	}
	keys, err := filepath.Glob(filepath.Join(l.RetiredDir, "*", "key.pem"))
	if err != nil || len(keys) != 1 {
		t.Fatalf("retired keys: %v %v", keys, err)
	}
	before := hashFile(t, keys[0])
	current := hashFile(t, l.nodeFile())
	_, err = ImagePrepare(t.Context(), env, true)
	checkImageBlocker(t, err, l.RetiredDir)
	if hashFile(t, keys[0]) != before || hashFile(t, l.nodeFile()) != current || !unitActive(t, env.Services, UnitAgent) {
		t.Fatal("image preparation changed the identity or stopped the agent")
	}
	if err := os.Rename(l.RetiredDir, filepath.Join(t.TempDir(), "archive")); err != nil {
		t.Fatal(err)
	}
	if _, err := ImagePrepare(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
}

func TestENR03_ImageRefusesStagedToken(t *testing.T) {
	for _, name := range []string{"failed first boot", "configured path", "default with configured path"} {
		t.Run(name, func(t *testing.T) {
			env, _ := installed(t)
			l := env.Layout
			if _, err := ImagePrepare(t.Context(), env, true); err != nil {
				t.Fatal(err)
			}
			token := l.firstbootToken()
			if name != "failed first boot" {
				custom := filepath.Join(l.VarDir, "custom.token")
				raw, err := marshalIndent(firstbootConfig{TokenFile: custom})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(l.firstbootFile(), raw, 0o644); err != nil {
					t.Fatal(err)
				}
				if name == "configured path" {
					token = custom
				}
			}
			writeToken(t, token)
			if name != "default with configured path" {
				failEnroll(env, errors.New("TEST ONLY enrollment failure"))
				if _, err := FirstBoot(t.Context(), env); err == nil {
					t.Fatal("expected enrollment failure")
				}
			}
			if err := os.WriteFile(l.MachineID, []byte("TEST ONLY\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			id, settings, staged := hashFile(t, l.MachineID), hashFile(t, l.firstbootFile()), hashFile(t, token)
			_, err := ImagePrepare(t.Context(), env, true)
			checkImageBlocker(t, err, token)
			if hashFile(t, l.MachineID) != id || hashFile(t, l.firstbootFile()) != settings || hashFile(t, token) != staged {
				t.Fatal("image preparation changed the disk before refusing")
			}
			if err := os.Remove(token); err != nil {
				t.Fatal(err)
			}
			if _, err := ImagePrepare(t.Context(), env, true); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func checkImageBlocker(t *testing.T, err error, path string) {
	t.Helper()
	msg := refusalText(t, err, ExitFailed)
	if !strings.Contains(msg, path) || !strings.Contains(msg, "outside the image") || !strings.Contains(msg, imageNotReady) {
		t.Fatalf("missing instructions for %s: %s", path, msg)
	}
}
