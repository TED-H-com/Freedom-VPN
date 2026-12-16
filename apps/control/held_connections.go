package control

import (
	"net/http"

	"github.com/TED-H-com/Freedom-VPN/internal/db/heldconns"
	"github.com/TED-H-com/Freedom-VPN/internal/httpapi"
	"github.com/prometheus/client_golang/prometheus"
)

// heldConnections returns the wrapper Servers puts around each listener's
// handler, inside TransportWithMetrics, to count the database connections
// each request holds from control's pool at once, counting a connection it
// waits for as held. The count comes from the tracer PoolOptions installs on
// the pool, which fvpn-control always opens with those options (its
// main_test checks that). Only acquires made with the request's context or
// one derived from it are counted, and the peak is recorded when the handler
// returns.
func heldConnections(registry prometheus.Registerer) (func(http.Handler) http.Handler, error) {
	peaks := prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "fvpn_control_db_request_connections",
		Help:    "Most connections from control's pool that one control request held or waited for at once, counting acquires made with the request's context and observed when its handler returns; a request that holds one and waits for a second can wait on a full pool for a connection only its own work would free.",
		Buckets: []float64{0, 1, 2, 3, 5, 10},
	})
	several := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "fvpn_control_db_multi_connection_requests_total",
		Help: "Control requests that held or waited for more than one connection from control's pool at once, by normalized route; when every connection is in use, such requests can wait on each other until one gives up.",
	}, []string{"route"})
	for _, c := range []prometheus.Collector{peaks, several} {
		if err := registry.Register(c); err != nil {
			return nil, err
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, work := heldconns.Track(r.Context())
			// Deferred so that a request whose handler panics still counts;
			// TransportWithMetrics recovers the panic outside this wrapper.
			defer func() {
				peak := work.Peak()
				peaks.Observe(float64(peak))
				if peak > 1 {
					several.WithLabelValues(httpapi.MatchedRoute(ctx)).Inc()
				}
			}()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}, nil
}
