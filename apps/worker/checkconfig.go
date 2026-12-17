package worker

import (
	"context"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
)

// CheckNotReached says what CheckConfig does not reach: the worker connects
// to these, and only a real start proves them.
const CheckNotReached = "Not checked: the database, NetBird, Stripe and the threat feeds, which only a real start reaches."

// CheckConnectionsNotReached says what CheckConnections does not reach
// either: the worker reaches these only when it runs jobs.
const CheckConnectionsNotReached = "Not checked: NetBird, Stripe and the threat feeds, which only a real start reaches."

// CheckConnections makes the connection the worker's startup makes before it
// runs jobs: it connects to the database and closes the connection, reading
// and writing nothing. A database URL file that fails its own check skips it.
// The worker never reaches the identity provider. fvpn-worker
// -check-connections prints the result after CheckConfig's.
func CheckConnections(ctx context.Context, c config.Config) []startcheck.Result {
	return []startcheck.Result{startcheck.Database(ctx, c.DatabaseURLFile)}
}

// checkVaultTimeout bounds how long a check waits for a signing vault's
// lock, which a running control or worker may hold for a moment.
const checkVaultTimeout = 10 * time.Second

// CheckConfig makes the checks the worker's startup makes on c and the files
// it names, without the database or the network, one result per setting: the
// database URL file, the pool size worker_concurrency needs, and each domain's
// configuration file with the files it names. Every failure it reports also
// stops startup. fvpn-worker -check-config prints the results.
func CheckConfig(ctx context.Context, c config.Config) []startcheck.Result {
	ctx, cancel := context.WithTimeout(ctx, checkVaultTimeout)
	defer cancel()
	return []startcheck.Result{
		startcheck.Run("database_url_file", func() error { _, e := config.ReadSecret(c.DatabaseURLFile); return e }),
		startcheck.Run("worker_concurrency", func() error { _, e := PoolSize(c.WorkerConcurrency); return e }),
		startcheck.Run("members_config_file", func() error {
			m, e := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer)
			if e != nil {
				return e
			}
			return membersruntime.CheckFiles(m)
		}),
		startcheck.Run("dns_config_file", func() error { _, e := config.LoadDNS(c.DNSConfigFile); return e }),
		startcheck.Run("nodes_config_file", func() error {
			n, e := config.LoadNodes(c.NodesConfigFile)
			if e != nil {
				return e
			}
			return httpwire.CheckFiles(ctx, n)
		}),
		startcheck.Run("policies_config_file", func() error {
			if e := config.ValidatePoliciesCentralBounds(c); e != nil {
				return e
			}
			_, e := config.LoadPolicies(c.PoliciesConfigFile)
			return e
		}),
		startcheck.Run("usage_config_file", func() error {
			if e := config.ValidateUsageCentralBounds(c); e != nil {
				return e
			}
			u, e := config.LoadUsage(c.UsageConfigFile)
			if e != nil {
				return e
			}
			if _, e = signing.OpenFileProviderContext(ctx, u.SigningConfigFile); e != nil {
				return &config.SettingError{Name: "signing_config_file", Err: e}
			}
			return nil
		}),
	}
}
