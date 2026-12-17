package installer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
	"golang.org/x/sys/unix"
)

// installRefusal runs Install and returns its refusal, which must be a usage
// refusal raised before any host command ran.
func installRefusal(t *testing.T, env *Env, req InstallRequest) string {
	t.Helper()
	_, err := Install(context.Background(), env, req)
	if err == nil {
		t.Fatal("install accepted the request")
	}
	e := AsError(err)
	if e.Exit != ExitUsage {
		t.Fatalf("exit %d, want %d: %v", e.Exit, ExitUsage, err)
	}
	if calls := joinedCalls(env); calls != "" {
		t.Fatalf("host commands ran before the refusal: %s", calls)
	}
	return e.Error()
}

func Test6_3_InstallNamesEveryMissingFlag(t *testing.T) {
	dir := t.TempDir()
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	for _, tc := range []struct {
		name string
		edit func(*InstallRequest)
		want string
	}{
		{"nothing given", func(r *InstallRequest) { *r = InstallRequest{} },
			"usage: --manifest, --artifact, --trust, --control-url, --server-ca, --trust-bundle, --host-reserve-bps, --netbird-management-url and --snat are not set; --host-reserve-bps has no default and must be greater than zero"},
		{"two missing", func(r *InstallRequest) { r.ServerCA, r.SNAT = "", "" },
			"usage: --server-ca and --snat are not set"},
		{"reserve zero", func(r *InstallRequest) { r.HostReserveBPS = 0 },
			"usage: --host-reserve-bps is not set; --host-reserve-bps has no default and must be greater than zero"},
		{"netbird missing", func(r *InstallRequest) { r.NetbirdManagementURL = "" },
			"usage: --netbird-management-url is not set"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := baseEnv(t, t.TempDir())
			req := mustReq(t, dir, fx)
			tc.edit(&req)
			if got := installRefusal(t, env, req); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func Test6_3_InstallNamesTheFlagBehindARefusal(t *testing.T) {
	dir := t.TempDir()
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	missing := filepath.Join(dir, "no-such-ca.pem")
	notPEM := filepath.Join(dir, "not-a-ca.pem")
	if err := os.WriteFile(notPEM, []byte("not a certificate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	caDir := filepath.Join(dir, "ca-dir")
	if err := os.Mkdir(caDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const rule = "; give an https://host or https://host:port origin with no user name, password, path, query or fragment"
	const ifRule = " is not a name this product may use; it must match ^fv[a-z0-9_-]{1,13}$ (fv, then 1 to 13 lower-case letters, digits, _ or -)"
	for _, tc := range []struct {
		name string
		edit func(*InstallRequest)
		want string
	}{
		{"control not https", func(r *InstallRequest) { r.ControlURL = "http://control.example.invalid" },
			"usage: --control-url is not https" + rule},
		{"control with password", func(r *InstallRequest) { r.ControlURL = "https://admin:hunter2@control.example.invalid" },
			"usage: --control-url carries a user name or password" + rule},
		{"control with path", func(r *InstallRequest) { r.ControlURL = "https://control.example.invalid/api" },
			"usage: --control-url has a path, query or fragment" + rule},
		{"control bad port", func(r *InstallRequest) { r.ControlURL = "https://control.example.invalid:70000" },
			"usage: --control-url has a port outside 1 to 65535" + rule},
		{"control loopback", func(r *InstallRequest) { r.ControlURL = "https://127.0.0.1:8443" },
			"usage: --control-url is a loopback address, which only a TEST ONLY install with --allow-loopback accepts" + rule},
		{"control metadata host", func(r *InstallRequest) { r.ControlURL = "https://metadata.google.internal" },
			"usage: --control-url names a cloud metadata host" + rule},
		{"control link-local", func(r *InstallRequest) { r.ControlURL = "https://169.254.169.254" },
			"usage: --control-url names a link-local, multicast or unspecified address" + rule},
		{"enroll with password", func(r *InstallRequest) { r.EnrollURL = "https://admin:hunter2@enroll.example.invalid" },
			"usage: --enroll-url carries a user name or password" + rule},
		{"server CA missing", func(r *InstallRequest) { r.ServerCA = missing },
			"usage: cannot read the control server CA " + missing + " (--server-ca): there is no such file"},
		{"server CA directory", func(r *InstallRequest) { r.ServerCA = caDir },
			"usage: cannot read the control server CA " + caDir + " (--server-ca): it is a directory"},
		{"server CA not PEM", func(r *InstallRequest) { r.ServerCA = notPEM },
			"usage: the control server CA " + notPEM + " (--server-ca) holds no PEM certificate"},
		{"netbird not https", func(r *InstallRequest) { r.NetbirdManagementURL = "http://netbird.example.invalid" },
			"usage: --netbird-management-url is not https; give the https:// address of the NetBird management server"},
		{"netbird no host", func(r *InstallRequest) { r.NetbirdManagementURL = "https://" },
			"usage: --netbird-management-url names no host; give the https:// address of the NetBird management server"},
		{"member name", func(r *InstallRequest) { r.MemberIngress = "eth0" },
			`usage: --datapath-member "eth0"` + ifRule},
		{"uplink name", func(r *InstallRequest) { r.Uplink = "fv" },
			`usage: --datapath-uplink "fv"` + ifRule},
		{"same interfaces", func(r *InstallRequest) { r.Uplink = "fvmb0" },
			`usage: --datapath-member and --datapath-uplink are both "fvmb0"; the member and uplink interfaces must differ`},
		{"snat IPv6", func(r *InstallRequest) { r.SNAT = "2001:db8::1" },
			`usage: --snat "2001:db8::1" is not an IPv4 address; give the uplink's own IPv4 address`},
		{"snat loopback", func(r *InstallRequest) { r.SNAT = "127.0.0.1" },
			"usage: --snat 127.0.0.1 is a loopback address; give the uplink's own IPv4 address"},
		{"snat unspecified", func(r *InstallRequest) { r.SNAT = "0.0.0.0" },
			"usage: --snat 0.0.0.0 is the unspecified address; give the uplink's own IPv4 address"},
		{"fault-after", func(r *InstallRequest) { r.FaultAfter = "units" },
			"usage: --fault-after takes only directories (TEST ONLY)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := baseEnv(t, t.TempDir())
			req := mustReq(t, dir, fx)
			tc.edit(&req)
			got := installRefusal(t, env, req)
			if got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
			if strings.Contains(got, "hunter2") || strings.Contains(got, "admin") {
				t.Fatalf("refusal repeats the URL's credentials: %q", got)
			}
		})
	}
}

func Test18_2_TokenFileRefusalNamesThePathAndFlag(t *testing.T) {
	dir := t.TempDir()
	const secret = "test-only-enrollment-token"
	good := filepath.Join(dir, "token")
	writeToken(t, good)
	open := filepath.Join(dir, "token-0644")
	if err := os.WriteFile(open, []byte(secret+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "token-link")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	tokenDir := filepath.Join(dir, "token-dir")
	if err := os.Mkdir(tokenDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "token-fifo")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "no-such-token")
	for _, tc := range []struct {
		path, from, want string
	}{
		{"", "--token-file", "usage: --token-file is not set"},
		{missing, "--token-file", "usage: cannot read the enrollment token file " + missing + " (--token-file): there is no such file"},
		{link, "--token-file", "usage: the enrollment token file " + link + " (--token-file) is a symlink; give the file itself"},
		{tokenDir, "first boot", "usage: the enrollment token file " + tokenDir + " (first boot) is a directory, not a file"},
		{fifo, "--token-file", "usage: the enrollment token file " + fifo + " (--token-file) is not a regular file"},
		{open, "--token-file", "usage: the enrollment token file " + open + " (--token-file) has mode 0644; it must be 0600 so that only its owner can read it"},
	} {
		err := checkTokenFile(tc.path, tc.from)
		if err == nil {
			t.Fatalf("%s accepted", tc.path)
		}
		e := AsError(err)
		if e.Exit != ExitUsage || e.Error() != tc.want {
			t.Fatalf("exit %d\ngot  %q\nwant %q", e.Exit, e.Error(), tc.want)
		}
		if strings.Contains(e.Error(), secret) {
			t.Fatalf("refusal repeats the token: %q", e.Error())
		}
	}
	if err := checkTokenFile(good, "--token-file"); err != nil {
		t.Fatalf("mode 0600 regular file refused: %v", err)
	}
	if err := RejectTokenArgv([]string{"install", "--token=" + secret}); err == nil || strings.Contains(err.Error(), secret) ||
		err.Error() != "usage: enrollment token must not be passed as an argument; put it in a mode 0600 file and give --token-file, or type it at the prompt" {
		t.Fatalf("token on argv: %v", err)
	}
}

func Test13_4_VerifyArchiveNamesTheFileItCouldNotUse(t *testing.T) {
	dir := t.TempDir()
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	now := installerTestNow()
	if _, err := VerifyArchive(fx.Manifest, fx.Artifact, fx.Trust, "amd64", now); err != nil {
		t.Fatal(err)
	}
	write := func(name string, body []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	missing := filepath.Join(dir, "no-such-file")
	notTrust := write("not-trust.json", []byte("not a trust store\n"))
	otherKey := write("other-trust.json", installerTrustBytes(t, envelope.PurposeRelease, now))
	notManifest := write("not-manifest.json", []byte("not a manifest\n"))
	raw, err := os.ReadFile(fx.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	env["signed"].(map[string]any)["product_version"] = "9.9.9"
	altered, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	badSignature := write("altered-manifest.json", altered)
	tampered := write("tampered.tar.zst", []byte("tampered"))
	archiveDir := filepath.Join(dir, "archive-dir")
	if err := os.Mkdir(archiveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	latest := write("latest", []byte("x"))
	for _, tc := range []struct {
		name                      string
		manifest, artifact, trust string
		arch                      string
		want                      string
	}{
		{"nothing given", "", "", "", "amd64",
			"failed: --manifest, --artifact and --trust are not set"},
		{"trust not given", fx.Manifest, fx.Artifact, "", "amd64",
			"failed: --trust is not set"},
		{"latest archive", fx.Manifest, latest, fx.Trust, "amd64",
			"failed: refusing a latest tag: " + latest + " (--artifact) names latest; give the exact release file"},
		{"manifest missing", missing, fx.Artifact, fx.Trust, "amd64",
			"failed: cannot read the release manifest " + missing + " (--manifest): there is no such file"},
		{"trust missing", fx.Manifest, fx.Artifact, missing, "amd64",
			"failed: cannot read the release trust root " + missing + " (--trust): there is no such file"},
		{"trust not a trust store", fx.Manifest, fx.Artifact, notTrust, "amd64",
			"failed: the release trust root " + notTrust + " (--trust) is not a node trust store"},
		{"signed by another key", fx.Manifest, fx.Artifact, otherKey, "amd64",
			"failed: the release manifest " + fx.Manifest + " (--manifest) is not signed by a release key that " + otherKey + " (--trust) trusts now; the key is unknown, revoked, expired or not yet valid"},
		{"signature does not verify", badSignature, fx.Artifact, fx.Trust, "amd64",
			"failed: the release manifest " + badSignature + " (--manifest) has a signature that does not verify or a malformed envelope"},
		{"not a manifest", notManifest, fx.Artifact, fx.Trust, "amd64",
			"failed: the release manifest " + notManifest + " (--manifest) is not a valid signed release manifest for both baseline architectures"},
		{"archive missing", fx.Manifest, missing, fx.Trust, "amd64",
			"failed: cannot read the release archive " + missing + " (--artifact): there is no such file"},
		{"archive is a directory", fx.Manifest, archiveDir, fx.Trust, "amd64",
			"failed: cannot read the release archive " + archiveDir + " (--artifact): it is a directory"},
		{"archive tampered", fx.Manifest, tampered, fx.Trust, "amd64",
			"failed: the release archive " + tampered + " (--artifact) is not the amd64 archive that the release manifest " + fx.Manifest + " (--manifest) lists: its size or SHA-256 differs"},
		{"no archive for the platform", fx.Manifest, fx.Artifact, fx.Trust, "riscv64",
			"failed: the release manifest " + fx.Manifest + " (--manifest) lists no Ubuntu 24.04 riscv64 archive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := VerifyArchive(tc.manifest, tc.artifact, tc.trust, tc.arch, now)
			if err == nil {
				t.Fatal("verified")
			}
			e := AsError(err)
			if e.Exit != ExitFailed || e.Error() != tc.want {
				t.Fatalf("exit %d\ngot  %q\nwant %q", e.Exit, e.Error(), tc.want)
			}
		})
	}
}
