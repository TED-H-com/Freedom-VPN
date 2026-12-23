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
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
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

// A run, each statement and each wait for a lock have these limits. A first
// purge on a long-running database can delete many rows in one statement, so
// a statement gets more than the 30-second service default.
const (
	runLimit       = time.Hour
	statementLimit = 30 * time.Minute
	lockLimit      = 30 * time.Second
)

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
// run returns it as a failedTargets, which names how many.
var errFailed = errors.New("one or more targets failed")

// failedTargets is errFailed with the count, so the last line says how many
// targets failed and where to read why.
type failedTargets struct{ failed, total int }

func (e failedTargets) Error() string {
	if e.failed == e.total {
		return fmt.Sprintf("all %d targets failed; each line's error says why and what to do", e.total)
	}
	return fmt.Sprintf("%d of %d targets failed; the others ran, and each failed line's error says why and what to do", e.failed, e.total)
}

func (e failedTargets) Is(target error) bool { return target == errFailed }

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
	Notice         string `json:"notice,omitempty"`
	Error          string `json:"error,omitempty"`
}

func main() {
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, cancel := runContext(signalCtx)
	err := run(ctx, os.Args[1:], os.Stdout, time.Now(), openPool)
	cancel()
	stop()
	if code := finish(os.Stderr, err); code != 0 {
		os.Exit(code)
	}
}

// finish prints what stopped the run, with a configuration or secret file it
// could not use said in words, and returns the exit status: 0 for none or
// -h, 2 for a usage mistake, 1 otherwise.
func finish(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stderr, usageText)
		return 0
	}
	fmt.Fprintf(stderr, "fvpn-retention-purge: %s\n", config.Words(err))
	var u usageError
	if errors.As(err, &u) {
		fmt.Fprintln(stderr, usageText)
		return 2
	}
	return 1
}

// runContext bounds a run by runLimit, the limit its messages name.
func runContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, runLimit)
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
			r.Notice = "Dry run. Nothing was changed."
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
	failed := 0
	for i, r := range plan {
		// Once the run is out of time or interrupted, the remaining targets
		// are reported without calling the database.
		if ctx.Err() != nil {
			failed++
			r.Error = stopped(ctx) + " before this target started, so nothing was purged for it; the next run tries again"
			if err := enc.Encode(r); err != nil {
				return err
			}
			continue
		}
		cutoff, _ := time.Parse(time.RFC3339, r.Cutoff)
		n, err := p.Purge(ctx, r.Target, cutoff, reason)
		if err != nil {
			failed++
			r.Error = describe(ctx, targets[i], err)
		} else if r.Target == closedMembers {
			r.ClearedMembers = &n
		} else {
			r.DeletedRows = &n
		}
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	if failed > 0 {
		return failedTargets{failed, len(plan)}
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

// describe says in words why a target failed, whether anything was purged
// for it and what to do. A refusal from the database server keeps its message
// and SQLSTATE, never its detail, which can quote row values. A failed
// connection is named without the driver's text, which can carry the DSN's
// user and host.
func describe(ctx context.Context, t target, err error) string {
	var unconfirmed *commitUnconfirmed
	if errors.As(err, &unconfirmed) {
		return fmt.Sprintf("the database did not confirm this target's commit, so its purge may or may not have been kept; a retention.purge audit row whose after_diff names table %s and this cutoff shows that it was, and running the purge again is safe", t.Name)
	}
	var server *pgconn.PgError
	if errors.As(err, &server) && server.Code != "57014" {
		return refused(t, server)
	}
	if ctx.Err() != nil {
		return stopped(ctx) + " before this target finished, so nothing was purged for it; the next run tries again"
	}
	if server != nil {
		return refused(t, server)
	}
	var connect *pgconn.ConnectError
	var network net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "a database call timed out before this target's purge committed, so nothing was purged for it; check that the database answers, then run again"
	case errors.As(err, &connect) || errors.As(err, &network) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) || errors.Is(err, pgconn.ErrConnClosed):
		return "the connection to the database failed before this target's purge committed, so nothing was purged for it; check that the database is reachable, then run again"
	}
	return "purge_retained failed, so nothing was purged for this target; the error is not shown because it can hold connection details"
}

// refused says what the database server answered and what to do about it.
func refused(t target, server *pgconn.PgError) string {
	switch {
	case server.Code == "22023" && strings.Contains(server.Message, "cutoff violates retention policy"):
		return fmt.Sprintf("cutoff violates retention policy: the database keeps %s longer than %s allows, so nothing was purged for it; raise %s in the usage configuration to at least retention_config.%s, or lower that column", t.Name, t.Setting, t.Setting, t.Column)
	case server.Code == "22023" && strings.Contains(server.Message, "retention target is not approved"):
		return fmt.Sprintf("this database's purge_retained does not accept the %s target, so nothing was purged for it; its schema is older than this command, so run fvpn-migrate up from this release", t.Name)
	}
	s := fmt.Sprintf("the database stopped purge_retained: %s (SQLSTATE %s), so nothing was purged for this target", server.Message, server.Code)
	if hint := serverHint(server.Code); hint != "" {
		s += "; " + hint
	}
	return s
}

// serverHint says what a SQLSTATE means for this command, or is empty.
func serverHint(code string) string {
	switch {
	case code == "42501": // insufficient_privilege
		return "the role in the database URL file (FVPN_DATABASE_URL_FILE, or database_url_file in control.json) lacks that privilege; run as the fvpn_retention role, which fvpn-migrate grants lets execute purge_retained"
	case code == "42883": // undefined_function
		return "this database has no purge_retained function; check that the database URL names the Freedom VPN database, then run fvpn-migrate up from this release"
	case code == "57014": // query_canceled, here by statement_timeout
		return fmt.Sprintf("fvpn-retention-purge stops a statement that runs longer than %s; the next run tries again", words(statementLimit))
	case code == "55P03": // lock_not_available, here by lock_timeout
		return fmt.Sprintf("it waited %s for a lock that another session holds; the next run tries again", words(lockLimit))
	case code == "40001", code == "40P01": // serialization_failure, deadlock_detected
		return "it kept colliding with other sessions' changes and gave up after 4 tries; the next run tries again"
	case strings.HasPrefix(code, "57P"): // operator_intervention: shutdown or restart
		return "the database server ended the session; run again once it is back"
	}
	return ""
}

// stopped says why the run's context ended: the run limit or a signal.
func stopped(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "the run reached its limit of " + words(runLimit)
	}
	return "the run was interrupted (SIGINT or SIGTERM, as systemctl stop sends)"
}

// words writes a whole number of hours, minutes or seconds the way the
// messages read.
func words(d time.Duration) string {
	switch {
	case d == time.Hour:
		return "one hour"
	case d%time.Hour == 0:
		return fmt.Sprintf("%d hours", d/time.Hour)
	case d%time.Minute == 0:
		return fmt.Sprintf("%d minutes", d/time.Minute)
	default:
		return fmt.Sprintf("%d seconds", d/time.Second)
	}
}

// commitUnconfirmed marks a purge whose purge_retained call returned but whose
// commit failed in a way that may have reached the database, so the purge may
// or may not have been kept.
type commitUnconfirmed struct{ err error }

func (e *commitUnconfirmed) Error() string { return "commit not confirmed: " + e.err.Error() }
func (e *commitUnconfirmed) Unwrap() error { return e.err }

// commitMayHaveApplied reports whether a failed commit may still have taken
// effect. A refusal from the server, a commit that the server answered with a
// rollback and an error raised before anything was sent all mean it did not.
func commitMayHaveApplied(err error) bool {
	var server *pgconn.PgError
	return !errors.As(err, &server) && !errors.Is(err, pgx.ErrTxCommitRollback) && !pgconn.SafeToRetry(err)
}

// poolPurger runs purge_retained on a pool.
type poolPurger struct{ pool *pgxpool.Pool }

func (p poolPurger) Purge(ctx context.Context, target string, cutoff time.Time, reason string) (int64, error) {
	var n int64
	// returned reports that the last purge_retained call returned its count,
	// so an error after it came from the commit.
	returned := false
	err := db.InTx(ctx, p.pool, db.TxOptions{}, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT purge_retained($1::text, $2::timestamptz, $3::text)`, target, cutoff.UTC(), reason).Scan(&n)
		returned = err == nil
		return err
	})
	if err != nil && returned && commitMayHaveApplied(err) {
		return n, &commitUnconfirmed{err}
	}
	return n, err
}

func openPool(ctx context.Context, c config.Config) (purger, func(), error) {
	dsn, err := config.ReadSecretSetting("database_url_file", c.DatabaseURLFile)
	if err != nil {
		return nil, nil, err
	}
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{MaxConns: 1, StatementTimeout: statementLimit, LockTimeout: lockLimit})
	if err != nil {
		return nil, nil, err
	}
	return poolPurger{pool}, pool.Close, nil
}
