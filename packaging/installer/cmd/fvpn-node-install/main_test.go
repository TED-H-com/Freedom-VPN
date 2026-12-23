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

func Test6_3_InstallAndVerifyArchiveNameMissingFlags(t *testing.T) {
	for _, tc := range []struct {
		args []string
		exit int
		want string
	}{
		{[]string{"install"}, installer.ExitUsage,
			"usage: --manifest, --artifact, --trust, --control-url, --server-ca, --trust-bundle, --host-reserve-bps, --netbird-management-url and --snat are not set; --host-reserve-bps has no default and must be greater than zero"},
		{[]string{"verify-archive"}, installer.ExitFailed,
			"failed: --manifest, --artifact and --trust are not set"},
		{[]string{"install", "--token", "x"}, installer.ExitUsage,
			"usage: enrollment token must not be passed as an argument; put it in a mode 0600 file and give --token-file, or type it at the prompt"},
	} {
		var out, errb strings.Builder
		code := run(tc.args, &out, &errb)
		if code != tc.exit || strings.TrimSpace(errb.String()) != tc.want || out.Len() != 0 {
			t.Fatalf("%v: exit %d, stdout %q\nstderr %q\nwant   %q", tc.args, code, out.String(), errb.String(), tc.want)
		}
	}
}
