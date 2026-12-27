package dnsrelay

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/dnspolicy"
	"golang.org/x/net/dns/dnsmessage"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The DNS and admin backends run on loopback. Exercise packet framing,
// AdGuard authorization and fallback from a truncated UDP reply to TCP.
func dnsBackend(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { l.Close() })
	addr := l.Addr().String()
	pc, err := net.ListenPacket("udp4", addr)
	must(t, err)
	t.Cleanup(func() { pc.Close() })
	go func() {
		var b [512]byte
		for {
			n, from, err := pc.ReadFrom(b[:])
			if err != nil {
				return
			}
			if n < 12 {
				continue
			}
			b[2] |= 0x82
			_, _ = pc.WriteTo(b[:n], from)
		}
	}()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			q := readFrame(c, 512)
			if len(q) >= 12 {
				q[2] |= 0x80
				q[7] = 1
				b := append(q, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 10, 0, 4, 192, 0, 2, 1)
				_, _ = c.Write(frame(b))
			}
			c.Close()
		}
	}()
	return addr
}

func freeListener(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	return l
}

type pair struct {
	central, exit map[string]string
	hits          atomic.Int32
}

func (p *pair) setup(t *testing.T) {
	t.Helper()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.hits.Add(1)
		u, pw, _ := r.BasicAuth()
		if u != "test" || pw != "only" || r.Header.Get("Cookie") != "" {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/control/dns_info" {
			http.Redirect(w, r, "/unapproved", http.StatusFound)
			return
		}
		b, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(api.Close)
	dir := t.TempDir()
	write := func(path, kind string, der []byte) string {
		file := filepath.Join(dir, path)
		must(t, os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0600))
		return file
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, pub, key)
	must(t, err)
	caFile := write("ca.pem", "CERTIFICATE", der)
	relay := freeListener(t)
	defer relay.Close()
	relayAddr := relay.Addr().String()
	role := func(i int64, name, peer string, usage x509.ExtKeyUsage) map[string]string {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		must(t, err)
		leaf := &x509.Certificate{SerialNumber: big.NewInt(i), NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, DNSNames: []string{name + ".example.com"}, ExtKeyUsage: []x509.ExtKeyUsage{usage}}
		cert, err := x509.CreateCertificate(rand.Reader, leaf, ca, pub, key)
		must(t, err)
		pk, err := x509.MarshalPKCS8PrivateKey(priv)
		must(t, err)
		return map[string]string{"role": name, "relay_addr": relayAddr, "peer_name": peer + ".example.com", "ca_file": caFile, "cert_file": write(name+".pem", "CERTIFICATE", cert), "key_file": write(name+".key", "PRIVATE KEY", pk)}
	}
	p.central = role(2, "central", "exit", x509.ExtKeyUsageServerAuth)
	p.central["exit_ip"] = "127.0.0.1"
	p.central["admin_addr"] = api.Listener.Addr().String()
	p.central["dns_addr"] = dnsBackend(t)
	p.exit = role(3, "exit", "central", x509.ExtKeyUsageClientAuth)
	admin := freeListener(t)
	defer admin.Close()
	dns := freeListener(t)
	defer dns.Close()
	p.exit["admin_addr"] = admin.Addr().String()
	p.exit["dns_addr"] = dns.Addr().String()
}

func configFile(t *testing.T, c map[string]string) string {
	t.Helper()
	b, err := json.Marshal(c)
	must(t, err)
	file := filepath.Join(t.TempDir(), "config.json")
	must(t, os.WriteFile(file, b, 0600))
	return file
}

func waitForRelay(t *testing.T, addr string) {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		c, err := net.DialTimeout("tcp4", addr, time.Second)
		if err == nil {
			c.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("listener never opened")
}

func startRelay(t *testing.T, c map[string]string) *Relay {
	t.Helper()
	r, err := Load(configFile(t, c))
	must(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	finished := make(chan error, 1)
	go func() { finished <- r.Run(ctx) }()
	t.Cleanup(func() { cancel(); must(t, <-finished) })
	waitForRelay(t, r.listen)
	return r
}

func (p *pair) verify(t *testing.T) {
	t.Helper()
	body := bytes.Repeat([]byte(" "), 64<<10)
	body = append(body, '{', '}')
	client := http.Client{Timeout: 6 * time.Second}
	defer client.CloseIdleConnections()
	for _, tc := range []struct {
		path, verb string
		want       int
	}{
		{"/control/dns_info", "GET", 502},
		{"/control/querylog/config/update", "PUT", 200},
		{"/control/filtering/set_rules", "POST", 200},
		{"/control/querylog", "GET", 404},
		{"/control/dns_info?next=other", "GET", 404},
		{"/dns/tcp", "POST", 404},
	} {
		var data []byte
		if tc.verb != "GET" {
			data = body
		}
		req, err := http.NewRequestWithContext(t.Context(), tc.verb, "http://"+p.exit["admin_addr"]+tc.path, bytes.NewReader(data))
		must(t, err)
		req.Header.Set("Cookie", "ignored=yes")
		req.Header.Set("Content-Type", "application/json")
		req.SetBasicAuth("test", "only")
		resp, err := client.Do(req)
		must(t, err)
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		must(t, err)
		if resp.StatusCode != tc.want || tc.want == 200 && !bytes.Equal(b, body) || resp.Header.Get("Location") != "" {
			t.Fatalf("%s: unexpected status %d or altered response", tc.path, resp.StatusCode)
		}
	}
	if p.hits.Load() != 3 {
		t.Fatal("unexpected admin calls")
	}
	resp, err := dnspolicy.NewDNSClient(4*time.Second).Query(t.Context(), p.exit["dns_addr"], "policy.example.com", dnsmessage.TypeA)
	must(t, err)
	if resp.Truncated || len(resp.Answers) != 1 || resp.Answers[0].IP.String() != "192.0.2.1" {
		t.Fatal("wrong DNS fallback result")
	}
}

func TestDNSPolicyRelay(t *testing.T) {
	var p pair
	p.setup(t)
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	central := startRelay(t, p.central)
	exit := startRelay(t, p.exit)
	p.verify(t)
	if _, err := Load(p.exit["key_file"]); err == nil {
		t.Fatal("accepted key as configuration")
	}
	tlsConfig := exit.transport.TLSClientConfig.Clone()
	tlsConfig.Certificates = nil
	if empty := unauthenticated(t, central.listen, tlsConfig); !empty {
		t.Fatal("no client identity required")
	}
	wrongName := exit.transport.TLSClientConfig.Clone()
	wrongName.ServerName = "other.example.com"
	if !unauthenticated(t, central.listen, wrongName) {
		t.Fatal("wrong server accepted")
	}
	if p.hits.Load() != 3 {
		t.Fatal("unauthorized call forwarded")
	}
}

func unauthenticated(t *testing.T, addr string, cfg *tls.Config) bool {
	t.Helper()
	tr := &http.Transport{TLSClientConfig: cfg}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 4 * time.Second}
	result, err := client.Get("https://" + addr + "/control/dns_info")
	if err != nil {
		return true
	}
	result.Body.Close()
	return false
}

func TestDNSRelayRestrictions(t *testing.T) {
	var p pair
	p.setup(t)
	for field, v := range map[string]string{"dns_addr": "192.0.2.1:53", "admin_addr": "0.0.0.0:8080", "relay_addr": "example.com:443", "role": "proxy", "peer_name": "*", "unknown": "extra"} {
		old := p.exit[field]
		p.exit[field] = v
		if _, err := Load(configFile(t, p.exit)); err == nil || strings.Contains(err.Error(), v) {
			t.Fatalf("%s: expected sanitized rejection", field)
		}
		if old == "" {
			delete(p.exit, field)
		} else {
			p.exit[field] = old
		}
	}
	for _, field := range []string{"exit_ip", "peer_name"} {
		t.Run(field, func(t *testing.T) {
			var trial pair
			trial.setup(t)
			trial.central[field] = map[string]string{"exit_ip": "192.0.2.1", "peer_name": "other.example.com"}[field]
			startRelay(t, trial.central)
			exit := startRelay(t, trial.exit)
			if !unauthenticated(t, trial.exit["relay_addr"], exit.transport.TLSClientConfig) {
				t.Fatalf("accepted wrong %s", field)
			}
		})
	}
	must(t, os.Chmod(p.exit["key_file"], 0644))
	if _, err := Load(configFile(t, p.exit)); err == nil {
		t.Fatal("accepted readable private key")
	}
}

func TestDNSRelayWireResponse(t *testing.T) {
	r := &Relay{central: true, dns: dnsBackend(t)}
	q, err := (&dnsmessage.Message{
		Header:    dnsmessage.Header{ID: 27, RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName("policy.example.com."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
	}).Pack()
	must(t, err)
	verified := canonicalQuestion(q)
	if !bytes.Equal(verified, q) || &verified[0] == &q[0] {
		t.Fatal("expected an independently serialized wire question")
	}
	for _, tc := range []struct {
		body []byte
		want int
	}{
		{q, http.StatusOK},
		{append(bytes.Clone(q), 0), http.StatusBadRequest},
		{q[:len(q)-1], http.StatusBadRequest},
	} {
		req := httptest.NewRequest(http.MethodPost, "/dns/udp", bytes.NewReader(tc.body))
		req.Header.Set("Content-Type", dnsType)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		h := w.Header()
		if w.Code != tc.want || h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
			t.Fatalf("unexpected probe status or headers: %d %v", w.Code, h)
		}
		if tc.want != http.StatusOK {
			if w.Body.Len() != 0 {
				t.Fatal("invalid input returned a response body")
			}
			continue
		}
		want := bytes.Clone(q)
		want[2] |= 0x82
		if h.Get("Content-Type") != dnsType || h.Get("Content-Disposition") != "attachment" || !bytes.Equal(w.Body.Bytes(), want) {
			t.Fatal("missing binary response headers or changed DNS reply")
		}
	}
}
