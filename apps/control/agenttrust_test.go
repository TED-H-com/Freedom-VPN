package control

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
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
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// newAgentTestCA returns a node CA valid from notBefore to notAfter.
func newAgentTestCA(t *testing.T, serial int64, notBefore, notAfter time.Time) *reloadTestCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "TEST ONLY node CA"}, NotBefore: notBefore, NotAfter: notAfter, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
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

func (ca *reloadTestCA) pem() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.certificate.Raw})
}

func agentPEM(cas ...*reloadTestCA) []byte {
	var b bytes.Buffer
	for _, ca := range cas {
		b.Write(ca.pem())
	}
	return b.Bytes()
}

// trusts reports whether ca is in the bundle the agent listener trusts now.
// It looks the CA up rather than verifying a certificate, which would fail
// for an expired or future CA whatever the bundle holds.
func trusts(t *testing.T, trust *agentTrust, ca *reloadTestCA) bool {
	t.Helper()
	return trust.current.Load().roots[sha256.Sum256(ca.certificate.Raw)]
}

func TestAPI01_ControlReloadsAgentCAFromDisk(t *testing.T) {
	now := time.Now()
	current := newAgentTestCA(t, 1, now.Add(-time.Hour), now.Add(365*24*time.Hour))
	next := newAgentTestCA(t, 2, now.Add(-time.Hour), now.Add(730*24*time.Hour))
	expired := newAgentTestCA(t, 3, now.Add(-48*time.Hour), now.Add(-time.Hour))
	future := newAgentTestCA(t, 4, now.Add(24*time.Hour), now.Add(800*24*time.Hour))
	dir := t.TempDir()
	file := filepath.Join(dir, "agent-ca.pem")
	writeReloadFile(t, file, agentPEM(current))
	trust, data, err := loadAgentTrust(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	registry := prometheus.NewRegistry()
	server := newReloadTestCA(t).issue(1, now.Add(time.Hour), false)
	pair, err := tls.X509KeyPair(server.certificate, server.key)
	if err != nil {
		t.Fatal(err)
	}
	_, trust.expiry, err = registerCertificateExpiry(registry, pair, data)
	if err != nil {
		t.Fatal(err)
	}
	expect := func(step string, wantChanged bool, wantErr error, trusted, untrusted []*reloadTestCA, wantNotAfter time.Time) {
		t.Helper()
		changed, err := trust.reload()
		if changed != wantChanged || err != wantErr {
			t.Fatalf("%s: reload = (%v, %v), want (%v, %v)", step, changed, err, wantChanged, wantErr)
		}
		for _, ca := range trusted {
			if !trusts(t, trust, ca) {
				t.Fatalf("%s: node CA %d not trusted", step, ca.certificate.SerialNumber.Int64())
			}
		}
		for _, ca := range untrusted {
			if trusts(t, trust, ca) {
				t.Fatalf("%s: node CA %d still trusted", step, ca.certificate.SerialNumber.Int64())
			}
		}
		if got := certificateExpiryValues(t, registry)["agent_ca"]; got != float64(wantNotAfter.Unix()) {
			t.Fatalf("%s: agent_ca expiry gauge %v, want %v", step, got, float64(wantNotAfter.Unix()))
		}
	}
	none := []*reloadTestCA{}
	expect("unchanged bundle", false, nil, []*reloadTestCA{current}, []*reloadTestCA{next}, current.certificate.NotAfter)

	// A rotation adds the next CA beside the current one, then drops the old one.
	writeReloadFile(t, file, agentPEM(current, next))
	expect("next CA added", true, nil, []*reloadTestCA{current, next}, none, current.certificate.NotAfter)
	expect("same bundle read again", false, nil, []*reloadTestCA{current, next}, none, current.certificate.NotAfter)
	writeReloadFile(t, file, agentPEM(next))
	expect("old CA dropped", true, nil, []*reloadTestCA{next}, []*reloadTestCA{current}, next.certificate.NotAfter)

	writeReloadFile(t, file, append(agentPEM(next), []byte("-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n")...))
	expect("unparsable certificate", false, errAgentCAUnparsable, []*reloadTestCA{next}, none, next.certificate.NotAfter)
	expect("same unparsable bundle", false, nil, []*reloadTestCA{next}, none, next.certificate.NotAfter)

	// A bundle cut off while it is written, or with a block that does not
	// decode, would otherwise drop the CAs after the cut.
	whole := agentPEM(next, current)
	writeReloadFile(t, file, whole[:len(whole)-200])
	expect("bundle cut off in its second CA", false, errAgentCAUnparsable, []*reloadTestCA{next}, []*reloadTestCA{current}, next.certificate.NotAfter)
	writeReloadFile(t, file, append([]byte("-----BEGIN CERTIFICATE-----\n!!!!\n-----END CERTIFICATE-----\n"), whole...))
	expect("block that does not decode", false, errAgentCAUnparsable, []*reloadTestCA{next}, []*reloadTestCA{current}, next.certificate.NotAfter)

	writeReloadFile(t, file, append(agentPEM(next), next.issue(5, now.Add(time.Hour), true).certificate...))
	expect("node certificate in the bundle", false, errAgentCANotCA, []*reloadTestCA{next}, none, next.certificate.NotAfter)

	writeReloadFile(t, file, []byte("TEST ONLY no certificate here\n"))
	expect("no certificate", false, errAgentCAEmpty, []*reloadTestCA{next}, none, next.certificate.NotAfter)

	writeReloadFile(t, file, agentPEM(expired))
	expect("only an expired CA", false, errAgentCANoneValid, []*reloadTestCA{next}, []*reloadTestCA{expired}, next.certificate.NotAfter)
	expect("only an expired CA read again", false, errAgentCANoneValid, []*reloadTestCA{next}, []*reloadTestCA{expired}, next.certificate.NotAfter)

	// A refusal for dates depends on the clock, so the same bundle is tried
	// again and taken once its CA is valid.
	writeReloadFile(t, file, agentPEM(future))
	expect("only a CA not valid yet", false, errAgentCANoneValid, []*reloadTestCA{next}, none, next.certificate.NotAfter)
	trust.now = func() time.Time { return now.Add(48 * time.Hour) }
	expect("same bundle once its CA is valid", true, nil, []*reloadTestCA{future}, []*reloadTestCA{next}, future.certificate.NotAfter)
	trust.now = time.Now

	// A bundle that keeps one valid CA beside an expired one is taken.
	writeReloadFile(t, file, agentPEM(expired, next))
	expect("expired CA beside a valid one", true, nil, []*reloadTestCA{next}, []*reloadTestCA{future}, expired.certificate.NotAfter)

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	expect("bundle missing", false, errAgentCAUnreadable, []*reloadTestCA{next}, none, expired.certificate.NotAfter)
	expect("bundle still missing", false, errAgentCAUnreadable, []*reloadTestCA{next}, none, expired.certificate.NotAfter)

	writeReloadFile(t, file, agentPEM(expired, next))
	expect("bundle restored to the trusted one", false, nil, []*reloadTestCA{next}, none, expired.certificate.NotAfter)
}

func TestAPI01_ControlAgentCAStartupChecks(t *testing.T) {
	now := time.Now()
	ca := newAgentTestCA(t, 1, now.Add(-time.Hour), now.Add(time.Hour))
	expired := newAgentTestCA(t, 2, now.Add(-48*time.Hour), now.Add(-time.Hour))
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		writeReloadFile(t, path, data)
		return path
	}
	for name, tc := range map[string]struct {
		path string
		want string
	}{
		"missing":          {filepath.Join(dir, "missing"), "cannot read agent CA"},
		"no certificate":   {write("empty.pem", []byte("TEST ONLY\n")), "invalid agent CA"},
		"unparsable":       {write("bad.pem", append(ca.pem(), []byte("-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n")...)), "invalid agent CA"},
		"node certificate": {write("leaf.pem", ca.issue(3, now.Add(time.Hour), true).certificate), "invalid agent CA"},
		"cut off":          {write("cut.pem", agentPEM(ca, expired)[:len(agentPEM(ca, expired))-200]), "invalid agent CA"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := loadAgentTrust(tc.path, nil); err == nil || err.Error() != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
	// An expired node CA still lets control start, so the public listener
	// keeps serving members while the operator replaces the bundle.
	if _, _, err := loadAgentTrust(write("expired.pem", expired.pem()), nil); err != nil {
		t.Fatalf("an expired bundle must not stop control from starting: %v", err)
	}
}

func TestAPI01_ControlAgentListenerFollowsReloadedCA(t *testing.T) {
	now := time.Now()
	serverCA := newReloadTestCA(t)
	current := newAgentTestCA(t, 1, now.Add(-time.Hour), now.Add(365*24*time.Hour))
	next := newAgentTestCA(t, 2, now.Add(-time.Hour), now.Add(730*24*time.Hour))
	dir := t.TempDir()
	certificateFile, keyFile := writeReloadPair(t, dir, serverCA.issue(40, now.Add(time.Hour), false))
	identity, err := loadServerIdentity(certificateFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "agent-ca.pem")
	writeReloadFile(t, file, agentPEM(current))
	trust, _, err := loadAgentTrust(file, identity.getCertificate)
	if err != nil {
		t.Fatal(err)
	}
	var logs syncBuffer
	trust.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	trust.interval = 10 * time.Millisecond

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	// The handler stands in for the agent API behind requireTrustedChain,
	// as Servers wires it.
	server := &http.Server{Handler: trust.requireTrustedChain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})), TLSConfig: trust.listenerConfig(), ReadHeaderTimeout: 5 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	go func() { _ = server.ServeTLS(listener, "", "") }()
	t.Cleanup(func() { _ = server.Close() })
	url := "https://" + listener.Addr().String()

	node := func(ca *reloadTestCA, serial int64) tls.Certificate {
		pair := ca.issue(serial, now.Add(time.Hour), true)
		certificate, err := tls.X509KeyPair(pair.certificate, pair.key)
		if err != nil {
			t.Fatal(err)
		}
		return certificate
	}
	oldNode, newNode := node(current, 41), node(next, 42)
	transport := func(certificates []tls.Certificate, cache tls.ClientSessionCache, keepAlive, h2 bool) *http.Transport {
		return &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: serverCA.pool, Certificates: certificates, ClientSessionCache: cache}, DisableKeepAlives: !keepAlive, ForceAttemptHTTP2: h2}
	}
	// callOn makes one request on transport. It returns the status (0 when
	// the request failed), whether it reused an open connection, whether the
	// TLS session was resumed, and the negotiated HTTP version.
	callOn := func(transport *http.Transport) (int, bool, bool, int) {
		t.Helper()
		reused := false
		request, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		request = request.WithContext(httptrace.WithClientTrace(request.Context(), &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused }}))
		response, err := (&http.Client{Transport: transport, Timeout: 5 * time.Second}).Do(request)
		if err != nil {
			return 0, reused, false, 0
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		return response.StatusCode, reused, response.TLS.DidResume, response.ProtoMajor
	}
	// call dials a fresh connection, as an agent's next call would. It
	// returns whether the listener took the node's certificate, whether the
	// session was resumed, and the negotiated HTTP version.
	call := func(certificate tls.Certificate, cache tls.ClientSessionCache) (bool, bool, int) {
		t.Helper()
		tr := transport([]tls.Certificate{certificate}, cache, false, true)
		defer tr.CloseIdleConnections()
		status, _, resumed, proto := callOn(tr)
		return status == http.StatusOK, resumed, proto
	}
	if ok, _, proto := call(oldNode, nil); !ok || proto != 2 {
		t.Fatalf("a node of the startup CA must be served over HTTP/2: ok=%v proto=%d", ok, proto)
	}
	if ok, _, _ := call(newNode, nil); ok {
		t.Fatal("a node of a CA not in the bundle must be refused")
	}
	noCertificate := transport(nil, nil, false, true)
	if status, _, _, _ := callOn(noCertificate); status != 0 {
		t.Fatalf("a client without a certificate must be refused in the handshake, got status %d", status)
	}
	noCertificate.CloseIdleConnections()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- trust.run(ctx) }()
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

	// A refused bundle is logged once and the working bundle stays.
	writeReloadFile(t, file, append(agentPEM(next), next.issue(43, now.Add(time.Hour), true).certificate...))
	waitFor("the refused bundle to be logged", func() bool { return strings.Contains(logs.String(), "control agent CA reload failed") })
	time.Sleep(50 * time.Millisecond)
	if n := strings.Count(logs.String(), "control agent CA reload failed"); n != 1 {
		t.Fatalf("a lasting refusal logged %d times, want once; log:\n%s", n, logs.String())
	}
	if ok, _, _ := call(oldNode, nil); !ok {
		t.Fatal("a refused bundle must leave the working bundle in place")
	}

	writeReloadFile(t, file, agentPEM(current, next))
	waitFor("the next CA to be trusted", func() bool { return trusts(t, trust, next) })
	if ok, _, _ := call(newNode, nil); !ok {
		t.Fatal("a node of the added CA must be taken without a restart")
	}

	// A node of the old CA holds a session ticket from while its CA was
	// trusted, and agents keep a connection open between calls, over HTTP/1.1
	// or HTTP/2; once the CA is dropped, neither the open connection, a
	// resumption nor a full handshake lets it in.
	cache := tls.NewLRUClientSessionCache(4)
	if ok, _, _ := call(oldNode, cache); !ok {
		t.Fatal("a node of the current CA must still be taken")
	}
	if ok, resumed, _ := call(oldNode, cache); !ok || !resumed {
		t.Fatalf("a second call should resume the session: ok=%v resumed=%v", ok, resumed)
	}
	open := map[string]*http.Transport{"HTTP/1.1": transport([]tls.Certificate{oldNode}, nil, true, false), "HTTP/2": transport([]tls.Certificate{oldNode}, nil, true, true)}
	for name, tr := range open {
		defer tr.CloseIdleConnections()
		if status, _, _, proto := callOn(tr); status != http.StatusOK || (proto == 2) != (name == "HTTP/2") {
			t.Fatalf("%s: open connection not set up: status=%d proto=%d", name, status, proto)
		}
	}
	writeReloadFile(t, file, agentPEM(next))
	waitFor("the old CA to be dropped", func() bool { return !trusts(t, trust, current) })
	for name, tr := range open {
		if status, reused, _, _ := callOn(tr); status != http.StatusUnauthorized || !reused {
			t.Fatalf("%s: a request on an open connection of a dropped CA must be refused: status=%d reused=%v", name, status, reused)
		}
		if status, reused, _, _ := callOn(tr); status != 0 || reused {
			t.Fatalf("%s: the refused connection must be closed and a new one refused: status=%d reused=%v", name, status, reused)
		}
	}
	if ok, _, _ := call(oldNode, cache); ok {
		t.Fatal("a node of a dropped CA must be refused, even on a session ticket from before the reload")
	}
	if ok, _, _ := call(oldNode, nil); ok {
		t.Fatal("a node of a dropped CA must be refused")
	}
	if ok, _, _ := call(newNode, nil); !ok {
		t.Fatal("a node of the remaining CA must still be taken")
	}

	waitFor("the reload to be logged", func() bool {
		return strings.Contains(logs.String(), `"not_after":"`+next.certificate.NotAfter.UTC().Format(time.RFC3339)+`"`)
	})
	journal := logs.String()
	if !strings.Contains(journal, "control agent CA reloaded") || !strings.Contains(journal, `"reason":"the agent CA file holds a certificate that is not a CA"`) {
		t.Fatalf("log lacks the reload or the fixed reason:\n%s", journal)
	}
	for _, secret := range []string{"BEGIN", "TEST ONLY", dir} {
		if strings.Contains(journal, secret) {
			t.Fatalf("log contains %q:\n%s", secret, journal)
		}
	}
}
