package installer

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
)

const testDNSObject = `{
  "resolvers": [
    {
      "id": "central",
      "admin_url": "http://127.0.0.1:3001",
      "dns_addr": "127.0.0.1:5353",
      "credentials_file": "/etc/vpn-node/resolver-central.json"
    }
  ]
}`

// addDNSByHand inserts a dns object into agent.json the way an operator
// would: decoded, edited and written back with different formatting.
func addDNSByHand(t *testing.T, path, dnsObject string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	fields["dns"] = json.RawMessage(dnsObject)
	out, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func agentDNS(t *testing.T, path string) *agent.DNSConfig {
	t.Helper()
	cfg, err := agent.LoadConfig(path)
	if err != nil {
		t.Fatalf("agent.json no longer loads: %v", err)
	}
	return cfg.DNS
}

func TestRerunKeepsHandWrittenDNSWithoutReinstalling(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	cfgPath := env.Layout.agentConfig()
	addDNSByHand(t, cfgPath, testDNSObject)
	before := hashFile(t, cfgPath)
	res, err := Install(context.Background(), env, mustReq(t, dir, fx))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != statusAlreadyCurrent {
		t.Fatalf("status %s, want already_current for a formatting-only difference", res.Status)
	}
	if hashFile(t, cfgPath) != before {
		t.Fatal("already_current rewrote agent.json")
	}
	if d := agentDNS(t, cfgPath); d == nil || len(d.Resolvers) != 1 || d.Resolvers[0].ID != "central" {
		t.Fatalf("dns %+v", d)
	}
}

func TestReinstallAndNewerReleaseKeepDNS(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	cfgPath := env.Layout.agentConfig()
	addDNSByHand(t, cfgPath, testDNSObject)

	// A changed install input sends the same release down the reinstall path.
	req := mustReq(t, dir, fx)
	req.HostReserveBPS++
	res, err := Install(context.Background(), env, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status == statusAlreadyCurrent {
		t.Fatal("changed reserve took the fast path")
	}
	if d := agentDNS(t, cfgPath); d == nil || d.Resolvers[0].CredentialsFile != "/etc/vpn-node/resolver-central.json" {
		t.Fatalf("reinstall dropped dns: %+v", d)
	}

	fx2 := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c2", "2")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx2)); err != nil {
		t.Fatal(err)
	}
	cfg, err := agent.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ReleaseID != fx2.ReleaseID || cfg.DNS == nil || cfg.DNS.Resolvers[0].AdminURL != "http://127.0.0.1:3001" {
		t.Fatalf("newer release config release=%s dns=%+v", cfg.ReleaseID, cfg.DNS)
	}
}

func TestRerunWithoutDNSStaysWithoutDNS(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(env.Layout.agentConfig())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"dns"`) {
		t.Fatalf("fresh install wrote dns: %s", raw)
	}
}

func TestRerunRefusesDNSTheAgentWouldRefuse(t *testing.T) {
	for name, obj := range map[string]string{
		"unknown field":  `{"resolvers":[{"admin_url":"http://127.0.0.1:3001","dns_addr":"127.0.0.1:5353","credentials_file":"/etc/vpn-node/r.json","extra":1}]}`,
		"public target":  `{"resolvers":[{"admin_url":"http://192.0.2.10:3001","dns_addr":"192.0.2.10:53","credentials_file":"/etc/vpn-node/r.json"}]}`,
		"no credentials": `{"resolvers":[{"admin_url":"http://127.0.0.1:3001","dns_addr":"127.0.0.1:5353"}]}`,
		"not an object":  `"central"`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
			if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
				t.Fatal(err)
			}
			cfgPath := env.Layout.agentConfig()
			addDNSByHand(t, cfgPath, obj)
			before := hashFile(t, cfgPath)
			req := mustReq(t, dir, fx)
			req.HostReserveBPS++
			_, err := Install(context.Background(), env, req)
			e := AsError(err)
			if err == nil || e.Exit != ExitFailed || !strings.Contains(e.Error(), "dns object") {
				t.Fatalf("got %v", err)
			}
			if hashFile(t, cfgPath) != before {
				t.Fatal("refused rerun changed agent.json")
			}
		})
	}
}
