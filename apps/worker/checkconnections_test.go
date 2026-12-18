package worker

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
	"sync"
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

// TestAPI01_WorkerCheckConnectionsReachesTheDatabaseAndNetBird makes the
// connection the worker's start makes before it runs jobs, and reads NetBird's
// group list with the NetBird settings its member and node jobs use: once
// when members_config_file and nodes_config_file name the same settings, once
// for each when they differ. A NetBird failure says the worker still starts
// and what waits, since its start does not call NetBird. The worker never
// reaches the identity provider, so there is no line for it; neither the
// database URL nor a token is ever printed, and a file that failed its own
// check skips the connection that needs it.
func TestAPI01_WorkerCheckConnectionsReachesTheDatabaseAndNetBird(t *testing.T) {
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
	c := workerCheckFixture(t)
	if err := os.WriteFile(c.DatabaseURLFile, []byte("postgres://fvpn_worker:TEST-ONLY-database-secret@"+closed+"/fvpn?sslmode=disable"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Point both files at the fake, sharing the members file's token file.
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
	lines := func(results []startcheck.Result) string {
		var out bytes.Buffer
		if _, err := startcheck.Write(&out, "fvpn-worker", results, CheckConnectionsNotReached); err != nil {
			t.Fatal(err)
		}
		if s := out.String(); strings.Contains(s, "TEST-ONLY-database-secret") || strings.Contains(s, closed) || strings.Contains(s, "TEST-ONLY synthetic token") || strings.Contains(s, "TEST-ONLY revoked token") {
			t.Fatalf("output prints the database URL or a token:\n%s", s)
		}
		return out.String()
	}
	out := lines(CheckConnections(context.Background(), c, nb.Client()))
	want := "fvpn-worker configuration check\n" +
		"FAIL  database: nothing accepts connections at the database address\n" +
		"ok    NetBird (members_config_file and nodes_config_file)\n" +
		"1 of 2 checks failed; fvpn-worker does not start until they pass.\n" +
		CheckConnectionsNotReached + "\n"
	if out != want {
		t.Fatalf("output:\n%s\nwant:\n%s", out, want)
	}
	if got := requests(); len(got) != 1 || got[0] != "GET /api/groups" {
		t.Fatalf("NetBird requests = %v, want one GET /api/groups", got)
	}

	revoked := filepath.Join(t.TempDir(), "netbird-token")
	if err := os.WriteFile(revoked, []byte("TEST-ONLY revoked token"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.NodesConfigFile = nodestest.New(t, nodestest.NetBird{URL: nb.URL + "/api", Deployment: members.NetBirdDeployment, TokenFile: revoked}).Path
	out = lines(CheckConnections(context.Background(), c, nb.Client()))
	for _, line := range []string{
		"\nok    NetBird (members_config_file)\n",
		"\nFAIL  NetBird (nodes_config_file): NetBird did not accept the token in netbird_token_file; it may have expired or been deleted, so create a new access token for the service user and write it to that file (unauthorized, HTTP 401)\n",
		"\n2 of 3 checks failed; fvpn-worker does not start until 1 of them passes, and until the other passes, " + NetBirdLater + ".\n",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("output:\n%s\nwant the line %q", out, strings.TrimSpace(line))
		}
	}

	before := len(requests())
	c.DatabaseURLFile = filepath.Join(t.TempDir(), "absent")
	c.MembersConfigFile = filepath.Join(t.TempDir(), "absent")
	c.NodesConfigFile = filepath.Join(t.TempDir(), "absent")
	out = lines(CheckConnections(context.Background(), c, nb.Client()))
	for _, line := range []string{
		"\nskip  database: database_url_file did not pass its check\n",
		"\nskip  NetBird (members_config_file): members_config_file did not pass its check\n",
		"\nskip  NetBird (nodes_config_file): nodes_config_file did not pass its check\n",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("output:\n%s\nwant the line %q", out, strings.TrimSpace(line))
		}
	}
	if got := requests(); len(got) != before {
		t.Fatalf("skipped files reached NetBird: %v", got[before:])
	}
}
