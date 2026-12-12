package config

import "testing"

func validNodes() Nodes {
	return Nodes{
		ProviderDirectory: "/var/lib/fvpn/vault", CACertificateFile: "/etc/fvpn/node-ca-2.pem", CAKeyID: "TEST ONLY key",
		CertificateSeconds: 86400, RenewalOverlapSeconds: 300, BootstrapSeconds: 60, InstallerSeconds: 900,
		PreinstalledSeconds: 604800, AuthorizationSeconds: 300, OnlineSeconds: 180, StuckSeconds: 600,
		ReconcileSeconds: 1, FetchSeconds: 10, DesiredStateSeconds: 600,
		NetBirdURL: "https://netbird.example.com/api", NetBirdDeployment: "TEST ONLY", NetBirdTokenFile: "/etc/fvpn/netbird.token",
		DNSResolverIPv4: []string{"100.64.0.53"}, ReleaseOrigins: []string{"https://releases.example.com"},
	}
}

func TestNodesRetiredCACertificateFiles(t *testing.T) {
	for _, tc := range []struct {
		name    string
		retired []string
		valid   bool
	}{
		{"none", nil, true},
		{"one", []string{"/etc/fvpn/node-ca-1.pem"}, true},
		{"maximum", []string{"/a.pem", "/b.pem", "/c.pem", "/d.pem"}, true},
		{"too many", []string{"/a.pem", "/b.pem", "/c.pem", "/d.pem", "/e.pem"}, false},
		{"empty path", []string{""}, false},
		{"duplicate", []string{"/etc/fvpn/node-ca-1.pem", "/etc/fvpn/node-ca-1.pem"}, false},
		{"active file", []string{"/etc/fvpn/node-ca-2.pem"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := validNodes()
			c.RetiredCACertificateFiles = tc.retired
			if err := c.Validate(); (err == nil) != tc.valid {
				t.Fatalf("valid=%t err=%v", tc.valid, err)
			}
		})
	}
}
