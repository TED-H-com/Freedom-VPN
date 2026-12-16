package control

import (
	"context"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/db/poolmetrics"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// fvpn-control registers its pool's metrics on the registry it passes to
// Servers, so the two sets of names must not collide and one scrape serves
// both.
func TestPoolMetrics_ControlServesPoolBesideItsOwnMetrics(t *testing.T) {
	c, _ := metricsConfig(t)
	// The pool never connects: nothing here acquires from it, and the address
	// is documentation-only.
	pool, err := pgxpool.New(t.Context(), "postgres://test_only@192.0.2.1:5432/test_only?connect_timeout=1&pool_max_conns=6")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	registry := prometheus.NewRegistry()
	if err := poolmetrics.Register(registry, "fvpn_control", pool); err != nil {
		t.Fatal(err)
	}
	if _, err := Servers(t.Context(), Dependencies{Config: c, Pool: pool, Browser: &auth.Browser{}, Metrics: registry}, Domain{Name: "TEST-pool", Build: func(context.Context, Dependencies) (Built, error) { return Built{}, nil }}); err != nil {
		t.Fatal(err)
	}
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]float64{}
	for _, f := range families {
		for _, m := range f.GetMetric() {
			seen[f.GetName()] = m.GetGauge().GetValue()
		}
	}
	if v, ok := seen["fvpn_control_db_pool_max_connections"]; !ok || v != 6 {
		t.Fatalf("pool size %v (%v): %v", v, ok, seen)
	}
	if _, ok := seen[certificateExpiryMetric]; !ok {
		t.Fatalf("control metrics missing: %v", seen)
	}
}
