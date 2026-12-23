package e2e

import "encoding/json"

// A verified grant at stop contradicts success even without a complete
// measurement window. Other contradictions require complete observations.
// Required measurements are pointers so a missing field never becomes zero.
func assessProbe(peer, window, receipt []byte, id, snat string) (key, reason string) {
	var p struct {
		Writes  int     `json:"successful_writes"`
		Replies *uint64 `json:"authenticated_udp_replies"`
	}
	var w struct {
		Complete    bool     `json:"complete"`
		GrantAtStop bool     `json:"grant_at_stop"`
		Grant       int      `json:"grant_samples"`
		Timeout     *float64 `json:"max_timeout_seconds"`
		Up          *uint64  `json:"probe_up_bytes"`
		Down        *uint64  `json:"probe_down_bytes"`
		Before      *uint64  `json:"member_bytes_before"`
		After       *uint64  `json:"member_bytes_after"`
		Elements    *uint64  `json:"elements_after"`
	}
	var a struct {
		ID       string  `json:"probe_id"`
		Requests *uint64 `json:"requests"`
		Source   *string `json:"source_address"`
	}
	windowErr := json.Unmarshal(window, &w)
	switch {
	case windowErr == nil && w.GrantAtStop:
		return "probe_contradiction", "Verified probe grant still present at stop"
	case json.Unmarshal(peer, &p) != nil || p.Writes <= 0 || p.Replies == nil:
		return "blocker", "No usable probe client write and reply measurements"
	case windowErr != nil || !w.Complete || w.Grant <= 0 || w.Timeout == nil ||
		w.Up == nil || w.Down == nil || w.Before == nil || w.After == nil || w.Elements == nil:
		return "blocker", "Incomplete nft observation before, during or after the probe grant"
	case json.Unmarshal(receipt, &a) != nil || a.ID != id || a.Requests == nil || a.Source == nil || snat == "":
		return "blocker", "Missing or mismatched origin receipt or expected SNAT address"
	case *w.Up == 0 || *w.Down == 0:
		return "probe_contradiction", "Zero probe byte delta in at least one direction during the observed grant"
	case *p.Replies == 0 || *a.Requests == 0:
		return "probe_contradiction", "Zero authenticated replies or origin requests"
	case *a.Source != snat:
		return "probe_contradiction", "Origin observed the wrong egress address"
	case *w.Before != *w.After:
		return "probe_contradiction", "Member bytes changed during the probe"
	case *w.Timeout <= 0 || *w.Timeout > 45 || *w.Elements != 0:
		return "probe_contradiction", "Probe lifetime or removal check failed"
	}
	return "", ""
}
