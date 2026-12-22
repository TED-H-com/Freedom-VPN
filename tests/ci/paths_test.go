package ci

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Run the Make recipes with stand-ins for expensive tools. Each tool checks
// that the shell entered the complete directory before receiving control.
func TestAcceptanceTargetsInWorkspaceWithSpaces(t *testing.T) {
	root := filepath.Join(t.TempDir(), "VPN Project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"git", "gofmt", "go", "python3"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("#!/bin/sh\ntest \"$PWD\" = \"$WORKSPACE\" || exit 1\necho call >> calls\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ area, variable, goal string }{
		{"e2e", "E2E_ROOT", "e2e-lint"},
		{"netlab", "ROOT", "netlab-unit"},
	} {
		cmd := exec.Command("make", "-sf", "mk/"+tc.area+".mk", tc.variable+"="+root, tc.goal)
		cmd.Dir = "../.."
		cmd.Env = append(os.Environ(), "WORKSPACE="+root, "PATH="+root+string(os.PathListSeparator)+os.Getenv("PATH"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", tc.goal, err, out)
		}
	}
}
