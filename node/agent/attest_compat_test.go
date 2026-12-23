package agent

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/healthattest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// Freeze the 630db62e wire shape, strict decoder and reason vocabulary here.
// The test uses healthy, bound challenges in both upgrade directions.
type previousAttestation struct {
	TxnID          string                `json:"txn_id"`
	Nonce          string                `json:"nonce"`
	ReleaseID      string                `json:"release_id"`
	NodeID         string                `json:"node_id"`
	AgentVersion   string                `json:"agent_version"`
	NetbirdVersion string                `json:"netbird_version"`
	BootID         string                `json:"boot_id"`
	IncarnationID  string                `json:"incarnation_id"`
	GeneratedAt    time.Time             `json:"generated_at"`
	Published      api.PublicationIntent `json:"published"`
	Checks         healthattest.Checks   `json:"checks"`
}

func previousValidator(buf []byte, ch healthattest.Challenge) string {
	var at previousAttestation
	dec := json.NewDecoder(bytes.NewReader(buf))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&at); err != nil {
		return "unreadable"
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return "malformed"
	}
	if at.TxnID != ch.TxnID || at.Nonce != ch.Nonce || at.NodeID != ch.NodeID ||
		at.IncarnationID != ch.IncarnationID || at.ReleaseID != ch.ReleaseID || at.BootID != ch.BootID ||
		!at.GeneratedAt.After(ch.IssuedAt) || !at.GeneratedAt.Before(ch.ExpiresAt) ||
		at.AgentVersion != ch.Components.NodeAgent || at.NetbirdVersion != ch.Components.Netbird {
		return "unbound"
	}
	for _, check := range []healthattest.Check{at.Checks.InternetOnly, at.Checks.DNSPolicy, at.Checks.TunnelProbe} {
		if check.Status != api.HealthCheckStatusPassed {
			return "failed"
		}
		if len(check.Reason) > 160 {
			return "bad_reason"
		}
		switch check.Reason {
		case "", "baseline held", "baseline missing", "policy loaded",
			"policy in force", "policy not in force", "not run", "probe not run",
			"overlay up", "probe failed", "overlay_up", "overlay_down", "overlay_partial", "probe_clear_failed",
			"probe reached the lab endpoint", "probe skipped", "probe refused":
		default:
			return "bad_reason"
		}
	}
	return ""
}

func TestAT25_MixedVersionAttestations(t *testing.T) {
	for _, tc := range []struct {
		detail string
		issued bool
	}{
		{"overlay_up", false}, {"overlay_partial", false}, {"overlay_up", true},
	} {
		name := tc.detail
		if tc.issued {
			name = "issued"
		}
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			alignControlClock(r)
			r.eng.prober = &verProbe{version: "0.76.2", detail: tc.detail}
			r.srv.SetPublication(api.PublicationIntentUnpublished)
			enrollBoot(t, r)
			stepOK(t, r)
			holdUpdateLock(t, r)
			r.eng.plane = &scriptedProbePlane{memPlane: r.plane}
			var probe *healthattest.ChallengeProbe
			var wantOld string
			var wantNew healthattest.Reason
			if tc.issued {
				probe = labProbe()
				wantOld = "unreadable"
				wantNew = healthattest.ReasonTraversalMissing
			}
			ch := probeChallenge(t, r, probe, 0)
			r.eng.answerHealthOnBoot(t.Context())
			at := requireAttest(t, r, ch)
			body := readFile(t, attestPath(r))
			if tc.issued {
				if at.Traversal == nil {
					t.Fatal("missing traversal on current answer")
				}
			} else if bytes.Contains(body, []byte(`"traversal"`)) || at.Checks.TunnelProbe.Reason != tc.detail {
				t.Errorf("changed no-probe wire format, reason %q", at.Checks.TunnelProbe.Reason)
			}
			if got := previousValidator(body, ch); got != wantOld {
				t.Errorf("previous updater, current agent: %q, want %q", got, wantOld)
			}

			old := previousAttestation{
				TxnID: ch.TxnID, Nonce: ch.Nonce, ReleaseID: ch.ReleaseID, NodeID: ch.NodeID,
				IncarnationID: ch.IncarnationID, BootID: ch.BootID, GeneratedAt: r.clock.Wall(),
				AgentVersion: ch.Components.NodeAgent, NetbirdVersion: ch.Components.Netbird,
				Published: at.Published, Checks: at.Checks,
			}
			old.Checks.TunnelProbe = healthattest.Check{Status: api.HealthCheckStatusPassed, Reason: tc.detail}
			legacy, err := json.Marshal(old)
			if err != nil {
				t.Fatal(err)
			}
			if got := previousValidator(legacy, ch); got != "" {
				t.Fatalf("legacy fixture: %q", got)
			}
			if err := os.WriteFile(attestPath(r), legacy, 0600); err != nil {
				t.Fatal(err)
			}
			decoded, _, err := healthattest.ReadAttestation(r.eng.cfg.JournalDir)
			if err != nil {
				t.Fatal(err)
			}
			if got := healthattest.Validate(ch, decoded, r.clock.Wall(), ch.Components); got != wantNew {
				t.Errorf("current updater, previous agent: %q, want %q", got, wantNew)
			}
		})
	}
}
