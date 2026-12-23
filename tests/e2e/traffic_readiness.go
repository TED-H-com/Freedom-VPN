package e2e

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/google/uuid"
)

type admission struct {
	source           netip.Addr
	generation       uint64
	upload, download uint64
	accepts          int
}

func (a admission) samePolicy(b admission) bool {
	return a.generation != 0 && a.generation == b.generation && a.source == b.source
}

// Both parsers see the same listing. Named counters survive replacement,
// including replacement by an empty positive-generation recovery policy.
func deviceAdmission(raw, heartbeat []byte, device uuid.UUID, source netip.Addr, now time.Time) (admission, bool) {
	st, err := enforce.ParseState(raw)
	if err != nil || device == uuid.Nil || !source.Is4() || st.Generation == 0 || !servingGeneration(heartbeat, st.Generation, now) {
		return admission{}, false
	}
	rs, err := enforce.ParseRuleset(raw)
	fwd := rs.Chains["forward"]
	if err != nil || fwd.Hook != "forward" || fwd.Policy != "drop" || rs.Tainted["allowed_v4"] || !slices.Contains(rs.SetFlags["allowed_v4"], "timeout") {
		return admission{}, false
	}
	suffix := strings.ReplaceAll(device.String(), "-", "")
	up, upOK := st.Counters["u_"+suffix]
	down, downOK := st.Counters["d_"+suffix]
	if !upOK || !downOK || !activeGrant(raw, source) {
		return admission{}, false
	}
	a := admission{source: source, generation: st.Generation, upload: up.Bytes, download: down.Bytes}
	host := netip.PrefixFrom(source, 32)
	var upload, download bool
	for _, rule := range fwd.Rules {
		if strings.Contains(rule.Comment, "fvpn_baseline=1") {
			return admission{}, false
		}
		if rule.Verdict != "accept" || rule.Tainted || len(rule.IIF) != 1 || len(rule.OIF) != 1 {
			continue
		}
		in, out := rule.IIF[0], rule.OIF[0]
		if in == "fvmb0" || out == "fvmb0" {
			a.accepts++
		}
		// Require the general member rules, not a DNS or related ICMP exception.
		if rule.ICMPMatch || len(rule.Dports)+len(rule.Sports)+len(rule.SaddrSets)+len(rule.DaddrSets) != 0 {
			continue
		}
		if in == "fvmb0" && out == "fvup0" && rule.Counter == "u_"+suffix && slices.Contains(rule.Saddrs, host) {
			upload = true
		}
		if in == "fvup0" && out == "fvmb0" && rule.Counter == "d_"+suffix && slices.Contains(rule.Daddrs, host) {
			download = true
		}
	}
	return a, upload && download
}

// The enforcement parser treats a zero expiry as absent and can fall back
// to the original timeout. Require positive remaining life in the lab listing.
func activeGrant(raw []byte, source netip.Addr) bool {
	var doc struct {
		Items []struct {
			Set struct {
				Name     string          `json:"name"`
				Elements json.RawMessage `json:"elem"`
			} `json:"set"`
		} `json:"nftables"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return false
	}
	for _, item := range doc.Items {
		if item.Set.Name != "allowed_v4" {
			continue
		}
		var entries []struct {
			Element struct {
				Address netip.Addr `json:"val"`
				Timeout uint32     `json:"timeout"`
				Expires uint32     `json:"expires"`
			} `json:"elem"`
		}
		if json.Unmarshal(item.Set.Elements, &entries) != nil {
			return false
		}
		for _, entry := range entries {
			el := entry.Element
			if el.Address == source && el.Timeout > 0 && el.Expires > 0 {
				return true
			}
		}
	}
	return false
}

// Lab containers share the runner's wall clock. Apply the watchdog's 30s
// stale bound and the remaining policy lifetime at the time of the beat.
func servingGeneration(raw []byte, generation uint64, now time.Time) bool {
	version, lines, ok := strings.Cut(string(raw), "\n")
	if !ok || version != "v1" {
		return false
	}
	fields := make(map[string]string)
	for line := range strings.SplitSeq(strings.TrimSuffix(lines, "\n"), "\n") {
		k, v, ok := strings.Cut(line, " ")
		if !ok || v == "" || fields[k] != "" {
			return false
		}
		fields[k] = v
	}
	wall, err := strconv.ParseInt(fields["wall_unix_ns"], 10, 64)
	mono, me := strconv.ParseInt(fields["mono_ns"], 10, 64)
	expiry, ee := strconv.ParseInt(fields["policy_expires_mono_ns"], 10, 64)
	age := now.Sub(time.Unix(0, wall))
	return err == nil && me == nil && ee == nil && mono > 0 && age >= 0 && age <= 30*time.Second &&
		time.Duration(expiry-mono) > age && expiry > mono && fields["baseline_ok"] == "1" &&
		fields["serving"] == "1" && fields["generation"] == strconv.FormatUint(generation, 10)
}

type flowOutcome int

const (
	admissionLost flowOutcome = iota
	flowFailed
	flowPassed
)

// Only a lost precondition can restart preparation. Never retry a sent request.
func pollAdmission(ctx context.Context, interval time.Duration, read func(context.Context) (admission, bool), attempt func(admission) flowOutcome) flowOutcome {
	for ctx.Err() == nil {
		if a, ok := read(ctx); ok && ctx.Err() == nil {
			if result := attempt(a); result != admissionLost {
				return result
			}
		}
		select {
		case <-ctx.Done():
			return admissionLost
		case <-time.After(interval):
		}
	}
	return admissionLost
}

func readyForControlStop(first, last admission, tcpLive, udpLive bool) bool {
	return first.samePolicy(last) && last.upload > first.upload && last.download > first.download && tcpLive && udpLive
}

func cutoffObserved(present bool, policy string, accepts int) bool {
	return present && policy == "drop" && accepts == 0
}
