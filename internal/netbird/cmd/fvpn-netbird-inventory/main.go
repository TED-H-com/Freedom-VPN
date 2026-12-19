// Command fvpn-netbird-inventory compares every NetBird peer and route with the
// central database, for the post-restore check in restore drill §5.2. A restored
// database knows nothing of peers enrolled or authorized after its restore
// point, and the worker's sweeps only reconcile peers the database knows. This
// command lists them all and marks each peer and route:
//
//   - expected: the database has a record that grants what the peer holds.
//   - review: the database does not explain the peer, but it holds no paid group
//     and serves no route, so it grants nothing by itself.
//   - withdraw: the peer holds a paid group or serves a route that the database
//     does not grant, for example a peer absent from the restored records, a
//     revoked device or a node incarnation that is no longer current.
//
// It reads NetBird settings from the nodes configuration that control.json
// names, and reads the database in one read-only transaction. Without
// -withdraw-peer or -disable-route it changes nothing in NetBird or the
// database.
//
// -withdraw-peer ID removes that peer from every paid group, and
// -disable-route ID turns that route off; both repeat, and both need -actor, an
// administrator identity, and -reason. The command first refuses the whole run
// unless every named peer is marked withdraw and holds a paid group, and every
// named route is marked withdraw. It then makes each change under the adapter
// lock, confirms it by a GET, writes one audit event per change, prints one
// line per change, and reads everything again to print the report after the
// changes. It never deletes a peer or a route and never adds anything. Exit
// status 3 means at least one peer or route is still marked withdraw.
//
// A NetBird call that fails is printed on stderr in plain words
// (netbird.Words). A database statement that fails is printed in words too
// (db.StatementWordsIn), never with the database's address, role or database
// name, and a NetBird call that ran out of the command's time says so and is
// never taken for a database statement. Each failure says what the operator can
// do next: before the first change, nothing was changed and the command can
// simply run again. Once a change has been made, the message says which
// changes are done and audited, that a change whose audit write failed is
// done but has no audit event, or may or may not have one, and how to see
// where each peer and route now stands: a run with the same flags is refused
// whole once any peer it names has left every paid group or any route it names
// is off, so it never repeats a finished change.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/devices"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const usage = `usage: fvpn-netbird-inventory -config FILE [-restore-point RFC3339]
       fvpn-netbird-inventory -config FILE [-restore-point RFC3339] -actor UUID -reason TEXT
           [-withdraw-peer PEER_ID]... [-disable-route ROUTE_ID]...`

// maxReason is the longest -reason accepted, the same bound fvpn-fup-admin uses.
const maxReason = 500

// Actions, in increasing order of concern.
const (
	actionExpected = "expected"
	actionReview   = "review"
	actionWithdraw = "withdraw"
)

// device is a member_devices row and whether its authorization is fenced.
type device struct {
	ID, MemberID, Status string
	Fenced               bool
}

// incarnation is a node_incarnations row with its node's state.
type incarnation struct {
	NodeID, IncarnationID, Lifecycle string
	Revoked, Current                 bool
}

// records are the database rows that can explain a NetBird peer, keyed by
// NetBird peer ID within the configured deployment.
type records struct {
	Devices      map[string]device
	Incarnations map[string]incarnation
}

type source interface {
	ReadInventory(context.Context) (netbird.Inventory, error)
	Records(context.Context) (records, error)
}

// changer is what a withdrawal run needs beyond the reads: the administrator
// check, the two NetBird changes and the audit write.
type changer interface {
	IsAdmin(context.Context, uuid.UUID) (bool, error)
	WithdrawPaidGroups(ctx context.Context, peer string) ([]string, error)
	DisableRoute(ctx context.Context, route string) (bool, error)
	Audit(context.Context, audit.Entry) error
}

// opener opens the source; write is set for a withdrawal run, whose source
// must also be a changer.
type opener func(ctx context.Context, configFile string, write bool) (source, func(), error)

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

var errFindings = errors.New("at least one peer or route is marked withdraw")

// role is the database role this command runs as, named when the database
// refuses a statement for lack of a privilege.
const role = "fvpn_control"

// seeReport says how to see where each peer and route stands once a run has
// made a change and then stopped.
const seeReport = "run the command without -withdraw-peer and -disable-route to see where each peer and route now stands"

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	err := run(ctx, os.Args[1:], os.Stdout, openSource)
	cancel()
	if code := finish(os.Stderr, err); code != 0 {
		os.Exit(code)
	}
}

// finish prints what stopped the command, with each NetBird failure
// (netbird.Words) and each failed database statement (db.StatementWordsIn, as
// fvpn_control) said in words, and returns the exit status: 0 for none or -h,
// 2 for a usage mistake, 3 for findings, 1 otherwise.
func finish(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stderr, usage)
		return 0
	}
	fmt.Fprintf(stderr, "fvpn-netbird-inventory: %s\n", db.StatementWordsIn(config.WordsIn(netbird.Words(err), err), err, role))
	var u usageError
	switch {
	case errors.As(err, &u):
		fmt.Fprintln(stderr, usage)
		return 2
	case errors.Is(err, errFindings):
		return 3
	default:
		return 1
	}
}

// listFlag collects a repeatable flag's values.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error {
	if v == "" {
		return errors.New("must not be empty")
	}
	*l = append(*l, v)
	return nil
}

func run(ctx context.Context, args []string, stdout io.Writer, open opener) error {
	fs := flag.NewFlagSet("fvpn-netbird-inventory", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configFile := fs.String("config", "", "control configuration file")
	restorePoint := fs.String("restore-point", "", "restore point, RFC 3339")
	var peers, routes listFlag
	fs.Var(&peers, "withdraw-peer", "remove this peer from every paid group (repeatable)")
	fs.Var(&routes, "disable-route", "turn this route off (repeatable)")
	actor := fs.String("actor", "", "administrator identity UUID, for a withdrawal")
	reason := fs.String("reason", "", "why, for a withdrawal")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return usageError{err.Error()}
	}
	if fs.NArg() != 0 {
		return usageError{"unexpected argument " + fs.Arg(0)}
	}
	if *configFile == "" {
		return usageError{"-config is required"}
	}
	var point time.Time
	if *restorePoint != "" {
		t, err := time.Parse(time.RFC3339, *restorePoint)
		if err != nil {
			return usageError{"-restore-point must be an RFC 3339 time, for example 2027-01-15T03:00:00Z"}
		}
		point = t.UTC()
	}
	w, err := parseWithdrawal(peers, routes, *actor, *reason)
	if err != nil {
		return err
	}
	src, closeSource, err := open(ctx, *configFile, w != nil)
	if err != nil {
		return err
	}
	defer closeSource()
	var ch changer
	if w != nil {
		var ok bool
		if ch, ok = src.(changer); !ok {
			return errors.New("the source cannot make changes")
		}
		admin, err := ch.IsAdmin(ctx, w.actor)
		if err != nil {
			return fmt.Errorf("read administrator identity: %w", db.Advise(err, ""))
		}
		if !admin {
			return fmt.Errorf("actor %s is not an administrator identity; fvpn-fup-admin admins lists them", w.actor)
		}
	}
	rep, err := inventory(ctx, src, point)
	if err != nil {
		// Nothing was changed yet, so a failed read can simply run again.
		return db.Advise(err, "")
	}
	enc := json.NewEncoder(stdout)
	if w != nil {
		if err := w.check(rep); err != nil {
			return err
		}
		if err := w.apply(ctx, ch, rep, enc); err != nil {
			return err
		}
		if rep, err = inventory(ctx, src, point); err != nil {
			return fmt.Errorf("after the changes: %w; changes printed above this line are done and audited, so %s", err, seeReport)
		}
	}
	for _, p := range rep.Peers {
		if err := enc.Encode(map[string]peerResult{"peer": p}); err != nil {
			return err
		}
	}
	for _, r := range rep.Routes {
		if err := enc.Encode(map[string]routeResult{"route": r}); err != nil {
			return err
		}
	}
	if err := enc.Encode(map[string]summary{"summary": rep.Summary}); err != nil {
		return err
	}
	if rep.Summary.Withdraw > 0 {
		return errFindings
	}
	return nil
}

// inventory reads the database records, then NetBird, and classifies them.
func inventory(ctx context.Context, src source, point time.Time) (report, error) {
	recs, err := src.Records(ctx)
	if err != nil {
		return report{}, fmt.Errorf("read database records: %w", err)
	}
	inv, err := src.ReadInventory(ctx)
	if err != nil {
		return report{}, fmt.Errorf("read NetBird peers and routes: %w", err)
	}
	return classify(inv, recs, point), nil
}

type peerResult struct {
	PeerID            string   `json:"peer_id"`
	Name              string   `json:"name,omitempty"`
	UserID            string   `json:"user_id,omitempty"`
	IP                string   `json:"ip,omitempty"`
	CreatedAt         string   `json:"created_at,omitempty"`
	LastLogin         string   `json:"last_login,omitempty"`
	AfterRestorePoint *bool    `json:"created_after_restore_point,omitempty"`
	Record            string   `json:"record"`
	NodeID            string   `json:"node_id,omitempty"`
	IncarnationID     string   `json:"incarnation_id,omitempty"`
	DeviceID          string   `json:"device_id,omitempty"`
	MemberID          string   `json:"member_id,omitempty"`
	DeviceStatus      string   `json:"device_status,omitempty"`
	PaidGroups        []string `json:"paid_groups,omitempty"`
	Routes            []string `json:"routes,omitempty"`
	Action            string   `json:"action"`
	Reason            string   `json:"reason"`
}

type routeResult struct {
	RouteID   string `json:"route_id"`
	NetworkID string `json:"network_id,omitempty"`
	Network   string `json:"network,omitempty"`
	PeerID    string `json:"peer_id,omitempty"`
	Enabled   bool   `json:"enabled"`
	Action    string `json:"action"`
	Reason    string `json:"reason"`
}

type summary struct {
	ObservedAt string `json:"observed_at"`
	Peers      int    `json:"peers"`
	Routes     int    `json:"routes"`
	Expected   int    `json:"expected"`
	Review     int    `json:"review"`
	Withdraw   int    `json:"withdraw"`
}

type report struct {
	Peers   []peerResult
	Routes  []routeResult
	Summary summary
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// servingNode reports whether a node incarnation may hold a NetBird peer that
// serves routes: the node's current, unrevoked incarnation of a node that is
// enrolling or registered.
func servingNode(i incarnation) (bool, string) {
	switch {
	case i.Revoked:
		return false, "node incarnation is revoked"
	case i.Lifecycle == "revoked" || i.Lifecycle == "retired":
		return false, "node is " + i.Lifecycle
	case !i.Current:
		return false, "not the node's current incarnation"
	case i.Lifecycle != "enrolling" && i.Lifecycle != "registered":
		return false, "node lifecycle state is " + i.Lifecycle
	}
	return true, ""
}

func classify(inv netbird.Inventory, recs records, point time.Time) report {
	routesByPeer := map[string][]string{}
	for _, r := range inv.Routes {
		if r.Enabled && r.Peer != "" {
			routesByPeer[r.Peer] = append(routesByPeer[r.Peer], r.NetworkID)
		}
	}
	var out report
	peers := slices.Clone(inv.Peers)
	slices.SortFunc(peers, func(a, b netbird.InventoryPeer) int { return strings.Compare(a.ID, b.ID) })
	for _, p := range peers {
		r := peerResult{PeerID: p.ID, Name: p.Name, UserID: p.UserID, IP: p.IP,
			CreatedAt: stamp(p.CreatedAt), LastLogin: stamp(p.LastLogin), Routes: routesByPeer[p.ID], Record: "none"}
		if !point.IsZero() && !p.CreatedAt.IsZero() {
			after := p.CreatedAt.After(point)
			r.AfterRestorePoint = &after
		}
		for _, g := range p.Groups {
			if netbird.IsPaidGroupName(g.Name) {
				r.PaidGroups = append(r.PaidGroups, g.Name)
			}
		}
		slices.Sort(r.PaidGroups)
		holds := len(r.PaidGroups) > 0 || len(r.Routes) > 0
		inc, isNode := recs.Incarnations[p.ID]
		dev, isDevice := recs.Devices[p.ID]
		switch {
		case isNode && isDevice:
			r.Record = "node_and_device"
			r.NodeID, r.IncarnationID = inc.NodeID, inc.IncarnationID
			r.DeviceID, r.MemberID, r.DeviceStatus = dev.ID, dev.MemberID, dev.Status
			r.Action, r.Reason = actionWithdraw, "peer is recorded as both a node and a member device"
			if !holds {
				r.Action = actionReview
			}
		case isNode:
			r.Record = "node"
			r.NodeID, r.IncarnationID = inc.NodeID, inc.IncarnationID
			ok, why := servingNode(inc)
			switch {
			case !ok && holds:
				r.Action, r.Reason = actionWithdraw, why
			case !ok:
				r.Action, r.Reason = actionReview, why+"; the peer still exists"
			case len(r.PaidGroups) > 0:
				r.Action, r.Reason = actionWithdraw, "node peer holds a paid group"
			default:
				r.Action, r.Reason = actionExpected, "current node incarnation"
			}
		case isDevice:
			r.Record = "device"
			r.DeviceID, r.MemberID, r.DeviceStatus = dev.ID, dev.MemberID, dev.Status
			switch {
			case len(r.Routes) > 0:
				r.Action, r.Reason = actionWithdraw, "member device serves a route"
			case dev.Status == "authorized" && dev.Fenced && holds:
				r.Action, r.Reason = actionWithdraw, "device authorization is fenced"
			case dev.Status == "authorized":
				r.Action, r.Reason = actionExpected, "authorized device"
			case holds:
				r.Action, r.Reason = actionWithdraw, "device is "+dev.Status+" but holds a paid group"
			case dev.Status == "pending":
				r.Action, r.Reason = actionExpected, "pending device without a paid group"
			default:
				r.Action, r.Reason = actionReview, "device is "+dev.Status+"; the peer still exists"
			}
		default:
			if holds {
				r.Action, r.Reason = actionWithdraw, "absent from the database and holds a paid group or route"
			} else {
				r.Action, r.Reason = actionReview, "absent from the database; holds no paid group or route"
			}
		}
		out.Peers = append(out.Peers, r)
	}
	routes := slices.Clone(inv.Routes)
	slices.SortFunc(routes, func(a, b netbird.InventoryRoute) int { return strings.Compare(a.ID, b.ID) })
	for _, rt := range routes {
		r := routeResult{RouteID: rt.ID, NetworkID: rt.NetworkID, Network: rt.Network, PeerID: rt.Peer, Enabled: rt.Enabled}
		inc, isNode := recs.Incarnations[rt.Peer]
		ok, why := false, "route peer is not a node incarnation in the database"
		switch {
		case rt.Peer == "" && len(rt.PeerGroups) > 0:
			why = "route is served through peer groups, which the adapters never create"
		case rt.Peer == "":
			why = "route names no routing peer"
		case isNode:
			ok, why = servingNode(inc)
		}
		switch {
		case ok:
			r.Action, r.Reason = actionExpected, "served by a current node incarnation"
		case rt.Enabled:
			r.Action, r.Reason = actionWithdraw, why
		default:
			r.Action, r.Reason = actionReview, why+"; the route is disabled"
		}
		out.Routes = append(out.Routes, r)
	}
	out.Summary = summary{ObservedAt: stamp(inv.ObservedAt), Peers: len(out.Peers), Routes: len(out.Routes)}
	for _, a := range append(actions(out.Peers), routeActions(out.Routes)...) {
		switch a {
		case actionExpected:
			out.Summary.Expected++
		case actionReview:
			out.Summary.Review++
		case actionWithdraw:
			out.Summary.Withdraw++
		}
	}
	return out
}

func actions(ps []peerResult) []string {
	a := make([]string, 0, len(ps))
	for _, p := range ps {
		a = append(a, p.Action)
	}
	return a
}

func routeActions(rs []routeResult) []string {
	a := make([]string, 0, len(rs))
	for _, r := range rs {
		a = append(a, r.Action)
	}
	return a
}

type dbSource struct {
	client     *netbird.Client
	pool       queryer
	deployment string
	// writer is the pool's write side, set only for a withdrawal run.
	writer *pgxpool.Pool
}

// queryer is the part of a pgx pool Records needs.
type queryer interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

func (s dbSource) ReadInventory(ctx context.Context) (netbird.Inventory, error) {
	inv, err := s.client.ReadInventory(ctx)
	return inv, outOfTime(err, "NetBird")
}

func (s dbSource) Records(ctx context.Context) (records, error) {
	return readRecords(ctx, s.pool, s.deployment)
}

func (s dbSource) IsAdmin(ctx context.Context, id uuid.UUID) (bool, error) {
	if s.writer == nil {
		return false, errors.New("source opened read-only")
	}
	var ok bool
	err := s.writer.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM admin_identities WHERE id = $1)`, id).Scan(&ok)
	return ok, err
}

// WithdrawPaidGroups and DisableRoute wait on both NetBird and the database:
// the adapter lock and the bindings live in the database.
func (s dbSource) WithdrawPaidGroups(ctx context.Context, peer string) ([]string, error) {
	groups, err := s.client.WithdrawPaidGroups(ctx, peer)
	return groups, outOfTime(err, "NetBird or the database")
}

func (s dbSource) DisableRoute(ctx context.Context, route string) (bool, error) {
	changed, err := s.client.DisableRoute(ctx, route)
	return changed, outOfTime(err, "NetBird or the database")
}

// timeError is the command's context ending while a call waited on what, said
// in words. The NetBird client returns the context's own error as it is, which
// db.StatementWordsIn would take for a database call that ran out of time, so
// timeError hides it from that search; errors.Is still finds it.
type timeError struct {
	err  error
	what string
}

func (e timeError) Error() string {
	if e.err == context.Canceled {
		return "the command was stopped before " + e.what + " answered"
	}
	return "the command's time ran out before " + e.what + " answered"
}

func (e timeError) Is(target error) bool { return target == e.err }

// outOfTime returns err, or a timeError when err is the context's own error
// as it is.
func outOfTime(err error, what string) error {
	if err == context.DeadlineExceeded || err == context.Canceled {
		return timeError{err: err, what: what}
	}
	return err
}

func (s dbSource) Audit(ctx context.Context, e audit.Entry) error {
	if s.writer == nil {
		return errors.New("source opened read-only")
	}
	ev, err := audit.NewEvent(e)
	if err != nil {
		return err
	}
	return db.InTx(ctx, s.writer, db.TxOptions{}, func(tx pgx.Tx) error { return audit.AppendEvent(ctx, tx, ev) })
}

// readRecords reads member devices and node incarnations of one deployment in
// one read-only, repeatable-read transaction, so both lists come from the same
// snapshot.
func readRecords(ctx context.Context, pool queryer, deployment string) (records, error) {
	recs := records{Devices: map[string]device{}, Incarnations: map[string]incarnation{}}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return recs, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	rows, err := tx.Query(ctx, `SELECT d.peer_id, d.id::text, d.member_id::text, d.status, f.device_id IS NOT NULL
		FROM member_devices d LEFT JOIN device_authorization_fences f ON f.device_id = d.id
		WHERE d.deployment_id = $1`, deployment)
	if err != nil {
		return recs, err
	}
	for rows.Next() {
		var peer string
		var d device
		if err := rows.Scan(&peer, &d.ID, &d.MemberID, &d.Status, &d.Fenced); err != nil {
			rows.Close()
			return recs, err
		}
		recs.Devices[peer] = d
	}
	if err := rows.Err(); err != nil {
		return recs, err
	}
	rows, err = tx.Query(ctx, `SELECT i.peer_id, i.node_id::text, i.id::text, n.lifecycle_state,
		i.revoked_at IS NOT NULL, n.current_incarnation_id IS NOT DISTINCT FROM i.id
		FROM node_incarnations i JOIN nodes n ON n.id = i.node_id
		WHERE i.deployment_id = $1 AND i.peer_id IS NOT NULL`, deployment)
	if err != nil {
		return recs, err
	}
	for rows.Next() {
		var peer string
		var i incarnation
		if err := rows.Scan(&peer, &i.NodeID, &i.IncarnationID, &i.Lifecycle, &i.Revoked, &i.Current); err != nil {
			rows.Close()
			return recs, err
		}
		recs.Incarnations[peer] = i
	}
	if err := rows.Err(); err != nil {
		return recs, err
	}
	return recs, tx.Commit(ctx)
}

// openSource builds the NetBird client and database pool from control.json,
// as fvpn-netbird-bootstrap does. A withdrawal run gets a second connection:
// the adapter lock holds one for the whole change, and the bindings it
// refreshes need another.
func openSource(ctx context.Context, configFile string, write bool) (source, func(), error) {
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
	conns := int32(1)
	if write {
		conns = 2
	}
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{MaxConns: conns})
	if err != nil {
		return nil, nil, err
	}
	// A read-only run takes no adapter lock; the bindings are there because the
	// client requires them. A withdrawal run locks and refreshes them.
	client, err := netbird.New(netbird.Config{BaseURL: nodes.NetBirdURL, DeploymentID: nodes.NetBirdDeployment, Token: token,
		Bindings: devices.NetBirdBindings{Pool: pool}, Timeout: 30 * time.Second})
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	src := dbSource{client: client, pool: pool, deployment: nodes.NetBirdDeployment}
	if write {
		src.writer = pool
	}
	return src, pool.Close, nil
}
