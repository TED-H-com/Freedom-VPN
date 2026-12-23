package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
)

type call struct {
	target string
	cutoff time.Time
	reason string
}

type fakePurger struct {
	calls  []call
	errs   map[string]error
	counts map[string]int64
}

func (f *fakePurger) Purge(_ context.Context, target string, cutoff time.Time, reason string) (int64, error) {
	f.calls = append(f.calls, call{target, cutoff, reason})
	if err := f.errs[target]; err != nil {
		return 0, err
	}
	return f.counts[target], nil
}

// writeConfigs writes a control.json that names a usage.json with the given
// retention settings and returns the control.json path.
func writeConfigs(t *testing.T, rawDays, rollupMonths, auditDays int) string {
	t.Helper()
	dir := t.TempDir()
	usage := filepath.Join(dir, "usage.json")
	u := fmt.Sprintf(`{"signing_config_file":"TEST ONLY unused","raw_usage_retention_days":%d,"rollup_retention_months":%d,"audit_retention_days":%d,"projection_batch_size":512}`, rawDays, rollupMonths, auditDays)
	if err := os.WriteFile(usage, []byte(u), 0o600); err != nil {
		t.Fatal(err)
	}
	control := filepath.Join(dir, "control.json")
	c := fmt.Sprintf(`{"database_url_file":%q,"usage_config_file":%q}`, filepath.Join(dir, "database-control.url"), usage)
	if err := os.WriteFile(control, []byte(c), 0o600); err != nil {
		t.Fatal(err)
	}
	return control
}

func decode(t *testing.T, out *bytes.Buffer) []result {
	t.Helper()
	var rs []result
	d := json.NewDecoder(out)
	for d.More() {
		var r result
		if err := d.Decode(&r); err != nil {
			t.Fatalf("decode %q: %v", out.String(), err)
		}
		rs = append(rs, r)
	}
	return rs
}

var runAt = time.Date(2026, 12, 12, 4, 30, 0, 0, time.UTC)

func TestPurgeRunsEachTargetAtItsCutoff(t *testing.T) {
	control := writeConfigs(t, 90, 24, 365)
	f := &fakePurger{counts: map[string]int64{"usage_event_payloads": 7, "usage_rollups": 0, "audit_events": 3, "closed_members": 2}}
	closed := 0
	open := func(_ context.Context, c config.Config) (purger, func(), error) {
		if c.UsageConfigFile == "" {
			t.Fatal("opener got no usage config")
		}
		return f, func() { closed++ }, nil
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"-config", control}, &out, runAt, open); err != nil {
		t.Fatal(err)
	}
	want := []call{
		{"usage_event_payloads", time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC), reason},
		{"usage_rollups", time.Date(2024, 12, 12, 0, 0, 0, 0, time.UTC), reason},
		{"audit_events", time.Date(2025, 12, 12, 0, 0, 0, 0, time.UTC), reason},
		{"closed_members", time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), reason},
	}
	if len(f.calls) != len(want) || closed != 1 {
		t.Fatalf("calls %+v, closes %d", f.calls, closed)
	}
	for i := range want {
		if f.calls[i] != want[i] {
			t.Fatalf("call %d = %+v, want %+v", i, f.calls[i], want[i])
		}
	}
	raw := strings.Split(strings.TrimSpace(out.String()), "\n")
	rs := decode(t, &out)
	if len(rs) != 4 || len(raw) != 4 || rs[0].DeletedRows == nil || *rs[0].DeletedRows != 7 || rs[0].Setting != "raw_usage_retention_days" || rs[0].Value != 90 || rs[0].Cutoff != "2026-09-13T00:00:00Z" {
		t.Fatalf("output %s", out.String())
	}
	if rs[1].DeletedRows == nil || *rs[1].DeletedRows != 0 || rs[2].Error != "" || rs[2].DryRun {
		t.Fatalf("output %s", out.String())
	}
	// The closed_members line counts cleared members, never deleted rows, and
	// the omitted setting reads as its 30-day default.
	if rs[3].Target != "closed_members" || rs[3].Setting != "closed_member_retention_days" || rs[3].Value != 30 ||
		rs[3].DeletedRows != nil || rs[3].ClearedMembers == nil || *rs[3].ClearedMembers != 2 {
		t.Fatalf("closed_members line %+v", rs[3])
	}
	if strings.Contains(raw[3], "deleted_rows") || !strings.Contains(raw[3], `"cleared_members":2`) {
		t.Fatalf("closed_members line %s", raw[3])
	}
}

func TestClosedMemberWindowFromUsageConfig(t *testing.T) {
	control := writeConfigs(t, 90, 24, 365)
	usage := filepath.Join(filepath.Dir(control), "usage.json")
	if err := os.WriteFile(usage, []byte(`{"signing_config_file":"TEST ONLY unused","raw_usage_retention_days":90,"rollup_retention_months":24,"audit_retention_days":365,"projection_batch_size":512,"closed_member_retention_days":400}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"-config", control, "-dry-run"}, &out, runAt, nil); err != nil {
		t.Fatal(err)
	}
	rs := decode(t, &out)
	if len(rs) != 4 || rs[3].Target != "closed_members" || rs[3].Value != 400 || rs[3].Cutoff != "2025-11-07T00:00:00Z" {
		t.Fatalf("output %s", out.String())
	}
}

func TestDryRunPrintsCutoffsWithoutConnecting(t *testing.T) {
	control := writeConfigs(t, 30, 12, 180)
	open := func(context.Context, config.Config) (purger, func(), error) {
		t.Fatal("dry run opened the database")
		return nil, nil, nil
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"-config", control, "-dry-run"}, &out, runAt, open); err != nil {
		t.Fatal(err)
	}
	rs := decode(t, &out)
	got := make([]string, 0, len(rs))
	for _, r := range rs {
		if !r.DryRun || r.Notice != "Dry run. Nothing was changed." || r.DeletedRows != nil || r.ClearedMembers != nil {
			t.Fatalf("dry-run line %+v", r)
		}
		got = append(got, r.Target+"="+r.Cutoff)
	}
	want := "usage_event_payloads=2026-11-12T00:00:00Z usage_rollups=2025-12-12T00:00:00Z audit_events=2026-06-15T00:00:00Z closed_members=2026-11-12T00:00:00Z"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v, want %s", got, want)
	}
}

func TestFailedTargetDoesNotStopTheOthers(t *testing.T) {
	control := writeConfigs(t, 30, 24, 365)
	f := &fakePurger{errs: map[string]error{
		"usage_event_payloads": &pgconn.PgError{Code: "22023", Message: "cutoff violates retention policy"},
	}, counts: map[string]int64{"audit_events": 2}}
	open := func(context.Context, config.Config) (purger, func(), error) { return f, func() {}, nil }
	var out bytes.Buffer
	err := run(t.Context(), []string{"-config", control}, &out, runAt, open)
	if !errors.Is(err, errFailed) || err.Error() != "1 of 4 targets failed; the others ran, and each failed line's error says why and what to do" {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 4 {
		t.Fatalf("calls %+v", f.calls)
	}
	rs := decode(t, &out)
	if rs[0].DeletedRows != nil || rs[0].Error != "cutoff violates retention policy: the database keeps usage_event_payloads longer than raw_usage_retention_days allows, so nothing was purged for it; raise raw_usage_retention_days in the usage configuration to at least retention_config.raw_usage_days, or lower that column" {
		t.Fatalf("payload line %+v", rs[0])
	}
	if rs[2].Error != "" || rs[2].DeletedRows == nil || *rs[2].DeletedRows != 2 {
		t.Fatalf("audit line %+v", rs[2])
	}
}

// The command runs every target that the worker reports on, in the shared order.
func TestTargetsAreTheSharedPurgeTargets(t *testing.T) {
	var names []string
	for _, tg := range targets {
		names = append(names, tg.Name)
	}
	if want := db.RetentionPurgeTargets(); !slices.Equal(names, want) {
		t.Fatalf("targets %v, want %v", names, want)
	}
}

func TestEveryTargetFailingSaysSo(t *testing.T) {
	control := writeConfigs(t, 90, 24, 365)
	refusal := &pgconn.PgError{Code: "42501", Message: "permission denied for function purge_retained"}
	f := &fakePurger{errs: map[string]error{"usage_event_payloads": refusal, "usage_rollups": refusal, "audit_events": refusal, "closed_members": refusal}}
	open := func(context.Context, config.Config) (purger, func(), error) { return f, func() {}, nil }
	err := run(t.Context(), []string{"-config", control}, &bytes.Buffer{}, runAt, open)
	if !errors.Is(err, errFailed) || err.Error() != "all 4 targets failed; each line's error says why and what to do" {
		t.Fatalf("err = %v", err)
	}
}

// stoppingPurger is interrupted during its first call, as SIGTERM would.
type stoppingPurger struct {
	stop  context.CancelFunc
	calls int
}

func (p *stoppingPurger) Purge(ctx context.Context, _ string, _ time.Time, _ string) (int64, error) {
	p.calls++
	p.stop()
	return 0, ctx.Err()
}

func TestTargetsAfterAnInterruptionAreNotStarted(t *testing.T) {
	control := writeConfigs(t, 90, 24, 365)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &stoppingPurger{stop: cancel}
	open := func(context.Context, config.Config) (purger, func(), error) { return p, func() {}, nil }
	var out bytes.Buffer
	err := run(ctx, []string{"-config", control}, &out, runAt, open)
	if !errors.Is(err, errFailed) || p.calls != 1 {
		t.Fatalf("err = %v after %d calls", err, p.calls)
	}
	rs := decode(t, &out)
	if len(rs) != 4 || rs[0].Error != "the run was interrupted (SIGINT or SIGTERM, as systemctl stop sends) before this target finished, so nothing was purged for it; the next run tries again" {
		t.Fatalf("output %s", out.String())
	}
	for _, r := range rs[1:] {
		if r.Error != "the run was interrupted (SIGINT or SIGTERM, as systemctl stop sends) before this target started, so nothing was purged for it; the next run tries again" || r.DeletedRows != nil || r.ClearedMembers != nil {
			t.Fatalf("line %+v", r)
		}
	}
}

func TestDescribeSaysWhatHappenedAndWhatToDo(t *testing.T) {
	live := t.Context()
	expired, cancelExpired := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancelExpired()
	interrupted, cancelInterrupted := context.WithCancel(t.Context())
	cancelInterrupted()
	payloads, closed := targets[0], targets[3]
	for _, c := range []struct {
		name string
		ctx  context.Context
		tg   target
		err  error
		want string
	}{
		{"privilege", live, payloads, &pgconn.PgError{Code: "42501", Message: "permission denied for function purge_retained"},
			"the database stopped purge_retained: permission denied for function purge_retained (SQLSTATE 42501), so nothing was purged for this target; the role in the database URL file (FVPN_DATABASE_URL_FILE, or database_url_file in control.json) lacks that privilege; run as the fvpn_retention role, which fvpn-migrate grants lets execute purge_retained"},
		{"target the schema lacks", live, closed, &pgconn.PgError{Code: "22023", Message: "retention target is not approved"},
			"this database's purge_retained does not accept the closed_members target, so nothing was purged for it; its schema is older than this command, so run fvpn-migrate up from this release"},
		{"cutoff", live, closed, &pgconn.PgError{Code: "22023", Message: "cutoff violates retention policy"},
			"cutoff violates retention policy: the database keeps closed_members longer than closed_member_retention_days allows, so nothing was purged for it; raise closed_member_retention_days in the usage configuration to at least retention_config.closed_member_days, or lower that column"},
		{"other invalid argument", live, payloads, &pgconn.PgError{Code: "22023", Message: "finite cutoff and reason required"},
			"the database stopped purge_retained: finite cutoff and reason required (SQLSTATE 22023), so nothing was purged for this target"},
		{"no function", live, payloads, &pgconn.PgError{Code: "42883", Message: "function purge_retained(text, timestamp with time zone, text) does not exist"},
			"the database stopped purge_retained: function purge_retained(text, timestamp with time zone, text) does not exist (SQLSTATE 42883), so nothing was purged for this target; this database has no purge_retained function; check that the database URL names the Freedom VPN database, then run fvpn-migrate up from this release"},
		{"statement limit", live, payloads, &pgconn.PgError{Code: "57014", Message: "canceling statement due to statement timeout"},
			"the database stopped purge_retained: canceling statement due to statement timeout (SQLSTATE 57014), so nothing was purged for this target; fvpn-retention-purge stops a statement that runs longer than 30 minutes; the next run tries again"},
		{"lock wait", live, payloads, &pgconn.PgError{Code: "55P03", Message: "canceling statement due to lock timeout"},
			"the database stopped purge_retained: canceling statement due to lock timeout (SQLSTATE 55P03), so nothing was purged for this target; it waited 30 seconds for a lock that another session holds; the next run tries again"},
		{"deadlock", live, payloads, &pgconn.PgError{Code: "40P01", Message: "deadlock detected"},
			"the database stopped purge_retained: deadlock detected (SQLSTATE 40P01), so nothing was purged for this target; it kept colliding with other sessions' changes and gave up after 4 tries; the next run tries again"},
		{"serialization", live, payloads, &pgconn.PgError{Code: "40001", Message: "could not serialize access"},
			"the database stopped purge_retained: could not serialize access (SQLSTATE 40001), so nothing was purged for this target; it kept colliding with other sessions' changes and gave up after 4 tries; the next run tries again"},
		{"server shutdown", live, payloads, &pgconn.PgError{Code: "57P01", Message: "terminating connection due to administrator command"},
			"the database stopped purge_retained: terminating connection due to administrator command (SQLSTATE 57P01), so nothing was purged for this target; the database server ended the session; run again once it is back"},
		{"run limit", expired, payloads, fmt.Errorf("timeout: %w", context.DeadlineExceeded),
			"the run reached its limit of one hour before this target finished, so nothing was purged for it; the next run tries again"},
		{"interrupted while the server cancels", interrupted, payloads, &pgconn.PgError{Code: "57014", Message: "canceling statement due to user request"},
			"the run was interrupted (SIGINT or SIGTERM, as systemctl stop sends) before this target finished, so nothing was purged for it; the next run tries again"},
		{"a refusal just before the limit", expired, payloads, &pgconn.PgError{Code: "22023", Message: "cutoff violates retention policy"},
			"cutoff violates retention policy: the database keeps usage_event_payloads longer than raw_usage_retention_days allows, so nothing was purged for it; raise raw_usage_retention_days in the usage configuration to at least retention_config.raw_usage_days, or lower that column"},
		{"call timeout", live, payloads, fmt.Errorf("wrapped: %w", context.DeadlineExceeded),
			"a database call timed out before this target's purge committed, so nothing was purged for it; check that the database answers, then run again"},
		{"network", live, payloads, &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")},
			"the connection to the database failed before this target's purge committed, so nothing was purged for it; check that the database is reachable, then run again"},
		{"cut off", live, payloads, fmt.Errorf("receive message failed: %w", io.ErrUnexpectedEOF),
			"the connection to the database failed before this target's purge committed, so nothing was purged for it; check that the database is reachable, then run again"},
		{"closed", live, payloads, pgconn.ErrConnClosed,
			"the connection to the database failed before this target's purge committed, so nothing was purged for it; check that the database is reachable, then run again"},
		{"commit not confirmed", expired, closed, &commitUnconfirmed{fmt.Errorf("receive message failed: %w", io.ErrUnexpectedEOF)},
			"the database did not confirm this target's commit, so its purge may or may not have been kept; a retention.purge audit row whose after_diff names table closed_members and this cutoff shows that it was, and running the purge again is safe"},
		{"unknown", live, payloads, errors.New("dial postgres://fvpn_retention:" + "TEST-secret" + "@db.example.com/fvpn"),
			"purge_retained failed, so nothing was purged for this target; the error is not shown because it can hold connection details"},
	} {
		if got := describe(c.ctx, c.tg, c.err); got != c.want {
			t.Errorf("%s: describe(%v)\n got %q\nwant %q", c.name, c.err, got, c.want)
		}
	}
}

// safeError is an error raised before anything reached the server.
type safeError struct{}

func (safeError) Error() string     { return "TEST ONLY nothing sent" }
func (safeError) SafeToRetry() bool { return true }

func TestOnlyACommitThatMayHaveReachedTheServerIsUnconfirmed(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&pgconn.PgError{Code: "23514", Message: "TEST ONLY deferred check"}, false},
		{fmt.Errorf("commit: %w", &pgconn.PgError{Code: "40001"}), false},
		{pgx.ErrTxCommitRollback, false},
		{safeError{}, false},
		{fmt.Errorf("commit: %w", safeError{}), false},
		{fmt.Errorf("receive message failed: %w", io.ErrUnexpectedEOF), true},
		{&net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")}, true},
		{context.DeadlineExceeded, true},
	} {
		if got := commitMayHaveApplied(c.err); got != c.want {
			t.Errorf("commitMayHaveApplied(%v) = %v, want %v", c.err, got, c.want)
		}
	}
	u := &commitUnconfirmed{io.ErrUnexpectedEOF}
	if !errors.Is(u, io.ErrUnexpectedEOF) || u.Error() != "commit not confirmed: unexpected EOF" {
		t.Fatalf("commitUnconfirmed %v", u)
	}
}

func TestLimitsReadAsWords(t *testing.T) {
	for d, want := range map[time.Duration]string{time.Hour: "one hour", 2 * time.Hour: "2 hours", 30 * time.Minute: "30 minutes", 30 * time.Second: "30 seconds", 90 * time.Second: "90 seconds"} {
		if got := words(d); got != want {
			t.Errorf("words(%v) = %q, want %q", d, got, want)
		}
	}
	if runLimit != time.Hour || statementLimit != 30*time.Minute || lockLimit != 30*time.Second {
		t.Fatalf("limits %v %v %v", runLimit, statementLimit, lockLimit)
	}
	ctx, cancel := runContext(t.Context())
	defer cancel()
	if at, ok := ctx.Deadline(); !ok || time.Until(at) > time.Hour || time.Until(at) < 59*time.Minute {
		t.Fatalf("run deadline %v, %v", at, ok)
	}
}

func TestSubtractMonthsClampsLikePostgreSQL(t *testing.T) {
	for _, c := range []struct {
		at   string
		n    int
		want string
	}{
		{"2026-03-31T04:30:00Z", 1, "2026-02-28T04:30:00Z"},
		{"2028-03-31T04:30:00Z", 1, "2028-02-29T04:30:00Z"},
		{"2026-01-15T00:00:00Z", 13, "2024-12-15T00:00:00Z"},
		{"2026-12-31T23:59:59Z", 120, "2016-12-31T23:59:59Z"},
		{"2026-05-31T12:00:00Z", 15, "2025-02-28T12:00:00Z"},
	} {
		at, _ := time.Parse(time.RFC3339, c.at)
		if got := subtractMonths(at, c.n).Format(time.RFC3339); got != c.want {
			t.Fatalf("subtractMonths(%s, %d) = %s, want %s", c.at, c.n, got, c.want)
		}
	}
}

func TestEnvironmentSelectsTheRetentionDSN(t *testing.T) {
	control := writeConfigs(t, 90, 24, 365)
	dsn := filepath.Join(t.TempDir(), "database-retention.url")
	t.Setenv("FVPN_DATABASE_URL_FILE", dsn)
	var got string
	open := func(_ context.Context, c config.Config) (purger, func(), error) {
		got = c.DatabaseURLFile
		return &fakePurger{}, func() {}, nil
	}
	if err := run(t.Context(), []string{"-config", control}, &bytes.Buffer{}, runAt, open); err != nil {
		t.Fatal(err)
	}
	if got != dsn {
		t.Fatalf("DSN file %q, want %q", got, dsn)
	}
}

func TestRefusesBadInvocations(t *testing.T) {
	control := writeConfigs(t, 90, 24, 365)
	noOpen := func(context.Context, config.Config) (purger, func(), error) {
		t.Fatal("opened the database")
		return nil, nil, nil
	}
	for _, args := range [][]string{nil, {"-config", control, "extra"}, {"-unknown"}} {
		var u usageError
		if err := run(t.Context(), args, &bytes.Buffer{}, runAt, noOpen); !errors.As(err, &u) {
			t.Fatalf("run(%v) = %v, want usage error", args, err)
		}
	}
	bad := writeConfigs(t, 29, 24, 365)
	if err := run(t.Context(), []string{"-config", bad}, &bytes.Buffer{}, runAt, noOpen); err == nil || !strings.Contains(err.Error(), "raw_usage_retention_days") {
		t.Fatalf("invalid usage config: %v", err)
	}
}

// TestHelpAsksForTheUsage proves -h asks for the usage without reading the
// configuration or opening the database; main prints the usage on stderr and
// exits 0.
func TestHelpAsksForTheUsage(t *testing.T) {
	noOpen := func(context.Context, config.Config) (purger, func(), error) {
		t.Fatal("opened the database")
		return nil, nil, nil
	}
	missing := filepath.Join(t.TempDir(), "missing.json")
	for _, args := range [][]string{{"-h"}, {"-help"}, {"-config", missing, "-dry-run", "-h"}} {
		var out bytes.Buffer
		if err := run(t.Context(), args, &out, runAt, noOpen); !errors.Is(err, flag.ErrHelp) || out.Len() != 0 {
			t.Fatalf("run(%v) = %v, output %q; want flag.ErrHelp and no output", args, err, out.String())
		}
	}
}

// TestAFailedConnectionSaysWhy proves the purge opens
// the database through OpenWithReason, so a failed connection names its
// reason and never the connection string.
func TestAFailedConnectionSaysWhy(t *testing.T) {
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT"} {
		t.Setenv(name, "")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	urlFile := filepath.Join(t.TempDir(), "database-retention.url")
	if err := os.WriteFile(urlFile, []byte("postgres://fvpn_retention:TEST-ONLY-password@"+addr+"/fvpn?sslmode=disable\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = openPool(t.Context(), config.Config{DatabaseURLFile: urlFile})
	want := "database connection failed: nothing accepts connections at the database address"
	if err == nil || err.Error() != want {
		t.Fatalf("openPool error = %v, want %q", err, want)
	}
	if strings.Contains(err.Error(), "TEST-ONLY-password") || strings.Contains(err.Error(), addr) {
		t.Fatalf("openPool error %q repeats the connection string", err)
	}
}
