package poolmetrics

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// lazyPool returns a pool that never connects: it holds no connection until
// an acquire, and these tests acquire none. The address is documentation-only.
func lazyPool(t *testing.T, size string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), "postgres://test_only@192.0.2.1:5432/test_only?connect_timeout=1&pool_max_conns="+size)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// value is one series of a gathered family: its type, help, labels and value.
type value struct {
	kind, help string
	labels     map[string]string
	value      float64
}

// gather returns registry's series by family name, in output order.
func gather(t *testing.T, registry *prometheus.Registry) map[string][]value {
	t.Helper()
	gathered, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]value{}
	for _, f := range gathered {
		for _, m := range f.GetMetric() {
			v := value{kind: f.GetType().String(), help: f.GetHelp(), labels: map[string]string{}, value: m.GetGauge().GetValue() + m.GetCounter().GetValue()}
			for _, l := range m.GetLabel() {
				v.labels[l.GetName()] = l.GetValue()
			}
			out[f.GetName()] = append(out[f.GetName()], v)
		}
	}
	return out
}

func TestPoolMetrics_RegisterRefusesMissingInputs(t *testing.T) {
	pool := lazyPool(t, "2")
	for name, call := range map[string]func() error{
		"no registry": func() error { return Register(nil, "fvpn_control", pool) },
		"no pool":     func() error { return Register(prometheus.NewRegistry(), "fvpn_control", nil) },
		"no prefix":   func() error { return Register(prometheus.NewRegistry(), "", pool) },
		"bad prefix":  func() error { return Register(prometheus.NewRegistry(), "control", pool) },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: registered", name)
		}
	}
	registry := prometheus.NewRegistry()
	if err := Register(registry, "fvpn_control", pool); err != nil {
		t.Fatal(err)
	}
	if err := Register(registry, "fvpn_control", pool); err == nil {
		t.Fatal("registered the same names twice")
	}
}

func TestPoolMetrics_ExportsSizeAndZeroCountsBeforeAnyAcquire(t *testing.T) {
	registry := prometheus.NewRegistry()
	if err := Register(registry, "fvpn_worker", lazyPool(t, "7")); err != nil {
		t.Fatal(err)
	}
	got := gather(t, registry)
	want := map[string]string{
		"fvpn_worker_db_pool_max_connections":            "GAUGE",
		"fvpn_worker_db_pool_connections":                "GAUGE",
		"fvpn_worker_db_pool_acquires_total":             "COUNTER",
		"fvpn_worker_db_pool_waited_acquires_total":      "COUNTER",
		"fvpn_worker_db_pool_acquire_wait_seconds_total": "COUNTER",
		"fvpn_worker_db_pool_canceled_acquires_total":    "COUNTER",
	}
	if len(got) != len(want) {
		t.Fatalf("families %d, want %d: %v", len(got), len(want), got)
	}
	for name, kind := range want {
		series := got[name]
		if len(series) == 0 || series[0].kind != kind || !strings.Contains(series[0].help, "pool") {
			t.Fatalf("%s: %v", name, series)
		}
	}
	if v := got["fvpn_worker_db_pool_max_connections"][0].value; v != 7 {
		t.Fatalf("max connections %v, want 7", v)
	}
	states := got["fvpn_worker_db_pool_connections"]
	if len(states) != len(States) {
		t.Fatalf("connection states %v", states)
	}
	seen := map[string]bool{}
	for _, s := range states {
		if !slices.Contains(States, s.labels["state"]) || seen[s.labels["state"]] || s.value != 0 {
			t.Fatalf("connection state: %v", s)
		}
		seen[s.labels["state"]] = true
	}
	for _, name := range []string{"acquires_total", "waited_acquires_total", "acquire_wait_seconds_total", "canceled_acquires_total"} {
		if series := got["fvpn_worker_db_pool_"+name]; len(series) != 1 || len(series[0].labels) != 0 || series[0].value != 0 {
			t.Fatalf("%s %v before any acquire", name, series)
		}
	}
}

// A connection counts as constructing while the pool opens it. The hook holds
// the opening until the test has read the gauge, then fails it, so no database
// is needed.
func TestPoolMetrics_CountsAConnectionWhileItIsOpened(t *testing.T) {
	cfg, err := pgxpool.ParseConfig("postgres://test_only@192.0.2.1:5432/test_only?connect_timeout=1&pool_max_conns=2")
	if err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	cfg.BeforeConnect = func(ctx context.Context, _ *pgx.ConnConfig) error {
		select {
		case <-gate:
		case <-ctx.Done():
		}
		return errors.New("TEST ONLY: no database behind this pool")
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	registry := prometheus.NewRegistry()
	if err := Register(registry, "fvpn_control", pool); err != nil {
		t.Fatal(err)
	}
	state := func(name string) float64 {
		for _, s := range gather(t, registry)["fvpn_control_db_pool_connections"] {
			if s.labels["state"] == name {
				return s.value
			}
		}
		t.Fatalf("no %s series", name)
		return 0
	}
	done := make(chan error, 1)
	go func() {
		_, err := pool.Acquire(t.Context())
		done <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); state("constructing") != 1; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			close(gate)
			t.Fatal("a connection being opened was not counted as constructing")
		}
	}
	if state("acquired") != 0 || state("idle") != 0 {
		t.Fatal("a connection being opened was counted as acquired or idle")
	}
	close(gate)
	if err := <-done; err == nil {
		t.Fatal("acquire succeeded without a database")
	}
	if state("constructing") != 0 || state("acquired") != 0 {
		t.Fatal("a failed opening still counted")
	}
}
