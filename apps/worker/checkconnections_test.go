package worker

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
	"sync"
	"sync/atomic"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/nodestest"
)

// netbirdFake serves NetBird's group list over TLS on a loopback port to the
// TEST ONLY token and records every request, so a test can show the check
// only reads.
func netbirdFake(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch {
		case r.Header.Get("Authorization") != "Token TEST-ONLY synthetic token":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodGet && r.URL.Path == "/api/groups":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("[]"))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

// pointAtNetBird points c's members and nodes files at the NetBird fake nb,
// the nodes file sharing the members file's token file, and returns the
// members settings it wrote.
func pointAtNetBird(t *testing.T, c *config.Config, nb *httptest.Server) config.Members {
	t.Helper()
	raw, err := os.ReadFile(c.MembersConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	var members config.Members
	if err := json.Unmarshal(raw, &members); err != nil {
		t.Fatal(err)
	}
	members.NetBirdURL = nb.URL + "/api"
	if raw, err = json.Marshal(members); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.MembersConfigFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	c.NodesConfigFile = nodestest.New(t, nodestest.NetBird{URL: nb.URL + "/api", Deployment: members.NetBirdDeployment, TokenFile: members.NetBirdTokenFile}).Path
	return members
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

// stripeFake serves the members fixture's test-mode price over TLS on a
// loopback port to its TEST ONLY key, and answers status to every request
// when status is not 0. It returns a client that reaches the fake as Stripe
// and a count of the requests the fake saw.
func stripeFake(t *testing.T, status int) (*http.Client, func() int64) {
	t.Helper()
	var seen atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		switch {
		case status != 0:
			http.Error(w, `{"error":{"message":"TEST ONLY detail Stripe sent"}}`, status)
		case r.Header.Get("Authorization") != "Bearer TEST-ONLY synthetic key":
			http.Error(w, `{"error":{"type":"invalid_request_error"}}`, http.StatusUnauthorized)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/prices/TEST-ONLY-price":
			fmt.Fprint(w, `{"id":"TEST-ONLY-price","active":true,"billing_scheme":"per_unit","currency":"twd","livemode":false,"type":"recurring","unit_amount":15000,"recurring":{"interval":"month","interval_count":1,"usage_type":"licensed"}}`)
		default:
			http.Error(w, `{"error":{"code":"resource_missing"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &http.Client{Transport: toStripe{base: srv.Client().Transport, host: srv.Listener.Addr().String()}}, seen.Load
}

// TestAPI01_WorkerCheckConnectionsReachesTheDatabaseNetBirdAndStripe makes the
// connection the worker's start makes before it runs jobs, and reads NetBird's
// group list with the NetBird settings its member and node jobs use: once
// when members_config_file and nodes_config_file name the same settings, once
// for each when they differ. It also reads each plan price from Stripe with
// the key its billing jobs use. A NetBird or Stripe failure says the worker
// still starts and what waits, since its start calls neither. The worker never
// reaches the identity provider, so there is no line for it; neither the
// database URL, a token nor the Stripe key is ever printed, and a file that
// failed its own check skips the connection that needs it. The threat feed
// check reads the active feeds from the database, so a database that did not
// pass skips it (the integration test fetches real feeds).
func TestAPI01_WorkerCheckConnectionsReachesTheDatabaseNetBirdAndStripe(t *testing.T) {
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSSLROOTCERT", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT", "PGTARGETSESSIONATTRS"} {
		t.Setenv(name, "")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()
	nb, requests := netbirdFake(t)
	stripe, stripeRequests := stripeFake(t, 0)
	c := workerCheckFixture(t)
	if err := os.WriteFile(c.DatabaseURLFile, []byte("postgres://fvpn_worker:TEST-ONLY-database-secret@"+closed+"/fvpn?sslmode=disable"), 0o600); err != nil {
		t.Fatal(err)
	}
	members := pointAtNetBird(t, &c, nb)
	lines := func(results []startcheck.Result) string {
		var out bytes.Buffer
		if _, err := startcheck.Write(&out, "fvpn-worker", results, CheckConnectionsNotReached); err != nil {
			t.Fatal(err)
		}
		if s := out.String(); strings.Contains(s, "TEST-ONLY-database-secret") || strings.Contains(s, closed) || strings.Contains(s, "TEST-ONLY synthetic token") || strings.Contains(s, "TEST-ONLY revoked token") || strings.Contains(s, "TEST-ONLY synthetic key") || strings.Contains(s, "TEST ONLY detail") {
			t.Fatalf("output prints the database URL, a token, the Stripe key or what Stripe sent:\n%s", s)
		}
		return out.String()
	}
	out := lines(CheckConnections(context.Background(), c, nb.Client(), stripe, nil))
	want := "fvpn-worker configuration check\n" +
		"FAIL  database: nothing accepts connections at the database address\n" +
		"ok    NetBird (members_config_file and nodes_config_file)\n" +
		"ok    Stripe (members_config_file)\n" +
		"skip  threat feeds: the database did not pass its check\n" +
		"1 of 3 checks failed; fvpn-worker does not start until they pass.\n" +
		CheckConnectionsNotReached + "\n"
	if out != want {
		t.Fatalf("output:\n%s\nwant:\n%s", out, want)
	}
	if got := requests(); len(got) != 1 || got[0] != "GET /api/groups" {
		t.Fatalf("NetBird requests = %v, want one GET /api/groups", got)
	}
	if n := stripeRequests(); n != 1 {
		t.Fatalf("Stripe saw %d requests, want one read of the one price", n)
	}

	revoked := filepath.Join(t.TempDir(), "netbird-token")
	if err := os.WriteFile(revoked, []byte("TEST-ONLY revoked token"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.NodesConfigFile = nodestest.New(t, nodestest.NetBird{URL: nb.URL + "/api", Deployment: members.NetBirdDeployment, TokenFile: revoked}).Path
	refused, _ := stripeFake(t, http.StatusUnauthorized)
	out = lines(CheckConnections(context.Background(), c, nb.Client(), refused, nil))
	for _, line := range []string{
		"\nok    NetBird (members_config_file)\n",
		"\nFAIL  NetBird (nodes_config_file): NetBird did not accept the token in netbird_token_file; it may have expired or been deleted, so create a new access token for the service user and write it to that file (unauthorized, HTTP 401)\n",
		"\nFAIL  Stripe (members_config_file): Stripe did not accept the API key in api_key_file",
		"\n3 of 4 checks failed; fvpn-worker does not start until 1 of them passes, and until the others pass, " + NetBirdLater + "; " + StripeLater + ".\n",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("output:\n%s\nwant the line %q", out, strings.TrimSpace(line))
		}
	}

	before, stripeBefore := len(requests()), stripeRequests()
	c.DatabaseURLFile = filepath.Join(t.TempDir(), "absent")
	c.MembersConfigFile = filepath.Join(t.TempDir(), "absent")
	c.NodesConfigFile = filepath.Join(t.TempDir(), "absent")
	out = lines(CheckConnections(context.Background(), c, nb.Client(), stripe, nil))
	for _, line := range []string{
		"\nskip  database: database_url_file did not pass its check\n",
		"\nskip  NetBird (members_config_file): members_config_file did not pass its check\n",
		"\nskip  NetBird (nodes_config_file): nodes_config_file did not pass its check\n",
		"\nskip  Stripe (members_config_file): members_config_file did not pass its check\n",
		"\nskip  threat feeds: the database did not pass its check\n",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("output:\n%s\nwant the line %q", out, strings.TrimSpace(line))
		}
	}
	if got := requests(); len(got) != before {
		t.Fatalf("skipped files reached NetBird: %v", got[before:])
	}
	if n := stripeRequests(); n != stripeBefore {
		t.Fatalf("a members file that failed its check reached Stripe %d times", n-stripeBefore)
	}
}
