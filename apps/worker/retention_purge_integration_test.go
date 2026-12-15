//go:build integration

package worker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// purgeSeries returns the exported purge times by target.
func purgeSeries(t *testing.T, metrics *prometheus.Registry) map[string]float64 {
	t.Helper()
	return gaugeSeries(t, metrics, "fvpn_worker_retention_purge_last_timestamp_seconds", "target")
}

// purgeTarget runs the real purge_retained for one target with a cutoff that
// every retention period allows, so it writes the audit row that the read finds.
func purgeTarget(t *testing.T, pool *pgxpool.Pool, target string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `SELECT purge_retained($1,'2000-01-01T00:00:00Z','worker retention purge test')`, target); err != nil {
		t.Fatal(target, err)
	}
}

// insertPurgeAudit writes a stand-in audit row in the shape purge_retained uses.
func insertPurgeAudit(t *testing.T, pool *pgxpool.Pool, action, resource, table, result string, at time.Time) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `INSERT INTO audit_events(actor,actor_type,action,resource,after_diff,result,occurred_at) VALUES('00000000-0000-0000-0000-000000000000','system',$1,$2,jsonb_build_object('schema_version',1,'table',$3::text),$4,$5)`, action, resource, table, result, at); err != nil {
		t.Fatal(err)
	}
}

func near(got float64, want time.Time, slack time.Duration) bool {
	return got >= float64(want.Add(-slack).Unix()) && got <= float64(want.Add(slack).Unix())
}

// Each target purge_retained accepts gets a series: 0 until the audit history
// holds a successful purge of it, then the newest such purge, whatever other
// rows the history holds.
func TestRetentionPurge_ExportsTheNewestSuccessfulPurgeOfEachTarget(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	targets := db.RetentionPurgeTargets()

	d.observeBacklog(t.Context())
	got := purgeSeries(t, metrics)
	if len(got) != len(targets) {
		t.Fatal("one series for each target", got)
	}
	for _, target := range targets {
		if v, ok := got[target]; !ok || v != 0 {
			t.Fatal("a target never purged reads 0", target, got)
		}
	}

	const fleet = "fleet_config:00000000-0000-0000-0000-000000000001"
	old := time.Now().Add(-72 * time.Hour)
	insertPurgeAudit(t, pool, "retention.purge", fleet, "audit_events", "succeeded", old)
	// None of these is a successful purge of usage_rollups.
	insertPurgeAudit(t, pool, "retention.test", fleet, "usage_rollups", "succeeded", time.Now())
	insertPurgeAudit(t, pool, "retention.purge", "fleet_config:other", "usage_rollups", "succeeded", time.Now())
	insertPurgeAudit(t, pool, "retention.purge", fleet, "usage_rollups", "failed", time.Now())
	before := time.Now()
	purgeTarget(t, pool, "usage_event_payloads")
	purgeTarget(t, pool, "closed_members")
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	got = purgeSeries(t, metrics)
	if !near(got["usage_event_payloads"], before, 5*time.Second) || !near(got["closed_members"], before, 5*time.Second) {
		t.Fatal("purges just now", got)
	}
	if !near(got["audit_events"], old, 2*time.Second) {
		t.Fatal("an older purge", got, old.Unix())
	}
	if got["usage_rollups"] != 0 {
		t.Fatal("rows that are not a successful purge count", got)
	}

	// A newer purge replaces the older one, and every shared target is one
	// that purge_retained accepts.
	for _, target := range targets {
		purgeTarget(t, pool, target)
	}
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	got = purgeSeries(t, metrics)
	for _, target := range targets {
		if !near(got[target], time.Now(), 5*time.Second) {
			t.Fatal("after purging every target", target, got)
		}
	}
	var pgErr *pgconn.PgError
	if _, err := pool.Exec(t.Context(), `SELECT purge_retained('members','2000-01-01T00:00:00Z','worker retention purge test')`); !errors.As(err, &pgErr) || pgErr.Code != "22023" || pgErr.Message != "retention target is not approved" {
		t.Fatal("purge_retained accepts a target outside the shared list", err)
	}
	if logs.Len() != 0 {
		t.Fatal("a successful read logs nothing", logs.String())
	}
}

// The shared list is exactly the set of targets the deployed purge_retained
// names, so a new target cannot go unpurged by the command and unreported by
// the worker.
func TestRetentionPurge_SharedTargetsAreTheFunctionsTargets(t *testing.T) {
	pool := dbtest.New(t)
	var named []string
	if err := pool.QueryRow(t.Context(), `SELECT array_agg(DISTINCT m[1] ORDER BY m[1]) FROM regexp_matches(pg_get_functiondef('public.purge_retained(text,timestamptz,text)'::regprocedure), $$WHEN '([a-z_]+)' THEN$$, 'g') AS m`).Scan(&named); err != nil {
		t.Fatal(err)
	}
	want := db.RetentionPurgeTargets()
	slices.Sort(want)
	if !slices.Equal(named, want) {
		t.Fatalf("purge_retained names %v, the shared list is %v", named, want)
	}
}

// A failed purge read removes only the purge series, keeps the backlog and WAL
// archiver series, and logs once for each streak of failures; a cancelled read
// changes nothing.
func TestRetentionPurge_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	d.observeBacklog(t.Context())
	if len(purgeSeries(t, metrics)) == 0 {
		t.Fatal("first read not exported")
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	d.readRetentionPurges(cancelled, cancelled)
	if len(purgeSeries(t, metrics)) == 0 || logs.Len() != 0 {
		t.Fatal("a cancelled read changed the gauges", logs.String())
	}

	expired, cancelExpired := context.WithTimeout(t.Context(), -time.Second)
	defer cancelExpired()
	for streak := 1; streak <= 2; streak++ {
		for range 2 {
			d.readRetentionPurges(t.Context(), expired)
			if got := purgeSeries(t, metrics); len(got) != 0 {
				t.Fatal("a failed read left series", got)
			}
		}
		if _, _, ok := backlogSeries(t, metrics); !ok || len(walSeries(t, metrics)) == 0 {
			t.Fatal("a purge read failure removed the backlog or WAL series")
		}
		if n := strings.Count(logs.String(), "RETENTION_PURGE_READ_FAILED"); n != streak {
			t.Fatalf("streak %d logged %d failures: %s", streak, n, logs.String())
		}
		d.readRetentionPurges(t.Context(), t.Context())
		if len(purgeSeries(t, metrics)) != len(db.RetentionPurgeTargets()) {
			t.Fatal("not exported after recovery")
		}
		if n := strings.Count(logs.String(), "retention purge read recovered"); n != streak {
			t.Fatalf("streak %d logged %d recoveries: %s", streak, n, logs.String())
		}
	}

	// A pool that cannot connect fails every read, and the log names the
	// condition, not the database error.
	closed, err := pgxpool.NewWithConfig(t.Context(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	d.pool = closed
	for range 2 {
		d.backlogNext.Store(0)
		d.observeBacklog(t.Context())
		if got := purgeSeries(t, metrics); len(got) != 0 {
			t.Fatal("a failed read left series", got)
		}
	}
	if n := strings.Count(logs.String(), "RETENTION_PURGE_READ_FAILED"); n != 3 {
		t.Fatalf("a new failure streak logs once: %d: %s", n, logs.String())
	}
	if strings.Contains(logs.String(), `"error"`) {
		t.Fatal("failure log carries the error text", logs.String())
	}
	d.pool = pool
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	if len(purgeSeries(t, metrics)) != len(db.RetentionPurgeTargets()) || strings.Count(logs.String(), "retention purge read recovered") != 3 {
		t.Fatal("recovery", logs.String())
	}
}
