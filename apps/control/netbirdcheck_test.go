package control

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// pointCheck sends a check's handshakes to the test front and gives it the
// test roots and clock.
func pointCheck(check *frontCheck, front *testFront, roots *x509.CertPool, now time.Time) *frontCheck {
	address := front.listener.Addr().String()
	check.dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	check.roots = roots
	check.now = func() time.Time { return now }
	return check
}

// testCheckPair builds the public origin check and the NetBird check on one
// registry, as control does, each pointed at its own test front.
func testCheckPair(t *testing.T, front, netbird *testFront, frontRoots, netbirdRoots *x509.CertPool, now time.Time) (*frontCheck, *frontCheck, *prometheus.Registry) {
	t.Helper()
	registry := prometheus.NewRegistry()
	public, err := newFrontCheck("https://vpn.example.com", time.Hour, registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	management, err := newNetBirdCheck("https://vpn.example.com", "https://netbird.example.com/api", time.Hour, registry, nil)
	if err != nil || management == nil {
		t.Fatalf("NetBird check = %v, %v, want one for a host public_origin does not cover", management, err)
	}
	if management.host != "netbird.example.com" || management.address != "netbird.example.com:443" {
		t.Fatalf("NetBird check for %q dials %q", management.host, management.address)
	}
	return pointCheck(public, front, frontRoots, now), pointCheck(management, netbird, netbirdRoots, now), registry
}

// registered reports whether the registry already holds a collector named
// name: registering another under that name fails exactly then.
func registered(t *testing.T, registry *prometheus.Registry, name string) bool {
	t.Helper()
	probe := prometheus.NewGauge(prometheus.GaugeOpts{Name: name, Help: "TEST-ONLY probe"})
	if err := registry.Register(probe); err != nil {
		return true
	}
	registry.Unregister(probe)
	return false
}

func TestAPI01_NetBirdCheckExportsItsOwnGaugesBesideTheFrontCheck(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	frontPKI := issueFrontChain(t, "vpn.example.com", base, 90, 30)
	netbirdPKI := issueFrontChain(t, "netbird.example.com", base, 60, 45)
	front, netbird := startTestFront(t, frontPKI.chain), startTestFront(t, netbirdPKI.chain)
	public, management, registry := testCheckPair(t, front, netbird, frontPKI.roots, netbirdPKI.roots, base)
	if err := public.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := management.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := frontValues(t, registry, "vpn.example.com")
	if len(got) != 2 || got[frontCheckMetric] != 1 || got[frontCertificateMetric] != float64(base.Add(30*day).Unix()) {
		t.Fatalf("public origin gauges = %v, want success 1 and its own intermediate's expiry only", got)
	}
	got = frontValues(t, registry, "netbird.example.com")
	if len(got) != 2 || got[netbirdCheckMetric] != 1 || got[netbirdCertificateMetric] != float64(base.Add(45*day).Unix()) {
		t.Fatalf("NetBird gauges = %v, want success 1 and its own intermediate's expiry only", got)
	}
	select {
	case n := <-netbird.received:
		if n != 0 {
			t.Fatalf("the NetBird check sent %d application bytes, want none", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the NetBird check did not close its connection")
	}
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	help := map[string]string{}
	for _, family := range families {
		help[family.GetName()] = family.GetHelp()
	}
	want := map[string]string{
		frontCertificateMetric:   "Earliest NotAfter, in Unix seconds, of the chain the HTTPS front at public_origin presented at the last check that received one: the verified chain without its trust anchor, or every certificate served when verification failed.",
		frontCheckMetric:         "1 when the last TLS handshake to public_origin verified against the system roots for its host name, 0 when it failed or did not connect.",
		netbirdCertificateMetric: "Earliest NotAfter, in Unix seconds, of the chain the NetBird management host from netbird_url presented at the last check that received one: the verified chain without its trust anchor, or every certificate served when verification failed.",
		netbirdCheckMetric:       "1 when the last TLS handshake to the NetBird management host from netbird_url verified against the system roots for its host name, 0 when it failed or did not connect.",
	}
	if len(help) != len(want) {
		t.Fatalf("gathered %v, want exactly the four check gauges", help)
	}
	for name, text := range want {
		if help[name] != text {
			t.Fatalf("help for %s = %q, want %q", name, help[name], text)
		}
	}
	if frontCertificateMetric != "fvpn_control_public_origin_tls_not_after_seconds" || frontCheckMetric != "fvpn_control_public_origin_tls_check_success" || netbirdCertificateMetric != "fvpn_control_netbird_tls_not_after_seconds" || netbirdCheckMetric != "fvpn_control_netbird_tls_check_success" {
		t.Fatal("a check gauge was renamed")
	}
}

func TestAPI01_NetBirdCheckIsSkippedWhenPublicOriginCoversItsHost(t *testing.T) {
	seconds := 300
	for _, tc := range []struct {
		origin, netbirdURL string
		started            bool
	}{
		{"https://vpn.example.com", "https://vpn.example.com/api", false},
		{"https://vpn.example.com", "https://vpn.example.com:443/api", false},
		{"https://vpn.example.com:443", "https://vpn.example.com/api/", false},
		{"https://VPN.Example.com", "https://vpn.example.com/api", false},
		{"https://vpn.example.com:8443", "https://vpn.example.com:8443/api", false},
		{"https://192.0.2.10", "https://192.0.2.10:443/api", false},
		{"https://vpn.example.com.", "https://vpn.example.com/api", false},
		{"https://vpn.example.com", "https://VPN.example.com.:443/api", false},
		{"https://vpn.example.com:0443", "https://vpn.example.com/api", false},
		{"https://[2001:db8::1]", "https://[2001:DB8:0:0::1]:443/api", false},
		{"https://[::ffff:192.0.2.10]", "https://192.0.2.10/api", false},
		{"https://[2001:db8::1]", "https://[2001:db8::2]/api", true},
		{"https://vpn.example.com", "https://vpn.example.com:8443/api", true},
		{"https://vpn.example.com:8443", "https://vpn.example.com/api", true},
		{"https://vpn.example.com", "https://netbird.example.com/api", true},
	} {
		registry := prometheus.NewRegistry()
		run, err := netbirdCheckRunner(tc.origin, tc.netbirdURL, &seconds, registry, nil)
		if err != nil || (run != nil) != tc.started {
			t.Fatalf("public_origin %q, netbird_url %q: runner %v, %v; want started=%v", tc.origin, tc.netbirdURL, run != nil, err, tc.started)
		}
		for _, name := range []string{netbirdCertificateMetric, netbirdCheckMetric} {
			if registered(t, registry, name) != tc.started {
				t.Fatalf("public_origin %q, netbird_url %q: %s registered=%v, want %v", tc.origin, tc.netbirdURL, name, !tc.started, tc.started)
			}
		}
	}
}

func TestAPI01_NetBirdCheckIsSkippedWithoutAMembersConfigOrAnHTTPSNetBirdURL(t *testing.T) {
	seconds := 300
	registry := prometheus.NewRegistry()
	if run, err := netbirdCheckRunner("https://vpn.example.com", "https://netbird.example.com/api", nil, registry, nil); run != nil || err != nil {
		t.Fatalf("runner = %v, %v, want none when public_origin_tls_check_seconds is absent", run != nil, err)
	}
	for netbirdURL, reason := range map[string]string{
		"":                               "",
		"http://netbird.example.com/api": "not_https_url",
		"https://:443/api":               "not_https_url",
		"netbird.example.com":            "not_https_url",
		"https://bücher.example/api":     "host_not_ascii",
		"https://%ff.example.com/api":    "host_not_ascii",
	} {
		var out strings.Builder
		run, err := netbirdCheckRunner("https://vpn.example.com", netbirdURL, &seconds, registry, slog.New(slog.NewTextHandler(&out, nil)))
		if run != nil || err != nil {
			t.Fatalf("netbird_url %q: runner %v, %v, want none", netbirdURL, run != nil, err)
		}
		logged := out.String()
		if reason == "" {
			if logged != "" {
				t.Fatalf("netbird_url %q: logged %q, want nothing without a members configuration", netbirdURL, logged)
			}
			continue
		}
		if !strings.Contains(logged, `msg="NetBird management TLS check not started"`) || !strings.Contains(logged, "reason="+reason) || strings.Contains(logged, "example") || strings.Contains(logged, "host=") {
			t.Fatalf("netbird_url %q: logged %q, want the fixed message and reason %s without the host", netbirdURL, logged, reason)
		}
	}
	for _, name := range []string{netbirdCertificateMetric, netbirdCheckMetric} {
		if registered(t, registry, name) {
			t.Fatalf("a skipped NetBird check registered %s", name)
		}
	}

	// Control composed without the members domain has no members configuration:
	// the front check starts and the NetBird check does not.
	c, _ := metricsConfig(t)
	if c.MembersConfigFile != "" {
		t.Fatal("the composition test configuration names a members configuration")
	}
	c.PublicOrigin = "https://vpn.example.com"
	c.PublicOriginTLSCheckSeconds = &seconds
	registry = prometheus.NewRegistry()
	if _, err := Servers(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Browser: &auth.Browser{}, Metrics: registry}, Domain{Name: "TEST-no-members", Build: func(context.Context, Dependencies) (Built, error) { return Built{}, nil }}); err != nil {
		t.Fatal(err)
	}
	if !registered(t, registry, frontCheckMetric) || registered(t, registry, netbirdCheckMetric) || registered(t, registry, netbirdCertificateMetric) {
		t.Fatal("without a members configuration control must run the front check alone")
	}
	// The members domain itself cannot start without one, so control as
	// shipped always has a netbird_url.
	if _, err := members().Build(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Metrics: prometheus.NewRegistry()}); err == nil || !strings.HasPrefix(err.Error(), "members_config_file:") {
		t.Fatalf("members domain without members_config_file: %v, want an error naming it", err)
	}
}

func TestAPI01_NetBirdCheckFailureLeavesTheFrontGaugesAlone(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	frontPKI := issueFrontChain(t, "vpn.example.com", base, 90, 30)
	netbirdPKI := issueFrontChain(t, "netbird.example.com", base, 60, 45)
	checkBoth := func(public, management *frontCheck) (error, error) {
		return public.check(t.Context()), management.check(t.Context())
	}

	front, netbird := startTestFront(t, frontPKI.chain), startTestFront(t, netbirdPKI.chain)
	public, management, registry := testCheckPair(t, front, netbird, frontPKI.roots, netbirdPKI.roots, base)
	if publicErr, netbirdErr := checkBoth(public, management); publicErr != nil || netbirdErr != nil {
		t.Fatal(publicErr, netbirdErr)
	}
	_ = netbird.listener.Close()
	publicErr, netbirdErr := checkBoth(public, management)
	if publicErr != nil || netbirdErr == nil || frontFailureReason(netbirdErr) != "connect" || !strings.Contains(netbirdErr.Error(), "connect to netbird.example.com:443") {
		t.Fatalf("errors = %v, %v; want the NetBird host alone unreachable", publicErr, netbirdErr)
	}
	if got := frontValues(t, registry, "vpn.example.com"); len(got) != 2 || got[frontCheckMetric] != 1 || got[frontCertificateMetric] != float64(base.Add(30*day).Unix()) {
		t.Fatalf("public origin gauges = %v after a NetBird failure, want them unchanged", got)
	}
	if got := frontValues(t, registry, "netbird.example.com"); len(got) != 2 || got[netbirdCheckMetric] != 0 || got[netbirdCertificateMetric] != float64(base.Add(45*day).Unix()) {
		t.Fatalf("NetBird gauges = %v, want success 0 and the last expiry kept", got)
	}

	// The other way round: the front fails verification, NetBird passes.
	front, netbird = startTestFront(t, frontPKI.chain), startTestFront(t, netbirdPKI.chain)
	public, management, registry = testCheckPair(t, front, netbird, x509.NewCertPool(), netbirdPKI.roots, base)
	publicErr, netbirdErr = checkBoth(public, management)
	if publicErr == nil || frontFailureReason(publicErr) != "unknown_authority" || netbirdErr != nil {
		t.Fatalf("errors = %v, %v; want the front alone failing verification", publicErr, netbirdErr)
	}
	if got := frontValues(t, registry, "vpn.example.com"); len(got) != 2 || got[frontCheckMetric] != 0 || got[frontCertificateMetric] != float64(base.Add(30*day).Unix()) {
		t.Fatalf("public origin gauges = %v, want success 0 and its served expiry", got)
	}
	if got := frontValues(t, registry, "netbird.example.com"); len(got) != 2 || got[netbirdCheckMetric] != 1 || got[netbirdCertificateMetric] != float64(base.Add(45*day).Unix()) {
		t.Fatalf("NetBird gauges = %v after a front failure, want success 1 and its own expiry", got)
	}
}

// The NetBird check logs its own fixed messages, never the public origin's,
// and like the front check names a reason, never the TLS error text.
func TestSEC02_NetBirdCheckLogsItsOwnMessagesAndAReasonNotTheTLSError(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	pki := issueFrontChain(t, "attacker-chosen.example.net", base, 90, 30)
	netbird := startTestFront(t, pki.chain)
	var out strings.Builder
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return out.Write(p)
	}), nil))
	management, err := newNetBirdCheck("https://vpn.example.com", "https://netbird.example.com/api", time.Hour, prometheus.NewRegistry(), logger)
	if err != nil || management == nil {
		t.Fatal(management, err)
	}
	pointCheck(management, netbird, pki.roots, base)
	err = management.check(t.Context())
	if err == nil || !strings.Contains(err.Error(), "attacker-chosen.example.net") {
		t.Fatalf("error = %v, want the hostname error this test guards against logging", err)
	}
	management.log(t.Context(), err)
	management.log(t.Context(), nil)
	management.log(t.Context(), nil)
	mu.Lock()
	logged := out.String()
	mu.Unlock()
	if strings.Contains(logged, "attacker-chosen") || strings.Contains(logged, "public origin") {
		t.Fatalf("log = %q, want neither the TLS error nor the public origin's messages", logged)
	}
	lines := strings.Split(strings.TrimSpace(logged), "\n")
	if len(lines) != 2 ||
		!strings.Contains(lines[0], `msg="NetBird management TLS check failed" host=netbird.example.com reason=hostname`) ||
		!strings.Contains(lines[1], `msg="NetBird management TLS check passed" host=netbird.example.com`) {
		t.Fatalf("log = %q, want one failure with host and reason, then one pass", logged)
	}
}

// writeMembersConfig writes a members configuration with TEST-ONLY secrets
// whose netbird_url is netbirdURL, and returns its path.
func writeMembersConfig(t *testing.T, netbirdURL string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	vaultKey := make([]byte, 32)
	if _, err := rand.Read(vaultKey); err != nil {
		t.Fatal(err)
	}
	zero, live := 0, false
	members := config.Members{Provider: "stripe", APIKeyFile: write("payment-key", []byte("TEST-ONLY synthetic key")), WebhookSecretFiles: []string{write("webhook-secret", []byte("TEST-ONLY synthetic secret"))}, VaultActiveKey: "TEST-ONLY", VaultKeyFiles: map[string]string{"TEST-ONLY": write("vault-key", vaultKey)}, LiveMode: &live, PriceIDs: []string{"TEST-ONLY-price"}, ReturnURLs: []string{"https://vpn.example.com/billing/return"}, FullRefundPolicy: "revoke_original_period", GraceSeconds: &zero, TrialMaxSeconds: &zero, GrantMaxSeconds: 86400, DeviceLimit: 3, PortalTTLSeconds: 60, BillingLeaseSeconds: 60, MaxWebhookBytes: 1 << 20, ReconcileSeconds: 3600, DeviceSyncSeconds: 3600, NetBirdURL: netbirdURL, NetBirdDeployment: "TEST-ONLY", NetBirdTokenFile: write("netbird-key", []byte("TEST-ONLY synthetic token")), OverlayScope: "TEST-ONLY"}
	raw, err := json.Marshal(members)
	if err != nil {
		t.Fatal(err)
	}
	return write("members.json", raw)
}

// The members domain, which loads netbird_url, starts the NetBird check only
// with the setting present and only for a host public_origin does not cover.
// The identity provider here shares public_origin's host, so its check never
// starts; issuercheck_test.go covers it.
func TestAPI01_MembersDomainStartsTheNetBirdCheckOnlyWhenItAddsAHost(t *testing.T) {
	seconds := 300
	for _, tc := range []struct {
		name       string
		netbirdURL string
		seconds    *int
		runners    int
	}{
		{"setting absent", "https://netbird.example.com/api", nil, 0},
		{"NetBird host", "https://netbird.example.com/api", &seconds, 1},
		{"public origin host", "https://vpn.example.com/api", &seconds, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Defaults()
			c.PublicOrigin = "https://vpn.example.com"
			c.OIDCIssuer = "https://vpn.example.com/oauth2"
			c.PublicOriginTLSCheckSeconds = tc.seconds
			c.MembersConfigFile = writeMembersConfig(t, tc.netbirdURL)
			registry := prometheus.NewRegistry()
			built, err := members().Build(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Metrics: registry})
			if err != nil {
				t.Fatal(err)
			}
			if len(built.Runners) != tc.runners || registered(t, registry, netbirdCheckMetric) != (tc.runners == 1) || registered(t, registry, issuerCheckMetric) {
				t.Fatalf("members domain built %d runners, want %d with the NetBird gauges registered only then and the issuer gauges never", len(built.Runners), tc.runners)
			}
		})
	}
}

// Through Servers and Run with the members domain: control checks both the
// front at public_origin and the NetBird management host from netbird_url and
// exports each pair of gauges on the metrics listener. Neither test chain is in
// the system roots, so both report success 0 with the expiry each served. The
// identity provider shares the front, so its check does not start.
func TestAPI01_ControlExportsTheNetBirdCheckOnItsMetricsListener(t *testing.T) {
	c, _ := metricsConfig(t)
	pair, err := tls.LoadX509KeyPair(c.TLSCertificateFile, c.TLSKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	served, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pki := issueFrontChain(t, "netbird.example.com", time.Now(), 60, 45)
	var netbirdExpiry time.Time
	for _, der := range pki.chain.Certificate {
		certificate, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		if netbirdExpiry.IsZero() || certificate.NotAfter.Before(netbirdExpiry) {
			netbirdExpiry = certificate.NotAfter
		}
	}
	front, netbird := startTestFront(t, pair), startTestFront(t, pki.chain)
	c.PublicOrigin = "https://" + front.listener.Addr().String()
	c.OIDCIssuer = c.PublicOrigin + "/oauth2"
	c.MembersConfigFile = writeMembersConfig(t, "https://"+netbird.listener.Addr().String()+"/api")
	seconds := 300
	c.PublicOriginTLSCheckSeconds = &seconds
	logs := listenerLog{Handler: slog.NewTextHandler(io.Discard, nil), bound: make(chan boundListener, 3)}
	app, err := Servers(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Browser: &auth.Browser{}, Metrics: prometheus.NewRegistry(), Logger: slog.New(logs)}, members())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, app) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("control did not stop")
		}
	})
	var metricsAddress string
	for metricsAddress == "" {
		select {
		case bound := <-logs.bound:
			if bound.name == "metrics" {
				metricsAddress = bound.address
			}
		case <-time.After(5 * time.Second):
			t.Fatal("metrics listener did not start")
		}
	}
	want := map[string]float64{
		frontCheckMetric:         0,
		frontCertificateMetric:   float64(served.NotAfter.Unix()),
		netbirdCheckMetric:       0,
		netbirdCertificateMetric: float64(netbirdExpiry.Unix()),
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		values := scrapeSamples(t, "http://"+metricsAddress+"/metrics", `{host="127.0.0.1"}`, want)
		if len(values) == len(want) {
			for name, value := range want {
				if values[name] != value {
					t.Fatalf("%s = %v, want %v (all samples: %v)", name, values[name], value, values)
				}
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("check gauges missing from the metrics listener: %v", values)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// scrapeSamples reads the metrics listener and returns, by metric name, the
// samples of the metrics in names whose label set is labels.
func scrapeSamples(t *testing.T, address, labels string, names map[string]float64) map[string]float64 {
	t.Helper()
	response, err := (&http.Client{Timeout: time.Second}).Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	for _, line := range strings.Split(string(body), "\n") {
		for name := range names {
			value, ok := strings.CutPrefix(line, name+labels+" ")
			if !ok {
				continue
			}
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatal(line, err)
			}
			values[name] = parsed
		}
	}
	return values
}
