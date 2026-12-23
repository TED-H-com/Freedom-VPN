package main

// probe-issued prints only present, absent or unavailable. Keep challenge
// contents in the node. Select the transaction from the terminal journal row.
import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/google/uuid"
)

type probeWatchTarget struct {
	Release     uuid.UUID      `json:"release_id"`
	Node        uuid.UUID      `json:"node_id"`
	Incarnation uuid.UUID      `json:"incarnation_id"`
	Since       time.Time      `json:"since"`
	Probe       map[string]any `json:"probe"`
	boot        uuid.UUID
}

type observedChallenge struct {
	nonce  string
	result string
}

type challengeWatch map[uuid.UUID]observedChallenge

func (w challengeWatch) observe(target probeWatchTarget, raw []byte, now time.Time) {
	var ch struct {
		Txn         uuid.UUID         `json:"txn_id"`
		Release     uuid.UUID         `json:"release_id"`
		Node        uuid.UUID         `json:"node_id"`
		Incarnation uuid.UUID         `json:"incarnation_id"`
		Boot        uuid.UUID         `json:"boot_id"`
		Nonce       string            `json:"nonce"`
		Issued      time.Time         `json:"issued_at"`
		Expires     time.Time         `json:"expires_at"`
		Consumed    bool              `json:"consumed"`
		Components  map[string]string `json:"components"`
		Probe       json.RawMessage   `json:"probe"`
		Omitted     *struct {
			Peer   string `json:"peer_id"`
			Reason string `json:"reason"`
		} `json:"probe_omitted"`
	}
	if len(raw) == 0 || len(raw) > 8192 {
		return
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&ch) != nil || dec.Decode(new(any)) != io.EOF || ch.Consumed || ch.Txn == uuid.Nil ||
		ch.Release != target.Release || ch.Node != target.Node || ch.Incarnation != target.Incarnation || ch.Boot != target.boot ||
		ch.Issued.Before(target.Since) || now.Before(ch.Issued) || !now.Before(ch.Expires) || ch.Expires.Sub(ch.Issued) > updater.HealthChallengeTTL ||
		ch.Components["node_agent"] == "" || ch.Components["netbird"] == "" || len(ch.Nonce) != 64 || ch.Nonce != strings.ToLower(ch.Nonce) {
		return
	}
	if _, err := hex.DecodeString(ch.Nonce); err != nil {
		return
	}
	result := "unavailable"
	switch {
	case ch.Omitted == nil && challengeCarriesProbe(raw, target.Probe):
		result = "present"
	case len(ch.Probe) == 0 && (ch.Omitted == nil || (ch.Omitted.Peer == target.Probe["peer_id"] && ch.Omitted.Reason != "")):
		result = "absent"
	}
	observed := observedChallenge{nonce: ch.Nonce, result: result}
	// Multiple issuances under the same transaction are ambiguous.
	if previous, ok := w[ch.Txn]; ok && previous != observed {
		observed = observedChallenge{result: "unavailable"}
	}
	w[ch.Txn] = observed
}

func (w challengeWatch) outcome(txn string) string {
	id, err := uuid.Parse(strings.TrimSpace(txn))
	if got, ok := w[id]; err == nil && ok {
		return got.result
	}
	return "unavailable"
}

func probeIssued() error {
	var target probeWatchTarget
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 8192))
	if err != nil || json.Unmarshal(raw, &target) != nil || target.Probe == nil || target.Release == uuid.Nil || target.Node == uuid.Nil || target.Incarnation == uuid.Nil || target.Since.IsZero() {
		return fmt.Errorf("probe config")
	}
	boot, err := os.ReadFile("/etc/vpn-node/boot-id")
	if err != nil {
		return fmt.Errorf("boot id unavailable")
	}
	target.boot, err = uuid.Parse(strings.TrimSpace(string(boot)))
	if err != nil || target.boot == uuid.Nil {
		return fmt.Errorf("invalid boot id")
	}
	watch := challengeWatch{}
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		if txn, err := os.ReadFile("/var/lib/vpn-node/e2e/probe-issued-stop"); err == nil {
			fmt.Println(watch.outcome(string(txn)))
			return nil
		}
		if body, err := os.ReadFile("/var/lib/vpn-node/update-journal/health-challenge.json"); err == nil {
			watch.observe(target, body, time.Now())
		}
		time.Sleep(100 * time.Millisecond)
	}
	fmt.Println("unavailable")
	return nil
}

func challengeCarriesProbe(raw []byte, configured map[string]any) bool {
	if len(raw) == 0 || len(raw) > 8192 {
		return false
	}
	var doc struct {
		Probe json.RawMessage `json:"probe"`
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.Probe) == 0 || string(doc.Probe) == "null" {
		return false
	}
	want, err := json.Marshal(configured)
	if err != nil {
		return false
	}
	var left, right any
	if json.Unmarshal(doc.Probe, &left) != nil || json.Unmarshal(want, &right) != nil {
		return false
	}
	a, e1 := json.Marshal(left)
	b, e2 := json.Marshal(right)
	return e1 == nil && e2 == nil && bytes.Equal(a, b)
}
