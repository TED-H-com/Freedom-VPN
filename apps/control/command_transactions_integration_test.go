//go:build integration

package control

import (
	"context"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/prometheus/client_golang/prometheus"
)

// The command transaction limit control exports is one fewer than the pool
// fvpn-control really opens with PoolOptions, for the smallest and largest
// pool control_db_max_connections allows.
func TestAPI01_ControlCommandTransactionLimitIsOneBelowTheOpenedPool(t *testing.T) {
	_, dsn := dbtest.NewUnmigratedWithDSN(t)
	for _, n := range []int{config.MinControlDBMaxConnections, config.MaxControlDBMaxConnections} {
		c, _ := metricsConfig(t)
		c.ControlDBMaxConnections = n
		opts, err := PoolOptions(c)
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.Open(t.Context(), dsn, opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		registry := prometheus.NewRegistry()
		if _, err := Servers(t.Context(), Dependencies{Config: c, Pool: pool, Browser: &auth.Browser{}, Metrics: registry}, Domain{Name: "TEST-commands", Build: func(context.Context, Dependencies) (Built, error) { return Built{}, nil }}); err != nil {
			t.Fatal(err)
		}
		got := commandTransactionMetrics(t, registry)["fvpn_control_command_transactions_limit"]
		if want := float64(pool.Config().MaxConns - 1); got != want {
			t.Errorf("control_db_max_connections %d: limit %v, want %v from a pool of %d", n, got, want, pool.Config().MaxConns)
		}
	}
}
