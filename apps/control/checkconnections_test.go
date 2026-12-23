package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
	c.PublicAddress, c.AgentAddress, c.MetricsAddress = "127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"
	if err := os.WriteFile(c.DatabaseURLFile, []byte("postgres://fvpn_control:TEST-ONLY-database-secret@"+closed+"/fvpn?sslmode=disable"), 0o600); err != nil {
		t.Fatal(err)
	}
	return c, provider.Client()
}

// toStripe sends what is addressed to Stripe's API host to a fake at host
// instead, through base, which trusts the fake's certificate.
type toStripe struct {
	base http.RoundTripper
	host string
}

func (s toStripe) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "api.stripe.com" {
		return nil, errors.New("TEST ONLY: only Stripe's API host is faked")
	}
	r = r.Clone(r.Context())
	r.URL.Host, r.Host = s.host, s.host
	return s.base.RoundTrip(r)
}

// stripeFake serves one test-mode price, id, over TLS on a loopback port to
// the members fixture's TEST ONLY key, and answers status to every request
// when status is not 0. It returns a client that reaches the fake as Stripe
// and a count of the requests the fake saw.
func stripeFake(t *testing.T, id string, status int) (*http.Client, func() int64) {
	t.Helper()
	var seen atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		switch {
		case status != 0:
			http.Error(w, `{"error":{"message":"TEST ONLY detail Stripe sent"}}`, status)
		case r.Header.Get("Authorization") != "Bearer TEST-ONLY synthetic key":
			http.Error(w, `{"error":{"type":"invalid_request_error"}}`, http.StatusUnauthorized)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/prices/"+id:
			fmt.Fprintf(w, `{"id":%q,"active":true,"billing_scheme":"per_unit","currency":"twd","livemode":false,"type":"recurring","unit_amount":15000,"recurring":{"interval":"month","interval_count":1,"usage_type":"licensed"}}`, id)
		default:
			http.Error(w, `{"error":{"code":"resource_missing"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &http.Client{Transport: toStripe{base: srv.Client().Transport, host: srv.Listener.Addr().String()}}, seen.Load
}

func connectionLines(t *testing.T, results []startcheck.Result) string {
	t.Helper()
	var out bytes.Buffer
	if _, err := startcheck.Write(&out, "fvpn-control", results, CheckConnectionsNotReached); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestAPI01_ControlCheckConnectionsReachesTheDatabaseTheIdentityProviderAndStripe
// makes the two connections control's start makes before it serves, and reads
// each plan price from Stripe with the key a member's checkout uses. Each gets
// one line with a reason in words; a Stripe failure says control still starts
// and what members cannot do, since its start does not call Stripe. Neither
// the database URL nor the Stripe key is printed, and a setting or file that
// failed its own check skips the connection that needs it.
func TestAPI01_ControlCheckConnectionsReachesTheDatabaseTheIdentityProviderAndStripe(t *testing.T) {
	stripe, stripeRequests := stripeFake(t, "TEST-ONLY-price", 0)
	c, client := connectionsFixture(t, "")
	out := connectionLines(t, CheckConnections(context.Background(), c, client, stripe))
	want := "fvpn-control configuration check\n" +
		"FAIL  database: nothing accepts connections at the database address\n" +
		"ok    oidc_issuer\n" +
		"ok    Stripe (members_config_file)\n" +
		"ok    public_address 127.0.0.1:0\n" +
		"ok    agent_address 127.0.0.1:0\n" +
		"ok    metrics_address 127.0.0.1:0\n" +
		"1 of 6 checks failed; fvpn-control does not start until they pass.\n" +
		CheckConnectionsNotReached + "\n"
	if out != want {
		t.Fatalf("output:\n%s\nwant:\n%s", out, want)
	}
	if strings.Contains(out, "TEST-ONLY-database-secret") {
		t.Fatalf("output prints the database URL:\n%s", out)
	}
	if n := stripeRequests(); n != 1 {
		t.Fatalf("Stripe saw %d requests, want one read of the one price", n)
	}

	c, client = connectionsFixture(t, "/")
	out = connectionLines(t, CheckConnections(context.Background(), c, client, stripe))
	if want := "\nFAIL  oidc_issuer: the discovery document issuer must match oidc_issuer exactly, trailing slash included"; !strings.Contains(out, want) || strings.Contains(out, c.OIDCIssuer) {
		t.Fatalf("issuer mismatch printed:\n%s\nwant a line containing %q", out, want)
	}

	for _, tc := range []struct {
		name   string
		id     string
		status int
		line   string
		later  string
	}{
		{"refused key", "TEST-ONLY-price", http.StatusUnauthorized, "FAIL  Stripe (members_config_file): Stripe did not accept the API key in api_key_file", StripeLater},
		{"unknown price", "TEST-ONLY-other-price", 0, "FAIL  Stripe (members_config_file): price_ids[0] is not a price Stripe has for the key in api_key_file, so it may belong to the other mode or to another account\n", startcheck.StripePriceLater},
	} {
		stripe, _ := stripeFake(t, tc.id, tc.status)
		c, client := connectionsFixture(t, "")
		out := connectionLines(t, CheckConnections(context.Background(), c, client, stripe))
		for _, line := range []string{"\n" + tc.line, "\n2 of 6 checks failed; fvpn-control does not start until 1 of them passes, and until the other passes, " + tc.later + ".\n"} {
			if !strings.Contains(out, line) {
				t.Fatalf("%s: output:\n%s\nwant the line %q", tc.name, out, strings.TrimSpace(line))
			}
		}
		if strings.Contains(out, "TEST-ONLY synthetic key") || strings.Contains(out, "TEST ONLY detail") {
			t.Fatalf("%s: output prints the key or what Stripe sent:\n%s", tc.name, out)
		}
	}

	before := stripeRequests()
	c, client = connectionsFixture(t, "")
	c.PublicOrigin = "http://vpn.example.com"
	c.DatabaseURLFile = filepath.Join(t.TempDir(), "absent")
	c.MembersConfigFile = filepath.Join(t.TempDir(), "absent")
	out = connectionLines(t, CheckConnections(context.Background(), c, client, stripe, CheckConfig(t.Context(), c)...))
	for _, line := range []string{"\nskip  database: database_url_file did not pass its check\n", "\nskip  oidc_issuer: control settings did not pass their check\n", "\nskip  Stripe (members_config_file): members_config_file did not pass its check\n"} {
		if !strings.Contains(out, line) {
			t.Fatalf("output:\n%s\nwant the line %q", out, strings.TrimSpace(line))
		}
	}
	if n := stripeRequests(); n != before {
		t.Fatalf("a members file that failed its check reached Stripe %d times", n-before)
	}
}
