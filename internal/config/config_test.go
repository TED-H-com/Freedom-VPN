package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAPI01_ControlExampleDomainFiles(t *testing.T) {
	// Exercise the shipped file without ambient FVPN_* overrides masking it.
	typ := reflect.TypeFor[Config]()
	for i := 0; i < typ.NumField(); i++ {
		name := "FVPN_" + strings.ToUpper(typ.Field(i).Tag.Get("json"))
		if _, ok := os.LookupEnv(name); ok {
			t.Setenv(name, "") // Restore the original value during cleanup.
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	c, err := Load("../../docs/control/config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ValidateControl(); err != nil {
		t.Fatal(err)
	}
	got := []string{c.MembersConfigFile, c.DNSConfigFile, c.NodesConfigFile, c.PoliciesConfigFile, c.UsageConfigFile}
	want := []string{"members.json", "dns.json", "nodes.json", "policies.json", "usage.json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("example domain files: got %v, want %v", got, want)
	}
	for _, p := range []string{
		c.TLSCertificateFile,
		c.TLSKeyFile,
		c.AgentCAFile,
		c.DatabaseURLFile,
		c.OIDCSecretFile,
		c.MembersConfigFile,
		c.DNSConfigFile,
		c.NodesConfigFile,
		c.PoliciesConfigFile,
		c.UsageConfigFile,
	} {
		if p == "" || filepath.IsAbs(p) {
			t.Fatalf("expected non-empty relative path in config.example.json, got %q", p)
		}
	}
	if c.LoginRate != (Bucket{PerSecond: 1, Burst: 40}) || c.LoginSubjectPerMinute != 10 {
		t.Fatalf("unexpected login rate defaults in example config: login_rate=%+v login_subject_per_minute=%d", c.LoginRate, c.LoginSubjectPerMinute)
	}
}

func TestSEC05_LoginRateValidationRejectsZero(t *testing.T) {
	base := Defaults()
	base.DatabaseURLFile = "secrets/database"
	if err := base.Validate(); err != nil {
		t.Fatalf("defaults should validate: %v", err)
	}

	zeroBurst := base
	zeroBurst.LoginRate.Burst = 0
	if err := zeroBurst.Validate(); err == nil {
		t.Fatal("expected zero login_rate.burst to be rejected")
	}

	zeroRefill := base
	zeroRefill.LoginRate.PerSecond = 0
	if err := zeroRefill.Validate(); err == nil {
		t.Fatal("expected zero login_rate.per_second to be rejected")
	}

	zeroSubject := base
	zeroSubject.LoginSubjectPerMinute = 0
	if err := zeroSubject.Validate(); err == nil {
		t.Fatal("expected zero login_subject_per_minute to be rejected")
	}
}

func TestSEC01_ConfigValidationAndRedaction(t *testing.T) {
	c := Defaults()
	if c.Validate() == nil {
		t.Fatal("missing database accepted")
	}
	c.DatabaseURLFile = "secrets/database"
	c.OIDCSecretFile = "secrets/oidc"
	c.TLSKeyFile = "secrets/key"
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(c.Effective())
	if strings.Contains(string(b), "secrets/") {
		t.Fatal("secret paths printed")
	}
	c.WorkerJobSeconds = c.WorkerLeaseSeconds
	if c.Validate() == nil {
		t.Fatal("lease permits overlap")
	}
}
func TestTrustedProxiesValidation(t *testing.T) {
	base := Defaults()
	base.DatabaseURLFile = "secrets/database"
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, cidr := range []string{"0.0.0.0/0", "::/0", "10.0.0.0/7", "2001:db8::/31", "0.0.0.0/1", "::/0"} {
		c := base
		c.TrustedProxies = []string{cidr}
		err := c.Validate()
		if err == nil || !strings.Contains(err.Error(), "trusting the world") || !strings.Contains(err.Error(), cidr) {
			t.Fatalf("%s: %v", cidr, err)
		}
	}
	c := base
	c.TrustedProxies = []string{"10.0.0.0/8", "192.0.2.9/32", "2001:db8::/32", "2001:db8:1:2::/64"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, cidr := range []string{"192.0.2.1", "not-a-cidr", "::ffff:192.0.2.1/128"} {
		bad := base
		bad.TrustedProxies = []string{cidr}
		if err := bad.Validate(); err == nil {
			t.Fatalf("%s accepted", cidr)
		}
	}
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"database_url_file":"database","trusted_proxies":["192.0.2.1/32","2001:db8:1::/48"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.TrustedProxies) != 2 || loaded.TrustedProxies[0] != "192.0.2.1/32" {
		t.Fatal(loaded.TrustedProxies)
	}
	t.Setenv("FVPN_TRUSTED_PROXIES", `["203.0.113.0/24"]`)
	over, err := Load(p)
	if err != nil || len(over.TrustedProxies) != 1 || over.TrustedProxies[0] != "203.0.113.0/24" {
		t.Fatal(over.TrustedProxies, err)
	}
}

func TestAPI01_ConfigFileAndEnv(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if e := os.WriteFile(p, []byte(`{"database_url_file":"database","session_idle_seconds":10}`), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("FVPN_SESSION_IDLE_SECONDS", "20")
	c, e := Load(p)
	if e != nil || c.SessionIdleSeconds != 20 || c.IdempotencySeconds != 604800 || c.ReadRate != (Bucket{30, 60}) {
		t.Fatal(c, e)
	}
	if e = os.WriteFile(p, []byte(`{"unknown":true}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Load(p); e == nil {
		t.Fatal("unknown setting accepted")
	}
}

// The list bucket must be configurable, retain defaults for old files, and
// reject zero bounds rather than silently disabling read throttling.
func TestAT06_ReadRateConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"database_url_file":"database","read_rate":{"per_second":12,"burst":24}}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil || c.ReadRate != (Bucket{12, 24}) || c.BrowserRate != (Bucket{10, 30}) {
		t.Fatalf("file rates: read=%+v browser=%+v err=%v", c.ReadRate, c.BrowserRate, err)
	}
	t.Setenv("FVPN_READ_RATE", `{"per_second":15,"burst":25}`)
	c, err = Load(path)
	if err != nil || c.ReadRate != (Bucket{15, 25}) {
		t.Fatalf("environment rate: %+v err=%v", c.ReadRate, err)
	}
	for _, rate := range []Bucket{{0, 25}, {15, 0}} {
		c.ReadRate = rate
		if err := c.Validate(); err == nil {
			t.Fatalf("invalid read_rate accepted: %+v", rate)
		}
	}
}

// The front certificate check stays off unless the setting is present, and a
// present value must stay inside its bounds from the file or the environment.
func TestPublicOriginTLSCheckSecondsSetting(t *testing.T) {
	base := Defaults()
	base.DatabaseURLFile = "secrets/database"
	if base.PublicOriginTLSCheckSeconds != nil || base.Validate() != nil {
		t.Fatal("the check must default to off and validate", base.PublicOriginTLSCheckSeconds)
	}
	if value, present := base.Effective()["public_origin_tls_check_seconds"]; !present || value != nil {
		t.Fatal("the effective configuration must show an unset check as null", value, present)
	}
	for value, ok := range map[int]bool{0: false, 299: false, 300: true, 3600: true, 86400: true, 86401: false, -1: false} {
		c := base
		n := value
		c.PublicOriginTLSCheckSeconds = &n
		if err := c.Validate(); (err == nil) != ok {
			t.Fatalf("public_origin_tls_check_seconds=%d: error %v, want accepted=%v", value, err, ok)
		}
		if !ok && !strings.Contains(c.Validate().Error(), "public_origin_tls_check_seconds") {
			t.Fatalf("error %q does not name the setting", c.Validate())
		}
	}
	p := filepath.Join(t.TempDir(), "config.json")
	for body, want := range map[string]int{
		`{"database_url_file":"database","public_origin_tls_check_seconds":3600}`: 3600,
		`{"database_url_file":"database","public_origin_tls_check_seconds":null}`: 0,
		`{"database_url_file":"database"}`:                                        0,
	} {
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		c, err := Load(p)
		if err != nil {
			t.Fatal(body, err)
		}
		got := 0
		if c.PublicOriginTLSCheckSeconds != nil {
			got = *c.PublicOriginTLSCheckSeconds
		}
		if got != want || (want == 0) != (c.PublicOriginTLSCheckSeconds == nil) {
			t.Fatalf("%s loaded %v, want %d", body, c.PublicOriginTLSCheckSeconds, want)
		}
	}
	if err := os.WriteFile(p, []byte(`{"database_url_file":"database","public_origin_tls_check_seconds":60}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("a check every 60 seconds was accepted from the file")
	}
	if err := os.WriteFile(p, []byte(`{"database_url_file":"database"}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FVPN_PUBLIC_ORIGIN_TLS_CHECK_SECONDS", "900")
	c, err := Load(p)
	if err != nil || c.PublicOriginTLSCheckSeconds == nil || *c.PublicOriginTLSCheckSeconds != 900 {
		t.Fatal("environment override", c.PublicOriginTLSCheckSeconds, err)
	}
	if c.Effective()["public_origin_tls_check_seconds"] != float64(900) {
		t.Fatal("the effective configuration must show the check interval", c.Effective()["public_origin_tls_check_seconds"])
	}
	t.Setenv("FVPN_PUBLIC_ORIGIN_TLS_CHECK_SECONDS", "10")
	if _, err := Load(p); err == nil {
		t.Fatal("a check every 10 seconds was accepted from the environment")
	}
}

// control_db_max_connections defaults to the pool size control has always
// used, loads from the file and the environment, and stays between 10 and 60.
func TestControlDBMaxConnectionsSetting(t *testing.T) {
	base := Defaults()
	base.DatabaseURLFile = "database"
	if base.ControlDBMaxConnections != 10 || base.Validate() != nil {
		t.Fatal("the default must be 10 and validate", base.ControlDBMaxConnections, base.Validate())
	}
	if got := base.Effective()["control_db_max_connections"]; got != float64(10) {
		t.Fatal("the effective configuration must show the pool size", got)
	}
	for value, ok := range map[int]bool{-1: false, 0: false, 9: false, 10: true, 32: true, 60: true, 61: false, 1 << 30: false} {
		c := base
		c.ControlDBMaxConnections = value
		err := c.Validate()
		if (err == nil) != ok {
			t.Fatalf("control_db_max_connections=%d: error %v, want accepted=%v", value, err, ok)
		}
		if !ok && !strings.Contains(err.Error(), "control_db_max_connections") {
			t.Fatalf("error %q does not name the setting", err)
		}
		// Zero and negative values stop at the check every integer setting
		// shares; the rest stop at this setting's own bounds, which the startup
		// log names.
		var setting interface{ Setting() string }
		if !ok && value > 0 && (!errors.As(err, &setting) || setting.Setting() != "control_db_max_connections") {
			t.Fatalf("control_db_max_connections=%d: error %q is not a setting error for the startup log", value, err)
		}
	}
	p := filepath.Join(t.TempDir(), "config.json")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"database_url_file":"database","control_db_max_connections":24}`)
	if c, err := Load(p); err != nil || c.ControlDBMaxConnections != 24 || c.WorkerConcurrency != 4 {
		t.Fatal("file setting", c.ControlDBMaxConnections, c.WorkerConcurrency, err)
	}
	write(`{"database_url_file":"database","control_db_max_connections":61}`)
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "control_db_max_connections") {
		t.Fatal("a pool of 61 was accepted from the file", err)
	}
	write(`{"database_url_file":"database","control_db_max_connections":24}`)
	t.Setenv("FVPN_CONTROL_DB_MAX_CONNECTIONS", "40")
	c, err := Load(p)
	if err != nil || c.ControlDBMaxConnections != 40 {
		t.Fatal("environment override", c.ControlDBMaxConnections, err)
	}
	if got := c.Effective()["control_db_max_connections"]; got != float64(40) {
		t.Fatal("the effective configuration must show the overridden pool size", got)
	}
	t.Setenv("FVPN_CONTROL_DB_MAX_CONNECTIONS", "5")
	if _, err := Load(p); err == nil {
		t.Fatal("a pool of 5 was accepted from the environment")
	}
}

func TestAT28_SecretFileBounds(t *testing.T) {
	p := filepath.Join(t.TempDir(), "secret")
	for _, tc := range []struct{ data, want string }{{"  test\n", "test"}, {"\n", ""}, {strings.Repeat("x", 1<<20+1), ""}} {
		if err := os.WriteFile(p, []byte(tc.data), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := ReadSecret(p)
		if got != tc.want || (err == nil) != (tc.want != "") || err != nil && strings.Contains(err.Error(), p) {
			t.Fatalf("unexpected secret result: %d bytes, %v", len(got), err)
		}
	}
}

func TestSEC02_EffectiveRedactsUnsafePublicOrigin(t *testing.T) {
	c := Defaults()
	for _, v := range []string{"https://MARK-user@example.invalid", "https://example.invalid&signature=MARK-secret", "https://example.invalid/?token=MARK-secret", "https://MARK-name.example.invalid:65536", "https://[fe80::1%25MARK-zone]", "https://example.invalid/;MARK-path"} {
		c.PublicOrigin = v
		if c.Effective()["public_origin"] != "[REDACTED]" {
			t.Error("unsafe public origin displayed")
		}
	}
	for _, v := range []string{"https://example.invalid", "https://[2001:db8::1]:443", "https://192.0.2.10:8443"} {
		c.PublicOrigin = v
		if c.Effective()["public_origin"] != v {
			t.Error("valid origin suppressed")
		}
	}
}

func TestSEC02_TrustedProxyDiagnosticsOmitInvalidAddress(t *testing.T) {
	c := Defaults()
	c.DatabaseURLFile = "database"
	c.TrustedProxies = []string{"192.0.2.1/32", "https://example.invalid/?signature=MARK-signed"}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "trusted_proxies") || strings.Contains(err.Error(), "MARK-") {
		t.Error("invalid proxy was echoed in the diagnostic")
	}
	b, err := json.Marshal(c.Effective())
	if err != nil || strings.Contains(string(b), "MARK-") {
		t.Error("invalid proxy was echoed in the effective configuration")
	}
}
