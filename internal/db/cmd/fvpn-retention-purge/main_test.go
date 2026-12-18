package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
		if !r.DryRun || r.DeletedRows != nil || r.ClearedMembers != nil {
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
	if !errors.Is(err, errFailed) {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 4 {
		t.Fatalf("calls %+v", f.calls)
	}
	rs := decode(t, &out)
	if rs[0].DeletedRows != nil || !strings.Contains(rs[0].Error, "raise raw_usage_retention_days") || !strings.Contains(rs[0].Error, "retention_config.raw_usage_days") {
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

func TestDescribeKeepsTheConnectionStringOut(t *testing.T) {
	tg := targets[2]
	for _, c := range []struct {
		err  error
		want string
	}{
		{&pgconn.PgError{Code: "42501", Message: "permission denied for function purge_retained"}, "run as the fvpn_retention role"},
		{&pgconn.PgError{Code: "22023", Message: "retention target is not approved"}, "SQLSTATE 22023: retention target is not approved"},
		{fmt.Errorf("wrapped: %w", context.DeadlineExceeded), "did not finish before the deadline"},
		{errors.New("dial postgres://fvpn_retention:" + "TEST-secret" + "@db.example.com/fvpn"), "purge_retained failed"},
	} {
		got := describe(tg, c.err)
		if !strings.Contains(got, c.want) || strings.Contains(got, "TEST-secret") {
			t.Fatalf("describe(%v) = %q, want %q", c.err, got, c.want)
		}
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
