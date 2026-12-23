package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/google/uuid"
)

// TEST ONLY isolated Docker origin. LoadConfig validates against the actual
// interface inventory and the agent's control/resolver addresses (#154).
// Literal endpoints exercise that contract without DNS or network traffic.
func TestD063_LabProbeKeepsTheProductDestinationGuard(t *testing.T) {
	interfaces, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	local := make(map[netip.Addr]bool)
	for _, addr := range interfaces {
		if prefix, err := netip.ParsePrefix(addr.String()); err == nil {
			local[prefix.Addr().Unmap()] = true
		}
	}
	source := netip.MustParseAddr("100.64.8.1")
	for local[source] {
		source = source.Next()
	}
	for _, tc := range []struct {
		name, destination, control, resolver string
		missingAgent, accepted               bool
	}{
		{name: "lab_origin", destination: "192.0.3.10/32", accepted: true},
		{name: "documentation_destination", destination: "192.0.2.10/32"},
		{name: "overlay_destination", destination: "100.64.1.10/32"},
		{name: "missing_agent_config", destination: "192.0.3.10/32", missingAgent: true},
		{name: "control_collision", destination: "192.0.3.10/32", control: "https://192.0.3.10:9443"},
		{name: "resolver_collision", destination: "192.0.3.10/32", resolver: "192.0.3.10:53"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			agentPath := filepath.Join(dir, "agent-run.json")
			control, resolver := tc.control, tc.resolver
			if control == "" {
				control = "https://192.0.2.1:9443"
			}
			if resolver == "" {
				resolver = "127.0.0.1:53"
			}
			write := func(path string, value any) {
				t.Helper()
				raw, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.missingAgent {
				write(agentPath, map[string]any{
					"control_url": control,
					"dns": map[string]any{"resolvers": []any{map[string]string{
						"id": "lab", "admin_url": "http://127.0.0.1:8080", "dns_addr": resolver,
					}}},
				})
			}
			path := filepath.Join(dir, "updater.json")
			write(path, map[string]any{
				"node_id": uuid.NewString(), "incarnation_id": uuid.NewString(), "boot_id": uuid.NewString(),
				"platform":      map[string]string{"os_id": "ubuntu", "os_version": "24.04", "architecture": "amd64", "updater_version": "1.0.0"},
				"release_trust": "test", "desired_trust": "test", "desired_state": "test", "meter_checkpoint": "test",
				"agent_config": agentPath, "result_url": "https://192.0.2.2:9443/api/v1/agent/update-results",
				"probe_peer": map[string]any{
					"peer_id": "TEST ONLY synthetic peer", "source_v4": source.String() + "/32",
					"destinations": []any{map[string]any{"addr_v4": tc.destination, "proto": "udp", "port": 4443}},
				},
			})
			loaded, err := updater.LoadConfig(path)
			if (err == nil) != tc.accepted {
				t.Fatalf("accepted=%t error=%v", tc.accepted, err)
			}
			if err != nil && err.Error() != "updater: invalid probe_peer" {
				t.Fatalf("unexpected refusal: %v", err)
			}
			if tc.accepted && (loaded.ProbePeer == nil || loaded.AgentConfig != agentPath) {
				t.Fatal("accepted configuration lost its probe or agent configuration")
			}
		})
	}
}

func TestAT25_ProbeWindowBracketsOnlyWithdrawnMembers(t *testing.T) {
	// Feed the same nft JSON as the agent's SystemPlane reader.
	raw, err := os.ReadFile("../../../../node/agent/testdata/probe-endpoint.json")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	model := enforce.Model{
		Now: now, Datapath: enforce.Datapath{MemberIngress: "fv-fh", Uplink: "fv-ih", SNAT: netip.MustParseAddr("192.0.2.37")},
		DeniedV4: []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}, Resolvers: []netip.Addr{netip.MustParseAddr("198.51.100.53")},
		Probe: &enforce.ProbeException{PeerID: "peer-probe", SourceV4: netip.MustParsePrefix("100.64.8.1/32"),
			Destinations: []enforce.ProbeDestination{{AddrV4: netip.MustParsePrefix("203.0.113.10/32"), Proto: "tcp", Port: 80}},
			ResolverDNS:  true, ExpiresAt: now.Add(30 * time.Second)},
	}
	const bare = `{"nftables":[
 {"chain":{"family":"inet","table":"fvpn","name":"forward","type":"filter","hook":"forward","prio":-150,"policy":"drop"}},
 {"rule":{"table":"fvpn","chain":"forward","comment":"fvpn_generation=0 fvpn_baseline=1","expr":[{"drop":null}]}},
 {"chain":{"family":"inet","table":"fvpn","name":"input","type":"filter","hook":"input","prio":-150,"policy":"accept"}},
 {"rule":{"table":"fvpn","chain":"input","expr":[{"match":{"left":{"meta":{"key":"iifname"}},"right":"fv-fh"}},{"drop":null}]}},
 {"chain":{"family":"inet","table":"fvpn","name":"output","type":"filter","hook":"output","prio":-150,"policy":"accept"}},
 {"set":{"table":"fvpn","name":"allowed_v4","flags":["timeout"]}},
 {"counter":{"table":"fvpn","name":"probe_up","bytes":10}},
 {"counter":{"table":"fvpn","name":"probe_down","bytes":20}}]}`
	traffic := func(body string, member int) []byte {
		return []byte(strings.Replace(body, `"nftables":[`, fmt.Sprintf(`"nftables":[{"counter":{"table":"fvpn","name":"u_test","bytes":%d}},`, member), 1))
	}
	serving := `{"nftables":[{"set":{"table":"fvpn","name":"allowed_v4","flags":["timeout"]}},{"rule":{"table":"fvpn","chain":"forward","expr":[{"accept":null}]}}]}`
	t.Run("final grant", func(t *testing.T) {
		for _, tc := range []struct {
			final []byte
			live  bool
		}{
			{raw, true},
			{nil, false},
			{[]byte(strings.Replace(string(raw), `"tcp",80`, `"tcp",81`, 1)), false},
		} {
			var w probeWindow
			w.observe([]byte(serving), model)
			w.observe(raw, model)
			w.finish(tc.final, model)
			if w.Complete || w.GrantAtStop != tc.live {
				t.Fatalf("final grant want %v, window %+v", tc.live, w)
			}
		}
	})
	for _, tc := range []struct {
		name, grant, removed string
		after                int
		complete             bool
	}{
		{"resumed member traffic", string(raw), bare, 55, true},
		{"in-window member traffic", string(raw), bare, 58, true},
		{"missed removal", string(raw), serving, 60, false},
		{"no grant", serving, bare, 55, false},
		{"other socket", strings.Replace(string(raw), `"tcp",80`, `"tcp",81`, 1), bare, 55, false},
		{"lost member counter", string(raw), bare, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var w probeWindow
			w.observe(traffic(serving, 5), model)
			w.observe(traffic(tc.grant, 55), model)
			w.observe(traffic(tc.removed, tc.after), model)
			w.finish(traffic(serving, 94), model)
			if w.GrantAtStop || w.Complete != tc.complete || (tc.complete && (w.MemberBefore != 55 || w.MemberAfter != uint64(tc.after) || w.Up != 10 || w.Down != 20)) {
				t.Fatalf("window %+v", w)
			}
		})
	}
}
