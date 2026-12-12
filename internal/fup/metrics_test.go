package fup

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// modeOverrideSeries gathers the gauge as engine label to mode to value.
func modeOverrideSeries(t *testing.T, registry *prometheus.Registry) map[string]map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]float64{}
	for _, family := range families {
		if family.GetName() != ModeOverrideMetric {
			continue
		}
		if family.GetHelp() == "" {
			t.Fatal("mode override gauge has no help text")
		}
		for _, metric := range family.GetMetric() {
			labels := map[string]string{}
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			if len(labels) != 2 || labels["engine"] == "" || labels["mode"] == "" {
				t.Fatalf("unexpected labels %v", labels)
			}
			if out[labels["engine"]] == nil {
				out[labels["engine"]] = map[string]float64{}
			}
			out[labels["engine"]][labels["mode"]] = metric.GetGauge().GetValue()
		}
	}
	return out
}

func TestModeOverrideMetricFollowsTheEngine(t *testing.T) {
	registry := prometheus.NewRegistry()
	engine := NewEngine(nil, nil, nil, nil)
	if err := RegisterModeOverride(registry, engine, "policies"); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ set, want string }{
		{"", ModeOverrideNone},
		{"shadow", "shadow"},
		{"enforce", "enforce"},
		{"", ModeOverrideNone},
	} {
		engine.SetModeOverride(step.set)
		if got := engine.ModeOverride(); got != step.set {
			t.Fatalf("ModeOverride() = %q after SetModeOverride(%q)", got, step.set)
		}
		series := modeOverrideSeries(t, registry)["policies"]
		if len(series) != 3 {
			t.Fatalf("series %v, want none, shadow and enforce", series)
		}
		for mode, value := range series {
			want := 0.0
			if mode == step.want {
				want = 1
			}
			if value != want {
				t.Fatalf("after %q: mode %s = %v, want %v (%v)", step.set, mode, value, want, series)
			}
		}
	}
}

func TestModeOverrideMetricLabelsEachEngine(t *testing.T) {
	registry := prometheus.NewRegistry()
	policies, usage := NewEngine(nil, nil, nil, nil), NewEngine(nil, nil, nil, nil)
	policies.SetModeOverride("enforce")
	usage.SetModeOverride("shadow")
	if err := RegisterModeOverride(registry, policies, "policies"); err != nil {
		t.Fatal(err)
	}
	if err := RegisterModeOverride(registry, usage, "usage"); err != nil {
		t.Fatal(err)
	}
	series := modeOverrideSeries(t, registry)
	if series["policies"]["enforce"] != 1 || series["usage"]["shadow"] != 1 || series["policies"]["shadow"] != 0 || series["usage"]["enforce"] != 0 {
		t.Fatalf("series %v", series)
	}
	if err := RegisterModeOverride(registry, usage, "usage"); err == nil {
		t.Fatal("a second registration under the same engine name was accepted")
	}
}

func TestModeOverrideMetricRefusesMissingInputs(t *testing.T) {
	engine := NewEngine(nil, nil, nil, nil)
	for name, call := range map[string]func() error{
		"registry": func() error { return RegisterModeOverride(nil, engine, "policies") },
		"engine":   func() error { return RegisterModeOverride(prometheus.NewRegistry(), nil, "policies") },
		"name":     func() error { return RegisterModeOverride(prometheus.NewRegistry(), engine, "") },
	} {
		if call() == nil {
			t.Fatalf("missing %s was accepted", name)
		}
	}
}
