package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const stateRefusal = "TEST ONLY. -state must be this prefix's isolated .agent/e2e-state directory without symlinks."

var errUnsafeState = errors.New("unsafe -state directory")

func prepareFailure(err error) string {
	if err == errUnsafeState {
		return stateRefusal
	}
	return "fvpn-e2e-prepare: failed: " + err.Error()
}

// up.sh runs at the checkout root. Its logical path and the physical
// working directory can differ when a parent of the checkout is a link.
func isolatedState(state, prefix string) bool {
	if !prefixPattern.MatchString(prefix) || strings.HasSuffix(prefix, "-") {
		return false
	}
	rel := filepath.Join(".agent", "e2e-state-"+prefix)
	if state != rel && state != "./"+rel {
		// Compare only the checkout roots. Never resolve .agent or the
		// state directory, or clean away a link followed by "..".
		root, ok := strings.CutSuffix(state, string(filepath.Separator)+rel)
		if !ok || !filepath.IsAbs(root) || filepath.Clean(state) != state {
			return false
		}
		cwd, err := os.Stat(".")
		if err != nil {
			return false
		}
		if info, err := os.Stat(root); err != nil || !os.SameFile(cwd, info) {
			return false
		}
	}
	if info, err := os.Lstat("go.mod"); err != nil || !info.Mode().IsRegular() {
		return false
	}
	mod, err := os.ReadFile("go.mod")
	module, _, _ := strings.Cut(string(mod), "\n")
	if err != nil || strings.TrimSpace(module) != "module github.com/TED-H-com/Freedom-VPN" {
		return false
	}
	// A reset normally starts with the state directory already removed.
	for _, path := range []string{".agent", rel} {
		info, err := os.Lstat(path)
		if !os.IsNotExist(err) && (err != nil || !info.IsDir()) {
			return false
		}
	}
	return true
}
