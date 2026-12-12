package worker

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	usagepkg "github.com/TED-H-com/Freedom-VPN/internal/usage"
)

// UsageServices holds explicitly configured worker dependencies for the usage
// ledger projection domain.
type UsageServices struct {
	Pool    *pgxpool.Pool
	Config  config.UsageConfig
	Service *usagepkg.Service
}

type usageContextKey struct{}

// WithUsage supplies immutable usage worker dependencies via Built.Context.
func WithUsage(ctx context.Context, s *UsageServices) context.Context {
	return context.WithValue(ctx, usageContextKey{}, s)
}

// UsageFromContext retrieves the UsageServices attached to the worker context.
func UsageFromContext(ctx context.Context) *UsageServices {
	s, _ := ctx.Value(usageContextKey{}).(*UsageServices)
	return s
}

func usage() Domain {
	return NewUsageDomain(nil)
}

// NewUsageDomain constructs the worker Domain for the usage projection rebuild
// job (§10.9, §15.4, D-045). When cfg is nil, settings are
// loaded from Dependencies.Config.UsageConfigFile via config.LoadUsage.
func NewUsageDomain(cfg *config.UsageConfig) Domain {
	return Domain{
		Name:     "usage",
		Describe: func() registration { return registration{Jobs: usageJobs()} },
		Build: func(_ context.Context, d Dependencies) (Built, error) {
			if err := config.ValidateUsageCentralBounds(d.Config); err != nil {
				return Built{}, err
			}
			var uCfg config.UsageConfig
			if cfg != nil {
				if err := cfg.Validate(); err != nil {
					return Built{}, err
				}
				uCfg = *cfg
			} else {
				var err error
				uCfg, err = config.LoadUsage(d.Config.UsageConfigFile)
				if err != nil {
					return Built{}, err
				}
			}
			prov, err := signing.OpenFileProvider(uCfg.SigningConfigFile)
			if err != nil {
				return Built{}, &config.SettingError{Name: "signing_config_file", Err: err}
			}
			ps := usagepkg.NewProviderSigner(prov)
			var svc *usagepkg.Service
			if d.Pool != nil {
				svc, err = usagepkg.NewService(usagepkg.Config{
					Pool:              d.Pool,
					Signer:            ps,
					LedgerEpochSigner: ps,
				})
				if err != nil {
					return Built{}, err
				}
			}
			s := &UsageServices{
				Pool:    d.Pool,
				Config:  uCfg,
				Service: svc,
			}
			return Built{
				Jobs:    UsageJobs(),
				Context: func(ctx context.Context) context.Context { return WithUsage(ctx, s) },
			}, nil
		},
	}
}

// UsageJobs returns a fresh registry of usage outbox handlers. Raw usage payload
// retention is fvpn-retention-purge's job, not the worker's.
func UsageJobs() Registry { return usageJobs().handlers() }

func usageJobs() jobRegistrations {
	r := jobRegistrations{}
	r.Register(usagepkg.ProjectionRebuildEvent, 1, usageJob)
	return r
}

func usageJob(ctx context.Context, event db.ClaimedEvent) (string, error) {
	s := UsageFromContext(ctx)
	if s == nil || s.Pool == nil || s.Service == nil {
		return "", errors.New("usage worker dependencies required")
	}
	if event.SchemaVersion != 1 {
		return "", errors.New("unsupported usage event schema")
	}
	switch event.EventType {
	case usagepkg.ProjectionRebuildEvent:
		return handleUsageProjectionRebuild(ctx, s, event)
	default:
		return "", errors.New("unowned usage event")
	}
}

// handleUsageProjectionRebuild runs the rebuild that fvpn-usage-admin
// rebuild-projection queued. The receipt names the generation readers now use.
func handleUsageProjectionRebuild(ctx context.Context, s *UsageServices, _ db.ClaimedEvent) (string, error) {
	res, err := s.Service.RebuildProjection(ctx)
	if err != nil {
		return "", fmt.Errorf("usage worker: rebuild projection: %w", err)
	}
	return fmt.Sprintf("usage_projection_generation:%d", res.NewGeneration), nil
}
