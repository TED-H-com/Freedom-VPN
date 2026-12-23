// Command fvpn-member-admin shows a member account's state and closes a member
// account (spec §9.2). Closing sets the account to closed, ends the member's
// device bindings, closes its devices and recomputes its entitlement to closed,
// in one transaction with an audit event that names the administrator. The
// entitlement change queues the work that withdraws the member's devices from
// NetBird and recompiles the affected nodes' policy, as a suspension does. A
// closed member cannot sign in or start a checkout, and the scheduled retention
// purge clears its personal fields once closed_at is older than the purge job's
// closed_member_retention_days. Closing cannot be undone.
//
// It reads the database connection and the member settings from the control
// configuration, as fvpn-control does, and runs as the fvpn_control role.
//
// close refuses while any of the member's subscriptions has a provider status
// other than canceled or incomplete_expired, because closing the account does
// not stop the provider from charging. Cancel the subscription in the provider's
// dashboard first; show reads the status the provider's webhook records.
// -version must be the resource_version that show prints, so a change made
// since the operator looked makes close fail rather than act on stale state.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/TED-H-com/Freedom-VPN/internal/members"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

const usage = `usage: fvpn-member-admin -config FILE COMMAND [flags]

commands:
  admins
      list administrator identities, for -actor
  show -member UUID
      print the member's account status, resource_version, entitlement state
      and subscriptions
  close -member UUID -actor UUID -version N -reason TEXT
      close the member's account; N is the resource_version show prints`

// maxReason is the longest reason, in characters, that members.Service.Close
// accepts.
const maxReason = 500

// closedSubscription lists the provider statuses after which the provider no
// longer charges the subscription.
var closedSubscription = map[string]bool{"canceled": true, "incomplete_expired": true}

type adminIdentity struct {
	ID          uuid.UUID `json:"id"`
	Issuer      string    `json:"issuer"`
	ClientScope string    `json:"client_scope"`
	Subject     string    `json:"subject"`
	CreatedAt   time.Time `json:"created_at"`
}

type entitlementView struct {
	State      string     `json:"state"`
	Revision   decstr.U64 `json:"revision"`
	ComputedAt time.Time  `json:"computed_at"`
}

type subscriptionView struct {
	ID                uuid.UUID  `json:"subscription_id"`
	Provider          string     `json:"provider"`
	ProviderStatus    string     `json:"provider_status"`
	Primary           bool       `json:"is_primary"`
	Active            bool       `json:"is_active"`
	CancelAtPeriodEnd bool       `json:"cancel_at_period_end"`
	PaidThrough       *time.Time `json:"paid_through"`
}

// memberView is the account state show prints. It leaves out the member's name,
// email and notes; the administrator console shows those.
type memberView struct {
	ID                uuid.UUID          `json:"member_id"`
	Status            string             `json:"status"`
	ResourceVersion   decstr.U64         `json:"resource_version"`
	CreatedAt         time.Time          `json:"created_at"`
	ClosedAt          *time.Time         `json:"closed_at"`
	AdminSuspended    bool               `json:"admin_suspended"`
	AuthorizedDevices int                `json:"authorized_devices"`
	Entitlement       *entitlementView   `json:"entitlement"`
	Subscriptions     []subscriptionView `json:"subscriptions"`
}

type closeInput struct {
	Member, Actor uuid.UUID
	Version       decstr.U64
	Reason        string
}

type closeResult struct {
	OperationID *uuid.UUID
	Revision    decstr.U64
	Replayed    bool
}

// store is what the commands need from the database and the member service.
type store interface {
	Admins(context.Context) ([]adminIdentity, error)
	IsAdmin(context.Context, uuid.UUID) (bool, error)
	// Member returns nil when no member has the id.
	Member(context.Context, uuid.UUID) (*memberView, error)
	Close(context.Context, closeInput) (closeResult, error)
}

type opener func(ctx context.Context, configFile string) (store, func(), error)

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr, openStore)
	cancel()
	if code := finish(os.Stderr, err); code != 0 {
		os.Exit(code)
	}
}

// finish prints what stopped the command, with a configuration or secret
// file it could not use and a database statement that failed said in words,
// and returns the exit status: 0 for none or -h, 2 for a usage mistake, 1
// otherwise.
func finish(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stderr, usage)
		return 0
	}
	fmt.Fprintf(stderr, "fvpn-member-admin: %s\n", db.StatementWordsIn(config.Words(err), err, "fvpn_control"))
	var u usageError
	if errors.As(err, &u) {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	return 1
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, open opener) error {
	fs := flag.NewFlagSet("fvpn-member-admin", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configFile := fs.String("config", "", "control configuration file")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return usageError{err.Error()}
	}
	if *configFile == "" {
		return usageError{"-config is required"}
	}
	if fs.NArg() == 0 {
		return usageError{"a command is required: admins, show or close"}
	}
	sub, rest := fs.Arg(0), fs.Args()[1:]
	var cmd func(context.Context, store) error
	var err error
	switch sub {
	case "admins":
		cmd, err = parseAdmins(rest, stdout)
	case "show":
		cmd, err = parseShow(rest, stdout)
	case "close":
		cmd, err = parseClose(rest, stdout, stderr)
	default:
		return usageError{fmt.Sprintf("unknown command %q", sub)}
	}
	if err != nil {
		return err
	}
	s, closeStore, err := open(ctx, *configFile)
	if err != nil {
		return err
	}
	defer closeStore()
	return cmd(ctx, s)
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return usageError{fs.Name() + ": " + err.Error()}
	}
	if fs.NArg() != 0 {
		return usageError{fmt.Sprintf("%s: unexpected argument %q", fs.Name(), fs.Arg(0))}
	}
	return nil
}

func parseID(cmd, name, value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.Nil, usageError{fmt.Sprintf("%s: -%s is required", cmd, name)}
	}
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, usageError{fmt.Sprintf("%s: -%s must be a UUID", cmd, name)}
	}
	return id, nil
}

func parseAdmins(args []string, stdout io.Writer) (func(context.Context, store) error, error) {
	if err := parseFlags(newFlags("admins"), args); err != nil {
		return nil, err
	}
	return func(ctx context.Context, s store) error {
		admins, err := s.Admins(ctx)
		if err != nil {
			return db.Advise(err, "")
		}
		return writeJSON(stdout, map[string]any{"admins": admins})
	}, nil
}

func parseShow(args []string, stdout io.Writer) (func(context.Context, store) error, error) {
	fs := newFlags("show")
	member := fs.String("member", "", "member UUID")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	id, err := parseID("show", "member", *member)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, s store) error {
		m, err := requireMember(ctx, s, id)
		if err != nil {
			return err
		}
		return writeJSON(stdout, m)
	}, nil
}

func parseClose(args []string, stdout, stderr io.Writer) (func(context.Context, store) error, error) {
	fs := newFlags("close")
	member := fs.String("member", "", "member UUID")
	actor := fs.String("actor", "", "administrator identity UUID")
	version := fs.String("version", "", "the member's resource_version, as show prints it")
	reason := fs.String("reason", "", "why the account is closed; required, but only a hash of it is stored")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	var in closeInput
	var err error
	if in.Member, err = parseID("close", "member", *member); err != nil {
		return nil, err
	}
	if in.Actor, err = parseID("close", "actor", *actor); err != nil {
		return nil, err
	}
	if *version == "" {
		return nil, usageError{"close: -version is required; show prints the member's resource_version"}
	}
	if in.Version, err = decstr.Parse(*version); err != nil || in.Version == 0 {
		return nil, usageError{"close: -version must be the member's resource_version, a whole number from 1"}
	}
	if strings.TrimSpace(*reason) == "" {
		return nil, usageError{"close: -reason is required"}
	}
	if utf8.RuneCountInString(*reason) > maxReason {
		return nil, usageError{fmt.Sprintf("close: -reason is longer than %d characters", maxReason)}
	}
	in.Reason = *reason
	return func(ctx context.Context, s store) error {
		if err := requireAdmin(ctx, s, in.Actor); err != nil {
			return err
		}
		m, err := requireMember(ctx, s, in.Member)
		if err != nil {
			return err
		}
		if m.Status == "closed" {
			if err := writeJSON(stdout, map[string]any{"member_id": m.ID, "status": m.Status, "closed_at": m.ClosedAt}); err != nil {
				return err
			}
			fmt.Fprintf(stderr, "member %s was already closed; nothing changed\n", m.ID)
			return nil
		}
		if m.ResourceVersion != in.Version {
			return versionError(in.Member, in.Version, m.ResourceVersion)
		}
		var open []string
		for _, sub := range m.Subscriptions {
			if !closedSubscription[sub.ProviderStatus] {
				open = append(open, fmt.Sprintf("%s (%s status %s)", sub.ID, sub.Provider, sub.ProviderStatus))
			}
		}
		if len(open) > 0 {
			return fmt.Errorf("member %s has a subscription the provider can still charge: %s; "+
				"cancel it in the provider's dashboard, wait until show prints provider_status canceled, then close the account",
				in.Member, strings.Join(open, ", "))
		}
		res, err := s.Close(ctx, in)
		if errors.Is(err, db.ErrVersionConflict) {
			// The member changed between the read above and the locked check.
			now, rerr := s.Member(ctx, in.Member)
			if rerr == nil && now != nil {
				return versionError(in.Member, in.Version, now.ResourceVersion)
			}
			return fmt.Errorf("member %s changed while closing; run show and check the member again", in.Member)
		}
		if err != nil {
			return db.Advise(err, "the account may or may not be closed; running the same close again is safe, because it closes the account or says it was already closed")
		}
		out := map[string]any{"member_id": in.Member, "status": "closed", "entitlement_revision": res.Revision, "replayed": res.Replayed}
		if res.OperationID != nil {
			out["operation_id"] = *res.OperationID
		}
		if err := writeJSON(stdout, out); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "member %s is closed; the worker withdraws its devices from NetBird and recompiles the affected nodes' policy\n", in.Member)
		return nil
	}, nil
}

func versionError(member uuid.UUID, want, have decstr.U64) error {
	return fmt.Errorf("member %s is at resource_version %s, not %s; it changed since it was read, so run show, check the member, and pass -version %s",
		member, have, want, have)
}

func requireAdmin(ctx context.Context, s store, id uuid.UUID) error {
	ok, err := s.IsAdmin(ctx, id)
	if err != nil {
		return db.Advise(err, "")
	}
	if !ok {
		return fmt.Errorf("actor %s is not an administrator identity; the admins command lists them", id)
	}
	return nil
}

func requireMember(ctx context.Context, s store, id uuid.UUID) (*memberView, error) {
	m, err := s.Member(ctx, id)
	if err != nil {
		return nil, db.Advise(err, "")
	}
	if m == nil {
		return nil, fmt.Errorf("member %s not found", id)
	}
	return m, nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// dbStore reads through the control database role and closes through the
// member service fvpn-control builds.
type dbStore struct {
	pool    *pgxpool.Pool
	members *members.Service
}

func openStore(ctx context.Context, configFile string) (store, func(), error) {
	c, err := config.Load(configFile)
	if err != nil {
		return nil, nil, err
	}
	if c.MembersConfigFile == "" {
		return nil, nil, errors.New("members_config_file is not set in the control configuration")
	}
	m, err := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer)
	if err != nil {
		return nil, nil, err
	}
	ec, err := m.Entitlements()
	if err != nil {
		return nil, nil, fmt.Errorf("member entitlement settings: %w", err)
	}
	engine, err := entitlement.NewStore(ec)
	if err != nil {
		return nil, nil, fmt.Errorf("member entitlement settings: %w", err)
	}
	dsn, err := config.ReadSecretSetting("database_url_file", c.DatabaseURLFile)
	if err != nil {
		return nil, nil, err
	}
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{MaxConns: 2})
	if err != nil {
		return nil, nil, err
	}
	return newDBStore(pool, engine), pool.Close, nil
}

func newDBStore(pool *pgxpool.Pool, engine *entitlement.Store) *dbStore {
	return &dbStore{pool: pool, members: &members.Service{Pool: pool, Entitlements: engine}}
}

func (s *dbStore) Admins(ctx context.Context) ([]adminIdentity, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, issuer, client_scope, subject, created_at FROM admin_identities ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("read administrator identities: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (adminIdentity, error) {
		var a adminIdentity
		err := row.Scan(&a.ID, &a.Issuer, &a.ClientScope, &a.Subject, &a.CreatedAt)
		a.CreatedAt = a.CreatedAt.UTC()
		return a, err
	})
	if err != nil {
		return nil, fmt.Errorf("read administrator identities: %w", err)
	}
	if out == nil {
		out = []adminIdentity{}
	}
	return out, nil
}

func (s *dbStore) IsAdmin(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM admin_identities WHERE id = $1)`, id).Scan(&ok); err != nil {
		return false, fmt.Errorf("read administrator identity: %w", err)
	}
	return ok, nil
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func (s *dbStore) Member(ctx context.Context, id uuid.UUID) (*memberView, error) {
	m := memberView{ID: id, Subscriptions: []subscriptionView{}}
	err := s.pool.QueryRow(ctx, `
		SELECT m.status, m.resource_version::text, m.created_at, m.closed_at, m.admin_suspended,
		       (SELECT count(*) FROM member_devices d WHERE d.member_id = m.id AND d.status = 'authorized')
		FROM members m WHERE m.id = $1`, id).Scan(&m.Status, &m.ResourceVersion, &m.CreatedAt, &m.ClosedAt, &m.AdminSuspended, &m.AuthorizedDevices)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read member: %w", err)
	}
	m.CreatedAt, m.ClosedAt = m.CreatedAt.UTC(), utcPtr(m.ClosedAt)
	var e entitlementView
	err = s.pool.QueryRow(ctx, `SELECT state, revision::text, computed_at FROM entitlements WHERE member_id = $1`, id).Scan(&e.State, &e.Revision, &e.ComputedAt)
	switch {
	case err == nil:
		e.ComputedAt = e.ComputedAt.UTC()
		m.Entitlement = &e
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("read entitlement: %w", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, provider, provider_status, is_primary, is_active, cancel_at_period_end, paid_through
		FROM subscriptions WHERE member_id = $1 ORDER BY created_at, id`, id)
	if err != nil {
		return nil, fmt.Errorf("read subscriptions: %w", err)
	}
	subs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (subscriptionView, error) {
		var v subscriptionView
		err := row.Scan(&v.ID, &v.Provider, &v.ProviderStatus, &v.Primary, &v.Active, &v.CancelAtPeriodEnd, &v.PaidThrough)
		v.PaidThrough = utcPtr(v.PaidThrough)
		return v, err
	})
	if err != nil {
		return nil, fmt.Errorf("read subscriptions: %w", err)
	}
	if subs != nil {
		m.Subscriptions = subs
	}
	return &m, nil
}

func (s *dbStore) Close(ctx context.Context, in closeInput) (closeResult, error) {
	c := entitlement.Command{
		Actor: entitlement.Actor{ID: in.Actor, Role: "admin", RequestID: uuid.New()},
		Key:   uuid.New(),
	}
	change, err := s.members.Close(ctx, c, in.Member, &in.Version, in.Reason)
	if err != nil {
		return closeResult{}, err
	}
	return closeResult{OperationID: change.OperationID, Revision: change.Revision, Replayed: change.Replayed}, nil
}
