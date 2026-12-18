package installer

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// netbirdKeyURL and the apt line are the official repository published by
// the NetBird install script for v0.82.0. This installer does not run that
// script: the script installs an unpinned netbird and may install a UI.
const (
	netbirdKeyURL = "https://pkgs.netbird.io/debian/public.key"
	netbirdSuite  = "stable"
)

func netbirdListLine(keyring string) string {
	return fmt.Sprintf("deb [signed-by=%s] https://pkgs.netbird.io/debian %s main\n", keyring, netbirdSuite)
}

// ensureNetbird installs the pinned client only when the binary is missing.
// A different installed version is a dependency failure, not an apt change.
func ensureNetbird(ctx context.Context, env *Env, j *Journal) (bool, error) {
	path, err := env.look("netbird")
	if err == nil && path != "" {
		out, verr := env.output(ctx, "netbird", "version")
		if verr != nil {
			return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "%s; %s", netbirdVersionWords(path, out, verr), netbirdKeepWords)
		}
		if !netbirdVersionOK(string(out)) {
			return false, errf(ExitDependency, "NETBIRD_VERSION", "%s; %s", netbirdVersionWords(path, out, nil), netbirdKeepWords)
		}
		return false, nil
	}
	if missing := missingTools(env, []string{"curl", "gpg"}); len(missing) > 0 {
		them := "it"
		if len(missing) > 1 {
			them = "them"
		}
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "%s; the installer uses %s to install netbird %s from pkgs.netbird.io", missingToolsWords(missing), them, NetBirdPin)
	}
	l := env.layout()
	if err := j.MkdirAll(filepathDir(l.Keyring), 0o755); err != nil {
		return false, err
	}
	if err := j.MkdirAll(filepathDir(l.AptList), 0o755); err != nil {
		return false, err
	}
	// Record the keyring path before curl writes it. Rollback removes it
	// when it was absent. The bytes are a public repository key.
	if err := j.record(Record{Action: "write", Path: l.Keyring, Prev: "absent", Mode: "0644"}); err != nil {
		return false, err
	}
	asc := l.Keyring + ".asc"
	if err := env.run(ctx, "curl", "-fsSL", "-o", asc, netbirdKeyURL); err != nil {
		_ = os.Remove(asc)
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "cannot fetch the NetBird repository key %s: %s; check that this host can reach pkgs.netbird.io over HTTPS", netbirdKeyURL, childWords("curl", "curl", err))
	}
	if err := env.run(ctx, "gpg", "--batch", "--yes", "--dearmor", "-o", l.Keyring, asc); err != nil {
		_ = os.Remove(asc)
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "cannot write the NetBird repository key to %s: %s", l.Keyring, childWords("gpg --dearmor", "gpg", err))
	}
	_ = os.Remove(asc)
	line := []byte(netbirdListLine(l.Keyring))
	if err := j.WriteFile(l.AptList, line, 0o644); err != nil {
		return false, err
	}
	if err := env.run(ctx, "apt-get", "update"); err != nil {
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "cannot read the package lists after adding the NetBird repository in %s: %s", l.AptList, childWords("apt-get update", "apt-get", err))
	}
	if err := j.Note("package", "netbird", "netbird", "installed "+NetBirdPin+" from pkgs.netbird.io"); err != nil {
		return false, err
	}
	if err := env.run(ctx, "apt-get", "install", "-y", "--no-install-recommends", "netbird="+NetBirdPin); err != nil {
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "cannot install netbird %s: %s", NetBirdPin, childWords("apt-get install netbird="+NetBirdPin, "apt-get", err))
	}
	out, err := env.output(ctx, "netbird", "version")
	if err != nil || !netbirdVersionOK(string(out)) {
		path, lookErr := env.look("netbird")
		if lookErr != nil {
			path = ""
		}
		return false, errf(ExitDependency, "NETBIRD_VERSION", "after installing netbird %s from pkgs.netbird.io, %s", NetBirdPin, netbirdVersionWords(path, out, err))
	}
	return true, nil
}

// netbirdKeepWords follows a refusal of a netbird the installer found
// already installed: the installer installs netbird only on a host without
// it and never replaces one, so a wrong version is the operator's to change.
const netbirdKeepWords = "the installer installs netbird only on a host without it and does not replace one, so put netbird " + NetBirdPin + " in its place or use a host without netbird"

// netbirdVersionWords says why the netbird at path ("" when the path is
// not known) does not pass the pin: its version could not be read (err),
// or it reports another version.
func netbirdVersionWords(path string, out []byte, err error) string {
	which := "netbird"
	if path != "" {
		which = "the netbird at " + path
	}
	if err != nil {
		return fmt.Sprintf("cannot read the version of %s: %s, and this release needs netbird %s", which, childWords("netbird version", "", err), NetBirdPin)
	}
	reported := oneLine(string(out))
	if len(reported) > 60 {
		reported = reported[:60] + "..."
	}
	if reported == "" {
		reported = "nothing"
	}
	return fmt.Sprintf("%s reports version %s, and this release needs %s", which, plainValue(reported), NetBirdPin)
}

func netbirdVersionOK(out string) bool {
	for _, f := range strings.Fields(out) {
		f = strings.TrimPrefix(f, "v")
		f = strings.Trim(f, ",;")
		if f == NetBirdPin || strings.HasPrefix(f, NetBirdPin+"-") || strings.HasPrefix(f, NetBirdPin+"+") {
			return true
		}
	}
	return false
}
