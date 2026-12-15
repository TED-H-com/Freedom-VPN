package control

import (
	"maps"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
)

// auditRowsOmittedValues reads the counter by reason from a registry.
func auditRowsOmittedValues(t *testing.T, registry *prometheus.Registry) map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	for _, family := range families {
		if family.GetName() != auditRowsOmittedMetric {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := metric.GetLabel()
			if len(labels) != 1 || labels[0].GetName() != "reason" {
				t.Fatalf("unexpected labels %v", labels)
			}
			values[labels[0].GetValue()] = metric.GetCounter().GetValue()
		}
	}
	return values
}

func coreAuditStore(t *testing.T, built Built) *audit.Store {
	t.Helper()
	for _, handler := range built.Handlers {
		if store, ok := handler.(*audit.Store); ok {
			return store
		}
	}
	t.Fatal("the core domain has no audit store")
	return nil
}

// TestAPI01_ControlCountsOmittedAuditRowsByReason checks that the core domain
// exports the counter with every reason at 0 from the start, that each
// omission the audit store reports adds one to its reason, and that a build
// without a registry leaves the store without the hook.
func TestAPI01_ControlCountsOmittedAuditRowsByReason(t *testing.T) {
	registry := prometheus.NewRegistry()
	built, err := core().Build(t.Context(), Dependencies{Pool: &pgxpool.Pool{}, Metrics: registry})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{}
	for _, reason := range audit.OmittedReasons {
		want[reason] = 0
	}
	if got := auditRowsOmittedValues(t, registry); len(want) != 8 || !maps.Equal(got, want) {
		t.Fatalf("at start: %v, want %v", got, want)
	}
	store := coreAuditStore(t, built)
	if store.OnOmitted == nil {
		t.Fatal("the audit store has no omission hook")
	}
	store.OnOmitted("action")
	store.OnOmitted("changes")
	store.OnOmitted("action")
	want["action"], want["changes"] = 2, 1
	if got := auditRowsOmittedValues(t, registry); !maps.Equal(got, want) {
		t.Fatalf("after three omissions: %v, want %v", got, want)
	}

	if _, err := core().Build(t.Context(), Dependencies{Pool: &pgxpool.Pool{}, Metrics: registry}); err == nil {
		t.Fatal("a second core domain registered the same counter")
	}
	plain, err := core().Build(t.Context(), Dependencies{Pool: &pgxpool.Pool{}})
	if err != nil {
		t.Fatal(err)
	}
	if coreAuditStore(t, plain).OnOmitted != nil {
		t.Fatal("a build without a registry set the omission hook")
	}
}
