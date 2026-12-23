package installer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// fileWords says in plain words why a file could not be opened or read.
// It never carries the file's contents (§18.2).
func fileWords(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "there is no such file"
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.Is(err, syscall.EISDIR):
		return "it is a directory"
	case errors.Is(err, syscall.ENOTDIR):
		return "a file is where a directory should be"
	default:
		return "it could not be read"
	}
}

// notSetWords names the flags that were not given: "--a is not set",
// "--a and --b are not set" or "--a, --b and --c are not set".
func notSetWords(flags []string) string {
	switch len(flags) {
	case 0:
		return ""
	case 1:
		return flags[0] + " is not set"
	}
	return andList(flags) + " are not set"
}

// andList joins words as "a", "a and b" or "a, b and c".
func andList(words []string) string {
	switch len(words) {
	case 0:
		return ""
	case 1:
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// toolPackage names the Ubuntu 24.04 package that provides a host program
// the installer needs.
func toolPackage(name string) string {
	switch name {
	case "nft":
		return "nftables"
	case "tc", "ip":
		return "iproute2"
	case "systemctl":
		return "systemd"
	default:
		return name
	}
}

// missingToolsWords names the host programs that are not installed and the
// Ubuntu packages that provide them, each package once.
func missingToolsWords(names []string) string {
	var pkgs []string
	for _, name := range names {
		pkg := toolPackage(name)
		if !slices.Contains(pkgs, pkg) {
			pkgs = append(pkgs, pkg)
		}
	}
	noun, verb, them := "program", "is", "it"
	if len(names) > 1 {
		noun, verb, them = "programs", "are", "them"
	}
	return fmt.Sprintf("the host %s %s %s not installed; on Ubuntu %s install %s with apt-get install %s",
		noun, andList(names), verb, SupportedOSVersion, them, strings.Join(pkgs, " "))
}

// plainValue returns s as it is when it holds only letters, digits,
// spaces and . _ - +, and quoted otherwise, so a value read from a host
// file cannot break the line.
func plainValue(s string) string {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(" ._-+", r)) {
			return strconv.Quote(s)
		}
	}
	return s
}

// originRule is the shape every origin flag must have.
const originRule = "give an https://host or https://host:port origin with no user name, password, path, query or fragment"

// loopbackWords explains a loopback origin. Only the TEST ONLY
// --allow-loopback install accepts one.
const loopbackWords = "is a loopback address, which only a TEST ONLY install with --allow-loopback accepts"

// originProblem says what keeps raw from being an HTTPS origin, or "" when
// it is one. It never repeats raw, which could carry a password. Never
// infer a hostname from the manifest or from the node's issuer CA.
func originProblem(raw string, allowLoopback bool) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "is not a URL"
	}
	if u.Scheme != "https" {
		return "is not https"
	}
	if u.User != nil {
		return "carries a user name or password"
	}
	if (u.Path != "" && u.Path != "/") || u.RawPath != "" || strings.ContainsAny(raw, "?#") {
		return "has a path, query or fragment"
	}
	if u.Hostname() == "" {
		return "names no host"
	}
	if strings.HasSuffix(u.Host, ":") {
		return "has an empty port"
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "has a port outside 1 to 65535"
		}
	}
	host := strings.ToLower(u.Hostname())
	if host == "metadata.google.internal" || host == "metadata.internal" {
		return "names a cloud metadata host"
	}
	if !allowLoopback && (host == "localhost" || strings.HasSuffix(host, ".localhost")) {
		return loopbackWords
	}
	if ip := net.ParseIP(host); ip != nil {
		if !allowLoopback && ip.IsLoopback() {
			return loopbackWords
		}
		if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			return "names a link-local, multicast or unspecified address"
		}
	}
	return ""
}

// originFlag checks one origin flag and returns the origin, scheme and host
// only. The refusal names the flag and never repeats its value.
func originFlag(flag, raw string, allowLoopback bool) (string, error) {
	if problem := originProblem(raw, allowLoopback); problem != "" {
		return "", errf(ExitUsage, "usage", "%s %s; %s", flag, problem, originRule)
	}
	u, _ := url.Parse(raw)
	return "https://" + u.Host, nil
}

// httpsURLProblem says what keeps raw from being an https URL with a host,
// or "" when it is one. It never repeats raw.
func httpsURLProblem(raw string) string {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return "is not a URL"
	case u.Scheme != "https":
		return "is not https"
	case u.Host == "":
		return "names no host"
	}
	return ""
}

// lockRefusal says why the update lock could not be taken and names the
// lock file. Another run holding it stays busy (exit 3); a cancelled wait
// is returned as it is.
func lockRefusal(l Layout, err error) error {
	switch {
	case errors.Is(err, errBusy):
		return errf(ExitBusy, "busy", "another installer or updater run holds the update lock %s; run this again when it has finished", l.LockPath)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	default:
		reason := writeWords(err)
		var errno syscall.Errno
		if reason == "it could not be written" && errors.As(err, &errno) {
			reason = errno.Error()
		}
		return errf(ExitFailed, "failed", "cannot take the update lock %s: %s. Restore a writable lock file and directory, then retry the same command", l.LockPath, reason)
	}
}

// enrollWords says why `fvpn-agent enroll` did not succeed. The agent
// prints its own reason just above the installer's line, so an exit status
// points there. It never carries the enrollment code (§18.2).
func enrollWords(err error) string {
	return childWords("fvpn-agent enroll", "fvpn-agent", err)
}

// childWords says why a program the installer ran did not succeed. what is
// the command in words. shownBy names the program whose own output Env.run
// passed through, so an exit status points to the line above; it is empty
// when the output was captured and not shown.
func childWords(what, shownBy string, err error) string {
	var refusal *Error
	var exited *exec.ExitError
	var notRun *exec.Error
	var notStarted *fs.PathError
	switch {
	case errors.As(err, &refusal):
		return refusal.Msg
	case errors.As(err, &exited):
		code := exited.ExitCode()
		if code < 0 {
			return what + " was stopped by a signal before it finished"
		}
		if shownBy == "" {
			return fmt.Sprintf("%s stopped with exit status %d", what, code)
		}
		return fmt.Sprintf("%s stopped with exit status %d; the line above from %s says why", what, code, shownBy)
	case errors.As(err, &notRun):
		return fmt.Sprintf("cannot run %s: %s", notRun.Name, runWords(notRun.Err))
	case errors.As(err, &notStarted) && notStarted.Op == "fork/exec":
		return fmt.Sprintf("cannot run %s: %s", notStarted.Path, runWords(notStarted.Err))
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return what + " was stopped before it finished"
	default:
		return oneLine(err.Error())
	}
}

// runWords says why a program could not be started.
func runWords(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "there is no such file"
	case errors.Is(err, fs.ErrPermission):
		return "it is not executable"
	default:
		return "it could not be started"
	}
}
