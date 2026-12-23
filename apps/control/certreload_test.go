package control

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// reloadTestPair is one server pair as PEM, issued by root, valid until notAfter.
type reloadTestPair struct {
	certificate, key []byte
	serial           int64
	notAfter         time.Time
}

type reloadTestCA struct {
	t           *testing.T
	certificate *x509.Certificate
	key         *ecdsa.PrivateKey
	pool        *x509.CertPool
}

func newReloadTestCA(t *testing.T) *reloadTestCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY reload root"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(365 * 24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(certificate)
	return &reloadTestCA{t: t, certificate: certificate, key: key, pool: pool}
}

// issue returns a server pair for 127.0.0.1, or a client pair when client is set.
func (ca *reloadTestCA) issue(serial int64, notAfter time.Time, client bool) reloadTestPair {
	ca.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		ca.t.Fatal(err)
	}
	usage := x509.ExtKeyUsageServerAuth
	if client {
		usage = x509.ExtKeyUsageClientAuth
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "TEST ONLY reload identity"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage}}
	der, err := x509.CreateCertificate(rand.Reader, template, ca.certificate, &key.PublicKey, ca.key)
	if err != nil {
		ca.t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		ca.t.Fatal(err)
	}
	return reloadTestPair{certificate: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), key: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), serial: serial, notAfter: notAfter}
}

// writeReloadFile replaces path in one rename, as certificate tools do, so the
// reloader never reads a file half written.
func writeReloadFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
}

func writeReloadPair(t *testing.T, dir string, pair reloadTestPair) (string, string) {
	t.Helper()
	certificateFile, keyFile := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	writeReloadFile(t, certificateFile, pair.certificate)
	writeReloadFile(t, keyFile, pair.key)
	return certificateFile, keyFile
}

func servedSerial(t *testing.T, s *serverIdentity) int64 {
	t.Helper()
	leaf, err := x509.ParseCertificate(s.certificate().Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return leaf.SerialNumber.Int64()
}

func TestAPI01_ControlReloadsServerIdentityFromDisk(t *testing.T) {
	ca := newReloadTestCA(t)
	now := time.Now()
	dir := t.TempDir()
	first := ca.issue(10, now.Add(60*24*time.Hour), false)
	certificateFile, keyFile := writeReloadPair(t, dir, first)
	identity, err := loadServerIdentity(certificateFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	registry := prometheus.NewRegistry()
	identity.expiry, _, err = registerCertificateExpiry(registry, identity.certificate(), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.certificate.Raw}))
	if err != nil {
		t.Fatal(err)
	}
	expect := func(step string, wantChanged bool, wantErr error, wantSerial int64, wantNotAfter time.Time) {
		t.Helper()
		changed, err := identity.reload()
		if changed != wantChanged || err != wantErr {
			t.Fatalf("%s: reload = (%v, %v), want (%v, %v)", step, changed, err, wantChanged, wantErr)
		}
		if got := servedSerial(t, identity); got != wantSerial {
			t.Fatalf("%s: serving serial %d, want %d", step, got, wantSerial)
		}
		if got := certificateExpiryValues(t, registry)["server"]; got != float64(wantNotAfter.Unix()) {
			t.Fatalf("%s: server expiry gauge %v, want %v", step, got, float64(wantNotAfter.Unix()))
		}
	}
	expect("unchanged files", false, nil, 10, first.notAfter)

	renewed := ca.issue(11, now.Add(90*24*time.Hour), false)
	writeReloadPair(t, dir, renewed)
	expect("renewed pair", true, nil, 11, renewed.notAfter)
	expect("renewed pair read again", false, nil, 11, renewed.notAfter)

	// A renewal written one file at a time: the new certificate beside the old
	// key is refused once, and the pair is taken when the key follows.
	next := ca.issue(12, now.Add(120*24*time.Hour), false)
	writeReloadFile(t, certificateFile, next.certificate)
	expect("certificate before its key", false, errIdentityNotAPair, 11, renewed.notAfter)
	expect("same half-written pair", false, nil, 11, renewed.notAfter)
	writeReloadFile(t, keyFile, next.key)
	expect("key written", true, nil, 12, next.notAfter)

	expired := ca.issue(13, now.Add(-time.Minute), false)
	writeReloadPair(t, dir, expired)
	expect("expired pair", false, errIdentityExpired, 12, next.notAfter)
	expect("expired pair read again", false, errIdentityExpired, 12, next.notAfter)

	// Refusals for validity dates depend on the clock, so the same files are
	// tried again and taken once the clock is right.
	ahead := ca.issue(14, now.Add(150*24*time.Hour), false)
	writeReloadPair(t, dir, ahead)
	identity.now = func() time.Time { return now.Add(200 * 24 * time.Hour) }
	expect("renewal under a clock past its expiry", false, errIdentityExpired, 12, next.notAfter)
	identity.now = func() time.Time { return now.Add(-2 * time.Hour) }
	expect("renewal under a clock before its start", false, errIdentityNotYet, 12, next.notAfter)
	identity.now = time.Now
	expect("same renewal once the clock is right", true, nil, 14, ahead.notAfter)

	writeReloadFile(t, certificateFile, []byte("TEST ONLY not a certificate"))
	expect("unparsable certificate", false, errIdentityNotAPair, 14, ahead.notAfter)

	if err := os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	expect("key file missing", false, errIdentityUnreadable, 14, ahead.notAfter)
	expect("key file still missing", false, errIdentityUnreadable, 14, ahead.notAfter)

	writeReloadPair(t, dir, ahead)
	expect("files restored to the served pair", false, nil, 14, ahead.notAfter)
}

func TestAPI01_ControlServerIdentityRefusesBadStartupPair(t *testing.T) {
	ca := newReloadTestCA(t)
	dir := t.TempDir()
	good := ca.issue(20, time.Now().Add(time.Hour), false)
	other := ca.issue(21, time.Now().Add(time.Hour), false)
	missing := filepath.Join(dir, "missing")
	certificateFile, _ := writeReloadPair(t, dir, good)
	otherKey := filepath.Join(dir, "other.key")
	writeReloadFile(t, otherKey, other.key)
	for name, files := range map[string][2]string{"missing certificate": {missing, otherKey}, "missing key": {certificateFile, missing}, "key from another pair": {certificateFile, otherKey}} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadServerIdentity(files[0], files[1]); err == nil || err.Error() != "cannot load server TLS identity" {
				t.Fatalf("error = %v, want the startup identity error", err)
			}
		})
	}
}

// syncBuffer lets the reloader's goroutine log while the test reads.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestAPI01_ControlListenersServeReloadedIdentity(t *testing.T) {
	ca := newReloadTestCA(t)
	now := time.Now()
	dir := t.TempDir()
	first := ca.issue(30, now.Add(60*24*time.Hour), false)
	certificateFile, keyFile := writeReloadPair(t, dir, first)
	identity, err := loadServerIdentity(certificateFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	var logs syncBuffer
	identity.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	identity.interval = 10 * time.Millisecond

	// The listeners are built as Servers builds them, without httptest, which
	// would add its own certificate and so bypass GetCertificate: the agent
	// listener takes its configuration from agentTrust.
	listen := func(config *tls.Config) string {
		t.Helper()
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }), TLSConfig: config, ReadHeaderTimeout: 5 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
		go func() { _ = server.ServeTLS(listener, "", "") }()
		t.Cleanup(func() { _ = server.Close() })
		return "https://" + listener.Addr().String()
	}
	publicURL := listen(&tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: identity.getCertificate})
	agentCAFile := filepath.Join(dir, "agent-ca.pem")
	writeReloadFile(t, agentCAFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.certificate.Raw}))
	trust, _, err := loadAgentTrust(agentCAFile, identity.getCertificate)
	if err != nil {
		t.Fatal(err)
	}
	agentURL := listen(trust.listenerConfig())
	clientPair := ca.issue(31, now.Add(time.Hour), true)
	client, err := tls.X509KeyPair(clientPair.certificate, clientPair.key)
	if err != nil {
		t.Fatal(err)
	}
	// served dials a fresh connection, as a new member request or agent call
	// would, and returns the serial of the leaf the listener presented.
	served := func(url string, certificates []tls.Certificate) int64 {
		t.Helper()
		transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: ca.pool, Certificates: certificates}, DisableKeepAlives: true}
		defer transport.CloseIdleConnections()
		response, err := (&http.Client{Transport: transport, Timeout: 5 * time.Second}).Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		return response.TLS.PeerCertificates[0].SerialNumber.Int64()
	}
	if served(publicURL, nil) != 30 || served(agentURL, []tls.Certificate{client}) != 30 {
		t.Fatal("listeners must start with the startup pair")
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- identity.run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("reloader returned %v when its context ended", err)
		}
	}()
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s; log:\n%s", what, logs.String())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	// A half-written renewal is refused and logged once, and both listeners keep
	// serving the working pair.
	renewed := ca.issue(32, now.Add(90*24*time.Hour), false)
	writeReloadFile(t, certificateFile, renewed.certificate)
	waitFor("the refused pair to be logged", func() bool { return strings.Contains(logs.String(), "control TLS certificate reload failed") })
	time.Sleep(50 * time.Millisecond)
	if n := strings.Count(logs.String(), "control TLS certificate reload failed"); n != 1 {
		t.Fatalf("a lasting refusal logged %d times, want once; log:\n%s", n, logs.String())
	}
	if served(publicURL, nil) != 30 || served(agentURL, []tls.Certificate{client}) != 30 {
		t.Fatal("a refused pair must leave the working pair in place")
	}

	writeReloadFile(t, keyFile, renewed.key)
	waitFor("the renewed pair to be served", func() bool { return servedSerial(t, identity) == 32 })
	if served(publicURL, nil) != 32 || served(agentURL, []tls.Certificate{client}) != 32 {
		t.Fatal("both listeners must serve the reloaded pair to new connections")
	}
	waitFor("the reload to be logged", func() bool { return strings.Contains(logs.String(), "control TLS certificate reloaded") })

	journal := logs.String()
	if !strings.Contains(journal, `"reason":"the certificate and key do not form a pair"`) || !strings.Contains(journal, `"not_after":"`+renewed.notAfter.UTC().Format(time.RFC3339)+`"`) {
		t.Fatalf("log lacks the fixed reason or the new expiry:\n%s", journal)
	}
	for _, secret := range []string{"BEGIN", "TEST ONLY", dir} {
		if strings.Contains(journal, secret) {
			t.Fatalf("log contains %q:\n%s", secret, journal)
		}
	}
}

func TestAPI01_ReloadersReportPersistentPEMFailureOnce(t *testing.T) {
	dir := t.TempDir()
	ca := newReloadTestCA(t)
	first := ca.issue(10, time.Now().Add(time.Hour), false)
	cert, key := writeReloadPair(t, dir, first)
	identity, err := loadServerIdentity(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "agent-ca.pem")
	writeReloadFile(t, root, ca.pem())
	trust, _, err := loadAgentTrust(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	identity.logger = slog.New(slog.NewTextHandler(&out, nil))
	trust.logger = identity.logger
	poll := func(wantError bool) {
		t.Helper()
		changed, e := identity.reload()
		identity.log(t.Context(), changed, e)
		if (e != nil) != wantError || changed == wantError {
			t.Fatal("unexpected TLS reload result")
		}
		changed, e = trust.reload()
		trust.log(t.Context(), changed, e)
		if (e != nil) != wantError || changed == wantError {
			t.Fatal("unexpected trust reload result")
		}
	}
	bad := make([]byte, 1<<20+1)
	writeReloadFile(t, key, bad)
	writeReloadFile(t, root, bad)
	for range 3 {
		poll(true)
	}
	if servedSerial(t, identity) != 10 || !trusts(t, trust, ca) {
		t.Fatal("lost last good material")
	}
	checkWarnings := func(want int) {
		t.Helper()
		for _, setting := range []string{"tls_key_file", "agent_ca_file"} {
			if got := strings.Count(out.String(), setting); got != want {
				t.Errorf("%s: %d warnings, want %d", setting, got, want)
			}
		}
	}
	checkWarnings(1)
	next := newReloadTestCA(t)
	writeReloadPair(t, dir, next.issue(11, time.Now().Add(time.Hour), false))
	writeReloadFile(t, root, next.pem())
	poll(false)
	if servedSerial(t, identity) != 11 || !trusts(t, trust, next) {
		t.Fatal("failed to install repaired material")
	}
	writeReloadFile(t, key, bad)
	writeReloadFile(t, root, bad)
	for range 2 {
		poll(true)
	}
	checkWarnings(2)
}
