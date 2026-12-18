// Command fvpn-retention-purge runs the authorized retention purge (§15.4,
// §16.4, F-03) for the four targets that purge_retained accepts. It reads
// the retention periods from the usage configuration that control.json names,
// derives each cutoff at a UTC midnight, and calls
// purge_retained(target, cutoff, reason) once per target, each in its own
// transaction. The database function refuses a cutoff newer than its own
// retention_config minimum, deletes only eligible rows, and writes one
// retention.purge audit row per call. The closed_members target deletes no
// row: it clears the personal fields of members closed before the cutoff
// (closed_member_retention_days, default 30), and its line reports
// cleared_members. Run it daily as the fvpn_retention role, which needs only
// EXECUTE on purge_retained. It does not purge service logs.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
)

const usageText = `usage:
  fvpn-retention-purge -config FILE [-dry-run]`

// reason is recorded in each retention.purge audit row.
const reason = "scheduled retention purge (fvpn-retention-purge)"

// target names one purge_retained target, the usage.json setting that sets
// its period, and the retention_config column the database enforces.
type target struct {
	Name    string
	Setting string
	Column  string
}

// targets runs payloads before rollups, because a payload is eligible only
// while clean rollups still cover it. closed_members clears rather than
// deletes, so its count is reported as cleared_members.
var targets = []target{
	{"usage_event_payloads", "raw_usage_retention_days", "raw_usage_days"},
	{"usage_rollups", "rollup_retention_months", "rollup_months"},
	{"audit_events", "audit_retention_days", "audit_days"},
	{closedMembers, "closed_member_retention_days", "closed_member_days"},
}

// closedMembers is the purge_retained target that clears closed members'
// personal fields (§16.4).
const closedMembers = "closed_members"

// purger calls purge_retained once and returns the deleted row count.
type purger interface {
	Purge(ctx context.Context, target string, cutoff time.Time, reason string) (int64, error)
}

// opener connects to the database that control.json selects. close releases it.
type opener func(ctx context.Context, c config.Config) (p purger, close func(), err error)

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// errFailed reports that at least one target failed after every target ran.
var errFailed = errors.New("one or more targets failed")

// result is one output line.
type result struct {
	Target      string `json:"target"`
	Setting     string `json:"setting"`
	Value       int    `json:"value"`
	Cutoff      string `json:"cutoff"`
	DeletedRows *int64 `json:"deleted_rows,omitempty"`
	// ClearedMembers replaces DeletedRows on the closed_members line.
	ClearedMembers *int64 `json:"cleared_members,omitempty"`
	DryRun         bool   `json:"dry_run,omitempty"`
	Error          string `json:"error,omitempty"`
}

func main() {
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithTimeout(signalCtx, time.Hour)
	err := run(ctx, os.Args[1:], os.Stdout, time.Now(), openPool)
	cancel()
	stop()
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, usageText)
			return
		}
		fmt.Fprintf(os.Stderr, "fvpn-retention-purge: %v\n", err)
		var u usageError
		if errors.As(err, &u) {
			fmt.Fprintln(os.Stderr, usageText)
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer, now time.Time, open opener) error {
	fs := flag.NewFlagSet("fvpn-retention-purge", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configFile := fs.String("config", "", "central JSON configuration file (control.json)")
	dryRun := fs.Bool("dry-run", false, "print each target's cutoff without connecting to the database")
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
	c, err := config.Load(*configFile)
	if err != nil {
		return err
	}
	if c.UsageConfigFile == "" {
		return errors.New("control configuration names no usage_config_file")
	}
	u, err := config.LoadUsage(c.UsageConfigFile)
	if err != nil {
		return err
	}
	plan := planCutoffs(u, now)
	enc := json.NewEncoder(stdout)
	if *dryRun {
		for _, r := range plan {
			r.DryRun = true
			if err := enc.Encode(r); err != nil {
				return err
			}
		}
		return nil
	}
	p, closeFn, err := open(ctx, c)
	if err != nil {
		return err
	}
	defer closeFn()
	failed := false
	for i, r := range plan {
		cutoff, _ := time.Parse(time.RFC3339, r.Cutoff)
		n, err := p.Purge(ctx, r.Target, cutoff, reason)
		if err != nil {
			failed = true
			r.Error = describe(targets[i], err)
		} else if r.Target == closedMembers {
			r.ClearedMembers = &n
		} else {
			r.DeletedRows = &n
		}
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	if failed {
		return errFailed
	}
	return nil
}

// planCutoffs returns one result per target with its cutoff. Each cutoff is
// the UTC midnight at or before now minus the configured period, so a daily
// run keeps whole days and never asks for less than the setting allows.
func planCutoffs(u config.UsageConfig, now time.Time) []result {
	now = now.UTC()
	values := map[string]int{
		"raw_usage_retention_days": u.RawUsageRetentionDays,
		"rollup_retention_months":  u.RollupRetentionMonths,
		"audit_retention_days":     u.AuditRetentionDays,
		// Omitted from usage.json, it is the 30-day default.
		"closed_member_retention_days": u.ClosedMemberDays(),
	}
	out := make([]result, 0, len(targets))
	for _, t := range targets {
		v := values[t.Setting]
		var at time.Time
		if strings.HasSuffix(t.Setting, "_months") {
			at = subtractMonths(now, v)
		} else {
			at = now.AddDate(0, 0, -v)
		}
		out = append(out, result{Target: t.Name, Setting: t.Setting, Value: v, Cutoff: midnight(at).Format(time.RFC3339)})
	}
	return out
}

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// subtractMonths moves t back by n calendar months and clamps the day to the
// last day of the resulting month, as PostgreSQL does for timestamptz minus a
// month interval. time.AddDate would normalize March 31 minus one month to
// March 3, a cutoff newer than the database allows.
func subtractMonths(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	months := y*12 + int(m) - 1 - n
	y, m = months/12, time.Month(months%12+1)
	if last := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day(); d > last {
		d = last
	}
	return time.Date(y, m, d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}

// describe turns a purge error into an operator message. It never includes the
// connection string.
func describe(t target, err error) string {
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "22023" && strings.Contains(pgErr.Message, "cutoff violates retention policy"):
		return fmt.Sprintf("cutoff violates retention policy: the database keeps %s longer than %s allows; raise %s in the usage configuration to at least retention_config.%s, or lower that column", t.Name, t.Setting, t.Setting, t.Column)
	case errors.As(err, &pgErr) && pgErr.Code == "42501":
		return "permission denied for purge_retained; run as the fvpn_retention role"
	case errors.As(err, &pgErr):
		return fmt.Sprintf("purge_retained failed with SQLSTATE %s: %s", pgErr.Code, pgErr.Message)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "purge_retained did not finish before the deadline"
	default:
		return "purge_retained failed"
	}
}

// poolPurger runs purge_retained on a pool.
type poolPurger struct{ pool *pgxpool.Pool }

func (p poolPurger) Purge(ctx context.Context, target string, cutoff time.Time, reason string) (int64, error) {
	var n int64
	err := db.InTx(ctx, p.pool, db.TxOptions{}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT purge_retained($1::text, $2::timestamptz, $3::text)`, target, cutoff.UTC(), reason).Scan(&n)
	})
	return n, err
}

func openPool(ctx context.Context, c config.Config) (purger, func(), error) {
	dsn, err := config.ReadSecret(c.DatabaseURLFile)
	if err != nil {
		return nil, nil, err
	}
	// A first purge on a long-running database can delete many rows in one
	// statement, so allow it more than the 30-second service default.
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{MaxConns: 1, StatementTimeout: 30 * time.Minute, LockTimeout: 30 * time.Second})
	if err != nil {
		return nil, nil, err
	}
	return poolPurger{pool}, pool.Close, nil
}
