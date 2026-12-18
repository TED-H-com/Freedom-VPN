package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// blockWithDir puts a non-empty directory where image-prepare expects a
// file, so deleting it fails the same way for every user.
func blockWithDir(t *testing.T, path string) {
	t.Helper()
	_ = os.RemoveAll(path)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "TEST-ONLY"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// blockWithFile puts a regular file where image-prepare expects a
// directory.
func blockWithFile(t *testing.T, path string) {
	t.Helper()
	_ = os.RemoveAll(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func Test6_3_ImagePrepareNamesTheFileItCouldNotClear(t *testing.T) {
	notReady := "; " + imageNotReady
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, l Layout) string
	}{
		{"identity file", func(t *testing.T, l Layout) string {
			p := filepath.Join(l.IdentityDir, "cert.pem")
			blockWithDir(t, p)
			return "cannot delete the node identity file " + p + ": it is a directory that is not empty"
		}},
		{"state file", func(t *testing.T, l Layout) string {
			p := filepath.Join(l.StateDir, "desired-state.json")
			blockWithDir(t, p)
			return "cannot delete the node state file " + p + ": it is a directory that is not empty"
		}},
		{"usage store", func(t *testing.T, l Layout) string {
			p := filepath.Join(l.StateDir, "usage.db-wal")
			blockWithDir(t, p)
			return "cannot delete the node state file " + p + ": it is a directory that is not empty"
		}},
		{"NetBird state directory", func(t *testing.T, l Layout) string {
			blockWithFile(t, l.NetbirdEtc)
			return "cannot read the NetBird state directory " + l.NetbirdEtc + ": a file is where a directory should be"
		}},
		{"SSH directory", func(t *testing.T, l Layout) string {
			blockWithFile(t, l.SSHDir)
			return "cannot read the SSH directory " + l.SSHDir + ": a file is where a directory should be"
		}},
		{"SSH host key", func(t *testing.T, l Layout) string {
			p := filepath.Join(l.SSHDir, "ssh_host_rsa_key")
			blockWithDir(t, p)
			return "cannot delete the SSH host key " + p + ": it is a directory that is not empty"
		}},
		{"machine ID is a directory", func(t *testing.T, l Layout) string {
			blockWithDir(t, l.MachineID)
			return "cannot empty the machine ID file " + l.MachineID + ": it is a directory"
		}},
		{"D-Bus machine ID is a directory", func(t *testing.T, l Layout) string {
			blockWithDir(t, l.DBusMachineID)
			return "cannot empty the machine ID file " + l.DBusMachineID + ": it is a directory"
		}},
		{"first-boot settings path is missing", func(t *testing.T, l Layout) string {
			gone := filepath.Join(filepath.Dir(l.EtcDir), "TEST-ONLY-missing", "firstboot.json")
			_ = os.Remove(l.firstbootFile())
			if err := os.Symlink(gone, l.firstbootFile()); err != nil {
				t.Fatal(err)
			}
			return "cannot write the first-boot settings " + l.firstbootFile() + ": a directory in its path is missing"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			want := "failed: " + tc.setup(t, env.Layout) + notReady
			_, err := ImagePrepare(context.Background(), env, true)
			if got := refusalText(t, err, ExitFailed); got != want {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
		})
	}

	t.Run("a file that stays behind keeps the disk from being called ready", func(t *testing.T) {
		env, _ := installed(t)
		l := env.Layout
		blocked := filepath.Join(l.IdentityDir, "ca.pem")
		blockWithDir(t, blocked)
		hostKey := filepath.Join(l.SSHDir, "ssh_host_ed25519_key")
		blockWithFile(t, hostKey)
		if _, err := ImagePrepare(context.Background(), env, true); err == nil {
			t.Fatal("image-prepare finished with an identity file left")
		}
		if _, err := os.Stat(hostKey); err != nil {
			t.Fatal("image-prepare went on to the SSH host keys after an identity file stayed")
		}
		// Once the operator removes the blocker, the run the refusal names
		// finishes and leaves no identity behind.
		if err := os.RemoveAll(blocked); err != nil {
			t.Fatal(err)
		}
		res, err := ImagePrepare(context.Background(), env, true)
		if err != nil || res.Status != statusPrepared {
			t.Fatalf("second run: %+v %v", res, err)
		}
		for _, name := range identityNames {
			if _, err := os.Lstat(filepath.Join(l.IdentityDir, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s stayed: %v", name, err)
			}
		}
	})

	t.Run("delete words", func(t *testing.T) {
		for err, want := range map[error]string{
			syscall.EACCES:          "permission denied",
			syscall.EPERM:           "permission denied",
			syscall.EROFS:           "the file system is read-only",
			syscall.EBUSY:           "it is in use",
			syscall.ENOTEMPTY:       "it is a directory that is not empty",
			syscall.ENOTDIR:         "a file is where a directory should be",
			errors.New("TEST ONLY"): "it could not be deleted",
		} {
			if got := removeWords(&os.PathError{Op: "unlinkat", Path: "/srv/x", Err: err}); got != want {
				t.Errorf("removeWords(%v) = %q, want %q", err, got, want)
			}
		}
	})
}

func Test6_3_FirstBootNamesTheMachineIDStep(t *testing.T) {
	prepared := func(t *testing.T) *Env {
		env, _ := installed(t)
		if _, err := ImagePrepare(context.Background(), env, true); err != nil {
			t.Fatal(err)
		}
		writeToken(t, env.Layout.firstbootToken())
		return env
	}
	tried := " first boot stopped before enrolling and kept the token file, so it tries again at the next boot or when " + UnitFirstboot + " is started again"
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, l Layout) string
	}{
		{"machine ID is a directory", func(t *testing.T, l Layout) string {
			blockWithDir(t, l.MachineID)
			return "cannot read the machine ID file " + l.MachineID + ": it is a directory"
		}},
		{"machine ID path is missing", func(t *testing.T, l Layout) string {
			gone := filepath.Join(filepath.Dir(l.MachineID), "TEST-ONLY-missing", "machine-id")
			_ = os.Remove(l.MachineID)
			if err := os.Symlink(gone, l.MachineID); err != nil {
				t.Fatal(err)
			}
			return "cannot write a new machine ID to " + l.MachineID + ": a directory in its path is missing"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := prepared(t)
			want := "failed: " + tc.setup(t, env.Layout) + ";" + tried
			_, err := FirstBoot(context.Background(), env)
			if got := refusalText(t, err, ExitFailed); got != want {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
			if _, err := os.Stat(env.Layout.firstbootToken()); err != nil {
				t.Fatal("the token file was not kept")
			}
			if identityPresent(env.Layout) {
				t.Fatal("first boot enrolled after the machine ID step stopped")
			}
		})
	}
}

func Test6_3_RemoveSaysWhatItLeftForASecondRun(t *testing.T) {
	t.Run("marker table", func(t *testing.T) {
		for _, purge := range []bool{false, true} {
			env, _ := installed(t)
			command := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name == "nft" {
					return nil, errors.New("TEST ONLY nft refusal")
				}
				return command(ctx, name, args...)
			}
			_, err := Remove(context.Background(), env, purge)
			e := AsError(err)
			if e == nil || e.Code != "NFT_MARKER" || e.Exit != ExitFailed {
				t.Fatalf("purge=%t: %v", purge, err)
			}
			tail := "; remove stopped there: it did not undo the network namespace, dummy links or IPv4 forwarding the installer set up; run fvpn-node-install remove again once that is fixed"
			if purge {
				tail = "; remove stopped there: it did not undo the network namespace, dummy links or IPv4 forwarding the installer set up, and did not purge identity, the usage store or the update journal; run fvpn-node-install remove --purge again once that is fixed"
			}
			if !strings.HasPrefix(e.Msg, "cannot read the nftables ruleset: ") || !strings.HasSuffix(e.Msg, tail) {
				t.Fatalf("purge=%t: %q", purge, e.Msg)
			}
			if purge && !identityPresent(env.Layout) {
				t.Fatal("purge went on after the network step stopped")
			}
		}
	})

	t.Run("purge path", func(t *testing.T) {
		env, _ := installed(t)
		l := &env.Layout
		blocker := filepath.Join(filepath.Dir(l.RetiredDir), "TEST-ONLY-file")
		blockWithFile(t, blocker)
		l.RetiredDir = filepath.Join(blocker, "identity.retired")
		_, err := Remove(context.Background(), env, true)
		want := "failed: purge could not delete " + l.RetiredDir + ": a file is where a directory should be; purge stopped at this path and left the ones after it, so run fvpn-node-install remove --purge again once that is fixed"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if _, err := os.Stat(l.StateDir); err != nil {
			t.Fatal("purge went past the path it could not delete")
		}
		if identityPresent(*l) {
			t.Fatal("purge did not delete the paths before the one it could not delete")
		}
	})
}
