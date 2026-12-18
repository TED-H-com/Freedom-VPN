package control

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
)

// CheckNotReached says what CheckConfig does not reach: startup connects to
// the database and the identity provider and opens the listening addresses,
// and a member's checkout calls Stripe. CheckConnections reaches them.
const CheckNotReached = "Not checked: the database, the identity provider, Stripe and the listening addresses, which -check-connections reaches."

// CheckConnectionsNotReached says what CheckConnections does not reach either:
// it opens each listening address on this host only, so it cannot tell
// whether members, nodes and monitoring reach it over the network.
const CheckConnectionsNotReached = "Not checked: whether members, nodes and monitoring reach the listening addresses over the network, since the check opens each one on this host only."

// StripeLater is what does not work while control's Stripe check fails: its
// start does not call Stripe, but a member's checkout and billing portal do.
const StripeLater = "members cannot start a checkout or open Stripe's billing portal"

// CheckConnections makes the connections control's startup makes before it
// serves, one result each: it connects to the database and closes the
// connection, and reads the identity provider's discovery document. It also
// reads each price in price_ids from Stripe with the key in
// members_config_file, as a member's checkout does; a failure there leaves
// the start to go ahead, so its line says what does not work instead. Last it
// opens public_address, agent_address and metrics_address as Run does, all
// three at once, and closes them, so a port another program holds, a port
// below 1024, an address this host does not have or two settings with one
// port fail here as they would at a start. It accepts no connection, reads
// and writes no data and changes nothing, at Stripe either. A database URL
// file, control settings, members file or metrics_address that fail their own
// check skip the check that needs them. client reaches the identity provider
// and stripe reaches Stripe; nil uses the client a start uses.
// fvpn-control -check-connections prints the results after CheckConfig's.
func CheckConnections(ctx context.Context, c config.Config, client, stripe *http.Client) []startcheck.Result {
	out := []startcheck.Result{startcheck.Database(ctx, c.DatabaseURLFile)}
	if c.ValidateControl() != nil {
		out = append(out, startcheck.Skipped("oidc_issuer", "control settings did not pass their check"))
	} else {
		out = append(out, startcheck.Run("oidc_issuer", func() error { return auth.CheckIssuer(ctx, c.OIDCIssuer, client) }))
	}
	var members *config.Members
	if m, e := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer); e == nil {
		members = &m
	}
	out = append(out, startcheck.Stripe(ctx, "members_config_file", members, stripe, StripeLater))
	addresses := listeningAddresses(c.PublicAddress, c.AgentAddress, c.MetricsAddress)
	if checkMetricsAddress(c.MetricsAddress) != nil {
		return append(append(out, startcheck.Listen(ctx, "fvpn-control", addresses[:2])...), startcheck.Skipped(addresses[2].Label(), "metrics_address did not pass its check"))
	}
	return append(out, startcheck.Listen(ctx, "fvpn-control", addresses)...)
}

// checkVaultTimeout bounds how long a check waits for the signing vault's
// lock, which a running control or worker may hold for a moment.
const checkVaultTimeout = 10 * time.Second

// CheckConfig makes the checks control's startup makes on c and the files it
// names, without the database or the network, one result per setting:
// control's own settings, the database URL and OIDC secret files, the TLS
// identity, the node client CA bundle, that metrics_address is a loopback
// address and each domain's configuration file with the files it names.
// Every failure it reports also stops startup.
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
		startcheck.Run("metrics_address", func() error {
			if e := checkMetricsAddress(c.MetricsAddress); e != nil {
				return errors.New(e.Reason)
			}
			return nil
		}),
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
