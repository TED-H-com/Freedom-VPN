//go:build integration

package worker

import (
	"context"
	"crypto/ed25519"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	usageledger "github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// usageLedgerSeries returns the ledger mode gauge by mode and the age; ok is
// false when the age is not exported.
func usageLedgerSeries(t *testing.T, metrics *prometheus.Registry) (modes map[string]float64, age float64, ok bool) {
	t.Helper()
	a := gaugeSeries(t, metrics, "fvpn_worker_usage_ledger_mode_seconds")
	if len(a) > 1 {
		t.Fatal("more than one age series", a)
	}
	age, ok = a[""]
	return gaugeSeries(t, metrics, "fvpn_worker_usage_ledger_mode", "mode"), age, ok
}

func observeUsageLedger(t *testing.T, d *Dispatcher, metrics *prometheus.Registry) (modes map[string]float64, age float64) {
	t.Helper()
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	modes, age, ok := usageLedgerSeries(t, metrics)
	if !ok || len(modes) != len(UsageLedgerModes) {
		t.Fatal("not exported", modes, age, ok)
	}
	return modes, age
}

// wantLedgerMode checks that exactly the given mode reads 1 and the age is
// between min and max seconds.
func wantLedgerMode(t *testing.T, modes map[string]float64, age float64, mode string, minAge, maxAge float64) {
	t.Helper()
	for _, m := range UsageLedgerModes {
		want := 0.0
		if m == mode {
			want = 1
		}
		if modes[m] != want {
			t.Fatalf("mode %s reads %v, want %v: %v", m, modes[m], want, modes)
		}
	}
	if age < minAge || age > maxAge {
		t.Fatalf("age %v, want between %v and %v", age, minAge, maxAge)
	}
}

// backdateLedgerState moves the ledger state's updated_at back by ago, past
// the trigger that sets it on every update, in this disposable database only.
func backdateLedgerState(t *testing.T, pool *pgxpool.Pool, ago time.Duration) {
	t.Helper()
	for _, q := range []string{
		`ALTER TABLE usage_ledger_state DISABLE TRIGGER usage_ledger_state_updated`,
		`UPDATE usage_ledger_state SET updated_at=clock_timestamp()-make_interval(secs=>` + strconv.Itoa(int(ago.Seconds())) + `)`,
		`ALTER TABLE usage_ledger_state ENABLE TRIGGER usage_ledger_state_updated`,
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(q, err)
		}
	}
}

// ledgerSweepRecovering reports whether a fair-use sweep holds back because
// the ledger is not normal.
func ledgerSweepRecovering(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	sweep, err := ScheduleFUPSweep(t.Context(), pool, FUPSweepInput{Limit: 1, Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return sweep.Recovering
}

// The gauge follows the ledger through freeze and begin-recovery as the
// usage service sets it, and says not normal exactly when a fair-use sweep
// holds back. A repeated freeze starts the age again.
func TestUsageLedgerMode_FollowsFreezeAndRecovery(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	var seed [ed25519.SeedSize]byte
	seed[0] = 9
	svc, err := usageledger.NewService(usageledger.Config{Pool: pool, LedgerEpochSigner: usageledger.NewLedgerEpochSigner("TEST ONLY epoch key", ed25519.NewKeyFromSeed(seed[:]))})
	if err != nil {
		t.Fatal(err)
	}

	modes, age := observeUsageLedger(t, d, metrics)
	wantLedgerMode(t, modes, age, "normal", 0, 600)
	if ledgerSweepRecovering(t, pool) {
		t.Fatal("a fair-use sweep holds back in normal mode")
	}
	backdateLedgerState(t, pool, 2*time.Hour)
	modes, age = observeUsageLedger(t, d, metrics)
	wantLedgerMode(t, modes, age, "normal", 7200, 7260)

	if err := svc.FreezeIngest(t.Context(), "TEST ONLY actor", "TEST ONLY restore"); err != nil {
		t.Fatal(err)
	}
	modes, age = observeUsageLedger(t, d, metrics)
	wantLedgerMode(t, modes, age, "frozen", 0, 60)
	if !ledgerSweepRecovering(t, pool) {
		t.Fatal("a fair-use sweep runs while the ledger is frozen")
	}
	backdateLedgerState(t, pool, time.Hour)
	modes, age = observeUsageLedger(t, d, metrics)
	wantLedgerMode(t, modes, age, "frozen", 3600, 3660)
	if err := svc.FreezeIngest(t.Context(), "TEST ONLY actor", "TEST ONLY restore again"); err != nil {
		t.Fatal(err)
	}
	modes, age = observeUsageLedger(t, d, metrics)
	wantLedgerMode(t, modes, age, "frozen", 0, 60)

	backdateLedgerState(t, pool, time.Hour)
	if _, err := svc.BeginRecovery(t.Context(), usageledger.RecoveryRequest{Actor: "TEST ONLY actor", Reason: "TEST ONLY restore", RestoredTo: time.Now()}); err != nil {
		t.Fatal(err)
	}
	modes, age = observeUsageLedger(t, d, metrics)
	wantLedgerMode(t, modes, age, "reconciling", 0, 60)
	if !ledgerSweepRecovering(t, pool) {
		t.Fatal("a fair-use sweep runs while the ledger is reconciling")
	}

	// complete-recovery's own preconditions are tested with the usage
	// service; its update of the row is the same as this one.
	backdateLedgerState(t, pool, time.Hour)
	recoverySetMode(t, pool, "normal")
	modes, age = observeUsageLedger(t, d, metrics)
	wantLedgerMode(t, modes, age, "normal", 0, 60)
	if ledgerSweepRecovering(t, pool) {
		t.Fatal("a fair-use sweep holds back after recovery")
	}
	if logs.Len() != 0 {
		t.Fatal("successful reads logged", logs.String())
	}
}

func TestUsageLedgerMode_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	observeUsageLedger(t, d, metrics)

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	d.readUsageLedgerMode(cancelled, cancelled)
	if modes, _, ok := usageLedgerSeries(t, metrics); len(modes) == 0 || !ok || logs.Len() != 0 {
		t.Fatal("a cancelled read changed the gauges", logs.String())
	}

	expired, cancelExpired := context.WithTimeout(t.Context(), -time.Second)
	defer cancelExpired()
	for streak := 1; streak <= 2; streak++ {
		for range 2 {
			d.readUsageLedgerMode(t.Context(), expired)
			if modes, _, ok := usageLedgerSeries(t, metrics); len(modes) != 0 || ok {
				t.Fatal("a failed read left series", modes)
			}
		}
		if _, _, ok := backlogSeries(t, metrics); !ok || len(walSeries(t, metrics)) == 0 || len(purgeSeries(t, metrics)) == 0 {
			t.Fatal("a usage ledger read failure removed the backlog, WAL or purge series")
		}
		if count, _, _ := operationsSeries(t, metrics); len(count) != len(OperationAttentionStatuses) {
			t.Fatal("a usage ledger read failure removed the operations series", count)
		}
		if profiles, _ := dnsSeries(t, metrics); len(profiles) != len(DNSProfileStates) {
			t.Fatal("a usage ledger read failure removed the DNS profile series", profiles)
		}
		if count, _ := updateTargetSeries(t, metrics); len(count) != len(UpdateTargetStates) {
			t.Fatal("a usage ledger read failure removed the update target series", count)
		}
		if n := strings.Count(logs.String(), "USAGE_LEDGER_READ_FAILED"); n != streak {
			t.Fatalf("streak %d logged %d failures: %s", streak, n, logs.String())
		}
		d.readUsageLedgerMode(t.Context(), t.Context())
		if modes, _, ok := usageLedgerSeries(t, metrics); len(modes) != len(UsageLedgerModes) || !ok {
			t.Fatal("not exported after recovery", modes)
		}
		if n := strings.Count(logs.String(), "usage ledger read recovered"); n != streak {
			t.Fatalf("streak %d logged %d recoveries: %s", streak, n, logs.String())
		}
	}

	// A missing singleton is a failed read too, not a ledger in some mode.
	recoveryRemoveLedgerState(t, pool)
	d.readUsageLedgerMode(t.Context(), t.Context())
	if modes, _, ok := usageLedgerSeries(t, metrics); len(modes) != 0 || ok {
		t.Fatal("a missing ledger row left series", modes)
	}
	if n := strings.Count(logs.String(), "USAGE_LEDGER_READ_FAILED"); n != 3 {
		t.Fatalf("the missing row logged %d failures in all: %s", n, logs.String())
	}
	if strings.Contains(logs.String(), `"error"`) {
		t.Fatal("failure log carries the error text", logs.String())
	}
}
