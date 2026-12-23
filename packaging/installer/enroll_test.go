package installer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testAgentOrigin  = "https://control.example.invalid:9443"
	testPublicOrigin = "https://control.example.invalid:8443"
)

// enrollCall is what fvpn-agent enroll was given: the config path and the
// control_url inside that file at the moment of the call.
type enrollCall struct {
	Config     string
	ControlURL string
}

// recordEnroll wraps the fake command runner and records each enroll call.
func recordEnroll(t *testing.T, env *Env) *[]enrollCall {
	t.Helper()
	calls := &[]enrollCall{}
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if strings.HasSuffix(name, "fvpn-agent") && len(args) >= 3 && args[0] == "enroll" && args[1] == "-config" {
			raw, err := os.ReadFile(args[2])
			if err != nil {
				t.Fatalf("enroll config unreadable: %v", err)
			}
			var cfg struct {
				ControlURL string `json:"control_url"`
			}
			if err := json.Unmarshal(raw, &cfg); err != nil {
				t.Fatalf("enroll config: %v", err)
			}
			*calls = append(*calls, enrollCall{Config: args[2], ControlURL: cfg.ControlURL})
		}
		return next(ctx, name, args...)
	}
	return calls
}

func readJSONField(t *testing.T, path, field string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	var out string
	if v, ok := fields[field]; ok {
		if err := json.Unmarshal(v, &out); err != nil {
			t.Fatalf("%s %s: %v", path, field, err)
		}
	}
	return out
}

func splitReq(t *testing.T, dir string, fx ReleaseFixture) InstallRequest {
	t.Helper()
	req := mustReq(t, dir, fx)
	req.ControlURL = testAgentOrigin
	req.EnrollURL = testPublicOrigin + "/"
	return req
}

func TestInstallEnrollsAtEnrollURLAndRunsAtControlURL(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	calls := recordEnroll(t, env)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, splitReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	l := env.Layout
	if len(*calls) != 1 {
		t.Fatalf("enroll calls %+v", *calls)
	}
	got := (*calls)[0]
	if got.ControlURL != testPublicOrigin {
		t.Fatalf("enrolled at %q, want the public origin", got.ControlURL)
	}
	if got.Config == l.agentConfig() {
		t.Fatal("enrollment used agent.json instead of a copy")
	}
	if _, err := os.Stat(got.Config); !os.IsNotExist(err) {
		t.Fatalf("temporary enroll config left behind: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(got.Config)); !os.IsNotExist(err) {
		t.Fatalf("temporary enroll directory left behind: %v", err)
	}
	if u := readJSONField(t, l.agentConfig(), "control_url"); u != testAgentOrigin {
		t.Fatalf("agent.json control_url %q", u)
	}
	if u := readJSONField(t, l.updaterConfig(), "result_url"); u != testAgentOrigin+"/api/v1/agent/update-results" {
		t.Fatalf("updater result_url %q", u)
	}
	if u := readJSONField(t, l.firstbootFile(), "enroll_url"); u != testPublicOrigin {
		t.Fatalf("recorded enroll_url %q", u)
	}
}

func TestInstallWithoutEnrollURLUsesAgentConfig(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	calls := recordEnroll(t, env)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0].Config != env.Layout.agentConfig() {
		t.Fatalf("enroll calls %+v", *calls)
	}
	raw, err := os.ReadFile(env.Layout.firstbootFile())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "enroll_url") {
		t.Fatalf("first-boot config records an enroll_url: %s", raw)
	}
}

func TestInstallEnrollURLEqualToControlURLUsesAgentConfig(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	calls := recordEnroll(t, env)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	req.ControlURL = testAgentOrigin
	req.EnrollURL = testAgentOrigin
	if _, err := Install(context.Background(), env, req); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0].Config != env.Layout.agentConfig() {
		t.Fatalf("enroll calls %+v", *calls)
	}
}

func TestInstallRefusesBadEnrollURLBeforeHostCommands(t *testing.T) {
	for _, bad := range []string{
		"http://control.example.invalid:8443",
		"https://control.example.invalid:8443/api",
		"https://user@control.example.invalid:8443",
		"https://control.example.invalid:8443?x=1",
		"https://127.0.0.1:8443",
	} {
		t.Run(bad, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
			req := mustReq(t, dir, fx)
			req.EnrollURL = bad
			_, err := Install(context.Background(), env, req)
			e := AsError(err)
			if err == nil || e.Exit != ExitUsage || !strings.HasPrefix(e.Error(), "usage: --enroll-url ") || strings.Contains(e.Error(), bad) {
				t.Fatalf("got %v", err)
			}
			if calls := joinedCalls(env); calls != "" {
				t.Fatalf("host commands ran: %s", calls)
			}
		})
	}
}

func TestRerunRecordsChangedEnrollURLWithoutEnrolling(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	calls := recordEnroll(t, env)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := splitReq(t, dir, fx)
	if _, err := Install(context.Background(), env, req); err != nil {
		t.Fatal(err)
	}
	req = mustReq(t, dir, fx)
	req.ControlURL = testAgentOrigin
	req.EnrollURL = "https://enroll.example.invalid"
	res, err := Install(context.Background(), env, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != statusAlreadyCurrent {
		t.Fatalf("status %s", res.Status)
	}
	if len(*calls) != 1 {
		t.Fatalf("re-run enrolled again: %+v", *calls)
	}
	if u := readJSONField(t, env.Layout.firstbootFile(), "enroll_url"); u != "https://enroll.example.invalid" {
		t.Fatalf("recorded enroll_url %q", u)
	}
	if tf := readJSONField(t, env.Layout.firstbootFile(), "token_file"); tf != env.Layout.firstbootToken() {
		t.Fatalf("token_file %q", tf)
	}
}

func TestReenrollUsesRecordedEnrollURL(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	calls := recordEnroll(t, env)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, splitReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(dir, "token-re")
	writeToken(t, token)
	if _, err := Reenroll(context.Background(), env, token); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 || (*calls)[1].ControlURL != testPublicOrigin {
		t.Fatalf("enroll calls %+v", *calls)
	}
	if u := readJSONField(t, env.Layout.agentConfig(), "control_url"); u != testAgentOrigin {
		t.Fatalf("agent.json control_url %q", u)
	}
}

func TestReenrollAtOverridesAndRecordsEnrollURL(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	calls := recordEnroll(t, env)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	req.ControlURL = testAgentOrigin
	if _, err := Install(context.Background(), env, req); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(dir, "token-re")
	writeToken(t, token)
	if _, err := ReenrollAt(context.Background(), env, token, testPublicOrigin); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 || (*calls)[1].ControlURL != testPublicOrigin {
		t.Fatalf("enroll calls %+v", *calls)
	}
	if u := readJSONField(t, env.Layout.firstbootFile(), "enroll_url"); u != testPublicOrigin {
		t.Fatalf("recorded enroll_url %q", u)
	}
}

func TestReenrollAtRefusesBadURLBeforeRetiring(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	key := hashFile(t, filepath.Join(env.Layout.IdentityDir, "key.pem"))
	token := filepath.Join(dir, "token-re")
	writeToken(t, token)
	_, err := ReenrollAt(context.Background(), env, token, "http://control.example.invalid:8443")
	if err == nil || AsError(err).Exit != ExitUsage {
		t.Fatalf("got %v", err)
	}
	if hashFile(t, filepath.Join(env.Layout.IdentityDir, "key.pem")) != key {
		t.Fatal("identity retired despite the refused URL")
	}
	if _, err := os.Stat(token); err != nil {
		t.Fatal("token consumed despite the refused URL")
	}
}

func TestReenrollRefusesDamagedFirstbootConfig(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, splitReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env.Layout.firstbootFile(), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	key := hashFile(t, filepath.Join(env.Layout.IdentityDir, "key.pem"))
	token := filepath.Join(dir, "token-re")
	writeToken(t, token)
	if _, err := Reenroll(context.Background(), env, token); err == nil {
		t.Fatal("reenroll accepted a damaged first-boot config")
	}
	if hashFile(t, filepath.Join(env.Layout.IdentityDir, "key.pem")) != key {
		t.Fatal("identity retired despite the damaged config")
	}
}

func TestImagePrepareKeepsEnrollURLForFirstBoot(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	calls := recordEnroll(t, env)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, splitReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	if _, err := ImagePrepare(context.Background(), env, true); err != nil {
		t.Fatal(err)
	}
	if u := readJSONField(t, env.Layout.firstbootFile(), "enroll_url"); u != testPublicOrigin {
		t.Fatalf("image lost enroll_url: %q", u)
	}
	if err := os.WriteFile(env.Layout.MachineID, []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeToken(t, env.Layout.firstbootToken())
	if _, err := FirstBoot(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 || (*calls)[1].ControlURL != testPublicOrigin {
		t.Fatalf("enroll calls %+v", *calls)
	}
}
