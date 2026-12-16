package control

import (
	"context"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Control opens at most one command transaction fewer than
// control_db_max_connections and exports that limit beside how many are open
// and how many commands waited.
func TestCommandTransactions_ControlLimitsCommandsToOneBelowItsPool(t *testing.T) {
	c, _ := metricsConfig(t)
	c.ControlDBMaxConnections = 14
	registry := prometheus.NewRegistry()
	if _, err := Servers(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Browser: &auth.Browser{}, Metrics: registry}, Domain{Name: "TEST-commands", Build: func(context.Context, Dependencies) (Built, error) { return Built{}, nil }}); err != nil {
		t.Fatal(err)
	}
	got := commandTransactionMetrics(t, registry)
	want := map[string]float64{
		"fvpn_control_command_transactions":            0,
		"fvpn_control_command_transactions_limit":      13,
		"fvpn_control_command_transaction_waits_total": 0,
	}
	for name, v := range want {
		if g, ok := got[name]; !ok || g != v {
			t.Errorf("%s = %v (gathered %v), want %v", name, g, ok, v)
		}
	}
}

// commandTransactionMetrics reads control's three command transaction series.
func commandTransactionMetrics(t *testing.T, registry *prometheus.Registry) map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, f := range families {
		if len(f.GetMetric()) != 1 {
			continue
		}
		m := f.GetMetric()[0]
		switch f.GetName() {
		case "fvpn_control_command_transactions", "fvpn_control_command_transactions_limit":
			got[f.GetName()] = m.GetGauge().GetValue()
		case "fvpn_control_command_transaction_waits_total":
			got[f.GetName()] = m.GetCounter().GetValue()
		}
	}
	return got
}
