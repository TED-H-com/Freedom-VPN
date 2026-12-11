package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/dns"
)

func dnsResolverJSON(id, admin, addr, cred string, own bool) string {
	var b strings.Builder
	b.WriteByte('{')
	if id != "" {
		b.WriteString(`"id":`)
		b.WriteString(strconv.Quote(id))
		b.WriteByte(',')
	}
	b.WriteString(`"admin_url":`)
	b.WriteString(strconv.Quote(admin))
	b.WriteString(`,"dns_addr":`)
	b.WriteString(strconv.Quote(addr))
	if own {
		b.WriteString(`,"credentials_file":`)
		b.WriteString(strconv.Quote(cred))
	}
	b.WriteByte('}')
	return b.String()
}

func dnsExtra(resolvers []string, shared string, hasShared bool) string {
	var b strings.Builder
	b.WriteString(`,"dns":{"resolvers":[`)
	for i, r := range resolvers {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(r)
	}
	b.WriteByte(']')
	if hasShared {
		b.WriteString(`,"resolver_credentials_file":`)
		b.WriteString(strconv.Quote(shared))
	}
	b.WriteByte('}')
	return b.String()
}

func TestDNSConfigResolverCredentialsFile(t *testing.T) {
	if errors.Is(errDNSResolverPath, errDNSPath) || errors.Is(errDNSPath, errDNSResolverPath) {
		t.Fatal("resolver path error matches the shared path error")
	}
	dir := t.TempDir()
	absA := filepath.Join(dir, "a.json")
	absB := filepath.Join(dir, "b.json")
	// Built without filepath.Join so the :// survives path cleaning.
	absScheme := "/etc/vpn-node/http://creds.json"
	const adminA = "http://127.0.0.1:8080"
	const adminB = "http://127.0.0.1:8081"
	const dnsA = "127.0.0.1:53"
	const dnsB = "127.0.0.1:54"
	own := func(id, admin, addr, cred string) string {
		return dnsResolverJSON(id, admin, addr, cred, true)
	}
	plain := func(id, admin, addr string) string {
		return dnsResolverJSON(id, admin, addr, "", false)
	}
	twoOwn := []string{own("a", adminA, dnsA, absA), own("b", adminB, dnsB, absB)}
	oneOwn := []string{own("a", adminA, dnsA, absA), plain("b", adminB, dnsB)}
	nine := make([]string, maxDNSResolvers+1)
	for i := range nine {
		nine[i] = own("", adminA, dnsA, filepath.Join(dir, "r"+strconv.Itoa(i)+".json"))
	}

	cases := []struct {
		name        string
		extra       string
		want        error
		paths       []string
		shared      string
		checkShared bool
		leak        string
	}{
		{name: "a", extra: dnsExtra(twoOwn, "", false), paths: []string{absA, absB}, checkShared: true},
		{name: "b", extra: dnsExtra(oneOwn, absB, true), paths: []string{absA, ""}, shared: absB, checkShared: true},
		{name: "c", extra: dnsExtra(oneOwn, "", false), want: errDNSBoth},
		{name: "d", extra: dnsExtra(oneOwn, "   ", true), want: errDNSBoth},
		{name: "e", extra: dnsExtra(twoOwn, "   ", true), want: errDNSPath},
		{name: "f", extra: dnsExtra(twoOwn, "creds.json", true), want: errDNSPath},
		{name: "g", extra: dnsExtra([]string{own("a", adminA, dnsA, "creds.json")}, "", false), want: errDNSResolverPath, leak: "creds.json"},
		{name: "h", extra: dnsExtra([]string{own("a", adminA, dnsA, "   ")}, "", false), want: errDNSResolverPath, leak: "   "},
		{name: "i", extra: dnsExtra([]string{own("a", adminA, dnsA, absScheme)}, "", false), want: errDNSResolverPath, leak: absScheme},
		{name: "j", extra: dnsExtra(nine, "", false), want: errDNSMany},
		{name: "k", extra: dnsExtra([]string{own("a", "http://192.0.2.1:8080", "192.0.2.1:53", "creds.json")}, "", false), want: errDNSHost},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := LoadConfig(writeAgentConfig(t, tc.extra))
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v", err)
			}
			if tc.leak != "" {
				if errors.Is(err, errDNSPath) {
					t.Fatalf("matched the shared path error: %v", err)
				}
				if strings.Contains(err.Error(), tc.leak) {
					t.Fatalf("error contains the path: %v", err)
				}
			}
			if tc.want != nil {
				return
			}
			if cfg.DNS == nil || len(cfg.DNS.Resolvers) != len(tc.paths) {
				t.Fatalf("dns %+v", cfg.DNS)
			}
			if tc.checkShared && cfg.DNS.ResolverCredentialsFile != tc.shared {
				t.Fatalf("shared %q", cfg.DNS.ResolverCredentialsFile)
			}
			for i, p := range tc.paths {
				if cfg.DNS.Resolvers[i].CredentialsFile != p {
					t.Fatalf("resolver %d path %q", i, cfg.DNS.Resolvers[i].CredentialsFile)
				}
			}
		})
	}

	t.Run("l", func(t *testing.T) {
		raw := `{"id":"a","admin_url":"http://127.0.0.1:8080","dns_addr":"127.0.0.1:53","credential_file":` + strconv.Quote(absA) + `}`
		extra := `,"dns":{"resolvers":[` + raw + `],"resolver_credentials_file":` + strconv.Quote(absA) + `}`
		_, err := LoadConfig(writeAgentConfig(t, extra))
		if err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestResolverTargetsPairsPerResolver(t *testing.T) {
	const (
		pathA = "/etc/vpn-node/creds-a.json"
		pathS = "/etc/vpn-node/creds-shared.json"
		pathB = "/etc/vpn-node/creds-b.json"
	)
	cfg := &DNSConfig{
		ResolverCredentialsFile: pathS,
		Resolvers: []DNSResolver{
			{ID: "r1", AdminURL: "http://127.0.0.1:8080", DNSAddr: "127.0.0.1:53", CredentialsFile: pathA},
			{ID: "r2", AdminURL: "http://127.0.0.1:8081", DNSAddr: "127.0.0.1:54"},
			{ID: "r3", AdminURL: "http://127.0.0.1:8082", DNSAddr: "127.0.0.1:55", CredentialsFile: pathB},
		},
	}
	pairs := map[string][2]string{
		pathA: {"user-a", "pw-a"},
		pathS: {"user-s", "pw-s"},
		pathB: {"user-b", "pw-b"},
	}
	got, err := resolverTargets(cfg, func(path string) (string, string, error) {
		p, ok := pairs[path]
		if !ok {
			return "", "", errors.New("unexpected path")
		}
		return p[0], p[1], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		id, admin, dns, user, pass string
	}{
		{"r1", "http://127.0.0.1:8080", "127.0.0.1:53", "user-a", "pw-a"},
		{"r2", "http://127.0.0.1:8081", "127.0.0.1:54", "user-s", "pw-s"},
		{"r3", "http://127.0.0.1:8082", "127.0.0.1:55", "user-b", "pw-b"},
	}
	if len(got) != len(want) {
		t.Fatalf("targets %d", len(got))
	}
	for i, w := range want {
		g := got[i]
		if g.ID != w.id || g.AdminURL != w.admin || g.DNSAddr != w.dns || g.Username != w.user || g.Password != w.pass {
			t.Fatalf("target %d id=%s admin=%s dns=%s user=%s", i, g.ID, g.AdminURL, g.DNSAddr, g.Username)
		}
	}
}

// requirePathPairs checks that each target carries the username and
// password read for its path.
func requirePathPairs(t *testing.T, got []dns.Target, paths []string) {
	t.Helper()
	if len(got) != len(paths) {
		t.Fatalf("targets %d", len(got))
	}
	for i, p := range paths {
		if got[i].Username != "user:"+p || got[i].Password != "pw:"+p {
			t.Fatalf("target %d user=%q", i, got[i].Username)
		}
	}
}

func TestResolverTargetsReadsEachPathOnce(t *testing.T) {
	const (
		pathA = "/etc/vpn-node/creds-a.json"
		pathS = "/etc/vpn-node/creds-shared.json"
		pathB = "/etc/vpn-node/creds-b.json"
	)
	read := func(calls *[]string) func(string) (string, string, error) {
		return func(path string) (string, string, error) {
			*calls = append(*calls, path)
			return "user:" + path, "pw:" + path, nil
		}
	}

	var calls []string
	cfg := &DNSConfig{
		ResolverCredentialsFile: pathS,
		Resolvers: []DNSResolver{
			{CredentialsFile: pathA},
			{CredentialsFile: pathA},
			{},
			{},
			{CredentialsFile: pathB},
		},
	}
	got, err := resolverTargets(cfg, read(&calls))
	if err != nil {
		t.Fatal(err)
	}
	requirePathPairs(t, got, []string{pathA, pathA, pathS, pathS, pathB})
	if !slices.Equal(calls, []string{pathA, pathS, pathB}) {
		t.Fatalf("calls %v", calls)
	}

	calls = nil
	cfg = &DNSConfig{
		ResolverCredentialsFile: pathS,
		Resolvers: []DNSResolver{
			{CredentialsFile: pathA},
			{CredentialsFile: pathB},
		},
	}
	got, err = resolverTargets(cfg, read(&calls))
	if err != nil {
		t.Fatal(err)
	}
	requirePathPairs(t, got, []string{pathA, pathB})
	if slices.Contains(calls, pathS) || !slices.Equal(calls, []string{pathA, pathB}) {
		t.Fatalf("shared was read: %v", calls)
	}

	calls = nil
	cfg = &DNSConfig{
		ResolverCredentialsFile: pathS,
		Resolvers: []DNSResolver{
			{CredentialsFile: pathS},
			{},
		},
	}
	got, err = resolverTargets(cfg, read(&calls))
	if err != nil {
		t.Fatal(err)
	}
	requirePathPairs(t, got, []string{pathS, pathS})
	if !slices.Equal(calls, []string{pathS}) {
		t.Fatalf("calls %v", calls)
	}
}

func TestResolverTargetsAllOrNothing(t *testing.T) {
	const (
		path1 = "/etc/vpn-node/creds-1.json"
		path2 = "/etc/vpn-node/creds-2.json"
		path3 = "/etc/vpn-node/creds-3.json"
	)
	var calls []string
	mark := fmt.Errorf("leak-marker %s", path2)
	cfg := &DNSConfig{
		Resolvers: []DNSResolver{
			{CredentialsFile: path1},
			{CredentialsFile: path2},
			{CredentialsFile: path3},
		},
	}
	got, err := resolverTargets(cfg, func(path string) (string, string, error) {
		calls = append(calls, path)
		if path == path2 {
			return "", "", mark
		}
		return "user", "pw", nil
	})
	if got != nil || !errors.Is(err, errResolverCred) || errors.Is(err, mark) {
		t.Fatalf("got %v err %v", got, err)
	}
	if strings.Contains(err.Error(), "leak-marker") || strings.Contains(err.Error(), path1) || strings.Contains(err.Error(), path2) || strings.Contains(err.Error(), path3) {
		t.Fatalf("error leaked: %v", err)
	}
	if !slices.Equal(calls, []string{path1, path2}) {
		t.Fatalf("calls %v", calls)
	}

	calls = nil
	bare := &DNSConfig{
		Resolvers: []DNSResolver{
			{ID: "named", CredentialsFile: path1, AdminURL: "http://127.0.0.1:8080", DNSAddr: "127.0.0.1:53"},
			{ID: "bare", AdminURL: "http://127.0.0.1:8081", DNSAddr: "127.0.0.1:54"},
		},
	}
	got, err = resolverTargets(bare, func(path string) (string, string, error) {
		calls = append(calls, path)
		return "user", "pw", nil
	})
	if got != nil || !errors.Is(err, errResolverCred) || !slices.Equal(calls, []string{path1}) {
		t.Fatalf("bare got %v err %v calls %v", got, err, calls)
	}

	calls = nil
	read := func(path string) (string, string, error) {
		calls = append(calls, path)
		return "user", "pw", nil
	}
	for _, empty := range []*DNSConfig{nil, {ResolverCredentialsFile: path1}} {
		calls = nil
		got, err = resolverTargets(empty, read)
		if got != nil || !errors.Is(err, errResolverCred) || len(calls) != 0 {
			t.Fatalf("empty got %v err %v calls %d", got, err, len(calls))
		}
	}
}

func TestResolverReloadWithOwnFiles(t *testing.T) {
	r := newRig(t)
	const secretA = "pw-own-a-do-not-leak"
	const secretB = "pw-own-b-do-not-leak"
	dir := t.TempDir()
	pathA := filepath.Join(dir, "a.json")
	pathB := filepath.Join(dir, "b.json")
	write := func(path, secret string, mode os.FileMode) {
		t.Helper()
		body := `{"username":"e2e","password":"` + secret + `"}`
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		// Chmod sets the mode exactly. WriteFile is masked by the umask.
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	write(pathA, secretA, 0o600)
	write(pathB, secretB, 0o644)
	r.eng.cfg.DNS = &DNSConfig{
		Resolvers: []DNSResolver{
			{ID: "a", AdminURL: "http://127.0.0.1:8080", DNSAddr: "127.0.0.1:53", CredentialsFile: pathA},
			{ID: "b", AdminURL: "http://127.0.0.1:8081", DNSAddr: "127.0.0.1:54", CredentialsFile: pathB},
		},
	}
	r.eng.reloadResolvers()
	if r.eng.dnsApply != nil || r.eng.dnsCredDetail != resolverCredDetail {
		t.Fatalf("mode apply=%v detail=%q", r.eng.dnsApply != nil, r.eng.dnsCredDetail)
	}
	logHasSecret := func() bool {
		t.Helper()
		text := r.log.String()
		return strings.Contains(text, secretA) || strings.Contains(text, secretB) || strings.Contains(text, pathA) || strings.Contains(text, pathB)
	}
	if logHasSecret() {
		t.Fatal("log leaked a credential file")
	}

	if err := os.Chmod(pathB, 0o600); err != nil {
		t.Fatal(err)
	}
	r.eng.reloadResolvers()
	if os.Getuid() == 0 {
		if r.eng.dnsApply == nil || r.eng.dnsCredDetail != "" {
			t.Fatal("root 0600 files were refused")
		}
	} else if r.eng.dnsApply != nil || r.eng.dnsCredDetail != resolverCredDetail {
		t.Fatalf("owner apply=%v detail=%q", r.eng.dnsApply != nil, r.eng.dnsCredDetail)
	}
	if logHasSecret() {
		t.Fatal("log leaked a credential file")
	}

	if r.eng.dnsPinned {
		t.Fatal("engine applier is pinned")
	}
	r.eng.dnsApply = &scriptDNS{}
	r.eng.dnsCredDetail = ""
	if err := os.Chmod(pathB, 0o644); err != nil {
		t.Fatal(err)
	}
	r.eng.reloadResolvers()
	if r.eng.dnsApply != nil || r.eng.dnsCredDetail != resolverCredDetail {
		t.Fatalf("kept apply=%v detail=%q", r.eng.dnsApply != nil, r.eng.dnsCredDetail)
	}
	if logHasSecret() {
		t.Fatal("log leaked a credential file")
	}
}
