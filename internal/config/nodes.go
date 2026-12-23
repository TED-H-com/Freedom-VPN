package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// MaxRetiredNodeCAs bounds retired_ca_certificate_files: a rollover needs
// the CA being replaced, and rarely one before it.
const MaxRetiredNodeCAs = 4

// Nodes is separately provisioned because PKI lifetimes are business decisions,
// not implicit production defaults (§6.4, §21).
type Nodes struct {
	EgressProbe           *api.EgressProbe `json:"egress_probe,omitempty"`
	ProviderDirectory     string           `json:"provider_directory"`
	CACertificateFile     string           `json:"ca_certificate_file"`
	CAKeyID               string           `json:"ca_key_id"`
	CertificateSeconds    int              `json:"certificate_seconds"`
	RenewalOverlapSeconds int              `json:"renewal_overlap_seconds"`
	BootstrapSeconds      int              `json:"bootstrap_seconds"`
	InstallerSeconds      int              `json:"installer_seconds"`
	PreinstalledSeconds   int              `json:"preinstalled_seconds"`
	AuthorizationSeconds  int              `json:"authorization_seconds"`
	OnlineSeconds         int              `json:"online_seconds"`
	StuckSeconds          int              `json:"stuck_seconds"`
	ReconcileSeconds      int              `json:"reconcile_seconds"`
	FetchSeconds          int              `json:"fetch_seconds"`
	DesiredStateSeconds   int              `json:"desired_state_seconds"`
	NetBirdURL            string           `json:"netbird_url"`
	NetBirdDeployment     string           `json:"netbird_deployment"`
	NetBirdTokenFile      string           `json:"netbird_token_file"`
	DNSResolverIPv4       []string         `json:"dns_resolver_ipv4"`
	DNSResolverIPv6       []string         `json:"dns_resolver_ipv6"`
	ReleaseOrigins        []string         `json:"release_origins"`
	// RetiredCACertificateFiles are earlier node CA certificates whose node
	// certificates still authenticate and renew onto the active CA during a
	// node CA rollover. Control never issues from them.
	RetiredCACertificateFiles []string `json:"retired_ca_certificate_files,omitempty"`
}

func LoadNodes(path string) (Nodes, error) {
	c := Nodes{InstallerSeconds: 900, PreinstalledSeconds: 604800}
	if err := readJSON(path, &c, jsonFile{
		kind: "node configuration", setting: "nodes_config_file", limit: nodeJSONLimit,
		open: "node configuration required", invalid: "invalid node configuration", trailing: "invalid node configuration trailer",
	}); err != nil {
		return c, err
	}
	return c, c.Validate()
}
func (c Nodes) Validate() error {
	if c.ProviderDirectory == "" || c.CACertificateFile == "" || c.CAKeyID == "" || len(c.ReleaseOrigins) == 0 {
		return errors.New("node authority and release origins required")
	}
	if len(c.RetiredCACertificateFiles) > MaxRetiredNodeCAs {
		return errors.New("too many retired node CA certificates")
	}
	files := map[string]bool{c.CACertificateFile: true}
	for i, f := range c.RetiredCACertificateFiles {
		if f == "" {
			return &SettingError{Name: fmt.Sprintf("retired_ca_certificate_files[%d]", i), Err: errors.New("empty retired node CA certificate file")}
		}
		if files[f] {
			return &SettingError{Name: fmt.Sprintf("retired_ca_certificate_files[%d]", i), Err: errors.New("retired node CA certificate file repeats a node CA file")}
		}
		files[f] = true
	}
	// Match enrollment.NewService before opening the signing vault. Check
	// seconds directly, before any conversion to time.Duration.
	for _, lifetime := range []struct {
		name    string
		seconds int
	}{{"installer_seconds", c.InstallerSeconds}, {"preinstalled_seconds", c.PreinstalledSeconds}} {
		if lifetime.seconds < 60 || lifetime.seconds > 30*24*60*60 {
			return &SettingError{Name: lifetime.name, Err: errors.New("must be between 60 and 2592000 seconds")}
		}
	}
	for _, v := range []int{c.CertificateSeconds, c.BootstrapSeconds, c.AuthorizationSeconds, c.OnlineSeconds, c.StuckSeconds, c.ReconcileSeconds, c.FetchSeconds, c.DesiredStateSeconds} {
		if v <= 0 || v > 31536000 {
			return errors.New("invalid node duration")
		}
	}
	if c.RenewalOverlapSeconds < 0 || c.RenewalOverlapSeconds >= c.CertificateSeconds {
		return errors.New("invalid renewal overlap")
	}
	u, e := url.Parse(c.NetBirdURL)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "/api" || u.RawQuery != "" || u.Fragment != "" || c.NetBirdDeployment == "" || c.NetBirdTokenFile == "" {
		return errors.New("node NetBird settings required")
	}
	if len(c.DNSResolverIPv4)+len(c.DNSResolverIPv6) == 0 {
		return errors.New("node DNS resolvers required")
	}
	for _, ip := range c.DNSResolverIPv4 {
		a, e := netip.ParseAddr(ip)
		if e != nil || !a.Is4() {
			return errors.New("invalid node IPv4 resolver")
		}
	}
	for _, ip := range c.DNSResolverIPv6 {
		a, e := netip.ParseAddr(ip)
		if e != nil || !a.Is6() || a.Is4In6() || a.Zone() != "" {
			return errors.New("invalid node IPv6 resolver")
		}
	}
	return validateNodeEgressProbe(c.EgressProbe)
}
