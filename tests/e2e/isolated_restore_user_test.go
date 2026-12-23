package e2e

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The isolated verifier that restore-pitr.sh starts admits only the postgres
// OS user over its socket (peer map fvpn_verifier, checked by
// TestAT30_IsolatedConfiguration in tests/backup). A scenario that runs psql
// in that container as root is refused before it reads anything, as the
// nightly backup scenario was from 2026-11-13 on. Every acceptance test here
// that names a container with --isolated-container must therefore run docker
// exec in it as postgres. The verifier's own tests in tests/backup probe its
// refusals as other users on purpose.
func TestAT30_TestsReadAnIsolatedRestoreAsThePostgresUser(t *testing.T) {
	isolatedArg := regexp.MustCompile(`"--isolated-container",\s*([A-Za-z_][A-Za-z0-9_]*)\s*,`)
	dockerExec := regexp.MustCompile(`"docker",\s*"exec",`)
	asPostgres := regexp.MustCompile(`"--user",\s*"postgres",`)
	checked := map[string]int{}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		names := map[string]bool{}
		for _, m := range isolatedArg.FindAllStringSubmatch(string(raw), -1) {
			names[m[1]] = true
		}
		if len(names) == 0 {
			return nil
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if !dockerExec.MatchString(line) {
				continue
			}
			for name := range names {
				if !regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).MatchString(line) {
					continue
				}
				checked[filepath.ToSlash(path)]++
				if !asPostgres.MatchString(line) {
					t.Errorf("%s:%d runs docker exec in the isolated restore %s without --user postgres:\n%s", path, i+1, name, strings.TrimSpace(line))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The nightly scenario must be among the callers checked, so a rename
	// cannot make this test pass by finding nothing.
	if checked["backup_scenario_test.go"] == 0 {
		t.Fatalf("no docker exec into the isolated restore found in the backup scenario; checked %v", checked)
	}
}
