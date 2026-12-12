package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/TED-H-com/Freedom-VPN/packaging/release"
)

type includeFlags []string

func (i *includeFlags) String() string { return "" }

func (i *includeFlags) Set(v string) error {
	if v == "" {
		return fmt.Errorf("-include needs a repository path")
	}
	*i = append(*i, v)
	return nil
}

// cmdEvidence writes sbom.spdx.json, NOTICES.txt and source.tar.zst for the
// packaged artifacts (§13.3). It prints the source revision to put in
// build-input.json as source_commit, each file's sha256, and the component
// licence inventory.
func cmdEvidence(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("evidence", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var artifacts artifactFlags
	fs.Var(&artifacts, "artifact", "arch=path of a packaged release artifact, repeatable")
	repo := fs.String("repo", ".", "git checkout the binaries were built from")
	modCache := fs.String("modcache", "", "GOMODCACHE of the build (go env GOMODCACHE)")
	goRoot := fs.String("goroot", "", "GOROOT of the toolchain that built the binaries (go env GOROOT)")
	baseURL := fs.String("base-url", "", "https directory the release is published under, ending in /")
	name := fs.String("name", "", "SPDX document name (default: freedom-vpn-node-<revision>)")
	created := fs.Int64("created", 0, "SPDX creation time, unix seconds")
	outDir := fs.String("out-dir", "", "directory for the three evidence files")
	var includes includeFlags
	fs.Var(&includes, "include", "extra repository path for the source archive, repeatable (the release tree's non-binary files)")
	review := fs.String("license-review", "", "reviewed licence declarations, JSON from path@version to {license, reason}")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(artifacts) == 0 || *modCache == "" || *goRoot == "" || *baseURL == "" || *created <= 0 || *outDir == "" {
		return fmt.Errorf("evidence requires -artifact, -modcache, -goroot, -base-url, -created and -out-dir")
	}
	var reviews map[string]release.LicenseReview
	if *review != "" {
		var err error
		if reviews, err = release.LoadLicenseReviews(*review); err != nil {
			return err
		}
	}
	req := release.EvidenceRequest{
		SourceDir:      *repo,
		ModCache:       *modCache,
		GoRoot:         *goRoot,
		BaseURL:        *baseURL,
		Name:           *name,
		Created:        time.Unix(*created, 0).UTC(),
		LicenseReviews: reviews,
	}
	for _, a := range artifacts {
		req.Artifacts = append(req.Artifacts, release.EvidenceArtifact{Arch: a.arch, Path: a.path})
	}
	ev, err := release.BuildEvidence(req)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}
	sbomPath := filepath.Join(*outDir, release.SBOMFile)
	noticesPath := filepath.Join(*outDir, release.NoticesFile)
	sourcePath := filepath.Join(*outDir, release.SourceFile)
	if err := release.WriteFile(sbomPath, ev.SBOM); err != nil {
		return err
	}
	if err := release.WriteFile(noticesPath, ev.Notices); err != nil {
		return err
	}
	extra := append([]string(nil), includes...)
	for _, c := range ev.Components {
		if c.Kind == "product" {
			extra = append(extra, c.LicenseFiles...)
		}
	}
	files, err := release.SourceFiles(*goRoot, *repo, ev.Revision, ev.Binaries, extra)
	if err != nil {
		return err
	}
	if err := release.SourceArchive(*repo, ev.Revision, "freedom-vpn-"+ev.Revision[:12], files, sourcePath); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "source_commit=%s\nsource_files=%d\n", ev.Revision, len(files))
	for _, p := range []string{sbomPath, noticesPath, sourcePath} {
		sum, _, err := hashOut(p)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s sha256=%s\n", filepath.Base(p), sum)
	}
	for _, c := range ev.Components {
		label := c.Path
		if c.Kind == "stdlib" {
			label = "Go standard library"
		}
		mark := ""
		if c.Overridden {
			mark = " (reviewed)"
		}
		fmt.Fprintf(stdout, "component %s %s %s%s\n", label, c.Version, c.License, mark)
	}
	return nil
}
