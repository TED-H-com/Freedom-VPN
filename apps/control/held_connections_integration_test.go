//go:build integration

package control

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/httpapi"
	"github.com/prometheus/client_golang/prometheus"
)

// Control's pool, opened with PoolOptions as fvpn-control opens it, reports
// to the request wrapper the connections a request really takes: GET /readyz
// pings the database on one connection, and a handler that keeps a result
// open while it runs a second statement holds two and counts under its route.
func TestHeldConnections_ControlPoolReportsTheConnectionsARequestHolds(t *testing.T) {
	_, dsn := dbtest.NewUnmigratedWithDSN(t)
	opts, err := PoolOptions(config.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(t.Context(), dsn, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	c, _ := metricsConfig(t)
	registry := prometheus.NewRegistry()
	app, err := Servers(t.Context(), Dependencies{Config: c, Pool: pool, Browser: &auth.Browser{}, Metrics: registry}, Domain{Name: "TEST-held", Build: func(context.Context, Dependencies) (Built, error) { return Built{}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	app.Public.Handler.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /readyz: %d %s", w.Code, w.Body)
	}
	count, sum, buckets := requestConnections(t, registry)
	if count != 1 || sum != 1 || buckets[0] != 0 || buckets[1] != 1 {
		t.Fatalf("after GET /readyz: count %d sum %v buckets %v, want one request that held one connection", count, sum, buckets)
	}
	if got := multiConnectionRequests(t, registry); len(got) != 0 {
		t.Fatalf("GET /readyz counted as a multi-connection request: %v", got)
	}

	// The same pool under the wrapper alone, with a handler that nests a
	// second statement inside an open result.
	registry = prometheus.NewRegistry()
	held, err := heldConnections(registry)
	if err != nil {
		t.Fatal(err)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), "SELECT generate_series(1, 3)")
		if err != nil {
			t.Error(err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			if _, err := pool.Exec(r.Context(), "SELECT 1"); err != nil {
				t.Error(err)
				return
			}
		}
		if err := rows.Err(); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fvpn_test_requests_total", Help: "TEST ONLY."}, []string{"route", "status"})
	httpapi.TransportWithMetrics(slog.New(slog.NewTextHandler(io.Discard, nil)), held(handler), requests).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/healthz", nil))
	if count, sum, _ := requestConnections(t, registry); count != 1 || sum != 2 {
		t.Fatalf("nested statements: count %d sum %v, want one request that held two connections", count, sum)
	}
	if got := multiConnectionRequests(t, registry); len(got) != 1 || got["GET /healthz"] != 1 {
		t.Fatalf("fvpn_control_db_multi_connection_requests_total = %v, want GET /healthz once", got)
	}
	if acquired := pool.Stat().AcquiredConns(); acquired != 0 {
		t.Fatalf("%d connections still acquired after the requests", acquired)
	}
}
