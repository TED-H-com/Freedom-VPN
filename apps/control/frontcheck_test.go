package control

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// frontPKI is a root, an intermediate and a leaf for one host name, issued
// around base so tests choose the clock instead of depending on today.
type frontPKI struct {
	roots *x509.CertPool
	chain tls.Certificate
}

func issueFrontChain(t *testing.T, host string, base time.Time, leafDays, intermediateDays int) frontPKI {
	t.Helper()
	newKey := func() *ecdsa.PrivateKey {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	day := 24 * time.Hour
	rootKey, intermediateKey, leafKey := newKey(), newKey(), newKey()
	root := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: base.Add(-2 * day), NotAfter: base.Add(400 * day), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	rootDER, err := x509.CreateCertificate(rand.Reader, root, root, &rootKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, _ = x509.ParseCertificate(rootDER)
	intermediate := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: base.Add(-2 * day), NotAfter: base.Add(time.Duration(intermediateDays) * day), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	intermediateDER, err := x509.CreateCertificate(rand.Reader, intermediate, root, &intermediateKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	intermediate, _ = x509.ParseCertificate(intermediateDER)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(3), NotBefore: base.Add(-day), NotAfter: base.Add(time.Duration(leafDays) * day), DNSNames: []string{host}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, intermediate, &leafKey.PublicKey, intermediateKey)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	return frontPKI{roots: roots, chain: tls.Certificate{Certificate: [][]byte{leafDER, intermediateDER}, PrivateKey: leafKey}}
}

// testFront is a TLS listener standing in for the HTTPS front. It counts the
// handshakes it completed and the application bytes each client sent after.
type testFront struct {
	listener   net.Listener
	handshakes atomic.Int64
	received   chan int64
}

func startTestFront(t *testing.T, chain tls.Certificate) *testFront {
	t.Helper()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{chain}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	front := &testFront{listener: listener, received: make(chan int64, 64)}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				if conn.(*tls.Conn).Handshake() != nil {
					return
				}
				front.handshakes.Add(1)
				n, _ := io.Copy(io.Discard, conn)
				front.received <- n
			}()
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	return front
}

// testFrontCheck points a check for host at the test front's address.
func testFrontCheck(t *testing.T, host string, front *testFront, roots *x509.CertPool, now time.Time) (*frontCheck, *prometheus.Registry) {
	t.Helper()
	registry := prometheus.NewRegistry()
	check, err := newFrontCheck("https://"+host, time.Hour, registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	if check.host != host || check.address != host+":443" {
		t.Fatalf("check for %q dials %q", check.host, check.address)
	}
	address := front.listener.Addr().String()
	check.dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	check.roots = roots
	check.now = func() time.Time { return now }
	return check, registry
}

// frontValues gathers both gauges as metric name to the sample for host;
// a gauge with no sample for host is absent from the map.
func frontValues(t *testing.T, registry *prometheus.Registry, host string) map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	for _, family := range families {
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "host" && label.GetValue() == host {
					values[family.GetName()] = metric.GetGauge().GetValue()
				}
			}
		}
	}
	return values
}

func TestAPI01_FrontCheckRecordsAVerifiedChain(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	pki := issueFrontChain(t, "vpn.example.com", base, 90, 30)
	front := startTestFront(t, pki.chain)
	check, registry := testFrontCheck(t, "vpn.example.com", front, pki.roots, base)
	if err := check.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := frontValues(t, registry, "vpn.example.com")
	want := map[string]float64{frontCheckMetric: 1, frontCertificateMetric: float64(base.Add(30 * 24 * time.Hour).Unix())}
	if len(got) != 2 || got[frontCheckMetric] != want[frontCheckMetric] || got[frontCertificateMetric] != want[frontCertificateMetric] {
		t.Fatalf("gauges = %v, want %v (the earliest NotAfter is the intermediate's)", got, want)
	}
	select {
	case n := <-front.received:
		if n != 0 {
			t.Fatalf("the check sent %d application bytes to the front, want none", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the check did not close its connection")
	}
}

func TestAPI01_FrontCheckRecordsTheExpiryOfAChainThatFailsVerification(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	for name, tc := range map[string]struct {
		issuedFor string
		roots     func(frontPKI) *x509.CertPool
		now       time.Time
		want      time.Time
		reason    string
	}{
		"expired leaf":   {issuedFor: "vpn.example.com", now: base.Add(100 * day), want: base.Add(90 * day), reason: "expired"},
		"wrong host":     {issuedFor: "other.example.com", now: base, want: base.Add(90 * day), reason: "hostname"},
		"untrusted root": {issuedFor: "vpn.example.com", roots: func(frontPKI) *x509.CertPool { return x509.NewCertPool() }, now: base, want: base.Add(90 * day), reason: "unknown_authority"},
	} {
		t.Run(name, func(t *testing.T) {
			pki := issueFrontChain(t, tc.issuedFor, base, 90, 120)
			roots := pki.roots
			if tc.roots != nil {
				roots = tc.roots(pki)
			}
			front := startTestFront(t, pki.chain)
			check, registry := testFrontCheck(t, "vpn.example.com", front, roots, tc.now)
			err := check.check(t.Context())
			if err == nil || !strings.Contains(err.Error(), "TLS handshake with vpn.example.com:443") {
				t.Fatalf("error = %v, want a failed handshake naming the origin", err)
			}
			got := frontValues(t, registry, "vpn.example.com")
			if len(got) != 2 || got[frontCheckMetric] != 0 || got[frontCertificateMetric] != float64(tc.want.Unix()) {
				t.Fatalf("gauges = %v, want success 0 and the served expiry %d", got, tc.want.Unix())
			}
			if reason := frontFailureReason(err); reason != tc.reason {
				t.Fatalf("reason = %q, want %q for %v", reason, tc.reason, err)
			}
		})
	}
}

func TestAPI01_FrontCheckKeepsTheLastExpiryWhenTheFrontIsDown(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	pki := issueFrontChain(t, "vpn.example.com", base, 90, 30)
	front := startTestFront(t, pki.chain)
	check, registry := testFrontCheck(t, "vpn.example.com", front, pki.roots, base)
	if err := check.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	_ = front.listener.Close()
	err := check.check(t.Context())
	if err == nil || !strings.Contains(err.Error(), "connect to vpn.example.com:443") || frontFailureReason(err) != "connect" {
		t.Fatalf("error = %v, want a failed connection naming the origin", err)
	}
	got := frontValues(t, registry, "vpn.example.com")
	if got[frontCheckMetric] != 0 || got[frontCertificateMetric] != float64(base.Add(30*24*time.Hour).Unix()) {
		t.Fatalf("gauges = %v, want success 0 and the last expiry kept", got)
	}

	never, neverRegistry := testFrontCheck(t, "vpn.example.com", front, pki.roots, base)
	if err := never.check(t.Context()); err == nil {
		t.Fatal("a check against a closed front succeeded")
	}
	got = frontValues(t, neverRegistry, "vpn.example.com")
	if _, present := got[frontCertificateMetric]; present || len(got) != 1 || got[frontCheckMetric] != 0 {
		t.Fatalf("gauges = %v, want only success 0 before any certificate was seen", got)
	}
}

// countingLog counts the front check's log lines by message.
type countingLog struct {
	slog.Handler
	mu    *sync.Mutex
	lines map[string]int
}

func (h countingLog) Handle(_ context.Context, record slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lines[record.Message]++
	return nil
}

func (h countingLog) count(message string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lines[message]
}

func TestAPI01_FrontCheckRunsAtOnceThenOnItsIntervalAndStops(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	pki := issueFrontChain(t, "vpn.example.com", base, 90, 30)
	front := startTestFront(t, pki.chain)
	check, _ := testFrontCheck(t, "vpn.example.com", front, pki.roots, base)
	logs := countingLog{Handler: slog.NewTextHandler(io.Discard, nil), mu: &sync.Mutex{}, lines: map[string]int{}}
	check.logger = slog.New(logs)
	check.interval = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- check.run(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for front.handshakes.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("only %d checks ran", front.handshakes.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := logs.count("public origin TLS check passed"); n != 1 {
		t.Fatalf("logged %d passes for repeated successes, want one", n)
	}
	_ = front.listener.Close()
	deadline = time.Now().Add(5 * time.Second)
	for logs.count("public origin TLS check failed") < 2 {
		if time.Now().After(deadline) {
			t.Fatal("failed checks were not logged")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v after its context ended, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop when its context ended")
	}
}

func TestAPI01_FrontCheckRunnerIsOffUnlessConfigured(t *testing.T) {
	registry := prometheus.NewRegistry()
	run, err := frontCheckRunner("https://vpn.example.com", nil, registry, nil)
	if err != nil || run != nil {
		t.Fatalf("runner = %v, %v, want none when the setting is absent", run != nil, err)
	}
	if families, _ := registry.Gather(); len(families) != 0 {
		t.Fatalf("an unset check registered %d metrics", len(families))
	}
	seconds := 300
	for _, origin := range []string{"http://vpn.example.com", "https://", "::", "https://%ff.example.com", "https://b\u00fccher.example", "https://vpn%20example.com"} {
		if _, err := frontCheckRunner(origin, &seconds, prometheus.NewRegistry(), nil); err == nil || !strings.Contains(err.Error(), "public_origin") {
			t.Fatalf("origin %q: error %v, want one naming public_origin", origin, err)
		}
	}
	run, err = frontCheckRunner("https://vpn.example.com:8443", &seconds, registry, nil)
	if err != nil || run == nil {
		t.Fatalf("runner = %v, %v, want one when the setting is present", run != nil, err)
	}
	if _, err := frontCheckRunner("https://vpn.example.com", &seconds, registry, nil); err == nil {
		t.Fatal("registering the check twice must fail rather than replace it")
	}
	if _, err := newFrontCheck("https://vpn.example.com", 0, prometheus.NewRegistry(), nil); err == nil {
		t.Fatal("a zero interval was accepted")
	}
	check, err := newFrontCheck("https://vpn.example.com:8443", time.Hour, prometheus.NewRegistry(), nil)
	if err != nil || check.address != "vpn.example.com:8443" || check.host != "vpn.example.com" {
		t.Fatalf("check = %+v, %v, want the origin's own port", check, err)
	}
}

// Through Servers and Run: with the setting present, control checks the front
// at public_origin on its own and exports both gauges on the metrics listener.
// The test front's certificate is not in the system roots, so success is 0.
func TestAPI01_ControlExportsTheFrontCheckOnItsMetricsListener(t *testing.T) {
	c, _ := metricsConfig(t)
	pair, err := tls.LoadX509KeyPair(c.TLSCertificateFile, c.TLSKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	served, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	front := startTestFront(t, pair)
	c.PublicOrigin = "https://" + front.listener.Addr().String()
	seconds := 300
	c.PublicOriginTLSCheckSeconds = &seconds
	logs := listenerLog{Handler: slog.NewTextHandler(io.Discard, nil), bound: make(chan boundListener, 3)}
	app, err := Servers(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Browser: &auth.Browser{}, Metrics: prometheus.NewRegistry(), Logger: slog.New(logs)}, Domain{Name: "TEST-front", Build: func(context.Context, Dependencies) (Built, error) { return Built{}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, app) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("control did not stop")
		}
	})
	var metricsAddress string
	for metricsAddress == "" {
		select {
		case bound := <-logs.bound:
			if bound.name == "metrics" {
				metricsAddress = bound.address
			}
		case <-time.After(5 * time.Second):
			t.Fatal("metrics listener did not start")
		}
	}
	host := `{host="127.0.0.1"}`
	deadline := time.Now().Add(10 * time.Second)
	for {
		values := scrapeFront(t, "http://"+metricsAddress+"/metrics", host)
		success, haveSuccess := values[frontCheckMetric]
		notAfter, haveNotAfter := values[frontCertificateMetric]
		if haveSuccess && haveNotAfter {
			if success != 0 || notAfter != float64(served.NotAfter.Unix()) {
				t.Fatalf("success %v, not_after %v; want 0 and %d", success, notAfter, served.NotAfter.Unix())
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("front check gauges missing from the metrics listener: %v", values)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// scrapeFront reads the metrics listener and returns the front check samples
// whose label set is labels, by metric name.
func scrapeFront(t *testing.T, address, labels string) map[string]float64 {
	t.Helper()
	response, err := (&http.Client{Timeout: time.Second}).Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	for _, line := range strings.Split(string(body), "\n") {
		for _, name := range []string{frontCheckMetric, frontCertificateMetric} {
			value, ok := strings.CutPrefix(line, name+labels+" ")
			if !ok {
				continue
			}
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatal(line, err)
			}
			values[name] = parsed
		}
	}
	return values
}

// A front that also sends a certificate no browser needs, here an expired one
// and its own root, is judged by the chain that verified, so success stays 1
// with the expiry members actually depend on.
func TestAPI01_FrontCheckReadsTheVerifiedChainNotEveryCertificateServed(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	pki := issueFrontChain(t, "vpn.example.com", base, 90, 30)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	stale := &x509.Certificate{SerialNumber: big.NewInt(9), NotBefore: base.Add(-10 * day), NotAfter: base.Add(-5 * day), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	staleDER, err := x509.CreateCertificate(rand.Reader, stale, stale, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pki.chain.Certificate = append(pki.chain.Certificate, staleDER)
	front := startTestFront(t, pki.chain)
	check, registry := testFrontCheck(t, "vpn.example.com", front, pki.roots, base)
	if err := check.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := frontValues(t, registry, "vpn.example.com")
	if got[frontCheckMetric] != 1 || got[frontCertificateMetric] != float64(base.Add(30*day).Unix()) {
		t.Fatalf("gauges = %v, want success 1 and the intermediate's expiry, not the unused certificate's", got)
	}
	if chain := longestLivedChain([][]*x509.Certificate{{stale}}); len(chain) != 1 {
		t.Fatalf("a one-certificate chain must be kept whole, got %d", len(chain))
	}
	if chain := longestLivedChain(nil); chain != nil {
		t.Fatal("no verified chain must give no certificates")
	}
}

// The failure log names a fixed reason and never the TLS error text, which
// carries names chosen by whoever answered at the front's address.
func TestSEC02_FrontCheckLogsAReasonNotTheTLSError(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	pki := issueFrontChain(t, "attacker-chosen.example.net", base, 90, 30)
	front := startTestFront(t, pki.chain)
	check, _ := testFrontCheck(t, "vpn.example.com", front, pki.roots, base)
	var out strings.Builder
	var mu sync.Mutex
	check.logger = slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return out.Write(p)
	}), nil))
	err := check.check(t.Context())
	if err == nil || !strings.Contains(err.Error(), "attacker-chosen.example.net") {
		t.Fatalf("error = %v, want the hostname error this test guards against logging", err)
	}
	check.log(t.Context(), err)
	mu.Lock()
	logged := out.String()
	mu.Unlock()
	if strings.Contains(logged, "attacker-chosen") || !strings.Contains(logged, "reason=hostname") || !strings.Contains(logged, "host=vpn.example.com") {
		t.Fatalf("log = %q, want host and reason only", logged)
	}
	for err, want := range map[error]string{context.DeadlineExceeded: "timeout", io.ErrUnexpectedEOF: "handshake", &tls.CertificateVerificationError{Err: io.EOF}: "verification"} {
		if got := frontFailureReason(err); got != want {
			t.Fatalf("reason for %v = %q, want %q", err, got, want)
		}
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestSEC02_TLSMetricAndLogHostsRejectMalformedAuthority(t *testing.T) {
	for _, raw := range []string{"https://example.invalid&signature=MARK-host/api", "https://MARK-host.example.invalid:99999/realm", "https://[MARK-host.example.invalid]"} {
		if host, addr, err := checkAddress(raw); err == nil || host != "" || addr != "" {
			t.Error("unsafe host accepted for TLS metrics and logs")
		}
	}
}

func TestSEC02_FrontCheckHTTPSPorts(t *testing.T) {
	for _, tc := range []struct{ authority, host, address string }{
		{"vpn.example.com:", "vpn.example.com", "vpn.example.com:443"},
		{"[2001:db8::1]:", "2001:db8::1", "[2001:db8::1]:443"},
		{"vpn.example.com:1", "vpn.example.com", "vpn.example.com:1"},
		{"vpn.example.com:65535", "vpn.example.com", "vpn.example.com:65535"},
	} {
		host, addr, err := checkAddress("https://" + tc.authority)
		if err != nil || host != tc.host || addr != tc.address {
			t.Errorf("%s: got %q, %q, %v", tc.authority, host, addr, err)
		}
	}
	for _, port := range []string{"0", "-1", "65536", "https"} {
		if _, _, err := checkAddress("https://vpn.example.com:" + port); err == nil {
			t.Errorf("accepted invalid port %q", port)
		}
	}
}
