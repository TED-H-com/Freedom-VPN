package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/google/uuid"
)

type admission struct {
	heartbeat        string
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
	// A same-generation reapply installs all the accepts behind an
	// earlier-priority drop chain until its deadline check succeeds.
	if _, guarded := rs.Chains["fv_deadline_guard"]; guarded {
		return admission{}, false
	}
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

func (outcome flowOutcome) status() Status {
	switch outcome {
	case flowPassed:
		return StatusPass
	case admissionLost:
		return StatusBlocked
	default:
		return StatusFail
	}
}

func postRevocationFlows(sibling, replacement flowOutcome) Status {
	if sibling == flowPassed && replacement == flowPassed {
		return StatusPass
	}
	return StatusFail
}

type preparedFlow struct {
	// A nil send means preparation failed. Recheck policy before deciding
	// whether that failure was under stable admission.
	send   func(admission) bool
	finish func(sent bool)
}

// Read the required evidence as part of the request. Diagnostic captures
// may take the rest of the readiness budget after this returns.
type fetchEvidence struct {
	bytes  func(context.Context) (uint64, bool)
	origin func(context.Context, string, string) (string, error)
	snat   func(context.Context) string
}

func (f fetchEvidence) confirm(ctx context.Context, id string, before uint64, note func(string, string)) bool {
	after, ok := f.bytes(ctx)
	origin, err := f.origin(ctx, "GET", id)
	snat := f.snat(ctx)
	note("origin_arrival", origin)
	note("admission_bytes_before", strconv.FormatUint(before, 10))
	note("admission_bytes_after", strconv.FormatUint(after, 10))
	var arrival struct {
		ID       string `json:"probe_id"`
		Requests int    `json:"requests"`
		Source   string `json:"source_address"`
	}
	return ok && after > before && err == nil && json.Unmarshal([]byte(origin), &arrival) == nil &&
		arrival.ID == id && arrival.Requests > 0 && snat != "" && arrival.Source == snat
}

// Only a lost precondition can restart preparation. Never retry a sent request.
func pollAdmission(ctx context.Context, interval time.Duration, read func(context.Context) (admission, bool), selectExit func() bool, prepare func(admission) preparedFlow) (flowOutcome, string) {
	// A closed policy can still supply a heartbeat. Keep the last one
	// even if the deadline interrupts a subsequent read.
	var heartbeat string
	sample := func() (admission, bool) {
		a, ok := read(ctx)
		if a.heartbeat != "" {
			heartbeat = a.heartbeat
		}
		return a, ok
	}
	for ctx.Err() == nil {
		if a, ok := sample(); ok && ctx.Err() == nil {
			var flow preparedFlow
			// Paused clients already have their exit. Never try to select it.
			if selectExit == nil || selectExit() {
				selectExit = nil
				flow = prepare(a)
			}
			current, ok := sample()
			if ok && a.samePolicy(current) && ctx.Err() == nil {
				if flow.finish != nil {
					defer flow.finish(true)
				}
				if flow.send != nil && flow.send(current) {
					return flowPassed, heartbeat
				}
				return flowFailed, heartbeat
			}
			if flow.finish != nil {
				flow.finish(false)
			}
		}
		select {
		case <-ctx.Done():
			return admissionLost, heartbeat
		case <-time.After(interval):
		}
	}
	return admissionLost, heartbeat
}

func readyForControlStop(first, last admission, tcpLive, udpLive bool) bool {
	return first.samePolicy(last) && last.upload > first.upload && last.download > first.download && tcpLive && udpLive
}

func cutoffObserved(present bool, policy string, accepts int) bool {
	return present && policy == "drop" && accepts == 0
}

// Register cleanup before the key write or detached exec can partially
// succeed. Only a successful startup transfers ownership to the caller.
func startEstablished(ctx context.Context, start func() error, stop func(context.Context) error) (err error) {
	defer func() {
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			err = errors.Join(err, stop(cleanup))
		}
	}()
	return start()
}
