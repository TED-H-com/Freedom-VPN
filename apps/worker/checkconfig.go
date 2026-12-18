package worker

import (
	"context"
	"net/http"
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
const CheckConnectionsNotReached = "Not checked: the threat feeds, which only a real start reaches."

// NetBirdLater is what does not work while the worker's NetBird check fails:
// its start does not call NetBird, but its member and node jobs do.
const NetBirdLater = "its jobs that call NetBird fail, so new devices, access changes and exit publishing wait"

// StripeLater is what does not work while the worker's Stripe check fails:
// its start does not call Stripe, but its billing jobs do.
const StripeLater = "its billing jobs that call Stripe fail, so paid and changed subscriptions wait to change members' access"

// CheckConnections makes the connection the worker's startup makes before it
// runs jobs: it connects to the database and closes the connection, reading
// and writing nothing. It also reads NetBird's group list with the NetBird
// settings of members_config_file and of nodes_config_file, once when both
// name the same settings, which the worker's member and node jobs call
// NetBird with; that changes nothing in NetBird either, and a failure there
// leaves the start to go ahead, so its line says what waits instead. A file
// or setting that failed its own check skips the connection that needs it.
// Last it reads each price in price_ids from Stripe with the key in
// members_config_file, as its billing jobs call Stripe with that key; that
// changes nothing at Stripe, and a failure there also leaves the start to go
// ahead. The worker never reaches the identity provider. client reaches
// NetBird and stripe reaches Stripe; nil uses the client a start uses.
// fvpn-worker -check-connections prints the results after CheckConfig's.
func CheckConnections(ctx context.Context, c config.Config, client, stripe *http.Client) []startcheck.Result {
	out := []startcheck.Result{startcheck.Database(ctx, c.DatabaseURLFile)}
	var loaded *config.Members
	members := startcheck.NetBirdFile{Setting: "members_config_file"}
	if m, e := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer); e == nil {
		loaded = &m
		members = startcheck.NetBirdFile{Setting: members.Setting, Loaded: true, URL: m.NetBirdURL, Deployment: m.NetBirdDeployment, TokenFile: m.NetBirdTokenFile}
	}
	nodes := startcheck.NetBirdFile{Setting: "nodes_config_file"}
	if n, e := config.LoadNodes(c.NodesConfigFile); e == nil {
		nodes = startcheck.NetBirdFile{Setting: nodes.Setting, Loaded: true, URL: n.NetBirdURL, Deployment: n.NetBirdDeployment, TokenFile: n.NetBirdTokenFile}
	}
	out = append(out, startcheck.NetBird(ctx, []startcheck.NetBirdFile{members, nodes}, client, NetBirdLater)...)
	return append(out, startcheck.Stripe(ctx, "members_config_file", loaded, stripe, StripeLater))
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
