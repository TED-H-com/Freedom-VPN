package enforce

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRender_ProbeGolden(t *testing.T) {
	m := probeModel()
	plan, err := Render(m, State{}, TCState{})
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "probe-serving.nft", plan.NFT)
	if strings.Contains(plan.NFT, "meta mark") || strings.Contains(plan.NFT, "ct mark") {
		t.Fatal("probe script writes a mark")
	}
	rules := plan.NFT[strings.Index(plan.NFT, "add rule"):]
	v6 := strings.Index(rules, "meta nfproto ipv6")
	dns := strings.Index(rules, "ip saddr @probe_v4 ip daddr @resolver_v4 tcp dport 53")
	deny := strings.Index(rules, "ip daddr @denied_v4")
	host := strings.Index(rules, "ip daddr @host_v4")
	tuple := strings.Index(rules, "ip daddr . meta l4proto . th dport @probe_dst_v4")
	member := strings.Index(rules, `ip saddr 100.64.1.1 counter name "u_`)
	down := strings.Index(rules, `counter name "probe_down" accept`)
	if v6 < 0 || dns < 0 || deny < 0 || host < 0 || tuple < 0 || member < 0 || down < 0 {
		t.Fatalf("missing probe rules:\n%s", plan.NFT)
	}
	if !(v6 < dns && dns < deny && deny < host && host < tuple && tuple < member && member < down) {
		t.Fatalf("probe order v6=%d dns=%d deny=%d host=%d tuple=%d member=%d down=%d", v6, dns, deny, host, tuple, member, down)
	}
	if !strings.Contains(plan.NFT, "100.64.8.1 timeout 30s") || !strings.Contains(plan.NFT, "1.2.3.4 . tcp . 80 timeout 30s") {
		t.Fatal("probe elements missing")
	}
	if !strings.Contains(plan.NFT, `ip saddr @probe_v4 snat ip to 192.0.2.37`) {
		t.Fatal("probe SNAT missing")
	}
	base, err := RenderBaseline(m, State{})
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "probe-baseline.nft", base)
	brules := base[strings.Index(base, "add rule"):]
	if strings.Count(brules, " accept") != 6 {
		t.Fatalf("baseline probe accepts:\n%s", base)
	}
	if strings.Contains(base, "ip saddr 100.64.1.1") {
		t.Fatal("baseline probe opened a member accept")
	}
}

func TestRender_ProbeNilRemovesSets(t *testing.T) {
	state := State{Sets: map[string]bool{setProbeV4: true, setProbeDstV4: true, "allowed_v4": true}}
	plan, err := Render(goldenModel(), state, TCState{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plan.NFT, "@probe_v4") || strings.Contains(plan.NFT, "@probe_dst_v4") {
		t.Fatal("nil probe still matches the probe sets")
	}
	if !strings.Contains(plan.NFT, "delete set inet fvpn probe_v4") || !strings.Contains(plan.NFT, "delete set inet fvpn probe_dst_v4") {
		t.Fatal("nil probe did not delete the probe sets")
	}
	del := strings.LastIndex(plan.NFT, "delete set")
	add := strings.LastIndex(plan.NFT, "add rule")
	if del < add {
		t.Fatal("probe set deleted before the chains were replaced")
	}
	base, err := RenderBaseline(Model{Datapath: goldenModel().Datapath}, state)
	if err != nil {
		t.Fatal(err)
	}
	brules := base[strings.Index(base, "add rule"):]
	if strings.Contains(brules, " accept") || !strings.Contains(base, "delete set inet fvpn probe_v4") {
		t.Fatalf("nil baseline:\n%s", base)
	}
}

func TestRender_ProbeRejects(t *testing.T) {
	now := goldenModel().Now
	cases := []struct {
		name string
		edit func(*Model)
	}{
		{"wide source", func(m *Model) { m.Probe.SourceV4 = mustPrefix("100.64.8.0/24") }},
		{"wide dest", func(m *Model) { m.Probe.Destinations[0].AddrV4 = mustPrefix("1.2.3.0/24") }},
		{"rfc1918", func(m *Model) { m.Probe.Destinations[0].AddrV4 = mustPrefix("10.1.1.1/32") }},
		{"link local", func(m *Model) { m.Probe.Destinations[0].AddrV4 = mustPrefix("169.254.1.50/32") }},
		{"metadata", func(m *Model) { m.Probe.Destinations[0].AddrV4 = mustPrefix("169.254.169.254/32") }},
		{"doc range", func(m *Model) { m.Probe.Destinations[0].AddrV4 = mustPrefix("203.0.113.10/32") }},
		{"host", func(m *Model) {
			m.Probe.Destinations[0].AddrV4 = mustPrefix("192.0.2.37/32")
			m.Probe.Destinations[0].Port = 9
		}},
		{"admin", func(m *Model) {
			m.Probe.Destinations[0].AddrV4 = mustPrefix("192.0.2.37/32")
			m.Probe.Destinations[0].Port = 443
		}},
		{"proto", func(m *Model) { m.Probe.Destinations[0].Proto = "icmp" }},
		{"port", func(m *Model) { m.Probe.Destinations[0].Port = 0 }},
		{"empty", func(m *Model) {
			m.Probe.Destinations = nil
			m.Probe.ResolverDNS = false
		}},
		{"past", func(m *Model) { m.Probe.ExpiresAt = now.Add(-time.Second) }},
		{"subsecond", func(m *Model) { m.Probe.ExpiresAt = now.Add(500 * time.Millisecond) }},
		{"too long", func(m *Model) {
			m.Probe.ExpiresAt = now.Add(time.Duration(ProbeMaxSeconds)*time.Second + time.Nanosecond)
		}},
		{"no now", func(m *Model) { m.Now = time.Time{} }},
		{"peer", func(m *Model) { m.Probe.PeerID = "" }},
		{"member peer", func(m *Model) { m.Probe.PeerID = "peer-a1" }},
		{"member addr", func(m *Model) { m.Probe.SourceV4 = mustPrefix("100.64.1.1/32") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := probeModel()
			tc.edit(&m)
			if _, err := Render(m, State{}, TCState{}); err == nil {
				t.Fatal("serving accepted the probe")
			}
			if _, err := RenderBaseline(m, State{}); err == nil {
				t.Fatal("baseline accepted the probe")
			}
		})
	}
	m := probeModel()
	m.Probe.Destinations[0].Port = 443
	if _, err := Render(m, State{}, TCState{}); err != nil {
		t.Fatal(err)
	}
	m = probeModel()
	m.Probe.ExpiresAt = m.Now.Add(time.Duration(ProbeMaxSeconds) * time.Second)
	plan, err := Render(m, State{}, TCState{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.NFT, "100.64.8.1 timeout 300s") {
		t.Fatal("300s probe was not admitted")
	}
	m = probeModel()
	m.DeniedV4 = Without(SpecDeniedV4(), mustPrefix("203.0.113.0/24"))
	m.Probe.Destinations[0].AddrV4 = mustPrefix("203.0.113.10/32")
	plan, err = Render(m, State{}, TCState{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.NFT, "203.0.113.10 . tcp . 80") {
		t.Fatal("lab internet destination was rejected")
	}
}

func TestSamples_ProbeNotUsage(t *testing.T) {
	got, err := Samples(smallModel(), map[string]CounterValue{
		counterProbeUp:   {Packets: 4, Bytes: 400},
		counterProbeDown: {Packets: 3, Bytes: 300},
		counterDenied:    {Packets: 1, Bytes: 40},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("probe counters entered usage: %+v", got)
	}
}

func TestVerify_Probe(t *testing.T) {
	m := smallModel()
	m.Probe = probeModel().Probe
	plan, err := Render(m, State{}, TCState{})
	if err != nil {
		t.Fatal(err)
	}
	raw := probeServingFixture(m, plan.Assignments, true)
	if err := verifyServingRuleset(raw, m, plan.Assignments); err != nil {
		t.Fatal(err)
	}
	base := probeBaselineFixture(m, true)
	if err := VerifyBaseline(base, m); err != nil {
		t.Fatal(err)
	}
	if err := VerifyBaseline(probeBaselineFixture(m, false), m); err == nil || !strings.Contains(err.Error(), string(ReasonProbeUnbounded)) {
		t.Fatalf("unbounded: %v", err)
	}
	extra := appendForwardAccept(base)
	if err := VerifyBaseline(extra, m); err == nil || !strings.Contains(err.Error(), string(ReasonIsolationBaselineMissing)) {
		t.Fatalf("extra accept: %v", err)
	}
	plain := smallModel()
	if err := verifyServingRuleset(raw, plain, plan.Assignments); err == nil {
		t.Fatal("probe rules matched a model with no probe")
	}
}

func probeModel() Model {
	m := goldenModel()
	m.Probe = &ProbeException{
		PeerID:   "peer-probe",
		SourceV4: mustPrefix("100.64.8.1/32"),
		Destinations: []ProbeDestination{{
			AddrV4: mustPrefix("1.2.3.4/32"),
			Proto:  "tcp",
			Port:   80,
		}},
		ResolverDNS: true,
		ExpiresAt:   m.Now.Add(30 * time.Second),
	}
	return m
}

func probeServingFixture(m Model, assignments map[uuid.UUID]uint16, bounded bool) []byte {
	minor := assignments[m.Bindings[0].MemberID]
	classid := ClassID(minor)
	up := usageCounter(dirUpload, m.Bindings[0].DeviceID)
	dn := usageCounter(dirDownload, m.Bindings[0].DeviceID)
	addr := m.Bindings[0].AllowedV4[0].Addr().String()
	in := m.Datapath.MemberIngress
	ul := m.Datapath.Uplink
	timeout := map[string]any{"timeout": 30, "expires": 29}
	if !bounded {
		timeout = map[string]any{}
	}
	doc := map[string]any{
		"nftables": []any{
			map[string]any{"chain": map[string]any{"family": "inet", "table": "fvpn", "name": "forward", "type": "filter", "hook": "forward", "prio": -150, "policy": "drop"}},
			map[string]any{"rule": map[string]any{"family": "inet", "table": "fvpn", "chain": "forward", "comment": fmt.Sprintf("fvpn_generation=%d fvpn_metering=%s", m.Generation, MeteringVersion), "expr": []any{map[string]any{"match": map[string]any{"left": "never", "right": "never"}}}}},
			ruleExpr("forward", matchMeta("nfproto", "ipv6"), map[string]any{"drop": nil}),
			ruleExpr("forward", matchPayload("!=", "saddr", "@allowed_v4"), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", in), matchMetaIface("oifname", ul), matchPayload("==", "saddr", "@probe_v4"), matchPayload("==", "daddr", "@resolver_v4"), matchDport("tcp", 53), namedCounter(counterProbeDNSUp), map[string]any{"accept": nil}),
			ruleExpr("forward", matchMetaIface("iifname", in), matchMetaIface("oifname", ul), matchPayload("==", "saddr", "@probe_v4"), matchPayload("==", "daddr", "@resolver_v4"), matchDport("udp", 53), namedCounter(counterProbeDNSUp), map[string]any{"accept": nil}),
			ruleExpr("forward", matchPayload("==", "daddr", "@resolver_v4"), namedCounter(counterBadDNS), map[string]any{"drop": nil}),
			ruleExpr("forward", matchPayload("==", "daddr", "@denied_v4"), map[string]any{"drop": nil}),
			ruleExpr("forward", matchPayload("==", "daddr", "@host_v4"), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", in), matchMetaIface("oifname", ul), matchPayload("==", "saddr", "@probe_v4"), matchProbeTuple("daddr", "dport"), namedCounter(counterProbeUp), map[string]any{"accept": nil}),
			ruleExpr("forward", matchMetaIface("iifname", in), matchMetaIface("oifname", ul), matchPayload("==", "saddr", addr), namedCounter(up), manglePriority(classid), map[string]any{"accept": nil}),
			ruleExpr("forward", matchPayload("!=", "daddr", "@allowed_v4"), map[string]any{"drop": nil}),
			ruleExpr("forward", matchCTState("!=", "established", "related"), namedCounter(counterNoDown), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@resolver_v4"), matchPayload("==", "daddr", "@probe_v4"), matchSport("tcp", 53), matchEstablished(), namedCounter(counterProbeDNSDown), map[string]any{"accept": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@resolver_v4"), matchPayload("==", "daddr", "@probe_v4"), matchSport("udp", 53), matchEstablished(), namedCounter(counterProbeDNSDown), map[string]any{"accept": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@resolver_v4"), namedCounter(counterDeniedDown), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@denied_v4"), namedCounter(counterDeniedDown), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@host_v4"), namedCounter(counterDeniedDown), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "daddr", "@probe_v4"), matchProbeTuple("saddr", "sport"), matchCTState("in", "established"), namedCounter(counterProbeDown), map[string]any{"accept": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "daddr", addr), namedCounter(dn), manglePriority(classid), map[string]any{"accept": nil}),
			map[string]any{"chain": map[string]any{"family": "inet", "table": "fvpn", "name": "input", "type": "filter", "hook": "input", "prio": -150, "policy": "accept"}},
			ruleExpr("input", matchMetaIface("iifname", in), map[string]any{"drop": nil}),
			ruleExpr("input", matchPayload("==", "saddr", "100.64.0.0/10"), map[string]any{"drop": nil}),
			map[string]any{"chain": map[string]any{"family": "inet", "table": "fvpn", "name": "output", "type": "filter", "hook": "output", "prio": -150, "policy": "accept"}},
			map[string]any{"chain": map[string]any{"family": "inet", "table": "fvpn", "name": "postrouting", "type": "nat", "hook": "postrouting", "prio": 100, "policy": "accept"}},
			ruleExpr("postrouting", matchMetaIface("oifname", ul), map[string]any{"snat": map[string]any{"addr": m.Datapath.SNAT.String()}}),
			ruleExpr("postrouting", matchMetaIface("oifname", ul), matchPayload("==", "saddr", "@probe_v4"), map[string]any{"snat": map[string]any{"addr": m.Datapath.SNAT.String()}}),
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": up, "packets": 1, "bytes": 100}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": dn, "packets": 1, "bytes": 100}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterProbeDNSUp}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterProbeDNSDown}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterProbeUp, "packets": 0, "bytes": 0}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterProbeDown, "packets": 0, "bytes": 0}},
			map[string]any{"set": map[string]any{"table": "fvpn", "name": "probe_v4", "elem": []any{elemVal("100.64.8.1", timeout)}}},
			map[string]any{"set": map[string]any{"table": "fvpn", "name": "probe_dst_v4", "elem": []any{elemVal(map[string]any{"concat": []any{"1.2.3.4", "tcp", 80}}, timeout)}}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterDeniedDown}},
			resolverSetFixture(m),
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return f27StaticSets(f34PMTUFixture(f34MSSFixture(raw, m), m), m)
}

func probeBaselineFixture(m Model, bounded bool) []byte {
	in := m.Datapath.MemberIngress
	ul := m.Datapath.Uplink
	timeout := map[string]any{"timeout": 30, "expires": 29}
	if !bounded {
		timeout = map[string]any{}
	}
	doc := map[string]any{
		"nftables": []any{
			map[string]any{"chain": map[string]any{"family": "inet", "table": "fvpn", "name": "forward", "type": "filter", "hook": "forward", "prio": -150, "policy": "drop"}},
			map[string]any{"rule": map[string]any{"family": "inet", "table": "fvpn", "chain": "forward", "comment": "fvpn_generation=0 fvpn_baseline=1 fvpn_metering=" + MeteringVersion, "expr": []any{map[string]any{"match": map[string]any{"left": "never", "right": "never"}}}}},
			ruleExpr("forward", matchMeta("nfproto", "ipv6"), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", in), matchMetaIface("oifname", ul), matchPayload("==", "saddr", "@probe_v4"), matchPayload("==", "daddr", "@resolver_v4"), matchDport("tcp", 53), namedCounter(counterProbeDNSUp), map[string]any{"accept": nil}),
			ruleExpr("forward", matchMetaIface("iifname", in), matchMetaIface("oifname", ul), matchPayload("==", "saddr", "@probe_v4"), matchPayload("==", "daddr", "@resolver_v4"), matchDport("udp", 53), namedCounter(counterProbeDNSUp), map[string]any{"accept": nil}),
			ruleExpr("forward", matchPayload("==", "daddr", "@denied_v4"), map[string]any{"drop": nil}),
			ruleExpr("forward", matchPayload("==", "daddr", "@host_v4"), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", in), matchMetaIface("oifname", ul), matchPayload("==", "saddr", "@probe_v4"), matchProbeTuple("daddr", "dport"), namedCounter(counterProbeUp), map[string]any{"accept": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@resolver_v4"), matchPayload("==", "daddr", "@probe_v4"), matchSport("tcp", 53), matchEstablished(), namedCounter(counterProbeDNSDown), map[string]any{"accept": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@resolver_v4"), matchPayload("==", "daddr", "@probe_v4"), matchSport("udp", 53), matchEstablished(), namedCounter(counterProbeDNSDown), map[string]any{"accept": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@resolver_v4"), namedCounter(counterDeniedDown), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@denied_v4"), namedCounter(counterDeniedDown), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "saddr", "@host_v4"), namedCounter(counterDeniedDown), map[string]any{"drop": nil}),
			ruleExpr("forward", matchMetaIface("iifname", ul), matchMetaIface("oifname", in), matchPayload("==", "daddr", "@probe_v4"), matchProbeTuple("saddr", "sport"), matchCTState("in", "established"), namedCounter(counterProbeDown), map[string]any{"accept": nil}),
			map[string]any{"chain": map[string]any{"family": "inet", "table": "fvpn", "name": "input", "type": "filter", "hook": "input", "prio": -150, "policy": "accept"}},
			ruleExpr("input", matchMetaIface("iifname", in), map[string]any{"drop": nil}),
			map[string]any{"chain": map[string]any{"family": "inet", "table": "fvpn", "name": "output", "type": "filter", "hook": "output", "prio": -150, "policy": "accept"}},
			map[string]any{"chain": map[string]any{"family": "inet", "table": "fvpn", "name": "postrouting", "type": "nat", "hook": "postrouting", "prio": 100, "policy": "accept"}},
			ruleExpr("postrouting", matchMetaIface("oifname", ul), matchPayload("==", "saddr", "@probe_v4"), map[string]any{"snat": map[string]any{"addr": m.Datapath.SNAT.String()}}),
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterProbeDNSUp}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterProbeDNSDown}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterProbeUp, "packets": 0, "bytes": 0}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterProbeDown, "packets": 0, "bytes": 0}},
			map[string]any{"set": map[string]any{"table": "fvpn", "name": "probe_v4", "elem": []any{elemVal("100.64.8.1", timeout)}}},
			map[string]any{"set": map[string]any{"table": "fvpn", "name": "probe_dst_v4", "elem": []any{elemVal(map[string]any{"concat": []any{"1.2.3.4", "tcp", 80}}, timeout)}}},
			map[string]any{"counter": map[string]any{"table": "fvpn", "name": counterDeniedDown}},
			resolverSetFixture(m),
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return f27StaticSets(f27ChangeSet(raw, "allowed_v4", func(set map[string]any) { set["flags"] = []any{"timeout"} }), m)
}

func resolverSetFixture(m Model) map[string]any {
	elems := make([]any, 0, len(m.Resolvers))
	for _, addr := range m.Resolvers {
		elems = append(elems, elemVal(addr.String(), nil))
	}
	return map[string]any{"set": map[string]any{"table": "fvpn", "name": "resolver_v4", "elem": elems}}
}

func appendForwardAccept(raw []byte) []byte {
	var doc struct {
		Nftables []json.RawMessage `json:"nftables"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		panic(err)
	}
	doc.Nftables = append(doc.Nftables, json.RawMessage(`{"rule":{"family":"inet","table":"fvpn","chain":"forward","expr":[{"counter":{"name":"ctbase"}},{"accept":null}]}}`))
	out, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return out
}

func ruleExpr(chain string, expr ...any) map[string]any {
	return map[string]any{"rule": map[string]any{"family": "inet", "table": "fvpn", "chain": chain, "expr": expr}}
}

func matchMeta(key, val string) map[string]any {
	return map[string]any{"match": map[string]any{"op": "==", "left": map[string]any{"meta": map[string]any{"key": key}}, "right": val}}
}

func matchMetaIface(key, val string) map[string]any { return matchMeta(key, val) }

func matchPayload(op, field, right string) map[string]any {
	return map[string]any{"match": map[string]any{"op": op, "left": map[string]any{"payload": map[string]any{"protocol": "ip", "field": field}}, "right": right}}
}

func matchDport(proto string, port int) map[string]any {
	return map[string]any{"match": map[string]any{"op": "==", "left": map[string]any{"payload": map[string]any{"protocol": proto, "field": "dport"}}, "right": port}}
}

func matchSport(proto string, port int) map[string]any {
	return map[string]any{"match": map[string]any{"op": "==", "left": map[string]any{"payload": map[string]any{"protocol": proto, "field": "sport"}}, "right": port}}
}

func matchEstablished() map[string]any {
	return matchCTState("in", "established", "related")
}

func matchCTState(op string, states ...string) map[string]any {
	right := make([]any, len(states))
	for i, s := range states {
		right[i] = s
	}
	return map[string]any{"match": map[string]any{"op": op, "left": map[string]any{"ct": map[string]any{"key": "state"}}, "right": right}}
}

func namedCounter(name string) map[string]any {
	return map[string]any{"counter": map[string]any{"name": name}}
}

func manglePriority(classid uint32) map[string]any {
	return map[string]any{"mangle": map[string]any{"key": map[string]any{"meta": map[string]any{"key": "priority"}}, "value": classid}}
}

func TestVerify_ProbeDNSAcceptIsNarrow(t *testing.T) {
	m := smallModel()
	m.Probe = probeModel().Probe
	plan, err := Render(m, State{}, TCState{})
	if err != nil {
		t.Fatal(err)
	}
	raw := probeServingFixture(m, plan.Assignments, true)
	if err := verifyServingRuleset(raw, m, plan.Assignments); err != nil {
		t.Fatal(err)
	}
	in, ul := m.Datapath.MemberIngress, m.Datapath.Uplink
	wide := appendNft(raw, ruleExpr("forward",
		matchMetaIface("iifname", in),
		matchMetaIface("oifname", ul),
		matchPayload("==", "saddr", "@probe_v4"),
		namedCounter(counterProbeUp),
		map[string]any{"accept": nil},
	))
	err = verifyServingRuleset(wide, m, plan.Assignments)
	if ReasonCode(err) != ReasonIsolation || !strings.Contains(err.Error(), "wider than the DNS or tuple exception") {
		t.Fatalf("serving wide accept: %v", err)
	}
	base := probeBaselineFixture(m, true)
	if err := VerifyBaseline(base, m); err != nil {
		t.Fatal(err)
	}
	twoPort := appendNft(base, ruleExpr("forward",
		matchMetaIface("iifname", in),
		matchMetaIface("oifname", ul),
		matchPayload("==", "saddr", "@probe_v4"),
		matchPayload("==", "daddr", "@resolver_v4"),
		matchDport("tcp", 53),
		matchDport("tcp", 80),
		namedCounter(counterProbeUp),
		map[string]any{"accept": nil},
	))
	err = VerifyBaseline(twoPort, m)
	if ReasonCode(err) != ReasonIsolation || !strings.Contains(err.Error(), "wider than the DNS or tuple exception") {
		t.Fatalf("two-port accept: %v", err)
	}
	extra := appendNft(raw, map[string]any{"set": map[string]any{
		"table": "fvpn", "name": "resolver_v4",
		"elem": []any{elemVal("203.0.113.53", nil)},
	}})
	err = verifyServingRuleset(extra, m, plan.Assignments)
	if ReasonCode(err) != ReasonIsolation || !strings.Contains(err.Error(), "resolver_v4 is not exactly the configured resolvers") || strings.Contains(err.Error(), "203.0.113.53") || strings.Contains(err.Error(), "198.51.100.53") {
		t.Fatalf("extra resolver: %v", err)
	}
	swapped := m
	cp := *m.Probe
	swapped.Probe = &cp
	swapped.Resolvers = []netip.Addr{mustAddr("198.51.100.54")}
	err = VerifyBaseline(base, swapped)
	if ReasonCode(err) != ReasonIsolation || !strings.Contains(err.Error(), "resolver_v4 is not exactly the configured resolvers") || strings.Contains(err.Error(), "198.51.100") {
		t.Fatalf("resolver mismatch: %v", err)
	}
	if strings.Count(string(base), `"udp"`) != 2 {
		t.Fatalf("udp markers=%d", strings.Count(string(base), `"udp"`))
	}
	bothTCP := []byte(strings.Replace(string(base), `"udp"`, `"tcp"`, 1))
	err = VerifyBaseline(bothTCP, m)
	if ReasonCode(err) != ReasonIsolation || !strings.Contains(err.Error(), "one tcp and one udp port 53") {
		t.Fatalf("both tcp: %v", err)
	}
}

func appendNft(raw []byte, obj any) []byte {
	var doc struct {
		Nftables []json.RawMessage `json:"nftables"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		panic(err)
	}
	body, err := json.Marshal(obj)
	if err != nil {
		panic(err)
	}
	doc.Nftables = append(doc.Nftables, body)
	out, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return out
}

func elemVal(val any, extra map[string]any) map[string]any {
	body := map[string]any{"val": val}
	for k, v := range extra {
		body[k] = v
	}
	return map[string]any{"elem": body}
}

func TestAT25_NoProbeRetainedCounterOnIngressDrop(t *testing.T) {
	m := smallModel()
	plan, err := Render(m, State{}, TCState{})
	if err != nil {
		t.Fatal(err)
	}
	// A retained diagnostic counter on an ingress drop supplies no
	// traversal evidence when the model has no probe.
	for _, serving := range []bool{false, true} {
		raw := fixtureBaseline()
		if serving {
			raw = fixtureServing(m, plan.Assignments)
		}
		s := string(raw)
		input := strings.Index(s, `"chain":"input"`)
		if input < 0 || !strings.Contains(s[input:], `{"drop":null}`) {
			t.Fatal("missing ingress drop fixture")
		}
		s = s[:input] + strings.Replace(s[input:], `{"drop":null}`, `{"counter":{"name":"probe_up"}},{"drop":null}`, 1)
		s = strings.Replace(s, `"nftables":[`, `"nftables":[{"counter":{"family":"inet","table":"fvpn","name":"probe_up","packets":1,"bytes":64}},`, 1)
		if serving {
			err = verifyServingRuleset([]byte(s), m, plan.Assignments)
		} else {
			err = VerifyBaseline([]byte(s), Model{Datapath: m.Datapath})
		}
		if err != nil {
			t.Errorf("serving=%v: %v", serving, err)
		}
	}
}

// Endpoint counters may be driven only by the issued sockets. Resolver
// exchanges and related ICMP errors must never supply either delta.
func TestAT25_ProbeEndpointCounters(t *testing.T) {
	m := probeModel()
	base, err := RenderBaseline(m, State{})
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"probe_up", "probe_down"} {
		if strings.Count(base, `counter name "`+token+`" accept`) != 1 {
			t.Errorf("%s shared with resolver traffic", token)
		}
	}
	if !strings.Contains(base, `ip daddr @probe_v4 ip saddr . meta l4proto . th sport @probe_dst_v4 ct state established counter name "probe_down" accept`) {
		t.Error("probe return is not scoped to established endpoint replies")
	}
	raw := probeBaselineFixture(m, true)
	if err := VerifyBaseline(raw, m); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Items []map[string]json.RawMessage `json:"nftables"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, item := range doc.Items {
		if item["rule"] == nil {
			continue
		}
		var rule struct {
			Chain string `json:"chain"`
			Expr  []any  `json:"expr"`
		}
		if err := json.Unmarshal(item["rule"], &rule); err != nil {
			t.Fatal(err)
		}
		expr := rule.Expr
		if rule.Chain != "forward" || len(expr) < 4 {
			continue
		}
		body := string(item["rule"])
		edits := map[string][]any{}
		n := 3
		switch {
		case strings.Contains(body, "@resolver_v4") && strings.Contains(body, "@probe_v4"):
			n = len(expr) - 2
			counter := counterProbeUp
			if strings.Contains(body, "sport") {
				counter = counterProbeDown
			}
			edits["DNS counted as endpoint"] = []any{namedCounter(counter), map[string]any{"accept": nil}}
		case strings.Contains(body, `"probe_down"`):
			edits["unrestricted return"] = []any{matchEstablished(), namedCounter(counterProbeDown), map[string]any{"accept": nil}}
			edits["related return"] = []any{matchProbeTuple("saddr", "sport"), matchEstablished(), namedCounter(counterProbeDown), map[string]any{"accept": nil}}
			edits["wrong reply socket"] = []any{matchProbeTuple("saddr", "dport"), matchCTState("in", "established"), namedCounter(counterProbeDown), map[string]any{"accept": nil}}
		case strings.Contains(body, `"probe_up"`):
			edits["counter before match"] = []any{namedCounter(counterProbeUp), matchProbeTuple("daddr", "dport"), map[string]any{"accept": nil}}
			edits["wrong upload socket"] = []any{matchProbeTuple("daddr", "sport"), namedCounter(counterProbeUp), map[string]any{"accept": nil}}
		}
		for name, tail := range edits {
			mutated := append(append([]any{}, expr[:n]...), tail...)
			replacement, _ := json.Marshal(ruleExpr(rule.Chain, mutated...)["rule"])
			if err := VerifyBaseline([]byte(strings.Replace(string(raw), body, string(replacement), 1)), m); err == nil {
				t.Errorf("%s accepted", name)
			}
		}
	}
}

func matchProbeTuple(addr, port string) map[string]any {
	return map[string]any{"match": map[string]any{"op": "==", "left": map[string]any{"concat": []any{
		map[string]any{"payload": map[string]any{"protocol": "ip", "field": addr}},
		map[string]any{"meta": map[string]any{"key": "l4proto"}},
		map[string]any{"payload": map[string]any{"protocol": "th", "field": port}},
	}}, "right": "@probe_dst_v4"}}
}
