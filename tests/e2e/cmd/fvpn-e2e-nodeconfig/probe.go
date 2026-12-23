package main

// TEST ONLY observer and traffic generator. Neither writes nftables state,
// challenges or attestations. All output is aggregate, without peer identities.
import (
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/tests/e2e/internal/probeauth"
	"github.com/google/uuid"
)

func probeClient() error {
	if len(os.Args) != 3 {
		return fmt.Errorf("probe id required")
	}
	id, err := uuid.Parse(os.Args[2])
	if err != nil {
		return err
	}
	raw, err := os.ReadFile("/var/lib/vpn-node/e2e/probe.secret")
	if err != nil {
		return err
	}
	key := []byte(strings.TrimSpace(string(raw)))
	addr, err := net.ResolveUDPAddr("udp4", "releases.example.invalid:4443")
	if err != nil {
		return err
	}
	conn, err := net.DialUDP("udp4", nil, addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	packet := probeauth.Seal(key, id, false)
	attempts, writes, success := 0, 0, 0
	var response [256]byte
	until := time.Now().Add(180 * time.Second)
	for time.Now().Before(until) {
		if _, err := os.Stat("/var/lib/vpn-node/e2e/probe-stop"); err == nil {
			break
		}
		_ = conn.SetDeadline(time.Now().Add(5 * time.Millisecond))
		attempts++
		if _, err = conn.Write(packet); err == nil {
			writes++
			n, e := conn.Read(response[:])
			if e == nil {
				got, ok := probeauth.Open(key, response[:n], true)
				if ok && got == id {
					success++
				}
			}
		}
		time.Sleep(time.Millisecond)
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]int{"attempts": attempts, "successful_writes": writes, "write_errors": attempts - writes, "authenticated_udp_replies": success})
}

type probeWindow struct {
	Complete            bool    `json:"complete"`
	GrantAtStop         bool    `json:"grant_at_stop"`
	Samples             int     `json:"samples"`
	GrantSamples        int     `json:"grant_samples"`
	SourceElements      int     `json:"source_elements"`
	DestinationElements int     `json:"destination_elements"`
	MaxTimeoutSeconds   float64 `json:"max_timeout_seconds"`
	Up                  uint64  `json:"probe_up_bytes"`
	Down                uint64  `json:"probe_down_bytes"`
	MemberBefore        uint64  `json:"member_bytes_before"`
	MemberAfter         uint64  `json:"member_bytes_after"`
	ElementsAfter       int     `json:"elements_after"`

	initialUp, initialDown uint64
	invalid                bool
	members                map[string]uint64
}

// The lab issues one UDP socket without resolver DNS. Reconstruct the
// expected baseline from that configuration, independent of the listing.
func probeWatchModel() (enforce.Model, error) {
	var cfg struct {
		Datapath enforce.Datapath `json:"datapath"`
		Host     []netip.Prefix   `json:"host_v4"`
		Extra    []netip.Prefix   `json:"extra_denied_v4"`
		Exempt   []netip.Prefix   `json:"test_exempt_v4"`
		TestMode bool             `json:"test_mode"`
	}
	raw, err := os.ReadFile("/etc/vpn-node/agent-run.json")
	var probe enforce.ProbeException
	if err != nil || json.Unmarshal(raw, &cfg) != nil || json.NewDecoder(os.Stdin).Decode(&probe) != nil || len(probe.Destinations) != 1 || probe.ResolverDNS {
		return enforce.Model{}, fmt.Errorf("probe observer configuration unavailable")
	}
	m := enforce.Model{Datapath: cfg.Datapath, HostV4: cfg.Host, ExtraDeniedV4: cfg.Extra, Probe: &probe, Now: time.Now()}
	if cfg.TestMode {
		m.DeniedV4 = enforce.Without(enforce.SpecDeniedV4(), cfg.Exempt...)
	}
	// Verify the kernel ceiling here. assessProbe separately checks the
	// measured original timeout against the shorter candidate challenge.
	probe.ExpiresAt = m.Now.Add(enforce.ProbeMaxSeconds * time.Second)
	return m, nil
}

// Retained endpoint counters start at the last sample before installation.
// Bracket member accounting more tightly, from the first verified grant to
// the first verified bare baseline, before serving can resume.
func (w *probeWindow) observe(raw []byte, m enforce.Model) {
	rs, err := enforce.ParseRuleset(raw)
	if err != nil || !rs.Sets["allowed_v4"] {
		return
	}
	w.Samples++
	up, upOK := rs.Counters["probe_up"]
	down, downOK := rs.Counters["probe_down"]
	sources, dests := rs.Elements["probe_v4"], rs.Elements["probe_dst_v4"]
	w.ElementsAfter = len(sources) + len(dests)
	grant := rs.Sets["probe_v4"] || rs.Sets["probe_dst_v4"]
	if w.Complete {
		if grant {
			w.invalid = true
		}
		return
	}
	if !grant && w.GrantSamples == 0 {
		w.initialUp, w.initialDown = up.Bytes, down.Bytes
		w.invalid = w.invalid || upOK != downOK
		return
	}
	if !grant {
		m.Probe = nil
	}
	if w.Samples == 1 || !upOK || !downOK || up.Bytes < w.initialUp+w.Up || down.Bytes < w.initialDown+w.Down || enforce.VerifyBaseline(raw, m) != nil {
		w.invalid = true
		return
	}
	w.Up, w.Down = up.Bytes-w.initialUp, down.Bytes-w.initialDown
	members := make(map[string]uint64)
	var total uint64
	for name, c := range rs.Counters {
		if strings.HasPrefix(name, "u_") || strings.HasPrefix(name, "d_") {
			members[name] = c.Bytes
			total += c.Bytes
		}
	}
	if w.GrantSamples == 0 {
		w.MemberBefore = total
	} else {
		if len(members) != len(w.members) {
			w.invalid = true
		}
		for name, previous := range w.members {
			if current, ok := members[name]; !ok || current < previous {
				w.invalid = true
			}
		}
	}
	w.members = members
	w.MemberAfter = total
	if !grant {
		w.Complete = !w.invalid
		return
	}
	w.GrantSamples++
	w.SourceElements, w.DestinationElements = len(sources), len(dests)
	for _, key := range []string{"probe_v4", "probe_dst_v4"} {
		for _, el := range rs.Elements[key] {
			w.MaxTimeoutSeconds = max(w.MaxTimeoutSeconds, float64(el.Seconds))
		}
	}
}

func (w *probeWindow) finish(raw []byte, model enforce.Model) {
	samples := w.Samples
	w.observe(raw, model)
	w.Complete = w.Complete && !w.invalid && samples < w.Samples
	// Only the stop-time listing can prove a surviving grant. A previous
	// sample's retained element counts are insufficient if this read failed.
	w.GrantAtStop = model.Probe != nil && enforce.VerifyBaseline(raw, model) == nil
}

func probeWatch() error {
	model, err := probeWatchModel()
	if err != nil {
		return err
	}
	var out probeWindow
	until := time.Now().Add(180 * time.Second)
	for time.Now().Before(until) {
		_, stopErr := os.Stat("/var/lib/vpn-node/e2e/probe-stop")
		raw, err := exec.Command("nft", "-j", "list", "table", "inet", "fvpn").Output()
		if stopErr == nil {
			if err != nil {
				raw = nil
			}
			out.finish(raw, model)
			return json.NewEncoder(os.Stdout).Encode(out)
		}
		if err == nil {
			out.observe(raw, model)
		}
		time.Sleep(5 * time.Millisecond)
	}
	out.Complete = false
	return json.NewEncoder(os.Stdout).Encode(out)
}
