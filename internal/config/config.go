// Package config centralizes bounded startup parameters. Durations use seconds.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/TED-H-com/Freedom-VPN/internal/secretfile"
	"golang.org/x/net/idna"
)

// MinRatePerSecond and MaxRatePerSecond bound bucket refill rates. At the
// minimum, one token refills every 100000 seconds, so the longest wait a valid
// bucket returns is 100000 seconds.
const (
	MinRatePerSecond = 0.00001
	MaxRatePerSecond = 100000
)

type Bucket struct {
	PerSecond float64 `json:"per_second"`
	Burst     int     `json:"burst"`
}
type Config struct {
	PublicAddress           string   `json:"public_address"`
	AgentAddress            string   `json:"agent_address"`
	MetricsAddress          string   `json:"metrics_address"`
	PublicOrigin            string   `json:"public_origin"`
	TLSCertificateFile      string   `json:"tls_certificate_file"`
	TLSKeyFile              string   `json:"tls_key_file"`
	AgentCAFile             string   `json:"agent_ca_file"`
	DatabaseURLFile         string   `json:"database_url_file"`
	OIDCIssuer              string   `json:"oidc_issuer"`
	OIDCClientID            string   `json:"oidc_client_id"`
	OIDCSecretFile          string   `json:"oidc_secret_file"`
	AdminClaim              string   `json:"admin_claim"`
	AdminValue              string   `json:"admin_value"`
	MFAAMR                  []string `json:"mfa_amr"`
	MFAACR                  []string `json:"mfa_acr"`
	RecentAuthSeconds       int      `json:"recent_auth_seconds"`
	SessionIdleSeconds      int      `json:"session_idle_seconds"`
	SessionAbsoluteSeconds  int      `json:"session_absolute_seconds"`
	LoginTTLSeconds         int      `json:"login_ttl_seconds"`
	IdempotencySeconds      int      `json:"idempotency_seconds"`
	ReadTimeoutSeconds      int      `json:"read_timeout_seconds"`
	WriteTimeoutSeconds     int      `json:"write_timeout_seconds"`
	IdleTimeoutSeconds      int      `json:"idle_timeout_seconds"`
	ShutdownSeconds         int      `json:"shutdown_seconds"`
	BrowserBodyBytes        int64    `json:"browser_body_bytes"`
	AgentBodyBytes          int64    `json:"agent_body_bytes"`
	UsageBodyBytes          int64    `json:"usage_body_bytes"`
	WebhookBodyBytes        int64    `json:"webhook_body_bytes"`
	MaxConcurrent           int      `json:"max_concurrent"`
	MaxRatePrincipals       int      `json:"max_rate_principals"`
	IngressRate             Bucket   `json:"ingress_rate"`
	BrowserRate             Bucket   `json:"browser_rate"`
	AgentRate               Bucket   `json:"agent_rate"`
	HeartbeatRate           Bucket   `json:"heartbeat_rate"`
	LeaseRate               Bucket   `json:"lease_rate"`
	UsageRate               Bucket   `json:"usage_rate"`
	AnonymousRate           Bucket   `json:"anonymous_rate"`
	ReadRate                Bucket   `json:"read_rate"`
	LoginRate               Bucket   `json:"login_rate"`
	LoginSubjectPerMinute   int      `json:"login_subject_per_minute"`
	TrustedProxies          []string `json:"trusted_proxies"`
	ControlDBMaxConnections int      `json:"control_db_max_connections"`
	WorkerConcurrency       int      `json:"worker_concurrency"`
	WorkerLeaseSeconds      int      `json:"worker_lease_seconds"`
	WorkerJobSeconds        int      `json:"worker_job_seconds"`
	WorkerPollSeconds       int      `json:"worker_poll_seconds"`
	WorkerAttempts          int      `json:"worker_attempts"`
	WorkerBackoffSeconds    int      `json:"worker_backoff_seconds"`
	WorkerBackoffMaxSeconds int      `json:"worker_backoff_max_seconds"`
	MigrateOnStart          bool     `json:"migrate_on_start"`
	MembersConfigFile       string   `json:"members_config_file"`
	DNSConfigFile           string   `json:"dns_config_file"`
	NodesConfigFile         string   `json:"nodes_config_file"`
	PoliciesConfigFile      string   `json:"policies_config_file"`
	UsageConfigFile         string   `json:"usage_config_file"`
	// PublicOriginTLSCheckSeconds turns on control's check of the certificate
	// that the HTTPS front serves at public_origin. Absent or null leaves the
	// check off; a pointer keeps it out of the positive-bound check below.
	PublicOriginTLSCheckSeconds *int `json:"public_origin_tls_check_seconds"`
}

// MinControlDBMaxConnections and MaxControlDBMaxConnections bound
// control_db_max_connections, the size of control's PostgreSQL pool. The
// worker reads the same file and ignores the setting: its pool is sized from
// worker_concurrency. The minimum is the size control has always run and been
// tested at. Nothing counts how many connections one control request or runner
// holds at once, so a smaller pool could leave a request waiting on itself.
// The maximum matches the worker's pool limit.
const (
	MinControlDBMaxConnections = 10
	MaxControlDBMaxConnections = 60
)

// MinPublicOriginTLSCheckSeconds and MaxPublicOriginTLSCheckSeconds bound how
// often control checks the front's certificate: often enough to notice a bad
// renewal the same day, never more than once every five minutes.
const (
	MinPublicOriginTLSCheckSeconds = 300
	MaxPublicOriginTLSCheckSeconds = 86400
)

func Defaults() Config {
	return Config{
		PublicAddress: ":8443", AgentAddress: ":9443", MetricsAddress: "127.0.0.1:9091", AdminClaim: "roles", AdminValue: "admin", MFAAMR: []string{"mfa"},
		RecentAuthSeconds: 900, SessionIdleSeconds: 1800, SessionAbsoluteSeconds: 43200, LoginTTLSeconds: 300, IdempotencySeconds: 604800,
		ReadTimeoutSeconds: 15, WriteTimeoutSeconds: 30, IdleTimeoutSeconds: 60, ShutdownSeconds: 30,
		BrowserBodyBytes: 1 << 20, AgentBodyBytes: 1 << 20, UsageBodyBytes: 8 << 20, WebhookBodyBytes: 1 << 20, MaxConcurrent: 128, MaxRatePrincipals: 10000,
		// BrowserRate (10/s, burst 30) is the subject bucket for class browser.
		// ReadRate (30/s, burst 60) is the per-session bucket for admin list
		// reads (class read): audit events, nodes, incarnations, members, and
		// devices. Calibration is in docs/control/AUTH.md (D-078, D-083).
		IngressRate: Bucket{20, 60}, BrowserRate: Bucket{10, 30}, AgentRate: Bucket{5, 10}, HeartbeatRate: Bucket{1, 5}, LeaseRate: Bucket{1, 5}, UsageRate: Bucket{2, 10}, AnonymousRate: Bucket{2, 10}, ReadRate: Bucket{30, 60},
		LoginRate: Bucket{1, 40}, LoginSubjectPerMinute: 10, ControlDBMaxConnections: MinControlDBMaxConnections,
		WorkerConcurrency: 4, WorkerLeaseSeconds: 60, WorkerJobSeconds: 40, WorkerPollSeconds: 1, WorkerAttempts: 10, WorkerBackoffSeconds: 1, WorkerBackoffMaxSeconds: 300,
	}
}

// LoginSubjectBucket converts the per-subject login completion limit (per minute)
// into a token bucket with matching burst and per-second refill rate.
func (c Config) LoginSubjectBucket() Bucket {
	return Bucket{
		PerSecond: float64(c.LoginSubjectPerMinute) / 60.0,
		Burst:     c.LoginSubjectPerMinute,
	}
}

// Load accepts strict JSON, then FVPN_<UPPERCASE_JSON_FIELD> overrides. Complex
// fields (buckets and string lists) use JSON in the environment as well.
func Load(path string) (Config, error) {
	c := Defaults()
	if path != "" {
		if err := readJSON(path, &c, jsonFile{
			kind: "configuration", setting: "-config", limit: jsonLimit,
			open: "cannot open configuration", invalid: "invalid configuration file", trailing: "trailing configuration data",
		}); err != nil {
			return c, err.by("-config")
		}
	}
	v := reflect.ValueOf(&c).Elem()
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		name := t.Field(i).Tag.Get("json")
		s, ok := os.LookupEnv("FVPN_" + strings.ToUpper(name))
		if !ok {
			continue
		}
		f := v.Field(i)
		var err error
		switch f.Kind() {
		case reflect.String:
			f.SetString(s)
		case reflect.Bool:
			var b bool
			b, err = strconv.ParseBool(s)
			f.SetBool(b)
		case reflect.Int, reflect.Int64:
			var n int64
			n, err = strconv.ParseInt(s, 10, 64)
			f.SetInt(n)
		default:
			err = json.Unmarshal([]byte(s), f.Addr().Interface())
		}
		if err != nil {
			return c, fmt.Errorf("invalid setting %s", name)
		}
	}
	return c, c.Validate()
}
func (c Config) Validate() error {
	if c.DatabaseURLFile == "" {
		return errors.New("database_url_file required")
	}
	if c.LoginSubjectPerMinute < 1 || c.LoginSubjectPerMinute > 100000 {
		return errors.New("invalid rate bucket: login_subject_per_minute")
	}
	v := reflect.ValueOf(c)
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if (f.Kind() == reflect.Int || f.Kind() == reflect.Int64) && (f.Int() <= 0 || f.Int() > 1<<30) {
			return fmt.Errorf("invalid positive bound: %s", t.Field(i).Tag.Get("json"))
		}
	}
	for _, item := range []struct {
		name   string
		bucket Bucket
	}{
		{"ingress_rate", c.IngressRate},
		{"browser_rate", c.BrowserRate},
		{"agent_rate", c.AgentRate},
		{"heartbeat_rate", c.HeartbeatRate},
		{"lease_rate", c.LeaseRate},
		{"usage_rate", c.UsageRate},
		{"anonymous_rate", c.AnonymousRate},
		{"read_rate", c.ReadRate},
		{"login_rate", c.LoginRate},
	} {
		b := item.bucket
		if !(b.PerSecond >= MinRatePerSecond && b.PerSecond <= MaxRatePerSecond) || b.Burst < 1 || b.Burst > 100000 {
			return fmt.Errorf("invalid rate bucket: %s", item.name)
		}
	}
	if err := c.validateTrustedProxies(); err != nil {
		return err
	}
	if n := c.PublicOriginTLSCheckSeconds; n != nil && (*n < MinPublicOriginTLSCheckSeconds || *n > MaxPublicOriginTLSCheckSeconds) {
		return fmt.Errorf("public_origin_tls_check_seconds must be between %d and %d", MinPublicOriginTLSCheckSeconds, MaxPublicOriginTLSCheckSeconds)
	}
	if c.ControlDBMaxConnections < MinControlDBMaxConnections || c.ControlDBMaxConnections > MaxControlDBMaxConnections {
		return &SettingError{Name: "control_db_max_connections", Err: fmt.Errorf("must be between %d and %d", MinControlDBMaxConnections, MaxControlDBMaxConnections)}
	}
	if c.WorkerJobSeconds >= c.WorkerLeaseSeconds || c.WorkerLeaseSeconds > 86400 || c.WorkerBackoffSeconds > c.WorkerBackoffMaxSeconds || c.WorkerBackoffMaxSeconds > 86400 || c.WorkerConcurrency > 1000 || c.SessionIdleSeconds > c.SessionAbsoluteSeconds {
		return errors.New("inconsistent timeout or worker bounds")
	}
	return nil
}
func (c Config) ValidateControl() error {
	if err := c.Validate(); err != nil {
		return err
	}
	u, e := url.Parse(c.PublicOrigin)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("public_origin must be an HTTPS origin")
	}
	iss, e := url.Parse(c.OIDCIssuer)
	if e != nil || iss.Scheme != "https" || iss.Host == "" || iss.User != nil {
		return errors.New("oidc_issuer must use HTTPS")
	}
	if c.OIDCClientID == "" || c.AdminClaim == "" || c.AdminValue == "" || len(c.MFAAMR)+len(c.MFAACR) == 0 || c.TLSCertificateFile == "" || c.TLSKeyFile == "" || c.AgentCAFile == "" {
		return errors.New("OIDC, MFA and TLS settings required")
	}
	for _, values := range [][]string{c.MFAAMR, c.MFAACR} {
		for _, v := range values {
			if strings.TrimSpace(v) == "" {
				return &SettingError{Name: "mfa_amr/mfa_acr", Err: errors.New("blank MFA value")}
			}
		}
	}
	return nil
}

func ReadSecret(path string) (string, error) { return ReadSecretSetting("", path) }

// ReadSecretSetting is ReadSecret for the file that setting names. Its errors
// keep ReadSecret's fixed texts; their Words name the setting.
func ReadSecretSetting(setting, path string) (string, error) {
	b, e := secretfile.Read(path, 1<<20, 0)
	if e != nil {
		return "", fileFailed("cannot read secret file", "secret", setting, stepOpen, e, 0)
	}
	defer clear(b)
	s := strings.TrimSpace(string(b))
	if s == "" {
		f := fileFailed("empty secret file", "secret", setting, stepEmpty, nil, 0)
		f.blank = len(b) > 0
		return "", f
	}
	return s, nil
}

// DisplayAddress returns only a bounded, numeric listening endpoint (or
// localhost). Arbitrary host and service strings may contain credentials.
func DisplayAddress(raw string) string {
	host, port, err := net.SplitHostPort(raw)
	if err != nil || len(raw) > 64 {
		return ""
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return ""
	}
	if host != "" && host != "localhost" {
		ip, err := netip.ParseAddr(host)
		if err != nil || ip.Zone() != "" {
			return ""
		}
	}
	return raw
}

var dnsLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// SafeHTTPSHost checks the authority before it becomes a log or metric label.
// url.Parse alone accepts punctuation such as "&signature=" in a host.
func SafeHTTPSHost(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || len(u.Host) > 260 {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	host := u.Hostname()
	bracketed := strings.HasPrefix(u.Host, "[")
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && ip.Is6() == bracketed
	}
	host = strings.TrimSuffix(host, ".")
	if bracketed || len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

// DisplayOrigin returns the ASCII authority for a storage diagnostic.
// The request still uses the original origin.
func DisplayOrigin(raw string) string {
	return displayOrigin(raw, true)
}

func displayOrigin(raw string, allowIDNA bool) string {
	u, err := url.Parse(raw)
	if err != nil || strings.ContainsAny(raw, "?#") || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return ""
	}
	if allowIDNA && strings.ContainsFunc(u.Host, func(r rune) bool { return r > unicode.MaxASCII }) {
		host, err := idna.Lookup.ToASCII(u.Hostname())
		if err != nil || strings.HasPrefix(u.Host, "[") {
			return ""
		}
		u.Host = host + strings.TrimPrefix(u.Host, u.Hostname())
	}
	if !SafeHTTPSHost(u) {
		return ""
	}
	return strings.TrimSuffix(u.Host, ":")
}

// Effective never includes secret contents, file locations, issuer or client IDs.
func (c Config) Effective() map[string]any {
	b, _ := json.Marshal(c)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for k, value := range m {
		address, _ := value.(string)
		switch {
		case strings.Contains(k, "file"), strings.HasPrefix(k, "oidc_"),
			k == "public_origin" && (displayOrigin(address, false) == "" || strings.HasSuffix(address, "/")),
			k == "trusted_proxies" && c.validateTrustedProxies() != nil,
			strings.HasSuffix(k, "_address") && DisplayAddress(address) == "":
			m[k] = "[REDACTED]"
		}
	}
	return m
}
