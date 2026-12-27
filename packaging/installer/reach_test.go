package installer

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// reachPKI is a TEST ONLY certificate authority generated per test. No key
// material is committed.
type reachPKI struct {
	cert   *x509.Certificate
	key    *ecdsa.PrivateKey
	caFile string
}

func newReachPKI(t *testing.T, dir string) reachPKI {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY control CA"},
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(dir, "ca-*.pem")
	if err != nil {
		t.Fatal(err)
	}
	if err := pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return reachPKI{cert: cert, key: key, caFile: f.Name()}
}

// leaf issues a server certificate for host. extra is added as extensions.
func (p reachPKI) leaf(t *testing.T, host string, notAfter time.Time, extra ...pkix.Extension) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		NotBefore: time.Now().Add(-2 * time.Hour), NotAfter: notAfter, ExtraExtensions: extra,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.cert, &key.PublicKey, p.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// reachServer is a local listener. serve handles each accepted connection.
type reachServer struct {
	ln     net.Listener
	mu     sync.Mutex
	sent   []int64 // bytes each TLS client sent after its handshake
	dialed []string
}

func startReachServer(t *testing.T, serve func(s *reachServer, c net.Conn)) *reachServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &reachServer{ln: ln}
	var wg sync.WaitGroup
	t.Cleanup(func() { _ = ln.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				serve(s, c)
			}()
		}
	}()
	return s
}

// tlsServe completes the handshake and counts what the client sends after it.
func tlsServe(cfg *tls.Config) func(*reachServer, net.Conn) {
	return func(s *reachServer, c net.Conn) {
		tc := tls.Server(c, cfg)
		if tc.Handshake() != nil {
			return
		}
		n, _ := io.Copy(io.Discard, tc)
		s.mu.Lock()
		s.sent = append(s.sent, n)
		s.mu.Unlock()
	}
}

// dial records the address enrollment asked for and connects to the listener.
func (s *reachServer) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	s.mu.Lock()
	s.dialed = append(s.dialed, addr)
	s.mu.Unlock()
	var d net.Dialer
	return d.DialContext(ctx, network, s.ln.Addr().String())
}

func (s *reachServer) record() (dialed []string, sent []int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.dialed...), append([]int64(nil), s.sent...)
}

// waitSent waits for the server to see n TLS clients close.
func (s *reachServer) waitSent(t *testing.T, n int) []int64 {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, sent := s.record()
		if len(sent) >= n || time.Now().After(deadline) {
			return sent
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func dialFails(err error) func(context.Context, string, string) (net.Conn, error) {
	return func(context.Context, string, string) (net.Conn, error) { return nil, err }
}

func dialAt(addr string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
}

func Test6_3_EnrollReachOpensATrustedConnectionAndSendsNothing(t *testing.T) {
	dir := t.TempDir()
	pki := newReachPKI(t, dir)
	srv := startReachServer(t, tlsServe(&tls.Config{Certificates: []tls.Certificate{pki.leaf(t, "control.example.invalid", time.Now().Add(time.Hour))}}))
	env := &Env{DialControl: srv.dial}
	for _, tc := range []struct{ origin, addr string }{
		{"https://control.example.invalid:8443", "control.example.invalid:8443"},
		{"https://control.example.invalid", "control.example.invalid:443"},
	} {
		addr, reason, err := enrollReach(context.Background(), env, enrollTarget{origin: tc.origin, from: "--enroll-url", caFile: pki.caFile, caFrom: "the CA"})
		if err != nil || reason != "" || addr != tc.addr {
			t.Fatalf("%s: addr %q reason %q err %v", tc.origin, addr, reason, err)
		}
	}
	dialed, _ := srv.record()
	if strings.Join(dialed, " ") != "control.example.invalid:8443 control.example.invalid:443" {
		t.Fatalf("dialed %v", dialed)
	}
	if sent := srv.waitSent(t, 2); len(sent) != 2 || sent[0] != 0 || sent[1] != 0 {
		t.Fatalf("the check sent bytes after the handshake: %v", sent)
	}
}

func Test6_3_EnrollReachSaysWhyTheAddressCannotBeUsed(t *testing.T) {
	dir := t.TempDir()
	pki := newReachPKI(t, dir)
	other := newReachPKI(t, dir)
	good := pki.leaf(t, "control.example.invalid", time.Now().Add(time.Hour))
	trusted := startReachServer(t, tlsServe(&tls.Config{Certificates: []tls.Certificate{good}}))
	expired := startReachServer(t, tlsServe(&tls.Config{Certificates: []tls.Certificate{pki.leaf(t, "control.example.invalid", time.Now().Add(-time.Hour))}}))
	odd := pkix.Extension{Id: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 32473, 1}, Critical: true, Value: []byte{0x05, 0x00}}
	unhandled := startReachServer(t, tlsServe(&tls.Config{Certificates: []tls.Certificate{pki.leaf(t, "control.example.invalid", time.Now().Add(time.Hour), odd)}}))
	refusing := startReachServer(t, tlsServe(&tls.Config{Certificates: []tls.Certificate{good}, MaxVersion: tls.VersionTLS12, ClientAuth: tls.RequireAnyClientCert}))
	tls11 := startReachServer(t, tlsServe(&tls.Config{Certificates: []tls.Certificate{good}, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}))
	plain := startReachServer(t, func(_ *reachServer, c net.Conn) {
		_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n"))
	})
	silent := startReachServer(t, func(_ *reachServer, c net.Conn) { _, _ = io.Copy(io.Discard, c) })
	closed := closedAddr(t)
	ca := "the control server CA " + pki.caFile + " (--server-ca)"
	for _, tc := range []struct {
		name, origin, caFile string
		dial                 func(context.Context, string, string) (net.Conn, error)
		wait                 time.Duration
		want                 string
	}{
		{"untrusted authority", "https://control.example.invalid", other.caFile, trusted.dial, 0,
			"its TLS certificate is signed by an authority that " + ca + " does not name"},
		{"wrong host", "https://enroll.example.invalid", pki.caFile, trusted.dial, 0, "its TLS certificate does not name that host"},
		{"expired", "https://control.example.invalid", pki.caFile, expired.dial, 0, "its TLS certificate is expired or not valid for a server"},
		{"unhandled extension", "https://control.example.invalid", pki.caFile, unhandled.dial, 0, "its TLS certificate could not be verified with " + ca},
		{"handshake refused", "https://control.example.invalid", pki.caFile, refusing.dial, 0, "the TLS handshake failed"},
		{"older than TLS 1.2", "https://control.example.invalid", pki.caFile, tls11.dial, 0, "the TLS handshake failed"},
		{"not TLS", "https://control.example.invalid", pki.caFile, plain.dial, 0, "something answers there but does not speak TLS"},
		{"silent", "https://control.example.invalid", pki.caFile, silent.dial, 300 * time.Millisecond, "it did not answer in time"},
		{"refused", "https://control.example.invalid", pki.caFile, dialAt(closed), 0, "nothing accepts connections there"},
		{"no such host", "https://control.example.invalid", pki.caFile,
			dialFails(&net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "control.example.invalid", IsNotFound: true}}), 0,
			"the host name did not resolve"},
		{"no route", "https://control.example.invalid", pki.caFile,
			dialFails(&net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}), 0,
			"this host has no route to it"},
		{"other dial failure", "https://control.example.invalid", pki.caFile,
			dialFails(errors.New("TEST ONLY 192.0.2.7 refused for a reason the words do not name")), 0, "the connection failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.wait > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.wait)
				defer cancel()
			}
			addr, reason, err := enrollReach(ctx, &Env{DialControl: tc.dial}, enrollTarget{origin: tc.origin, from: "--enroll-url", caFile: tc.caFile, caFrom: ca})
			if err != nil || reason != tc.want {
				t.Fatalf("reason %q err %v, want %q", reason, err, tc.want)
			}
			if !strings.HasSuffix(addr, ":443") {
				t.Fatalf("addr %q", addr)
			}
		})
	}
	t.Run("the host's own dialer", func(t *testing.T) {
		_, reason, err := enrollReach(context.Background(), &Env{AllowHost: true},
			enrollTarget{origin: "https://" + closed, from: "--control-url", caFile: pki.caFile, caFrom: ca})
		if err != nil || reason != "nothing accepts connections there" {
			t.Fatalf("reason %q err %v", reason, err)
		}
	})
	t.Run("no dialer in a unit test", func(t *testing.T) {
		for _, env := range []*Env{nil, {}} {
			addr, reason, err := enrollReach(context.Background(), env, enrollTarget{origin: "https://control.example.invalid", caFile: filepath.Join(dir, "gone.pem")})
			if addr != "" || reason != "" || err != nil {
				t.Fatalf("checked without a dialer: %q %q %v", addr, reason, err)
			}
		}
	})
	t.Run("CA file", func(t *testing.T) {
		notPEM := filepath.Join(dir, "not.pem")
		if err := os.WriteFile(notPEM, []byte("not a certificate\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for file, want := range map[string]string{
			filepath.Join(dir, "gone.pem"): "failed: cannot read the CA, which enrollment trusts: there is no such file",
			notPEM:                         "failed: the CA, which enrollment trusts, holds no PEM certificate",
		} {
			_, _, err := enrollReach(context.Background(), &Env{DialControl: trusted.dial}, enrollTarget{origin: "https://control.example.invalid", caFile: file, caFrom: "the CA"})
			if err == nil || err.Error() != want {
				t.Fatalf("%s: %v, want %q", file, err, want)
			}
		}
	})
}

// installAt makes an install request whose server CA is pki's.
func installAt(t *testing.T, dir string, pki reachPKI, enrollURL string) InstallRequest {
	t.Helper()
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	req.ControlURL = testAgentOrigin
	req.EnrollURL = enrollURL
	req.ServerCA = pki.caFile
	return req
}

func Test6_3_InstallChecksControlsEnrollmentAddressBeforeChangingTheHost(t *testing.T) {
	for _, tc := range []struct{ enrollURL, addr, from string }{
		{testPublicOrigin, "control.example.invalid:8443", "--enroll-url"},
		{"", "control.example.invalid:9443", "--control-url"},
	} {
		t.Run(tc.from, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			calls := recordEnroll(t, env)
			pki := newReachPKI(t, dir)
			req := installAt(t, dir, pki, tc.enrollURL)
			var dialed []string
			closed := closedAddr(t)
			env.DialControl = func(ctx context.Context, network, addr string) (net.Conn, error) {
				dialed = append(dialed, addr)
				return dialAt(closed)(ctx, network, addr)
			}
			_, err := Install(context.Background(), env, req)
			e := AsError(err)
			want := "install could not open a trusted connection to control's enrollment address " + tc.addr + " (" + tc.from + "): nothing accepts connections there; install stopped before it changed anything on this host, so run it again once that is fixed"
			if e == nil || e.Exit != ExitDependency || e.Code != "DEPENDENCY_UNAVAILABLE" || e.Msg != want {
				t.Fatalf("got %+v\nwant %q", e, want)
			}
			if strings.Join(dialed, " ") != tc.addr {
				t.Fatalf("dialed %v", dialed)
			}
			if len(*calls) != 0 {
				t.Fatalf("enrolled after the check failed: %+v", *calls)
			}
			l := env.Layout
			for _, path := range []string{l.InstallDir, l.EtcDir, l.StateDir, l.journalFile()} {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("%s exists after the check failed: %v", path, err)
				}
			}
			if _, err := os.Stat(req.TokenFile); err != nil {
				t.Fatalf("token file: %v", err)
			}
		})
	}
	t.Run("answers", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		calls := recordEnroll(t, env)
		pki := newReachPKI(t, dir)
		srv := startReachServer(t, tlsServe(&tls.Config{Certificates: []tls.Certificate{pki.leaf(t, "control.example.invalid", time.Now().Add(time.Hour))}}))
		env.DialControl = srv.dial
		req := installAt(t, dir, pki, testPublicOrigin)
		if _, err := Install(context.Background(), env, req); err != nil {
			t.Fatal(err)
		}
		dialed, _ := srv.record()
		if strings.Join(dialed, " ") != "control.example.invalid:8443" || len(*calls) != 1 {
			t.Fatalf("dialed %v, enrolled %+v", dialed, *calls)
		}
		if sent := srv.waitSent(t, 1); len(sent) != 1 || sent[0] != 0 {
			t.Fatalf("the check sent bytes after the handshake: %v", sent)
		}
		// A second run with the identity in place enrolls nothing and
		// checks nothing.
		if _, err := Install(context.Background(), env, req); err != nil {
			t.Fatal(err)
		}
		if dialed, _ := srv.record(); len(dialed) != 1 {
			t.Fatalf("a run that does not enroll checked control: %v", dialed)
		}
	})
}

func Test6_2_ReenrollChecksControlsEnrollmentAddressBeforeStoppingAService(t *testing.T) {
	setup := func(t *testing.T, enrollURL string) (*Env, reachPKI, string, *[]enrollCall) {
		t.Helper()
		dir := t.TempDir()
		env := baseEnv(t, dir)
		calls := recordEnroll(t, env)
		pki := newReachPKI(t, dir)
		if _, err := Install(context.Background(), env, installAt(t, dir, pki, enrollURL)); err != nil {
			t.Fatal(err)
		}
		token := filepath.Join(dir, "token-re")
		writeToken(t, token)
		return env, pki, token, calls
	}
	stillServing := func(t *testing.T, env *Env, token string) {
		t.Helper()
		for _, unit := range startOrder {
			if state, _ := env.Services.Active(context.Background(), unit); state != "active" {
				t.Fatalf("%s is %s after the check failed", unit, state)
			}
		}
		if !identityPresent(env.Layout) {
			t.Fatal("the identity was moved after the check failed")
		}
		if _, err := os.Stat(token); err != nil {
			t.Fatalf("token file: %v", err)
		}
	}
	const kept = "; reenroll stopped before it stopped any service, so the node keeps serving with its current identity"
	for _, tc := range []struct {
		name, installEnroll, flag, addr, from string
	}{
		{"recorded enroll_url", testPublicOrigin, "", "control.example.invalid:8443", "the enroll_url recorded in %first"},
		{"agent.json control_url", "", "", "control.example.invalid:9443", "control_url in %agent"},
		{"--enroll-url", testPublicOrigin, "https://enroll.example.invalid", "enroll.example.invalid:443", "--enroll-url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _, token, calls := setup(t, tc.installEnroll)
			before := len(*calls)
			closed := closedAddr(t)
			var dialed []string
			env.DialControl = func(ctx context.Context, network, addr string) (net.Conn, error) {
				dialed = append(dialed, addr)
				return dialAt(closed)(ctx, network, addr)
			}
			_, err := ReenrollAt(context.Background(), env, token, tc.flag)
			from := strings.NewReplacer("%first", env.Layout.firstbootFile(), "%agent", env.Layout.agentConfig()).Replace(tc.from)
			want := "reenroll could not open a trusted connection to control's enrollment address " + tc.addr + " (" + from + "): nothing accepts connections there" + kept + "; run it again once that is fixed"
			e := AsError(err)
			if e == nil || e.Exit != ExitDependency || e.Code != "DEPENDENCY_UNAVAILABLE" || e.Msg != want {
				t.Fatalf("got %+v\nwant %q", e, want)
			}
			if strings.Join(dialed, " ") != tc.addr || len(*calls) != before {
				t.Fatalf("dialed %v, enroll calls %d then %d", dialed, before, len(*calls))
			}
			stillServing(t, env, token)
		})
	}
	t.Run("installed CA gone", func(t *testing.T) {
		env, _, token, _ := setup(t, testPublicOrigin)
		env.DialControl = dialAt(closedAddr(t))
		if err := os.Remove(env.Layout.serverCA()); err != nil {
			t.Fatal(err)
		}
		_, err := Reenroll(context.Background(), env, token)
		want := "failed: cannot read the installed control server CA " + env.Layout.serverCA() + ", which enrollment trusts: there is no such file" + kept
		if err == nil || err.Error() != want {
			t.Fatalf("got %v\nwant %q", err, want)
		}
		stillServing(t, env, token)
	})
	t.Run("agent.json names no control URL", func(t *testing.T) {
		env, _, token, calls := setup(t, "")
		raw, err := os.ReadFile(env.Layout.agentConfig())
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		delete(cfg, "control_url")
		raw, err = json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(env.Layout.agentConfig(), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		var dialed []string
		env.DialControl = func(ctx context.Context, network, addr string) (net.Conn, error) {
			dialed = append(dialed, addr)
			return nil, errors.New("TEST ONLY: no dial expected")
		}
		before := len(*calls)
		_, err = Reenroll(context.Background(), env, token)
		if err == nil || !strings.Contains(err.Error(), "control_url") || len(dialed) != 0 || len(*calls) != before {
			t.Fatalf("missing default origin: dialed %v, enroll calls %d then %d, error %v", dialed, before, len(*calls), err)
		}
		stillServing(t, env, token)
	})
	t.Run("answers", func(t *testing.T) {
		env, pki, token, calls := setup(t, testPublicOrigin)
		srv := startReachServer(t, tlsServe(&tls.Config{Certificates: []tls.Certificate{pki.leaf(t, "control.example.invalid", time.Now().Add(time.Hour))}}))
		env.DialControl = srv.dial
		before := len(*calls)
		if _, err := Reenroll(context.Background(), env, token); err != nil {
			t.Fatal(err)
		}
		dialed, _ := srv.record()
		if strings.Join(dialed, " ") != "control.example.invalid:8443" || len(*calls) != before+1 {
			t.Fatalf("dialed %v, enroll calls %d then %d", dialed, before, len(*calls))
		}
	})
}
