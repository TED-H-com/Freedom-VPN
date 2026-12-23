package installer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/packaging/release"
	"github.com/google/uuid"
)

func TestPKG01_InstallUsesVerifiedArchive(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, uuid.NewString(), "1")
	tree := filepath.Join(fx.Dir, "tree-1")
	agent := filepath.Join(tree, "fvpn-agent")
	want := hashFile(t, agent)
	if err := os.WriteFile(agent, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "replacement.tar.zst")
	if err := release.PackageDir(tree, other, installerTestNow()); err != nil {
		t.Fatal(err)
	}
	command := env.Command
	swapped := false
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == "netbird" && !swapped {
			if _, err := os.Stat(env.Layout.releaseManifest(fx.ReleaseID)); err == nil {
				if err := os.Rename(other, fx.Artifact); err != nil {
					t.Fatal(err)
				}
				swapped = true
			}
		}
		if name == env.Layout.agentBin() && hashFile(t, name) != want {
			t.Error("enrollment used the replacement agent")
		}
		return command(ctx, name, args...)
	}
	if _, err := Install(t.Context(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	if !swapped || hashFile(t, env.Layout.agentBin()) != want {
		t.Fatal("install did not use the original verified agent")
	}
}

func TestPKG01_InstallRejectsMismatchedTree(t *testing.T) {
	for _, test := range []string{"preexisting", "already current"} {
		t.Run(test, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			fx := mustRelease(t, dir, uuid.NewString(), "1")
			req := mustReq(t, dir, fx)
			dest := l.releaseDir(fx.ReleaseID)
			if test == "already current" {
				if _, err := Install(t.Context(), env, req); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.MkdirAll(l.ReleasesDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(filepath.Join(fx.Dir, "tree-1"), dest); err != nil {
					t.Fatal(err)
				}
			}
			exe := filepath.Join(dest, "fvpn-agent")
			if err := os.WriteFile(exe, []byte("TEST ONLY changed agent"), 0o755); err != nil {
				t.Fatal(err)
			}
			before := joinedCalls(env)
			if _, err := Install(t.Context(), env, req); err == nil {
				t.Error("accepted a changed release tree")
			}
			calls := strings.TrimPrefix(joinedCalls(env), before)
			if strings.Contains(calls, "fvpn-agent") || strings.Contains(calls, "fvpn-updater") {
				t.Error("ran a program from a mismatched tree")
			}
			if _, err := os.Stat(exe); err != nil {
				t.Fatal("removed an existing tree")
			}
		})
	}
}
