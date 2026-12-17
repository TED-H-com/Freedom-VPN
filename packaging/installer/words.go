package installer

import (
	"errors"
	"io/fs"
	"net"
	"net/url"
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
	default:
		return "it could not be read"
	}
}

// notSetWords names the flags that were not given: "--a is not set",
// "--a and --b are not set" or "--a, --b and --c are not set".
func notSetWords(flags []string) string {
	verb := " is not set"
	if len(flags) > 1 {
		verb = " are not set"
	}
	switch len(flags) {
	case 0:
		return ""
	case 1:
		return flags[0] + verb
	}
	return strings.Join(flags[:len(flags)-1], ", ") + " and " + flags[len(flags)-1] + verb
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
