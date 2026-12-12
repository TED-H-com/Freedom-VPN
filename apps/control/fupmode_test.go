package control

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	"github.com/TED-H-com/Freedom-VPN/internal/policies/policiestest"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
)

type unusedSigner struct{}

func (unusedSigner) Sign(envelope.Purpose, any) (envelope.Envelope, error) {
	return envelope.Envelope{}, errors.New("TEST ONLY: not used")
}

// fupModeValues gathers the loaded mode for each engine label.
func fupModeValues(t *testing.T, registry *prometheus.Registry) map[string]string {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	loaded := map[string]string{}
	for _, family := range families {
		if family.GetName() != fup.ModeOverrideMetric {
			continue
		}
		for _, metric := range family.GetMetric() {
			if metric.GetGauge().GetValue() != 1 {
				continue
			}
			var engine, mode string
			for _, label := range metric.GetLabel() {
				switch label.GetName() {
				case "engine":
					engine = label.GetValue()
				case "mode":
					mode = label.GetValue()
				}
			}
			if _, dup := loaded[engine]; dup {
				t.Fatalf("engine %s reports more than one loaded mode", engine)
			}
			loaded[engine] = mode
		}
	}
	return loaded
}

func TestControlExportsTheLoadedFUPModeForBothEngines(t *testing.T) {
	for _, tc := range []struct{ file, want string }{
		{"", fup.ModeOverrideNone},
		{"shadow", "shadow"},
		{"enforce", "enforce"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			pCfg := policiestest.New(t).Policies
			pCfg.FUPMode = tc.file
			uCfg := config.UsageConfig{SigningConfigFile: "TEST ONLY unused", RawUsageRetentionDays: 90, RollupRetentionMonths: 24, AuditRetentionDays: 365, ProjectionBatchSize: 256}
			registry := prometheus.NewRegistry()
			d := Dependencies{Config: config.Defaults(), Metrics: registry, Logger: slog.New(slog.DiscardHandler)}
			for _, domain := range []Domain{NewPoliciesDomain(&pCfg), NewUsageDomain(&uCfg, &pCfg, unusedSigner{})} {
				if _, err := domain.Build(context.Background(), d); err != nil {
					t.Fatalf("%s: %v", domain.Name, err)
				}
			}
			got := fupModeValues(t, registry)
			if len(got) != 2 || got["policies"] != tc.want || got["usage"] != tc.want {
				t.Fatalf("loaded modes %v, want %s for policies and usage", got, tc.want)
			}
		})
	}
}

func TestControlFUPModeBuildWithoutRegistry(t *testing.T) {
	pCfg := policiestest.New(t).Policies
	pCfg.FUPMode = "shadow"
	uCfg := config.UsageConfig{SigningConfigFile: "TEST ONLY unused", RawUsageRetentionDays: 90, RollupRetentionMonths: 24, AuditRetentionDays: 365, ProjectionBatchSize: 256}
	d := Dependencies{Config: config.Defaults(), Logger: slog.New(slog.DiscardHandler)}
	for _, domain := range []Domain{NewPoliciesDomain(&pCfg), NewUsageDomain(&uCfg, &pCfg, unusedSigner{})} {
		if _, err := domain.Build(context.Background(), d); err != nil {
			t.Fatalf("%s: %v", domain.Name, err)
		}
	}
}
