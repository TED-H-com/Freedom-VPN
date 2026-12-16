package worker

import (
	"context"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db/poolmetrics"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// fvpn-worker registers its pool's metrics on the registry it passes to Open,
// so the two sets of names must not collide and one scrape serves both.
func TestPoolMetrics_WorkerServesPoolBesideItsOwnMetrics(t *testing.T) {
	// The pool never connects: nothing here acquires from it, and the address
	// is documentation-only.
	pool, err := pgxpool.New(t.Context(), "postgres://test_only@192.0.2.1:5432/test_only?connect_timeout=1&pool_max_conns=9")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	registry := prometheus.NewRegistry()
	if err := poolmetrics.Register(registry, "fvpn_worker", pool); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), Dependencies{Config: config.Defaults(), Pool: pool, Metrics: registry}, Domain{Name: "TEST-pool", Build: func(context.Context, Dependencies) (Built, error) { return Built{}, nil }}); err != nil {
		t.Fatal(err)
	}
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]float64{}
	for _, f := range families {
		if m := f.GetMetric(); len(m) == 1 {
			seen[f.GetName()] = m[0].GetGauge().GetValue()
		}
	}
	if v, ok := seen["fvpn_worker_db_pool_max_connections"]; !ok || v != 9 {
		t.Fatalf("pool size %v (%v): %v", v, ok, seen)
	}
	if _, ok := seen["fvpn_worker_outbox_backlog_read_age_seconds"]; !ok {
		t.Fatalf("worker metrics missing: %v", seen)
	}
}
