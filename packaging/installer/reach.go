package installer

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"syscall"
	"time"
)

// The check waits as long as fvpn-agent's control client does before it
// gives up: 5 seconds to connect and 5 more for the TLS handshake.
const (
	reachDialTimeout      = 5 * time.Second
	reachHandshakeTimeout = 5 * time.Second
)

// enrollTarget is the address enrollment will use and where it came from,
// for the words when it cannot be reached.
type enrollTarget struct {
	origin string // https://host[:port]
	from   string // the flag or file that named origin
	caFile string // the CA file enrollment trusts
	caFrom string // how the words name caFile
}

// enrollReach opens a TLS connection to the enrollment origin the way
// fvpn-agent enroll does (§6.1): a direct connection with no proxy, the
// server CA file as the only trust root, TLS 1.2 or later and the host
// name checked against control's certificate. It sends nothing on the
// connection and closes it after the handshake. It returns the address it
// dialled and, when the connection could not be opened, the reason in
// words. With no dialer (a unit test without DialControl) it checks
// nothing.
func enrollReach(ctx context.Context, env *Env, t enrollTarget) (addr, reason string, err error) {
	dial := env.dialControl()
	if dial == nil {
		return "", "", nil
	}
	pem, err := os.ReadFile(t.caFile)
	if err != nil {
		return "", "", errf(ExitFailed, "failed", "cannot read %s, which enrollment trusts: %s", t.caFrom, fileWords(err))
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return "", "", errf(ExitFailed, "failed", "%s, which enrollment trusts, holds no PEM certificate", t.caFrom)
	}
	u, err := url.Parse(t.origin)
	if err != nil || u.Hostname() == "" {
		return "", "", errf(ExitFailed, "failed", "%s is not an https origin", t.from)
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	addr = net.JoinHostPort(u.Hostname(), port)
	dctx, cancel := context.WithTimeout(ctx, reachDialTimeout)
	raw, err := dial(dctx, "tcp", addr)
	cancel()
	if err != nil {
		return addr, reachWords(err, t, "the connection failed"), nil
	}
	defer raw.Close()
	conn := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: u.Hostname()})
	hctx, cancel := context.WithTimeout(ctx, reachHandshakeTimeout)
	defer cancel()
	if err := conn.HandshakeContext(hctx); err != nil {
		return addr, reachWords(err, t, "the TLS handshake failed"), nil
	}
	_ = conn.Close()
	return addr, "", nil
}

func (e *Env) dialControl() func(ctx context.Context, network, addr string) (net.Conn, error) {
	switch {
	case e != nil && e.DialControl != nil:
		return e.DialControl
	case e != nil && e.AllowHost:
		d := &net.Dialer{Timeout: reachDialTimeout}
		return d.DialContext
	}
	return nil
}

// reachWords says why the connection could not be opened. It never
// repeats the error, which can carry addresses from the resolver.
func reachWords(err error, t enrollTarget, fallback string) string {
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var dns *net.DNSError
	var timeout interface{ Timeout() bool }
	switch {
	case errors.As(err, &unknown):
		return "its TLS certificate is signed by an authority that " + t.caFrom + " does not name"
	case errors.As(err, &host):
		return "its TLS certificate does not name that host"
	case errors.As(err, &invalid):
		return "its TLS certificate is expired or not valid for a server"
	case errors.As(err, &verify):
		return "its TLS certificate could not be verified with " + t.caFrom
	case errors.As(err, &record):
		return "something answers there but does not speak TLS"
	case errors.As(err, &dns):
		return "the host name did not resolve"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "it did not answer in time"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "nothing accepts connections there"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "this host has no route to it"
	}
	return fallback
}

// installReach checks control's enrollment address before install changes
// the host. Install enrolls at --enroll-url when it is set and at
// --control-url otherwise.
func installReach(ctx context.Context, env *Env, req InstallRequest) error {
	t := enrollTarget{origin: req.ControlURL, from: "--control-url", caFile: req.ServerCA, caFrom: "the control server CA " + req.ServerCA + " (--server-ca)"}
	if req.EnrollURL != "" {
		t.origin, t.from = req.EnrollURL, "--enroll-url"
	}
	addr, reason, err := enrollReach(ctx, env, t)
	if err != nil || reason == "" {
		return err
	}
	return errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "install could not open a trusted connection to control's enrollment address %s (%s): %s; install stopped before it changed anything on this host, so run it again once that is fixed", addr, t.from, reason)
}

// reenrollReach checks control's enrollment address before reenroll stops
// a service, so a node whose control cannot be reached keeps serving with
// the identity it has. target is --enroll-url or the recorded enroll_url;
// empty means agent.json's control_url, and when agent.json gives none the
// check is left to enrollment itself.
func reenrollReach(ctx context.Context, env *Env, l Layout, target, from string) error {
	t := enrollTarget{origin: target, from: from, caFile: l.serverCA(), caFrom: "the installed control server CA " + l.serverCA()}
	if target == "" {
		current, ok := agentControlURL(l)
		if !ok {
			return nil
		}
		t.origin, t.from = current, "control_url in "+l.agentConfig()
	}
	addr, reason, err := enrollReach(ctx, env, t)
	if err != nil {
		return errf(ExitFailed, "failed", "%s; reenroll stopped before it stopped any service, so the node keeps serving with its current identity", AsError(err).Msg)
	}
	if reason == "" {
		return nil
	}
	return errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "reenroll could not open a trusted connection to control's enrollment address %s (%s): %s; reenroll stopped before it stopped any service, so the node keeps serving with its current identity; run it again once that is fixed", addr, t.from, reason)
}

// agentControlURL reads agent.json's control_url, the origin fvpn-agent
// enrolls at when no enroll_url is recorded.
func agentControlURL(l Layout) (string, bool) {
	raw, err := os.ReadFile(l.agentConfig())
	if err != nil {
		return "", false
	}
	var cfg struct {
		ControlURL string `json:"control_url"`
	}
	if json.Unmarshal(raw, &cfg) != nil || cfg.ControlURL == "" {
		return "", false
	}
	return cfg.ControlURL, true
}
