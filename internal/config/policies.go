// Package config centralizes bounded startup parameters. Durations use seconds.
package config

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
)

// PoliciesConfig holds explicit bounded configuration for policy activation and the
// Fair-Use worker (§11, §14.5, D-045). There are no compiled-in business defaults.
type PoliciesConfig struct {
	// FUPMode optionally overrides the active fair_use policy revision's mode.
	// Valid values are "" (use active policy revision mode), "shadow", or "enforce".
	FUPMode            string `json:"fup_mode"`
	FUPSweepSeconds    int    `json:"fup_sweep_seconds"`
	FUPBatchSize       int    `json:"fup_batch_size"`
	DNSUpstreamProfile string `json:"dns_upstream_profile"`
}

// LoadPolicies loads a strict JSON configuration file and validates all fields.
// No environment variables or compiled defaults are used; missing or invalid files/fields
// return a SettingError naming the offending setting.
func LoadPolicies(path string) (PoliciesConfig, error) {
	var c PoliciesConfig
	if strings.TrimSpace(path) == "" {
		return PoliciesConfig{}, &SettingError{Name: "policies_config_file", Err: errors.New("policies configuration file required")}
	}
	if err := readJSON(path, &c, jsonFile{
		kind: "policies configuration", setting: "policies_config_file", limit: jsonLimit,
		open: "cannot open policies configuration", invalid: "invalid policies configuration file", trailing: "trailing policies configuration data",
	}); err != nil {
		return PoliciesConfig{}, &SettingError{Name: "policies_config_file", Err: err}
	}
	if err := c.Validate(); err != nil {
		return PoliciesConfig{}, &SettingError{Name: "policies_config_file", Err: err}
	}
	return c, nil
}

// ValidatePoliciesCentralBounds checks the central Config bounds required by the
// policies domain in addition to loading policies_config_file.
func ValidatePoliciesCentralBounds(c Config) error {
	if c.IdempotencySeconds <= 0 || c.IdempotencySeconds > 1<<30 {
		return &SettingError{Name: "idempotency_seconds", Err: errors.New("invalid positive bound: idempotency_seconds")}
	}
	if c.BrowserBodyBytes <= 0 || c.BrowserBodyBytes > 1<<30 {
		return &SettingError{Name: "browser_body_bytes", Err: errors.New("invalid positive bound: browser_body_bytes")}
	}
	if c.WorkerLeaseSeconds <= 0 || c.WorkerLeaseSeconds > 86400 {
		return &SettingError{Name: "worker_lease_seconds", Err: errors.New("invalid positive bound: worker_lease_seconds")}
	}
	if c.WorkerJobSeconds <= 0 || c.WorkerJobSeconds >= c.WorkerLeaseSeconds {
		return &SettingError{Name: "worker_job_seconds", Err: errors.New("invalid bound: worker_job_seconds")}
	}
	if c.WorkerPollSeconds <= 0 || c.WorkerPollSeconds > 1<<30 {
		return &SettingError{Name: "worker_poll_seconds", Err: errors.New("invalid positive bound: worker_poll_seconds")}
	}
	if c.WorkerAttempts <= 0 || c.WorkerAttempts > 1<<30 {
		return &SettingError{Name: "worker_attempts", Err: errors.New("invalid positive bound: worker_attempts")}
	}
	return nil
}

// Validate checks bounds and allowed enum values, returning a SettingError on failure.
func (c PoliciesConfig) Validate() error {
	switch c.FUPMode {
	case "", "shadow", "enforce":
	default:
		return &SettingError{Name: "fup_mode", Err: errors.New("invalid fup_mode: must be empty, shadow, or enforce")}
	}
	if c.FUPSweepSeconds <= 0 || c.FUPSweepSeconds > 86400 {
		return &SettingError{Name: "fup_sweep_seconds", Err: errors.New("invalid positive bound: fup_sweep_seconds")}
	}
	if c.FUPBatchSize <= 0 || c.FUPBatchSize > 10000 {
		return &SettingError{Name: "fup_batch_size", Err: errors.New("invalid positive bound: fup_batch_size")}
	}
	if strings.TrimSpace(c.DNSUpstreamProfile) == "" {
		return &SettingError{Name: "dns_upstream_profile", Err: errors.New("dns_upstream_profile required")}
	}
	return nil
}

// Effective returns a redacted map of effective settings.
func (c PoliciesConfig) Effective() map[string]any {
	b, _ := json.Marshal(c)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func (c PoliciesConfig) String() string       { return "[REDACTED policies configuration]" }
func (c PoliciesConfig) LogValue() slog.Value { return slog.StringValue(c.String()) }
