// Package httpwire composes the node domains at the real HTTP boundary.
package httpwire

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/enrollment"
	"github.com/TED-H-com/Freedom-VPN/internal/fleetupdate"
	"github.com/TED-H-com/Freedom-VPN/internal/leases"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes"
	"github.com/TED-H-com/Freedom-VPN/internal/pki"
	"github.com/TED-H-com/Freedom-VPN/internal/releases"
	"github.com/TED-H-com/Freedom-VPN/internal/secretfile"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Runtime struct {
	testOnlyGrantEligibility func(pgx.Tx) leases.EntitlementReader

	ResolverDocuments nodes.ResolverDocumentSource
	Pool              *pgxpool.Pool
	PKI               *pki.Service
	Enrollment        *enrollment.Service
	Nodes             *nodes.Service
	Releases          *releases.Service
	Fleet             *fleetupdate.Service
	Provider          signing.Provider
	Config            config.Nodes
}

// Option configures a Runtime at construction, before it serves requests.
type Option func(*Runtime)

// WithTestOnlyGrantEligibilityReaderFactory is TEST ONLY: override eligibility
// for future serving leases, never desired-state compilation. The factory runs
// once per renewal transaction and must return a non-nil reader whose eligibility
// is stable throughout that renewal. It must not retain the transaction.
// A nil factory keeps the production DB reader. Production composition roots
// must not set this option; it has no configuration or HTTP control surface.
func WithTestOnlyGrantEligibilityReaderFactory(factory func(pgx.Tx) leases.EntitlementReader) Option {
	return func(r *Runtime) { r.testOnlyGrantEligibility = factory }
}

// Open builds services once from process-owned dependencies. It neither reads
// environment nor opens a pool, and does not start background work (D-026).
func Open(ctx context.Context, pool *pgxpool.Pool, c config.Nodes, log *slog.Logger, opts ...Option) (*Runtime, error) {
	provider, ca, validator, e := authority(ctx, c, log)
	if e != nil {
		return nil, e
	}
	identity, e := pki.NewService(pool, ca, provider, time.Duration(c.RenewalOverlapSeconds)*time.Second)
	if e != nil {
		return nil, e
	}
	enroll, e := enrollment.NewService(pool, ca, identity, provider, provider, enrollment.Config{InstallerValidity: time.Duration(c.InstallerSeconds) * time.Second, PreinstalledValidity: time.Duration(c.PreinstalledSeconds) * time.Second, BootstrapValidity: time.Duration(c.BootstrapSeconds) * time.Second, Logger: log})
	if e != nil {
		return nil, e
	}
	validator = validator.WithCurrentTrust(func() (*envelope.TrustStore, error) { return provider.TrustBundle(context.Background()) })
	rel := &releases.Service{Pool: pool, Validator: validator, VerifyArtifacts: true}
	fleet, e := fleetupdate.New(pool, rel, fleetupdate.Config{AuthorizationTTL: time.Duration(c.AuthorizationSeconds) * time.Second, OnlineWindow: time.Duration(c.OnlineSeconds) * time.Second, StuckWindow: time.Duration(c.StuckSeconds) * time.Second})
	if e != nil {
		return nil, e
	}
	r := &Runtime{ResolverDocuments: NewResolverDocumentSource(pool), Pool: pool, PKI: identity, Enrollment: enroll, Releases: rel, Fleet: fleet, Provider: provider, Config: c}
	r.Nodes = nodes.NewService(pool, nodes.WithVersionObserver(func(ctx context.Context, tx pgx.Tx, report api.ObservationReport) error {
		if e := fleet.ObserveReportTx(ctx, tx, fleetupdate.Identity{NodeID: report.NodeId, IncarnationID: report.NodeIncarnationId}, report); e != nil {
			return e
		}
		// Baseline policy acknowledgements also progress without a management
		// peer ID; the worker leaves peer_readback pending until one is confirmed.
		payload, e := canonjson.Marshal(map[string]any{"schema_version": 1, "report_id": report.ReportId})
		if e != nil {
			return e
		}
		return db.EnqueueOutbox(ctx, tx, db.OutboxEvent{AggregateID: report.NodeIncarnationId, AggregateType: "node-incarnation", AggregateVersion: "1", EventType: "node.peer.observe", SchemaVersion: 1, Payload: payload})
	}))
	for _, opt := range opts {
		opt(r)
	}
	return r, nil
}

// CheckFiles makes the checks Open makes on c and the files it names, without
// a database: the settings, the NetBird token, the signing vault, the node CA
// certificate against its vault key, each retired CA certificate, and the
// release origins against the vault's trust bundle. fvpn-control and
// fvpn-worker run it for -check-config. A failure names the setting it came
// from; nothing it reads is kept.
func CheckFiles(ctx context.Context, c config.Nodes) error {
	_, _, _, e := authority(ctx, c, nil)
	return e
}

// authority builds what Open needs from the configuration and its files
// before it touches the database: the signing vault, the node CA with its
// retired certificates, and the release validator. A failure names the node
// setting it came from.
func authority(ctx context.Context, c config.Nodes, log *slog.Logger) (*signing.FileProvider, *pki.CA, *releases.Validator, error) {
	if e := c.Validate(); e != nil {
		return nil, nil, nil, e
	}
	// Validate the configured credential at startup by the adapter's own rules,
	// so a file the adapter would refuse on every call stops the start instead;
	// the adapter reloads it for rotation and never retains/logs this result.
	if e := netbird.TokenFile(c.NetBirdTokenFile).Problem(); e != nil {
		return nil, nil, nil, &config.SettingError{Name: "netbird_token_file", Err: fmt.Errorf("cannot read NetBird token: %w", e)}
	}
	provider, e := signing.OpenFileProviderContext(ctx, c.ProviderDirectory)
	if e != nil {
		return nil, nil, nil, &config.SettingError{Name: "provider_directory", Err: e}
	}
	der, e := readCertificatePEM(c.CACertificateFile, "invalid node CA PEM")
	if e != nil {
		return nil, nil, nil, &config.SettingError{Name: "ca_certificate_file", Err: e}
	}
	ca, e := pki.NewCA(ctx, provider, c.CAKeyID, der, time.Duration(c.CertificateSeconds)*time.Second)
	if e != nil {
		return nil, nil, nil, &config.SettingError{Name: "ca_key_id", Err: e}
	}
	now := time.Now()
	for i, f := range c.RetiredCACertificateFiles {
		setting := fmt.Sprintf("retired_ca_certificate_files[%d]", i)
		rder, re := readCertificatePEM(f, "invalid retired node CA PEM")
		if re == nil {
			ca, re = ca.WithRetired(rder)
		}
		if re != nil {
			return nil, nil, nil, &config.SettingError{Name: setting, Err: re}
		}
		// WithRetired parsed it; one outside its validity authenticates
		// nothing, so keep serving and say so once.
		if r, pe := x509.ParseCertificate(rder); pe == nil && log != nil && (now.Before(r.NotBefore) || now.After(r.NotAfter)) {
			log.Warn("retired node CA certificate is not valid now", "setting", setting, "not_before", r.NotBefore.UTC().Format(time.RFC3339), "not_after", r.NotAfter.UTC().Format(time.RFC3339))
		}
	}
	trust, e := provider.TrustBundle(ctx)
	if e != nil {
		return nil, nil, nil, &config.SettingError{Name: "provider_directory", Err: e}
	}
	validator, e := releases.NewValidator(trust, c.ReleaseOrigins)
	if e != nil {
		return nil, nil, nil, &config.SettingError{Name: "release_origins", Err: e}
	}
	return provider, ca, validator, nil
}

// readCertificatePEM reads a file holding exactly one PEM certificate block.
func readCertificatePEM(path, invalid string) ([]byte, error) {
	raw, e := secretfile.Read(path, 1<<20, 0)
	if e != nil {
		return nil, errors.New("cannot read CA certificate: expected a regular PEM file of at most 1 MiB")
	}
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
		return nil, errors.New(invalid)
	}
	return block.Bytes, nil
}
