package fup

import (
	"errors"

	"github.com/prometheus/client_golang/prometheus"
)

// ModeOverrideMetric is the gauge control and the worker export for the
// fup_mode override their engine holds. Both copy policies.json's fup_mode
// into the engine at construction, so the value changes only on a restart.
const ModeOverrideMetric = "fvpn_fup_mode_override"

// ModeOverrideNone is the label value when no override is loaded and the
// active fair_use revision's mode governs.
const ModeOverrideNone = "none"

var modeOverrideValues = []string{ModeOverrideNone, "shadow", "enforce"}

type modeOverrideCollector struct {
	engine *Engine
	desc   *prometheus.Desc
}

// ModeOverrideLabel returns the label value for engine's override.
func ModeOverrideLabel(engine *Engine) string {
	if mode := engine.ModeOverride(); mode != "" {
		return mode
	}
	return ModeOverrideNone
}

// RegisterModeOverride exports engine's override as one series per possible
// value: 1 for the loaded one and 0 for the others. name labels the engine
// (control builds one for policies and one for usage). It reads the engine at
// each scrape, so the series shows what the running engine holds.
func RegisterModeOverride(registry prometheus.Registerer, engine *Engine, name string) error {
	if registry == nil || engine == nil || name == "" {
		return errors.New("fup: mode override metric needs a registry, an engine and its name")
	}
	return registry.Register(&modeOverrideCollector{
		engine: engine,
		desc: prometheus.NewDesc(ModeOverrideMetric,
			"Fair-use mode override this service loaded from policies.json at startup: 1 for the loaded value, 0 otherwise. none means the active fair_use revision's mode governs; a future effective_at still forces shadow.",
			[]string{"mode"}, prometheus.Labels{"engine": name}),
	})
}

func (c *modeOverrideCollector) Describe(ch chan<- *prometheus.Desc) { ch <- c.desc }

func (c *modeOverrideCollector) Collect(ch chan<- prometheus.Metric) {
	loaded := ModeOverrideLabel(c.engine)
	for _, mode := range modeOverrideValues {
		value := 0.0
		if mode == loaded {
			value = 1
		}
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, value, mode)
	}
}
