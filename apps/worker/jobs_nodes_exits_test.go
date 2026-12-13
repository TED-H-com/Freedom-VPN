package worker

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// publishedExitSeries reads fvpn_worker_published_exits as a scrape would,
// keyed control_status/safety_status.
func publishedExitSeries(t *testing.T, registry *prometheus.Registry) map[string]float64 {
	t.Helper()
	return gaugeSeries(t, registry, "fvpn_worker_published_exits", "control_status", "safety_status")
}

// publishedExitObserved reads fvpn_worker_published_exits_observed, keyed by
// publication_observed.
func publishedExitObserved(t *testing.T, registry *prometheus.Registry) map[string]float64 {
	t.Helper()
	return gaugeSeries(t, registry, "fvpn_worker_published_exits_observed", "publication_observed")
}

// gaugeSeries reads one gauge family, keyed by its label values joined by "/".
func gaugeSeries(t *testing.T, registry *prometheus.Registry, name string, labels ...string) map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, m := range family.GetMetric() {
			values := map[string]string{}
			for _, l := range m.GetLabel() {
				values[l.GetName()] = l.GetValue()
			}
			key := make([]string, len(labels))
			for i, l := range labels {
				key[i] = values[l]
			}
			out[strings.Join(key, "/")] = m.GetGauge().GetValue()
		}
	}
	return out
}

func TestPublishedExits_ExportsEveryStatusPair(t *testing.T) {
	registry := prometheus.NewRegistry()
	p, err := newPublishedExits(registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := publishedExitSeries(t, registry); len(got) != 0 {
		t.Fatalf("series before the first read: %v", got)
	}
	p.set(publishedExitCounts{status: map[[2]string]int{{"online", "passed"}: 2, {"offline", "failed"}: 1}, observed: map[string]int{"active": 2, "error": 1}}, nil)
	got := publishedExitSeries(t, registry)
	if len(got) != len(nodeControlStatuses)*len(nodeSafetyStatuses) {
		t.Fatalf("series = %d, want every control and safety pair: %v", len(got), got)
	}
	for key, value := range got {
		want := map[string]float64{"online/passed": 2, "offline/failed": 1}[key]
		if value != want {
			t.Errorf("%s = %v, want %v", key, value, want)
		}
	}
	observed := publishedExitObserved(t, registry)
	if len(observed) != len(exitPublicationObservations) {
		t.Fatalf("observed series = %d, want every publication state: %v", len(observed), observed)
	}
	for key, value := range observed {
		want := map[string]float64{"active": 2, "error": 1}[key]
		if value != want {
			t.Errorf("observed %s = %v, want %v", key, value, want)
		}
	}
	// A later read replaces the counts; a pair that emptied reads 0.
	p.set(publishedExitCounts{status: map[[2]string]int{{"stale", "passed"}: 3}, observed: map[string]int{"applying": 3}}, nil)
	got = publishedExitSeries(t, registry)
	if got["online/passed"] != 0 || got["offline/failed"] != 0 || got["stale/passed"] != 3 || len(got) != 12 {
		t.Fatalf("after a second read: %v", got)
	}
	observed = publishedExitObserved(t, registry)
	if observed["active"] != 0 || observed["error"] != 0 || observed["applying"] != 3 || len(observed) != 5 {
		t.Fatalf("observed after a second read: %v", observed)
	}
	if _, err := newPublishedExits(registry, nil); err == nil {
		t.Fatal("a second registration on the same registry succeeded")
	}
}

func TestPublishedExits_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	registry := prometheus.NewRegistry()
	var logs bytes.Buffer
	p, err := newPublishedExits(registry, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	p.set(publishedExitCounts{status: map[[2]string]int{{"online", "passed"}: 1}, observed: map[string]int{"active": 1}}, nil)
	for range 3 {
		p.set(publishedExitCounts{}, errors.New("TEST ONLY read failure"))
		if got, observed := publishedExitSeries(t, registry), publishedExitObserved(t, registry); len(got) != 0 || len(observed) != 0 {
			t.Fatalf("a failed read kept series: %v %v", got, observed)
		}
	}
	if n := strings.Count(logs.String(), "PUBLISHED_EXITS_READ_FAILED"); n != 1 {
		t.Fatalf("a failing streak logged %d warnings, want 1:\n%s", n, logs.String())
	}
	if !strings.Contains(logs.String(), "TEST ONLY read failure") {
		t.Fatalf("the warning does not say why the read failed:\n%s", logs.String())
	}
	p.set(publishedExitCounts{status: map[[2]string]int{{"online", "passed"}: 1}, observed: map[string]int{"active": 1}}, nil)
	if got, observed := publishedExitSeries(t, registry), publishedExitObserved(t, registry); len(got) != 12 || got["online/passed"] != 1 || len(observed) != 5 || observed["active"] != 1 {
		t.Fatalf("series after recovery: %v %v", got, observed)
	}
	if n := strings.Count(logs.String(), "published exit status read recovered"); n != 1 {
		t.Fatalf("recovery logged %d times, want 1:\n%s", n, logs.String())
	}
	// A new streak logs again.
	p.set(publishedExitCounts{}, errors.New("TEST ONLY second failure"))
	if n := strings.Count(logs.String(), "PUBLISHED_EXITS_READ_FAILED"); n != 2 {
		t.Fatalf("a second streak logged %d warnings in all, want 2:\n%s", n, logs.String())
	}
}

func TestPublishedExits_NodeRunnerKeepsOneConnection(t *testing.T) {
	p, err := newPublishedExits(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := nodeRunner(nil, p); r.Name != "nodes.schedule" || r.Peak != 1 {
		t.Fatalf("runner = %s peak %d, want nodes.schedule peak 1", r.Name, r.Peak)
	}
}
