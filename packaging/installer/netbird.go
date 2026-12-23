package installer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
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
	present, err := netbirdPackage(ctx, env)
	if err != nil {
		return false, err
	}
	if present {
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "dpkg lists netbird but the client is missing. Repair the existing netbird package before retrying install")
	}
	l := env.layout()
	if err := j.MkdirAll(filepathDir(l.Keyring), 0o755); err != nil {
		return false, err
	}
	if err := j.MkdirAll(filepathDir(l.AptList), 0o755); err != nil {
		return false, err
	}
	// Neither command writes a public path. Keep the temporary files
	// private and on the keyring filesystem for atomic publication.
	dir, err := os.MkdirTemp(filepath.Dir(l.Keyring), ".fvpn-key-*")
	if err != nil {
		return false, stepRefusal(err, "cannot create a private directory for the NetBird repository key")
	}
	defer os.RemoveAll(dir)
	key := filepath.Join(dir, "repository.gpg")
	asc := key + ".asc"
	if err := env.run(ctx, "curl", "-fsSL", "-o", asc, netbirdKeyURL); err != nil {
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "cannot fetch the NetBird repository key %s: %s; check that this host can reach pkgs.netbird.io over HTTPS", netbirdKeyURL, childWords("curl", "curl", err))
	}
	if err := env.run(ctx, "gpg", "--batch", "--yes", "--dearmor", "-o", key, asc); err != nil {
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "cannot write the NetBird repository key to %s: %s", l.Keyring, childWords("gpg --dearmor", "gpg", err))
	}
	if st, err := os.Lstat(key); err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "gpg produced no usable NetBird repository key")
	}
	if err := j.replaceFile(l.Keyring, 0o644, func() error {
		if err := fsutil.SyncFile(key); err != nil {
			return err
		}
		if err := os.Rename(key, l.Keyring); err != nil {
			return err
		}
		return fsutil.SyncDir(filepath.Dir(l.Keyring))
	}); err != nil {
		return false, err
	}
	line := []byte(netbirdListLine(l.Keyring))
	if err := j.WriteFile(l.AptList, line, 0o644); err != nil {
		return false, err
	}
	if err := env.run(ctx, "apt-get", "update"); err != nil {
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "cannot read the package lists after adding the NetBird repository in %s: %s", l.AptList, childWords("apt-get update", "apt-get", err))
	}
	if err := j.Note("package", "netbird", "netbird", "install "+NetBirdPin+" from pkgs.netbird.io"); err != nil {
		return false, err
	}
	if err := env.run(ctx, "apt-get", "install", "-y", "--no-install-recommends", "netbird="+NetBirdPin); err != nil {
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "cannot install netbird %s: %s", NetBirdPin, childWords("apt-get install netbird="+NetBirdPin, "apt-get", err))
	}
	// Confirm the change independently of the binary that APT installed.
	present, err = netbirdPackage(ctx, env)
	if err != nil {
		return false, err
	}
	if !present {
		return false, errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "APT finished without installing netbird. Check the package lists and retry install")
	}
	if err := j.confirmCreation(); err != nil {
		return false, err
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

// A failed single-package lookup cannot establish absence. Require a
// successful inventory containing dpkg itself. Residual configuration is
// the normal state after apt-get remove. Partial installs need inspection.
func netbirdPackage(ctx context.Context, env *Env) (bool, error) {
	refused := errf(ExitFailed, "failed", "cannot confirm the netbird package state. Check dpkg --audit, repair the package database and retry install")
	out, err := env.output(ctx, "dpkg-query", "-W", `${Package}\t${db:Status-Status}\n`)
	if err != nil {
		return false, refused
	}
	var valid, found, present bool
	for line := range strings.SplitSeq(strings.TrimSuffix(string(out), "\n"), "\n") {
		name, state, ok := strings.Cut(line, "\t")
		if !ok || name == "" || state == "" {
			return false, refused
		}
		switch name {
		case "dpkg":
			valid = state == "installed"
		case "netbird":
			if found {
				return false, refused
			}
			found = true
			switch state {
			case "installed":
				present = true
			case "not-installed", "config-files":
			default:
				return false, refused
			}
		}
	}
	if !valid {
		return false, refused
	}
	return present, nil
}
