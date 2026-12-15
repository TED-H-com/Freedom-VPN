package worker

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func registeredNodeSeries(t *testing.T, registry *prometheus.Registry) (status, health, checks map[string]float64) {
	t.Helper()
	return gaugeSeries(t, registry, "fvpn_worker_registered_nodes", "control_status", "safety_status"),
		gaugeSeries(t, registry, "fvpn_worker_registered_nodes_data_health", "data_health"),
		gaugeSeries(t, registry, "fvpn_worker_registered_node_checks", "check", "status")
}

// The label values are every value the contract allows, read from the
// generated API code, so a new check name, check status or data health cannot
// go uncounted.
func TestRegisteredNodes_LabelsAreEveryContractValue(t *testing.T) {
	src, err := os.ReadFile("../../pkg/api/api.gen.go")
	if err != nil {
		t.Fatal(err)
	}
	values := func(typ string) []string {
		var out []string
		for _, m := range regexp.MustCompile(`(?m)^\t`+typ+`\w+\s+`+typ+` = "([a-z_]+)"$`).FindAllStringSubmatch(string(src), -1) {
			out = append(out, m[1])
		}
		slices.Sort(out)
		return out
	}
	for typ, have := range map[string][]string{"NodeCheckName": nodeCheckNames, "HealthCheckStatus": nodeCheckStatuses, "DataHealth": nodeDataHealths, "ControlStatus": nodeControlStatuses, "SafetyStatus": nodeSafetyStatuses} {
		want := values(typ)
		got := slices.Sorted(slices.Values(have))
		if len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("%s labels = %v, the contract allows %v", typ, got, want)
		}
	}
}

func TestRegisteredNodes_ExportsEverySeries(t *testing.T) {
	registry := prometheus.NewRegistry()
	r, err := newRegisteredNodes(registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	if status, health, checks := registeredNodeSeries(t, registry); len(status)+len(health)+len(checks) != 0 {
		t.Fatalf("series before the first read: %v %v %v", status, health, checks)
	}
	r.set(registeredNodeCounts{
		status: map[[2]string]int{{"online", "passed"}: 2, {"offline", "unknown"}: 1},
		health: map[string]int{"healthy": 2, "unknown": 1},
		checks: map[[2]string]int{{"tunnel_probe", "passed"}: 1, {"tunnel_probe", "failed"}: 1, {"internet_only", "passed"}: 2},
	}, nil)
	status, health, checks := registeredNodeSeries(t, registry)
	if len(status) != 12 || len(health) != 4 || len(checks) != 30 {
		t.Fatalf("series = %d, %d, %d, want 12, 4 and 30: %v %v %v", len(status), len(health), len(checks), status, health, checks)
	}
	for key, value := range status {
		if want := map[string]float64{"online/passed": 2, "offline/unknown": 1}[key]; value != want {
			t.Errorf("status %s = %v, want %v", key, value, want)
		}
	}
	for key, value := range health {
		if want := map[string]float64{"healthy": 2, "unknown": 1}[key]; value != want {
			t.Errorf("data health %s = %v, want %v", key, value, want)
		}
	}
	for key, value := range checks {
		if want := map[string]float64{"tunnel_probe/passed": 1, "tunnel_probe/failed": 1, "internet_only/passed": 2}[key]; value != want {
			t.Errorf("check %s = %v, want %v", key, value, want)
		}
	}
	// A later read replaces the counts; a series that emptied reads 0.
	r.set(registeredNodeCounts{status: map[[2]string]int{{"stale", "passed"}: 1}, health: map[string]int{"failed": 1}, checks: map[[2]string]int{{"dns_policy", "not_run"}: 1}}, nil)
	status, health, checks = registeredNodeSeries(t, registry)
	if status["online/passed"] != 0 || status["stale/passed"] != 1 || health["healthy"] != 0 || health["failed"] != 1 ||
		checks["tunnel_probe/failed"] != 0 || checks["dns_policy/not_run"] != 1 || len(status) != 12 || len(health) != 4 || len(checks) != 30 {
		t.Fatalf("after a second read: %v %v %v", status, health, checks)
	}
	if _, err := newRegisteredNodes(registry, nil); err == nil {
		t.Fatal("a second registration on the same registry succeeded")
	}
}

func TestRegisteredNodes_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	registry := prometheus.NewRegistry()
	var logs bytes.Buffer
	r, err := newRegisteredNodes(registry, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	one := registeredNodeCounts{status: map[[2]string]int{{"online", "passed"}: 1}, health: map[string]int{"healthy": 1}, checks: map[[2]string]int{{"lease", "passed"}: 1}}
	r.set(one, nil)
	for range 3 {
		r.set(registeredNodeCounts{}, errors.New("TEST ONLY read failure"))
		if status, health, checks := registeredNodeSeries(t, registry); len(status)+len(health)+len(checks) != 0 {
			t.Fatalf("a failed read kept series: %v %v %v", status, health, checks)
		}
	}
	if n := strings.Count(logs.String(), "REGISTERED_NODES_READ_FAILED"); n != 1 {
		t.Fatalf("a failing streak logged %d warnings, want 1:\n%s", n, logs.String())
	}
	if strings.Contains(logs.String(), "TEST ONLY read failure") {
		t.Fatalf("the warning carries the database error:\n%s", logs.String())
	}
	r.set(one, nil)
	if status, health, checks := registeredNodeSeries(t, registry); len(status) != 12 || status["online/passed"] != 1 || len(health) != 4 || len(checks) != 30 || checks["lease/passed"] != 1 {
		t.Fatalf("series after recovery: %v %v %v", status, health, checks)
	}
	if n := strings.Count(logs.String(), "registered node read recovered"); n != 1 {
		t.Fatalf("recovery logged %d times, want 1:\n%s", n, logs.String())
	}
	r.set(registeredNodeCounts{}, errors.New("TEST ONLY second failure"))
	if n := strings.Count(logs.String(), "REGISTERED_NODES_READ_FAILED"); n != 2 {
		t.Fatalf("a second streak logged %d warnings in all, want 2:\n%s", n, logs.String())
	}
}
