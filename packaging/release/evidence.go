package release

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Release evidence (§13.3): the files a release manifest's evidence block
// points at. They are written next to the two artifacts and published under
// the same base URL.
const (
	SBOMFile    = "sbom.spdx.json"
	NoticesFile = "NOTICES.txt"
	SourceFile  = "source.tar.zst"
)

// maxArtifactEntry bounds one file read out of an artifact while looking for
// Go build information. Node binaries are tens of megabytes.
const maxArtifactEntry = 512 << 20

// EvidenceArtifact is one packaged release artifact, as the build machine
// wrote it with PackageDir.
type EvidenceArtifact struct {
	Arch string
	Path string
}

// EvidenceRequest describes the release whose evidence is produced. The SBOM
// and notices are built from the Go build information inside the packaged
// artifacts, so they describe exactly the bytes that ship.
type EvidenceRequest struct {
	Artifacts []EvidenceArtifact
	// SourceDir is the repository checkout the binaries were built from.
	// Its top-level LICENSE is the product's licence.
	SourceDir string
	// ModCache is GOMODCACHE on the build machine. Each module's licence
	// files are read from its extracted directory there.
	ModCache string
	// GoRoot is the toolchain that built the binaries. Its VERSION must
	// match the binaries' Go version; its LICENSE covers the standard
	// library compiled into them.
	GoRoot string
	// BaseURL is the https directory the release is published under, with a
	// trailing slash. The SBOM namespace and the product's download location
	// are derived from it.
	BaseURL string
	// Name is the SPDX document name. Empty means a name built from the
	// source revision.
	Name string
	// Created is the SPDX creation time. It is supplied, not read from the
	// clock, so that two runs over the same inputs write the same bytes.
	Created time.Time
	// LicenseReviews declares the licence of a component version whose
	// licence files the classifier cannot name, after a person has read
	// them. Keys are "path@version"; the standard library is
	// "stdlib@<go version>".
	LicenseReviews map[string]LicenseReview
}

// LicenseReview is one reviewed licence declaration. Reason says what the
// reviewer read, and goes into the SBOM's licence comment.
type LicenseReview struct {
	License string `json:"license"`
	Reason  string `json:"reason"`
}

// LoadLicenseReviews reads a reviewed-licence file: a JSON object from
// "path@version" to LicenseReview. Every entry needs an SPDX expression and
// a reason.
func LoadLicenseReviews(file string) (map[string]LicenseReview, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var out map[string]LicenseReview
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("release: %s: %w", file, err)
	}
	for k, r := range out {
		p, v, ok := strings.Cut(k, "@")
		if !ok || p == "" || v == "" {
			return nil, fmt.Errorf("release: %s: key %q must be path@version", file, k)
		}
		if !spdxLicenseID.MatchString(r.License) {
			return nil, fmt.Errorf("release: %s: %s: %q is not an SPDX licence expression", file, k, r.License)
		}
		if strings.TrimSpace(r.Reason) == "" {
			return nil, fmt.Errorf("release: %s: %s needs a reason", file, k)
		}
	}
	return out, nil
}

// Component is one entry in the release's component licence inventory.
type Component struct {
	Kind         string // "product", "stdlib" or "module"
	Path         string
	Version      string
	Sum          string // go.sum h1: hash, modules only
	License      string // SPDX expression
	Overridden   bool
	Reason       string // review reason when Overridden
	LicenseFiles []string
	files        []licenseFile
	binaries     []string // SPDX ids of the binaries that link it
}

func (c *Component) key() string { return c.Path + "@" + c.Version }

// Binary is one Go executable found inside an artifact.
type Binary struct {
	Arch   string
	Name   string // path inside the artifact
	SHA256 string
	Size   int64
	Info   *debug.BuildInfo
}

// Evidence is the result of BuildEvidence.
type Evidence struct {
	Revision    string
	GoVersion   string
	MainPath    string
	MainVersion string
	Binaries    []Binary
	Components  []Component
	SBOM        []byte
	Notices     []byte
}

type artifactRecord struct {
	Arch     string
	FileName string
	SHA256   string
	Binaries []Binary
	Others   []string // regular files that are not executables
}

// BuildEvidence reads the artifacts and writes the SPDX SBOM and the
// notices. It refuses a build that is not reproducible from a clean
// checkout, binaries that disagree on source or toolchain, and any component
// whose licence it cannot name without an override.
func BuildEvidence(req EvidenceRequest) (*Evidence, error) {
	if err := checkBaseURL(req.BaseURL); err != nil {
		return nil, err
	}
	if req.Created.IsZero() {
		return nil, errors.New("release: evidence needs a creation time")
	}
	if len(req.Artifacts) == 0 {
		return nil, errors.New("release: evidence needs at least one artifact")
	}
	arts := append([]EvidenceArtifact(nil), req.Artifacts...)
	sort.Slice(arts, func(i, j int) bool { return arts[i].Arch < arts[j].Arch })
	for i := 1; i < len(arts); i++ {
		if arts[i-1].Arch == arts[i].Arch {
			return nil, fmt.Errorf("release: artifact %s given twice", arts[i].Arch)
		}
	}
	var records []artifactRecord
	for _, a := range arts {
		rec, err := readArtifact(a)
		if err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	return buildEvidence(req, records)
}

func checkBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("release: base URL: %w", err)
	}
	if u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/") {
		return fmt.Errorf("release: base URL %q must be an https directory ending in /, with no query or fragment", raw)
	}
	return nil
}

var elfMagic = []byte{0x7f, 'E', 'L', 'F'}

// readArtifact lists a release tar.zst and reads the Go build information of
// every executable in it. An ELF file without Go build information is
// refused: the SBOM could not account for it.
func readArtifact(a EvidenceArtifact) (artifactRecord, error) {
	rec := artifactRecord{Arch: a.Arch, FileName: filepath.Base(a.Path)}
	sum, _, err := fileSHA256(a.Path)
	if err != nil {
		return rec, fmt.Errorf("release: artifact %s: %w", a.Arch, err)
	}
	rec.SHA256 = sum
	f, err := os.Open(a.Path)
	if err != nil {
		return rec, err
	}
	defer f.Close()
	dec, err := zstd.NewReader(f)
	if err != nil {
		return rec, fmt.Errorf("release: artifact %s: %w", a.Arch, err)
	}
	defer dec.Close()
	tr := tar.NewReader(dec)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return rec, fmt.Errorf("release: artifact %s: %w", a.Arch, err)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return rec, fmt.Errorf("release: artifact %s: %s is not a regular file or directory", a.Arch, hdr.Name)
		}
		if hdr.Size > maxArtifactEntry {
			return rec, fmt.Errorf("release: artifact %s: %s is larger than %d bytes", a.Arch, hdr.Name, maxArtifactEntry)
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxArtifactEntry+1))
		if err != nil {
			return rec, fmt.Errorf("release: artifact %s: %s: %w", a.Arch, hdr.Name, err)
		}
		name := path.Clean(hdr.Name)
		if !bytes.HasPrefix(data, elfMagic) {
			rec.Others = append(rec.Others, name)
			continue
		}
		info, err := buildinfo.Read(bytes.NewReader(data))
		if err != nil {
			return rec, fmt.Errorf("release: artifact %s: %s is an executable without Go build information (%v); the SBOM cannot account for it", a.Arch, name, err)
		}
		h := sha256.Sum256(data)
		rec.Binaries = append(rec.Binaries, Binary{Arch: a.Arch, Name: name, SHA256: hex.EncodeToString(h[:]), Size: int64(len(data)), Info: info})
	}
	if len(rec.Binaries) == 0 {
		return rec, fmt.Errorf("release: artifact %s holds no Go executables", a.Arch)
	}
	sort.Slice(rec.Binaries, func(i, j int) bool { return rec.Binaries[i].Name < rec.Binaries[j].Name })
	sort.Strings(rec.Others)
	return rec, nil
}

var gitRevision = regexp.MustCompile(`^[0-9a-f]{40}$`)

func setting(info *debug.BuildInfo, key string) (string, bool) {
	for _, s := range info.Settings {
		if s.Key == key {
			return s.Value, true
		}
	}
	return "", false
}

// checkBinaries enforces what makes the evidence true for every binary: one
// main module at one clean git revision, one Go version, and the release
// build flags (§13.3; AGENTS.md §3: CGO_ENABLED=0, -trimpath).
func checkBinaries(records []artifactRecord) (rev, goVersion, mainPath, mainVersion string, err error) {
	first := true
	for _, rec := range records {
		for _, b := range rec.Binaries {
			where := rec.Arch + "/" + b.Name
			want := map[string]string{"vcs": "git", "vcs.modified": "false", "-trimpath": "true", "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": rec.Arch}
			keys := make([]string, 0, len(want))
			for k := range want {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				got, ok := setting(b.Info, k)
				if !ok {
					return "", "", "", "", fmt.Errorf("release: %s has no %s build setting; build from a git checkout with -trimpath and CGO_ENABLED=0", where, k)
				}
				if got != want[k] {
					return "", "", "", "", fmt.Errorf("release: %s was built with %s=%s, want %s", where, k, got, want[k])
				}
			}
			r, _ := setting(b.Info, "vcs.revision")
			if !gitRevision.MatchString(r) {
				return "", "", "", "", fmt.Errorf("release: %s has no full git revision", where)
			}
			if first {
				rev, goVersion, mainPath, mainVersion = r, b.Info.GoVersion, b.Info.Main.Path, b.Info.Main.Version
				first = false
				continue
			}
			switch {
			case r != rev:
				return "", "", "", "", fmt.Errorf("release: %s was built from %s, other binaries from %s", where, r, rev)
			case b.Info.GoVersion != goVersion:
				return "", "", "", "", fmt.Errorf("release: %s was built with %s, other binaries with %s", where, b.Info.GoVersion, goVersion)
			case b.Info.Main.Path != mainPath || b.Info.Main.Version != mainVersion:
				return "", "", "", "", fmt.Errorf("release: %s belongs to %s %s, other binaries to %s %s", where, b.Info.Main.Path, b.Info.Main.Version, mainPath, mainVersion)
			}
		}
	}
	return rev, goVersion, mainPath, mainVersion, nil
}

// moduleDir is the extracted module's directory in GOMODCACHE. Upper-case
// letters are escaped as "!" plus the lower-case letter, as the go command
// does.
func moduleDir(cache, modPath, version string) string {
	return filepath.Join(cache, filepath.FromSlash(escapeModule(modPath))+"@"+escapeModule(version))
}

func buildEvidence(req EvidenceRequest, records []artifactRecord) (*Evidence, error) {
	rev, goVersion, mainPath, mainVersion, err := checkBinaries(records)
	if err != nil {
		return nil, err
	}
	ev := &Evidence{Revision: rev, GoVersion: goVersion, MainPath: mainPath, MainVersion: mainVersion}
	for _, rec := range records {
		ev.Binaries = append(ev.Binaries, rec.Binaries...)
	}
	name := req.Name
	if name == "" {
		name = "freedom-vpn-node-" + rev[:12]
	}

	product := &Component{Kind: "product", Path: mainPath, Version: mainVersion}
	stdlib := &Component{Kind: "stdlib", Path: "stdlib", Version: goVersion}
	modules := map[string]*Component{}
	for _, rec := range records {
		for _, b := range rec.Binaries {
			id := binarySPDXID(rec.Arch, b.Name)
			product.binaries = append(product.binaries, id)
			stdlib.binaries = append(stdlib.binaries, id)
			for _, d := range b.Info.Deps {
				m := d
				if d.Replace != nil {
					m = d.Replace
				}
				if m.Version == "" {
					return nil, fmt.Errorf("release: %s/%s uses %s from a local directory; a release builds only from published module versions", rec.Arch, b.Name, d.Path)
				}
				c, ok := modules[m.Path]
				if !ok {
					c = &Component{Kind: "module", Path: m.Path, Version: m.Version, Sum: m.Sum}
					modules[m.Path] = c
				} else if c.Version != m.Version || c.Sum != m.Sum {
					return nil, fmt.Errorf("release: %s is linked at %s in %s/%s and at %s elsewhere", m.Path, m.Version, rec.Arch, b.Name, c.Version)
				}
				c.binaries = append(c.binaries, id)
			}
		}
	}

	if v, err := os.ReadFile(filepath.Join(req.GoRoot, "VERSION")); err != nil {
		return nil, fmt.Errorf("release: toolchain: %w", err)
	} else if line, _, _ := strings.Cut(string(v), "\n"); strings.TrimSpace(line) != goVersion {
		return nil, fmt.Errorf("release: toolchain at %s is %s, but the binaries were built with %s", req.GoRoot, strings.TrimSpace(line), goVersion)
	}

	comps := []*Component{product, stdlib}
	paths := make([]string, 0, len(modules))
	for p := range modules {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		comps = append(comps, modules[p])
	}
	known := map[string]bool{}
	for _, c := range comps {
		known[c.key()] = true
	}
	var stale []string
	for k, r := range req.LicenseReviews {
		if !known[k] {
			stale = append(stale, k)
		}
		if !spdxLicenseID.MatchString(r.License) || strings.TrimSpace(r.Reason) == "" {
			return nil, fmt.Errorf("release: licence review for %s needs an SPDX expression and a reason", k)
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		return nil, fmt.Errorf("release: licence reviews for versions that are not in this release: %s; review the versions that ship and replace these entries", strings.Join(stale, ", "))
	}
	var unknown []string
	for _, c := range comps {
		dir := req.SourceDir
		switch c.Kind {
		case "stdlib":
			dir = req.GoRoot
		case "module":
			dir = moduleDir(req.ModCache, c.Path, c.Version)
		}
		files, err := readLicenseFiles(dir)
		if err != nil {
			return nil, fmt.Errorf("release: licence files of %s %s: %w", c.Path, c.Version, err)
		}
		if len(files) == 0 {
			unknown = append(unknown, fmt.Sprintf("%s %s has no licence file at %s", c.Path, c.Version, dir))
			continue
		}
		c.files = files
		for _, f := range files {
			c.LicenseFiles = append(c.LicenseFiles, f.Name)
		}
		if r, ok := req.LicenseReviews[c.key()]; ok {
			c.License, c.Overridden, c.Reason = r.License, true, r.Reason
			continue
		}
		primary, ok := primaryLicense(files)
		if ok {
			c.License = ClassifyLicense(primary.Text)
		}
		if c.License == "" {
			unknown = append(unknown, fmt.Sprintf("%s %s: licence not recognized in %s", c.Path, c.Version, strings.Join(c.LicenseFiles, ", ")))
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("release: read these licences and record each in the licence review file:\n  %s", strings.Join(unknown, "\n  "))
	}
	for _, c := range comps {
		ev.Components = append(ev.Components, *c)
	}

	if ev.SBOM, err = buildSBOM(req, name, rev, records, comps); err != nil {
		return nil, err
	}
	ev.Notices = buildNotices(name, rev, comps)
	return ev, nil
}

// SPDX 2.3 JSON. Only the fields this document fills are declared.
type spdxDocument struct {
	SPDXVersion       string             `json:"spdxVersion"`
	DataLicense       string             `json:"dataLicense"`
	SPDXID            string             `json:"SPDXID"`
	Name              string             `json:"name"`
	DocumentNamespace string             `json:"documentNamespace"`
	CreationInfo      spdxCreationInfo   `json:"creationInfo"`
	DocumentDescribes []string           `json:"documentDescribes"`
	Packages          []spdxPackage      `json:"packages"`
	Relationships     []spdxRelationship `json:"relationships"`
}

type spdxCreationInfo struct {
	Created  string   `json:"created"`
	Creators []string `json:"creators"`
	Comment  string   `json:"comment,omitempty"`
}

type spdxPackage struct {
	Name                  string            `json:"name"`
	SPDXID                string            `json:"SPDXID"`
	VersionInfo           string            `json:"versionInfo,omitempty"`
	PackageFileName       string            `json:"packageFileName,omitempty"`
	DownloadLocation      string            `json:"downloadLocation"`
	FilesAnalyzed         bool              `json:"filesAnalyzed"`
	Checksums             []spdxChecksum    `json:"checksums,omitempty"`
	SourceInfo            string            `json:"sourceInfo,omitempty"`
	LicenseConcluded      string            `json:"licenseConcluded"`
	LicenseDeclared       string            `json:"licenseDeclared"`
	LicenseComments       string            `json:"licenseComments,omitempty"`
	CopyrightText         string            `json:"copyrightText"`
	Comment               string            `json:"comment,omitempty"`
	ExternalRefs          []spdxExternalRef `json:"externalRefs,omitempty"`
	PrimaryPackagePurpose string            `json:"primaryPackagePurpose"`
}

type spdxChecksum struct {
	Algorithm     string `json:"algorithm"`
	ChecksumValue string `json:"checksumValue"`
}

type spdxExternalRef struct {
	ReferenceCategory string `json:"referenceCategory"`
	ReferenceType     string `json:"referenceType"`
	ReferenceLocator  string `json:"referenceLocator"`
}

type spdxRelationship struct {
	SPDXElementID      string `json:"spdxElementId"`
	RelationshipType   string `json:"relationshipType"`
	RelatedSPDXElement string `json:"relatedSpdxElement"`
}

var spdxIDUnsafe = regexp.MustCompile(`[^A-Za-z0-9.-]+`)

func spdxID(kind, name string) string {
	h := sha256.Sum256([]byte(kind + "\x00" + name))
	return "SPDXRef-" + kind + "-" + strings.Trim(spdxIDUnsafe.ReplaceAllString(name, "-"), "-") + "-" + hex.EncodeToString(h[:4])
}

func binarySPDXID(arch, name string) string { return spdxID("Binary", arch+"/"+name) }

func componentSPDXID(c *Component) string {
	switch c.Kind {
	case "product":
		return spdxID("Product", c.Path)
	case "stdlib":
		return spdxID("GoStdlib", c.Version)
	}
	return spdxID("GoModule", c.Path+"@"+c.Version)
}

func buildSBOM(req EvidenceRequest, name, rev string, records []artifactRecord, comps []*Component) ([]byte, error) {
	doc := spdxDocument{
		SPDXVersion:       "SPDX-2.3",
		DataLicense:       "CC0-1.0",
		SPDXID:            "SPDXRef-DOCUMENT",
		Name:              name,
		DocumentNamespace: req.BaseURL + SBOMFile,
		CreationInfo: spdxCreationInfo{
			Created:  req.Created.UTC().Format(time.RFC3339),
			Creators: []string{"Tool: fvpn-release"},
			Comment:  "Built from the Go build information inside the release artifacts. Licences are read from each component's licence files; licenseConcluded is left for review.",
		},
		Packages:      []spdxPackage{},
		Relationships: []spdxRelationship{},
	}
	rel := func(a, typ, b string) {
		doc.Relationships = append(doc.Relationships, spdxRelationship{SPDXElementID: a, RelationshipType: typ, RelatedSPDXElement: b})
	}
	product := comps[0]
	productID := componentSPDXID(product)
	for _, rec := range records {
		artID := spdxID("Artifact", rec.FileName)
		doc.DocumentDescribes = append(doc.DocumentDescribes, artID)
		doc.Packages = append(doc.Packages, spdxPackage{
			Name:                  rec.FileName,
			SPDXID:                artID,
			PackageFileName:       rec.FileName,
			DownloadLocation:      req.BaseURL + rec.FileName,
			Checksums:             []spdxChecksum{{Algorithm: "SHA256", ChecksumValue: rec.SHA256}},
			LicenseConcluded:      "NOASSERTION",
			LicenseDeclared:       "NOASSERTION",
			CopyrightText:         "NOASSERTION",
			Comment:               "Release artifact for linux/" + rec.Arch + ".",
			PrimaryPackagePurpose: "ARCHIVE",
		})
		rel("SPDXRef-DOCUMENT", "DESCRIBES", artID)
		for _, b := range rec.Binaries {
			id := binarySPDXID(rec.Arch, b.Name)
			doc.Packages = append(doc.Packages, spdxPackage{
				Name:                  path.Base(b.Name),
				SPDXID:                id,
				VersionInfo:           product.Version,
				PackageFileName:       b.Name,
				DownloadLocation:      "NOASSERTION",
				Checksums:             []spdxChecksum{{Algorithm: "SHA256", ChecksumValue: b.SHA256}},
				SourceInfo:            "built from " + b.Info.Path + " at git revision " + rev + " with " + b.Info.GoVersion,
				LicenseConcluded:      "NOASSERTION",
				LicenseDeclared:       "NOASSERTION",
				CopyrightText:         "NOASSERTION",
				PrimaryPackagePurpose: "APPLICATION",
			})
			rel(artID, "CONTAINS", id)
		}
		if len(rec.Others) > 0 {
			rel(artID, "CONTAINS", productID)
		}
	}
	for _, c := range comps {
		p := spdxPackage{
			Name:             c.Path,
			SPDXID:           componentSPDXID(c),
			VersionInfo:      c.Version,
			DownloadLocation: "NOASSERTION",
			LicenseConcluded: "NOASSERTION",
			LicenseDeclared:  c.License,
			CopyrightText:    "NOASSERTION",
		}
		switch c.Kind {
		case "product":
			p.DownloadLocation = req.BaseURL + SourceFile
			p.SourceInfo = "git revision " + rev + "; " + SourceFile + " holds the files a rebuild of these binaries needs"
			p.PrimaryPackagePurpose = "SOURCE"
			p.ExternalRefs = []spdxExternalRef{{ReferenceCategory: "PACKAGE-MANAGER", ReferenceType: "purl", ReferenceLocator: "pkg:golang/" + c.Path + "@" + c.Version}}
		case "stdlib":
			p.Name = "Go standard library"
			p.PrimaryPackagePurpose = "LIBRARY"
			p.ExternalRefs = []spdxExternalRef{{ReferenceCategory: "PACKAGE-MANAGER", ReferenceType: "purl", ReferenceLocator: "pkg:golang/stdlib@" + c.Version}}
		default:
			p.DownloadLocation = "https://proxy.golang.org/" + escapeModule(c.Path) + "/@v/" + escapeModule(c.Version) + ".zip"
			p.PrimaryPackagePurpose = "LIBRARY"
			p.ExternalRefs = []spdxExternalRef{{ReferenceCategory: "PACKAGE-MANAGER", ReferenceType: "purl", ReferenceLocator: "pkg:golang/" + c.Path + "@" + c.Version}}
			if c.Sum != "" {
				p.Comment = "go.sum " + c.Sum
			}
		}
		comment := "licence files: " + strings.Join(c.LicenseFiles, ", ")
		if c.Overridden {
			comment += "; licence declared after review: " + c.Reason
		}
		p.LicenseComments = comment
		doc.Packages = append(doc.Packages, p)
		for _, b := range c.binaries {
			rel(b, "DEPENDS_ON", p.SPDXID)
		}
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func escapeModule(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('!')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

const noticeRule = "================================================================================"

func buildNotices(name, rev string, comps []*Component) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nLicence notices\n\n", name)
	b.WriteString("This file lists every component compiled into the node binaries of this\nrelease and reproduces the licence and notice files each component ships.\n\n")
	fmt.Fprintf(&b, "Source revision: %s\nProduct source: %s, published beside this file.\n\n", rev, SourceFile)
	b.WriteString("Components\n\n")
	for _, c := range comps {
		label := c.Path
		if c.Kind == "stdlib" {
			label = "Go standard library"
		}
		fmt.Fprintf(&b, "  %s %s (%s)\n", label, c.Version, c.License)
	}
	for _, c := range comps {
		label := c.Path
		if c.Kind == "stdlib" {
			label = "Go standard library"
		}
		fmt.Fprintf(&b, "\n%s\n%s %s (%s)\n%s\n", noticeRule, label, c.Version, c.License, noticeRule)
		for _, f := range c.files {
			fmt.Fprintf(&b, "\n--- %s ---\n\n", f.Name)
			text := strings.ReplaceAll(f.Text, "\r\n", "\n")
			b.WriteString(strings.TrimRight(text, "\n"))
			b.WriteString("\n")
		}
	}
	return []byte(b.String())
}
