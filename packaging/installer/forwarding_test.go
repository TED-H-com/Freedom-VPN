package installer

import (
	"context"
	"os"
	"strings"
	"testing"
)

func readTrim(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

func TestInstallEnablesForwardingAndRemoveRestoresIt(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	if got := readTrim(t, l.ProcIPForward); got != "1" {
		t.Fatalf("ip_forward %q", got)
	}
	conf, err := os.ReadFile(l.sysctlFile())
	if err != nil || string(conf) != forwardingConf {
		t.Fatalf("drop-in %q %v", conf, err)
	}
	st := readOwned(l)
	if !st.CreatedSysctlFile || !st.EnabledIPForward {
		t.Fatalf("owned %+v", st)
	}
	if rep, err := Check(context.Background(), env); err != nil {
		t.Fatalf("check: %v %v", err, rep.Drifts)
	}
	if _, err := Remove(context.Background(), env, false); err != nil {
		t.Fatal(err)
	}
	if got := readTrim(t, l.ProcIPForward); got != "0" {
		t.Fatalf("remove left ip_forward %q", got)
	}
	if _, err := os.Stat(l.sysctlFile()); !os.IsNotExist(err) {
		t.Fatalf("remove left the drop-in: %v", err)
	}
}

func TestForwardingAlreadyOnIsLeftOnByRemove(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	if err := os.WriteFile(l.ProcIPForward, []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	if st := readOwned(l); st.EnabledIPForward || !st.CreatedSysctlFile {
		t.Fatalf("owned %+v", st)
	}
	if _, err := Remove(context.Background(), env, false); err != nil {
		t.Fatal(err)
	}
	if got := readTrim(t, l.ProcIPForward); got != "1" {
		t.Fatalf("remove turned off forwarding it did not turn on: %q", got)
	}
}

func TestForeignDropInIsRefusedBeforeEnrollment(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	if err := os.MkdirAll(l.SysctlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := []byte("net.ipv4.ip_forward = 0\nnet.ipv4.conf.all.send_redirects = 0\n")
	if err := os.WriteFile(l.sysctlFile(), foreign, 0o600); err != nil {
		t.Fatal(err)
	}
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	_, err := Install(context.Background(), env, req)
	if err == nil || !strings.Contains(err.Error(), l.sysctlFile()) {
		t.Errorf("expected refusal naming the operator file, got %v", err)
	}
	if strings.Contains(joinedCalls(env), "fvpn-agent enroll") || !fileExists(req.TokenFile) || identityPresent(l) {
		t.Error("enrollment ran before the forwarding file check")
	}
	if st := readOwned(l); st.CreatedSysctlFile || st.EnabledIPForward {
		t.Errorf("installer claims operator settings: %+v", st)
	}
	if _, err := Remove(context.Background(), env, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(l.sysctlFile())
	if err != nil || string(got) != string(foreign) {
		t.Errorf("operator file contents changed: %v", err)
	}
	if info, err := os.Stat(l.sysctlFile()); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("operator file mode changed: %v %v", info, err)
	}
	if readTrim(t, l.ProcIPForward) != "0" {
		t.Error("forwarding changed")
	}
}

func TestForwardingRollbackRestoresValueAndFile(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := enableForwarding(j, l); err != nil {
		t.Fatal(err)
	}
	if !forwardingOn(l) {
		t.Fatal("forwarding not on")
	}
	if err := j.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := readTrim(t, l.ProcIPForward); got != "0" {
		t.Fatalf("rollback left ip_forward %q", got)
	}
	if _, err := os.Stat(l.sysctlFile()); !os.IsNotExist(err) {
		t.Fatalf("rollback left the drop-in: %v", err)
	}
}

func TestForwardingDriftIsReportedAndRepairedByRerun(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.ProcIPForward, []byte("0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := Check(context.Background(), env)
	if err == nil || AsError(err).Exit != ExitDrifted || !strings.Contains(strings.Join(rep.Drifts, ","), "ip_forward") {
		t.Fatalf("check %v %v", err, rep.Drifts)
	}
	res, err := Install(context.Background(), env, mustReq(t, dir, fx))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status == statusAlreadyCurrent {
		t.Fatal("rerun took the fast path with forwarding off")
	}
	if got := readTrim(t, l.ProcIPForward); got != "1" {
		t.Fatalf("rerun left ip_forward %q", got)
	}
	if st := readOwned(l); !st.EnabledIPForward || !st.CreatedSysctlFile {
		t.Fatalf("rerun lost ownership %+v", st)
	}
	again, err := Install(context.Background(), env, mustReq(t, dir, fx))
	if err != nil || again.Status != statusAlreadyCurrent {
		t.Fatalf("second rerun %v %v", again, err)
	}
}

func TestForwardingRefusesUnexpectedValue(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	if err := os.WriteFile(env.Layout.ProcIPForward, []byte("2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	_, err := Install(context.Background(), env, mustReq(t, dir, fx))
	if err == nil || AsError(err).Exit != ExitFailed {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(env.Layout.sysctlFile()); !os.IsNotExist(err) {
		t.Fatalf("refused install left the drop-in: %v", err)
	}
}
