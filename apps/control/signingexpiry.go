package control

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/TED-H-com/Freedom-VPN/internal/signing"
)

// signingKeyExpiryMetric tells monitoring, for each purpose of vault key that
// control signs, issues or seals with, when it stops having a usable key of
// that purpose. Past that time control cannot sign that kind of envelope,
// issue node certificates or seal bootstrap secrets, and nodes waiting for a
// new lease or desired state fail closed.
const signingKeyExpiryMetric = "fvpn_control_signing_key_not_after_seconds"

const (
	// signingKeyReadInterval is how often control rereads the vault's key
	// ledger, so a rotation made with fvpn-vault-keys shows within a minute.
	signingKeyReadInterval = time.Minute
	// signingKeyReadTimeout bounds one read, including waiting for the
	// vault's lock while another process changes it.
	signingKeyReadTimeout = 5 * time.Second
)

var (
	errSigningKeyLedgerLocked     = errors.New("the vault stayed locked for the whole read")
	errSigningKeyLedgerUnreadable = errors.New("cannot read the vault key ledger")
)

// signingKeyPurposes are the purposes fvpn-vault-keys rotates: the four
// envelope purposes, the node CA key and the bootstrap secret key. Release
// keys are offline roots control never signs with, so they are not exported.
var signingKeyPurposes = []signing.Purpose{signing.DesiredState, signing.Lease, signing.Recovery, signing.LedgerEpoch, signing.NodeCA, signing.BootstrapSecret}

// keyLedger is the part of the file vault the gauge reads. Snapshot never
// opens private key files.
type keyLedger interface {
	Snapshot(context.Context) (signing.FileSnapshot, error)
}

// signingKeyExpiry exports, for each purpose in signingKeyPurposes, the
// NotAfter of the key control would use now, in Unix seconds, or 0 when it
// has none. A vault holds at most one active key per purpose. For node-ca the
// key must also be the configured ca_key_id, since that is the only key
// control issues node certificates with.
type signingKeyExpiry struct {
	vault    keyLedger
	caKeyID  string
	interval time.Duration
	timeout  time.Duration
	now      func() time.Time
	gauge    *prometheus.GaugeVec
	logger   *slog.Logger
	// reported is the failure last logged, so a lasting failure logs once.
	reported error
}

func newSigningKeyExpiry(registry *prometheus.Registry, vault keyLedger, caKeyID string, logger *slog.Logger) (*signingKeyExpiry, error) {
	gauge := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: signingKeyExpiryMetric, Help: "Unix time at which control's usable vault key of this purpose expires, or 0 when control has no usable key of this purpose or cannot read the vault."}, []string{"purpose"})
	if err := registry.Register(gauge); err != nil {
		return nil, err
	}
	return &signingKeyExpiry{vault: vault, caKeyID: caKeyID, interval: signingKeyReadInterval, timeout: signingKeyReadTimeout, now: time.Now, gauge: gauge, logger: logger}, nil
}

// read sets every purpose from one ledger read. When the ledger cannot be
// read every purpose reads 0, because control cannot sign with it either. A
// read cut short because control is stopping changes nothing, so a scrape
// during shutdown does not see keys that are still valid as expired.
func (s *signingKeyExpiry) read(ctx context.Context) error {
	readCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	snapshot, err := s.vault.Snapshot(readCtx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, purpose := range signingKeyPurposes {
			s.gauge.WithLabelValues(string(purpose)).Set(0)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return errSigningKeyLedgerLocked
		}
		return errSigningKeyLedgerUnreadable
	}
	now := s.now()
	notAfter := map[signing.Purpose]time.Time{}
	for _, k := range snapshot.Keys {
		if !k.UsableAt(now) || (k.Purpose == signing.NodeCA && k.ID != s.caKeyID) {
			continue
		}
		if k.NotAfter.After(notAfter[k.Purpose]) {
			notAfter[k.Purpose] = k.NotAfter
		}
	}
	for _, purpose := range signingKeyPurposes {
		value := 0.0
		if t, ok := notAfter[purpose]; ok {
			value = float64(t.Unix())
		}
		s.gauge.WithLabelValues(string(purpose)).Set(value)
	}
	return nil
}

// run rereads the ledger on every interval until ctx ends. A failed read is
// logged and never stops control.
func (s *signingKeyExpiry) run(ctx context.Context) error {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		err := s.read(ctx)
		if ctx.Err() != nil {
			return nil
		}
		s.log(ctx, err)
	}
}

// log reports a failure only when it differs from the failure last reported.
// It carries a fixed reason, never the vault path or key identifiers.
func (s *signingKeyExpiry) log(ctx context.Context, err error) {
	if err == nil {
		s.reported = nil
		return
	}
	if errors.Is(err, s.reported) {
		return
	}
	s.reported = err
	if s.logger != nil {
		s.logger.WarnContext(ctx, "control signing key expiry read failed", "reason", err.Error())
	}
}
