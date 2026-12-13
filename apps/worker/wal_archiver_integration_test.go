//go:build integration

package worker

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// walSeries returns the four WAL archiver gauges that are exported, by name.
func walSeries(t *testing.T, metrics *prometheus.Registry) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, name := range []string{"fvpn_worker_wal_archiving", "fvpn_worker_wal_last_archived_age_seconds", "fvpn_worker_wal_archive_failing", "fvpn_worker_wal_archive_failures"} {
		s := gaugeSeries(t, metrics, name)
		if len(s) > 1 {
			t.Fatalf("%s: %v", name, s)
		}
		if v, ok := s[""]; ok {
			out[strings.TrimPrefix(name, "fvpn_worker_wal_")] = v
		}
	}
	return out
}

// The read on the test server exports what the server itself reports.
func TestWALArchiver_ExportsTheServersArchiver(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	var mode string
	var archived bool
	if err := pool.QueryRow(t.Context(), `SELECT current_setting('archive_mode'),last_archived_time IS NOT NULL FROM pg_stat_archiver`).Scan(&mode, &archived); err != nil {
		t.Fatal(err)
	}
	if worked, err := d.Once(t.Context()); worked || err != nil {
		t.Fatal(worked, err)
	}
	got := walSeries(t, metrics)
	switch mode {
	case "off":
		if len(got) != 1 || got["archiving"] != 0 {
			t.Fatal("archiving off exports only archiving 0", got)
		}
	default:
		_, failing := got["archive_failing"]
		_, failures := got["archive_failures"]
		if !failing || !failures || got["archiving"] != 1 || got["archive_failing"] > 1 || got["archive_failures"] < 0 {
			t.Fatal("archiving on", mode, got)
		}
		if _, ok := got["last_archived_age_seconds"]; ok != archived {
			t.Fatal("age exported", ok, "with an archived segment", archived)
		}
	}
	if logs.Len() != 0 {
		t.Fatal("a successful read logs nothing", logs.String())
	}
}

// The statement's expressions, run against stand-in archiver rows, report the
// mode, the age, which of the last failure and the last success is newer, and
// the failure count.
func TestWALArchiver_StatementReadsEveryArchiverState(t *testing.T) {
	pool := dbtest.New(t)
	sql := strings.Replace(walArchiverSQL, "current_setting('archive_mode')", "$1::text", 1)
	sql = strings.Replace(sql, "FROM pg_stat_archiver", "FROM (VALUES ($2::timestamptz,$3::timestamptz,$4::bigint)) AS pg_stat_archiver(last_archived_time,last_failed_time,failed_count)", 1)
	if strings.Contains(sql, "current_setting") || !strings.Contains(sql, "VALUES") {
		t.Fatal("the statement changed shape:", walArchiverSQL)
	}
	now := time.Now()
	at := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	for _, c := range []struct {
		name               string
		mode               string
		archived, failed   *time.Time
		failures           int64
		archiving, failing bool
		age                float64 // -1: NULL
	}{
		{"archived, never failed", "on", at(30 * time.Second), nil, 0, true, false, 30},
		{"always counts as on", "always", at(30 * time.Second), nil, 0, true, false, 30},
		{"off", "off", nil, nil, 0, false, false, -1},
		{"failing since the last success", "on", at(10 * time.Minute), at(time.Minute), 7, true, true, 600},
		{"recovered after a failure", "on", at(time.Minute), at(10 * time.Minute), 7, true, false, 60},
		{"failing, never archived", "on", nil, at(time.Minute), 3, true, true, -1},
		{"nothing archived since a reset", "on", nil, nil, 0, true, false, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			var archiving, failing bool
			var age *float64
			var failures int64
			if err := pool.QueryRow(t.Context(), sql, c.mode, c.archived, c.failed, c.failures).Scan(&archiving, &age, &failing, &failures); err != nil {
				t.Fatal(err)
			}
			if archiving != c.archiving || failing != c.failing || failures != c.failures {
				t.Fatal(archiving, failing, failures)
			}
			if c.age < 0 {
				if age != nil {
					t.Fatal("age for a missing archive time", *age)
				}
			} else if age == nil || *age < c.age-1 || *age > c.age+30 {
				t.Fatal("age", age, "want about", c.age)
			}
		})
	}
}

// Each read replaces the previous one: off leaves only archiving at 0, and an
// archiver with no archived segment has no age.
func TestWALArchiver_SetExportsOnlyWhatTheArchiverKnows(t *testing.T) {
	d, metrics, _ := backlogDispatcher(t, dbtest.New(t))
	age := 42.0
	d.setWALArchiver(true, &age, true, 5)
	if got := walSeries(t, metrics); len(got) != 4 || got["archiving"] != 1 || got["last_archived_age_seconds"] < 42 || got["last_archived_age_seconds"] > 43 || got["archive_failing"] != 1 || got["archive_failures"] != 5 {
		t.Fatal("on", got)
	}
	d.setWALArchiver(true, nil, false, 0)
	if got := walSeries(t, metrics); len(got) != 3 || got["archiving"] != 1 || got["archive_failing"] != 0 {
		t.Fatal("no archived segment", got)
	}
	if _, ok := walSeries(t, metrics)["last_archived_age_seconds"]; ok {
		t.Fatal("age kept after a read without one")
	}
	d.setWALArchiver(true, &age, false, 0)
	d.setWALArchiver(false, nil, false, 0)
	if got := walSeries(t, metrics); len(got) != 1 || got["archiving"] != 0 {
		t.Fatal("off", got)
	}
	// A clock step on the server cannot export a negative age.
	neg := -3.0
	d.setWALArchiver(true, &neg, false, 0)
	if got := walSeries(t, metrics); got["last_archived_age_seconds"] < 0 || got["last_archived_age_seconds"] > 1 {
		t.Fatal("negative age", got)
	}
}

// The age keeps growing by the worker's own clock after a read, so a worker
// whose reads stop cannot keep exporting a healthy age.
func TestWALArchiver_AgeGrowsUntilTheNextRead(t *testing.T) {
	d, metrics, _ := backlogDispatcher(t, dbtest.New(t))
	age := 42.0
	d.setWALArchiver(true, &age, false, 0)
	d.walArchivedAge.mu.Lock()
	d.walArchivedAge.at = d.walArchivedAge.at.Add(-time.Minute)
	d.walArchivedAge.mu.Unlock()
	if got := walSeries(t, metrics)["last_archived_age_seconds"]; got < 102 || got > 103 {
		t.Fatal("age a minute after the read", got)
	}
	d.setWALArchiver(true, &age, false, 0)
	if got := walSeries(t, metrics)["last_archived_age_seconds"]; got < 42 || got > 43 {
		t.Fatal("a new read replaces the aged value", got)
	}
}

// A failed archiver read removes only the archiver's series, keeps the backlog
// gauges, and logs once for each streak of failures.
func TestWALArchiver_FailureLeavesTheBacklogAndLogsEachStreak(t *testing.T) {
	d, metrics, logs := backlogDispatcher(t, dbtest.New(t))
	d.observeBacklog(t.Context())
	if len(walSeries(t, metrics)) == 0 || len(gaugeSeries(t, metrics, "fvpn_worker_outbox_due")) != 1 {
		t.Fatal("first read not exported")
	}
	expired, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()
	for streak := 1; streak <= 2; streak++ {
		for range 2 {
			d.readWALArchiver(t.Context(), expired)
			if got := walSeries(t, metrics); len(got) != 0 {
				t.Fatal("a failed read left series", got)
			}
		}
		if len(gaugeSeries(t, metrics, "fvpn_worker_outbox_due")) != 1 || len(gaugeSeries(t, metrics, "fvpn_worker_outbox_oldest_due_seconds")) != 1 {
			t.Fatal("an archiver failure removed the backlog gauges")
		}
		if n := strings.Count(logs.String(), "WAL_ARCHIVER_READ_FAILED"); n != streak {
			t.Fatalf("streak %d logged %d failures: %s", streak, n, logs.String())
		}
		d.readWALArchiver(t.Context(), t.Context())
		if _, ok := walSeries(t, metrics)["archiving"]; !ok {
			t.Fatal("not exported after recovery")
		}
		if n := strings.Count(logs.String(), "WAL archiver read recovered"); n != streak {
			t.Fatalf("streak %d logged %d recoveries: %s", streak, n, logs.String())
		}
	}
}

func TestWALArchiver_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	d.observeBacklog(t.Context())
	if _, ok := walSeries(t, metrics)["archiving"]; !ok {
		t.Fatal("first read not exported")
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	d.backlogNext.Store(0)
	d.observeBacklog(cancelled)
	if _, ok := walSeries(t, metrics)["archiving"]; !ok || logs.Len() != 0 {
		t.Fatal("a cancelled read changed the gauges", logs.String())
	}

	closed, err := pgxpool.NewWithConfig(t.Context(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	d.pool = closed
	for range 2 {
		d.backlogNext.Store(0)
		d.observeBacklog(t.Context())
		if got := walSeries(t, metrics); len(got) != 0 {
			t.Fatal("a failed read left series", got)
		}
	}
	if n := strings.Count(logs.String(), "WAL_ARCHIVER_READ_FAILED"); n != 1 {
		t.Fatalf("failure logged %d times: %s", n, logs.String())
	}
	if strings.Contains(logs.String(), `"error"`) {
		t.Fatal("failure log carries the error text", logs.String())
	}

	d.pool = pool
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	if _, ok := walSeries(t, metrics)["archiving"]; !ok || !strings.Contains(logs.String(), "WAL archiver read recovered") {
		t.Fatal("recovery", logs.String())
	}
}
