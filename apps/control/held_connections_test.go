package control

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/db/heldconns"
	"github.com/TED-H-com/Freedom-VPN/internal/httpapi"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Both of control's request listeners count, for each request they serve,
// the most database connections it held at once, even a request that ends
// before it reaches the database.
func TestHeldConnections_BothListenersObserveEachRequest(t *testing.T) {
	c, _ := metricsConfig(t)
	registry := prometheus.NewRegistry()
	app, err := Servers(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Browser: &auth.Browser{}, Metrics: registry}, Domain{Name: "TEST-held", Build: func(context.Context, Dependencies) (Built, error) { return Built{}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	for _, server := range []*http.Server{app.Public, app.Agent} {
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET /healthz on %s: %d", server.Addr, w.Code)
		}
	}
	if count, sum, _ := requestConnections(t, registry); count != 2 || sum != 0 {
		t.Fatalf("fvpn_control_db_request_connections after two health checks: count %d sum %v, want 2 and 0", count, sum)
	}
	if got := multiConnectionRequests(t, registry); len(got) != 0 {
		t.Fatalf("health checks counted as multi-connection requests: %v", got)
	}
}

// The route a request counts under on either listener is the API route the
// router matched, read after the handler returned, so the wrapper sits inside
// TransportWithMetrics on both. A domain middleware stands in for a handler
// that holds two connections at once.
func TestHeldConnections_CountsUnderTheRouterRouteOnBothListeners(t *testing.T) {
	c, _ := metricsConfig(t)
	registry := prometheus.NewRegistry()
	acquire, release := fakeAcquires(heldconns.NewTracer())
	nested := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			first, second := acquire(r), acquire(r)
			release(second)
			release(first)
		})
	}
	app, err := Servers(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Browser: &auth.Browser{}, Metrics: registry}, Domain{Name: "TEST-nested", Build: func(context.Context, Dependencies) (Built, error) { return Built{Middleware: nested}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	app.Public.Handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/admin/operations/"+uuid.NewString(), nil))
	app.Agent.Handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/agent/desired-state", nil))
	want := map[string]float64{"GET /api/v1/admin/operations/{operation_id}": 1, "GET /api/v1/agent/desired-state": 1}
	got := multiConnectionRequests(t, registry)
	if len(got) != len(want) {
		t.Fatalf("fvpn_control_db_multi_connection_requests_total = %v, want %v", got, want)
	}
	for route, n := range want {
		if got[route] != n {
			t.Fatalf("fvpn_control_db_multi_connection_requests_total = %v, want %v", got, want)
		}
	}
}

// A request that holds two connections at once lands in the histogram's
// bucket for 2 and counts once under its route; one that holds them one after
// the other has a peak of 1. A request whose handler panics still counts,
// since TransportWithMetrics recovers it outside the wrapper.
func TestHeldConnections_CountsRequestsThatHoldSeveralConnectionsByRoute(t *testing.T) {
	registry := prometheus.NewRegistry()
	held, err := heldConnections(registry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := heldConnections(registry); err == nil {
		t.Fatal("the metrics registered twice on one registry")
	}
	tracer := heldconns.NewTracer()
	acquire, release := fakeAcquires(tracer)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("hold") {
		case "nested":
			first := acquire(r)
			second := acquire(r)
			release(second)
			release(first)
			release(acquire(r))
		case "sequential":
			release(acquire(r))
			release(acquire(r))
		case "three-then-panic":
			acquire(r)
			acquire(r)
			acquire(r)
			panic("TEST handler failure")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fvpn_test_requests_total", Help: "TEST ONLY."}, []string{"route", "status"})
	serve := httpapi.TransportWithMetrics(slog.New(slog.NewTextHandler(io.Discard, nil)), held(handler), requests)
	for _, target := range []string{"/healthz?hold=nested", "/healthz?hold=sequential", "/readyz?hold=nested", "/unknown?hold=three-then-panic", "/healthz"} {
		serve.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", target, nil))
	}
	count, sum, buckets := requestConnections(t, registry)
	if count != 5 || sum != 8 || buckets[0] != 1 || buckets[1] != 2 || buckets[2] != 4 || buckets[3] != 5 {
		t.Fatalf("fvpn_control_db_request_connections: count %d sum %v buckets %v, want 5 requests with peaks 2, 1, 2, 3 and 0", count, sum, buckets)
	}
	want := map[string]float64{"GET /healthz": 1, "GET /readyz": 1, "unmatched": 1}
	got := multiConnectionRequests(t, registry)
	if len(got) != len(want) {
		t.Fatalf("fvpn_control_db_multi_connection_requests_total = %v, want %v", got, want)
	}
	for route, n := range want {
		if got[route] != n {
			t.Fatalf("fvpn_control_db_multi_connection_requests_total = %v, want %v", got, want)
		}
	}
}

// fakeAcquires reports acquires and releases to tracer as pgxpool would,
// with connections that never reach a database.
func fakeAcquires(tracer *heldconns.Tracer) (func(*http.Request) *pgx.Conn, func(*pgx.Conn)) {
	acquire := func(r *http.Request) *pgx.Conn {
		conn := &pgx.Conn{}
		ctx := tracer.TraceAcquireStart(r.Context(), nil, pgxpool.TraceAcquireStartData{})
		tracer.TraceAcquireEnd(ctx, nil, pgxpool.TraceAcquireEndData{Conn: conn})
		return conn
	}
	release := func(conn *pgx.Conn) { tracer.TraceRelease(nil, pgxpool.TraceReleaseData{Conn: conn}) }
	return acquire, release
}

// requestConnections reads fvpn_control_db_request_connections: how many
// requests it observed, the sum of their peaks, and each bucket's cumulative
// count by its upper bound.
func requestConnections(t *testing.T, registry *prometheus.Registry) (uint64, float64, map[float64]uint64) {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		if f.GetName() == "fvpn_control_db_request_connections" && len(f.GetMetric()) == 1 {
			h := f.GetMetric()[0].GetHistogram()
			buckets := map[float64]uint64{}
			for _, b := range h.GetBucket() {
				buckets[b.GetUpperBound()] = b.GetCumulativeCount()
			}
			return h.GetSampleCount(), h.GetSampleSum(), buckets
		}
	}
	t.Fatal("fvpn_control_db_request_connections not gathered")
	return 0, 0, nil
}

// multiConnectionRequests reads fvpn_control_db_multi_connection_requests_total
// by route.
func multiConnectionRequests(t *testing.T, registry *prometheus.Registry) map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, f := range families {
		if f.GetName() != "fvpn_control_db_multi_connection_requests_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "route" {
					got[l.GetValue()] = m.GetCounter().GetValue()
				}
			}
		}
	}
	return got
}
