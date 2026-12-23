package agent

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/node/internal/healthattest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

// Keep the one-shot result separate from subsequent ordinary overlay polls.
// Neither a fresh overlay result nor a successful cleanup retry can turn a
// failed issuance into a successful one.
type candidateProbe struct {
	challenge healthattest.Challenge
	deadline  time.Duration
	traversal *healthattest.Traversal
	failure   string
}

type probeSample struct {
	up, down enforce.CounterValue
	members  map[string]enforce.CounterValue
}

type probeReader interface {
	readProbe(context.Context, enforce.Model) (probeSample, string)
}

// readProbe observes only the baseline exception. Verify the actual grant,
// accepts, reverse path and SNAT in the same bytes as the counters. This
// reader never samples the meter, advances a high-water mark or resets nft.
func (p SystemPlane) readProbe(ctx context.Context, m enforce.Model) (probeSample, string) {
	raw, err := p.executor().Output(ctx, "nft", "-j", "list", "ruleset")
	if err != nil {
		return probeSample{}, "probe_unreadable"
	}
	st, err := enforce.ParseState(raw)
	if err != nil {
		return probeSample{}, "probe_unreadable"
	}
	for name := range st.Sets {
		if strings.HasPrefix(name, "quarantine_") {
			return probeSample{}, "probe_quarantined"
		}
	}
	if m.Probe == nil || st.ProbeRemain == 0 || enforce.VerifyBaseline(raw, m) != nil || !probeTimersLive(raw) {
		return probeSample{}, "probe_unreadable"
	}
	links, err := p.executor().Output(ctx, "ip", "-j", "link", "show")
	if err != nil {
		return probeSample{}, "probe_unreadable"
	}
	if !probeLinksUp(links, m.Datapath) {
		return probeSample{}, "probe_link_down"
	}
	return probeSample{up: st.Counters["probe_up"], down: st.Counters["probe_down"], members: usageOnly(st.Counters)}, ""
}

// VerifyBaseline accepts a listing with only an original timeout. In a
// live measurement an explicit zero expiry must never fall back to it.
func probeTimersLive(raw []byte) bool {
	var doc struct {
		Items []struct {
			Set struct {
				Table    string          `json:"table"`
				Name     string          `json:"name"`
				Elements json.RawMessage `json:"elem"`
			} `json:"set"`
		} `json:"nftables"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return false
	}
	for _, item := range doc.Items {
		set := item.Set
		if set.Table != "fvpn" || (set.Name != "probe_v4" && set.Name != "probe_dst_v4") || len(set.Elements) == 0 {
			continue
		}
		var elements []struct {
			Element struct {
				Expires *uint32 `json:"expires"`
			} `json:"elem"`
		}
		if json.Unmarshal(set.Elements, &elements) != nil {
			return false
		}
		for _, el := range elements {
			if remaining := el.Element.Expires; remaining != nil && *remaining == 0 {
				return false
			}
		}
	}
	return true
}

func probeLinksUp(raw []byte, dp enforce.Datapath) bool {
	var links []struct {
		Name  string   `json:"ifname"`
		Flags []string `json:"flags"`
		State string   `json:"operstate"`
	}
	if json.Unmarshal(raw, &links) != nil {
		return false
	}
	var ingress, uplink bool
	for _, link := range links {
		if !slices.Contains(link.Flags, "UP") || link.State == "DOWN" || link.State == "LOWERLAYERDOWN" {
			continue
		}
		ingress = ingress || link.Name == dp.MemberIngress
		uplink = uplink || link.Name == dp.Uplink
	}
	return ingress && uplink
}

func probeContextDone(ctx context.Context) bool {
	// The cancellation callback can run after the deadline on a busy node.
	deadline, bounded := ctx.Deadline()
	return ctx.Err() != nil || (bounded && !time.Now().Before(deadline))
}

func (e *Engine) probeAuthority(ctx context.Context, result *candidateProbe) string {
	now := e.trustedNow()
	if probeContextDone(ctx) || e.clock.Mono() >= result.deadline || !now.Before(result.challenge.ExpiresAt) {
		return "probe_timeout"
	}
	if e.quarantinePending || e.memberPathPending {
		return "probe_quarantined"
	}
	live, ok := e.matchingChallenge()
	if !e.anchorOK || !now.After(result.challenge.IssuedAt) || !ok || !live.Same(result.challenge) || !e.updateLockHeld() {
		return "probe_authority_lost"
	}
	return ""
}

func (e *Engine) sampleProbe(ctx context.Context, result *candidateProbe, model enforce.Model) (sample probeSample, reason string, started bool) {
	if reason := e.probeAuthority(ctx, result); reason != "" {
		return probeSample{}, reason, false
	}
	reader, ok := e.plane.(probeReader)
	if !ok {
		return probeSample{}, "probe_unreadable", false
	}
	// Reading the challenge and checking the lock can exhaust the budget.
	if probeContextDone(ctx) {
		return probeSample{}, "probe_timeout", false
	}
	sample, reason = reader.readProbe(ctx, model)
	if lost := e.probeAuthority(ctx, result); lost != "" {
		return probeSample{}, lost, true
	}
	return sample, reason, true
}

// Start both deltas after the verified installation. Counters from earlier
// challenges survive a baseline replacement. Poll only inside the existing
// probe budget and the original, possibly restart-capped issuance deadline.
func (e *Engine) measureProbe(ctx context.Context, result *candidateProbe, model enforce.Model, run func(context.Context)) {
	readCtx, cancel := context.WithTimeout(ctx, min(probeTimeout, result.deadline-e.clock.Mono()))
	defer cancel()
	before, reason, _ := e.sampleProbe(readCtx, result, model)
	run(readCtx) // Observe the actual NetBird version even when read-back failed.
	if reason != "" {
		result.failure = reason
		return
	}
	if lost := e.probeAuthority(readCtx, result); lost != "" {
		result.failure = lost
		return
	}
	if !e.lastProbe.Ran || e.lastProbe.Check != api.HealthCheckStatusPassed {
		result.failure = "probe_overlay_failed"
		return
	}
	if model.Probe == nil || len(model.Probe.Destinations) == 0 {
		// A resolver-only grant has no endpoint traffic to measure.
		result.failure = "probe_no_traffic"
		return
	}
	last := before
poll:
	for {
		after, reason, started := e.sampleProbe(readCtx, result, model)
		if !started && reason == "probe_timeout" && result.failure != "" {
			// The timer woke late after a completed comparison. Treat this
			// like readCtx.Done() between reads, never like an overrun.
			break
		}
		if reason != "" {
			result.failure = reason
			return
		}
		if !maps.Equal(before.members, after.members) {
			result.failure = "probe_member_changed"
			return
		}
		if after.up.Bytes < last.up.Bytes || after.down.Bytes < last.down.Bytes || after.up.Packets < last.up.Packets || after.down.Packets < last.down.Packets {
			result.failure = "probe_counter_reset"
			return
		}
		last = after
		up, down := after.up.Bytes-before.up.Bytes, after.down.Bytes-before.down.Bytes
		if up > 0 && down > 0 {
			result.failure = ""
			result.traversal = &healthattest.Traversal{UploadBytes: decstr.U64(up), DownloadBytes: decstr.U64(down), MemberCountersUnchanged: true}
			return
		}
		result.failure = "probe_no_traffic"
		if up > 0 || down > 0 {
			result.failure = "probe_one_way"
		}
		const interval = 50 * time.Millisecond
		if deadline, ok := readCtx.Deadline(); ok && time.Until(deadline) <= interval {
			break
		}
		select {
		case <-readCtx.Done():
			break poll
		case <-time.After(interval):
		}
	}
	// Only the read budget may expire between samples. The caller,
	// issuance and challenge must still authorize the last observation.
	if lost := e.probeAuthority(ctx, result); lost != "" {
		result.failure = lost
	}
}

// A matching overlay/version poll is necessary even when a previous poll
// gathered the one-shot traversal evidence. It can never replace that evidence.
func (e *Engine) attestTraversal(ctx context.Context, ch healthattest.Challenge, at *healthattest.Attestation) {
	check := &at.Checks.TunnelProbe
	result := e.candidateProbe
	switch {
	case result == nil || !result.challenge.Same(ch):
		check.Reason = "probe_authority_lost"
	case result.failure != "":
		check.Reason = result.failure
	case result.traversal == nil:
		check.Reason = "probe_unreadable"
	case check.Status != api.HealthCheckStatusPassed:
		return
	default:
		if lost := e.probeAuthority(ctx, result); lost != "" {
			check.Reason = lost
		} else {
			at.Traversal = result.traversal
			check.Reason = healthattest.ProbeBidirectional
			return
		}
	}
	check.Status = api.HealthCheckStatusFailed
}
