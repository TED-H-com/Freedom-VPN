package main

import (
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/packaging/installer"
)

func TestPKG01_VersionNamesTheBuildAndHelpPrintsUsage(t *testing.T) {
	var out, errb strings.Builder
	if code := run([]string{"version"}, &out, &errb); code != installer.ExitOK {
		t.Fatalf("version exit %d, stderr %q", code, errb.String())
	}
	version := strings.TrimSpace(out.String())
	if !strings.HasPrefix(version, "fvpn-node-install ") || strings.Contains(version, "\n") ||
		version == "fvpn-node-install dev" || strings.Contains(version, "unknown build") {
		t.Fatalf("version printed %q", version)
	}
	for _, help := range []string{"-h", "--help", "help"} {
		out.Reset()
		errb.Reset()
		if code := run([]string{help}, &out, &errb); code != installer.ExitOK {
			t.Fatalf("%s exit %d", help, code)
		}
		if got := strings.TrimSpace(out.String()); got != usageLine || errb.Len() != 0 {
			t.Fatalf("%s printed %q, stderr %q", help, got, errb.String())
		}
	}
	out.Reset()
	errb.Reset()
	if code := run(nil, &out, &errb); code != installer.ExitUsage || strings.TrimSpace(errb.String()) != usageLine {
		t.Fatalf("no arguments: exit %d, stderr %q", code, errb.String())
	}
}
