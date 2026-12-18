package startcheck

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// netbirdFake serves NetBird's group list over TLS on a loopback port to the
// TEST ONLY token, answers status for every other request and records each
// request, so a test can show the check only reads.
type netbirdFake struct {
	server *httptest.Server
	mu     sync.Mutex
	seen   []string
	status int
}

func newNetBirdFake(t *testing.T) *netbirdFake {
	t.Helper()
	f := &netbirdFake{}
	f.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.seen = append(f.seen, r.Method+" "+r.URL.Path)
		status := f.status
		f.mu.Unlock()
		switch {
		case status != 0:
			w.WriteHeader(status)
		case r.Header.Get("Authorization") != "Token TEST-ONLY synthetic token":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodGet && r.URL.Path == "/api/groups":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"id":"TEST-ONLY-group","name":"All"}]`))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *netbirdFake) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.seen...)
}

func netbirdLines(t *testing.T, results []Result) string {
	t.Helper()
	var out bytes.Buffer
	if _, err := Write(&out, "fvpn-worker", results, ""); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestAT28_NetBirdCheckReadsTheGroupListAndSaysWhyNot reads NetBird's group
// list once for each different set of NetBird settings, from a fake on a
// loopback port: files that name the same settings share one line, a token
// NetBird refuses, a server that is not the management API, a certificate
// this host does not trust and a NetBird error each say why in words, a file
// or token file that failed its own check is skipped, and the token is never
// printed. All values are TEST ONLY.
func TestAT28_NetBirdCheckReadsTheGroupListAndSaysWhyNot(t *testing.T) {
	nb := newNetBirdFake(t)
	dir := t.TempDir()
	token := func(name, value string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good := token("netbird-token", "TEST-ONLY synthetic token")
	revoked := token("revoked-token", "TEST-ONLY revoked token")
	file := func(setting, tokenFile string) NetBirdFile {
		return NetBirdFile{Setting: setting, Loaded: true, URL: nb.server.URL + "/api", Deployment: "TEST-ONLY", TokenFile: tokenFile}
	}
	check := func(client *http.Client, files ...NetBirdFile) string {
		t.Helper()
		out := netbirdLines(t, NetBird(context.Background(), files, client, "TEST ONLY jobs fail"))
		if strings.Contains(out, "TEST-ONLY synthetic token") || strings.Contains(out, "TEST-ONLY revoked token") {
			t.Fatalf("output prints a token:\n%s", out)
		}
		return out
	}

	out := check(nb.server.Client(), file("members_config_file", good), file("nodes_config_file", good))
	if want := "fvpn-worker configuration check\nok    NetBird (members_config_file and nodes_config_file)\nAll 1 checks passed.\n"; out != want {
		t.Fatalf("shared settings printed:\n%s\nwant:\n%s", out, want)
	}
	if got := nb.requests(); len(got) != 1 || got[0] != "GET /api/groups" {
		t.Fatalf("NetBird requests = %v, want one GET /api/groups", got)
	}

	out = check(nb.server.Client(), file("members_config_file", good), file("nodes_config_file", revoked))
	for _, line := range []string{
		"\nok    NetBird (members_config_file)\n",
		"\nFAIL  NetBird (nodes_config_file): NetBird did not accept the token in netbird_token_file; it may have expired or been deleted, so create a new access token for the service user and write it to that file (unauthorized, HTTP 401)\n",
		"\n1 of 2 checks failed; fvpn-worker starts, but until it passes, TEST ONLY jobs fail.\n",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("a refused token printed:\n%s\nwant the line %q", out, strings.TrimSpace(line))
		}
	}

	for status, want := range map[int]string{
		http.StatusNotFound:   "FAIL  NetBird (members_config_file): the server at netbird_url has no NetBird group list, so it is not the NetBird management API; netbird_url is the management server's HTTPS address ending in /api (not_found, HTTP 404)\n",
		http.StatusForbidden:  "FAIL  NetBird (members_config_file): NetBird accepted the token in netbird_token_file but refused the request; the service user the token belongs to needs the admin role (unauthorized, HTTP 403)\n",
		http.StatusBadGateway: "FAIL  NetBird (members_config_file): the NetBird management server answered with an error of its own; its log says why (upstream, HTTP 502)\n",
	} {
		nb.mu.Lock()
		nb.status = status
		nb.mu.Unlock()
		if out := check(nb.server.Client(), file("members_config_file", good)); !strings.Contains(out, "\n"+want) {
			t.Fatalf("HTTP %d printed:\n%s\nwant the line %q", status, out, strings.TrimSpace(want))
		}
	}
	nb.mu.Lock()
	nb.status = 0
	nb.mu.Unlock()

	out = check(&http.Client{}, file("members_config_file", good))
	if want := "\nFAIL  NetBird (members_config_file): no answer came from the NetBird management server at netbird_url; check that the address is right, that this host can reach it over HTTPS and that it trusts the server's certificate (unavailable)\n"; !strings.Contains(out, want) {
		t.Fatalf("an untrusted certificate printed:\n%s\nwant the line %q", out, strings.TrimSpace(want))
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out = netbirdLines(t, NetBird(ctx, []NetBirdFile{file("members_config_file", good)}, nb.server.Client(), "TEST ONLY jobs fail"))
	if want := "\nFAIL  NetBird (members_config_file): the check was stopped before NetBird answered\n"; !strings.Contains(out, want) {
		t.Fatalf("a stopped check printed:\n%s\nwant the line %q", out, strings.TrimSpace(want))
	}

	before := len(nb.requests())
	out = check(nb.server.Client(), NetBirdFile{Setting: "members_config_file"}, file("nodes_config_file", filepath.Join(dir, "absent")))
	for _, line := range []string{
		"\nskip  NetBird (members_config_file): members_config_file did not pass its check\n",
		"\nskip  NetBird (nodes_config_file): netbird_token_file in nodes_config_file did not pass its check\n",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("skipped files printed:\n%s\nwant the line %q", out, strings.TrimSpace(line))
		}
	}
	if got := nb.requests(); len(got) != before {
		t.Fatalf("skipped files reached NetBird: %v", got[before:])
	}
	for _, r := range NetBird(context.Background(), []NetBirdFile{{Setting: "members_config_file"}, file("nodes_config_file", good)}, nb.server.Client(), "TEST ONLY jobs fail") {
		if want := map[bool]string{true: "", false: "TEST ONLY jobs fail"}[r.Skip != ""]; r.Later != want {
			t.Fatalf("%s carries Later %q, want %q", r.Setting, r.Later, want)
		}
	}
	for _, r := range nb.requests() {
		if r != "GET /api/groups" {
			t.Fatalf("NetBird requests = %v, want only GET /api/groups", nb.requests())
		}
	}
}
