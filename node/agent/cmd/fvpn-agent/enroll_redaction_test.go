package main

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/internal/controlclient"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

func TestENR02_EnrollDiagnosticsExcludeResponseValues(t *testing.T) {
	const marker = "TEST_RESPONSE_MARKER"
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"unknown code", 403, `{"error":{"code":"NOT_FOUND\nTEST_RESPONSE_MARKER"}}`, "control refused the enrollment (HTTP 403)"},
		{"bad expiration", 201, `{"certificate_not_after":"TEST_RESPONSE_MARKER"}`, "control returned an invalid enrollment response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			roots := x509.NewCertPool()
			roots.AddCert(srv.Certificate())
			client, err := controlclient.New(controlclient.Config{BaseURL: srv.URL, RootCAs: roots})
			must(t, err)
			defer client.Close()
			_, _, err = client.Enroll(t.Context(), marker, uuid.New(), api.EnrollRequest{})
			if err == nil {
				t.Fatal("invalid enrollment succeeded")
			}
			if strings.ContainsAny(err.Error(), "\r\n") || strings.Contains(err.Error(), marker) {
				t.Error("client error repeated untrusted response data")
			}
			if agent.EnrollFailure(err) != tc.want {
				t.Error("enrollment reason did not match the safe diagnostic")
			}

			rig := newStartRig(t)
			rig.cfg["control_url"] = srv.URL
			ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
			rig.cfg["server_ca_file"] = rig.file("ca.pem", string(ca))
			cfg, err := json.Marshal(rig.cfg)
			must(t, err)
			var stderr bytes.Buffer
			args := []string{"-config", rig.file("agent.json", string(cfg)), "-token-file", rig.file("token", marker)}
			if code := enroll(args, &stderr); code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if stderr.String() != "fvpn-agent: enrollment failed: "+tc.want+"\n" {
				t.Error("stderr must contain only the safe enrollment failure line")
			}
		})
	}
}
