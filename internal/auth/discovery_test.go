package auth

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// discoveryServer serves a discovery document over TLS. The issuer it names
// is the server's own URL followed by suffix, so a non-empty suffix names
// another issuer. status other than 200 answers with that status and a body.
func discoveryServer(t *testing.T, suffix string, status int, body string) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if body != "" {
			_, _ = w.Write([]byte(body))
			return
		}
		issuer := server.URL + suffix
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"}})
	}))
	// The untrusted-certificate case makes the server log a refused handshake.
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

// TestAUTH01_CheckIssuerReadsTheDiscoveryDocumentAndSaysWhyNot reads the
// document control reads at start. A matching issuer passes; every other
// answer fails with a reason in words, never the body the provider sent.
func TestAUTH01_CheckIssuerReadsTheDiscoveryDocumentAndSaysWhyNot(t *testing.T) {
	ctx := context.Background()
	good := discoveryServer(t, "", http.StatusOK, "")
	if err := CheckIssuer(ctx, good.URL, good.Client()); err != nil {
		t.Fatalf("matching issuer: %v", err)
	}
	slash := discoveryServer(t, "/", http.StatusOK, "")
	missing := discoveryServer(t, "", http.StatusNotFound, "<html>TEST ONLY provider page</html>")
	garbled := discoveryServer(t, "", http.StatusOK, "TEST ONLY not json")
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedURL := "https://" + closed.Addr().String()
	_ = closed.Close()
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = silent.Close() })
	for _, tc := range []struct {
		name   string
		issuer string
		client *http.Client
		want   string
	}{
		{"another issuer", slash.URL, slash.Client(), "the discovery document issuer must match oidc_issuer exactly, trailing slash included"},
		{"http error", missing.URL, missing.Client(), "the identity provider answered 404 Not Found for its discovery document"},
		{"not json", garbled.URL, garbled.Client(), "the identity provider's discovery document is not the JSON control expects"},
		{"untrusted certificate", good.URL, &http.Client{Timeout: time.Second, Transport: &http.Transport{}}, "the identity provider's TLS certificate is signed by an authority this host does not trust"},
		{"nothing listening", closedURL, &http.Client{Timeout: time.Second, Transport: &http.Transport{}}, "nothing accepts connections at the identity provider's address"},
		{"no answer", "https://" + silent.Addr().String(), &http.Client{Timeout: 300 * time.Millisecond, Transport: &http.Transport{}}, "the identity provider did not answer within 300ms"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckIssuer(ctx, tc.issuer, tc.client)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("CheckIssuer = %v, want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "TEST ONLY") {
				t.Fatalf("CheckIssuer repeats the provider's body: %v", err)
			}
		})
	}
}

func TestAUTH01_IssuerMismatchOmitsCredentials(t *testing.T) {
	for _, issuer := range []string{"https://MARK-user:MARK-pass@example.com/realm?MARK-query#MARK-fragment", "https://example.com/\nMARK-line"} {
		raw, _ := json.Marshal(map[string]string{"issuer": issuer})
		server := discoveryServer(t, "", http.StatusOK, string(raw))
		err := CheckIssuer(t.Context(), server.URL+"/.well-known/openid-configuration?MARK-provided", server.Client())
		if err == nil || !strings.Contains(err.Error(), "oidc_issuer") || strings.Contains(err.Error(), "MARK-") {
			t.Error("issuer mismatch missing or includes sensitive values")
		}
	}
}

func TestAUTH01_DiscoveredIssuerPathIsPrivate(t *testing.T) {
	server := discoveryServer(t, "", http.StatusOK, `{"issuer":"https://id.example.invalid/realm;access_token=MARK-signed"}`)
	err := CheckIssuer(t.Context(), server.URL, server.Client())
	if err == nil || !strings.Contains(err.Error(), "oidc_issuer") || strings.Contains(err.Error(), "MARK-") || strings.Contains(err.Error(), server.URL) {
		t.Error("mismatch should explain exact matching without either issuer")
	}
}
