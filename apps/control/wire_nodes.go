package control

import (
	"context"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
)

func nodes() Domain {
	return Domain{Name: "nodes", Build: func(ctx context.Context, d Dependencies) (Built, error) {
		cfg, err := config.LoadNodes(d.Config.NodesConfigFile)
		if err != nil {
			return Built{}, &config.SettingError{Name: "nodes_config_file", Err: err}
		}
		runtime, err := httpwire.Open(ctx, d.Pool, cfg, d.Logger)
		if err != nil {
			return Built{}, &config.SettingError{Name: "nodes_config_file", Err: err}
		}
		// The file vault also tells monitoring when its signing keys expire.
		// Startup reads it once, so the gauge has values before the first
		// interval. Servers always supplies a registry; a domain built
		// directly without one exports nothing.
		var runners []func(context.Context) error
		if vault, ok := runtime.Provider.(keyLedger); ok && d.Metrics != nil {
			expiry, err := newSigningKeyExpiry(d.Metrics, vault, cfg.CAKeyID, d.Logger)
			if err != nil {
				return Built{}, err
			}
			expiry.log(ctx, expiry.read(ctx))
			runners = append(runners, expiry.run)
		}
		return Built{Handlers: []any{&httpwire.Handlers{Runtime: runtime}}, Agents: runtime.PKI, Middleware: httpwire.RequestContext, Runners: runners}, nil
	}}
}
