package control

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// serverIdentityReloadInterval is how often control rereads tls_certificate_file
// and tls_key_file. A renewed pair is served to new connections within one
// interval; connections already open keep the pair they were made with.
const serverIdentityReloadInterval = time.Minute

var (
	errIdentityUnreadable = errors.New("cannot read the certificate or key file")
	errIdentityNotAPair   = errors.New("the certificate and key do not form a pair")
	errIdentityNotYet     = errors.New("the certificate is not valid yet")
	errIdentityExpired    = errors.New("the certificate has expired")
)

// serverIdentity holds the pair both listeners serve. It starts with the pair
// read at startup and replaces it only with a pair that parses, matches its
// key and whose certificate is valid now, so a bad or half-written renewal
// leaves the working pair in place.
type serverIdentity struct {
	certificateFile, keyFile string
	interval                 time.Duration
	now                      func() time.Time
	current                  atomic.Pointer[tls.Certificate]
	// tried is the digest of the files' bytes last loaded or refused as not a
	// pair, so an unchanged file is not parsed again every interval; served
	// is the digest of the pair being served, so files put back to it after a
	// refusal are not loaded and reported as a new pair.
	tried, served [sha256.Size]byte
	expiry        prometheus.Gauge
	logger        *slog.Logger
	// reported is the failure last logged, so a lasting failure logs once.
	reported error
}

// loadServerIdentity reads the pair at startup. Control refuses to start
// without one, as it did before the pair could be reloaded.
func loadServerIdentity(certificateFile, keyFile string) (*serverIdentity, error) {
	s := &serverIdentity{certificateFile: certificateFile, keyFile: keyFile, interval: serverIdentityReloadInterval, now: time.Now}
	certificatePEM, keyPEM, err := s.read()
	if err != nil {
		if err != errIdentityUnreadable {
			return nil, err
		}
		return nil, errors.New("cannot load server TLS identity")
	}
	defer clear(keyPEM)
	pair, err := tls.X509KeyPair(certificatePEM, keyPEM)
	if err != nil {
		return nil, errors.New("cannot load server TLS identity")
	}
	s.current.Store(&pair)
	s.tried = identityDigest(certificatePEM, keyPEM)
	s.served = s.tried
	return s, nil
}

// certificate returns the pair being served now.
func (s *serverIdentity) certificate() tls.Certificate { return *s.current.Load() }

// getCertificate serves the current pair on every handshake; it is the
// tls.Config hook for both listeners.
func (s *serverIdentity) getCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return s.current.Load(), nil
}

func (s *serverIdentity) read() ([]byte, []byte, error) {
	certificatePEM, err := readPEM(s.certificateFile, "tls_certificate_file", errIdentityUnreadable)
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err := readPEM(s.keyFile, "tls_key_file", errIdentityUnreadable)
	if err != nil {
		return nil, nil, err
	}
	return certificatePEM, keyPEM, nil
}

// identityDigest hashes both files with the certificate's length first, so
// moving bytes between the two files changes the digest.
func identityDigest(certificatePEM, keyPEM []byte) [sha256.Size]byte {
	h := sha256.New()
	h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(certificatePEM))))
	h.Write(certificatePEM)
	h.Write(keyPEM)
	return [sha256.Size]byte(h.Sum(nil))
}

// reload rereads both files. It reports true when it replaced the served pair,
// and an error when the files could not be read or held a pair it refused.
// Bytes already loaded or refused as not a pair are not parsed again. A pair
// refused for its validity dates is tried again on every interval, because
// that refusal depends on the clock: a renewal refused while the host clock
// was wrong is taken once the clock is right.
func (s *serverIdentity) reload() (bool, error) {
	certificatePEM, keyPEM, err := s.read()
	if err != nil {
		return false, err
	}
	defer clear(keyPEM)
	digest := identityDigest(certificatePEM, keyPEM)
	if digest == s.tried {
		return false, nil
	}
	if digest == s.served {
		s.tried = digest
		return false, nil
	}
	pair, err := tls.X509KeyPair(certificatePEM, keyPEM)
	if err != nil {
		s.tried = digest
		return false, errIdentityNotAPair
	}
	leaf := pair.Leaf
	if leaf == nil {
		if leaf, err = x509.ParseCertificate(pair.Certificate[0]); err != nil {
			s.tried = digest
			return false, errIdentityNotAPair
		}
	}
	notAfter, ok := earliestNotAfter(pair.Certificate)
	if !ok {
		s.tried = digest
		return false, errIdentityNotAPair
	}
	// Only the served certificate's own dates are checked, as clients check
	// them; an expired extra certificate in the file is still reported by the
	// expiry gauge, which takes the earliest date in the chain.
	now := s.now()
	if now.Before(leaf.NotBefore) {
		return false, errIdentityNotYet
	}
	if now.After(leaf.NotAfter) {
		return false, errIdentityExpired
	}
	s.current.Store(&pair)
	s.tried, s.served = digest, digest
	if s.expiry != nil {
		s.expiry.Set(float64(notAfter.Unix()))
	}
	return true, nil
}

// run rereads the files on every interval until ctx ends. A refused or
// unreadable pair is logged and never stops control.
func (s *serverIdentity) run(ctx context.Context) error {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		changed, err := s.reload()
		s.log(ctx, changed, err)
	}
}

// log reports a replaced pair with the expiry the gauge now shows, and a
// failure only when it differs from the failure last reported. It never logs
// file contents or certificate names and subjects; a failure carries only a
// fixed reason.
func (s *serverIdentity) log(ctx context.Context, changed bool, err error) {
	if err == nil {
		s.reported = nil
		if changed && s.logger != nil {
			s.logger.InfoContext(ctx, "control TLS certificate reloaded", "not_after", time.Unix(int64(s.expiryValue()), 0).UTC().Format(time.RFC3339))
		}
		return
	}
	if errors.Is(err, s.reported) {
		return
	}
	s.reported = err
	if s.logger != nil {
		s.logger.WarnContext(ctx, "control TLS certificate reload failed", "reason", err.Error())
	}
}

// expiryValue returns the earliest NotAfter of the served chain in Unix seconds.
func (s *serverIdentity) expiryValue() float64 {
	notAfter, _ := earliestNotAfter(s.current.Load().Certificate)
	return float64(notAfter.Unix())
}
