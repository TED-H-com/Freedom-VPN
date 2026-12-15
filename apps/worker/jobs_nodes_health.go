package worker

import (
	"context"
	"log/slog"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Every value the nodes table's data_health CHECK allows, and every check
// name and status the observation contract allows, so each gauge always has
// the same series and a state no node is in reads 0.
var (
	nodeDataHealths   = []string{"unknown", "healthy", "degraded", "failed"}
	nodeCheckNames    = []string{"dns_policy", "internet_only", "lease", "meter_path", "policy_signature", "qos", "release_supported", "source_binding", "storage", "tunnel_probe"}
	nodeCheckStatuses = []string{"passed", "failed", "not_run"}
)

// registeredNodeStatusSQL counts registered nodes by their statuses, whether
// or not they have a published exit. Enrolling, revoked and retired nodes are
// left out: they serve no member.
const registeredNodeStatusSQL = `SELECT control_status,safety_status,data_health,count(*) FROM nodes WHERE lifecycle_state='registered' GROUP BY control_status,safety_status,data_health`

// registeredNodeChecksSQL counts registered nodes by each check in their
// latest accepted report and its status. A node that reported one check
// twice is counted once for each status it gave.
const registeredNodeChecksSQL = `SELECT c->>'name',c->>'status',count(DISTINCT n.id) FROM nodes n CROSS JOIN LATERAL jsonb_array_elements(n.latest_checks) c WHERE n.lifecycle_state='registered' GROUP BY 1,2`

// registeredNodeCounts holds one read of the registered nodes.
type registeredNodeCounts struct {
	status map[[2]string]int
	health map[string]int
	checks map[[2]string]int
}

// registeredNodes exports the daily node check for every registered node,
// published or not, so an operator can alert on a node that stops reporting,
// is not passing its safety checks, reports failed data health or fails one
// of its own checks, also before its exit is published or after it is
// unpublished: fvpn_worker_registered_nodes by control and safety status,
// fvpn_worker_registered_nodes_data_health by data health, and
// fvpn_worker_registered_node_checks by each check in the latest accepted
// report. The published exit gauges cover only published exits. The
// nodes.schedule runner refreshes these after the published exits, one
// statement at a time on the same connection budget.
type registeredNodes struct {
	status *prometheus.GaugeVec
	health *prometheus.GaugeVec
	checks *prometheus.GaugeVec
	log    *slog.Logger
	// failing is true from a failed read until the next successful one, so a
	// failing streak logs once. It is atomic because a test may run the built
	// runner twice at once.
	failing atomic.Bool
}

func newRegisteredNodes(metrics prometheus.Registerer, log *slog.Logger) (*registeredNodes, error) {
	r := &registeredNodes{log: log,
		status: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "fvpn_worker_registered_nodes",
			Help: "Registered nodes, with or without a published exit, by control_status and safety_status; enrolling, revoked and retired nodes are not counted; read after each node schedule cycle; a fleet-wide count, the same on every worker; no series while the read fails.",
		}, []string{"control_status", "safety_status"}),
		health: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "fvpn_worker_registered_nodes_data_health",
			Help: "Registered nodes by data_health (unknown, healthy, degraded, failed) as the node detail shows it, which control sets from the latest accepted report and may lower from what the node reported; unknown for a node that has not reported; read after each node schedule cycle; a fleet-wide count, the same on every worker; no series while the read fails.",
		}, []string{"data_health"}),
		checks: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "fvpn_worker_registered_node_checks",
			Help: "Registered nodes by each check in their latest accepted report and its status (passed, failed, not_run); a node keeps its last report's checks while it is stale or offline, and a check it did not report is not counted; read after each node schedule cycle; a fleet-wide count, the same on every worker; no series while the read fails.",
		}, []string{"check", "status"})}
	if metrics != nil {
		for _, c := range []prometheus.Collector{r.status, r.health, r.checks} {
			if err := metrics.Register(c); err != nil {
				return nil, err
			}
		}
	}
	return r, nil
}

// refresh reads the counts and publishes them. A read that shutdown cancelled
// changes nothing.
func (r *registeredNodes) refresh(ctx context.Context, pool *pgxpool.Pool) {
	counts, err := readRegisteredNodes(ctx, pool)
	if err != nil && ctx.Err() != nil {
		return
	}
	r.set(counts, err)
}

// set publishes every series, zero included. After a failed read it removes
// every series rather than keep counts it can no longer vouch for, so an
// absent() alert notices, and it logs the first failure of a streak, without
// the database error, and the recovery that ends it.
func (r *registeredNodes) set(counts registeredNodeCounts, err error) {
	if err != nil {
		r.status.Reset()
		r.health.Reset()
		r.checks.Reset()
		if !r.failing.Swap(true) && r.log != nil {
			r.log.Warn("registered node read failed; fvpn_worker_registered_nodes is not exported until a read succeeds", "error_code", "REGISTERED_NODES_READ_FAILED")
		}
		return
	}
	if r.failing.Swap(false) && r.log != nil {
		r.log.Info("registered node read recovered")
	}
	for _, control := range nodeControlStatuses {
		for _, safety := range nodeSafetyStatuses {
			r.status.WithLabelValues(control, safety).Set(float64(counts.status[[2]string{control, safety}]))
		}
	}
	for _, health := range nodeDataHealths {
		r.health.WithLabelValues(health).Set(float64(counts.health[health]))
	}
	for _, check := range nodeCheckNames {
		for _, status := range nodeCheckStatuses {
			r.checks.WithLabelValues(check, status).Set(float64(counts.checks[[2]string{check, status}]))
		}
	}
}

func readRegisteredNodes(ctx context.Context, pool *pgxpool.Pool) (registeredNodeCounts, error) {
	counts := registeredNodeCounts{status: map[[2]string]int{}, health: map[string]int{}, checks: map[[2]string]int{}}
	rows, err := pool.Query(ctx, registeredNodeStatusSQL)
	if err != nil {
		return registeredNodeCounts{}, err
	}
	var control, safety, health string
	var n int
	if _, err = pgx.ForEachRow(rows, []any{&control, &safety, &health, &n}, func() error {
		counts.status[[2]string{control, safety}] += n
		counts.health[health] += n
		return nil
	}); err != nil {
		return registeredNodeCounts{}, err
	}
	rows, err = pool.Query(ctx, registeredNodeChecksSQL)
	if err != nil {
		return registeredNodeCounts{}, err
	}
	// The contract fixes the names and statuses; a stored value outside them
	// has no series to count in.
	var check, status *string
	if _, err = pgx.ForEachRow(rows, []any{&check, &status, &n}, func() error {
		if check != nil && status != nil {
			counts.checks[[2]string{*check, *status}] += n
		}
		return nil
	}); err != nil {
		return registeredNodeCounts{}, err
	}
	return counts, nil
}
