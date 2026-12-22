package control

import (
	"context"
	"crypto/x509"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
)

// CheckConfig performs local deployment checks, without dialing a provider,
// migrating the database or opening listeners. It returns the billing mode.
func CheckConfig(c config.Config) (bool, error) {
	bad := func(key string) (bool, error) {
		return false, &config.SettingError{Name: key, Err: errors.New("local deployment check failed")}
	}
	if err := c.ValidateControl(); err != nil {
		return false, err
	}
	for _, values := range [][]string{c.MFAAMR, c.MFAACR} {
		for _, v := range values {
			if strings.TrimSpace(v) == "" {
				return bad("mfa_amr/mfa_acr")
			}
		}
	}
	if c.OIDCSecretFile != "" {
		if _, err := config.ReadSecret(c.OIDCSecretFile); err != nil {
			return bad("oidc_secret_file")
		}
	}
	dsn, err := config.ReadSecret(c.DatabaseURLFile)
	if err != nil {
		return bad("database_url_file")
	}
	if unsafe, err := db.UnverifiedNetworkTransport(dsn); err != nil || unsafe {
		return bad("database_url_file")
	}
	identity, err := loadServerIdentity(c.TLSCertificateFile, c.TLSKeyFile)
	if err != nil {
		return bad("tls_certificate_file/tls_key_file")
	}
	now := time.Now()
	for _, raw := range identity.certificate().Certificate {
		cert, err := x509.ParseCertificate(raw)
		if err != nil || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
			return bad("tls_certificate_file")
		}
	}
	data, err := os.ReadFile(c.AgentCAFile)
	if err != nil {
		return bad("agent_ca_file")
	}
	roots, err := parseAgentCA(data)
	if err != nil {
		return bad("agent_ca_file")
	}
	if !hasCurrentAgentCA(roots, now) {
		return bad("agent_ca_file")
	}
	members, err := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer)
	if err != nil {
		return false, err
	}
	if _, _, err := membersruntime.LoadBillingCredentials(members); err != nil {
		return bad("members_config_file")
	}
	if _, err := netbird.TokenFile(members.NetBirdTokenFile).Token(context.Background()); err != nil {
		return bad("members_config_file")
	}
	if _, err := config.LoadNodes(c.NodesConfigFile); err != nil {
		return bad("nodes_config_file")
	}
	if _, err := config.LoadDNS(c.DNSConfigFile); err != nil {
		return bad("dns_config_file")
	}
	if _, err := config.LoadUsage(c.UsageConfigFile); err != nil {
		return bad("usage_config_file")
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
