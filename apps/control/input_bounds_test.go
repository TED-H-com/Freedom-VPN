package control

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
)

func TestAT28_StartupInputsAreBoundedRegularFiles(t *testing.T) {
	c := checkConfigFixture(t)
	mainFile := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(mainFile, []byte(`{"database_url_file":"database"}`), 0600); err != nil {
		t.Fatal(err)
	}
	const mib = 1 << 20
	for _, tc := range []struct {
		name, path string
		limit      int
		load       func(string) error
	}{
		{"-config", mainFile, mib, func(p string) error { _, err := config.Load(p); return err }},
		{"members_config_file", c.MembersConfigFile, mib, func(p string) error { _, err := config.LoadMembers(p); return err }},
		{"nodes_config_file", c.NodesConfigFile, 65537, func(p string) error { _, err := config.LoadNodes(p); return err }},
		{"policies_config_file", c.PoliciesConfigFile, mib, func(p string) error { _, err := config.LoadPolicies(p); return err }},
		{"usage_config_file", c.UsageConfigFile, mib, func(p string) error { _, err := config.LoadUsage(p); return err }},
		{"dns_config_file", c.DNSConfigFile, mib, func(p string) error { _, err := config.LoadDNS(p); return err }},
		{"tls_certificate_file", c.TLSCertificateFile, mib, func(p string) error { _, err := loadServerIdentity(p, c.TLSKeyFile); return err }},
		{"tls_key_file", c.TLSKeyFile, mib, func(p string) error { _, err := loadServerIdentity(c.TLSCertificateFile, p); return err }},
		{"agent_ca_file", c.AgentCAFile, mib, checkAgentCA},
		{"agent_ca_startup", c.AgentCAFile, mib, func(p string) error { _, _, err := loadAgentTrust(p, nil); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "input")
			full := append(raw, bytes.Repeat([]byte(" "), tc.limit-len(raw))...)
			for _, extra := range []string{"", " ", "{}"} {
				if err := os.WriteFile(path, append(full, extra...), 0600); err != nil {
					t.Fatal(err)
				}
				if err := tc.load(path); (err == nil) != (extra == "") {
					t.Errorf("%d bytes beyond limit: %v", len(extra), err)
				}
			}
			pipe := path + "-fifo"
			if err := syscall.Mkfifo(pipe, 0600); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- tc.load(pipe) }()
			select {
			case err := <-done:
				if err == nil {
					t.Error("accepted FIFO")
				}
			case <-time.After(2 * time.Second):
				// Release a reader even when running against the regressed loader.
				if f, err := os.OpenFile(pipe, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
					f.Close()
				}
				t.Error("blocked on FIFO")
			}
		})
	}
}
