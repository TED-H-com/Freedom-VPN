package releases

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestUPD02_CheckStorageAcceptsAnyAnswerAndDownloadsNothing(t *testing.T) {
	for _, code := range []int{http.StatusOK, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusMovedPermanently} {
		var mu sync.Mutex
		var seen []string
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			seen = append(seen, r.Method+" "+r.URL.Path)
			mu.Unlock()
			if code == http.StatusMovedPermanently {
				w.Header().Set("Location", "/elsewhere")
			}
			w.WriteHeader(code)
		}))
		if e := CheckStorage(context.Background(), srv.URL, 5*time.Second, srv.Client()); e != nil {
			t.Fatalf("status %d: %v", code, e)
		}
		srv.Close()
		mu.Lock()
		if len(seen) != 1 || seen[0] != "HEAD /" {
			t.Fatalf("status %d: requests %v, want one HEAD of the root", code, seen)
		}
		mu.Unlock()
	}
}

// dialTo sends every dial to srv's listener, so the origin's host name is
// only what TLS checks the certificate against.
func dialTo(srv *httptest.Server, base *http.Transport) *http.Client {
	tr := base.Clone()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	return &http.Client{Transport: tr}
}

func TestUPD02_CheckStorageSaysWhyItCannotReachTheOrigin(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(srv.Close)
	untrusted := dialTo(srv, &http.Transport{})
	wrongName := dialTo(srv, srv.Client().Transport.(*http.Transport))

	stopped := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := stopped.URL
	stopped.Close()

	release := make(chan struct{})
	slow := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		// Returning on request cancellation could send an implicit 200
		// while CheckStorage is still closing the TLS connection.
		<-release
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) })

	lookup := func(addrs []string, err error) *http.Client {
		return &http.Client{Transport: storageTransport(time.Second, func(context.Context, string, string) ([]netip.Addr, error) {
			var out []netip.Addr
			for _, a := range addrs {
				out = append(out, netip.MustParseAddr(a))
			}
			return out, err
		})}
	}

	for _, c := range []struct {
		name    string
		origin  string
		timeout time.Duration
		client  *http.Client
		want    string
	}{
		{"untrusted", srv.URL, 5 * time.Second, untrusted, "the storage's TLS certificate is signed by an authority this host does not trust"},
		{"wrong name", "https://releases.example.net", 5 * time.Second, wrongName, "the storage's TLS certificate does not name the origin's host"},
		{"refused", closedURL, 5 * time.Second, &http.Client{Transport: &http.Transport{}}, "nothing accepts connections at the storage's address"},
		{"slow", slow.URL, 200 * time.Millisecond, slow.Client(), "the storage did not answer within 200ms"},
		{"documentation address", "https://releases.example.com", 5 * time.Second, lookup([]string{"192.0.2.10"}, nil), "the storage host name resolves to 192.0.2.10, which is not a public address, and the worker downloads release files only from public addresses"},
		{"private behind public", "https://releases.example.com", 5 * time.Second, lookup([]string{"8.8.8.8", "10.0.0.5"}, nil), "the storage host name resolves to 10.0.0.5, which is not a public address, and the worker downloads release files only from public addresses"},
		{"no answer", "https://releases.example.com", 5 * time.Second, lookup(nil, &net.DNSError{Err: "no such host", Name: "releases.example.com", IsNotFound: true}), "the storage host name did not resolve"},
		{"no addresses", "https://releases.example.com", 5 * time.Second, lookup(nil, nil), "the storage host name did not resolve"},
		{"plain http", "http://releases.example.com", 5 * time.Second, untrusted, "the origin is not an HTTPS origin"},
		{"with a path", "https://releases.example.com/files", 5 * time.Second, untrusted, "the origin is not an HTTPS origin"},
		{"no timeout", srv.URL, 0, untrusted, "the check needs a positive fetch timeout"},
		{"default dialer", srv.URL, 5 * time.Second, nil, "the storage host name resolves to 127.0.0.1, which is not a public address, and the worker downloads release files only from public addresses"},
	} {
		e := CheckStorage(context.Background(), c.origin, c.timeout, c.client)
		if e == nil || e.Error() != c.want {
			t.Fatalf("%s: got %v, want %q", c.name, e, c.want)
		}
	}
}

func TestSEC01_StorageDialRefusalsKeepTheirText(t *testing.T) {
	if got := (storageLookupError{err: errors.New("lookup detail")}).Error(); got != "storage DNS lookup failed" {
		t.Fatalf("lookup refusal says %q", got)
	}
	if got := (nonpublicError{addr: netip.MustParseAddr("10.0.0.5")}).Error(); got != "storage DNS resolved to a nonpublic address" {
		t.Fatalf("nonpublic refusal says %q", got)
	}
	if e := storageWords(errors.New("server said: secret detail"), time.Second); strings.Contains(e.Error(), "secret") {
		t.Fatalf("words echo the error text: %v", e)
	}
}
