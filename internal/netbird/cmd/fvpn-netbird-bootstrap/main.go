// Command fvpn-netbird-bootstrap applies the NetBird access baseline that the
// adapters assume (§12.2). remove-default-policy deletes NetBird's built-in
// Default (All to All) policy. access creates the DNS policies from the paid
// groups to the resolver peers, the admin-ops policy, and the nameserver group
// that hands the resolvers to the paid groups. Both are idempotent; run access
// again after a new plan adds a paid group. It reads NetBird settings from the
// nodes configuration that control.json names and uses the adapters' binding
// store and lock in the control database, as fvpn_control.
//
// A NetBird call that fails is printed on stderr in plain words
// (netbird.Words). A database statement that fails is printed in words too
// (db.StatementWordsIn), never with the database's address, role or database
// name, and a command whose time ran out, or that was stopped, before NetBird
// or the database answered says so. Each failure says what the operator can do
// next. remove-default-policy's one database statement takes the adapter lock
// before any change, so when it fails nothing was changed. access first reads
// the paid groups the adapters recorded, which changes nothing. Once access is
// making changes, a database statement that fails, or a run out of time,
// leaves any change made before it in NetBird; both subcommands make only the
// changes still missing, so the same command can simply run again.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/devices"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
)

const usage = `usage:
  fvpn-netbird-bootstrap -config FILE remove-default-policy
  fvpn-netbird-bootstrap -config FILE access -resolver PEER_ID=OVERLAY_IP [-resolver ...] -ops-port PORT [-ops-port ...] [-admin-peer PEER_ID ...] [-ops-peer PEER_ID ...]`

// role is the database role this command runs as, named when the database
// refuses a statement for want of a privilege.
const role = "fvpn_control"

// again says what a run with the same arguments does after a stop.
const again = "the command makes only the changes still missing, so it can be run again with the same arguments"

// overlay is the NetBird CGNAT range BootstrapAccess accepts for resolvers.
var overlay = netip.MustParsePrefix("100.64.0.0/10")

type bootstrapper interface {
	RemoveDefaultPolicy(context.Context) error
	KnownPaidGroups(context.Context) ([]string, error)
	BootstrapAccess(context.Context, netbird.AccessConfig) error
}

// opener builds the NetBird client from control.json. close releases it.
type opener func(ctx context.Context, configFile string) (client bootstrapper, close func(), err error)

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	err := run(ctx, os.Args[1:], os.Stdout, openClient)
	cancel()
	if code := finish(os.Stderr, err); code != 0 {
		os.Exit(code)
	}
}

// finish prints what stopped the command, with a NetBird failure and a failed
// database statement said in words, and returns the exit status: 0 for none or
// -h, 2 for a usage mistake, 1 otherwise.
func finish(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stderr, usage)
		return 0
	}
	fmt.Fprintf(stderr, "fvpn-netbird-bootstrap: %s\n", db.StatementWordsIn(config.WordsIn(netbird.Words(err), err), err, role))
	var u usageError
	if errors.As(err, &u) {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	return 1
}

// list collects a repeated flag.
type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

func run(ctx context.Context, args []string, stdout io.Writer, open opener) error {
	global := flag.NewFlagSet("fvpn-netbird-bootstrap", flag.ContinueOnError)
	global.SetOutput(io.Discard)
	configFile := global.String("config", "", "central JSON configuration file (control.json)")
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return usageError{err.Error()}
	}
	if *configFile == "" {
		return usageError{"-config is required"}
	}
	rest := global.Args()
	if len(rest) == 0 {
		return usageError{"a subcommand is required"}
	}
	switch rest[0] {
	case "remove-default-policy":
		if len(rest) != 1 {
			return usageError{"remove-default-policy takes no arguments"}
		}
		client, closeClient, err := open(ctx, *configFile)
		if err != nil {
			return err
		}
		defer closeClient()
		if err := client.RemoveDefaultPolicy(ctx); err != nil {
			if netbird.IsKind(err, netbird.Conflict) {
				return fmt.Errorf("a policy other than Default uses the All group; change it in NetBird first: %w", err)
			}
			return removeStopped(err)
		}
		return writeJSON(stdout, map[string]any{"step": "remove-default-policy", "status": "done"})
	case "access":
		access, err := parseAccess(rest[1:])
		if err != nil {
			return err
		}
		client, closeClient, err := open(ctx, *configFile)
		if err != nil {
			return err
		}
		defer closeClient()
		paid, err := client.KnownPaidGroups(ctx)
		if err != nil {
			// The read changes nothing, so it can simply run again.
			return fmt.Errorf("read the paid groups the adapters recorded: %w", db.Advise(err, ""))
		}
		if len(paid) == 0 {
			return errors.New("no paid groups are recorded yet; the worker creates them when it reconciles an active plan")
		}
		access.PaidGroupIDs = paid
		if err := client.BootstrapAccess(ctx, access); err != nil {
			if netbird.IsKind(err, netbird.Conflict) {
				return fmt.Errorf("NetBird does not match the request, for example a resolver peer has another address: %w", err)
			}
			return accessStopped(err)
		}
		return writeJSON(stdout, map[string]any{"step": "access", "status": "done", "paid_groups": len(paid), "resolver_ips": access.ResolverIPs, "ops_ports": access.OpsPorts})
	default:
		return usageError{fmt.Sprintf("unknown subcommand %q", rest[0])}
	}
}

// removeStopped adds to err what the operator can do after
// remove-default-policy stopped. Its one database statement takes the adapter
// lock before any change, so a failed statement changed nothing. A run whose
// time ran out, or that was stopped, may have removed Default already; a run
// with the same arguments removes it only if it is still there.
func removeStopped(err error) error {
	err = netbird.OutOfTime(err, "NetBird or the database")
	if db.Failed(err) {
		return db.Advise(err, "")
	}
	if stoppedEarly(err) {
		return fmt.Errorf("%w; %s", err, again)
	}
	return err
}

// accessStopped adds to err what the operator can do after access stopped
// while making changes: a failed database statement, or a run whose time ran
// out or that was stopped, leaves each change made before it in NetBird.
func accessStopped(err error) error {
	err = netbird.OutOfTime(err, "NetBird or the database")
	if db.Failed(err) || stoppedEarly(err) {
		return fmt.Errorf("%w; any change made before this stays in NetBird, and %s", err, again)
	}
	return err
}

// stoppedEarly reports a run whose time ran out or that was stopped.
func stoppedEarly(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

func parseAccess(args []string) (netbird.AccessConfig, error) {
	fs := flag.NewFlagSet("access", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var resolvers, ports, admins, ops list
	fs.Var(&resolvers, "resolver", "resolver peer as PEER_ID=OVERLAY_IP (repeatable)")
	fs.Var(&ports, "ops-port", "TCP port the admin peers may reach on the ops peers (repeatable)")
	fs.Var(&admins, "admin-peer", "NetBird peer ID of an admin workstation (repeatable)")
	fs.Var(&ops, "ops-peer", "NetBird peer ID of a host the admins may reach (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return netbird.AccessConfig{}, flag.ErrHelp
		}
		return netbird.AccessConfig{}, usageError{err.Error()}
	}
	if fs.NArg() != 0 {
		return netbird.AccessConfig{}, usageError{"access takes only flags"}
	}
	if len(resolvers) == 0 || len(ports) == 0 {
		return netbird.AccessConfig{}, usageError{"access needs at least one -resolver and one -ops-port"}
	}
	a := netbird.AccessConfig{AdminPeerIDs: []string{}, OpsPeerIDs: []string{}}
	for _, r := range resolvers {
		peer, ip, ok := strings.Cut(r, "=")
		addr, err := netip.ParseAddr(ip)
		if !ok || !validPeer(peer) || err != nil || !addr.Is4() || !overlay.Contains(addr) || slices.Contains(a.ResolverPeerIDs, peer) || slices.Contains(a.ResolverIPs, addr.String()) {
			return netbird.AccessConfig{}, usageError{fmt.Sprintf("-resolver %q must be a distinct PEER_ID=IP with the IP in 100.64.0.0/10", r)}
		}
		a.ResolverPeerIDs = append(a.ResolverPeerIDs, peer)
		a.ResolverIPs = append(a.ResolverIPs, addr.String())
	}
	for _, p := range ports {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p || slices.Contains(a.OpsPorts, p) {
			return netbird.AccessConfig{}, usageError{fmt.Sprintf("-ops-port %q must be a distinct port from 1 to 65535", p)}
		}
		a.OpsPorts = append(a.OpsPorts, p)
	}
	for name, src := range map[string]list{"-admin-peer": admins, "-ops-peer": ops} {
		for _, peer := range src {
			if !validPeer(peer) {
				return netbird.AccessConfig{}, usageError{fmt.Sprintf("%s %q is not a NetBird peer ID", name, peer)}
			}
		}
	}
	a.AdminPeerIDs = append(a.AdminPeerIDs, admins...)
	a.OpsPeerIDs = append(a.OpsPeerIDs, ops...)
	slices.Sort(a.AdminPeerIDs)
	slices.Sort(a.OpsPeerIDs)
	a.AdminPeerIDs = slices.Compact(a.AdminPeerIDs)
	a.OpsPeerIDs = slices.Compact(a.OpsPeerIDs)
	return a, nil
}

// validPeer accepts NetBird's opaque IDs: short, printable, no separators.
func validPeer(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if r <= ' ' || r > '~' || strings.ContainsRune("=,/?#", r) {
			return false
		}
	}
	return true
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	return enc.Encode(v)
}

func openClient(ctx context.Context, configFile string) (bootstrapper, func(), error) {
	c, err := config.Load(configFile)
	if err != nil {
		return nil, nil, err
	}
	if c.NodesConfigFile == "" {
		return nil, nil, errors.New("control configuration names no nodes_config_file")
	}
	nodes, err := config.LoadNodes(c.NodesConfigFile)
	if err != nil {
		return nil, nil, err
	}
	token := netbird.TokenFile(nodes.NetBirdTokenFile)
	if err := token.Problem(); err != nil {
		return nil, nil, fmt.Errorf("cannot read NetBird token in netbird_token_file: %w", err)
	}
	dsn, err := config.ReadSecretSetting("database_url_file", c.DatabaseURLFile)
	if err != nil {
		return nil, nil, err
	}
	// One connection holds the adapters' lock; one more serves the reads.
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{MaxConns: 2})
	if err != nil {
		return nil, nil, err
	}
	client, err := netbird.New(netbird.Config{BaseURL: nodes.NetBirdURL, DeploymentID: nodes.NetBirdDeployment, Token: token, Bindings: devices.NetBirdBindings{Pool: pool}, Timeout: 30 * time.Second})
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return client, pool.Close, nil
}
