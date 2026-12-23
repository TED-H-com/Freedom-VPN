package main

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func labStateDir(t *testing.T, prefix string) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	if err := os.WriteFile("go.mod", []byte("module github.com/TED-H-com/Freedom-VPN\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(".agent", 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, ".agent", "e2e-state-"+prefix)
}

func TestAT28_BoundaryPrepareState(t *testing.T) {
	if os.Getenv("FVPN_TEST_ONLY_PREPARE_CHILD") == "1" {
		os.Args = append(os.Args[:1], flag.Args()...)
		main()
		os.Exit(0)
	}
	const refusal = "TEST ONLY. -state must be this prefix's isolated .agent/e2e-state directory without symlinks.\n"
	check := func(t *testing.T, state string, reset, accept bool) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAT28_BoundaryPrepareState$", "--",
			"-state", state, "-prefix", "e2e", "-port-base", "18000", "-grace-seconds", "0", "-two-resolvers=false")
		cmd.Env = append(os.Environ(), "FVPN_TEST_ONLY_PREPARE_CHILD=1")
		if reset {
			cmd.Args = append(cmd.Args, "-reset")
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if accept {
			if err != nil || string(out) != "e2e state ready\n" || stderr.Len() != 0 {
				t.Fatalf("prepare: %v stdout=%q stderr=%q", err, out, &stderr)
			}
		} else if err == nil || len(out) != 0 || stderr.String() != refusal {
			t.Fatalf("state %q: %v stdout=%q stderr=%q", state, err, out, &stderr)
		}
	}
	state := labStateDir(t, "e2e")
	for _, prefix := range []string{"e2e", "w4-enroll", "w4-members", "w4-secops", "w4-isolation", "w4-updates", "w4-usage"} {
		if !isolatedState(filepath.Join(filepath.Dir(state), "e2e-state-"+prefix), prefix) {
			t.Fatalf("refused up.sh path for %s", prefix)
		}
	}
	check(t, state, true, true)
	check(t, state, false, true)

	t.Run("linked checkout parent", func(t *testing.T) {
		physical := labStateDir(t, "e2e")
		root := filepath.Dir(filepath.Dir(physical))
		link := filepath.Join(t.TempDir(), "parent")
		if err := os.Symlink(filepath.Dir(root), link); err != nil {
			t.Fatal(err)
		}
		logical := filepath.Join(link, filepath.Base(root))
		t.Chdir(logical)
		check(t, filepath.Join(logical, ".agent", "e2e-state-e2e"), true, true)
		check(t, physical, false, true)
		if b, err := os.ReadFile(filepath.Join(physical, "ready")); err != nil || string(b) != "ready\n" {
			t.Fatalf("missing prepared state: %q %v", b, err)
		}
	})

	for _, name := range []string{"parent file", "state file"} {
		t.Run(name, func(t *testing.T) {
			state := labStateDir(t, "e2e")
			path := state
			if name == "parent file" {
				path = filepath.Dir(state)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			check(t, state, true, false)
			if b, err := os.ReadFile(path); err != nil || string(b) != "keep" {
				t.Fatalf("file removed or replaced: %q %v", b, err)
			}
		})
	}

	for _, name := range []string{"outside", "other module", "other prefix", "state link", "parent link", "link before dot-dot"} {
		t.Run(name, func(t *testing.T) {
			state := labStateDir(t, "e2e")
			target := filepath.Join(t.TempDir(), ".agent", "e2e-state-e2e")
			link := ""
			switch name {
			case "outside":
				state = target
			case "other module":
				target = state
				if err := os.WriteFile("go.mod", []byte("module example.invalid/other\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "other prefix":
				target = filepath.Join(".agent", "e2e-state-other")
				state = target
			case "state link":
				link = state
			case "parent link":
				link = filepath.Dir(state)
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
			case "link before dot-dot":
				link = filepath.Join(filepath.Dir(state), "alias")
				state = link + "/../e2e-state-e2e"
			}
			if err := os.MkdirAll(target, 0700); err != nil {
				t.Fatal(err)
			}
			if link != "" {
				dest := target
				if name == "parent link" {
					dest = filepath.Dir(target)
				}
				if err := os.Symlink(dest, link); err != nil {
					t.Fatal(err)
				}
			}
			marker := filepath.Join(target, "ready")
			if err := os.WriteFile(marker, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			check(t, state, false, false)
			check(t, state, true, false)
			if b, err := os.ReadFile(marker); err != nil || string(b) != "keep" {
				t.Fatalf("marker removed or replaced: %q %v", b, err)
			}
			if entries, err := os.ReadDir(target); err != nil || len(entries) != 1 {
				t.Fatalf("target changed: %v %v", entries, err)
			}
			if link != "" {
				if _, err := os.Readlink(link); err != nil {
					t.Fatalf("link removed or replaced: %v", err)
				}
			}
		})
	}
}
