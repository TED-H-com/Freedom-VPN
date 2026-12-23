package control

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/nodestest"
	"github.com/TED-H-com/Freedom-VPN/internal/policies/policiestest"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
)

// checkConfigFixture is a control configuration whose every file exists and
// loads. All values are TEST ONLY; example.com hosts are never contacted.
func checkConfigFixture(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	c := config.Defaults()
	c.PublicOrigin = "https://vpn.example.com"
	c.OIDCIssuer = "https://id.example.com"
	c.OIDCClientID = "TEST ONLY client"
	c.AdminClaim, c.AdminValue = "groups", "TEST ONLY admins"
	c.MFAAMR = []string{"otp"}
	c.DatabaseURLFile = write("database-url", []byte("postgres://TEST-ONLY-database-secret@db.example.com/fvpn?sslmode=verify-full"))
	ca := newReloadTestCA(t)
	c.TLSCertificateFile, c.TLSKeyFile = writeReloadPair(t, dir, ca.issue(2, time.Now().Add(24*time.Hour), false))
	c.AgentCAFile = write("agent-ca.pem", agentPEM(newAgentTestCA(t, 3, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))))
	c.MembersConfigFile = writeMembersConfig(t, "https://netbird.example.com/api")
	c.DNSConfigFile = write("dns.json", []byte(`{"upstreams":["192.0.2.53:53"]}`))
	c.NodesConfigFile = nodestest.New(t, nodestest.NetBird{URL: "https://netbird.example.com/api"}).Path
	c.PoliciesConfigFile = policiestest.New(t).Path
	c.UsageConfigFile = usagetest.New(t).Path
	return c
}

func checkLines(t *testing.T, results []startcheck.Result) (string, int) {
	t.Helper()
	var out bytes.Buffer
	failed, err := startcheck.Write(&out, "fvpn-control", results, CheckNotReached)
	if err != nil {
		t.Fatal(err)
	}
	return out.String(), failed
}

// TestAPI01_ControlCheckConfigPassesACompleteConfiguration runs every check
// control's startup makes on its files against a configuration that has them
// all, and reads one line per setting with nothing secret printed.
func TestAPI01_ControlCheckConfigPassesACompleteConfiguration(t *testing.T) {
	c := checkConfigFixture(t)
	out, failed := checkLines(t, CheckConfig(context.Background(), c))
	want := strings.Join([]string{
		"fvpn-control configuration check",
		"ok    control settings",
		"ok    database_url_file",
		"skip  oidc_secret_file: not set; control signs in to the identity provider without a client secret",
		"ok    tls_certificate_file and tls_key_file",
		"ok    agent_ca_file",
		"ok    metrics_address",
		"ok    members_config_file",
		"ok    dns_config_file",
		"ok    nodes_config_file",
		"ok    policies_config_file",
		"ok    usage_config_file",
		"All 10 checks passed.",
		CheckNotReached,
	}, "\n") + "\n"
	if failed != 0 || out != want {
		t.Fatalf("failed = %d, output:\n%s\nwant:\n%s", failed, out, want)
	}
	for _, secret := range []string{"TEST-ONLY-database-secret", "synthetic"} {
		if strings.Contains(out, secret) {
			t.Fatalf("output prints %q:\n%s", secret, out)
		}
	}
}

// TestAPI01_ControlCheckConfigNamesEachFailingSetting breaks one file at a
// time. Each break fails only its own line, with the setting inside the file
// named, and every other line still passes.
func TestAPI01_ControlCheckConfigNamesEachFailingSetting(t *testing.T) {
	replace := func(t *testing.T, path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	members := func(t *testing.T, c config.Config) config.Members {
		t.Helper()
		m, err := config.LoadMembers(c.MembersConfigFile)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	nodes := func(t *testing.T, c config.Config) config.Nodes {
		t.Helper()
		n, err := config.LoadNodes(c.NodesConfigFile)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, tc := range []struct {
		name, setting, detail string
		breakIt               func(*testing.T, *config.Config)
	}{
		{"empty database URL file", "database_url_file", "empty secret file", func(t *testing.T, c *config.Config) { replace(t, c.DatabaseURLFile, []byte(" \n")) }},
		{"missing OIDC secret file", "oidc_secret_file", "cannot read secret file", func(_ *testing.T, c *config.Config) {
			c.OIDCSecretFile = filepath.Join(filepath.Dir(c.DatabaseURLFile), "absent")
		}},
		{"key from another pair", "tls_certificate_file and tls_key_file", "cannot load server TLS identity", func(t *testing.T, c *config.Config) {
			replace(t, c.TLSKeyFile, newReloadTestCA(t).issue(9, time.Now().Add(time.Hour), false).key)
		}},
		{"agent CA not PEM", "agent_ca_file", "invalid agent CA", func(t *testing.T, c *config.Config) { replace(t, c.AgentCAFile, []byte("not a certificate")) }},
		{"metrics on every interface", "metrics_address", metricsAddressReason, func(_ *testing.T, c *config.Config) { c.MetricsAddress = "0.0.0.0:9091" }},
		{"metrics on a host name", "metrics_address", metricsAddressReason, func(_ *testing.T, c *config.Config) { c.MetricsAddress = "localhost:9091" }},
		{"members file absent", "members_config_file", "cannot open member configuration", func(_ *testing.T, c *config.Config) {
			c.MembersConfigFile = filepath.Join(filepath.Dir(c.DatabaseURLFile), "absent.json")
		}},
		{"payment key empty", "members_config_file", "api_key_file: must be a readable file", func(t *testing.T, c *config.Config) { replace(t, members(t, *c).APIKeyFile, nil) }},
		{"webhook secret too long", "members_config_file", "webhook_secret_files[0]: must be a readable file", func(t *testing.T, c *config.Config) {
			replace(t, members(t, *c).WebhookSecretFiles[0], bytes.Repeat([]byte("x"), 4097))
		}},
		{"billing vault key short", "members_config_file", "vault_key_files: billing payload encryption failed: each key must be 32 bytes", func(t *testing.T, c *config.Config) {
			for _, path := range members(t, *c).VaultKeyFiles {
				replace(t, path, make([]byte, 31))
			}
		}},
		{"member NetBird token gone", "members_config_file", "netbird_token_file: cannot read NetBird token: the file does not exist", func(t *testing.T, c *config.Config) {
			if err := os.Remove(members(t, *c).NetBirdTokenFile); err != nil {
				t.Fatal(err)
			}
		}},
		{"missing DNS file", "dns_config_file", "cannot open dns configuration", func(_ *testing.T, c *config.Config) { c.DNSConfigFile = "" }},
		{"expired server certificate", "tls_certificate_file and tls_key_file", "expired", func(t *testing.T, c *config.Config) {
			c.TLSCertificateFile, c.TLSKeyFile = writeReloadPair(t, t.TempDir(), newReloadTestCA(t).issue(4, time.Now().Add(-time.Minute), false))
		}},
		{"expired agent CA", "agent_ca_file", "no currently valid agent CA", func(t *testing.T, c *config.Config) {
			replace(t, c.AgentCAFile, agentPEM(newAgentTestCA(t, 5, time.Now().Add(-time.Hour), time.Now().Add(-time.Minute))))
		}},
		{"node CA from another key", "nodes_config_file", "ca_key_id: pki: CA key mismatch", func(t *testing.T, c *config.Config) {
			other := nodestest.New(t, nodestest.NetBird{URL: "https://netbird.example.com/api"}).Nodes
			raw, err := os.ReadFile(other.CACertificateFile)
			if err != nil {
				t.Fatal(err)
			}
			replace(t, nodes(t, *c).CACertificateFile, raw)
		}},
		{"node vault gone", "nodes_config_file", "provider_directory:", func(t *testing.T, c *config.Config) {
			if err := os.RemoveAll(nodes(t, *c).ProviderDirectory); err != nil {
				t.Fatal(err)
			}
		}},
		{"node NetBird token empty", "nodes_config_file", "netbird_token_file: cannot read NetBird token: it is empty", func(t *testing.T, c *config.Config) { replace(t, nodes(t, *c).NetBirdTokenFile, nil) }},
		// The adapter refuses a token file others can read on every call, so
		// the start check refuses it too instead of passing it.
		{"node NetBird token readable by others", "nodes_config_file", "netbird_token_file: cannot read NetBird token: its group or other users have access (mode 0644); give it mode 0600", func(t *testing.T, c *config.Config) {
			if err := os.Chmod(nodes(t, *c).NetBirdTokenFile, 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"policies file absent", "policies_config_file", "cannot open policies configuration", func(_ *testing.T, c *config.Config) {
			c.PoliciesConfigFile = filepath.Join(filepath.Dir(c.DatabaseURLFile), "absent.json")
		}},
		{"usage signing vault gone", "usage_config_file", "signing_config_file:", func(t *testing.T, c *config.Config) {
			u, err := config.LoadUsage(c.UsageConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(u.SigningConfigFile); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := checkConfigFixture(t)
			tc.breakIt(t, &c)
			results := CheckConfig(context.Background(), c)
			out, failed := checkLines(t, results)
			if failed != 1 {
				t.Fatalf("failed = %d, want 1:\n%s", failed, out)
			}
			prefix := "FAIL  " + tc.setting + ": "
			var line string
			for _, l := range strings.Split(out, "\n") {
				if strings.HasPrefix(l, "FAIL  ") {
					line = l
				}
			}
			if !strings.HasPrefix(line, prefix) || !strings.Contains(line, tc.detail) {
				t.Fatalf("failed line = %q, want %q with %q:\n%s", line, prefix, tc.detail, out)
			}
			if strings.Contains(line, tc.setting+": "+tc.setting+": ") {
				t.Fatalf("failed line names its setting twice: %q", line)
			}
			if !strings.Contains(out, "1 of 11 checks failed; fvpn-control does not start until they pass.\n") && !strings.Contains(out, "1 of 10 checks failed; fvpn-control does not start until they pass.\n") {
				t.Fatalf("summary missing:\n%s", out)
			}
			if strings.Contains(out, "synthetic") || strings.Contains(out, "TEST-ONLY-database-secret") {
				t.Fatalf("output prints a secret:\n%s", out)
			}
		})
	}
}
