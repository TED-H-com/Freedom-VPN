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
	"time"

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

// storageFake answers release storage over TLS on a loopback port and records
// every request. Its client sends every dial to the fake and checks the fake's
// certificate under its own name, so the fixture's release origin never
// reaches DNS. A closed fake has nothing listening on its address.
func storageFake(t *testing.T, closed bool) (*http.Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.ServerName = "example.com"
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	if closed {
		srv.Close()
	}
	return &http.Client{Transport: tr}, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

// TestAPI01_WorkerCheckConnectionsReachesTheDatabaseNetBirdAndStripe makes the
// connection the worker's start makes before it runs jobs, and reads NetBird's
// group list with the NetBird settings its member and node jobs use: once
// when members_config_file and nodes_config_file name the same settings, once
// for each when they differ. It also reads each plan price from Stripe with
// the key its billing jobs use, and reaches the release storage origin its
// release verification downloads from with one HEAD request, downloading
// nothing. A NetBird, Stripe or storage failure says the worker still starts
// and what waits, since its start calls none of them. The worker never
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
	storage, storageRequests := storageFake(t, false)
	c := workerCheckFixture(t)
	c.MetricsAddress = "127.0.0.1:0"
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
	out := lines(CheckConnections(context.Background(), c, Clients{NetBird: nb.Client(), Stripe: stripe, Storage: storage}))
	want := "fvpn-worker configuration check\n" +
		"FAIL  database: nothing accepts connections at the database address\n" +
		"ok    NetBird (members_config_file and nodes_config_file)\n" +
		"ok    Stripe (members_config_file)\n" +
		"skip  threat feeds: the database did not pass its check\n" +
		"ok    release storage releases.example.invalid\n" +
		"ok    metrics_address 127.0.0.1:0\n" +
		"1 of 5 checks failed; fvpn-worker does not start until they pass.\n" +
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
	if got := storageRequests(); len(got) != 1 || got[0] != "HEAD /" {
		t.Fatalf("release storage requests = %v, want one HEAD of the root", got)
	}

	revoked := filepath.Join(t.TempDir(), "netbird-token")
	if err := os.WriteFile(revoked, []byte("TEST-ONLY revoked token"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.NodesConfigFile = nodestest.New(t, nodestest.NetBird{URL: nb.URL + "/api", Deployment: members.NetBirdDeployment, TokenFile: revoked}).Path
	refused, _ := stripeFake(t, http.StatusUnauthorized)
	gone, _ := storageFake(t, true)
	out = lines(CheckConnections(context.Background(), c, Clients{NetBird: nb.Client(), Stripe: refused, Storage: gone}))
	for _, line := range []string{
		"\nok    NetBird (members_config_file)\n",
		"\nFAIL  NetBird (nodes_config_file): NetBird did not accept the token in netbird_token_file; it may have expired or been deleted, so create a new access token for the service user and write it to that file (unauthorized, HTTP 401)\n",
		"\nFAIL  Stripe (members_config_file): Stripe did not accept the API key in api_key_file",
		"\nFAIL  release storage releases.example.invalid: nothing accepts connections at the storage's address\n",
		"\n4 of 6 checks failed; fvpn-worker does not start until 1 of them passes, and until the others pass, " + NetBirdLater + "; " + StripeLater + "; " + StorageLater + ".\n",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("output:\n%s\nwant the line %q", out, strings.TrimSpace(line))
		}
	}

	before, stripeBefore, storageBefore := len(requests()), stripeRequests(), len(storageRequests())
	c.DatabaseURLFile = filepath.Join(t.TempDir(), "absent")
	c.MembersConfigFile = filepath.Join(t.TempDir(), "absent")
	c.NodesConfigFile = filepath.Join(t.TempDir(), "absent")
	out = lines(CheckConnections(context.Background(), c, Clients{NetBird: nb.Client(), Stripe: stripe, Storage: storage}, CheckConfig(t.Context(), c)...))
	for _, line := range []string{
		"\nskip  database: database_url_file did not pass its check\n",
		"\nskip  NetBird (members_config_file): members_config_file did not pass its check\n",
		"\nskip  NetBird (nodes_config_file): nodes_config_file did not pass its check\n",
		"\nskip  Stripe (members_config_file): members_config_file did not pass its check\n",
		"\nskip  threat feeds: the database did not pass its check\n",
		"\nskip  release storage: nodes_config_file did not pass its check\n",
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
	if got := storageRequests(); len(got) != storageBefore {
		t.Fatalf("a nodes file that failed its check reached release storage: %v", got[storageBefore:])
	}
}

// TestAPI01_WorkerStorageCheckReachesEachOriginOnce reaches every release
// storage origin in nodes_config_file once: origins that differ only in the
// case of their host or a trailing slash are one origin, and each line names
// the origin by its host.
func TestAPI01_WorkerStorageCheckReachesEachOriginOnce(t *testing.T) {
	storage, requests := storageFake(t, false)
	n := &config.Nodes{FetchSeconds: 5, ReleaseOrigins: []string{"https://releases.example.invalid", "https://RELEASES.example.invalid/", "https://mirror.example.invalid"}}
	var out bytes.Buffer
	if _, err := startcheck.Write(&out, "fvpn-worker", checkStorage(context.Background(), n, storage), CheckConnectionsNotReached); err != nil {
		t.Fatal(err)
	}
	want := "fvpn-worker configuration check\n" +
		"ok    release storage releases.example.invalid\n" +
		"ok    release storage mirror.example.invalid\n" +
		"All 2 checks passed.\n" +
		CheckConnectionsNotReached + "\n"
	if out.String() != want {
		t.Fatalf("output:\n%s\nwant:\n%s", out.String(), want)
	}
	if got := requests(); len(got) != 2 {
		t.Fatalf("release storage requests = %v, want one per origin", got)
	}
}

func TestSEC02_MalformedStorageOriginLabel(t *testing.T) {
	n := config.Nodes{FetchSeconds: 1, ReleaseOrigins: []string{"https://example.com/%zz?signature=MARK-query", "https://example.com/\nMARK-line"}}
	results := checkStorage(t.Context(), &n, nil)
	var out bytes.Buffer
	failed, err := startcheck.Write(&out, "fvpn-worker", results, "")
	if err != nil || failed != 2 || strings.Contains(out.String(), "MARK-") || !strings.Contains(out.String(), "release_origins") {
		t.Error("storage report omitted setting or leaked malformed origin")
	}
}

func delayedNetBirdChecks(t *testing.T, jobSeconds, fetchSeconds int) (int32, string) {
	t.Helper()
	var calls atomic.Int32
	nb := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
			fmt.Fprint(w, "[]")
		}
	}))
	defer nb.Close()
	c := workerCheckFixture(t)
	c.WorkerJobSeconds = jobSeconds
	c.MetricsAddress = "127.0.0.1:0"
	c.DatabaseURLFile = ""
	pointAtNetBird(t, &c, nb)
	n, err := config.LoadNodes(c.NodesConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	n.FetchSeconds = fetchSeconds
	raw, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(c.NodesConfigFile, raw, 0600); err != nil {
		t.Fatal(err)
	}
	stripe, _ := stripeFake(t, 0)
	storage, _ := storageFake(t, false)
	results := CheckConnections(t.Context(), c, Clients{NetBird: nb.Client(), Stripe: stripe, Storage: storage})
	var out bytes.Buffer
	if _, err = startcheck.Write(&out, "fvpn-worker", results, ""); err != nil {
		t.Fatal(err)
	}
	return calls.Load(), out.String()
}

func TestAT28_NetBirdCheckHonorsJobDeadline(t *testing.T) {
	calls, out := delayedNetBirdChecks(t, 1, 20)
	if calls != 1 || !strings.Contains(out, "FAIL  NetBird (members_config_file and nodes_config_file)") {
		t.Fatalf("got %d requests, expected a single job timeout:\n%s", calls, out)
	}
}

func TestAT28_NetBirdCheckUsesNodeFetchTimeout(t *testing.T) {
	calls, out := delayedNetBirdChecks(t, 40, 1)
	if calls != 2 || !strings.Contains(out, "ok    NetBird (members_config_file)") || !strings.Contains(out, "FAIL  NetBird (nodes_config_file)") {
		t.Fatalf("got %d requests, expected separate member success and node timeout:\n%s", calls, out)
	}
}

func TestSEC02_FeedPoolRevalidatesRotatedDatabaseFile(t *testing.T) {
	c := workerCheckFixture(t)
	if err := os.WriteFile(c.DatabaseURLFile, []byte("host=0.0.0.0 port=1 sslmode=disable"), 0600); err != nil {
		t.Fatal(err)
	}
	// The first check succeeded before the URL was replaced.
	results := checkFeeds(t.Context(), c, startcheck.Result{Setting: "database"}, nil)
	if len(results) != 1 || results[0].Err == nil || !strings.Contains(results[0].Err.Error(), "database_url_file") || !strings.Contains(results[0].Err.Error(), "verified TLS") {
		t.Fatal("did not reject the replacement DSN before opening the feed pool")
	}
}

func TestSEC02_StorageHostAndPortAreValidatedBeforeDisplay(t *testing.T) {
	storage, requests := storageFake(t, false)
	n := config.Nodes{FetchSeconds: 1, ReleaseOrigins: []string{
		"https://storage.example.invalid&signature=MARK-signed",
		"https://MARK-empty..example.invalid",
		"https://MARK-port.example.invalid:65536",
		"https://[MARK-brackets.example.invalid]",
	}}
	var out bytes.Buffer
	failed, err := startcheck.Write(&out, "fvpn-worker", checkStorage(t.Context(), &n, storage), "")
	if err != nil || failed != len(n.ReleaseOrigins) || strings.Contains(strings.ToLower(out.String()), "mark-") || len(requests()) != 0 {
		t.Error("malformed storage host was displayed or contacted")
	}
}

func TestAPI01_StorageEmptyPortUsesHTTPSDefault(t *testing.T) {
	storage, requests := storageFake(t, false)
	n := config.Nodes{FetchSeconds: 5, ReleaseOrigins: []string{"https://storage.example.invalid:", "https://storage.example.invalid"}}
	results := checkStorage(t.Context(), &n, storage)
	if len(results) != 1 || results[0].Err != nil || results[0].Setting != "release storage storage.example.invalid" || len(requests()) != 1 {
		t.Fatalf("expected one check with the port omitted, got %+v", results)
	}
}

type storageRecorder struct{ hosts []string }

func (r *storageRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.hosts = append(r.hosts, req.URL.Host)
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

func TestAPI01_StorageInternationalHost(t *testing.T) {
	for _, port := range []string{"", ":8443"} {
		raw := "bücher.example.com" + port
		ascii := "xn--bcher-kva.example.com" + port
		n := config.Nodes{FetchSeconds: 5, ReleaseOrigins: []string{"https://" + raw, "https://" + ascii}}
		recorder := &storageRecorder{}
		results := checkStorage(t.Context(), &n, &http.Client{Transport: recorder})
		if len(results) != 1 || results[0].Err != nil || results[0].Setting != "release storage "+ascii {
			t.Errorf("expected one ASCII label, got %+v", results)
		}
		if len(recorder.hosts) != 1 || recorder.hosts[0] != raw {
			t.Errorf("configured host changed before transport: %v", recorder.hosts)
		}
	}
	n := config.Nodes{FetchSeconds: 5, ReleaseOrigins: []string{
		"https://bücher.example.com&signature=MARK-secret", "https://bücher.example.com:65536", "https://[bücher.example.com]",
	}}
	recorder := &storageRecorder{}
	var out bytes.Buffer
	failed, err := startcheck.Write(&out, "fvpn-worker", checkStorage(t.Context(), &n, &http.Client{Transport: recorder}), "")
	if err != nil || failed != len(n.ReleaseOrigins) || len(recorder.hosts) != 0 || strings.Contains(out.String(), "MARK-") {
		t.Error("malformed international storage origin was displayed or contacted")
	}
}
