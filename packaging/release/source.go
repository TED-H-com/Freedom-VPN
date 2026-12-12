package release

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// SourceFiles lists the repository files a rebuild of the binaries needs:
// every file go list reports for the main module's packages each binary
// links (Go, assembly and embedded files, without tests), go.mod, go.sum
// when the module has one, and the extra repository paths given (the release tree's other files and
// the product licence). The checkout must be clean and at rev, so that what
// go list sees is what git archive will write.
func SourceFiles(goRoot, repo, rev string, binaries []Binary, extra []string) ([]string, error) {
	if !gitRevision.MatchString(rev) {
		return nil, fmt.Errorf("release: source revision %q is not a full git revision", rev)
	}
	head, err := gitOutput(repo, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(head) != rev {
		return nil, fmt.Errorf("release: checkout %s is at %s, but the binaries were built from %s", repo, strings.TrimSpace(head), rev)
	}
	status, err := gitOutput(repo, "status", "--porcelain")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(status) != "" {
		return nil, fmt.Errorf("release: checkout %s has changes; the source archive is written from a clean checkout", repo)
	}
	top, err := gitOutput(repo, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(strings.TrimSpace(top))
	if err != nil {
		return nil, err
	}
	type target struct{ goos, goarch string }
	pkgs := map[target]map[string]bool{}
	for _, b := range binaries {
		goos, _ := setting(b.Info, "GOOS")
		goarch, _ := setting(b.Info, "GOARCH")
		t := target{goos, goarch}
		if pkgs[t] == nil {
			pkgs[t] = map[string]bool{}
		}
		pkgs[t][b.Info.Path] = true
	}
	files := map[string]bool{"go.mod": true}
	if _, err := os.Stat(filepath.Join(root, "go.sum")); err == nil {
		files["go.sum"] = true
	}
	for _, e := range extra {
		files[filepath.ToSlash(filepath.Clean(e))] = true
	}
	targets := make([]target, 0, len(pkgs))
	for t := range pkgs {
		targets = append(targets, t)
	}
	sort.Slice(targets, func(i, j int) bool {
		return targets[i].goos+"/"+targets[i].goarch < targets[j].goos+"/"+targets[j].goarch
	})
	for _, t := range targets {
		args := []string{"list", "-deps", "-json=Dir,ImportPath,Module,GoFiles,CgoFiles,CFiles,HFiles,SFiles,SysoFiles,EmbedFiles"}
		for p := range pkgs[t] {
			args = append(args, p)
		}
		sort.Strings(args[3:])
		cmd := exec.Command(filepath.Join(goRoot, "bin", "go"), args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GOOS="+t.goos, "GOARCH="+t.goarch, "CGO_ENABLED=0", "GOFLAGS=-mod=readonly", "GOTOOLCHAIN=local", "GOWORK=off")
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("release: go list for %s/%s: %v: %s", t.goos, t.goarch, err, strings.TrimSpace(stderr.String()))
		}
		dec := json.NewDecoder(&stdout)
		for {
			var p struct {
				Dir        string
				ImportPath string
				Module     *struct{ Main bool }
				GoFiles    []string
				CgoFiles   []string
				CFiles     []string
				HFiles     []string
				SFiles     []string
				SysoFiles  []string
				EmbedFiles []string
			}
			if err := dec.Decode(&p); err == io.EOF {
				break
			} else if err != nil {
				return nil, fmt.Errorf("release: go list output: %w", err)
			}
			if p.Module == nil || !p.Module.Main {
				continue
			}
			dir, err := filepath.EvalSymlinks(p.Dir)
			if err != nil {
				return nil, err
			}
			rel, err := filepath.Rel(root, dir)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil, fmt.Errorf("release: package %s is outside the checkout", p.ImportPath)
			}
			for _, list := range [][]string{p.GoFiles, p.CgoFiles, p.CFiles, p.HFiles, p.SFiles, p.SysoFiles, p.EmbedFiles} {
				for _, f := range list {
					files[filepath.ToSlash(filepath.Join(rel, f))] = true
				}
			}
		}
	}
	out := make([]string, 0, len(files))
	for f := range files {
		out = append(out, f)
	}
	sort.Strings(out)
	return out, nil
}

func gitOutput(repo string, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("release: git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// SourceArchive writes the listed repository files at one git revision as a
// tar.zst for the release's source_url (§13.3). The tar stream is git
// archive's, so every entry carries the commit time; the zstd encoder uses
// the same fixed settings as PackageDir. Running it twice on the same
// revision and file list writes the same bytes with the same git version. A
// listed path that is not in the revision fails the archive.
func SourceArchive(repo, rev, prefix string, files []string, out string) error {
	if !gitRevision.MatchString(rev) {
		return fmt.Errorf("release: source revision %q is not a full git revision", rev)
	}
	if prefix == "" || strings.ContainsAny(prefix, "/\\") || prefix == "." || prefix == ".." {
		return fmt.Errorf("release: source prefix %q must be one path segment", prefix)
	}
	if len(files) == 0 {
		return fmt.Errorf("release: source archive needs at least one file")
	}
	tmp := out + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	enc, err := zstd.NewWriter(f, zstdOptions()...)
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	args := append([]string{"-C", repo, "archive", "--format=tar", "--prefix=" + prefix + "/", rev, "--"}, files...)
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_LITERAL_PATHSPECS=1")
	cmd.Stdout = enc
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = enc.Close()
		return fmt.Errorf("release: git archive %s: %v: %s", rev, err, strings.TrimSpace(stderr.String()))
	}
	if err := enc.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, out); err != nil {
		return err
	}
	ok = true
	return nil
}
