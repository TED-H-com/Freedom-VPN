package installer

import (
	"os"
	"testing"
)

func TestPKG01_ForwardingRechecksDropIn(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		refuse        bool
	}{
		{"operator file appeared", "net.ipv4.ip_forward = 0\n", true},
		{"identical unowned file", forwardingConf, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := baseEnv(t, t.TempDir())
			l := env.Layout
			j, err := openJournal(env)
			if err != nil {
				t.Fatal(err)
			}
			if err := initIsolation(t.Context(), env, j, "fvmb0", "fvup0"); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(l.SysctlDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(l.sysctlFile(), []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := enableForwarding(j, l); (err != nil) != tc.refuse {
				t.Fatalf("enableForwarding: %v, want refusal %t", err, tc.refuse)
			}
			if got, err := os.ReadFile(l.sysctlFile()); err != nil || string(got) != tc.content {
				t.Fatalf("drop-in changed: %v", err)
			}
			if st, err := os.Stat(l.sysctlFile()); err != nil || st.Mode().Perm() != 0o600 {
				t.Fatalf("drop-in mode changed: %v %v", st, err)
			}
		})
	}
}

func TestPKG01_RepairOwnedForwardingFile(t *testing.T) {
	env, _ := removalFixture(t)
	l := env.Layout
	writeHostFile(t, l.sysctlFile(), "net.ipv4.ip_forward = 0\n")
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := enableForwarding(j, l); err == nil || readTrim(t, l.sysctlFile()) != "net.ipv4.ip_forward = 0" {
		t.Fatal("repair overwrote a changed drop-in")
	}
	mustRemove(t, l.sysctlFile())
	if err := enableForwarding(j, l); err != nil || !forwardingOn(l) {
		t.Fatalf("owned file not repaired: %v", err)
	}
}
