package installer

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"
)

// Supported baseline (§3.2). Anything else is UNSUPPORTED_PLATFORM.
const (
	SupportedOSID      = "ubuntu"
	SupportedOSVersion = "24.04"
)

// Platform is the host the installer identified.
type Platform struct {
	OSID      string
	OSVersion string
	Arch      string
	Kernel    string
}

// Identify reads os-release and the kernel. Arch is runtime.GOARCH unless
// Env.Arch is set (tests).
func Identify(env *Env) (Platform, error) {
	if env == nil {
		env = &Env{}
	}
	// layout() falls back to DefaultLayout. The CLI does not fill Layout.
	osRelease := env.layout().OSRelease
	raw, err := os.ReadFile(osRelease)
	if err != nil {
		return Platform{}, errf(ExitPlatform, "UNSUPPORTED_PLATFORM", "cannot read %s: %s; the installer reads it to check that this host runs Ubuntu %s", osRelease, fileWords(err), SupportedOSVersion)
	}
	id, version := parseOSRelease(string(raw))
	arch := env.Arch
	if arch == "" {
		arch = runtime.GOARCH
	}
	kernel := env.Kernel
	if kernel == "" {
		kernel = readKernel()
	}
	p := Platform{OSID: id, OSVersion: version, Arch: arch, Kernel: kernel}
	if words := platformWords(osRelease, id, version, arch); words != "" {
		return p, errf(ExitPlatform, "UNSUPPORTED_PLATFORM", "this installer supports only Ubuntu %s on amd64 or arm64, and %s", SupportedOSVersion, words)
	}
	if kernel != "" && !strings.HasPrefix(kernel, "Linux") {
		return p, errf(ExitPlatform, "UNSUPPORTED_PLATFORM", "this host's kernel is %s, and the node needs Linux", plainValue(kernel))
	}
	return p, nil
}

// platformWords says how the host differs from the supported baseline, or
// "" when it does not.
func platformWords(osRelease, id, version, arch string) string {
	var parts []string
	if id != SupportedOSID || version != SupportedOSVersion {
		parts = append(parts, fmt.Sprintf("%s has %s and %s", osRelease, osReleaseField("ID", id), osReleaseField("VERSION_ID", version)))
	}
	if arch != "amd64" && arch != "arm64" {
		parts = append(parts, "this host's architecture is "+plainValue(arch))
	}
	return strings.Join(parts, ", and ")
}

func osReleaseField(key, val string) string {
	if val == "" {
		return "no " + key
	}
	return key + " " + plainValue(val)
}

func parseOSRelease(text string) (id, version string) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		val = strings.Trim(val, `"'`)
		switch key {
		case "ID":
			id = val
		case "VERSION_ID":
			version = val
		}
	}
	return id, version
}

func readKernel() string {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return ""
	}
	sys := cstr(u.Sysname[:])
	rel := cstr(u.Release[:])
	if sys == "" {
		return ""
	}
	return sys + " " + rel
}

func cstr(b []byte) string {
	n := 0
	for n < len(b) && b[n] != 0 {
		n++
	}
	return string(b[:n])
}
