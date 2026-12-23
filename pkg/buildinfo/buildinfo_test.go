package buildinfo

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestBuildInfo_LineNamesVersionAndCommit(t *testing.T) {
	cases := []struct {
		name string
		info *debug.BuildInfo
		ok   bool
		want string
	}{
		{"no build information", nil, false, "fvpn-agent (unknown build)"},
		{"tagged release", &debug.BuildInfo{
			Main: debug.Module{Version: "v1.4.0"},
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "0123456789abcdef0123456789abcdef01234567"},
				{Key: "vcs.modified", Value: "false"},
			},
		}, true, "fvpn-agent v1.4.0 (commit 0123456789ab)"},
		{"uncommitted changes", &debug.BuildInfo{
			Main: debug.Module{Version: "(devel)"},
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "0123456789abcdef0123456789abcdef01234567"},
				{Key: "vcs.modified", Value: "true"},
			},
		}, true, "fvpn-agent (devel) (commit 0123456789ab, modified)"},
		{"no version control information", &debug.BuildInfo{}, true, "fvpn-agent (devel)"},
		{"short revision kept whole", &debug.BuildInfo{
			Main:     debug.Module{Version: "v0.0.0-20261217000000-abcdef012345"},
			Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc123"}},
		}, true, "fvpn-agent v0.0.0-20261217000000-abcdef012345 (commit abc123)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := line("fvpn-agent", tc.info, tc.ok); got != tc.want {
				t.Fatalf("line = %q, want %q", got, tc.want)
			}
		})
	}
}

// The test binary carries real build information, so Line reads it rather
// than reporting an unknown build.
func TestBuildInfo_LineReadsThisBinary(t *testing.T) {
	got := Line("fvpn-test")
	if !strings.HasPrefix(got, "fvpn-test ") || strings.Contains(got, "unknown build") || strings.Contains(got, "\n") {
		t.Fatalf("Line = %q", got)
	}
}
