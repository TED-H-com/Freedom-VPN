package dns

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// authGate records the Basic pair of every request and answers 401 unless
// the pair is the one this resolver expects. The next handler is a rig.
type authGate struct {
	next     http.Handler
	user     string
	pass     string
	mu       sync.Mutex
	pairs    [][2]string
	accepted int
}

func (g *authGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, pass, ok := r.BasicAuth()
	g.mu.Lock()
	g.pairs = append(g.pairs, [2]string{user, pass})
	match := ok && user == g.user && pass == g.pass
	if match {
		g.accepted++
	}
	g.mu.Unlock()
	if !match {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	g.next.ServeHTTP(w, r)
}

func (g *authGate) seen() (pairs [][2]string, accepted int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([][2]string(nil), g.pairs...), g.accepted
}

type authedResolver struct {
	url  string
	dns  string
	gate *authGate
}

func newAuthedResolver(t *testing.T, user, pass string) *authedResolver {
	t.Helper()
	f := &rig{
		upstreams:  []string{"192.0.2.53"},
		bootstrap:  []string{"192.0.2.53"},
		fallback:   []string{},
		blocking:   "nxdomain",
		ttl:        60,
		protection: true,
		filtering:  true,
		filters:    1,
		answerMode: "normal",
	}
	gate := &authGate{next: f, user: user, pass: pass}
	srv := httptest.NewServer(gate)
	t.Cleanup(srv.Close)
	return &authedResolver{url: srv.URL, dns: startDNS(t, f.answer), gate: gate}
}

func TestApplyUsesEachTargetsOwnCredentials(t *testing.T) {
	const (
		userL = "admin-left"
		passL = "pw-left"
		userR = "admin-right"
		passR = "pw-right"
	)
	left := newAuthedResolver(t, userL, passL)
	right := newAuthedResolver(t, userR, passR)
	ap, err := New([]Target{
		{ID: "left", AdminURL: left.url, Username: userL, Password: passL, DNSAddr: left.dns},
		{ID: "right", AdminURL: right.url, Username: userR, Password: passR, DNSAddr: right.dns},
	})
	if err != nil {
		t.Fatal(err)
	}
	gen, doc, _ := testDoc(t, false, "192.0.2.54")
	if _, err := ap.Apply(context.Background(), gen, doc); err != nil {
		t.Fatal(err)
	}
	assertOwn := func(g *authGate, user, pass string) {
		t.Helper()
		pairs, accepted := g.seen()
		if len(pairs) < 1 || accepted < 1 {
			t.Fatalf("requests=%d accepted=%d", len(pairs), accepted)
		}
		for _, p := range pairs {
			if p[0] != user || p[1] != pass {
				t.Fatal("request carried a different pair")
			}
		}
	}
	assertOwn(left.gate, userL, passL)
	assertOwn(right.gate, userR, passR)

	// Both orders put each resolver's pair on the other target.
	checkSwapped := func(first, second *authedResolver, firstID, secondID, firstUser, firstPass, secondUser, secondPass string) {
		t.Helper()
		swapped, err := New([]Target{
			{ID: firstID, AdminURL: first.url, Username: secondUser, Password: secondPass, DNSAddr: first.dns},
			{ID: secondID, AdminURL: second.url, Username: firstUser, Password: firstPass, DNSAddr: second.dns},
		})
		if err != nil {
			t.Fatal(err)
		}
		firstBefore, firstAccepted := first.gate.seen()
		_, secondAccepted := second.gate.seen()
		_, err = swapped.Apply(context.Background(), gen, doc)
		if err == nil || !strings.Contains(err.Error(), "401") {
			t.Fatalf("swapped apply: %v", err)
		}
		firstAfter, firstAcceptedAfter := first.gate.seen()
		_, secondAcceptedAfter := second.gate.seen()
		if len(firstAfter) <= len(firstBefore) {
			t.Fatalf("%s requests %d -> %d", firstID, len(firstBefore), len(firstAfter))
		}
		for _, p := range firstAfter[len(firstBefore):] {
			if p[0] != secondUser || p[1] != secondPass {
				t.Fatal("request carried a different pair")
			}
		}
		if firstAcceptedAfter != firstAccepted || secondAcceptedAfter != secondAccepted {
			t.Fatalf("accepted %s %d->%d %s %d->%d", firstID, firstAccepted, firstAcceptedAfter, secondID, secondAccepted, secondAcceptedAfter)
		}
	}
	checkSwapped(left, right, "left", "right", userL, passL, userR, passR)
	checkSwapped(right, left, "right", "left", userR, passR, userL, passL)
}
