// Command bootstrap generates TEST ONLY admin credentials and initial
// AdGuardHome.yaml configurations for the local dev resolver stack in
// deploy/dev/adguard/.state/ (§12.2, §12.7).
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// DevStateCredentials holds TEST ONLY credentials written to .state/credentials.json.
type DevStateCredentials struct {
	Comment  string `json:"_comment"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func main() {
	stateDir := flag.String("state-dir", "", "Path to deploy/dev/adguard/.state directory")
	upstreamAddr := flag.String("upstream", "upstream:5353", "Upstream authoritative DNS server address")
	flag.Parse()
	fmt.Fprintln(os.Stderr, "TEST ONLY: local AdGuard Home bootstrap")

	if *stateDir == "" {
		fmt.Fprintln(os.Stderr, "error: --state-dir is required")
		os.Exit(1)
	}

	if err := run(*stateDir, *upstreamAddr); err != nil {
		fmt.Fprintf(os.Stderr, "bootstrap error: %v\n", err)
		os.Exit(1)
	}
}

func checkState(stateDir string) error {
	refusal := fmt.Errorf("TEST ONLY: --state-dir must be deploy/dev/adguard/.state or an empty FVPN_NETLAB=1 temporary directory without symlinks")
	dir, err := filepath.Abs(stateDir)
	if err != nil {
		return refusal
	}
	dev, err := filepath.Abs("deploy/dev/adguard/.state")
	if err != nil {
		return refusal
	}
	if dir != dev {
		rel, err := filepath.Rel(os.TempDir(), dir)
		if os.Getenv("FVPN_NETLAB") != "1" || err != nil || !filepath.IsLocal(rel) || rel == "." {
			return refusal
		}
		if resolved, err := filepath.EvalSymlinks(dir); err != nil || resolved != dir {
			return refusal
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			return refusal
		}
		return nil
	}
	// Check the existing parents before creating or reading any credentials.
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(dir)); err != nil || resolved != filepath.Dir(dir) {
		return refusal
	}
	for _, name := range []string{".", "credentials.json", "credentials.env", "resolver1", "resolver2", "resolver1/conf", "resolver2/conf", "resolver1/work", "resolver2/work", "resolver1/conf/AdGuardHome.yaml", "resolver2/conf/AdGuardHome.yaml"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return refusal
		}
	}
	return nil
}

func run(stateDir, upstreamAddr string) error {
	if err := checkState(stateDir); err != nil {
		return err
	}
	stateDir = filepath.Clean(stateDir)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("mkdir %s: %w", stateDir, err)
	}

	credsPath := filepath.Join(stateDir, "credentials.json")
	envPath := filepath.Join(stateDir, "credentials.env")

	var creds DevStateCredentials
	if raw, err := os.ReadFile(credsPath); err == nil {
		if json.Unmarshal(raw, &creds) != nil || !strings.HasPrefix(creds.Comment, "TEST ONLY") || creds.Username != "admin" || !strings.HasPrefix(creds.Password, "testonly-") {
			return fmt.Errorf("TEST ONLY: --state-dir contains unrecognized credentials")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("TEST ONLY: cannot read credentials in --state-dir")
	}

	if creds.Username == "" || creds.Password == "" {
		var randBytes [16]byte
		if _, err := rand.Read(randBytes[:]); err != nil {
			return fmt.Errorf("generate random password: %w", err)
		}
		// TEST ONLY - NOT A SECRET
		creds = DevStateCredentials{
			Comment:  "TEST ONLY - NOT A SECRET (auto-generated for local dev AdGuard Home resolvers)",
			Username: "admin",
			Password: "testonly-" + hex.EncodeToString(randBytes[:]),
		}
		credsJSON, err := json.MarshalIndent(creds, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(credsPath, append(credsJSON, '\n'), 0o600); err != nil {
			return fmt.Errorf("write %s: %w", credsPath, err)
		}
		envContent := fmt.Sprintf("# TEST ONLY - NOT A SECRET\nFVPN_DEV_ADGUARD_USER=%s\nFVPN_DEV_ADGUARD_PASS=%s\n", creds.Username, creds.Password)
		if err := os.WriteFile(envPath, []byte(envContent), 0o600); err != nil {
			return fmt.Errorf("write %s: %w", envPath, err)
		}
	}

	hashBytes, err := bcrypt.GenerateFromPassword([]byte(creds.Password), bcrypt.MinCost)
	if err != nil {
		return fmt.Errorf("bcrypt password: %w", err)
	}
	bcryptHash := string(hashBytes)

	for _, resolver := range []string{"resolver1", "resolver2"} {
		confDir := filepath.Join(stateDir, resolver, "conf")
		workDir := filepath.Join(stateDir, resolver, "work")
		if err := os.MkdirAll(confDir, 0o700); err != nil {
			return fmt.Errorf("mkdir %s: %w", confDir, err)
		}
		if err := os.MkdirAll(workDir, 0o700); err != nil {
			return fmt.Errorf("mkdir %s: %w", workDir, err)
		}
		confFile := filepath.Join(confDir, "AdGuardHome.yaml")
		cfgContent := renderAdGuardConfig(creds.Username, bcryptHash, upstreamAddr)
		if err := os.WriteFile(confFile, []byte(cfgContent), 0o600); err != nil {
			return fmt.Errorf("write %s: %w", confFile, err)
		}
	}

	return nil
}

func renderAdGuardConfig(username, bcryptHash, upstreamAddr string) string {
	return fmt.Sprintf(`# TEST ONLY - NOT A SECRET
# Generated by internal/dnspolicy/cmd/bootstrap for local dev testing (§12.2, §12.7).
http:
  pprof:
    port: 6060
    enabled: false
  address: 0.0.0.0:8080
  session_ttl: 720h
users:
  - name: %s
    password: %s
auth_attempts: 5
block_auth_min: 15
http_proxy: ""
language: ""
theme: auto
dns:
  bind_hosts:
    - 0.0.0.0
  port: 5353
  anonymize_client_ip: true
  ratelimit: 0
  ratelimit_subnet_len_ipv4: 24
  ratelimit_subnet_len_ipv6: 56
  ratelimit_whitelist: []
  refuse_any: true
  upstream_dns:
    - %s
  upstream_dns_file: ""
  bootstrap_dns:
    - 127.0.0.11:53
  fallback_dns: []
  upstream_mode: load_balance
  fastest_timeout: 1s
  allowed_clients:
    - 127.0.0.0/8
    - ::1/128
    - 10.0.0.0/8
    - 172.16.0.0/12
    - 192.168.0.0/16
    - 100.64.0.0/10
  disallowed_clients: []
  blocked_hosts:
    - version.bind
    - id.server
    - hostname.bind
  trusted_proxies:
    - 127.0.0.0/8
    - ::1/128
  cache_size: 4194304
  cache_ttl_min: 0
  cache_ttl_max: 0
  cache_optimistic: false
  bogus_nxdomain: []
  aaaa_disabled: false
  enable_dnssec: false
  edns_client_subnet:
    custom_ip: ""
    enabled: false
    use_custom: false
  max_goroutines: 300
  handle_ddr: true
  ipset: []
  ipset_file: ""
  bootstrap_prefer_ipv6: false
  upstream_timeout: 5s
  private_networks: []
  use_private_ptr_resolvers: false
  local_ptr_upstreams: []
  use_dns64: false
  dns64_prefixes: []
  serve_http3: false
  use_http3_upstreams: false
  serve_plain_dns: true
  hostsfile_enabled: false
tls:
  enabled: false
  server_name: ""
  force_https: false
  port_https: 443
  port_dns_over_tls: 853
  port_dns_over_quic: 853
  port_dnscrypt: 0
  dnscrypt_config_file: ""
  allow_unencrypted_doh: false
  certificate_chain: ""
  private_key: ""
  certificate_path: ""
  private_key_path: ""
  strict_sni_check: false
querylog:
  dir_path: ""
  ignored: []
  interval: 24h
  size_memory: 0
  enabled: false
  file_enabled: false
statistics:
  dir_path: ""
  ignored: []
  interval: 24h
  enabled: false
filters: []
whitelist_filters: []
user_rules: []
dhcp:
  enabled: false
  interface_name: ""
  local_domain_name: lan
  dhcpv4:
    gateway_ip: ""
    subnet_mask: ""
    range_start: ""
    range_end: ""
    lease_duration: 86400
    icmp_timeout_msec: 1000
    options: []
  dhcpv6:
    range_start: ""
    lease_duration: 86400
    ra_slaac_only: false
    ra_allow_slaac: false
filtering:
  blocking_ipv4: ""
  blocking_ipv6: ""
  blocked_services:
    schedule:
      time_zone: UTC
    ids: []
  protection_disabled_until: null
  safe_search:
    enabled: false
    bing: false
    duckduckgo: false
    ecosia: false
    google: false
    pixabay: false
    yandex: false
    youtube: false
  blocking_mode: nxdomain
  parental_block_host: family-block.dns.adguard.com
  safebrowsing_block_host: standard-block.dns.adguard.com
  rewrites: []
  safebrowsing_cache_size: 0
  safesearch_cache_size: 0
  parental_cache_size: 0
  cache_time: 30
  filters_update_interval: 0
  blocked_response_ttl: 60
  filtering_enabled: true
  parental_enabled: false
  safebrowsing_enabled: false
  protection_enabled: true
clients:
  runtime_sources:
    whois: false
    arp: false
    rdns: false
    dhcp: false
    hosts: false
  persistent: []
log:
  enabled: true
  file: ""
  max_backups: 0
  max_size: 100
  max_age: 3
  compress: false
  local_time: false
  verbose: false
os:
  group: ""
  user: ""
  rlimit_nofile: 0
schema_version: 29
`, username, bcryptHash, upstreamAddr)
}
