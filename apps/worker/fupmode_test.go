package worker

import (
	"context"
	"log/slog"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	"github.com/TED-H-com/Freedom-VPN/internal/policies/policiestest"
)

func TestWorkerExportsTheLoadedFUPMode(t *testing.T) {
	for _, tc := range []struct{ file, want string }{
		{"", fup.ModeOverrideNone},
		{"shadow", "shadow"},
		{"enforce", "enforce"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			pCfg := policiestest.New(t).Policies
			pCfg.FUPMode = tc.file
			registry := prometheus.NewRegistry()
			if _, err := NewPoliciesDomain(&pCfg, nil).Build(context.Background(), Dependencies{Config: config.Defaults(), Metrics: registry, Logger: slog.New(slog.DiscardHandler)}); err != nil {
				t.Fatal(err)
			}
			families, err := registry.Gather()
			if err != nil {
				t.Fatal(err)
			}
			loaded := []string{}
			for _, family := range families {
				if family.GetName() != fup.ModeOverrideMetric {
					continue
				}
				for _, metric := range family.GetMetric() {
					labels := map[string]string{}
					for _, label := range metric.GetLabel() {
						labels[label.GetName()] = label.GetValue()
					}
					if labels["engine"] != "policies" {
						t.Fatalf("labels %v", labels)
					}
					if metric.GetGauge().GetValue() == 1 {
						loaded = append(loaded, labels["mode"])
					}
				}
			}
			if len(loaded) != 1 || loaded[0] != tc.want {
				t.Fatalf("loaded %v, want %s", loaded, tc.want)
			}
		})
	}
}

func TestWorkerFUPModeBuildWithoutRegistry(t *testing.T) {
	pCfg := policiestest.New(t).Policies
	pCfg.FUPMode = "shadow"
	if _, err := NewPoliciesDomain(&pCfg, nil).Build(context.Background(), Dependencies{Config: config.Defaults(), Logger: slog.New(slog.DiscardHandler)}); err != nil {
		t.Fatal(err)
	}
}
