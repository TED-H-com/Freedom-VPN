// Package preflight validates local deployment inputs shared by control and worker.
package preflight

import (
	"context"
	"errors"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"time"
)

// Database rejects malformed DSNs and connections without verified remote TLS.
func Database(c config.Config) error {
	dsn, err := config.ReadSecret(c.DatabaseURLFile)
	if err != nil {
		return &config.SettingError{Name: "database_url_file", Err: errors.New("invalid or unverified database connection settings")}
	}
	if unsafe, err := db.UnverifiedNetworkTransport(dsn); err != nil || unsafe {
		return &config.SettingError{Name: "database_url_file", Err: errors.New("invalid or unverified database connection settings")}
	}
	return nil
}

// Domains validates credentials and returns the configured billing mode.
// The deadline also covers a signing vault locked by a maintenance process.
func Domains(c config.Config) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bad := func(key string) (bool, error) {
		return false, &config.SettingError{Name: key, Err: errors.New("local deployment check failed")}
	}
	members, err := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer)
	if err != nil {
		return false, err
	}
	if _, _, err := membersruntime.LoadBillingCredentials(members); err != nil {
		return bad("members_config_file")
	}
	if _, err := netbird.TokenFile(members.NetBirdTokenFile).Token(ctx); err != nil {
		return bad("members_config_file")
	}
	nodes, err := config.LoadNodes(c.NodesConfigFile)
	if err != nil {
		return bad("nodes_config_file")
	}
	if _, err := netbird.TokenFile(nodes.NetBirdTokenFile).Token(ctx); err != nil {
		return bad("nodes_config_file")
	}
	if _, err := config.LoadDNS(c.DNSConfigFile); err != nil {
		return bad("dns_config_file")
	}
	usage, err := config.LoadUsage(c.UsageConfigFile)
	if err != nil {
		return bad("usage_config_file")
	}
	if _, err := signing.OpenFileProviderContext(ctx, nodes.ProviderDirectory); err != nil {
		return bad("nodes_config_file")
	}
	if usage.SigningConfigFile != nodes.ProviderDirectory {
		if _, err := signing.OpenFileProviderContext(ctx, usage.SigningConfigFile); err != nil {
			return bad("usage_config_file")
		}
	}
	if err := config.ValidateUsageCentralBounds(c); err != nil {
		return false, err
	}
	if _, err := config.LoadPolicies(c.PoliciesConfigFile); err != nil {
		return bad("policies_config_file")
	}
	if err := config.ValidatePoliciesCentralBounds(c); err != nil {
		return false, err
	}
	return *members.LiveMode, nil
}
