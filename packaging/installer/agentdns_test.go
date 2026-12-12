package installer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

const otherDNSObject = `{
  "resolvers": [
    {
      "id": "central",
      "admin_url": "http://127.0.0.1:3002",
      "dns_addr": "127.0.0.1:5354",
      "credentials_file": "/etc/vpn-node/resolver-central.json"
    }
  ]
}`

// recordingServices records the order of starts and stops.
type recordingServices struct {
	*MemServices
	mu    sync.Mutex
	calls []string
}

func (r *recordingServices) Start(ctx context.Context, unit string) error {
	r.mu.Lock()
	r.calls = append(r.calls, "start "+unit)
	r.mu.Unlock()
	return r.MemServices.Start(ctx, unit)
}

func (r *recordingServices) Stop(ctx context.Context, unit string) error {
	r.mu.Lock()
	r.calls = append(r.calls, "stop "+unit)
	r.mu.Unlock()
	return r.MemServices.Stop(ctx, unit)
}

func (r *recordingServices) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.calls
	r.calls = nil
	return out
}

func writeDNSConfig(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInstallWritesDNSConfig(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	req.DNSConfigFile = writeDNSConfig(t, dir, "dns.json", testDNSObject)
	res, err := Install(context.Background(), env, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != statusInstalled {
		t.Fatalf("status %s", res.Status)
	}
	d := agentDNS(t, env.Layout.agentConfig())
	if d == nil || len(d.Resolvers) != 1 || d.Resolvers[0].AdminURL != "http://127.0.0.1:3001" || d.Resolvers[0].CredentialsFile != "/etc/vpn-node/resolver-central.json" {
		t.Fatalf("dns %+v", d)
	}
}

func TestDNSConfigReplacesInstalledDNSAndRestartsAgent(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	rec := &recordingServices{MemServices: env.Services.(*MemServices)}
	env.Services = rec
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	req.DNSConfigFile = writeDNSConfig(t, dir, "dns.json", testDNSObject)
	if _, err := Install(context.Background(), env, req); err != nil {
		t.Fatal(err)
	}
	rec.take()
	cfgPath := env.Layout.agentConfig()

	req = mustReq(t, dir, fx)
	req.DNSConfigFile = writeDNSConfig(t, dir, "dns2.json", otherDNSObject)
	res, err := Install(context.Background(), env, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != statusRepaired {
		t.Fatalf("status %s, want repaired for a changed dns object", res.Status)
	}
	if d := agentDNS(t, cfgPath); d == nil || d.Resolvers[0].AdminURL != "http://127.0.0.1:3002" || d.Resolvers[0].DNSAddr != "127.0.0.1:5354" {
		t.Fatalf("dns %+v", d)
	}
	calls := rec.take()
	stop, start := slices.Index(calls, "stop "+UnitAgent), slices.Index(calls, "start "+UnitAgent)
	if stop < 0 || start < stop {
		t.Fatalf("agent was not stopped and started again for the new agent.json: %v", calls)
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "stop ") && c != "stop "+UnitAgent {
			t.Fatalf("a same-release dns change stopped another unit: %v", calls)
		}
	}
	if state, _ := rec.Active(context.Background(), UnitAgent); state != "active" {
		t.Fatalf("agent %s after the rerun", state)
	}

	// The same file again changes nothing and restarts nothing.
	before := hashFile(t, cfgPath)
	res, err = Install(context.Background(), env, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != statusAlreadyCurrent || hashFile(t, cfgPath) != before {
		t.Fatalf("status %s; agent.json rewritten: %v", res.Status, hashFile(t, cfgPath) != before)
	}
	if calls := rec.take(); slices.Contains(calls, "stop "+UnitAgent) {
		t.Fatalf("unchanged rerun stopped the agent: %v", calls)
	}
}

func TestRerunWithoutDNSConfigKeepsInstalledDNS(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	req.DNSConfigFile = writeDNSConfig(t, dir, "dns.json", testDNSObject)
	if _, err := Install(context.Background(), env, req); err != nil {
		t.Fatal(err)
	}
	res, err := Install(context.Background(), env, mustReq(t, dir, fx))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != statusAlreadyCurrent {
		t.Fatalf("status %s", res.Status)
	}
	if d := agentDNS(t, env.Layout.agentConfig()); d == nil || d.Resolvers[0].AdminURL != "http://127.0.0.1:3001" {
		t.Fatalf("rerun without --dns-config dropped dns: %+v", d)
	}
}

func TestDNSConfigRefusedBeforeHostChanges(t *testing.T) {
	big := `{"resolvers":[{"id":"` + strings.Repeat("a", maxDNSConfigBytes) + `"}]}`
	for name, body := range map[string]string{
		"null":           `null`,
		"empty":          ``,
		"not an object":  `"central"`,
		"unknown field":  `{"resolvers":[],"extra":1}`,
		"trailing data":  testDNSObject + `{}`,
		"too large":      big,
		"public target":  `{"resolvers":[{"admin_url":"http://192.0.2.10:3001","dns_addr":"192.0.2.10:53","credentials_file":"/etc/vpn-node/r.json"}]}`,
		"no credentials": `{"resolvers":[{"admin_url":"http://127.0.0.1:3001","dns_addr":"127.0.0.1:5353"}]}`,
		"directory":      "",
		"missing":        "",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
			if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
				t.Fatal(err)
			}
			cfgPath := env.Layout.agentConfig()
			addDNSByHand(t, cfgPath, testDNSObject)
			before := hashFile(t, cfgPath)
			req := mustReq(t, dir, fx)
			switch name {
			case "directory":
				req.DNSConfigFile = dir
			case "missing":
				req.DNSConfigFile = filepath.Join(dir, "absent.json")
			default:
				req.DNSConfigFile = writeDNSConfig(t, dir, "dns.json", body)
			}
			_, err := Install(context.Background(), env, req)
			e := AsError(err)
			if err == nil || e.Exit != ExitUsage || !strings.Contains(e.Error(), "--dns-config") {
				t.Fatalf("got %v", err)
			}
			if hashFile(t, cfgPath) != before {
				t.Fatal("refused --dns-config changed agent.json")
			}
		})
	}
}

func TestFreshInstallRefusesDNSConfigWithoutTouchingHost(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	req.DNSConfigFile = writeDNSConfig(t, dir, "dns.json", `{"resolvers":[{"admin_url":"http://192.0.2.10:3001","dns_addr":"192.0.2.10:53","credentials_file":"/etc/vpn-node/r.json"}]}`)
	_, err := Install(context.Background(), env, req)
	if e := AsError(err); err == nil || e.Exit != ExitUsage {
		t.Fatalf("got %v", err)
	}
	for _, p := range []string{env.Layout.agentConfig(), env.Layout.installedFile()} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s exists after a refused install: %v", p, err)
		}
	}
}
