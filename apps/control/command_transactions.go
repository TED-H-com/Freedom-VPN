package control

import (
	"github.com/TED-H-com/Freedom-VPN/internal/httpapi"
	"github.com/prometheus/client_golang/prometheus"
)

// commandTransactions returns the Commands both of control's request
// listeners share, so that one limit covers every command transaction
// control opens, and exports that limit with how many are open and how many
// commands waited for one. The limit is one fewer than
// control_db_max_connections, the size PoolOptions gives control's pool, so
// commands that take a second connection while their transaction is open do
// not hold every connection and wait on each other for it.
func commandTransactions(registry prometheus.Registerer, commands *httpapi.Commands, maxConnections int) error {
	commands.MaxTransactions = max(1, maxConnections-1)
	limit := commands.TransactionLimit()
	for _, c := range []prometheus.Collector{
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "fvpn_control_command_transactions",
			Help: "Command transactions control has open now, counting a command from when it takes a slot until its transaction ends.",
		}, func() float64 { return float64(commands.OpenTransactions()) }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "fvpn_control_command_transactions_limit",
			Help: "Most command transactions control opens at once: one fewer than control_db_max_connections, so that commands taking a second connection from control's pool while their transaction is open do not wait on each other for it.",
		}, func() float64 { return float64(limit) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name: "fvpn_control_command_transaction_waits_total",
			Help: "Commands that found every command transaction slot taken and waited for one; a steady rise means commands queue at the limit, which raising control_db_max_connections raises.",
		}, func() float64 { return float64(commands.TransactionWaits()) }),
	} {
		if err := registry.Register(c); err != nil {
			return err
		}
	}
	return nil
}
