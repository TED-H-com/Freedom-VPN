// Package preflight validates local deployment inputs shared by control and worker.
package preflight

import (
	"context"
	"errors"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
)

// Database rejects malformed DSNs and connections without verified remote TLS.
func Database(c config.Config) startcheck.Result {
	return startcheck.Run("database_url_file", func() error {
		dsn, err := config.ReadSecretSetting("database_url_file", c.DatabaseURLFile)
		if err != nil {
			return err
		}
		unsafe, err := db.UnverifiedNetworkTransport(dsn)
		if err != nil {
			return err
		}
		if unsafe {
			return errors.New(db.UnverifiedTransportWarning)
		}
		return nil
	})
}

// Domains checks each file independently. The same deadline covers both vault
// locks. Control also constructs its usage handler with the checked provider.
func Domains(ctx context.Context, c config.Config, checkUsage func(config.UsageConfig, config.PoliciesConfig, *signing.FileProvider) error) []startcheck.Result {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var live *bool
	members := startcheck.Run("members_config_file", func() error {
		m, err := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer)
		if err != nil {
			return err
		}
		if err := membersruntime.CheckFiles(m); err != nil {
			return err
		}
		live = m.LiveMode
		return nil
	})
	members.BillingLive = live
	var policies config.PoliciesConfig
	return []startcheck.Result{
		members,
		startcheck.Run("dns_config_file", func() error { _, err := config.LoadDNS(c.DNSConfigFile); return err }),
		startcheck.Run("nodes_config_file", func() error {
			n, err := config.LoadNodes(c.NodesConfigFile)
			if err != nil {
				return err
			}
			return httpwire.CheckFiles(ctx, n)
		}),
		startcheck.Run("policies_config_file", func() error {
			if err := config.ValidatePoliciesCentralBounds(c); err != nil {
				return err
			}
			p, err := config.LoadPolicies(c.PoliciesConfigFile)
			if err == nil {
				policies = p
			}
			return err
		}),
		startcheck.Run("usage_config_file", func() error {
			if err := config.ValidateUsageCentralBounds(c); err != nil {
				return err
			}
			u, err := config.LoadUsage(c.UsageConfigFile)
			if err != nil {
				return err
			}
			provider, err := signing.OpenFileProviderContext(ctx, u.SigningConfigFile)
			if err != nil {
				return &config.SettingError{Name: "signing_config_file", Err: err}
			}
			if checkUsage != nil {
				return checkUsage(u, policies, provider)
			}
			return nil
		}),
	}
}
