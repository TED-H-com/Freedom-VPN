package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestChallengeCarriesProbeIgnoresKeyOrder(t *testing.T) {
	configured := map[string]any{"peer_id": "peer-1", "source_v4": "100.64.0.8/32", "destinations": []any{map[string]any{"addr_v4": "192.0.3.10/32", "proto": "udp", "port": 4443}}}
	raw := []byte(`{"nonce":"n","probe":{"source_v4":"100.64.0.8/32","peer_id":"peer-1","destinations":[{"proto":"udp","port":4443,"addr_v4":"192.0.3.10/32"}]}}`)
	if !challengeCarriesProbe(raw, configured) {
		t.Fatal("matching probe rejected")
	}
	if challengeCarriesProbe([]byte(`{"probe":null}`), configured) {
		t.Fatal("null probe accepted")
	}
}

func TestAT25_WatchOnlyTheFreshCandidateIssuance(t *testing.T) {
	now := time.Now().UTC()
	txn := uuid.New()
	target := probeWatchTarget{Release: uuid.New(), Node: uuid.New(), Incarnation: uuid.New(), boot: uuid.New(), Since: now.Add(-time.Second), Probe: map[string]any{"peer_id": "probe-test", "source_v4": "100.64.0.42/32", "destinations": []any{map[string]any{"addr_v4": "192.0.2.41/32", "proto": "udp", "port": 4443}}}}
	for _, tc := range []struct {
		name, want string
		edit       func(map[string]any)
	}{
		{"present", "present", nil},
		{"absent", "absent", func(ch map[string]any) { delete(ch, "probe") }},
		{"omission", "absent", func(ch map[string]any) {
			delete(ch, "probe")
			ch["probe_omitted"] = map[string]any{"peer_id": "probe-test", "reason": "malformed"}
		}},
		{"wrong probe", "unavailable", func(ch map[string]any) { ch["probe"] = map[string]any{"peer_id": "other"} }},
		{"different transaction", "unavailable", func(ch map[string]any) { ch["txn_id"] = uuid.New() }},
		{"different release", "unavailable", func(ch map[string]any) { ch["release_id"] = uuid.New() }},
		{"different node", "unavailable", func(ch map[string]any) { ch["node_id"] = uuid.New() }},
		{"different incarnation", "unavailable", func(ch map[string]any) { ch["incarnation_id"] = uuid.New() }},
		{"different boot", "unavailable", func(ch map[string]any) { ch["boot_id"] = uuid.New() }},
		{"invalid nonce", "unavailable", func(ch map[string]any) { delete(ch, "nonce") }},
		{"consumed", "unavailable", func(ch map[string]any) { ch["consumed"] = true }},
		{"before watch", "unavailable", func(ch map[string]any) { ch["issued_at"] = now.Add(-2 * time.Second) }},
		{"future", "unavailable", func(ch map[string]any) { ch["issued_at"] = now.Add(time.Second) }},
		{"expired", "unavailable", func(ch map[string]any) { ch["expires_at"] = now }},
		{"null", "unavailable", func(ch map[string]any) { ch["probe"] = nil }},
		{"unreadable", "unavailable", func(ch map[string]any) { clear(ch) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			watch := challengeWatch{}
			watch.observe(target, nil, now)
			watch.observe(target, []byte("{"), now)
			if watch.outcome(txn.String()) != "unavailable" {
				t.Fatal("missing read treated as evidence")
			}
			ch := map[string]any{"txn_id": txn, "release_id": target.Release, "node_id": target.Node, "incarnation_id": target.Incarnation, "boot_id": target.boot,
				"nonce": strings.Repeat("a", 64), "issued_at": now.Add(-time.Millisecond), "expires_at": now.Add(40 * time.Second), "probe": target.Probe,
				"components": map[string]string{"node_agent": "test", "netbird": "test"}}
			if tc.edit != nil {
				tc.edit(ch)
			}
			raw, err := json.Marshal(ch)
			if err != nil {
				t.Fatal(err)
			}
			watch.observe(target, raw, now)
			watch.observe(target, raw, now)
			if got := watch.outcome(txn.String()); got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
			if tc.name == "present" {
				ch["nonce"] = strings.Repeat("b", 64)
				raw, _ = json.Marshal(ch)
				watch.observe(target, raw, now)
				if watch.outcome(txn.String()) != "unavailable" {
					t.Fatal("replaced challenge still counted")
				}
			}
		})
	}
}
