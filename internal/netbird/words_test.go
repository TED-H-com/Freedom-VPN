package netbird

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
)

func TestAT28_TokenFileProblemSaysWhyTokenRefusesTheFile(t *testing.T) {
	const secret = "TEST ONLY synthetic token"
	dir := t.TempDir()
	write := func(name string, body []byte, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, body, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good := write("good", []byte(secret+"\n"), 0o600)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, want string
	}{
		{"owner only", good, ""},
		{"read only by its owner", write("ro", []byte(secret), 0o400), ""},
		{"a link to a good file", link, ""},
		{"missing", filepath.Join(dir, "absent"), "the file does not exist"},
		{"a directory", sub, "it is not a regular file"},
		{"readable by others", write("wide", []byte(secret), 0o644), "its group or other users have access (mode 0644); give it mode 0600"},
		{"readable by its group", write("group", []byte(secret), 0o640), "(mode 0640)"},
		{"empty", write("empty", nil, 0o600), "it is empty"},
		{"only spaces", write("spaces", []byte(" \n\t\n"), 0o600), "it is empty"},
		{"two lines", write("two", []byte(secret+"\n"+secret+"\n"), 0o600), "it holds more than one line"},
		{"too large", write("large", []byte(strings.Repeat("x", 8193)), 0o600), "larger than 8192 bytes"},
		{"the largest accepted", write("max", []byte(strings.Repeat("x", 8192)), 0o600), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			problem := TokenFile(tc.path).Problem()
			_, tokenErr := TokenFile(tc.path).Token(context.Background())
			if (problem == nil) != (tokenErr == nil) {
				t.Fatalf("Problem() = %v but Token() = %v; the two must agree", problem, tokenErr)
			}
			if tc.want == "" {
				if problem != nil {
					t.Fatalf("Problem() = %v, want nil", problem)
				}
				return
			}
			if !IsKind(tokenErr, Unauthorized) {
				t.Fatalf("Token() = %v, want unauthorized", tokenErr)
			}
			if !strings.Contains(problem.Error(), tc.want) {
				t.Fatalf("Problem() = %q, want it to contain %q", problem, tc.want)
			}
			if strings.Contains(problem.Error(), dir) || strings.Contains(problem.Error(), secret) {
				t.Fatalf("Problem() names the path or the token: %q", problem)
			}
		})
	}
}

func TestAT28_WordsSayWhatNetBirdAnswered(t *testing.T) {
	for _, tc := range []struct {
		err  *Error
		want string
	}{
		{&Error{Kind: Unauthorized}, "the NetBird token in netbird_token_file could not be read (unauthorized)"},
		{&Error{Kind: Unauthorized, Status: 401}, "NetBird did not accept the token in netbird_token_file; it may have expired or been deleted, so create a new access token for the service user and write it to that file (unauthorized, HTTP 401)"},
		{&Error{Kind: Unauthorized, Status: 403}, "the service user the token belongs to needs the admin role (unauthorized, HTTP 403)"},
		{&Error{Kind: Unavailable}, "no answer came from the NetBird management server at netbird_url; check that the address is right, that this host can reach it over HTTPS and that it trusts the server's certificate (unavailable)"},
		{&Error{Kind: Upstream, Status: 502}, "answered with an error of its own; its log says why (upstream, HTTP 502)"},
		{&Error{Kind: RateLimited, Status: 429}, "NetBird asked for fewer requests; wait a minute and run the command again (rate_limited, HTTP 429)"},
		{&Error{Kind: RateLimited, Status: 429, RetryAfter: 90 * time.Second}, "wait 90 seconds and run the command again (rate_limited, HTTP 429)"},
		{&Error{Kind: RateLimited, Status: 429, RetryAfter: 500 * time.Millisecond}, "wait 1 second and run the command again (rate_limited, HTTP 429)"},
		{&Error{Kind: NotFound, Status: 404}, "NetBird does not have something the command asked for; it may have been removed in NetBird (not_found, HTTP 404)"},
		{&Error{Kind: Conflict, Status: 409}, "what it holds now conflicts with it (conflict, HTTP 409)"},
		{&Error{Kind: Invalid}, "netbird_url and netbird_deployment cannot be used to make a request (invalid)"},
		{&Error{Kind: Invalid, Status: 422}, "NetBird refused the request as not valid, which can happen when its version differs from the one in docs/netbird/VERSIONS.md (invalid, HTTP 422)"},
		{&Error{Kind: Unconfirmed}, "NetBird answered, but its answer could not be read, so the result is not known (unconfirmed)"},
	} {
		t.Run(tc.err.Error(), func(t *testing.T) {
			got := Words(fmt.Errorf("read NetBird peers and routes: %w", tc.err))
			if !strings.HasPrefix(got, "read NetBird peers and routes: ") || !strings.HasSuffix(got, tc.want) {
				t.Fatalf("Words() = %q, want the caller's words then %q", got, tc.want)
			}
			if strings.Contains(got, "netbird: ") {
				t.Fatalf("Words() keeps the raw text: %q", got)
			}
		})
	}
	if got := Words(&Error{Kind: "something_new", Status: 418}); got != "netbird: something_new (HTTP 418)" {
		t.Fatalf("an unknown kind = %q, want Error's own text", got)
	}
	if got := Words(errors.New("control configuration names no nodes_config_file")); got != "control configuration names no nodes_config_file" {
		t.Fatalf("an error with no NetBird failure changed: %q", got)
	}
	joined := errors.Join(fmt.Errorf("withdraw peer p1: %w", &Error{Kind: Upstream, Status: 500}), fmt.Errorf("write audit event: %w", errors.New("database closed")))
	if got := Words(joined); !strings.Contains(got, "withdraw peer p1: the NetBird management server answered with an error of its own; its log says why (upstream, HTTP 500)\nwrite audit event: database closed") {
		t.Fatalf("a joined error = %q", got)
	}
	both := errors.Join(&Error{Kind: NotFound, Status: 404}, fmt.Errorf("route r1: %w", &Error{Kind: Conflict, Status: 412}))
	if got := Words(both); strings.Contains(got, "netbird: ") || !strings.Contains(got, "(not_found, HTTP 404)") || !strings.Contains(got, "route r1: NetBird refused the change") {
		t.Fatalf("each failure in a joined error is said in words: %q", got)
	}
}

func TestAT28_WordsSayWhyARealCallFailed(t *testing.T) {
	c, _ := inventoryServer(t, nil, nil)
	c.token = testToken("TEST ONLY wrong token")
	_, err := c.ReadInventory(context.Background())
	if got := Words(err); !strings.Contains(got, "NetBird did not accept the token in netbird_token_file") || !strings.HasSuffix(got, "(unauthorized, HTTP 401)") || strings.Contains(got, "TEST ONLY wrong token") {
		t.Fatalf("a refused token = %q", got)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	down, err := New(Config{BaseURL: "http://" + addr + "/api", DeploymentID: "TEST ONLY", Token: testToken("TEST ONLY synthetic token"), Bindings: NewMemoryBindingStore(), AllowInsecureHTTP: true, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	_, err = down.ReadInventory(context.Background())
	if got := Words(err); !strings.Contains(got, "no answer came from the NetBird management server at netbird_url") || strings.Contains(got, addr) {
		t.Fatalf("a server that does not answer = %q", got)
	}

	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(busy.Close)
	slow, err := New(Config{BaseURL: busy.URL + "/api", DeploymentID: "TEST ONLY", Token: testToken("TEST ONLY synthetic token"), Bindings: NewMemoryBindingStore(), AllowInsecureHTTP: true, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	_, err = slow.ReadInventory(context.Background())
	if got := Words(err); !strings.Contains(got, "wait 120 seconds and run the command again (rate_limited, HTTP 429)") {
		t.Fatalf("a server that asks to slow down = %q", got)
	}
}

// Test17_1_OutOfTimeLeavesOtherErrorsAlone checks that only the context's own
// error is put in words: a driver error that wraps it is the database's, and
// says so through db.StatementWordsIn, and any other error is returned as it
// is. The words name what the call waited on and never let the context's
// error be taken for a database statement.
func Test17_1_OutOfTimeLeavesOtherErrorsAlone(t *testing.T) {
	const role = "fvpn_control"
	wrapped := fmt.Errorf("TEST ONLY driver: %w", context.DeadlineExceeded)
	nb := &Error{Kind: Unavailable}
	for _, err := range []error{nil, wrapped, nb, io.ErrUnexpectedEOF} {
		if got := OutOfTime(err, "NetBird"); got != err {
			t.Errorf("OutOfTime(%v) = %v, want it as it is", err, got)
		}
	}
	if got := db.StatementWordsIn(wrapped.Error(), wrapped, role); got != "TEST ONLY driver: the command's time ran out before the database answered" {
		t.Errorf("wrapped deadline said as %q", got)
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "the command's time ran out before NetBird or the database answered"},
		{context.Canceled, "the command was stopped before NetBird or the database answered"},
	} {
		got := OutOfTime(tc.err, "NetBird or the database")
		if got.Error() != tc.want {
			t.Errorf("OutOfTime(%v) = %q, want %q", tc.err, got, tc.want)
		}
		if !errors.Is(got, tc.err) {
			t.Errorf("OutOfTime(%v) lost the context's error", tc.err)
		}
		if words := db.StatementWordsIn(got.Error(), got, role); words != got.Error() {
			t.Errorf("OutOfTime(%v) taken for a database statement: %q", tc.err, words)
		}
		if errors.Is(got, context.DeadlineExceeded) == errors.Is(got, context.Canceled) {
			t.Errorf("OutOfTime(%v) matches both or neither context error", tc.err)
		}
	}
}
