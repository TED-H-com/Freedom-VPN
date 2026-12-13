package worker

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Every value the nodes table's CHECK constraints allow, so the gauge always
// has the same twelve series and a status with no exits reads 0.
var (
	nodeControlStatuses = []string{"online", "stale", "offline"}
	nodeSafetyStatuses  = []string{"unknown", "passed", "failed", "expired"}
)

// publishedExitStatusSQL counts published exits by their node's statuses. A
// node has at most one exit, so this is also the number of serving nodes.
const publishedExitStatusSQL = `SELECT n.control_status,n.safety_status,count(*) FROM exits e JOIN nodes n ON n.id=e.node_id WHERE e.publication_intent='published' GROUP BY n.control_status,n.safety_status`

// publishedExits exports fvpn_worker_published_exits, so an operator can alert
// when a published exit's node stops reporting (stale, offline) or is not
// passing its safety checks. The admin portal shows the same statuses node by
// node; this is the fleet view a scrape can alert on. The nodes.schedule
// runner refreshes it after each cycle, one statement after the cycle's
// transaction, so the runner still holds at most one connection.
type publishedExits struct {
	gauge *prometheus.GaugeVec
	log   *slog.Logger
	// failing is true from a failed read until the next successful one, so a
	// failing streak logs once. Only the runner's goroutine touches it.
	failing bool
}

func newPublishedExits(metrics prometheus.Registerer, log *slog.Logger) (*publishedExits, error) {
	p := &publishedExits{log: log, gauge: prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "fvpn_worker_published_exits",
		Help: "Published exits by their node's control_status and safety_status, read after each node schedule cycle; no series while the read fails.",
	}, []string{"control_status", "safety_status"})}
	if metrics != nil {
		if err := metrics.Register(p.gauge); err != nil {
			return nil, err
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

// set publishes every status pair, zero included. After a failed read it
// removes every series rather than keep counts it can no longer vouch for, so
// an absent() alert notices, and it logs the first failure of a streak and the
// recovery that ends it.
func (p *publishedExits) set(counts map[[2]string]int, err error) {
	if err != nil {
		p.gauge.Reset()
		if !p.failing && p.log != nil {
			p.log.Warn("published exit status read failed; fvpn_worker_published_exits is not exported until a read succeeds", "error_code", "PUBLISHED_EXITS_READ_FAILED", "error", err)
		}
		p.failing = true
		return
	}
	if p.failing && p.log != nil {
		p.log.Info("published exit status read recovered")
	}
	p.failing = false
	for _, control := range nodeControlStatuses {
		for _, safety := range nodeSafetyStatuses {
			p.gauge.WithLabelValues(control, safety).Set(float64(counts[[2]string{control, safety}]))
		}
	}
}

func readPublishedExits(ctx context.Context, pool *pgxpool.Pool) (map[[2]string]int, error) {
	rows, err := pool.Query(ctx, publishedExitStatusSQL)
	if err != nil {
		return nil, err
	}
	counts := map[[2]string]int{}
	var control, safety string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&control, &safety, &n}, func() error {
		counts[[2]string{control, safety}] = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	return counts, nil
}
