package control

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
)

// connectionsFixture is checkConfigFixture with an identity provider served
// over TLS on a loopback port, naming issuer as its own, and a database URL
// whose port has nothing listening. All values are TEST ONLY.
func connectionsFixture(t *testing.T, issuerSuffix string) (config.Config, *http.Client) {
	t.Helper()
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSSLROOTCERT", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT", "PGTARGETSESSIONATTRS"} {
		t.Setenv(name, "")
	}
	var provider *httptest.Server
	provider = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		issuer := provider.URL + issuerSuffix
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks"})
	}))
	t.Cleanup(provider.Close)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()
	c := checkConfigFixture(t)
	c.OIDCIssuer = provider.URL
	if err := os.WriteFile(c.DatabaseURLFile, []byte("postgres://fvpn_control:TEST-ONLY-database-secret@"+closed+"/fvpn?sslmode=disable"), 0o600); err != nil {
		t.Fatal(err)
	}
	return c, provider.Client()
}

func connectionLines(t *testing.T, results []startcheck.Result) string {
	t.Helper()
	var out bytes.Buffer
	if _, err := startcheck.Write(&out, "fvpn-control", results, CheckConnectionsNotReached); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestAPI01_ControlCheckConnectionsReachesTheDatabaseAndTheIdentityProvider
// makes the two connections control's start makes before it serves. Each gets
// one line with a reason in words, the database URL is never printed, and a
// setting that failed its own check skips the connection that needs it.
func TestAPI01_ControlCheckConnectionsReachesTheDatabaseAndTheIdentityProvider(t *testing.T) {
	c, client := connectionsFixture(t, "")
	out := connectionLines(t, CheckConnections(context.Background(), c, client))
	want := "fvpn-control configuration check\n" +
		"FAIL  database: nothing accepts connections at the database address\n" +
		"ok    oidc_issuer\n" +
		"1 of 2 checks failed; fvpn-control does not start until they pass.\n" +
		CheckConnectionsNotReached + "\n"
	if out != want {
		t.Fatalf("output:\n%s\nwant:\n%s", out, want)
	}
	if strings.Contains(out, "TEST-ONLY-database-secret") {
		t.Fatalf("output prints the database URL:\n%s", out)
	}

	c, client = connectionsFixture(t, "/")
	out = connectionLines(t, CheckConnections(context.Background(), c, client))
	if want := "\nFAIL  oidc_issuer: the discovery document names the issuer \"" + c.OIDCIssuer + "/\", not oidc_issuer \"" + c.OIDCIssuer + "\""; !strings.Contains(out, want) {
		t.Fatalf("issuer mismatch printed:\n%s\nwant a line containing %q", out, want)
	}

	c, client = connectionsFixture(t, "")
	c.PublicOrigin = "http://vpn.example.com"
	c.DatabaseURLFile = filepath.Join(t.TempDir(), "absent")
	out = connectionLines(t, CheckConnections(context.Background(), c, client))
	for _, line := range []string{"\nskip  database: database_url_file did not pass its check\n", "\nskip  oidc_issuer: control settings did not pass their check\n"} {
		if !strings.Contains(out, line) {
			t.Fatalf("output:\n%s\nwant the line %q", out, strings.TrimSpace(line))
		}
	}
}
