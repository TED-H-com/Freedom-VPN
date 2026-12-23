package installer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func swapNamespace(t *testing.T, l Layout) {
	t.Helper()
	path := filepath.Join(filepath.Dir(l.RunDir), "netns", "fvpn")
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, "TEST ONLY replacement")
}

func TestPKG01_CreationDoesNotMarkReplacement(t *testing.T) {
	for _, kind := range []string{"link", "netns"} {
		t.Run(kind, func(t *testing.T) {
			env, net := networkStandIn(t)
			j, err := openJournal(env)
			if err != nil {
				t.Fatal(err)
			}
			next := env.Command
			swapped := false
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				line := strings.Join(args, " ")
				out, err := next(ctx, name, args...)
				if kind == "link" && strings.HasPrefix(line, "link add fvmb0 ") {
					net.links["fvmb0"] = "operator"
					swapped = true
				}
				if kind == "netns" && !swapped && line == "-n fvpn -j -d link show dev lo" {
					swapNamespace(t, env.Layout)
					net.loAlias = "operator"
					swapped = true
				}
				return out, err
			}
			if kind == "link" {
				err = ensureLink(t.Context(), env, j, "fvmb0")
			} else {
				err = ensureNetns(t.Context(), env, j)
			}
			if err == nil || !swapped || kind == "link" && net.links["fvmb0"] != "operator" || kind == "netns" && net.loAlias != "operator" {
				t.Fatalf("created or marked a replacement %s, alias %q/%q, error %v", kind, net.links["fvmb0"], net.loAlias, err)
			}
		})
	}
}

func TestPKG01_DeleteRefusesChangedBinding(t *testing.T) {
	for _, kind := range []string{"link", "netns"} {
		t.Run(kind, func(t *testing.T) {
			env, net := removalFixture(t)
			next := env.Command
			swapped := false
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				line := strings.Join(args, " ")
				out, err := next(ctx, name, args...)
				if !swapped && kind == "link" && line == "-j -d link show dev fvmb0" {
					net.index++
					swapped = true
				}
				if !swapped && kind == "netns" && line == "-n fvpn -j -d link show dev lo" {
					swapNamespace(t, env.Layout)
					swapped = true
				}
				return out, err
			}
			if _, err := Remove(t.Context(), env, true); err == nil || !swapped || !identityPresent(env.Layout) || kind == "link" && net.links["fvmb0"] != ownerComment || kind == "netns" && !net.netns {
				t.Fatalf("did not refuse changed %s binding: %v", kind, err)
			}
		})
	}
}
