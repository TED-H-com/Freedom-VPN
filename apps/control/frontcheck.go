package control

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Members reach the portal and the API through the HTTPS front at
// public_origin, never through the pair control loads itself. These gauges
// tell monitoring what a member's browser is served there.
const (
	frontCertificateMetric = "fvpn_control_public_origin_tls_not_after_seconds"
	frontCheckMetric       = "fvpn_control_public_origin_tls_check_success"
	frontCheckTimeout      = 10 * time.Second
)

// frontCheck makes a TLS handshake to the public origin, the way a member's
// browser does, and records what it was served. It sends no request.
type frontCheck struct {
	host, address string
	interval      time.Duration
	// roots and now replace the system trust store and clock in tests; nil
	// means the system defaults.
	roots    *x509.CertPool
	now      func() time.Time
	dial     func(ctx context.Context, network, address string) (net.Conn, error)
	notAfter *prometheus.GaugeVec
	success  *prometheus.GaugeVec
	logger   *slog.Logger
	healthy  *bool
}

// frontCheckRunner returns the runner that checks the front's certificate, or
// nil when public_origin_tls_check_seconds is not set.
func frontCheckRunner(origin string, seconds *int, registry *prometheus.Registry, logger *slog.Logger) (func(context.Context) error, error) {
	if seconds == nil {
		return nil, nil
	}
	check, err := newFrontCheck(origin, time.Duration(*seconds)*time.Second, registry, logger)
	if err != nil {
		return nil, err
	}
	return check.run, nil
}

func newFrontCheck(origin string, interval time.Duration, registry *prometheus.Registry, logger *slog.Logger) (*frontCheck, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return nil, errors.New("public_origin must be an HTTPS origin")
	}
	// The host becomes a metric label and the TLS server name. A label must be
	// valid UTF-8 or the first sample panics, so accept printable ASCII only;
	// an internationalized name goes in its punycode form.
	for _, b := range []byte(u.Hostname()) {
		if b <= ' ' || b > '~' {
			return nil, errors.New("public_origin host must be printable ASCII; write an internationalized name in punycode")
		}
	}
	if interval <= 0 {
		return nil, errors.New("public origin TLS check interval must be positive")
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(discardWriter{}, nil))
	}
	check := &frontCheck{
		host:     u.Hostname(),
		address:  net.JoinHostPort(u.Hostname(), port),
		interval: interval,
		dial:     (&net.Dialer{}).DialContext,
		notAfter: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: frontCertificateMetric, Help: "Earliest NotAfter, in Unix seconds, of the chain the HTTPS front at public_origin presented at the last check that received one: the verified chain without its trust anchor, or every certificate served when verification failed."}, []string{"host"}),
		success:  prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: frontCheckMetric, Help: "1 when the last TLS handshake to public_origin verified against the system roots for its host name, 0 when it failed or did not connect."}, []string{"host"}),
		logger:   logger,
	}
	if err := registry.Register(check.notAfter); err != nil {
		return nil, err
	}
	if err := registry.Register(check.success); err != nil {
		return nil, err
	}
	return check, nil
}

// check makes one handshake. The NotAfter gauge keeps the last value it saw
// when a later check receives no chain, and is set even when the chain does
// not verify, so an expired or misissued certificate still shows its date.
// After a verified handshake it reads the verified chain, so an extra
// certificate the front sends but no browser uses cannot raise a false alarm.
func (f *frontCheck) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, frontCheckTimeout)
	defer cancel()
	raw, err := f.dial(ctx, "tcp", f.address)
	if err != nil {
		f.success.WithLabelValues(f.host).Set(0)
		return &frontConnectError{address: f.address, err: err}
	}
	conn := tls.Client(raw, &tls.Config{ServerName: f.host, RootCAs: f.roots, Time: f.now, MinVersion: tls.VersionTLS12})
	defer conn.Close()
	err = conn.HandshakeContext(ctx)
	var served []*x509.Certificate
	var unverified *tls.CertificateVerificationError
	switch {
	case err == nil:
		served = longestLivedChain(conn.ConnectionState().VerifiedChains)
	case errors.As(err, &unverified):
		served = unverified.UnverifiedCertificates
	}
	if earliest, ok := earliestServed(served); ok {
		f.notAfter.WithLabelValues(f.host).Set(float64(earliest.Unix()))
	}
	if err != nil {
		f.success.WithLabelValues(f.host).Set(0)
		return fmt.Errorf("TLS handshake with %s: %w", f.address, err)
	}
	f.success.WithLabelValues(f.host).Set(1)
	return nil
}

// longestLivedChain returns, among the verified chains, the one whose earliest
// NotAfter is latest, without its trust anchor, which comes from the trust
// store rather than from the front. A chain of one certificate is kept whole.
func longestLivedChain(chains [][]*x509.Certificate) []*x509.Certificate {
	var best []*x509.Certificate
	var bestEarliest time.Time
	for _, chain := range chains {
		if len(chain) > 1 {
			chain = chain[:len(chain)-1]
		}
		earliest, ok := earliestServed(chain)
		if ok && (best == nil || earliest.After(bestEarliest)) {
			best, bestEarliest = chain, earliest
		}
	}
	return best
}

// run checks at once and then on every interval until ctx ends. A failed check
// is logged and never stops control.
func (f *frontCheck) run(ctx context.Context) error {
	ticker := time.NewTicker(f.interval)
	defer ticker.Stop()
	for {
		err := f.check(ctx)
		if ctx.Err() != nil {
			return nil
		}
		f.log(ctx, err)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// log reports every failure, and a success only on the first check and after
// a failure, so the journal shows changes without one line per interval. Like
// the listeners, it never logs a TLS error string: those carry names and
// subjects from whatever certificate answered, so it logs a fixed reason.
func (f *frontCheck) log(ctx context.Context, err error) {
	if err != nil {
		f.logger.WarnContext(ctx, "public origin TLS check failed", "host", f.host, "reason", frontFailureReason(err))
	} else if f.healthy == nil || !*f.healthy {
		f.logger.InfoContext(ctx, "public origin TLS check passed", "host", f.host)
	}
	healthy := err == nil
	f.healthy = &healthy
}

// earliestServed returns the soonest NotAfter among the served certificates.
func earliestServed(certificates []*x509.Certificate) (time.Time, bool) {
	var earliest time.Time
	for _, certificate := range certificates {
		if earliest.IsZero() || certificate.NotAfter.Before(earliest) {
			earliest = certificate.NotAfter
		}
	}
	return earliest, !earliest.IsZero()
}

// frontFailureReason maps a failed check to a fixed reason for the log.
func frontFailureReason(err error) string {
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	var authority x509.UnknownAuthorityError
	var unverified *tls.CertificateVerificationError
	var connect *frontConnectError
	switch {
	case errors.As(err, &connect):
		return "connect"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "expired"
	case errors.As(err, &hostname):
		return "hostname"
	case errors.As(err, &authority):
		return "unknown_authority"
	case errors.As(err, &unverified):
		return "verification"
	default:
		return "handshake"
	}
}

// frontConnectError marks a check that never reached the front.
type frontConnectError struct {
	address string
	err     error
}

func (e *frontConnectError) Error() string { return fmt.Sprintf("connect to %s: %v", e.address, e.err) }
func (e *frontConnectError) Unwrap() error { return e.err }
