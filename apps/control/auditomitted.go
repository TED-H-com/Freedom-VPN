package control

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
)

// auditRowsOmittedMetric counts, by reason, each time an administrator's
// audit read meets a stored row whose value does not fit the API contract and
// omits it. The producer that wrote the row owns the fix, so any increase
// needs an operator to look at the logged row ID.
const auditRowsOmittedMetric = "fvpn_control_audit_rows_omitted_total"

// newAuditRowsOmitted registers the counter with every reason at 0, so a
// monitoring system can tell a control with no omissions from one it cannot
// scrape, and returns the hook the audit store calls for each omission.
func newAuditRowsOmitted(registry *prometheus.Registry) (func(string), error) {
	counter := prometheus.NewCounterVec(prometheus.CounterOpts{Name: auditRowsOmittedMetric, Help: "Audit rows control omitted from administrator audit reads because a stored value does not fit the API contract, by the field at fault. Counts each read that meets such a row, so one row read twice counts twice; it starts at 0 when control starts."}, []string{"reason"})
	if err := registry.Register(counter); err != nil {
		return nil, err
	}
	for _, reason := range audit.OmittedReasons {
		counter.WithLabelValues(reason)
	}
	return func(reason string) { counter.WithLabelValues(reason).Inc() }, nil
}
