package worker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/nodestest"
	"github.com/TED-H-com/Freedom-VPN/internal/policies/policiestest"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
)

// workerCheckFixture is a worker configuration whose every file exists and
// loads. All values are TEST ONLY; example.com hosts are never contacted.
func workerCheckFixture(t *testing.T) config.Config {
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
	vaultKey := make([]byte, 32)
	if _, err := rand.Read(vaultKey); err != nil {
		t.Fatal(err)
	}
	zero, live := 0, false
	members := config.Members{Provider: "stripe", APIKeyFile: write("payment-key", []byte("TEST-ONLY synthetic key")), WebhookSecretFiles: []string{write("webhook-secret", []byte("TEST-ONLY synthetic secret"))}, VaultActiveKey: "TEST-ONLY", VaultKeyFiles: map[string]string{"TEST-ONLY": write("vault-key", vaultKey)}, LiveMode: &live, PriceIDs: []string{"TEST-ONLY-price"}, ReturnURLs: []string{"https://vpn.example.com/billing/return"}, FullRefundPolicy: "revoke_original_period", GraceSeconds: &zero, TrialMaxSeconds: &zero, GrantMaxSeconds: 86400, DeviceLimit: 3, PortalTTLSeconds: 60, BillingLeaseSeconds: 60, MaxWebhookBytes: 1 << 20, ReconcileSeconds: 3600, DeviceSyncSeconds: 3600, NetBirdURL: "https://netbird.example.com/api", NetBirdDeployment: "TEST-ONLY", NetBirdTokenFile: write("netbird-key", []byte("TEST-ONLY synthetic token")), OverlayScope: "TEST-ONLY"}
	raw, err := json.Marshal(members)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Defaults()
	c.OIDCIssuer = "https://id.example.com"
	c.DatabaseURLFile = write("database-url", []byte("postgres://TEST-ONLY-database-secret@db.example.com/fvpn?sslmode=verify-full"))
	c.MembersConfigFile = write("members.json", raw)
	// TEST ONLY documentation prefix.
	c.DNSConfigFile = write("dns.json", []byte(`{"upstreams":["192.0.2.53:53"]}`))
	c.NodesConfigFile = nodestest.New(t, nodestest.NetBird{URL: "https://netbird.example.com/api"}).Path
	c.PoliciesConfigFile = policiestest.New(t).Path
	c.UsageConfigFile = usagetest.New(t).Path
	return c
}

func workerCheckOutput(t *testing.T, c config.Config) (string, int) {
	t.Helper()
	var out bytes.Buffer
	failed, err := startcheck.Write(&out, "fvpn-worker", CheckConfig(context.Background(), c), CheckNotReached)
	if err != nil {
		t.Fatal(err)
	}
	return out.String(), failed
}

// TestAPI01_WorkerCheckConfigNamesEachFailingSetting runs every check the
// worker's startup makes on its files: all pass on a complete configuration,
// and breaking one file fails only its own line, with nothing secret printed.
func TestAPI01_WorkerCheckConfigNamesEachFailingSetting(t *testing.T) {
	out, failed := workerCheckOutput(t, workerCheckFixture(t))
	want := strings.Join([]string{
		"fvpn-worker configuration check",
		"ok    database_url_file",
		"ok    worker_concurrency",
		"ok    members_config_file",
		"ok    dns_config_file",
		"ok    nodes_config_file",
		"ok    policies_config_file",
		"ok    usage_config_file",
		"All 7 checks passed.",
		CheckNotReached,
	}, "\n") + "\n"
	if failed != 0 || out != want {
		t.Fatalf("failed = %d, output:\n%s\nwant:\n%s", failed, out, want)
	}
	for _, tc := range []struct {
		name, line string
		breakIt    func(*testing.T, *config.Config)
	}{
		{"database URL file absent", "FAIL  database_url_file: cannot read secret file", func(_ *testing.T, c *config.Config) {
			c.DatabaseURLFile = filepath.Join(filepath.Dir(c.MembersConfigFile), "absent")
		}},
		{"concurrency past the pool", "FAIL  worker_concurrency: worker_concurrency 1000 exceeds the database pool limit", func(_ *testing.T, c *config.Config) { c.WorkerConcurrency = 1000 }},
		{"payment key gone", "FAIL  members_config_file: api_key_file: must be a readable file", func(t *testing.T, c *config.Config) {
			m, err := config.LoadMembers(c.MembersConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(m.APIKeyFile); err != nil {
				t.Fatal(err)
			}
		}},
		{"DNS upstream by name", "FAIL  dns_config_file:", func(t *testing.T, c *config.Config) {
			if err := os.WriteFile(c.DNSConfigFile, []byte(`{"upstreams":["dns.example.com:53"]}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"node NetBird token empty", "FAIL  nodes_config_file: netbird_token_file: cannot read NetBird token: it is empty", func(t *testing.T, c *config.Config) {
			n, err := config.LoadNodes(c.NodesConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(n.NetBirdTokenFile, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		// Every NetBird call the worker makes would be refused as unauthorized,
		// so the start check refuses a token file others can read.
		{"node NetBird token readable by others", "FAIL  nodes_config_file: netbird_token_file: cannot read NetBird token: its group or other users have access (mode 0644)", func(t *testing.T, c *config.Config) {
			n, err := config.LoadNodes(c.NodesConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(n.NetBirdTokenFile, 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"policies file absent", "FAIL  policies_config_file: cannot open policies configuration", func(_ *testing.T, c *config.Config) {
			c.PoliciesConfigFile = filepath.Join(filepath.Dir(c.MembersConfigFile), "absent.json")
		}},
		{"usage signing vault gone", "FAIL  usage_config_file: signing_config_file:", func(t *testing.T, c *config.Config) {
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
			c := workerCheckFixture(t)
			tc.breakIt(t, &c)
			out, failed := workerCheckOutput(t, c)
			if failed != 1 || !strings.Contains(out, "\n"+tc.line) || !strings.Contains(out, "1 of 7 checks failed; fvpn-worker does not start until they pass.\n") {
				t.Fatalf("failed = %d, want 1 with %q:\n%s", failed, tc.line, out)
			}
			if strings.Contains(out, "synthetic") || strings.Contains(out, "TEST-ONLY-database-secret") {
				t.Fatalf("output prints a secret:\n%s", out)
			}
		})
	}
}
