//go:build integration

package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/db/poolmetrics"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// A control.json that sets control_db_max_connections, overridden from the
// environment as a systemd drop-in would, opens a pool that really holds that
// many connections at once, more than the default 10, and reports the size on
// fvpn_control_db_pool_max_connections.
func TestPoolOptions_ControlPoolHoldsTheConfiguredConnections(t *testing.T) {
	_, dsn := dbtest.NewUnmigratedWithDSN(t)
	p := filepath.Join(t.TempDir(), "control.json")
	if err := os.WriteFile(p, []byte(`{"database_url_file":"database","control_db_max_connections":12}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FVPN_CONTROL_DB_MAX_CONNECTIONS", "14")
	c, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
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
	if err := poolmetrics.Register(registry, "fvpn_control", pool); err != nil {
		t.Fatal(err)
	}
	if got := gaugeValue(t, registry, "fvpn_control_db_pool_max_connections", ""); got != 14 {
		t.Fatalf("fvpn_control_db_pool_max_connections = %v, want 14", got)
	}

	// Hold 14 connections at once; pool.Close waits for every one, so release
	// them before it runs even when a check fails.
	held := make([]*pgxpool.Conn, 0, 14)
	t.Cleanup(func() {
		for _, conn := range held {
			conn.Release()
		}
	})
	for i := range 14 {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		conn, err := pool.Acquire(ctx)
		cancel()
		if err != nil {
			t.Fatalf("acquire %d of 14: %v", i+1, err)
		}
		held = append(held, conn)
		if err := conn.Ping(t.Context()); err != nil {
			t.Fatalf("connection %d of 14: %v", i+1, err)
		}
	}
	if got := gaugeValue(t, registry, "fvpn_control_db_pool_connections", "acquired"); got != 14 {
		t.Fatalf(`fvpn_control_db_pool_connections{state="acquired"} = %v, want 14`, got)
	}
	// A fifteenth acquire finds the pool full and gives up.
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if conn, err := pool.Acquire(ctx); err == nil {
		conn.Release()
		t.Fatal("a fifteenth connection was acquired from a pool of 14")
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("fifteenth acquire: %v, want its deadline to pass", err)
	}
	// A larger pool would have started opening a fifteenth connection.
	if total := pool.Stat().TotalConns(); total != 14 {
		t.Fatalf("the pool holds %d connections after the fifteenth acquire, want 14", total)
	}
}

// gaugeValue sums the series of one family in a gather, only those whose state
// label is state when state is not empty.
func gaugeValue(t *testing.T, registry *prometheus.Registry, name, state string) float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		if f.GetName() != name {
			continue
		}
		sum := 0.0
		for _, m := range f.GetMetric() {
			matched := state == ""
			for _, l := range m.GetLabel() {
				matched = matched || (l.GetName() == "state" && l.GetValue() == state)
			}
			if matched {
				sum += m.GetGauge().GetValue()
			}
		}
		return sum
	}
	t.Fatalf("%s not gathered", name)
	return 0
}
