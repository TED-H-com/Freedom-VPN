package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestPKG01_InstallRestoresNetbirdKeyring(t *testing.T) {
	for _, failure := range []string{"curl", "apt-get"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			if err := os.MkdirAll(filepath.Dir(l.Keyring), 0o755); err != nil {
				t.Fatal(err)
			}
			mustWrite(t, l.Keyring, "TEST ONLY previous keyring\n")
			mustWrite(t, l.Keyring+".asc", "TEST ONLY unrelated file\n")
			before := hashFile(t, l.Keyring)
			look := env.LookPath
			env.LookPath = func(name string) (string, error) {
				if name == "netbird" {
					return "", os.ErrNotExist
				}
				return look(name)
			}
			command := env.Command
			injected := false
			var scratch string
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name == "curl" {
					scratch = filepath.Dir(args[2])
					if st, err := os.Stat(scratch); err != nil || st.Mode().Perm() != 0o700 {
						// Privacy and rollback are independent. Always let the
						// injected command failure reach the restoration checks.
						t.Cleanup(func() { t.Error("repository key download is not private") })
					}
				}
				if name == failure {
					if name == "apt-get" && (args[0] != "update" || readTrim(t, l.Keyring) != "TEST ONLY dearmored key") {
						t.Fatal("new keyring was not published for package update")
					}
					injected = true
					return nil, errors.New("TEST ONLY command failed")
				}
				return command(ctx, name, args...)
			}
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			if _, err := Install(t.Context(), env, req); err == nil || !injected {
				t.Fatalf("missing %s failure: %v", failure, err)
			}
			if scratch == "" || fileExists(scratch) {
				t.Error("private keyring directory was not cleaned up")
			}
			if st, err := os.Stat(l.Keyring); err != nil || st.Mode().Perm() != 0o600 || hashFile(t, l.Keyring) != before {
				t.Error("previous keyring bytes or permissions were lost")
			}
			if readTrim(t, l.Keyring+".asc") != "TEST ONLY unrelated file" {
				t.Error("overwrote an unrelated download")
			}
		})
	}
}
