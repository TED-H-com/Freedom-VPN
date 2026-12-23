package control

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/nodestest"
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

func TestAT28_NodeAndDatabasePEMBounds(t *testing.T) {
	c := checkConfigFixture(t)
	nodes, err := config.LoadNodes(c.NodesConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	retired := nodestest.New(t, nodestest.NetBird{}).Nodes
	service := filepath.Join(t.TempDir(), "service.conf")
	if err := os.WriteFile(service, []byte("[test]\nhost=127.0.0.1\nsslmode=disable\n"), 0600); err != nil {
		t.Fatal(err)
	}
	checkDB := func(setting, path string) error {
		options := map[string]string{"sslrootcert": c.AgentCAFile, "sslkey": c.TLSKeyFile, "sslcert": c.TLSCertificateFile}
		options[setting] = path
		_, err := db.Prepare(fmt.Sprintf("host=127.0.0.1 sslmode=verify-full sslrootcert='%s' sslcert='%s' sslkey='%s'", options["sslrootcert"], options["sslcert"], options["sslkey"]), db.OpenOptions{})
		return err
	}
	for _, tc := range []struct {
		name, path string
		load       func(string) error
	}{
		{"ca_certificate_file", nodes.CACertificateFile, func(p string) error { n := nodes; n.CACertificateFile = p; return httpwire.CheckFiles(t.Context(), n) }},
		{"retired_ca_certificate_files", retired.CACertificateFile, func(p string) error {
			n := nodes
			n.RetiredCACertificateFiles = []string{p}
			return httpwire.CheckFiles(t.Context(), n)
		}},
		{"servicefile", service, func(p string) error {
			_, err := db.Prepare("service=test servicefile='"+p+"'", db.OpenOptions{})
			return err
		}},
		{"sslrootcert", c.AgentCAFile, func(p string) error { return checkDB("sslrootcert", p) }},
		{"sslcert", c.TLSCertificateFile, func(p string) error { return checkDB("sslcert", p) }},
		{"sslkey", c.TLSKeyFile, func(p string) error { return checkDB("sslkey", p) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "MARK-input")
			for _, size := range []int{1 << 20, 1<<20 + 1} {
				data := append(bytes.Repeat([]byte("\n"), size-len(raw)), raw...)
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				err := tc.load(path)
				if size == 1<<20 && err != nil {
					t.Errorf("at limit: %v", err)
				}
				if size > 1<<20 && (err == nil || !strings.Contains(err.Error(), tc.name) || strings.Contains(err.Error(), "MARK-")) {
					t.Errorf("missing bounded file error for %s", tc.name)
				}
			}
			pipe := path + "-pipe"
			if err := syscall.Mkfifo(pipe, 0600); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- tc.load(pipe) }()
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), tc.name) || strings.Contains(err.Error(), "MARK-") {
					t.Error("missing safe FIFO refusal")
				}
			case <-time.After(2 * time.Second):
				if f, e := os.OpenFile(pipe, os.O_RDWR|syscall.O_NONBLOCK, 0); e == nil {
					f.Close()
				}
				t.Error("blocked on FIFO")
			}
		})
	}
}

func TestSEC02_NodeCAErrorsOmitPaths(t *testing.T) {
	n := nodestest.New(t, nodestest.NetBird{}).Nodes
	const path = "https://example.invalid/missing?signature=MARK-signed"
	for _, tc := range []struct {
		setting string
		edit    func(*config.Nodes)
	}{
		{"ca_certificate_file", func(c *config.Nodes) { c.CACertificateFile = path }},
		{"retired_ca_certificate_files[0]", func(c *config.Nodes) { c.RetiredCACertificateFiles = []string{path} }},
		{"retired_ca_certificate_files[1]", func(c *config.Nodes) { c.RetiredCACertificateFiles = []string{path, path} }},
	} {
		c := n
		tc.edit(&c)
		if err := httpwire.CheckFiles(t.Context(), c); err == nil || !strings.Contains(err.Error(), tc.setting) || strings.Contains(err.Error(), "MARK-") {
			t.Errorf("expected path-free error for %s", tc.setting)
		}
	}
}
