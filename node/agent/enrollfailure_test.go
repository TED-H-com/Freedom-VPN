package agent

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/node/internal/controlclient"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// enrollFailureToken looks like a real enrollment code, so a reason that
// repeated it would be caught.
const enrollFailureToken = "fvpn-enroll-ZXhhbXBsZS1vbmx5LW5vdC1hLXJlYWwtdG9rZW4tdGVzdA"

// A refusal from control is named by its error code in words, and the
// enrollment code itself never appears in the reason.
func TestENR02_EnrollFailureNamesControlsRefusal(t *testing.T) {
	r := newRig(t)
	err := r.eng.Enroll(context.Background(), enrollFailureToken)
	if err == nil {
		t.Fatal("enroll with an unknown code succeeded")
	}
	got := EnrollFailure(err)
	if !strings.HasPrefix(got, "control does not know this enrollment code") {
		t.Fatalf("reason %q, want the unknown code named", got)
	}
	if strings.Contains(got, enrollFailureToken) {
		t.Fatalf("reason repeats the enrollment code: %q", got)
	}

	for _, c := range []struct {
		status int
		code   string
		want   string
	}{
		{401, string(apierr.EnrollmentTokenExpired), "this enrollment code has expired; create a new one"},
		{401, string(apierr.EnrollmentTokenRevoked), "this enrollment code was revoked; create a new one"},
		{409, string(apierr.EnrollmentKeyMismatch), "already used by another install"},
		{403, string(apierr.IdentityRevoked), "has since been revoked or retired"},
		{409, string(apierr.NodeIncarnationActive), "already has an active install; revoke the node"},
		{429, string(apierr.RateLimited), "control is limiting requests (HTTP 429 RATE_LIMITED)"},
		{503, string(apierr.DependencyUnavailable), "cannot reach its database or another service it needs (HTTP 503 DEPENDENCY_UNAVAILABLE)"},
		{404, string(apierr.NotFound), "control_url does not lead to control's enrollment route (HTTP 404 NOT_FOUND); enroll at control's public address"},
		{502, "", "control could not finish the enrollment (HTTP 502); its log for this time says why"},
		{422, string(apierr.ValidationFailed), "control refused the enrollment (HTTP 422 VALIDATION_FAILED)"},
		{403, "UNKNOWN_TEST_CODE", "control refused the enrollment (HTTP 403)"},
	} {
		got := EnrollFailure(&controlclient.StatusError{Status: c.status, Code: c.code})
		if !strings.Contains(got, c.want) {
			t.Errorf("HTTP %d %s: reason %q, want %q", c.status, c.code, got, c.want)
		}
	}
}

// A failure to reach control is named by its kind, from the error the agent's
// own control client returns.
func TestENR02_EnrollFailureNamesWhyControlCouldNotBeReached(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })
	tlsServer := func(t *testing.T, cfg *tls.Config, cert *tls.Certificate) *httptest.Server {
		srv := httptest.NewUnstartedServer(handler)
		srv.Config.ErrorLog = log.New(io.Discard, "", 0)
		srv.TLS = cfg
		if cert != nil {
			if srv.TLS == nil {
				srv.TLS = &tls.Config{}
			}
			srv.TLS.Certificates = []tls.Certificate{*cert}
		}
		srv.StartTLS()
		t.Cleanup(srv.Close)
		return srv
	}
	trusting := func(certs ...*x509.Certificate) *x509.CertPool {
		pool := x509.NewCertPool()
		for _, c := range certs {
			pool.AddCert(c)
		}
		return pool
	}
	attempt := func(t *testing.T, cfg controlclient.Config) string {
		t.Helper()
		if cfg.Timeout == 0 {
			cfg.Timeout = 5 * time.Second
		}
		c, err := controlclient.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, _, err = c.Enroll(context.Background(), enrollFailureToken, uuid.New(), api.EnrollRequest{})
		if err == nil {
			t.Fatal("enroll succeeded")
		}
		got := EnrollFailure(err)
		if strings.Contains(got, enrollFailureToken) || strings.Contains(got, "Enrollment ") {
			t.Fatalf("reason repeats the enrollment code: %q", got)
		}
		return got
	}
	want := func(t *testing.T, got, want string) {
		t.Helper()
		if !strings.Contains(got, want) {
			t.Fatalf("reason %q, want %q", got, want)
		}
	}

	t.Run("untrusted certificate", func(t *testing.T) {
		srv := tlsServer(t, nil, nil)
		want(t, attempt(t, controlclient.Config{BaseURL: srv.URL, RootCAs: x509.NewCertPool()}),
			"control's TLS certificate is signed by an authority that server_ca_file does not name")
	})
	t.Run("certificate for another host", func(t *testing.T) {
		srv := tlsServer(t, nil, nil)
		want(t, attempt(t, controlclient.Config{BaseURL: srv.URL, RootCAs: trusting(srv.Certificate()), ServerName: "control.example.net"}),
			"control's TLS certificate does not name the host in control_url")
	})
	t.Run("expired certificate", func(t *testing.T) {
		cert, leaf := expiredLoopbackCert(t)
		srv := tlsServer(t, nil, cert)
		want(t, attempt(t, controlclient.Config{BaseURL: srv.URL, RootCAs: trusting(leaf)}),
			"control's TLS certificate is expired or not valid for a server")
	})
	t.Run("agent listener", func(t *testing.T) {
		// The same settings as control's agent listener (apps/control/server.go).
		srv := tlsServer(t, &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS13}, nil)
		want(t, attempt(t, controlclient.Config{BaseURL: srv.URL, RootCAs: trusting(srv.Certificate())}),
			"control_url leads to control's agent listener, which asks for a node certificate this machine does not have yet; enroll at control's public address")
	})
	t.Run("no TLS", func(t *testing.T) {
		srv := httptest.NewServer(handler)
		t.Cleanup(srv.Close)
		want(t, attempt(t, controlclient.Config{BaseURL: strings.Replace(srv.URL, "http://", "https://", 1), RootCAs: x509.NewCertPool()}),
			"control_url's address answers without TLS")
	})
	t.Run("nothing listening", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		_ = l.Close()
		want(t, attempt(t, controlclient.Config{BaseURL: "https://" + addr, RootCAs: x509.NewCertPool()}),
			"nothing accepts connections at control_url's address")
	})
	t.Run("no answer", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		// Accept and hold each connection without answering, until the test ends.
		var mu sync.Mutex
		var held []net.Conn
		t.Cleanup(func() {
			_ = l.Close()
			mu.Lock()
			defer mu.Unlock()
			for _, c := range held {
				_ = c.Close()
			}
		})
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				mu.Lock()
				held = append(held, c)
				mu.Unlock()
			}
		}()
		want(t, attempt(t, controlclient.Config{BaseURL: "https://" + l.Addr().String(), RootCAs: x509.NewCertPool(),
			Timeout: 300 * time.Millisecond, HandshakeTimeout: 300 * time.Millisecond}),
			"control did not answer in time")
	})
	t.Run("host name that does not resolve", func(t *testing.T) {
		want(t, attempt(t, controlclient.Config{BaseURL: "https://control.invalid", RootCAs: x509.NewCertPool(), DialTimeout: 2 * time.Second}),
			"the host name in control_url did not resolve")
	})
}

// A failure on this machine keeps the agent's own words, without its
// package prefix.
func TestENR02_EnrollFailureKeepsALocalFailureInTheAgentsWords(t *testing.T) {
	r := newRig(t)
	r.srv.SetWrongSerial(true)
	err := r.eng.Enroll(context.Background(), "token-test-only")
	if err == nil {
		t.Fatal("enroll with a mismatched serial succeeded")
	}
	got := EnrollFailure(err)
	if strings.HasPrefix(got, "agent: ") || !strings.Contains(got, "serial") || got != strings.TrimPrefix(err.Error(), "agent: ") {
		t.Fatalf("reason %q for %q, want the agent's words without its prefix", got, err)
	}
}

func expiredLoopbackCert(t *testing.T) (*tls.Certificate, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "expired test only"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, leaf
}
