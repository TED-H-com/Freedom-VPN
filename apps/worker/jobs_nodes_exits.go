package worker

import (
	"context"
	"log/slog"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Every value the CHECK constraints on nodes and exits allow, so each gauge
// always has the same series and a state with no exits reads 0.
var (
	nodeControlStatuses         = []string{"online", "stale", "offline"}
	nodeSafetyStatuses          = []string{"unknown", "passed", "failed", "expired"}
	exitPublicationObservations = []string{"absent", "applying", "active", "withdrawn", "error"}
)

// publishedExitStatusSQL counts published exits by their node's statuses and
// by the publication state last observed for the exit. A node has at most one
// exit, so these are also counts of nodes.
const publishedExitStatusSQL = `SELECT n.control_status,n.safety_status,e.publication_observed,count(*) FROM exits e JOIN nodes n ON n.id=e.node_id WHERE e.publication_intent='published' GROUP BY n.control_status,n.safety_status,e.publication_observed`

// publishedExitCounts holds one read: published exits by node control and
// safety status, and by observed publication state.
type publishedExitCounts struct {
	status   map[[2]string]int
	observed map[string]int
}

// publishedExits exports fvpn_worker_published_exits, so an operator can alert
// when a published exit's node stops reporting (stale, offline) or is not
// passing its safety checks, and fvpn_worker_published_exits_observed, so an
// operator can alert when a published exit is not active (its publication
// failed or is still applying). The admin portal shows the same states node
// by node; these are the fleet view a scrape can alert on. The nodes.schedule
// runner refreshes it after each cycle, one statement after the cycle's
// transaction, so the runner still holds at most one connection.
type publishedExits struct {
	gauge    *prometheus.GaugeVec
	observed *prometheus.GaugeVec
	log      *slog.Logger
	// failing is true from a failed read until the next successful one, so a
	// failing streak logs once. Production runs one runner per process; it is
	// atomic because a test may run the built runner twice at once.
	failing atomic.Bool
}

func newPublishedExits(metrics prometheus.Registerer, log *slog.Logger) (*publishedExits, error) {
	p := &publishedExits{log: log, gauge: prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "fvpn_worker_published_exits",
		Help: "Published exits by their node's control_status and safety_status, read after each node schedule cycle; a fleet-wide count, the same on every worker; no series while the read fails.",
	}, []string{"control_status", "safety_status"}), observed: prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "fvpn_worker_published_exits_observed",
		Help: "Published exits by the publication state last observed for them (absent, applying, active, withdrawn, error), read after each node schedule cycle; a fleet-wide count, the same on every worker; no series while the read fails.",
	}, []string{"publication_observed"})}
	if metrics != nil {
		for _, c := range []prometheus.Collector{p.gauge, p.observed} {
			if err := metrics.Register(c); err != nil {
				return nil, err
			}
		}
	}
	return p, nil
}

// refresh reads the counts and publishes them. A read that shutdown cancelled
// changes nothing.
func (p *publishedExits) refresh(ctx context.Context, pool *pgxpool.Pool) {
	counts, err := readPublishedExits(ctx, pool)
	if err != nil && ctx.Err() != nil {
		return
	}
	p.set(counts, err)
}

// set publishes every status pair and observed state, zero included. After a failed read it
// removes every series rather than keep counts it can no longer vouch for, so
// an absent() alert notices, and it logs the first failure of a streak and the
// recovery that ends it.
func (p *publishedExits) set(counts publishedExitCounts, err error) {
	if err != nil {
		p.gauge.Reset()
		p.observed.Reset()
		if !p.failing.Swap(true) && p.log != nil {
			p.log.Warn("published exit status read failed; fvpn_worker_published_exits is not exported until a read succeeds", "error_code", "PUBLISHED_EXITS_READ_FAILED", "error", err)
		}
		return
	}
	if p.failing.Swap(false) && p.log != nil {
		p.log.Info("published exit status read recovered")
	}
	for _, control := range nodeControlStatuses {
		for _, safety := range nodeSafetyStatuses {
			p.gauge.WithLabelValues(control, safety).Set(float64(counts.status[[2]string{control, safety}]))
		}
	}
	for _, observed := range exitPublicationObservations {
		p.observed.WithLabelValues(observed).Set(float64(counts.observed[observed]))
	}
}

func readPublishedExits(ctx context.Context, pool *pgxpool.Pool) (publishedExitCounts, error) {
	rows, err := pool.Query(ctx, publishedExitStatusSQL)
	if err != nil {
		return publishedExitCounts{}, err
	}
	counts := publishedExitCounts{status: map[[2]string]int{}, observed: map[string]int{}}
	var control, safety, observed string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&control, &safety, &observed, &n}, func() error {
		counts.status[[2]string{control, safety}] += n
		counts.observed[observed] += n
		return nil
	})
	if err != nil {
		return publishedExitCounts{}, err
	}
	return counts, nil
}
