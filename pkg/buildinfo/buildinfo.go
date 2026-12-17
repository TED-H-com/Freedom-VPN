// Package buildinfo names the build a program was compiled from, read from
// the Go build information that every Go binary carries. Release builds use
// -trimpath and no linker flags, so this is the one place the version and
// the source commit are recorded.
package buildinfo

import (
	"runtime/debug"
	"strings"
)

// Line returns one line naming the program and its build, for a version
// command: the module version Go stamped from the source tree (a tag, a
// pseudo-version for an untagged commit, or "(devel)" without version
// control information), then the source commit when the build recorded
// one, marked "modified" when the working tree had uncommitted changes.
//
//	fvpn-agent v1.4.0 (commit 0123456789ab)
//	fvpn-agent v0.0.0-20261217005030-0123456789ab+dirty (commit 0123456789ab, modified)
func Line(program string) string {
	info, ok := debug.ReadBuildInfo()
	return line(program, info, ok)
}

func line(program string, info *debug.BuildInfo, ok bool) string {
	if !ok || info == nil {
		return program + " (unknown build)"
	}
	version := info.Main.Version
	if version == "" {
		version = "(devel)"
	}
	var revision string
	var modified bool
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	var b strings.Builder
	b.WriteString(program)
	b.WriteString(" ")
	b.WriteString(version)
	if revision != "" {
		if len(revision) > 12 {
			revision = revision[:12]
		}
		b.WriteString(" (commit ")
		b.WriteString(revision)
		if modified {
			b.WriteString(", modified")
		}
		b.WriteString(")")
	}
	return b.String()
}
