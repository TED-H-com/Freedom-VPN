package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
)

// A refused enrollment says why on stderr, keeps the token file for another
// try and never prints the enrollment code. The server answers as control
// does for a code it does not know.
func TestENR02_EnrollCommandSaysWhyEnrollmentFailed(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent/enroll" {
			http.NotFound(w, r)
			return
		}
		apierr.Write(w, r, apierr.New(apierr.EnrollmentTokenInvalid, "Invalid enrollment token."))
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	for name, body := range map[string][]byte{"ca.pem": ca, "trust.json": nodeTrustJSON(t), "boot_id": []byte(uuid.Must(uuid.NewV7()).String() + "\n")} {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := `{
		"state_dir": "` + filepath.Join(dir, "state") + `",
		"identity_dir": "` + filepath.Join(dir, "identity") + `",
		"journal_dir": "` + filepath.Join(dir, "journal") + `",
		"lock_path": "` + filepath.Join(dir, "update.lock") + `",
		"updater_journal": "` + filepath.Join(dir, "journal", "journal.db") + `",
		"boot_id_file": "` + filepath.Join(dir, "boot_id") + `",
		"control_url": "` + srv.URL + `",
		"server_ca_file": "` + filepath.Join(dir, "ca.pem") + `",
		"trust_bundle": "` + filepath.Join(dir, "trust.json") + `",
		"datapath": {"member_ingress": "fv-fh", "uplink": "fv-ih", "snat": "192.0.2.37"},
		"agent_release": "0.0.0-test",
		"host_reserve_bps": 1000000,
		"netbird_backend": "kernel"
	}`
	config := filepath.Join(dir, "agent.json")
	if err := os.WriteFile(config, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	const code = "fvpn-enroll-dGVzdC1vbmx5LW5vdC1rbm93bi10by10aGUtZmFrZS1jb250cm9s"
	tokenFile := filepath.Join(dir, "enrollment.token")
	if err := os.WriteFile(tokenFile, []byte(code+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	if got := enroll([]string{"-config", config, "-token-file", tokenFile}, &stderr); got != 1 {
		t.Fatalf("exit %d, want 1; stderr:\n%s", got, stderr.String())
	}
	want := "fvpn-agent: enrollment failed: control does not know this enrollment code; check that the token file holds the whole code exactly as the admin portal showed it\n"
	if stderr.String() != want {
		t.Fatalf("stderr %q, want %q", stderr.String(), want)
	}
	if strings.Contains(stderr.String(), code) {
		t.Fatal("stderr repeats the enrollment code")
	}
	if _, err := os.Stat(tokenFile); err != nil {
		t.Fatalf("a failed enrollment removed the token file: %v", err)
	}
}

// nodeTrustJSON is a node trust bundle whose keys sign nothing in this test.
func nodeTrustJSON(t *testing.T) []byte {
	t.Helper()
	key := func(id string, purpose envelope.Purpose) envelope.TrustedKey {
		pub, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return envelope.TrustedKey{KeyID: id, PublicKey: pub, Purposes: []envelope.Purpose{purpose},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	}
	ts, err := envelope.NewNodeTrustStore(key("test-desired", envelope.PurposeDesiredState),
		key("test-lease", envelope.PurposeLease), key("test-recovery", envelope.PurposeRecovery))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(ts)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
