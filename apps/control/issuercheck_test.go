package control

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// testCheckTrio builds the public origin, NetBird and identity provider checks
// on one registry, as control does, each pointed at its own test front.
func testCheckTrio(t *testing.T, fronts [3]*testFront, roots [3]*x509.CertPool, now time.Time) ([3]*frontCheck, *prometheus.Registry) {
	t.Helper()
	registry := prometheus.NewRegistry()
	public, err := newFrontCheck("https://vpn.example.com", time.Hour, registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	management, err := newNetBirdCheck("https://vpn.example.com", "https://netbird.example.com/api", time.Hour, registry, nil)
	if err != nil || management == nil {
		t.Fatalf("NetBird check = %v, %v", management, err)
	}
	identity, err := newIssuerCheck("https://vpn.example.com", "https://netbird.example.com/api", "https://id.example.com/realms/members", time.Hour, registry, nil)
	if err != nil || identity == nil {
		t.Fatalf("identity provider check = %v, %v, want one for a host neither other check covers", identity, err)
	}
	if identity.host != "id.example.com" || identity.address != "id.example.com:443" {
		t.Fatalf("identity provider check for %q dials %q", identity.host, identity.address)
	}
	checks := [3]*frontCheck{public, management, identity}
	for i := range checks {
		pointCheck(checks[i], fronts[i], roots[i], now)
	}
	return checks, registry
}

func TestAPI01_IssuerCheckExportsItsOwnGaugesBesideTheOtherChecks(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	frontPKI := issueFrontChain(t, "vpn.example.com", base, 90, 30)
	netbirdPKI := issueFrontChain(t, "netbird.example.com", base, 60, 45)
	issuerPKI := issueFrontChain(t, "id.example.com", base, 50, 20)
	fronts := [3]*testFront{startTestFront(t, frontPKI.chain), startTestFront(t, netbirdPKI.chain), startTestFront(t, issuerPKI.chain)}
	checks, registry := testCheckTrio(t, fronts, [3]*x509.CertPool{frontPKI.roots, netbirdPKI.roots, issuerPKI.roots}, base)
	for _, check := range checks {
		if err := check.check(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for host, want := range map[string]map[string]float64{
		"vpn.example.com":     {frontCheckMetric: 1, frontCertificateMetric: float64(base.Add(30 * day).Unix())},
		"netbird.example.com": {netbirdCheckMetric: 1, netbirdCertificateMetric: float64(base.Add(45 * day).Unix())},
		"id.example.com":      {issuerCheckMetric: 1, issuerCertificateMetric: float64(base.Add(20 * day).Unix())},
	} {
		got := frontValues(t, registry, host)
		if len(got) != len(want) {
			t.Fatalf("%s gauges = %v, want %v", host, got, want)
		}
		for name, value := range want {
			if got[name] != value {
				t.Fatalf("%s gauges = %v, want %v", host, got, want)
			}
		}
	}
	select {
	case n := <-fronts[2].received:
		if n != 0 {
			t.Fatalf("the identity provider check sent %d application bytes, want none", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the identity provider check did not close its connection")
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
		issuerCertificateMetric: "Earliest NotAfter, in Unix seconds, of the chain the identity provider host from oidc_issuer presented at the last check that received one: the verified chain without its trust anchor, or every certificate served when verification failed.",
		issuerCheckMetric:       "1 when the last TLS handshake to the identity provider host from oidc_issuer verified against the system roots for its host name, 0 when it failed or did not connect.",
	}
	if len(help) != 6 {
		t.Fatalf("gathered %v, want exactly the six check gauges", help)
	}
	for name, text := range want {
		if help[name] != text {
			t.Fatalf("help for %s = %q, want %q", name, help[name], text)
		}
	}
	if issuerCertificateMetric != "fvpn_control_oidc_issuer_tls_not_after_seconds" || issuerCheckMetric != "fvpn_control_oidc_issuer_tls_check_success" {
		t.Fatal("an identity provider check gauge was renamed")
	}

	// An unreachable identity provider sets its own success gauge to 0, keeps
	// its last expiry and leaves the other checks' gauges alone.
	_ = fronts[2].listener.Close()
	for i, check := range checks {
		err := check.check(t.Context())
		if i < 2 && err != nil {
			t.Fatal(err)
		}
		if i == 2 && (err == nil || frontFailureReason(err) != "connect" || !strings.Contains(err.Error(), "connect to id.example.com:443")) {
			t.Fatalf("identity provider check error = %v, want it alone unreachable", err)
		}
	}
	if got := frontValues(t, registry, "id.example.com"); got[issuerCheckMetric] != 0 || got[issuerCertificateMetric] != float64(base.Add(20*day).Unix()) {
		t.Fatalf("identity provider gauges = %v, want success 0 and the last expiry kept", got)
	}
	if got := frontValues(t, registry, "vpn.example.com"); got[frontCheckMetric] != 1 {
		t.Fatalf("public origin gauges = %v after an identity provider failure, want them unchanged", got)
	}
	if got := frontValues(t, registry, "netbird.example.com"); got[netbirdCheckMetric] != 1 {
		t.Fatalf("NetBird gauges = %v after an identity provider failure, want them unchanged", got)
	}
}

func TestAPI01_IssuerCheckIsSkippedWhenAnotherCheckCoversItsHost(t *testing.T) {
	seconds := 300
	for _, tc := range []struct {
		origin, netbirdURL, issuer string
		started                    bool
	}{
		{"https://vpn.example.com", "https://netbird.example.com/api", "https://vpn.example.com", false},
		{"https://vpn.example.com", "https://netbird.example.com/api", "https://vpn.example.com/oauth2", false},
		{"https://vpn.example.com:443", "https://netbird.example.com/api", "https://vpn.example.com/oauth2", false},
		{"https://vpn.example.com", "https://netbird.example.com/api", "https://netbird.example.com/oauth2", false},
		{"https://vpn.example.com", "https://netbird.example.com:443/api", "https://netbird.example.com/oauth2", false},
		{"https://vpn.example.com", "https://NetBird.example.com./api", "https://netbird.example.com/oauth2", false},
		{"https://vpn.example.com", "https://[2001:db8::1]/api", "https://[2001:db8:0:0::1]/oauth2", false},
		{"https://vpn.example.com", "https://vpn.example.com/api", "https://vpn.example.com/oauth2", false},
		{"https://vpn.example.com", "https://netbird.example.com/api", "https://id.example.com", true},
		{"https://vpn.example.com", "https://netbird.example.com/api", "https://netbird.example.com:8443/oauth2", true},
		{"https://vpn.example.com", "https://netbird.example.com/api", "https://vpn.example.com:8443", true},
		{"https://vpn.example.com", "", "https://id.example.com", true},
		// A NetBird URL its own check cannot start for covers nothing.
		{"https://vpn.example.com", "http://netbird.example.com/api", "https://netbird.example.com/oauth2", true},
	} {
		registry := prometheus.NewRegistry()
		var out strings.Builder
		run, err := issuerCheckRunner(tc.origin, tc.netbirdURL, tc.issuer, &seconds, registry, slog.New(slog.NewTextHandler(&out, nil)))
		if err != nil || (run != nil) != tc.started {
			t.Fatalf("public_origin %q, netbird_url %q, oidc_issuer %q: runner %v, %v; want started=%v", tc.origin, tc.netbirdURL, tc.issuer, run != nil, err, tc.started)
		}
		// A covered endpoint is not a misconfiguration, so it logs nothing.
		if logged := out.String(); logged != "" {
			t.Fatalf("oidc_issuer %q: logged %q, want nothing", tc.issuer, logged)
		}
		for _, name := range []string{issuerCertificateMetric, issuerCheckMetric} {
			if registered(t, registry, name) != tc.started {
				t.Fatalf("oidc_issuer %q: %s registered=%v, want %v", tc.issuer, name, !tc.started, tc.started)
			}
		}
	}
}

func TestAPI01_IssuerCheckIsSkippedWithoutTheSettingOrAnHTTPSIssuer(t *testing.T) {
	seconds := 300
	registry := prometheus.NewRegistry()
	if run, err := issuerCheckRunner("https://vpn.example.com", "", "https://id.example.com", nil, registry, nil); run != nil || err != nil {
		t.Fatalf("runner = %v, %v, want none when public_origin_tls_check_seconds is absent", run != nil, err)
	}
	for issuer, reason := range map[string]string{
		"":                         "",
		"http://id.example.com":    "not_https_url",
		"https://:443/oauth2":      "not_https_url",
		"id.example.com":           "not_https_url",
		"https://bücher.example":   "host_not_ascii",
		"https://%ff.example.com/": "host_not_ascii",
	} {
		var out strings.Builder
		run, err := issuerCheckRunner("https://vpn.example.com", "https://netbird.example.com/api", issuer, &seconds, registry, slog.New(slog.NewTextHandler(&out, nil)))
		if run != nil || err != nil {
			t.Fatalf("oidc_issuer %q: runner %v, %v, want none", issuer, run != nil, err)
		}
		logged := out.String()
		if reason == "" {
			if logged != "" {
				t.Fatalf("oidc_issuer %q: logged %q, want nothing without an issuer", issuer, logged)
			}
			continue
		}
		if !strings.Contains(logged, `msg="identity provider TLS check not started"`) || !strings.Contains(logged, "reason="+reason) || strings.Contains(logged, "example") || strings.Contains(logged, "host=") || strings.Contains(logged, "NetBird") {
			t.Fatalf("oidc_issuer %q: logged %q, want the fixed message and reason %s without the host", issuer, logged, reason)
		}
	}
	for _, name := range []string{issuerCertificateMetric, issuerCheckMetric} {
		if registered(t, registry, name) {
			t.Fatalf("a skipped identity provider check registered %s", name)
		}
	}
}

// The identity provider check logs its own fixed messages, never another
// check's, and names a reason, never the TLS error text.
func TestSEC02_IssuerCheckLogsItsOwnMessagesAndAReasonNotTheTLSError(t *testing.T) {
	base := time.Date(2027, 3, 5, 12, 0, 0, 0, time.UTC)
	pki := issueFrontChain(t, "attacker-chosen.example.net", base, 90, 30)
	issuer := startTestFront(t, pki.chain)
	var out strings.Builder
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return out.Write(p)
	}), nil))
	identity, err := newIssuerCheck("https://vpn.example.com", "https://netbird.example.com/api", "https://id.example.com", time.Hour, prometheus.NewRegistry(), logger)
	if err != nil || identity == nil {
		t.Fatal(identity, err)
	}
	pointCheck(identity, issuer, pki.roots, base)
	err = identity.check(t.Context())
	if err == nil || !strings.Contains(err.Error(), "attacker-chosen.example.net") {
		t.Fatalf("error = %v, want the hostname error this test guards against logging", err)
	}
	identity.log(t.Context(), err)
	identity.log(t.Context(), nil)
	identity.log(t.Context(), nil)
	mu.Lock()
	logged := out.String()
	mu.Unlock()
	if strings.Contains(logged, "attacker-chosen") || strings.Contains(logged, "public origin") || strings.Contains(logged, "NetBird") {
		t.Fatalf("log = %q, want neither the TLS error nor another check's messages", logged)
	}
	lines := strings.Split(strings.TrimSpace(logged), "\n")
	if len(lines) != 2 ||
		!strings.Contains(lines[0], `msg="identity provider TLS check failed" host=id.example.com reason=hostname`) ||
		!strings.Contains(lines[1], `msg="identity provider TLS check passed" host=id.example.com`) {
		t.Fatalf("log = %q, want one failure with host and reason, then one pass", logged)
	}
}

// The members domain, which loads netbird_url, starts the identity provider
// check only with the setting present and only for a host neither the front
// check nor the NetBird check covers.
func TestAPI01_MembersDomainStartsTheIssuerCheckOnlyWhenItAddsAHost(t *testing.T) {
	seconds := 300
	for _, tc := range []struct {
		name               string
		netbirdURL, issuer string
		seconds            *int
		netbird, identity  bool
	}{
		{"setting absent", "https://netbird.example.com/api", "https://id.example.com", nil, false, false},
		{"own host", "https://netbird.example.com/api", "https://id.example.com", &seconds, true, true},
		{"NetBird's embedded issuer", "https://netbird.example.com/api", "https://netbird.example.com/oauth2", &seconds, true, false},
		{"public origin host", "https://netbird.example.com/api", "https://vpn.example.com/oauth2", &seconds, true, false},
		{"NetBird on the public origin", "https://vpn.example.com/api", "https://id.example.com", &seconds, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Defaults()
			c.PublicOrigin = "https://vpn.example.com"
			c.OIDCIssuer = tc.issuer
			c.PublicOriginTLSCheckSeconds = tc.seconds
			c.MembersConfigFile = writeMembersConfig(t, tc.netbirdURL)
			registry := prometheus.NewRegistry()
			built, err := members().Build(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Metrics: registry})
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			for _, started := range []bool{tc.netbird, tc.identity} {
				if started {
					want++
				}
			}
			if len(built.Runners) != want || registered(t, registry, netbirdCheckMetric) != tc.netbird || registered(t, registry, issuerCheckMetric) != tc.identity || registered(t, registry, issuerCertificateMetric) != tc.identity {
				t.Fatalf("members domain built %d runners, want %d: NetBird check %v, identity provider check %v", len(built.Runners), want, tc.netbird, tc.identity)
			}
		})
	}
}

// Through Servers and Run with the members domain: control checks the front,
// the NetBird management host and the identity provider, each on its own port,
// and exports all three pairs of gauges on the metrics listener. No test chain
// is in the system roots, so each reports success 0 with the expiry it served.
func TestAPI01_ControlExportsTheIssuerCheckOnItsMetricsListener(t *testing.T) {
	c, _ := metricsConfig(t)
	pair, err := tls.LoadX509KeyPair(c.TLSCertificateFile, c.TLSKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	served, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	earliest := func(chain tls.Certificate) time.Time {
		var soonest time.Time
		for _, der := range chain.Certificate {
			certificate, err := x509.ParseCertificate(der)
			if err != nil {
				t.Fatal(err)
			}
			if soonest.IsZero() || certificate.NotAfter.Before(soonest) {
				soonest = certificate.NotAfter
			}
		}
		return soonest
	}
	netbirdPKI := issueFrontChain(t, "netbird.example.com", time.Now(), 60, 45)
	issuerPKI := issueFrontChain(t, "id.example.com", time.Now(), 50, 20)
	front, netbird, issuer := startTestFront(t, pair), startTestFront(t, netbirdPKI.chain), startTestFront(t, issuerPKI.chain)
	c.PublicOrigin = "https://" + front.listener.Addr().String()
	c.OIDCIssuer = "https://" + issuer.listener.Addr().String() + "/realms/members"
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
		netbirdCertificateMetric: float64(earliest(netbirdPKI.chain).Unix()),
		issuerCheckMetric:        0,
		issuerCertificateMetric:  float64(earliest(issuerPKI.chain).Unix()),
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

// countingListener accepts connections on 127.0.0.1, counts them and closes
// each at once, so a check against it connects and then fails its handshake.
func countingListener(t *testing.T) (string, *atomic.Int64) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var accepted atomic.Int64
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = conn.Close()
		}
	}()
	return listener.Addr().String(), &accepted
}

// The NetBird and identity provider runners check once at start and then
// every public_origin_tls_check_seconds, read as seconds.
func TestAPI01_NetBirdAndIssuerRunnersCheckOnTheConfiguredInterval(t *testing.T) {
	seconds := 1
	for name, build := range map[string]func(url string, registry *prometheus.Registry) (func(context.Context) error, error){
		"NetBird": func(url string, registry *prometheus.Registry) (func(context.Context) error, error) {
			return netbirdCheckRunner("https://vpn.example.com", url, &seconds, registry, nil)
		},
		"identity provider": func(url string, registry *prometheus.Registry) (func(context.Context) error, error) {
			return issuerCheckRunner("https://vpn.example.com", "https://netbird.example.com/api", url, &seconds, registry, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			address, accepted := countingListener(t)
			run, err := build("https://"+address+"/path", prometheus.NewRegistry())
			if err != nil || run == nil {
				t.Fatalf("runner = %v, %v", run != nil, err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
			defer cancel()
			if err := run(ctx); err != nil {
				t.Fatal(err)
			}
			// Checks at the start and one second later fall inside the window;
			// one more allows for a slow first connection.
			if n := accepted.Load(); n < 1 || n > 3 {
				t.Fatalf("%d checks in 1.5 seconds with a 1 second interval, want 2", n)
			}
		})
	}
}
