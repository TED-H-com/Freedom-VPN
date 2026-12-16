// Package poolmetrics exports a database connection pool's state for the
// operator's monitoring: how many connections it holds and how often callers
// had to wait for one or gave up waiting.
package poolmetrics

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// States are the label values of the connections gauge, in output order.
var States = []string{"acquired", "idle", "constructing"}

type collector struct {
	pool                                        *pgxpool.Pool
	max, connections, acquires, waited, waitSec *prometheus.Desc
	canceled                                    *prometheus.Desc
}

// Register exports pool under prefix (fvpn_control or fvpn_worker). Every
// value is read from the pool at each scrape, so it describes this process
// only; with several processes each exports its own pool.
func Register(registry prometheus.Registerer, prefix string, pool *pgxpool.Pool) error {
	if registry == nil || pool == nil || !strings.HasPrefix(prefix, "fvpn_") {
		return errors.New("poolmetrics: a registry, a pool and an fvpn_ prefix are required")
	}
	name := prefix + "_db_pool_"
	return registry.Register(&collector{pool: pool,
		max: prometheus.NewDesc(name+"max_connections",
			"Connections this process's database pool may hold at once (its size); an acquire beyond it waits for one to be released.", nil, nil),
		connections: prometheus.NewDesc(name+"connections",
			"Connections this process's database pool holds, by state: acquired while a caller uses one, idle while it waits in the pool, constructing while it is being opened; read from the pool at each scrape.", []string{"state"}, nil),
		acquires: prometheus.NewDesc(name+"acquires_total",
			"Successful acquires of a connection from this process's database pool since the process started.", nil, nil),
		waited: prometheus.NewDesc(name+"waited_acquires_total",
			"Successful acquires since the process started that found no idle connection and waited for one to be released or opened; opening counts as waiting, so these also grow while the pool fills after startup or after idle connections close.", nil, nil),
		waitSec: prometheus.NewDesc(name+"acquire_wait_seconds_total",
			"Total seconds the waited acquires from this process's database pool spent waiting for a connection to be released or opened since the process started; a rate near or above 1 means a request was waiting for a connection most of the time.", nil, nil),
		canceled: prometheus.NewDesc(name+"canceled_acquires_total",
			"Acquires from this process's database pool since the process started whose context ended before they got a connection, as when a request or job timed out or its caller went away while it waited; each is work that did not reach the database.", nil, nil),
	})
}

func (c *collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{c.max, c.connections, c.acquires, c.waited, c.waitSec, c.canceled} {
		ch <- d
	}
}

func (c *collector) Collect(ch chan<- prometheus.Metric) {
	s := c.pool.Stat()
	ch <- prometheus.MustNewConstMetric(c.max, prometheus.GaugeValue, float64(s.MaxConns()))
	for i, n := range []int32{s.AcquiredConns(), s.IdleConns(), s.ConstructingConns()} {
		ch <- prometheus.MustNewConstMetric(c.connections, prometheus.GaugeValue, float64(n), States[i])
	}
	ch <- prometheus.MustNewConstMetric(c.acquires, prometheus.CounterValue, float64(s.AcquireCount()))
	ch <- prometheus.MustNewConstMetric(c.waited, prometheus.CounterValue, float64(s.EmptyAcquireCount()))
	ch <- prometheus.MustNewConstMetric(c.waitSec, prometheus.CounterValue, s.EmptyAcquireWaitTime().Seconds())
	ch <- prometheus.MustNewConstMetric(c.canceled, prometheus.CounterValue, float64(s.CanceledAcquireCount()))
}
