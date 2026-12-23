package e2e

import (
	"strings"
	"testing"
)

func TestAT25_LiveGrantAtStopContradictsSuccess(t *testing.T) {
	for _, tc := range []struct{ window, want string }{
		{`{"complete":false,"grant_at_stop":true,"grant_samples":1,"elements_after":2}`, "probe_contradiction"},
		{`{"complete":false,"grant_at_stop":false,"grant_samples":1,"elements_after":2}`, "blocker"},
		{`{"complete":false,"grant_samples":1,"elements_after":2}`, "blocker"},
		{`{"complete":false,"grant_at_stop":true`, "blocker"},
	} {
		for _, peer := range []string{"", `{"successful_writes":1,"authenticated_udp_replies":1}`} {
			got, why := assessProbe([]byte(peer), []byte(tc.window), nil, "", "")
			if got != tc.want || why == "" {
				t.Errorf("window %s peer %q: %q %q, want %q", tc.window, peer, got, why, tc.want)
			}
		}
	}
}

func TestAT25_ProbeEvidenceDistinguishesZeroFromUnavailable(t *testing.T) {
	const peer = `{"successful_writes":2623,"authenticated_udp_replies":26}`
	const window = `{"complete":true,"grant_samples":3,"max_timeout_seconds":40,"probe_up_bytes":2002,"probe_down_bytes":2002,"member_bytes_before":43240,"member_bytes_after":43240,"elements_after":0}`
	const origin = `{"probe_id":"test","requests":26,"source_address":"192.0.2.2"}`
	for _, tc := range []struct{ name, traffic, nft, receipt, want string }{
		{"valid", peer, window, origin, ""},
		{"observed zero", strings.Replace(peer, ":26}", ":0}", 1), strings.ReplaceAll(window, "2002", "0"), `{"probe_id":"test","requests":0,"source_address":""}`, "probe_contradiction"},
		{"one way", peer, strings.Replace(window, "2002", "0", 1), origin, "probe_contradiction"},
		{"no reply", strings.Replace(peer, ":26}", ":0}", 1), window, origin, "probe_contradiction"},
		{"wrong egress", peer, window, strings.Replace(origin, "192.0.2.2", "192.0.2.3", 1), "probe_contradiction"},
		{"member bytes", peer, strings.Replace(window, "43240", "0", 1), origin, "probe_contradiction"},
		{"not cleared", peer, strings.Replace(window, ":0}", ":1}", 1), origin, "probe_contradiction"},
		{"failed sender", "{}", window, origin, "blocker"},
		{"missed grant", peer, strings.Replace(window, ":3,", ":0,", 1), origin, "blocker"},
		{"missing counter", peer, strings.Replace(window, "2002", "null", 1), origin, "blocker"},
		{"incomplete", peer, strings.Replace(window, "true", "false", 1), origin, "blocker"},
		{"bad receipt", peer, window, "{", "blocker"},
		{"wrong receipt", peer, window, strings.Replace(origin, "test", "old", 1), "blocker"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, why := assessProbe([]byte(tc.traffic), []byte(tc.nft), []byte(tc.receipt), "test", "192.0.2.2"); got != tc.want || (got == "") != (why == "") {
				t.Fatalf("got %q %q, want %q", got, why, tc.want)
			}
		})
	}
}
