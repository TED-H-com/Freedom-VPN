// Command fvpn-fup-admin sets, revokes and lists the time-limited fair-use
// overrides an administrator gives one member (spec §11.1, FUP04). An override
// replaces the member's fair-use tier rate with a stated rate until it ends or
// is revoked. Setting or revoking one recomputes the member's fair-use state at
// once, writes an audit event naming the administrator, and, when the member's
// enforced rate changes, queues the same generation change the worker uses to
// send nodes a new member rate policy. Each node gets the override's end as the
// end of that rate.
//
// It reads the database connection and fup_mode from the control
// configuration, as fvpn-control does. In shadow mode the override is recorded
// and audited, but nodes do not shape by fair-use state, so it changes nothing
// on the wire until the mode is enforce.
//
// The override starts when it is set. -actor must be an administrator identity,
// which `admins` lists, so the audit trail names a real administrator. When a
// member has more than one override in force, the newest applies; list marks the
// others superseded, and revoking the newest puts the next one back in force.
// If a recompute fails after the change is recorded, `recompute` retries it.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	usagepkg "github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

const usage = `usage: fvpn-fup-admin -config FILE COMMAND [flags]

commands:
  admins
      list administrator identities, for -actor
  list -member UUID
      list the member's overrides, newest first
  set -member UUID -actor UUID -down-bps N -up-bps N -priority 0-7
      (-for DURATION | -until RFC3339) -reason TEXT
      give the member an override that starts now
  revoke -member UUID -override UUID -actor UUID -reason TEXT
      end an override early
  recompute -member UUID -actor UUID
      recompute the member's fair-use state, as set and revoke do`

// maxBps is the largest rate the API contract accepts (2^53 - 1). The smallest
// is 1: the desired-state compiler reads a fair-use rate of 0 as no fair-use cap,
// which would give the member the plan rate rather than a low one.
const maxBps = 9007199254740991

// maxReason is the longest reason the database accepts.
const maxReason = 500

// Override states, as list and set report them.
const (
	stateActive    = "active"
	stateScheduled = "scheduled"
	stateExpired   = "expired"
	stateRevoked   = "revoked"
	// stateSuperseded is an override inside its window that a newer one replaces.
	stateSuperseded = "superseded"
)

type adminIdentity struct {
	ID          uuid.UUID `json:"id"`
	Issuer      string    `json:"issuer"`
	ClientScope string    `json:"client_scope"`
	Subject     string    `json:"subject"`
	CreatedAt   time.Time `json:"created_at"`
}

// store is what the commands need from the database and the fair-use engine.
type store interface {
	Admins(context.Context) ([]adminIdentity, error)
	IsAdmin(context.Context, uuid.UUID) (bool, error)
	MemberExists(context.Context, uuid.UUID) (bool, error)
	Overrides(context.Context, uuid.UUID) ([]fup.MemberOverride, error)
	Set(context.Context, fup.SetOverrideInput) (*fup.MemberOverride, *fup.EvaluationResult, error)
	Revoke(context.Context, fup.RevokeOverrideInput) (*fup.EvaluationResult, error)
	Recompute(ctx context.Context, member, actor uuid.UUID, now time.Time) (*fup.EvaluationResult, error)
}

type opener func(ctx context.Context, configFile string) (store, func(), error)

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr, openStore, time.Now)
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
	fmt.Fprintf(stderr, "fvpn-fup-admin: %s\n", db.StatementWordsIn(config.Words(err), err, "fvpn_control"))
	var u usageError
	if errors.As(err, &u) {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	return 1
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, open opener, clock func() time.Time) error {
	fs := flag.NewFlagSet("fvpn-fup-admin", flag.ContinueOnError)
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
		return usageError{"a command is required: admins, list, set, revoke or recompute"}
	}
	sub, rest := fs.Arg(0), fs.Args()[1:]
	var cmd func(context.Context, store) error
	var err error
	switch sub {
	case "admins":
		cmd, err = parseAdmins(rest, stdout)
	case "list":
		cmd, err = parseList(rest, stdout, clock)
	case "set":
		cmd, err = parseSet(rest, stdout, stderr, clock)
	case "revoke":
		cmd, err = parseRevoke(rest, stdout, stderr, clock)
	case "recompute":
		cmd, err = parseRecompute(rest, stdout, clock)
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

func parseReason(cmd, value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", usageError{cmd + ": -reason is required"}
	}
	if len(value) > maxReason {
		return "", usageError{fmt.Sprintf("%s: -reason is longer than %d bytes", cmd, maxReason)}
	}
	return value, nil
}

func parseBps(cmd, name, value string) (int64, error) {
	if value == "" {
		return 0, usageError{fmt.Sprintf("%s: -%s is required", cmd, name)}
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 1 || n > maxBps {
		return 0, usageError{fmt.Sprintf("%s: -%s must be a whole number of bits per second from 1 to %d", cmd, name, int64(maxBps))}
	}
	return n, nil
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

// overrideView is a stored override with its state at read time.
type overrideView struct {
	fup.MemberOverride
	State string `json:"state"`
}

func view(ov fup.MemberOverride, now time.Time) overrideView {
	state := stateActive
	switch {
	case ov.RevokedAt != nil:
		state = stateRevoked
	case now.Before(ov.ValidFrom):
		state = stateScheduled
	case !now.Before(ov.ValidUntil):
		state = stateExpired
	}
	return overrideView{MemberOverride: ov, State: state}
}

// views gives each override its state. ovs is newest first, as the store reads
// them, and the newest override in its window is the one the engine applies, so
// any older override in its window is superseded.
func views(ovs []fup.MemberOverride, now time.Time) []overrideView {
	out := make([]overrideView, 0, len(ovs))
	inForce := false
	for _, ov := range ovs {
		v := view(ov, now)
		if v.State == stateActive {
			if inForce {
				v.State = stateSuperseded
			}
			inForce = true
		}
		out = append(out, v)
	}
	return out
}

// inForce is the override the engine applies now, if any.
func inForce(ovs []fup.MemberOverride, now time.Time) *fup.MemberOverride {
	for _, v := range views(ovs, now) {
		if v.State == stateActive {
			ov := v.MemberOverride
			return &ov
		}
	}
	return nil
}

// recomputeCause is the recompute's own error inside an ErrRecomputeFailed,
// said in words when no fair_use policy revision is active.
func recomputeCause(err error) error {
	if w, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range w.Unwrap() {
			if !errors.Is(e, fup.ErrRecomputeFailed) {
				return policyWords(e)
			}
		}
	}
	return policyWords(err)
}

// noPolicy says that no fair_use policy revision is active in place of the
// engine's own text, and keeps that error in the chain.
type noPolicy struct{ err error }

func (n noPolicy) Error() string {
	return "no fair-use policy is active, so there are no tiers to place the member in"
}

func (n noPolicy) Unwrap() error { return n.err }

// activateFirst is the step recompute waits for while no fair_use policy
// revision is active.
const activateFirst = "activate a fair-use policy on the admin portal's Plans & Fair Use page, then "

// policyWords returns err said in words when it is the engine's
// ErrNoActiveFairUsePolicy, and err as it is otherwise.
func policyWords(err error) error {
	if errors.Is(err, fup.ErrNoActiveFairUsePolicy) {
		return noPolicy{err}
	}
	return err
}

// firstStep is what to do before recompute can apply a change: activate a
// fair-use policy while none is, nothing otherwise.
func firstStep(err error) string {
	if errors.Is(err, fup.ErrNoActiveFairUsePolicy) {
		return activateFirst
	}
	return ""
}

func parseList(args []string, stdout io.Writer, clock func() time.Time) (func(context.Context, store) error, error) {
	fs := newFlags("list")
	member := fs.String("member", "", "member UUID")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	memberID, err := parseID("list", "member", *member)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, s store) error {
		if err := requireMember(ctx, s, memberID); err != nil {
			return err
		}
		ovs, err := s.Overrides(ctx, memberID)
		if err != nil {
			return db.Advise(err, "")
		}
		now := clock().UTC()
		return writeJSON(stdout, map[string]any{"member_id": memberID, "read_at": now, "overrides": views(ovs, now)})
	}, nil
}

func parseSet(args []string, stdout, stderr io.Writer, clock func() time.Time) (func(context.Context, store) error, error) {
	fs := newFlags("set")
	member := fs.String("member", "", "member UUID")
	actor := fs.String("actor", "", "administrator identity UUID")
	down := fs.String("down-bps", "", "download rate in bits per second")
	up := fs.String("up-bps", "", "upload rate in bits per second")
	priority := fs.String("priority", "", "traffic class 0 to 7; a lower number is favored, as in the policy's tiers")
	duration := fs.Duration("for", 0, "how long the override lasts, for example 72h")
	until := fs.String("until", "", "when the override ends, RFC 3339")
	reason := fs.String("reason", "", "why the member gets the override")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	var in fup.SetOverrideInput
	var err error
	if in.MemberID, err = parseID("set", "member", *member); err != nil {
		return nil, err
	}
	if in.ActorID, err = parseID("set", "actor", *actor); err != nil {
		return nil, err
	}
	if in.DownBps, err = parseBps("set", "down-bps", *down); err != nil {
		return nil, err
	}
	if in.UpBps, err = parseBps("set", "up-bps", *up); err != nil {
		return nil, err
	}
	if *priority == "" {
		return nil, usageError{"set: -priority is required; the active fair_use policy's tiers show the classes in use"}
	}
	if in.Priority, err = strconv.Atoi(*priority); err != nil || in.Priority < 0 || in.Priority > 7 {
		return nil, usageError{"set: -priority must be from 0 to 7"}
	}
	if in.Reason, err = parseReason("set", *reason); err != nil {
		return nil, err
	}
	if (*duration == 0) == (*until == "") {
		return nil, usageError{"set: give exactly one of -for and -until"}
	}
	if *duration < 0 {
		return nil, usageError{"set: -for must be positive"}
	}
	var end time.Time
	if *until != "" {
		if end, err = time.Parse(time.RFC3339, *until); err != nil {
			return nil, usageError{"set: -until must be an RFC 3339 time, for example 2027-01-15T03:00:00Z"}
		}
	}
	return func(ctx context.Context, s store) error {
		now := clock().UTC()
		in.Now, in.ValidFrom = now, now
		in.ValidUntil = end.UTC()
		if *duration > 0 {
			in.ValidUntil = now.Add(*duration)
		}
		if !in.ValidUntil.After(now) {
			return usageError{"set: the override must end in the future"}
		}
		if err := requireAdmin(ctx, s, in.ActorID); err != nil {
			return err
		}
		if err := requireMember(ctx, s, in.MemberID); err != nil {
			return err
		}
		before, err := s.Overrides(ctx, in.MemberID)
		if err != nil {
			return db.Advise(err, "")
		}
		replaced := inForce(before, now)
		ov, eval, err := s.Set(ctx, in)
		if ov == nil {
			if err == nil {
				err = errors.New("the fair-use engine returned no override")
			}
			return db.Advise(err, "the override may or may not be recorded, so run list for the member before you set it again")
		}
		out := map[string]any{"override": view(*ov, now)}
		if eval != nil {
			out["evaluation"] = eval
		}
		if werr := writeJSON(stdout, out); werr != nil {
			return werr
		}
		if replaced != nil {
			fmt.Fprintf(stderr, "override %s supersedes override %s, which ends %s; revoking the new one puts it back in force\n",
				ov.ID, replaced.ID, replaced.ValidUntil.UTC().Format(time.RFC3339))
		}
		if err != nil {
			return fmt.Errorf("override %s is recorded, but recomputing the member's fair-use state failed: %w; "+
				"%srun recompute for this member to apply it", ov.ID, recomputeCause(err), firstStep(err))
		}
		if eval != nil && eval.Mode != api.FairUsePayloadModeEnforce {
			fmt.Fprintf(stderr, "fair-use mode is %s: the override is recorded and audited, but nodes do not shape by it until the mode is enforce\n", eval.Mode)
		}
		return nil
	}, nil
}

func parseRevoke(args []string, stdout, stderr io.Writer, clock func() time.Time) (func(context.Context, store) error, error) {
	fs := newFlags("revoke")
	member := fs.String("member", "", "member UUID")
	override := fs.String("override", "", "override UUID, as list shows it")
	actor := fs.String("actor", "", "administrator identity UUID")
	reason := fs.String("reason", "", "why the override ends early")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	in := fup.RevokeOverrideInput{}
	var err error
	if in.MemberID, err = parseID("revoke", "member", *member); err != nil {
		return nil, err
	}
	if in.OverrideID, err = parseID("revoke", "override", *override); err != nil {
		return nil, err
	}
	if in.ActorID, err = parseID("revoke", "actor", *actor); err != nil {
		return nil, err
	}
	if in.Reason, err = parseReason("revoke", *reason); err != nil {
		return nil, err
	}
	return func(ctx context.Context, s store) error {
		if err := requireAdmin(ctx, s, in.ActorID); err != nil {
			return err
		}
		if err := requireMember(ctx, s, in.MemberID); err != nil {
			return err
		}
		in.Now = clock().UTC()
		eval, err := s.Revoke(ctx, in)
		if errors.Is(err, fup.ErrRecomputeFailed) {
			if werr := writeJSON(stdout, map[string]any{"override_id": in.OverrideID, "revoked_at": in.Now}); werr != nil {
				return werr
			}
			return fmt.Errorf("override %s is revoked, but recomputing the member's fair-use state failed: %w; "+
				"%srun recompute for this member to apply the revocation", in.OverrideID, recomputeCause(err), firstStep(err))
		}
		if errors.Is(err, fup.ErrMemberStateNotFound) {
			return fmt.Errorf("member %s has no unrevoked override %s", in.MemberID, in.OverrideID)
		}
		if err != nil {
			return db.Advise(err, "the revocation may or may not be recorded, so run list for the member to see whether the override is revoked")
		}
		if err := writeJSON(stdout, map[string]any{"override_id": in.OverrideID, "revoked_at": in.Now, "evaluation": eval}); err != nil {
			return err
		}
		if eval != nil && eval.OverrideID != nil && *eval.OverrideID != in.OverrideID {
			fmt.Fprintf(stderr, "override %s is in force for the member now\n", *eval.OverrideID)
		}
		return nil
	}, nil
}

func parseRecompute(args []string, stdout io.Writer, clock func() time.Time) (func(context.Context, store) error, error) {
	fs := newFlags("recompute")
	member := fs.String("member", "", "member UUID")
	actor := fs.String("actor", "", "administrator identity UUID")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	memberID, err := parseID("recompute", "member", *member)
	if err != nil {
		return nil, err
	}
	actorID, err := parseID("recompute", "actor", *actor)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, s store) error {
		if err := requireAdmin(ctx, s, actorID); err != nil {
			return err
		}
		if err := requireMember(ctx, s, memberID); err != nil {
			return err
		}
		eval, err := s.Recompute(ctx, memberID, actorID, clock().UTC())
		if errors.Is(err, fup.ErrNoActiveFairUsePolicy) {
			return fmt.Errorf("%w; nothing was changed; %srun recompute again", noPolicy{err}, activateFirst)
		}
		if err != nil {
			return db.Advise(err, "the recompute may or may not have finished; running recompute again is safe")
		}
		return writeJSON(stdout, map[string]any{"evaluation": eval})
	}, nil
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

func requireMember(ctx context.Context, s store, id uuid.UUID) error {
	ok, err := s.MemberExists(ctx, id)
	if err != nil {
		return db.Advise(err, "")
	}
	if !ok {
		return fmt.Errorf("member %s not found", id)
	}
	return nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// dbStore reads and writes through the control database role.
type dbStore struct {
	pool   *pgxpool.Pool
	engine *fup.Engine
}

func openStore(ctx context.Context, configFile string) (store, func(), error) {
	c, err := config.Load(configFile)
	if err != nil {
		return nil, nil, err
	}
	if err := config.ValidatePoliciesCentralBounds(c); err != nil {
		return nil, nil, err
	}
	pCfg, err := config.LoadPolicies(c.PoliciesConfigFile)
	if err != nil {
		return nil, nil, err
	}
	dsn, err := config.ReadSecretSetting("database_url_file", c.DatabaseURLFile)
	if err != nil {
		return nil, nil, err
	}
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{MaxConns: 2})
	if err != nil {
		return nil, nil, err
	}
	s, err := newDBStore(pool, pCfg.FUPMode)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return s, pool.Close, nil
}

// newDBStore builds the fair-use engine the way fvpn-control does, with the
// same fup_mode override, so a recompute here matches one there.
func newDBStore(pool *pgxpool.Pool, mode string) (*dbStore, error) {
	uSvc, err := usagepkg.NewService(usagepkg.Config{Pool: pool})
	if err != nil {
		return nil, err
	}
	engine := fup.NewEngine(pool, fup.NewUsageServiceReader(uSvc, pool), nil, nil)
	if mode != "" {
		engine.SetModeOverride(mode)
	}
	return &dbStore{pool: pool, engine: engine}, nil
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

func (s *dbStore) MemberExists(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM members WHERE id = $1)`, id).Scan(&ok); err != nil {
		return false, fmt.Errorf("read member: %w", err)
	}
	return ok, nil
}

func (s *dbStore) Overrides(ctx context.Context, member uuid.UUID) ([]fup.MemberOverride, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, member_id, down_bps, up_bps, priority, valid_from, valid_until, reason, actor_id, created_at,
		       revoked_at, revoked_by, revocation_reason
		FROM fup_member_overrides
		WHERE member_id = $1
		ORDER BY created_at DESC, id DESC`, member)
	if err != nil {
		return nil, fmt.Errorf("read overrides: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (fup.MemberOverride, error) {
		var ov fup.MemberOverride
		err := row.Scan(&ov.ID, &ov.MemberID, &ov.DownBps, &ov.UpBps, &ov.Priority, &ov.ValidFrom, &ov.ValidUntil,
			&ov.Reason, &ov.ActorID, &ov.CreatedAt, &ov.RevokedAt, &ov.RevokedBy, &ov.RevocationReason)
		ov.ValidFrom, ov.ValidUntil, ov.CreatedAt = ov.ValidFrom.UTC(), ov.ValidUntil.UTC(), ov.CreatedAt.UTC()
		if ov.RevokedAt != nil {
			at := ov.RevokedAt.UTC()
			ov.RevokedAt = &at
		}
		return ov, err
	})
	if err != nil {
		return nil, fmt.Errorf("read overrides: %w", err)
	}
	return out, nil
}

func (s *dbStore) Set(ctx context.Context, in fup.SetOverrideInput) (*fup.MemberOverride, *fup.EvaluationResult, error) {
	return s.engine.SetOverride(ctx, in)
}

func (s *dbStore) Revoke(ctx context.Context, in fup.RevokeOverrideInput) (*fup.EvaluationResult, error) {
	return s.engine.RevokeOverride(ctx, in)
}

func (s *dbStore) Recompute(ctx context.Context, member, actor uuid.UUID, now time.Time) (*fup.EvaluationResult, error) {
	return s.engine.Compute(ctx, fup.ComputeInput{MemberID: member, Actor: actor.String(), Now: now})
}
