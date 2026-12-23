package installer

import (
	"os"
	"testing"
)

func TestPKG01_ForwardingReplacementSurvivesRepairAndRemoval(t *testing.T) {
	env, req := alreadyInstalled(t)
	path := env.Layout.sysctlFile()
	mustRemove(t, path)
	const replacement = "net.ipv4.ip_forward = 0\nnet.ipv4.conf.all.send_redirects = 0\n"
	if err := os.WriteFile(path, []byte(replacement), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		got, err := os.ReadFile(path)
		info, statErr := os.Lstat(path)
		if err != nil || statErr != nil || string(got) != replacement || info.Mode().Perm() != 0o600 {
			t.Fatal("operator file changed")
		}
	}
	if _, err := Install(t.Context(), env, req); err == nil {
		t.Error("same-release repair accepted an operator replacement")
	}
	check()
	if _, err := Remove(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestPKG01_ForwardingReplacementSurvivesRollback(t *testing.T) {
	env := baseEnv(t, t.TempDir())
	l := env.Layout
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := enableForwarding(j, l); err != nil {
		t.Fatal(err)
	}
	writeHostFile(t, l.sysctlFile(), "net.ipv4.ip_forward = 0\n")
	if err := j.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if readTrim(t, l.sysctlFile()) != "net.ipv4.ip_forward = 0" {
		t.Fatal("rollback changed the replacement")
	}
}
