package updater

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/internal/healthattest"
	"github.com/google/uuid"
)

// writeConfigFields writes a full updater configuration, applies edit to its
// decoded JSON object and returns the path. A nil value removes the setting.
func writeConfigFields(t *testing.T, edit map[string]any) string {
	t.Helper()
	root := t.TempDir()
	trust := filepath.Join(root, "trust.json")
	writeTrust(t, trust)
	path := writeUpdaterConfig(t, root, trust, uuid.Must(uuid.NewV7()), "")
	var fields map[string]any
	if err := json.Unmarshal(fileBytes(t, path), &fields); err != nil {
		t.Fatal(err)
	}
	for key, value := range edit {
		parent, name := fields, key
		if before, after, ok := strings.Cut(key, "."); ok {
			parent, name = fields[before].(map[string]any), after
		}
		if value == nil {
			delete(parent, name)
			continue
		}
		parent[name] = value
	}
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Test17_1_LoadConfigNamesEveryEmptySetting proves a configuration that leaves
// required settings empty names each one in the order the configuration lists
// it, and that the other configuration refusals keep their fixed texts while
// carrying a type the command can read (§13.4, SEC02).
func Test17_1_LoadConfigNamesEveryEmptySetting(t *testing.T) {
	bootFile := filepath.Join(t.TempDir(), "boot_id")
	if err := os.WriteFile(bootFile, []byte(uuid.NewString()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		edit     map[string]any
		settings []string
		text     string
	}{
		{"node_id", map[string]any{"node_id": nil}, []string{"node_id"}, "updater: node_id is not set"},
		{"both_ids", map[string]any{"node_id": nil, "incarnation_id": uuid.Nil.String()},
			[]string{"node_id", "incarnation_id"}, "updater: node_id and incarnation_id are not set"},
		{"platform", map[string]any{"platform.os_id": "", "platform.architecture": nil},
			[]string{"platform.os_id", "platform.architecture"}, "updater: platform.os_id and platform.architecture are not set"},
		{"files", map[string]any{"release_trust": "", "desired_state": nil, "meter_checkpoint": ""},
			[]string{"release_trust", "desired_state", "meter_checkpoint"},
			"updater: release_trust, desired_state and meter_checkpoint are not set"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadConfigWithBootFile(writeConfigFields(t, tc.edit), probeAddressSources{}, bootFile)
			var notSet *NotSetError
			if !errors.As(err, &notSet) || strings.Join(notSet.Settings, ",") != strings.Join(tc.settings, ",") {
				t.Fatalf("got %v, want the settings %v", err, tc.settings)
			}
			if err.Error() != tc.text {
				t.Fatalf("text %q, want %q", err, tc.text)
			}
		})
	}

	t.Run("json", func(t *testing.T) {
		dir := t.TempDir()
		for name, raw := range map[string]string{
			"syntax":  `{"node_id":`,
			"unknown": `{"colour":"blue"}`,
			"type":    `{"meter_checkpoint_wait_ms":"soon"}`,
		} {
			path := filepath.Join(dir, name+".json")
			if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := loadConfigWithBootFile(path, probeAddressSources{}, bootFile)
			var bad *ConfigJSONError
			if !errors.As(err, &bad) || bad.Err == nil || err.Error() != "updater: invalid config JSON" {
				t.Fatalf("%s: %v", name, err)
			}
		}
		path := filepath.Join(dir, "two.json")
		if err := os.WriteFile(path, []byte("{} {}"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := loadConfigWithBootFile(path, probeAddressSources{}, bootFile)
		var bad *ConfigJSONError
		if !errors.As(err, &bad) || bad.Err != nil || err.Error() != "updater: invalid config JSON" {
			t.Fatalf("second JSON value: %v", err)
		}
	})

	t.Run("boot_id", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "no-boot-id")
		_, err := loadConfigWithBootFile(writeConfigFields(t, map[string]any{"boot_id": nil}), probeAddressSources{}, missing)
		if !errors.Is(err, ErrBootIDRequired) || err.Error() != "updater: boot_id is required when the kernel boot id is unreadable" {
			t.Fatal(err)
		}
	})

	t.Run("ranges", func(t *testing.T) {
		_, err := loadConfigWithBootFile(writeConfigFields(t, map[string]any{"meter_checkpoint_wait_ms": 300001}), probeAddressSources{}, bootFile)
		if !errors.Is(err, ErrMeterWait) || err.Error() != "updater: meter_checkpoint_wait_ms must be 0..300000" {
			t.Fatal(err)
		}
		_, err = loadConfigWithBootFile(writeConfigFields(t, map[string]any{"allowed_artifact_origins": []string{"https://updates.example.com/path"}}), probeAddressSources{}, bootFile)
		if !errors.Is(err, ErrAllowedOrigin) || err.Error() != "updater: allowed_artifact_origins entry must be scheme://host[:port]" {
			t.Fatal(err)
		}
	})
}

// Test17_1_EngineNamesTheSettingThatFailed proves every refusal from Engine
// names its setting and, when the setting names a file, that file, while the
// error text stays the fixed text it had before (SEC02).
func Test17_1_EngineNamesTheSettingThatFailed(t *testing.T) {
	dir := t.TempDir()
	notPEM := filepath.Join(dir, "not-pem")
	if err := os.WriteFile(notPEM, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	notTrust := filepath.Join(dir, "not-trust.json")
	if err := os.WriteFile(notTrust, []byte("not a trust bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")
	cases := []struct {
		name     string
		edit     func(*Config)
		setting  string
		path     string
		notExist bool
		is       error
		text     string
	}{
		{"meter_wait", func(c *Config) { c.MeterCheckpointWaitMS = -1 }, "meter_checkpoint_wait_ms", "", false, ErrMeterWait, ""},
		{"probe_peer", func(c *Config) { c.ProbePeer = &healthattest.ChallengeProbe{} }, "probe_peer", "", false, ErrProbePeer, ""},
		{"release_trust_missing", func(c *Config) { c.ReleaseTrust = missing }, "release_trust", missing, true, nil, ""},
		{"desired_trust_unreadable", func(c *Config) { c.DesiredTrust = notTrust }, "desired_trust", notTrust, false, nil, ""},
		{"key_without_cert", func(c *Config) { c.MTLSKey = notPEM }, "mtls_cert", "", false, ErrMTLSPair, "updater: mtls cert and key must both be set"},
		{"cert_without_key", func(c *Config) { c.MTLSCert = notPEM }, "mtls_key", "", false, ErrMTLSPair, "updater: mtls cert and key must both be set"},
		{"cert_missing", func(c *Config) { c.MTLSCert, c.MTLSKey = missing, notPEM }, "mtls_cert", missing, true, nil, "updater: mtls certificate"},
		{"key_missing", func(c *Config) { c.MTLSCert, c.MTLSKey = notPEM, missing }, "mtls_key", missing, true, nil, "updater: mtls certificate"},
		{"pair_not_pem", func(c *Config) { c.MTLSCert, c.MTLSKey = notPEM, notPEM }, "mtls_cert", notPEM, false, nil, "updater: mtls certificate"},
		{"ca_missing", func(c *Config) { c.MTLSCA = missing }, "mtls_ca", missing, true, nil, "updater: mtls ca"},
		{"ca_not_pem", func(c *Config) { c.MTLSCA = notPEM }, "mtls_ca", notPEM, false, nil, "updater: mtls ca"},
		{"result_url", func(c *Config) { c.ResultURL = "http://control.example.com/api/v1/agent/update-results" }, "result_url", "", false, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := probeConfigFixture(t)
			tc.edit(&cfg)
			_, err := cfg.Engine()
			var se *SettingError
			if !errors.As(err, &se) {
				t.Fatalf("got %v, want a SettingError", err)
			}
			if se.Setting != tc.setting || se.Path != tc.path {
				t.Fatalf("setting %q path %q, want %q %q", se.Setting, se.Path, tc.setting, tc.path)
			}
			if got := errors.Is(err, fs.ErrNotExist); got != tc.notExist {
				t.Fatalf("not-exist %v, want %v: %v", got, tc.notExist, err)
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Fatalf("%v is not %v", err, tc.is)
			}
			if tc.text != "" && err.Error() != tc.text {
				t.Fatalf("text %q, want %q", err, tc.text)
			}
		})
	}
	if got := ProbeRefusalReason(errors.New("updater: other")); got != "" {
		t.Fatalf("reason of another error: %q", got)
	}
	cfg := probeConfigFixture(t)
	cfg.ProbePeer = &healthattest.ChallengeProbe{}
	if _, err := cfg.Engine(); ProbeRefusalReason(err) == "" {
		t.Fatalf("probe_peer refusal has no reason: %v", err)
	}
}
