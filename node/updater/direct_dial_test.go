package updater

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"testing"
)

// TestUPD_ReleaseClientIgnoresProxySettings proves that release, manifest and
// result requests connect to the checked address of the URL's own host. A
// proxy from HTTP_PROXY, HTTPS_PROXY or the caller's transport would move the
// dial to the proxy and skip the origin pin (D-046).
func TestUPD_ReleaseClientIgnoresProxySettings(t *testing.T) {
	// 192.0.2.1 is a documentation address. The dial below is replaced, so
	// nothing connects to it.
	proxyURL, err := url.Parse("http://192.0.2.1:3128")
	if err != nil {
		t.Fatal(err)
	}
	policy := urlPolicy{AllowedOrigins: []string{"https://releases.internal"}}
	bases := []struct {
		name string
		base *http.Client
	}{
		{"default client", nil},
		{"client without a transport", &http.Client{}},
		{"caller transport with a proxy", &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}},
	}
	for _, tc := range bases {
		t.Run(tc.name, func(t *testing.T) {
			c := clientWithDial(tc.base, policy)
			st, ok := c.Transport.(schemeDialTransport)
			if !ok {
				t.Fatalf("transport %T, want the pinned dial transport", c.Transport)
			}
			tr, ok := st.base.(*http.Transport)
			if !ok {
				t.Fatalf("inner transport %T, want *http.Transport", st.base)
			}
			if tr.Proxy != nil {
				t.Fatal("release client keeps a proxy; its dial would leave the pinned address")
			}
		})
	}

	oldLookup, oldDial := lookupIPs, dialContextFn
	t.Cleanup(func() {
		lookupIPs, dialContextFn = oldLookup, oldDial
	})
	lookupIPs = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.1.2.3")}, nil
	}
	var dialed []string
	dialContextFn = func(_ context.Context, _ string, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, errors.New("dial stopped")
	}
	c := clientWithDial(&http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}, policy)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://releases.internal/manifest.json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if len(dialed) != 1 || dialed[0] != "10.1.2.3:443" {
		t.Fatalf("release request dialed %q, want only the pinned 10.1.2.3:443; err %v", dialed, err)
	}

	dialed = nil
	sink := HTTPSink{URL: "https://releases.internal/res", AllowedOrigins: []string{"https://releases.internal"},
		Client: &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}}
	_, _, err = sink.Submit(context.Background(), []byte(`{}`))
	if len(dialed) != 1 || dialed[0] != "10.1.2.3:443" {
		t.Fatalf("result submit dialed %q, want only the pinned 10.1.2.3:443; err %v", dialed, err)
	}
}
