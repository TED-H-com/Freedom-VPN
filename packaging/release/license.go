package release

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// licenseFileName matches the files at a component's root that the notices
// carry: the licence itself, any extra licence or notice files the authors
// ship beside it (LICENSE-GO, LICENSE-3RD-PARTY.md, NOTICE), and the Go
// project's PATENTS grant.
var licenseFileName = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents)([-._][a-z0-9._-]*)?$`)

// primaryLicenseName is the one file whose text sets the declared licence.
var primaryLicenseName = regexp.MustCompile(`(?i)^(licen[cs]e|copying)(\.md|\.txt)?$`)

// maxLicenseFile bounds one licence file. The largest one the node release
// carries today is about 75 KB.
const maxLicenseFile = 1 << 20

type licenseFile struct {
	Name string
	Text string
}

// readLicenseFiles returns the licence and notice files at the top of dir,
// sorted by name. Nested licence files are not searched; a component that
// keeps one deeper must be declared with an override after review.
func readLicenseFiles(dir string) ([]licenseFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []licenseFile
	for _, e := range entries {
		if !licenseFileName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if info.Size() > maxLicenseFile {
			return nil, fmt.Errorf("%s is larger than %d bytes", filepath.Join(dir, e.Name()), maxLicenseFile)
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
			return nil, fmt.Errorf("%s is not UTF-8 text", filepath.Join(dir, e.Name()))
		}
		out = append(out, licenseFile{Name: e.Name(), Text: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// primaryLicense returns the file that names the component's licence.
func primaryLicense(files []licenseFile) (licenseFile, bool) {
	for _, f := range files {
		if primaryLicenseName.MatchString(f.Name) {
			return f, true
		}
	}
	return licenseFile{}, false
}

// Phrases are written in normalized form: lower case, every run of
// characters other than a-z and 0-9 replaced by one space.
const (
	phraseApache    = "apache license version 2 0 january 2004"
	phraseApacheTnC = "terms and conditions for use reproduction and distribution"
	phraseMIT1      = "permission is hereby granted free of charge to any person obtaining a copy of this software"
	phraseMIT2      = "the above copyright notice and this permission notice shall be included in all copies or substantial portions of the software"
	phraseBSDPre    = "redistribution and use in source and binary forms with or without modification are permitted provided that the following conditions are met"
	phraseBSDSrc    = "redistributions of source code must retain the above copyright notice"
	phraseBSDBin    = "redistributions in binary form must reproduce the above copyright notice"
	phraseBSDName   = "may be used to endorse or promote products derived from this software without specific prior written permission"
	phraseBSDAdv    = "all advertising materials mentioning features or use of this software"
	phraseISC       = "permission to use copy modify and or distribute this software for any purpose with or without fee is hereby granted"
	phraseMPL       = "mozilla public license version 2 0"
)

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func normalizeLicense(text string) string {
	return " " + strings.TrimSpace(nonAlnum.ReplaceAllString(strings.ToLower(text), " ")) + " "
}

// ClassifyLicense names the SPDX licence of one licence file's text, or
// returns "" when the text is not exactly one of the licences it knows. It
// is deliberately narrow: a text that matches two licences, or a BSD text
// with the advertising clause, is unknown and needs a reviewed override.
func ClassifyLicense(text string) string {
	n := normalizeLicense(text)
	has := func(p string) bool { return strings.Contains(n, " "+p+" ") }
	var found []string
	if has(phraseApache) && has(phraseApacheTnC) {
		found = append(found, "Apache-2.0")
	}
	if has(phraseMIT1) && has(phraseMIT2) {
		found = append(found, "MIT")
	}
	if has(phraseBSDPre) && has(phraseBSDSrc) && has(phraseBSDBin) {
		switch {
		case has(phraseBSDAdv):
			found = append(found, "BSD-4-Clause")
		case has(phraseBSDName):
			found = append(found, "BSD-3-Clause")
		default:
			found = append(found, "BSD-2-Clause")
		}
	}
	if has(phraseISC) {
		found = append(found, "ISC")
	}
	if has(phraseMPL) {
		found = append(found, "MPL-2.0")
	}
	if len(found) != 1 || found[0] == "BSD-4-Clause" {
		return ""
	}
	return found[0]
}

// spdxLicenseID is the form an override must take: one SPDX licence id or a
// simple expression of ids joined by AND or OR.
var spdxLicenseID = regexp.MustCompile(`^[A-Za-z0-9.+-]+( (AND|OR) [A-Za-z0-9.+-]+)*$`)
