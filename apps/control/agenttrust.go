package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

var (
	errAgentCAUnreadable = errors.New("cannot read the agent CA file")
	errAgentCAEmpty      = errors.New("the agent CA file holds no certificate")
	errAgentCAUnparsable = errors.New("the agent CA file holds a certificate that cannot be parsed")
	errAgentCANotCA      = errors.New("the agent CA file holds a certificate that is not a CA")
	errAgentCANoneValid  = errors.New("no certificate in the agent CA file is valid now")
)

// agentTrust holds the node client CA bundle the agent listener verifies
// node certificates against. Control rereads agent_ca_file on the same
// interval as its own pair, so an operator can add the next node CA before a
// rotation, or drop a retired one, without a restart. A bundle it refuses
// leaves the working one in place.
type agentTrust struct {
	file     string
	interval time.Duration
	now      func() time.Time
	identity func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	// current is the bundle being trusted, with its own handshake
	// configuration.
	current atomic.Pointer[agentBundle]
	// tried and served work as they do for serverIdentity.
	tried, served [sha256.Size]byte
	// notAfter is the earliest expiry in the trusted bundle.
	notAfter time.Time
	expiry   prometheus.Gauge
	logger   *slog.Logger
	reported error
}

// agentBundle is one trusted bundle: the agent listener's handshake
// configuration for it, and the digests of its CA certificates.
type agentBundle struct {
	config *tls.Config
	roots  map[[sha256.Size]byte]bool
}

// trustsAny reports whether one of a connection's verified chains ends at a
// CA in this bundle.
func (b *agentBundle) trustsAny(chains [][]*x509.Certificate) bool {
	for _, chain := range chains {
		if len(chain) > 0 && b.roots[sha256.Sum256(chain[len(chain)-1].Raw)] {
			return true
		}
	}
	return false
}

// parseAgentCA returns every certificate in a PEM bundle. Like
// x509.CertPool.AppendCertsFromPEM it ignores blocks that are not plain
// CERTIFICATE blocks, but it refuses a bundle with a certificate that does not
// parse or is not a CA, or with no certificate at all, rather than skipping
// what it cannot use. pem.Decode passes over a block it cannot decode and
// stops at one with no end line, so a bundle with more BEGIN lines than
// decoded blocks, as a file cut off while it is written has, is refused too.
func parseAgentCA(data []byte) ([]*x509.Certificate, error) {
	begins := bytes.Count(data, []byte("-----BEGIN "))
	blocks := 0
	var certificates []*x509.Certificate
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			break
		}
		blocks++
		if block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			continue
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, errAgentCAUnparsable
		}
		if !certificate.BasicConstraintsValid || !certificate.IsCA {
			return nil, errAgentCANotCA
		}
		certificates = append(certificates, certificate)
	}
	if blocks != begins {
		return nil, errAgentCAUnparsable
	}
	if len(certificates) == 0 {
		return nil, errAgentCAEmpty
	}
	return certificates, nil
}

// loadAgentTrust reads the bundle at startup and returns it with its bytes,
// which the expiry gauge reads. Control refuses to start without a bundle that
// parses; it does not check the dates at startup, so an expired node CA does
// not also take the public listener down.
func loadAgentTrust(file string, identity func(*tls.ClientHelloInfo) (*tls.Certificate, error)) (*agentTrust, []byte, error) {
	t := &agentTrust{file: file, interval: serverIdentityReloadInterval, now: time.Now, identity: identity}
	data, err := readPEM(file, errAgentCABounds, errors.New("cannot read agent CA"))
	if err != nil {
		return nil, nil, err
	}
	certificates, err := parseAgentCA(data)
	if err != nil {
		return nil, nil, errors.New("invalid agent CA")
	}
	t.current.Store(t.bundle(certificates))
	t.notAfter = earliestCertificate(certificates)
	t.tried = sha256.Sum256(data)
	t.served = t.tried
	return t, data, nil
}

// bundle builds the agent listener's handshake configuration for one bundle.
// Node certificates are verified against it by crypto/tls, so the agent
// middleware keeps reading the verified chain. crypto/tls also checks a
// resumed session's chain against the configuration returned for that
// handshake, so a node whose CA was dropped cannot come back on a session
// ticket from before the reload.
func (t *agentTrust) bundle(certificates []*x509.Certificate) *agentBundle {
	pool := x509.NewCertPool()
	roots := make(map[[sha256.Size]byte]bool, len(certificates))
	for _, certificate := range certificates {
		pool.AddCert(certificate)
		roots[sha256.Sum256(certificate.Raw)] = true
	}
	c := agentTLSConfig(t.identity, pool)
	// http.Server offers HTTP/2 and HTTP/1.1 on the configuration it is
	// given, but crypto/tls negotiates with the configuration returned per
	// handshake, so it offers them here. Control's servers set no Protocols,
	// so this is what they offered before.
	c.NextProtos = []string{"h2", "http/1.1"}
	return &agentBundle{config: c, roots: roots}
}

// listenerConfig is the agent listener's tls.Config: every handshake takes the
// configuration for the bundle trusted at that moment.
func (t *agentTrust) listenerConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return t.current.Load().config, nil
	}}
}

// requireTrustedChain refuses a request whose node certificate no longer
// chains to a CA in the trusted bundle, and closes its connection.
// crypto/tls checks the bundle only when a connection is made, and agents
// keep theirs open between heartbeats, so without this a node of a dropped CA
// would stay connected until its connection broke. On the closed connection's
// next handshake the node is refused by crypto/tls.
func (t *agentTrust) requireTrustedChain(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil && !t.current.Load().trustsAny(r.TLS.VerifiedChains) {
			w.Header().Set("Connection", "close")
			apierr.Write(w, r, apierr.New(apierr.Unauthenticated, "Verified client certificate required."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// reload rereads the bundle. It reports true when it replaced the trusted
// bundle, and an error when the file could not be read or held a bundle it
// refused. As for serverIdentity, bytes already refused for their contents
// are not parsed again, and a bundle refused for its dates is tried again on
// every interval.
func (t *agentTrust) reload() (bool, error) {
	data, err := readPEM(t.file, errAgentCABounds, errAgentCAUnreadable)
	if err != nil {
		return false, err
	}
	digest := sha256.Sum256(data)
	if digest == t.tried {
		return false, nil
	}
	if digest == t.served {
		t.tried = digest
		return false, nil
	}
	certificates, err := parseAgentCA(data)
	if err != nil {
		t.tried = digest
		return false, err
	}
	// A bundle with no CA valid now would refuse every node, so it is not
	// taken in place of one that may still work. A bundle that keeps one
	// valid CA beside an expired or future one is taken, as a rotation needs.
	if !hasCurrentAgentCA(certificates, t.now()) {
		return false, errAgentCANoneValid
	}
	t.current.Store(t.bundle(certificates))
	t.tried, t.served = digest, digest
	t.notAfter = earliestCertificate(certificates)
	if t.expiry != nil {
		t.expiry.Set(float64(t.notAfter.Unix()))
	}
	return true, nil
}

func earliestCertificate(certificates []*x509.Certificate) time.Time {
	earliest := certificates[0].NotAfter
	for _, certificate := range certificates[1:] {
		if certificate.NotAfter.Before(earliest) {
			earliest = certificate.NotAfter
		}
	}
	return earliest
}

// run rereads the bundle on every interval until ctx ends. A refused or
// unreadable bundle is logged and never stops control.
func (t *agentTrust) run(ctx context.Context) error {
	ticker := time.NewTicker(t.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		changed, err := t.reload()
		t.log(ctx, changed, err)
	}
}

// log reports a replaced bundle with the expiry the gauge now shows, and a
// failure only when it differs from the failure last reported. It never logs
// file contents or certificate names; a failure carries only a fixed reason.
func (t *agentTrust) log(ctx context.Context, changed bool, err error) {
	if err == nil {
		t.reported = nil
		if changed && t.logger != nil {
			t.logger.InfoContext(ctx, "control agent CA reloaded", "not_after", t.notAfter.UTC().Format(time.RFC3339))
		}
		return
	}
	if errors.Is(err, t.reported) {
		return
	}
	t.reported = err
	if t.logger != nil {
		t.logger.WarnContext(ctx, "control agent CA reload failed", "reason", err.Error())
	}
}

func hasCurrentAgentCA(certificates []*x509.Certificate, now time.Time) bool {
	for _, cert := range certificates {
		if !now.Before(cert.NotBefore) && !now.After(cert.NotAfter) {
			return true
		}
	}
	return false
}
