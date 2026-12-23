package control

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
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

// Members' NetBird apps connect to the NetBird management host, the host of
// netbird_url, rather than to public_origin. These gauges tell monitoring what
// those apps are served there.
const (
	netbirdCertificateMetric = "fvpn_control_netbird_tls_not_after_seconds"
	netbirdCheckMetric       = "fvpn_control_netbird_tls_check_success"
)

// Members sign in at the identity provider, the host of oidc_issuer, before
// they reach the portal or connect a NetBird app. These gauges tell monitoring
// what a member's browser is served there.
const (
	issuerCertificateMetric = "fvpn_control_oidc_issuer_tls_not_after_seconds"
	issuerCheckMetric       = "fvpn_control_oidc_issuer_tls_check_success"
)

// checkTarget names what one frontCheck watches: its gauges and their help,
// and the fixed messages it logs.
type checkTarget struct {
	name                       string
	notAfterName, notAfterHelp string
	successName, successHelp   string
	failed, passed, notStarted string
}

var (
	publicOriginTarget = checkTarget{
		name:         "public origin",
		notAfterName: frontCertificateMetric,
		notAfterHelp: "Earliest NotAfter, in Unix seconds, of the chain the HTTPS front at public_origin presented at the last check that received one: the verified chain without its trust anchor, or every certificate served when verification failed.",
		successName:  frontCheckMetric,
		successHelp:  "1 when the last TLS handshake to public_origin verified against the system roots for its host name, 0 when it failed or did not connect.",
		failed:       "public origin TLS check failed",
		passed:       "public origin TLS check passed",
	}
	netbirdTarget = checkTarget{
		name:         "NetBird management",
		notAfterName: netbirdCertificateMetric,
		notAfterHelp: "Earliest NotAfter, in Unix seconds, of the chain the NetBird management host from netbird_url presented at the last check that received one: the verified chain without its trust anchor, or every certificate served when verification failed.",
		successName:  netbirdCheckMetric,
		successHelp:  "1 when the last TLS handshake to the NetBird management host from netbird_url verified against the system roots for its host name, 0 when it failed or did not connect.",
		failed:       "NetBird management TLS check failed",
		passed:       "NetBird management TLS check passed",
		notStarted:   "NetBird management TLS check not started",
	}
	issuerTarget = checkTarget{
		name:         "identity provider",
		notAfterName: issuerCertificateMetric,
		notAfterHelp: "Earliest NotAfter, in Unix seconds, of the chain the identity provider host from oidc_issuer presented at the last check that received one: the verified chain without its trust anchor, or every certificate served when verification failed.",
		successName:  issuerCheckMetric,
		successHelp:  "1 when the last TLS handshake to the identity provider host from oidc_issuer verified against the system roots for its host name, 0 when it failed or did not connect.",
		failed:       "identity provider TLS check failed",
		passed:       "identity provider TLS check passed",
		notStarted:   "identity provider TLS check not started",
	}
)

// frontCheck makes a TLS handshake to the public origin, the NetBird
// management host or the identity provider, the way a member's browser or
// NetBird app does, and records what it was served. It sends no request.
type frontCheck struct {
	target        checkTarget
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
	host, address, err := checkAddress(origin)
	switch {
	case errors.Is(err, errCheckHostNotASCII):
		return nil, errors.New("public_origin host must be printable ASCII; write an internationalized name in punycode")
	case err != nil:
		return nil, errors.New("public_origin must be an HTTPS origin")
	}
	return newCheck(publicOriginTarget, host, address, interval, registry, logger)
}

// netbirdCheckRunner returns the runner that checks the certificate the NetBird
// management host from netbird_url serves, on the same interval as the front
// check, or nil when public_origin_tls_check_seconds is not set or
// newNetBirdCheck starts no check.
func netbirdCheckRunner(publicOrigin, netbirdURL string, seconds *int, registry *prometheus.Registry, logger *slog.Logger) (func(context.Context) error, error) {
	if seconds == nil {
		return nil, nil
	}
	check, err := newNetBirdCheck(publicOrigin, netbirdURL, time.Duration(*seconds)*time.Second, registry, logger)
	if check == nil || err != nil {
		return nil, err
	}
	return check.run, nil
}

// newNetBirdCheck returns nil, registering nothing, when there is no
// netbird_url, which is how control runs without a members configuration; when
// netbird_url is not an HTTPS URL whose host is printable ASCII, which members
// configuration validation already rules out for the scheme; and when its host
// and port are public_origin's, which the front check already covers.
func newNetBirdCheck(publicOrigin, netbirdURL string, interval time.Duration, registry *prometheus.Registry, logger *slog.Logger) (*frontCheck, error) {
	return newHostCheck(netbirdTarget, netbirdURL, []string{publicOrigin}, interval, registry, logger)
}

// issuerCheckRunner returns the runner that checks the certificate the
// identity provider host from oidc_issuer serves, on the same interval as the
// front check, or nil when public_origin_tls_check_seconds is not set or
// newIssuerCheck starts no check.
func issuerCheckRunner(publicOrigin, netbirdURL, oidcIssuer string, seconds *int, registry *prometheus.Registry, logger *slog.Logger) (func(context.Context) error, error) {
	if seconds == nil {
		return nil, nil
	}
	check, err := newIssuerCheck(publicOrigin, netbirdURL, oidcIssuer, time.Duration(*seconds)*time.Second, registry, logger)
	if check == nil || err != nil {
		return nil, err
	}
	return check.run, nil
}

// newIssuerCheck returns nil, registering nothing, when there is no
// oidc_issuer; when oidc_issuer is not an HTTPS URL whose host is printable
// ASCII, which control configuration validation already rules out for the
// scheme; and when its host and port are public_origin's or netbird_url's, as
// with an issuer NetBird embeds, because the front check or the NetBird check
// already covers that endpoint.
func newIssuerCheck(publicOrigin, netbirdURL, oidcIssuer string, interval time.Duration, registry *prometheus.Registry, logger *slog.Logger) (*frontCheck, error) {
	return newHostCheck(issuerTarget, oidcIssuer, []string{publicOrigin, netbirdURL}, interval, registry, logger)
}

// newHostCheck returns target's check of the host of raw, or nil, registering
// nothing, when raw is empty, when raw is not an HTTPS URL whose host is
// printable ASCII, which it logs with a fixed reason, or when raw's endpoint is
// that of one of covered, URLs whose endpoints other checks already watch.
func newHostCheck(target checkTarget, raw string, covered []string, interval time.Duration, registry *prometheus.Registry, logger *slog.Logger) (*frontCheck, error) {
	if raw == "" {
		return nil, nil
	}
	host, address, err := checkAddress(raw)
	if err != nil {
		// Never log the host: it may be the reason the check did not start.
		reason := "not_https_url"
		if errors.Is(err, errCheckHostNotASCII) {
			reason = "host_not_ascii"
		}
		if logger != nil {
			logger.Warn(target.notStarted, "reason", reason)
		}
		return nil, nil
	}
	for _, other := range covered {
		if _, endpoint, err := checkAddress(other); err == nil && sameEndpoint(endpoint, address) {
			return nil, nil
		}
	}
	return newCheck(target, host, address, interval, registry, logger)
}

// sameEndpoint reports whether two host:port addresses from checkAddress name
// the same endpoint: host names compare without case or a trailing dot, IP
// literals in their canonical form, and ports as numbers.
func sameEndpoint(a, b string) bool {
	aHost, aPort, aErr := net.SplitHostPort(a)
	bHost, bPort, bErr := net.SplitHostPort(b)
	if aErr != nil || bErr != nil {
		return strings.EqualFold(a, b)
	}
	return endpointHost(aHost) == endpointHost(bHost) && endpointPort(aPort) == endpointPort(bPort)
}

func endpointHost(host string) string {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().String()
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func endpointPort(port string) string {
	if n, err := strconv.ParseUint(port, 10, 16); err == nil {
		return strconv.FormatUint(n, 10)
	}
	return port
}

var (
	errCheckURL          = errors.New("not an HTTPS URL with a host")
	errCheckHostNotASCII = errors.New("host is not printable ASCII")
)

// checkAddress returns the host a check verifies and the host and port it
// dials, 443 when raw names no port. The host becomes a metric label and the
// TLS server name. A label must be valid UTF-8 or the first sample panics, so
// accept printable ASCII only; an internationalized name goes in its punycode
// form.
func checkAddress(raw string) (host, address string, err error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", "", errCheckURL
	}
	for _, b := range []byte(u.Hostname()) {
		if b <= ' ' || b > '~' {
			return "", "", errCheckHostNotASCII
		}
	}
	if !config.SafeHTTPSHost(u) {
		return "", "", errCheckURL
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return u.Hostname(), net.JoinHostPort(u.Hostname(), port), nil
}

// newCheck registers target's gauges and returns its check of host at address.
func newCheck(target checkTarget, host, address string, interval time.Duration, registry *prometheus.Registry, logger *slog.Logger) (*frontCheck, error) {
	if interval <= 0 {
		return nil, fmt.Errorf("%s TLS check interval must be positive", target.name)
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(discardWriter{}, nil))
	}
	check := &frontCheck{
		target:   target,
		host:     host,
		address:  address,
		interval: interval,
		dial:     (&net.Dialer{}).DialContext,
		notAfter: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: target.notAfterName, Help: target.notAfterHelp}, []string{"host"}),
		success:  prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: target.successName, Help: target.successHelp}, []string{"host"}),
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
		f.logger.WarnContext(ctx, f.target.failed, "host", f.host, "reason", frontFailureReason(err))
	} else if f.healthy == nil || !*f.healthy {
		f.logger.InfoContext(ctx, f.target.passed, "host", f.host)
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
