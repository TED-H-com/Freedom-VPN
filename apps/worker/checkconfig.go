package worker

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/dnsfeeds"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
	"github.com/TED-H-com/Freedom-VPN/internal/releases"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
)

// CheckNotReached says what CheckConfig does not reach: the worker connects
// to these and opens metrics_address, and CheckConnections reaches them.
const CheckNotReached = "Not checked: the database, NetBird, Stripe, the threat feeds, release storage and metrics_address, which -check-connections reaches."

// CheckConnectionsNotReached says what CheckConnections does not show: its
// NetBird check only reads, and the worker's jobs also change NetBird; and its
// release storage check downloads no file, while the worker downloads each
// release's files when it verifies that release.
const CheckConnectionsNotReached = "Not checked: whether NetBird accepts the changes the worker's jobs make, since the NetBird check only reads, and whether release storage holds each release's files, since the storage check downloads none."

// NetBirdLater is what does not work while the worker's NetBird check fails:
// its start does not call NetBird, but its member and node jobs do.
const NetBirdLater = "its jobs that call NetBird fail, so new devices, access changes and exit publishing wait"

// StripeLater is what does not work while the worker's Stripe check fails:
// its start does not call Stripe, but its billing jobs do.
const StripeLater = "its billing jobs that call Stripe fail, so paid and changed subscriptions wait to change members' access"

// FeedLater is what does not work while a threat feed's check fails: the
// worker's start fetches no feed, but its refreshes do, and a refused refresh
// keeps the feed's last good list.
const FeedLater = "its threat feed refreshes fail, so DNS profiles keep the last good list of each failed feed and are not published while a feed they use has none"

// StorageLater is what does not work while a release storage check fails:
// the worker's start downloads no release file, but its verification of each
// newly registered release does, and a failed verification is final.
const StorageLater = "releases registered meanwhile fail their verification, and a release whose verification failed has to be signed again under a new release ID before it can be registered"

// feedsLabel names the threat feed check while there is no feed to name.
const feedsLabel = "threat feeds"

// storageLabel names the release storage check while there is no origin to
// name.
const storageLabel = "release storage"

// Clients are the HTTP clients CheckConnections reaches each service with;
// a nil client uses the one a start uses.
type Clients struct {
	// NetBird reaches NetBird's API.
	NetBird *http.Client
	// Stripe reaches Stripe's API.
	Stripe *http.Client
	// Feeds reaches the threat feed sources.
	Feeds *http.Client
	// Storage reaches the release storage origins.
	Storage *http.Client
}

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
// ahead. Then it fetches the source of each active threat feed once, as the
// worker's next refresh of it would, with the removal bound in
// dns_config_file, and stores nothing (dnsfeeds.Check); one line per feed
// says why a refresh would refuse what the source sends, and a failure leaves
// the start to go ahead too. Then it reaches each release storage origin in
// nodes_config_file as the worker's release verification downloads from it,
// and downloads nothing (releases.CheckStorage); one line per origin, and a
// failure leaves the start to go ahead as well. Last it opens metrics_address
// as Run does and closes it, accepting no connection, so a port another
// program holds, a port below 1024 or an address this host does not have
// fails here as it would stop a start. The worker never reaches the identity
// provider. fvpn-worker -check-connections prints the results after
// CheckConfig's.
func CheckConnections(ctx context.Context, c config.Config, clients Clients) []startcheck.Result {
	out := []startcheck.Result{startcheck.Database(ctx, c.DatabaseURLFile)}
	var loaded *config.Members
	members := startcheck.NetBirdFile{Setting: "members_config_file"}
	if m, e := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer); e == nil {
		loaded = &m
		members = startcheck.NetBirdFile{Setting: members.Setting, Loaded: true, URL: m.NetBirdURL, Deployment: m.NetBirdDeployment, TokenFile: m.NetBirdTokenFile}
	}
	nodes := startcheck.NetBirdFile{Setting: "nodes_config_file"}
	var loadedNodes *config.Nodes
	if n, e := config.LoadNodes(c.NodesConfigFile); e == nil {
		loadedNodes = &n
		nodes = startcheck.NetBirdFile{Setting: nodes.Setting, Loaded: true, URL: n.NetBirdURL, Deployment: n.NetBirdDeployment, TokenFile: n.NetBirdTokenFile}
	}
	out = append(out, startcheck.NetBird(ctx, []startcheck.NetBirdFile{members, nodes}, clients.NetBird, NetBirdLater)...)
	out = append(out, startcheck.Stripe(ctx, "members_config_file", loaded, clients.Stripe, StripeLater))
	out = append(out, checkFeeds(ctx, c, out[0], clients.Feeds)...)
	out = append(out, checkStorage(ctx, loadedNodes, clients.Storage)...)
	return append(out, startcheck.Listen(ctx, "fvpn-worker", []startcheck.Address{{Setting: "metrics_address", Address: c.MetricsAddress}})...)
}

// checkStorage reaches each distinct release storage origin of
// nodes_config_file once, within its fetch_seconds, skipping when the file
// cannot be loaded.
func checkStorage(ctx context.Context, n *config.Nodes, client *http.Client) []startcheck.Result {
	if n == nil {
		return []startcheck.Result{startcheck.Skipped(storageLabel, "nodes_config_file did not pass its check")}
	}
	timeout := time.Duration(n.FetchSeconds) * time.Second
	seen := map[string]bool{}
	var out []startcheck.Result
	for _, origin := range n.ReleaseOrigins {
		host := origin
		if u, e := url.Parse(origin); e == nil && u.Host != "" {
			host = strings.ToLower(u.Host)
		}
		if seen[host] {
			continue
		}
		seen[host] = true
		r := startcheck.Run(storageLabel+" "+host, func() error { return releases.CheckStorage(ctx, origin, timeout, client) })
		if r.Err != nil {
			r.Later = StorageLater
		}
		out = append(out, r)
	}
	return out
}

// checkFeeds fetches each active threat feed's source once with the removal
// bound in dns_config_file, skipping when the database did not pass its check
// or dns_config_file cannot be loaded.
func checkFeeds(ctx context.Context, c config.Config, database startcheck.Result, client *http.Client) []startcheck.Result {
	if database.Skip != "" || database.Err != nil {
		return []startcheck.Result{startcheck.Skipped(feedsLabel, "the database did not pass its check")}
	}
	d, err := config.LoadDNS(c.DNSConfigFile)
	if err != nil {
		return []startcheck.Result{startcheck.Skipped(feedsLabel, "dns_config_file did not pass its check")}
	}
	removal := dnsfeeds.DefaultMaxRemovalPercent
	if d.FeedMaxRemovalPercent != nil {
		removal = *d.FeedMaxRemovalPercent
	}
	failed := func(err error) []startcheck.Result {
		r := startcheck.Run(feedsLabel, func() error { return err })
		r.Later = FeedLater
		return []startcheck.Result{r}
	}
	dsn, err := config.ReadSecret(c.DatabaseURLFile)
	if err != nil {
		return failed(errors.New("could not read the active threat feeds: database_url_file could not be read again"))
	}
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{MaxConns: 1})
	if err != nil {
		return failed(errors.New("could not read the active threat feeds: " + err.Error()))
	}
	defer pool.Close()
	checked, err := dnsfeeds.Check(ctx, pool, client, removal, time.Now())
	if err != nil {
		return failed(err)
	}
	if len(checked) == 0 {
		return []startcheck.Result{startcheck.Skipped(feedsLabel, "no threat feed is active, so there is no source to fetch")}
	}
	out := make([]startcheck.Result, 0, len(checked))
	for _, f := range checked {
		label := "threat feed " + f.FeedCode
		if f.FeedCode == "" {
			label = "threat feed revision " + f.Revision.String()
		}
		r := startcheck.Run(label, func() error {
			if f.Reason == "" {
				return nil
			}
			return errors.New(f.Words())
		})
		if r.Err != nil {
			r.Later = FeedLater
		}
		out = append(out, r)
	}
	return out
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
