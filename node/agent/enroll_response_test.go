package agent

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/controlclient"
	"github.com/google/uuid"
)

func TestENR02_EnrollRejectsMalformedCertificateWithoutEcho(t *testing.T) {
	const marker = "TEST_MARK"
	key, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour),
		URIs: []*url.URL{{Scheme: "https", Opaque: "//example.invalid/%zz" + marker}},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x509.ParseCertificate(der); err == nil || !strings.Contains(err.Error(), marker) {
		t.Fatal("fixture did not trigger the URI parser diagnostic")
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	r := newRig(t)
	ctx := t.Context()
	row, err := r.eng.ensurePending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	node := uuid.New()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"node_id": node, "node_incarnation_id": row.IncarnationID,
			"certificate_pem": string(cert), "certificate_serial": "1",
		})
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	r.eng.client.Close()
	r.eng.client, err = controlclient.New(controlclient.Config{BaseURL: srv.URL, RootCAs: roots})
	if err != nil {
		t.Fatal(err)
	}

	check := func() {
		t.Helper()
		err := r.eng.Enroll(ctx, "test-only")
		if !errors.Is(err, controlclient.ErrInvalidEnrollResponse) || strings.Contains(err.Error(), marker) ||
			EnrollFailure(err) != "control returned an invalid enrollment response" || strings.Contains(r.log.String(), marker) {
			t.Error("expected only the fixed invalid response diagnostic")
		}
	}
	check()
	if fileExists(r.eng.cfg.certPath()) {
		t.Fatal("invalid certificate persisted")
	}

	// Recovery of a pending enrollment can also parse data saved from control.
	if err := os.WriteFile(r.eng.cfg.certPath(), cert, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.eng.loadCert(); !errors.Is(err, controlclient.ErrInvalidEnrollResponse) {
		t.Error("TLS reload exposed the certificate parser diagnostic")
	}
	if err := writeNodeFile(r.eng.cfg.nodePath(), nodeFile{NodeID: node.String(), NodeIncarnationID: row.IncarnationID.String()}); err != nil {
		t.Fatal(err)
	}
	check()
	if err := os.WriteFile(r.eng.cfg.nodePath(), []byte(`{"certificate_not_after":"TEST_MARK"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	check()
	for _, nf := range []nodeFile{
		{NodeID: marker + node.String()},
		{NodeID: node.String(), NodeIncarnationID: marker + node.String()},
	} {
		if err := writeNodeFile(r.eng.cfg.nodePath(), nf); err != nil {
			t.Fatal(err)
		}
		check()
	}
}
