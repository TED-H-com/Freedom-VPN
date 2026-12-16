package ci

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Every fuzz target is fuzzed in CI: by `make go-fuzz-smoke`, which fuzzes
// every target in the packages that mk/go.mk lists in GO_FUZZ_PACKAGES, or by
// a step of the contracts workflow whose -fuzz pattern names exactly that
// target. A fuzz target added anywhere else would only ever run its seeds.
func TestFuzzTargetsRunInCI(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	mk, err := os.ReadFile(filepath.Join(root, "mk", "go.mk"))
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?m)^GO_FUZZ_PACKAGES = (.+)$`).FindSubmatch(mk)
	if list == nil {
		t.Fatal("mk/go.mk does not set GO_FUZZ_PACKAGES")
	}
	smoke := map[string]bool{}
	for _, pkg := range strings.Fields(string(list[1])) {
		smoke[pkg] = true
	}
	contracts, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "contracts.yml"))
	if err != nil {
		t.Fatal(err)
	}
	type step struct {
		pkg     string
		pattern *regexp.Regexp
	}
	var steps []step
	for _, m := range regexp.MustCompile(`go test -run='\^\$' -fuzz=(\S+) -fuzztime=\S+ (\./\S+)`).FindAllSubmatch(contracts, -1) {
		pattern := strings.Trim(string(m[1]), `'"`)
		re, err := regexp.Compile(pattern)
		if err != nil {
			t.Fatalf("contracts workflow fuzz pattern %q: %v", pattern, err)
		}
		steps = append(steps, step{pkg: string(m[2]), pattern: re})
	}
	if len(steps) == 0 {
		t.Fatal("found no fuzz step in the contracts workflow")
	}
	tracked, err := trackedFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	// A fuzz target is a top-level function named Fuzz... whose one parameter
	// is a *testing.F.
	target := regexp.MustCompile(`(?m)^func (Fuzz[A-Za-z0-9_]*)\(\w+ \*testing\.F\)`)
	targets := map[string][]string{} // package -> fuzz targets
	for _, name := range tracked {
		if !strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		pkg := "./" + filepath.ToSlash(filepath.Dir(name))
		for _, m := range target.FindAllSubmatch(b, -1) {
			targets[pkg] = append(targets[pkg], string(m[1]))
		}
	}
	var missing []string
	for pkg, names := range targets {
		for _, name := range names {
			if smoke[pkg] {
				continue
			}
			named := false
			for _, s := range steps {
				if s.pkg == pkg && s.pattern.MatchString(name) {
					named = true
				}
			}
			if !named {
				missing = append(missing, name+" in "+pkg)
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("fuzz targets that no CI job fuzzes: %s; add the package to GO_FUZZ_PACKAGES in mk/go.mk", strings.Join(missing, ", "))
	}
	for pkg := range smoke {
		if len(targets[pkg]) == 0 {
			t.Errorf("%s is in GO_FUZZ_PACKAGES but holds no fuzz target", pkg)
		}
	}
	// go test -fuzz runs only when its pattern matches exactly one target.
	for _, s := range steps {
		var matched []string
		for _, name := range targets[s.pkg] {
			if s.pattern.MatchString(name) {
				matched = append(matched, name)
			}
		}
		if len(matched) != 1 {
			t.Errorf("contracts workflow fuzzes %q in %s, which matches %d fuzz targets %v; want exactly one", s.pattern, s.pkg, len(matched), matched)
		}
	}
}
