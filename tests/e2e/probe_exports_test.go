//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestAT25_ProbeStopPublishesWholeTransaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "probe-issued-stop")
	if err := os.WriteFile(path, []byte("previous\n"), 0600); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	txn := uuid.NewString()
	if err := writeProbeStop(path, txn); err != nil {
		t.Fatal(err)
	}
	current, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(previous, current) {
		t.Fatal("stop file was truncated in place before the transaction ID was available")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != txn+"\n" || current.Mode().Perm() != 0600 {
		t.Fatalf("stop file missing transaction or wrong permissions: %v", err)
	}
}

func TestConfiguredProbeIssuedComparesTheChallengeProbeOnly(t *testing.T) {
	configured := map[string]any{"peer_id": "peer-1", "source_v4": "100.64.0.8/32", "destinations": []any{map[string]any{"addr_v4": "192.0.3.10/32", "proto": "udp", "port": 4443}}}
	raw := []byte(`{"txn_id":"t","nonce":"n","probe":{"destinations":[{"port":4443,"proto":"udp","addr_v4":"192.0.3.10/32"}],"peer_id":"peer-1","source_v4":"100.64.0.8/32"}}`)
	if !configuredProbeIssued(raw, configured) {
		t.Fatal("matching challenge probe rejected")
	}
	if configuredProbeIssued([]byte(`{"txn_id":"t","probe":{"peer_id":"other","source_v4":"100.64.0.8/32","destinations":[{"addr_v4":"192.0.3.10/32","proto":"udp","port":4443}]}}`), configured) {
		t.Fatal("different peer accepted")
	}
	if configuredProbeIssued([]byte(`{"txn_id":"t","probe_omitted":{"peer_id":"peer-1","reason":"malformed"}}`), configured) {
		t.Fatal("omitted probe accepted")
	}
}
