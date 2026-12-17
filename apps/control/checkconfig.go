package control

import (
	"context"
	"net/http"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
)

// CheckNotReached says what CheckConfig does not reach: startup connects to
// these, and only a real start proves them.
const CheckNotReached = "Not checked: the database, the identity provider, NetBird, Stripe and the listening addresses, which only a real start reaches."

// CheckConnectionsNotReached says what CheckConnections does not reach either:
// control reaches these only when it serves.
const CheckConnectionsNotReached = "Not checked: NetBird, Stripe and the listening addresses, which only a real start reaches."

// CheckConnections makes the connections control's startup makes before it
// serves, one result each: it connects to the database and closes the
// connection, and reads the identity provider's discovery document. It reads
// and writes no data and changes nothing. A database URL file or control
// settings that fail their own check skip the connection that needs them.
// client reaches the identity provider; nil uses the client a start uses.
// fvpn-control -check-connections prints the results after CheckConfig's.
func CheckConnections(ctx context.Context, c config.Config, client *http.Client) []startcheck.Result {
	out := []startcheck.Result{startcheck.Database(ctx, c.DatabaseURLFile)}
	if c.ValidateControl() != nil {
		return append(out, startcheck.Skipped("oidc_issuer", "control settings did not pass their check"))
	}
	return append(out, startcheck.Run("oidc_issuer", func() error { return auth.CheckIssuer(ctx, c.OIDCIssuer, client) }))
}

// checkVaultTimeout bounds how long a check waits for the signing vault's
// lock, which a running control or worker may hold for a moment.
const checkVaultTimeout = 10 * time.Second

// CheckConfig makes the checks control's startup makes on c and the files it
// names, without the database or the network, one result per setting:
// control's own settings, the database URL and OIDC secret files, the TLS
// identity, the node client CA bundle and each domain's configuration file
// with the files it names. Every failure it reports also stops startup.
// fvpn-control -check-config prints the results.
func CheckConfig(ctx context.Context, c config.Config) []startcheck.Result {
	ctx, cancel := context.WithTimeout(ctx, checkVaultTimeout)
	defer cancel()
	out := []startcheck.Result{
		startcheck.Run("control settings", c.ValidateControl),
		startcheck.Run("database_url_file", func() error { _, e := config.ReadSecret(c.DatabaseURLFile); return e }),
	}
	if c.OIDCSecretFile == "" {
		out = append(out, startcheck.Skipped("oidc_secret_file", "not set; control signs in to the identity provider without a client secret"))
	} else {
		out = append(out, startcheck.Run("oidc_secret_file", func() error { _, e := config.ReadSecret(c.OIDCSecretFile); return e }))
	}
	out = append(out,
		startcheck.Run("tls_certificate_file and tls_key_file", func() error {
			_, e := loadServerIdentity(c.TLSCertificateFile, c.TLSKeyFile)
			return e
		}),
		startcheck.Run("agent_ca_file", func() error { _, _, e := loadAgentTrust(c.AgentCAFile, nil); return e }),
		startcheck.Run("members_config_file", func() error {
			m, e := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer)
			if e != nil {
				return e
			}
			return membersruntime.CheckFiles(m)
		}),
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
			// The usage domain also loads policies_config_file; its own line
			// above reports that file, so a failure is not counted twice.
			p, e := config.LoadPolicies(c.PoliciesConfigFile)
			if e != nil {
				p = config.PoliciesConfig{}
			}
			_, e = NewUsageHandler(nil, nil, u, p, nil)
			return e
		}),
	)
	return out
}
