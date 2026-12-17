package handover_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const centralBundleScript = "deploy/central/build-dist.sh"

// bundlePrograms returns the package directories in the script's programs
// array, in order.
func bundlePrograms(t *testing.T, script string) []string {
	t.Helper()
	_, rest, ok := strings.Cut(script, "\nprograms=(\n")
	if !ok {
		t.Fatalf("%s has no programs=( array", centralBundleScript)
	}
	body, _, ok := strings.Cut(rest, "\n)\n")
	if !ok {
		t.Fatalf("%s programs array is not closed", centralBundleScript)
	}
	return strings.Fields(body)
}

// guideInstalledPrograms returns the binaries that first-deployment Step 2
// installs into /usr/local/bin, in order.
func guideInstalledPrograms(t *testing.T, root string) []string {
	t.Helper()
	step := strings.Join(markdownSection(t, readOwnedDoc(t, root, "docs/handover/first-deployment.md"), "## Step 2. "), "\n")
	var found [][]string
	for _, line := range strings.Split(step, "\n") {
		words := strings.Fields(line)
		if len(words) > 6 && slices.Equal(words[:6], []string{"install", "-o", "root", "-g", "root", "-m"}) && words[len(words)-1] == "/usr/local/bin/" {
			found = append(found, words[7:len(words)-1])
		}
	}
	if len(found) != 1 {
		t.Fatalf("first-deployment Step 2 has %d commands installing into /usr/local/bin, want 1", len(found))
	}
	return found[0]
}

// shippedCentralUnits lists the unit files under deploy/central/systemd.
func shippedCentralUnits(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "deploy", "central", "systemd"))
	if err != nil {
		t.Fatal(err)
	}
	var units []string
	for _, e := range entries {
		if ext := filepath.Ext(e.Name()); !e.IsDir() && (ext == ".service" || ext == ".timer") {
			units = append(units, e.Name())
		}
	}
	return units
}

// TestHandover_CentralBundleScriptBuildsWhatTheGuideInstalls keeps the
// bundle script's program list equal, in order, to the binaries the first
// deployment guide installs into /usr/local/bin, and requires each entry to be
// a main package named after its binary.
func TestHandover_CentralBundleScriptBuildsWhatTheGuideInstalls(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, centralBundleScript))
	if err != nil {
		t.Fatal(err)
	}
	programs := bundlePrograms(t, string(raw))
	var names []string
	for _, dir := range programs {
		names = append(names, filepath.Base(dir))
		files, err := filepath.Glob(filepath.Join(root, dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		pkgs := map[string]bool{}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.PackageClauseOnly)
			if err != nil {
				t.Fatalf("%s: %v", dir, err)
			}
			pkgs[f.Name.Name] = true
		}
		if !pkgs["main"] || len(pkgs) != 1 {
			t.Errorf("%s is not a main package", dir)
		}
	}
	if want := guideInstalledPrograms(t, root); !slices.Equal(names, want) {
		t.Errorf("%s builds %q\nfirst-deployment Step 2 installs %q", centralBundleScript, names, want)
	}
}

// TestHandover_CentralBundleScriptWritesACheckedBundle runs the script into a
// temporary folder. The folder must hold every program and every shipped
// central unit, and central.sha256 must list exactly those files with their
// real digests. A wrong architecture is refused before anything is built.
func TestHandover_CentralBundleScriptWritesACheckedBundle(t *testing.T) {
	if testing.Short() {
		t.Skip("builds every central binary")
	}
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, centralBundleScript))
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, dir := range bundlePrograms(t, string(raw)) {
		want = append(want, filepath.Base(dir))
	}
	want = append(want, shippedCentralUnits(t, root)...)

	refused := filepath.Join(t.TempDir(), "refused")
	cmd := exec.Command("bash", filepath.Join(root, centralBundleScript), "-arch", "386", "-out", refused)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err == nil || cmd.ProcessState.ExitCode() != 2 {
		t.Fatalf("-arch 386 = %v, want exit 2", err)
	}
	if !strings.Contains(stderr.String(), "-arch must be amd64 or arm64") {
		t.Errorf("-arch 386 said %q", stderr.String())
	}
	if _, err := os.Stat(refused); !os.IsNotExist(err) {
		t.Errorf("-arch 386 created the output folder (%v)", err)
	}

	out := filepath.Join(t.TempDir(), "dist")
	cmd = exec.Command("bash", filepath.Join(root, centralBundleScript), "-arch", "amd64", "-out", out)
	cmd.Dir = t.TempDir()
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", centralBundleScript, err, output)
	}
	sums, err := os.ReadFile(filepath.Join(out, "central.sha256"))
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, line := range strings.Split(strings.TrimSuffix(string(sums), "\n"), "\n") {
		digest, name, ok := strings.Cut(line, "  ")
		if !ok {
			t.Fatalf("central.sha256 line %q", line)
		}
		file, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(file); hex.EncodeToString(sum[:]) != digest {
			t.Errorf("central.sha256 digest for %s does not match the file", name)
		}
		listed = append(listed, name)
	}
	slices.Sort(listed)
	slices.Sort(want)
	if !slices.Equal(listed, want) {
		t.Errorf("central.sha256 lists %q, want %q", listed, want)
	}
}
