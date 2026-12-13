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
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, family := range families {
		if family.GetName() != "fvpn_worker_published_exits" {
			continue
		}
		for _, m := range family.GetMetric() {
			labels := map[string]string{}
			for _, l := range m.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}
			out[labels["control_status"]+"/"+labels["safety_status"]] = m.GetGauge().GetValue()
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
	p.set(map[[2]string]int{{"online", "passed"}: 2, {"offline", "failed"}: 1}, nil)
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
	// A later read replaces the counts; a pair that emptied reads 0.
	p.set(map[[2]string]int{{"stale", "passed"}: 3}, nil)
	got = publishedExitSeries(t, registry)
	if got["online/passed"] != 0 || got["offline/failed"] != 0 || got["stale/passed"] != 3 || len(got) != 12 {
		t.Fatalf("after a second read: %v", got)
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
	p.set(map[[2]string]int{{"online", "passed"}: 1}, nil)
	for range 3 {
		p.set(nil, errors.New("TEST ONLY read failure"))
		if got := publishedExitSeries(t, registry); len(got) != 0 {
			t.Fatalf("a failed read kept series: %v", got)
		}
	}
	if n := strings.Count(logs.String(), "PUBLISHED_EXITS_READ_FAILED"); n != 1 {
		t.Fatalf("a failing streak logged %d warnings, want 1:\n%s", n, logs.String())
	}
	if !strings.Contains(logs.String(), "TEST ONLY read failure") {
		t.Fatalf("the warning does not say why the read failed:\n%s", logs.String())
	}
	p.set(map[[2]string]int{{"online", "passed"}: 1}, nil)
	if got := publishedExitSeries(t, registry); len(got) != 12 || got["online/passed"] != 1 {
		t.Fatalf("series after recovery: %v", got)
	}
	if n := strings.Count(logs.String(), "published exit status read recovered"); n != 1 {
		t.Fatalf("recovery logged %d times, want 1:\n%s", n, logs.String())
	}
	// A new streak logs again.
	p.set(nil, errors.New("TEST ONLY second failure"))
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
