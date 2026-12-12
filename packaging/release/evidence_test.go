package release

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Licence texts used as fixtures. They are the standard texts with
// placeholder copyright lines.
const (
	testMIT = `MIT License

Copyright (c) 2026 Example Authors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
`
	testBSD2 = `Copyright (c) 2026 Example Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
`
	testBSD3Clause = `   * Neither the name of Example nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.
`
	testBSD4Clause = `   * All advertising materials mentioning features or use of this software
must display the following acknowledgement.
`
	testISC = `Copyright (c) 2026 Example Authors

Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted, provided that the above
copyright notice and this permission notice appear in all copies.
`
	testMPL = "Mozilla Public License Version 2.0\n==================================\n"
)

func testApache(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "LICENSE"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestClassifyLicense(t *testing.T) {
	apache := testApache(t)
	cases := []struct {
		name, text, want string
	}{
		{"apache", apache, "Apache-2.0"},
		{"mit", testMIT, "MIT"},
		{"bsd2", testBSD2, "BSD-2-Clause"},
		{"bsd3", testBSD2 + testBSD3Clause, "BSD-3-Clause"},
		{"bsd3 crlf", strings.ReplaceAll(testBSD2+testBSD3Clause, "\n", "\r\n"), "BSD-3-Clause"},
		{"isc", testISC, "ISC"},
		{"mpl", testMPL, "MPL-2.0"},
		{"bsd4 is not accepted", testBSD2 + testBSD4Clause + testBSD3Clause, ""},
		{"two licences in one file", testBSD2 + testBSD3Clause + "\n----\n" + testMIT, ""},
		{"prose", "This software is free to use for good, not evil.", ""},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyLicense(tc.text); got != tc.want {
				t.Fatalf("ClassifyLicense = %q, want %q", got, tc.want)
			}
		})
	}
}

// evidenceFixture is a build machine in miniature: a source checkout, a
// toolchain root and a module cache holding licence files.
type evidenceFixture struct {
	req     EvidenceRequest
	records []artifactRecord
}

const testRev = "0123456789abcdef0123456789abcdef01234567"

func writeTestFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testBuildInfo(t *testing.T, arch, cmd string, extraDeps string, settings map[string]string) *debug.BuildInfo {
	t.Helper()
	base := map[string]string{
		"-trimpath": "true", "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": arch,
		"vcs": "git", "vcs.revision": testRev, "vcs.modified": "false",
	}
	for k, v := range settings {
		if v == "" {
			delete(base, k)
		} else {
			base[k] = v
		}
	}
	var b strings.Builder
	b.WriteString("path\texample.com/product/cmd/" + cmd + "\n")
	b.WriteString("mod\texample.com/product\tv0.0.0-20261212000000-0123456789ab\t\n")
	b.WriteString("dep\texample.com/Upper/mit\tv1.2.0\th1:mitmitmitmitmitmitmitmitmitmitmitmitmitmitm=\n")
	b.WriteString("dep\texample.com/bsd\tv0.3.0\th1:bsdbsdbsdbsdbsdbsdbsdbsdbsdbsdbsdbsdbsdbsdb=\n")
	b.WriteString(extraDeps)
	for _, k := range []string{"-trimpath", "CGO_ENABLED", "GOARCH", "GOOS", "vcs", "vcs.modified", "vcs.revision"} {
		if v, ok := base[k]; ok {
			b.WriteString("build\t" + k + "=" + v + "\n")
		}
	}
	info, err := debug.ParseBuildInfo(b.String())
	if err != nil {
		t.Fatalf("ParseBuildInfo: %v", err)
	}
	// ParseBuildInfo leaves the Go version unset; debug/buildinfo fills it
	// from the binary.
	info.GoVersion = "go1.27.3"
	return info
}

func newEvidenceFixture(t *testing.T) *evidenceFixture {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join(root, "src")
	goroot := filepath.Join(root, "goroot")
	cache := filepath.Join(root, "modcache")
	writeTestFile(t, filepath.Join(src, "LICENSE"), testApache(t))
	writeTestFile(t, filepath.Join(goroot, "VERSION"), "go1.27.3\ntime 2026-10-19T22:20:36Z\n")
	writeTestFile(t, filepath.Join(goroot, "LICENSE"), testBSD2+testBSD3Clause)
	writeTestFile(t, filepath.Join(goroot, "PATENTS"), "Additional IP Rights Grant (Patents)\n")
	// Upper-case module path letters are escaped with "!" in the cache.
	writeTestFile(t, filepath.Join(cache, "example.com", "!upper", "mit@v1.2.0", "LICENSE"), testMIT)
	writeTestFile(t, filepath.Join(cache, "example.com", "bsd@v0.3.0", "LICENSE.md"), testBSD2+testBSD3Clause)
	writeTestFile(t, filepath.Join(cache, "example.com", "bsd@v0.3.0", "LICENSE-THIRD-PARTY"), testISC)
	writeTestFile(t, filepath.Join(cache, "example.com", "bsd@v0.3.0", "README.md"), "not a licence\n")
	f := &evidenceFixture{
		req: EvidenceRequest{
			SourceDir: src, ModCache: cache, GoRoot: goroot,
			BaseURL: "https://releases.example.com/r1/",
			Created: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		},
	}
	for _, arch := range []string{"amd64", "arm64"} {
		rec := artifactRecord{Arch: arch, FileName: "node-ubuntu2404-" + arch + ".tar.zst", SHA256: strings.Repeat("a", 64), Others: []string{"lib/systemd/fvpn-agent.service"}}
		for _, cmd := range []string{"fvpn-agent", "fvpn-updater"} {
			rec.Binaries = append(rec.Binaries, Binary{Arch: arch, Name: cmd, SHA256: strings.Repeat("b", 64), Size: 10, Info: testBuildInfo(t, arch, cmd, "", nil)})
		}
		f.records = append(f.records, rec)
	}
	return f
}

func TestBuildEvidenceDescribesTheArtifacts(t *testing.T) {
	f := newEvidenceFixture(t)
	ev, err := buildEvidence(f.req, f.records)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Revision != testRev || ev.GoVersion != "go1.27.3" || ev.MainPath != "example.com/product" || len(ev.Binaries) != 4 {
		t.Fatalf("evidence = %+v", ev)
	}
	want := []struct{ path, version, license string }{
		{"example.com/product", "v0.0.0-20261212000000-0123456789ab", "Apache-2.0"},
		{"stdlib", "go1.27.3", "BSD-3-Clause"},
		{"example.com/Upper/mit", "v1.2.0", "MIT"},
		{"example.com/bsd", "v0.3.0", "BSD-3-Clause"},
	}
	if len(ev.Components) != len(want) {
		t.Fatalf("components = %+v", ev.Components)
	}
	for i, w := range want {
		c := ev.Components[i]
		if c.Path != w.path || c.Version != w.version || c.License != w.license || c.Overridden {
			t.Errorf("component %d = %s %s %s, want %s %s %s", i, c.Path, c.Version, c.License, w.path, w.version, w.license)
		}
	}
	if got := strings.Join(ev.Components[3].LicenseFiles, ","); got != "LICENSE-THIRD-PARTY,LICENSE.md" {
		t.Errorf("bsd licence files = %s", got)
	}

	var doc spdxDocument
	if err := json.Unmarshal(ev.SBOM, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SPDXVersion != "SPDX-2.3" || doc.DataLicense != "CC0-1.0" || doc.DocumentNamespace != "https://releases.example.com/r1/sbom.spdx.json" || doc.CreationInfo.Created != "2026-12-01T00:00:00Z" || doc.Name != "freedom-vpn-node-0123456789ab" {
		t.Fatalf("document header = %+v", doc)
	}
	ids := map[string]spdxPackage{}
	for _, p := range doc.Packages {
		if _, dup := ids[p.SPDXID]; dup {
			t.Fatalf("duplicate SPDXID %s", p.SPDXID)
		}
		if !strings.HasPrefix(p.SPDXID, "SPDXRef-") || spdxIDUnsafe.MatchString(strings.TrimPrefix(p.SPDXID, "SPDXRef-")) {
			t.Fatalf("bad SPDXID %q", p.SPDXID)
		}
		ids[p.SPDXID] = p
	}
	if len(doc.Packages) != 2+4+4 {
		t.Fatalf("packages = %d, want 2 artifacts, 4 binaries, 4 components", len(doc.Packages))
	}
	depends := map[string]int{}
	for _, r := range doc.Relationships {
		if _, ok := ids[r.RelatedSPDXElement]; !ok {
			t.Fatalf("relationship to unknown element %+v", r)
		}
		if _, ok := ids[r.SPDXElementID]; !ok && r.SPDXElementID != "SPDXRef-DOCUMENT" {
			t.Fatalf("relationship from unknown element %+v", r)
		}
		if r.RelationshipType == "DEPENDS_ON" {
			depends[r.RelatedSPDXElement]++
		}
	}
	for _, p := range doc.Packages {
		if p.PrimaryPackagePurpose == "LIBRARY" || p.PrimaryPackagePurpose == "SOURCE" {
			if depends[p.SPDXID] != 4 {
				t.Errorf("%s is linked by %d binaries, want 4", p.Name, depends[p.SPDXID])
			}
		}
		switch p.Name {
		case "example.com/Upper/mit":
			if p.DownloadLocation != "https://proxy.golang.org/example.com/!upper/mit/@v/v1.2.0.zip" || p.ExternalRefs[0].ReferenceLocator != "pkg:golang/example.com/Upper/mit@v1.2.0" || p.LicenseDeclared != "MIT" || !strings.Contains(p.Comment, "h1:mit") {
				t.Errorf("module package = %+v", p)
			}
		case "example.com/product":
			if p.DownloadLocation != "https://releases.example.com/r1/source.tar.zst" || p.LicenseDeclared != "Apache-2.0" {
				t.Errorf("product package = %+v", p)
			}
		case "node-ubuntu2404-amd64.tar.zst":
			if p.DownloadLocation != "https://releases.example.com/r1/node-ubuntu2404-amd64.tar.zst" || p.Checksums[0].ChecksumValue != strings.Repeat("a", 64) {
				t.Errorf("artifact package = %+v", p)
			}
		}
	}
	if len(doc.DocumentDescribes) != 2 {
		t.Errorf("documentDescribes = %v", doc.DocumentDescribes)
	}

	notices := string(ev.Notices)
	for _, s := range []string{
		"Source revision: " + testRev,
		"example.com/Upper/mit v1.2.0 (MIT)",
		"Go standard library go1.27.3 (BSD-3-Clause)",
		"--- LICENSE-THIRD-PARTY ---",
		"Permission to use, copy, modify, and/or distribute",
		"Additional IP Rights Grant (Patents)",
		"Apache License",
	} {
		if !strings.Contains(notices, s) {
			t.Errorf("notices lack %q", s)
		}
	}
	if strings.Contains(notices, "not a licence") {
		t.Error("notices carry a README")
	}

	again, err := buildEvidence(f.req, f.records)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again.SBOM, ev.SBOM) || !bytes.Equal(again.Notices, ev.Notices) {
		t.Fatal("two runs over the same inputs wrote different evidence")
	}
}

func TestBuildEvidenceLicenseReviews(t *testing.T) {
	f := newEvidenceFixture(t)
	mit := filepath.Join(f.req.ModCache, "example.com", "!upper", "mit@v1.2.0", "LICENSE")
	writeTestFile(t, mit, testMIT+"\n----\n"+testISC)
	if _, err := buildEvidence(f.req, f.records); err == nil || !strings.Contains(err.Error(), "example.com/Upper/mit v1.2.0: licence not recognized in LICENSE") {
		t.Fatalf("unrecognized licence: err = %v", err)
	}
	f.req.LicenseReviews = map[string]LicenseReview{"example.com/Upper/mit@v1.2.0": {License: "MIT AND ISC", Reason: "two sections, both read"}}
	ev, err := buildEvidence(f.req, f.records)
	if err != nil {
		t.Fatal(err)
	}
	c := ev.Components[2]
	if c.License != "MIT AND ISC" || !c.Overridden || !strings.Contains(string(ev.SBOM), "licence declared after review: two sections, both read") {
		t.Fatalf("reviewed component = %+v", c)
	}
	f.req.LicenseReviews["example.com/bsd@v0.2.0"] = LicenseReview{License: "MIT", Reason: "old version"}
	if _, err := buildEvidence(f.req, f.records); err == nil || !strings.Contains(err.Error(), "example.com/bsd@v0.2.0") {
		t.Fatalf("stale review: err = %v", err)
	}
	delete(f.req.LicenseReviews, "example.com/bsd@v0.2.0")
	f.req.LicenseReviews["example.com/Upper/mit@v1.2.0"] = LicenseReview{License: "MIT AND ISC"}
	if _, err := buildEvidence(f.req, f.records); err == nil || !strings.Contains(err.Error(), "needs an SPDX expression and a reason") {
		t.Fatalf("review without reason: err = %v", err)
	}
}

func TestBuildEvidenceRefusals(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, f *evidenceFixture)
		want   string
	}{
		{"dirty checkout", func(t *testing.T, f *evidenceFixture) {
			f.records[1].Binaries[0].Info = testBuildInfo(t, "arm64", "fvpn-agent", "", map[string]string{"vcs.modified": "true"})
		}, "vcs.modified=true, want false"},
		{"no trimpath", func(t *testing.T, f *evidenceFixture) {
			f.records[0].Binaries[1].Info = testBuildInfo(t, "amd64", "fvpn-updater", "", map[string]string{"-trimpath": ""})
		}, "has no -trimpath build setting"},
		{"cgo", func(t *testing.T, f *evidenceFixture) {
			f.records[0].Binaries[0].Info = testBuildInfo(t, "amd64", "fvpn-agent", "", map[string]string{"CGO_ENABLED": "1"})
		}, "CGO_ENABLED=1, want 0"},
		{"wrong architecture", func(t *testing.T, f *evidenceFixture) {
			f.records[0].Binaries[0].Info = testBuildInfo(t, "arm64", "fvpn-agent", "", nil)
		}, "GOARCH=arm64, want amd64"},
		{"no vcs stamp", func(t *testing.T, f *evidenceFixture) {
			f.records[0].Binaries[0].Info = testBuildInfo(t, "amd64", "fvpn-agent", "", map[string]string{"vcs": "", "vcs.modified": "", "vcs.revision": ""})
		}, "has no vcs build setting"},
		{"two revisions", func(t *testing.T, f *evidenceFixture) {
			f.records[1].Binaries[1].Info = testBuildInfo(t, "arm64", "fvpn-updater", "", map[string]string{"vcs.revision": strings.Repeat("f", 40)})
		}, "was built from " + strings.Repeat("f", 40)},
		{"two module versions", func(t *testing.T, f *evidenceFixture) {
			f.records[1].Binaries[0].Info = testBuildInfo(t, "arm64", "fvpn-agent", "dep\texample.com/extra\tv1.0.0\th1:x=\n", nil)
			f.records[1].Binaries[1].Info = testBuildInfo(t, "arm64", "fvpn-updater", "dep\texample.com/extra\tv1.1.0\th1:y=\n", nil)
		}, "example.com/extra is linked at v1.1.0"},
		{"local replace", func(t *testing.T, f *evidenceFixture) {
			f.records[0].Binaries[0].Info = testBuildInfo(t, "amd64", "fvpn-agent", "dep\texample.com/extra\tv1.0.0\t\n=>\t../extra\t\t\n", nil)
		}, "from a local directory"},
		{"toolchain mismatch", func(t *testing.T, f *evidenceFixture) {
			writeTestFile(t, filepath.Join(f.req.GoRoot, "VERSION"), "go1.27.2\n")
		}, "toolchain at"},
		{"module without licence", func(t *testing.T, f *evidenceFixture) {
			f.records[0].Binaries[0].Info = testBuildInfo(t, "amd64", "fvpn-agent", "dep\texample.com/nolicense\tv1.0.0\th1:z=\n", nil)
			writeTestFile(t, filepath.Join(f.req.ModCache, "example.com", "nolicense@v1.0.0", "go.mod"), "module example.com/nolicense\n")
		}, "example.com/nolicense v1.0.0 has no licence file"},
		{"module missing from the cache", func(t *testing.T, f *evidenceFixture) {
			f.records[0].Binaries[0].Info = testBuildInfo(t, "amd64", "fvpn-agent", "dep\texample.com/absent\tv1.0.0\th1:z=\n", nil)
		}, "licence files of example.com/absent v1.0.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newEvidenceFixture(t)
			tc.change(t, f)
			if _, err := buildEvidence(f.req, f.records); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestBuildEvidenceRequestChecks(t *testing.T) {
	for _, base := range []string{"http://releases.example.com/r1/", "https://releases.example.com/r1", "https://releases.example.com/r1/?x=1", "https://user@releases.example.com/r1/", "releases.example.com/r1/"} {
		if _, err := BuildEvidence(EvidenceRequest{BaseURL: base, Created: time.Unix(1, 0), Artifacts: []EvidenceArtifact{{Arch: "amd64", Path: "x"}}}); err == nil || !strings.Contains(err.Error(), "base URL") {
			t.Errorf("base URL %q: err = %v", base, err)
		}
	}
	if _, err := BuildEvidence(EvidenceRequest{BaseURL: "https://releases.example.com/r1/", Artifacts: []EvidenceArtifact{{Arch: "amd64", Path: "x"}}}); err == nil || !strings.Contains(err.Error(), "creation time") {
		t.Errorf("zero creation time: err = %v", err)
	}
	dup := []EvidenceArtifact{{Arch: "amd64", Path: "a"}, {Arch: "amd64", Path: "b"}}
	if _, err := BuildEvidence(EvidenceRequest{BaseURL: "https://releases.example.com/r1/", Created: time.Unix(1, 0), Artifacts: dup}); err == nil || !strings.Contains(err.Error(), "given twice") {
		t.Errorf("duplicate architecture: err = %v", err)
	}
}

func TestLoadLicenseReviews(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, body, want string
	}{
		{"valid", `{"example.com/m@v1.0.0":{"license":"MIT AND ISC","reason":"read both"}}`, ""},
		{"no reason", `{"example.com/m@v1.0.0":{"license":"MIT","reason":" "}}`, "needs a reason"},
		{"no version", `{"example.com/m":{"license":"MIT","reason":"read"}}`, "must be path@version"},
		{"bad expression", `{"example.com/m@v1.0.0":{"license":"MIT, ISC","reason":"read"}}`, "not an SPDX licence expression"},
		{"unknown field", `{"example.com/m@v1.0.0":{"license":"MIT","reason":"read","by":"x"}}`, "unknown field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, tc.name+".json")
			writeTestFile(t, p, tc.body)
			got, err := LoadLicenseReviews(p)
			if tc.want == "" {
				if err != nil || got["example.com/m@v1.0.0"].License != "MIT AND ISC" {
					t.Fatalf("got %v, %v", got, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// The checked-in review file must load; the dry run feeds it to the real
// release build.
func TestLicenseReviewFileLoads(t *testing.T) {
	reviews, err := LoadLicenseReviews("license-review.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(reviews) == 0 {
		t.Fatal("license-review.json is empty")
	}
}

func TestReadArtifact(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(exe, elfMagic) {
		t.Skip("test binary is not ELF on this platform")
	}
	dir := t.TempDir()
	tree := filepath.Join(dir, "tree")
	writeTestFile(t, filepath.Join(tree, "fvpn-test"), string(exe))
	writeTestFile(t, filepath.Join(tree, "lib", "systemd", "fvpn-test.service"), "[Unit]\n")
	out := filepath.Join(dir, "a.tar.zst")
	if err := PackageDir(tree, out, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	rec, err := readArtifact(EvidenceArtifact{Arch: runtime.GOARCH, Path: out})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Binaries) != 1 || rec.Binaries[0].Name != "fvpn-test" || rec.Binaries[0].Info == nil || rec.Binaries[0].Size != int64(len(exe)) || len(rec.Others) != 1 || rec.Others[0] != "lib/systemd/fvpn-test.service" {
		t.Fatalf("record = %+v", rec)
	}
	// A test binary is not a release build, so the evidence refuses it.
	f := newEvidenceFixture(t)
	if _, err := buildEvidence(f.req, []artifactRecord{rec}); err == nil || !strings.Contains(err.Error(), "build setting") && !strings.Contains(err.Error(), "was built with") {
		t.Fatalf("test binary accepted as a release build: %v", err)
	}

	bad := filepath.Join(dir, "bad")
	writeTestFile(t, filepath.Join(bad, "tool"), "\x7fELF not really a program")
	if err := PackageDir(bad, filepath.Join(dir, "bad.tar.zst"), time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := readArtifact(EvidenceArtifact{Arch: "amd64", Path: filepath.Join(dir, "bad.tar.zst")}); err == nil || !strings.Contains(err.Error(), "without Go build information") {
		t.Fatalf("ELF without build info: err = %v", err)
	}
	empty := filepath.Join(dir, "empty")
	writeTestFile(t, filepath.Join(empty, "README"), "text\n")
	if err := PackageDir(empty, filepath.Join(dir, "empty.tar.zst"), time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := readArtifact(EvidenceArtifact{Arch: "amd64", Path: filepath.Join(dir, "empty.tar.zst")}); err == nil || !strings.Contains(err.Error(), "holds no Go executables") {
		t.Fatalf("artifact without executables: err = %v", err)
	}
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "init.defaultBranch=main", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-12-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-12-01T00:00:00Z", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestSourceFilesAndArchive(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	gr, err := exec.Command(goBin, "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	goRoot := strings.TrimSpace(string(gr))
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, "go.mod"), "module example.com/m\n\ngo 1.21\n")
	writeTestFile(t, filepath.Join(repo, "LICENSE"), testMIT)
	writeTestFile(t, filepath.Join(repo, "main.go"), "package main\n\nimport \"example.com/m/lib\"\n\nfunc main() { println(lib.Data) }\n")
	writeTestFile(t, filepath.Join(repo, "lib", "lib.go"), "package lib\n\nimport _ \"embed\"\n\n//go:embed data.txt\nvar Data string\n")
	writeTestFile(t, filepath.Join(repo, "lib", "data.txt"), "embedded\n")
	writeTestFile(t, filepath.Join(repo, "lib", "lib_test.go"), "package lib\n")
	writeTestFile(t, filepath.Join(repo, "unused", "unused.go"), "package unused\n")
	writeTestFile(t, filepath.Join(repo, "docs", "evidence.txt"), "large evidence\n")
	writeTestFile(t, filepath.Join(repo, "units", "m.service"), "[Unit]\n")
	gitTest(t, repo, "init", "-q")
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-q", "-m", "fixture")
	rev := gitTest(t, repo, "rev-parse", "HEAD")
	info, err := debug.ParseBuildInfo("go\tgo1.21\npath\texample.com/m\nmod\texample.com/m\t(devel)\t\nbuild\tGOOS=linux\nbuild\tGOARCH=amd64\n")
	if err != nil {
		t.Fatal(err)
	}
	bins := []Binary{{Arch: "amd64", Name: "m", Info: info}}
	files, err := SourceFiles(goRoot, repo, rev, bins, []string{"units", "LICENSE"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(files, " "), "LICENSE go.mod lib/data.txt lib/lib.go main.go units"; got != want {
		t.Fatalf("source files = %s, want %s", got, want)
	}

	out1, out2 := filepath.Join(t.TempDir(), "s1.tar.zst"), filepath.Join(t.TempDir(), "s2.tar.zst")
	for _, out := range []string{out1, out2} {
		if err := SourceArchive(repo, rev, "m-src", files, out); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := os.ReadFile(out1)
	b, _ := os.ReadFile(out2)
	if !bytes.Equal(a, b) {
		t.Fatal("two source archives of one revision differ")
	}
	dec, err := zstd.NewReader(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	tr := tar.NewReader(dec)
	var names []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag == tar.TypeReg {
			names = append(names, hdr.Name)
		}
	}
	if got, want := strings.Join(names, " "), "m-src/LICENSE m-src/go.mod m-src/lib/data.txt m-src/lib/lib.go m-src/main.go m-src/units/m.service"; got != want {
		t.Fatalf("archive entries = %s, want %s", got, want)
	}

	if err := SourceArchive(repo, rev, "m-src", []string{"absent.txt"}, filepath.Join(t.TempDir(), "x.tar.zst")); err == nil {
		t.Fatal("archive of a path not in the revision succeeded")
	}
	if _, err := SourceFiles(goRoot, repo, strings.Repeat("e", 40), bins, nil); err == nil || !strings.Contains(err.Error(), "were built from") {
		t.Fatalf("other revision: err = %v", err)
	}
	writeTestFile(t, filepath.Join(repo, "main.go"), "package main\n\nfunc main() {}\n")
	if _, err := SourceFiles(goRoot, repo, rev, bins, nil); err == nil || !strings.Contains(err.Error(), "has changes") {
		t.Fatalf("dirty checkout: err = %v", err)
	}
}
