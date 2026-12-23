package installer

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPKG01_ForwardingConflictPrecedesUnitChanges(t *testing.T) {
	for _, phase := range []string{"initial", "repair"} {
		t.Run(phase, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			mem := env.Services.(*MemServices)
			if phase == "repair" {
				if _, err := Install(t.Context(), env, req); err != nil {
					t.Fatal(err)
				}
				if err := mem.Disable(t.Context(), UnitAgent); err != nil {
					t.Fatal(err)
				}
			}
			reloads := mem.Reloads
			if err := os.MkdirAll(l.SysctlDir, 0o755); err != nil {
				t.Fatal(err)
			}
			writeHostFile(t, l.sysctlFile(), "net.ipv4.ip_forward = 0\n")
			if _, err := Install(t.Context(), env, req); err == nil || !strings.Contains(err.Error(), l.sysctlFile()) {
				t.Fatalf("expected conflict: %v", err)
			}
			if mem.Reloads != reloads || mem.enabled[UnitAgent] || phase == "initial" && len(mem.enabled) > 0 {
				t.Fatalf("changed units before refusing %s, reloads %d to %d, enabled %v", phase, reloads, mem.Reloads, mem.enabled)
			}
		})
	}
}
