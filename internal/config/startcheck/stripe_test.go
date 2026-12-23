package startcheck

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
)

const stripeTestKey = "TEST-ONLY-synthetic-stripe-key"

// stripeFake serves Stripe prices over TLS on a loopback port to the TEST
// ONLY key, answers status for every request when it is set, and records each
// request, so a test can show the check only reads.
type stripeFake struct {
	server *httptest.Server
	mu     sync.Mutex
	seen   []string
	status int
	live   bool
}

func newStripeFake(t *testing.T) *stripeFake {
	t.Helper()
	f := &stripeFake{}
	f.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.seen = append(f.seen, r.Method+" "+r.URL.Path)
		status, live := f.status, f.live
		f.mu.Unlock()
		id := strings.TrimPrefix(r.URL.Path, "/v1/prices/")
		switch {
		case status != 0:
			http.Error(w, `{"error":{"message":"TEST ONLY detail Stripe sent"}}`, status)
		case r.Header.Get("Authorization") != "Bearer "+stripeTestKey:
			http.Error(w, `{"error":{"type":"invalid_request_error"}}`, http.StatusUnauthorized)
		case r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/v1/prices/"):
			w.WriteHeader(http.StatusMethodNotAllowed)
		case id == "test-price-month":
			fmt.Fprintf(w, `{"id":%q,"active":true,"billing_scheme":"per_unit","currency":"twd","livemode":%t,"type":"recurring","unit_amount":15000,"recurring":{"interval":"month","interval_count":1,"usage_type":"licensed"}}`, id, live)
		case id == "test-price-archived":
			fmt.Fprintf(w, `{"id":%q,"active":false,"billing_scheme":"per_unit","currency":"twd","livemode":%t,"type":"recurring","unit_amount":15000,"recurring":{"interval":"month","interval_count":1,"usage_type":"licensed"}}`, id, live)
		default:
			http.Error(w, `{"error":{"code":"resource_missing"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *stripeFake) set(status int, live bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.live, f.seen = status, live, nil
}

func (f *stripeFake) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.seen...)
}

// toFake sends what is addressed to Stripe's API host to the fake instead,
// through base, which decides which certificates are trusted.
type toFake struct {
	base http.RoundTripper
	host string
}

func (t toFake) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "api.stripe.com" {
		return nil, fmt.Errorf("unexpected host %s", r.URL.Host)
	}
	r = r.Clone(r.Context())
	r.URL.Host, r.Host = t.host, t.host
	return t.base.RoundTrip(r)
}

func (f *stripeFake) client(t *testing.T, trusted bool) *http.Client {
	t.Helper()
	u, err := url.Parse(f.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	base := f.server.Client().Transport
	if !trusted {
		base = http.DefaultTransport.(*http.Transport).Clone()
	}
	return &http.Client{Transport: toFake{base: base, host: u.Host}}
}

func stripeLines(t *testing.T, r Result) string {
	t.Helper()
	var out bytes.Buffer
	if _, err := Write(&out, "fvpn-control", []Result{r}, ""); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestBILL01_StripeCheckReadsEachPriceAndSaysWhyNot checks that the Stripe
// check reads each configured price once with a GET and the key in
// api_key_file, passes when a checkout can sell them all, names each price a
// checkout cannot sell by its place, says in words why Stripe refused the key,
// answered from the other mode or did not answer, skips a members file or
// Stripe file that failed its own check, never prints the key or what Stripe
// sent, and says that the program still starts and what fails meanwhile.
func TestBILL01_StripeCheckReadsEachPriceAndSaysWhyNot(t *testing.T) {
	fake := newStripeFake(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	key, webhook, wrong := write("api-key", stripeTestKey+"\n"), write("webhook", "TEST-ONLY-webhook-secret"), write("wrong-key", "TEST-ONLY-revoked-key")
	test := false
	members := func(keyFile string, ids ...string) *config.Members {
		return &config.Members{APIKeyFile: keyFile, WebhookSecretFiles: []string{webhook}, LiveMode: &test, PriceIDs: ids, PortalTTLSeconds: 60}
	}
	const later = "TEST ONLY billing waits"
	ctx := context.Background()

	r := Stripe(ctx, "members_config_file", members(key, "test-price-month"), fake.client(t, true), later)
	if out := stripeLines(t, r); out != "fvpn-control configuration check\nok    Stripe (members_config_file)\nAll 1 checks passed.\n" {
		t.Fatalf("sellable price:\n%s", out)
	}
	if got := fake.requests(); !slices.Equal(got, []string{"GET /v1/prices/test-price-month"}) {
		t.Fatalf("requests = %v", got)
	}

	fake.set(0, false)
	r = Stripe(ctx, "members_config_file", members(key, "test-price-month", "test-price-archived", "test-price-gone"), fake.client(t, true), later)
	want := "fvpn-control configuration check\n" +
		"FAIL  Stripe (members_config_file): price_ids[1] is archived in Stripe, so a checkout cannot sell it; price_ids[2] is not a price Stripe has for the key in api_key_file, so it may belong to the other mode or to another account\n" +
		"1 of 1 checks failed; fvpn-control starts, but until it passes, " + StripePriceLater + ".\n"
	if out := stripeLines(t, r); out != want || r.Later != StripePriceLater {
		t.Fatalf("prices a checkout cannot sell (later %q):\n%s\nwant\n%s", r.Later, out, want)
	}
	if got := fake.requests(); len(got) != 3 {
		t.Fatalf("requests = %v, want one read of each price", got)
	}

	for name, tc := range map[string]struct {
		status  int
		live    bool
		keyFile string
		trusted bool
		want    string
	}{
		"refused key": {keyFile: wrong, trusted: true, want: "Stripe did not accept the API key in api_key_file; it may have been deleted or replaced in the Stripe Dashboard, so write the account's current key to that file (HTTP 401)"},
		"restricted":  {status: http.StatusForbidden, keyFile: key, trusted: true, want: "Stripe accepted the API key in api_key_file but refused this request; a restricted key needs permission for what the command reads (HTTP 403)"},
		"other mode":  {live: true, keyFile: key, trusted: true, want: "Stripe answered with live-mode objects, but live_mode is false in the members configuration"},
		"untrusted":   {keyFile: key, want: "no answer came from Stripe; check that this host can reach api.stripe.com over HTTPS and trusts its certificate (no answer)"},
	} {
		fake.set(tc.status, tc.live)
		r := Stripe(ctx, "members_config_file", members(tc.keyFile, "test-price-month", "test-price-archived"), fake.client(t, tc.trusted), later)
		out := stripeLines(t, r)
		if !strings.Contains(out, "\nFAIL  Stripe (members_config_file): "+tc.want) || !strings.HasSuffix(out, "\n1 of 1 checks failed; fvpn-control starts, but until it passes, "+later+".\n") || r.Later != later {
			t.Fatalf("%s:\n%s", name, out)
		}
		for _, secret := range []string{stripeTestKey, "TEST-ONLY-revoked-key", "TEST ONLY detail"} {
			if strings.Contains(out, secret) {
				t.Fatalf("%s printed %q:\n%s", name, secret, out)
			}
		}
		if got := fake.requests(); len(got) > 1 {
			t.Fatalf("%s: requests = %v, want the reads to stop at the first", name, got)
		}
	}

	fake.set(0, false)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if r := Stripe(cancelled, "members_config_file", members(key, "test-price-month"), fake.client(t, true), later); r.Err == nil || r.Err.Error() != "the check was stopped before Stripe answered" || r.Later != later {
		t.Fatalf("cancelled check: %+v", r)
	}

	noMode := members(key, "test-price-month")
	noMode.LiveMode = nil
	badWebhook := members(key, "test-price-month")
	badWebhook.WebhookSecretFiles = []string{filepath.Join(dir, "absent")}
	fake.set(0, false)
	for _, tc := range []struct {
		m    *config.Members
		want string
	}{
		{nil, "members_config_file did not pass its check"},
		{members(filepath.Join(dir, "absent"), "test-price-month"), "api_key_file in members_config_file did not pass its check"},
		{noMode, "members_config_file did not pass its check"},
		{badWebhook, "webhook_secret_files in members_config_file did not pass its check"},
	} {
		if r := Stripe(ctx, "members_config_file", tc.m, fake.client(t, true), later); r.Skip != tc.want || r.Err != nil || r.Later != "" {
			t.Fatalf("skip: %+v, want %q", r, tc.want)
		}
	}
	if got := fake.requests(); len(got) != 0 {
		t.Fatalf("skipped checks reached Stripe: %v", got)
	}
}
