package main

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/internal/controlclient"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

func TestENR02_EnrollDiagnosticsExcludeResponseValues(t *testing.T) {
	const marker = "TEST_RESPONSE_MARKER"
	const invalid = "control returned an invalid enrollment response"
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		want     string
		location string
		wire     string
	}{
		{name: "unknown code", status: 403, body: `{"error":{"code":"NOT_FOUND\nTEST_RESPONSE_MARKER"}}`, want: "control refused the enrollment (HTTP 403)"},
		{name: "bad expiration", status: 201, body: `{"certificate_not_after":"TEST_RESPONSE_MARKER"}`, want: invalid},
		{name: "redirect", status: 307, location: "/" + marker, want: invalid},
		{name: "malformed redirect", status: 302, location: "/%zz" + marker, want: invalid},
		{name: "unsolicited bytes", wire: "HTTP/1.1 201 Created\r\nContent-Length: 1\r\n\r\n{" + marker, want: invalid},
		{name: "malformed status", wire: "HTTP/1.1 " + marker + "\r\n\r\n", want: invalid},
		{name: "malformed trailer", wire: "HTTP/1.1 201 Created\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n" + marker + "\r\n\r\n", want: invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// net/http can log unsolicited bytes on an idle connection
			// directly to the process logger, outside the CLI writer.
			var journal bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&journal)
			defer func() {
				log.SetOutput(previous)
				if strings.Contains(journal.String(), marker) {
					t.Error("HTTP transport logged response data")
				}
			}()
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.wire != "" {
					conn, _, err := http.NewResponseController(w).Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					defer conn.Close()
					_, _ = io.WriteString(conn, tc.wire)
					return
				}
				if tc.location != "" {
					w.Header().Set("Location", tc.location)
				}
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
			var urlErr *url.Error
			if tc.location != "" && !errors.As(err, &urlErr) {
				t.Error("lost the redirect error classification")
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
