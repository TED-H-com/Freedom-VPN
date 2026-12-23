package dns

import (
	"net/http"
	"testing"
	"time"
)

func TestReviewD061_AdminClientIgnoresProxySettings(t *testing.T) {
	// The admin client sends each resolver's Basic credentials. A proxy from
	// HTTP_PROXY or HTTPS_PROXY would receive them for a non-loopback admin
	// URL, so the client connects directly, as the control client does.
	// SIGHUP rebuilds the applier through this same constructor.
	c := newHTTPClient()
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("admin client transport %T, want its own *http.Transport", c.Transport)
	}
	if tr.Proxy != nil {
		t.Fatal("admin client keeps the environment proxy; credentials could go through it")
	}
	if c.Timeout != 10*time.Second || c.CheckRedirect == nil {
		t.Fatalf("admin client lost its timeout or redirect refusal: timeout %v redirect %t", c.Timeout, c.CheckRedirect != nil)
	}
	applier, err := New([]Target{{ID: "lab", AdminURL: "https://resolver.example:3000", DNSAddr: "192.0.2.53:53"}})
	if err != nil {
		t.Fatal(err)
	}
	if atr, ok := applier.http.Transport.(*http.Transport); !ok || atr.Proxy != nil {
		t.Fatalf("applier admin client transport %T keeps a proxy", applier.http.Transport)
	}
}
