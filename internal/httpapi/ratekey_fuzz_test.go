package httpapi

import (
	"net"
	"strings"
	"testing"
)

// FuzzAPI01_ForwardedHeaderCannotChooseAnUntrustedPeersKey feeds the
// rate-limit principal a TCP peer address and X-Forwarded-For values, as a
// client can send them. A peer outside the trusted proxy networks, or any
// peer when forwarded addresses are off, keeps its own key whatever the
// header says. A key is always a canonical IPv4 address or IPv6 /64, a key
// taken from the header is never a trusted hop, and the compatibility domain
// is the key's /24 or /48.
func FuzzAPI01_ForwardedHeaderCannotChooseAnUntrustedPeersKey(f *testing.F) {
	_, v4, _ := net.ParseCIDR("192.0.2.0/24")
	_, v6, _ := net.ParseCIDR("2001:db8:ffff::/48")
	trusted := []*net.IPNet{v4, v6}
	for _, seed := range []struct {
		peer, header string
		use          bool
	}{
		{"192.0.2.10:443", "198.51.100.7, 192.0.2.11", true},
		{"[2001:db8:ffff::1]:443", "2001:db8:1:2:3:4:5:6", true},
		{"198.51.100.20:5000", "203.0.113.9", true},
		{"192.0.2.10:443", "203.0.113.9\n198.51.100.1:80, [2001:db8::9]:1", true},
		{"[::ffff:192.0.2.10]:443", "unknown, 192.0.2.12", true},
		{"192.0.2.10:443", "198.51.100.7", false},
	} {
		f.Add(seed.peer, seed.header, seed.use)
	}
	f.Fuzz(func(t *testing.T, peer, header string, use bool) {
		forwarded := strings.Split(header, "\n")
		key, ok := requestRateKey(peer, forwarded, trusted, use)
		own, ownOK := connectionRateKey(peer)
		if !ownOK {
			if ok {
				t.Fatalf("key %q for unparseable peer %q", key, peer)
			}
			return
		}
		peerIP := net.ParseIP(own)
		if !use || !ipInNets(peerIP, trusted) {
			if !ok || key != own {
				t.Fatalf("peer %q (use %v) got key %q, %v; want its own %q", peer, use, key, ok, own)
			}
		}
		if !ok {
			return
		}
		ip := net.ParseIP(key)
		if ip == nil {
			t.Fatalf("key %q is not an address", key)
		}
		if canonical, _ := rateKeyFromIP(ip); canonical != key {
			t.Fatalf("key %q is not canonical (%q)", key, canonical)
		}
		if key != own && ipInNets(ip, trusted) {
			t.Fatalf("header %q chose trusted hop %q", header, key)
		}
		// The compatibility domain always reads the header through the
		// trusted proxies, whatever the listener's own setting.
		if use {
			checkCompatibilityDomain(t, peer, forwarded, trusted, ip)
		} else if through, ok := requestRateKey(peer, forwarded, trusted, true); ok {
			checkCompatibilityDomain(t, peer, forwarded, trusted, net.ParseIP(through))
		}
	})
}

// checkCompatibilityDomain fails t unless the compatibility domain of the
// request is the canonical /24 or /48 holding key.
func checkCompatibilityDomain(t *testing.T, peer string, forwarded []string, trusted []*net.IPNet, key net.IP) {
	t.Helper()
	domain, ok := compatibilityDomain(peer, forwarded, trusted)
	bits := 48
	if key.To4() != nil {
		bits = 24
	}
	_, n, err := net.ParseCIDR(domain)
	if !ok || err != nil || n.String() != domain || !n.Contains(key) {
		t.Fatalf("compatibility domain %q, %v for key %s", domain, ok, key)
	}
	if ones, _ := n.Mask.Size(); ones != bits {
		t.Fatalf("compatibility domain %q for key %s is not a /%d", domain, key, bits)
	}
}
