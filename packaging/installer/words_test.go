package installer

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/nodelock"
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

// failEnroll makes `fvpn-agent enroll` return err; other commands run as before.
func failEnroll(env *Env, err error) {
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if strings.HasSuffix(name, "fvpn-agent") && len(args) > 0 && args[0] == "enroll" {
			return nil, err
		}
		return next(ctx, name, args...)
	}
}

// installed returns an env with an enrolled node and a fresh token file.
func installed(t *testing.T) (*Env, string) {
	t.Helper()
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	if _, err := Install(context.Background(), env, mustReq(t, dir, fx)); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(dir, "token-re")
	writeToken(t, token)
	return env, token
}

func refusalText(t *testing.T, err error, exit int) string {
	t.Helper()
	if err == nil {
		t.Fatal("the command succeeded")
	}
	e := AsError(err)
	if e.Exit != exit {
		t.Fatalf("exit %d, want %d: %v", e.Exit, exit, err)
	}
	return e.Error()
}

func Test6_2_ReenrollSaysWhyItStopped(t *testing.T) {
	stopped := "the node's services stay stopped until reenroll succeeds or they are started again"

	t.Run("enrollment failed", func(t *testing.T) {
		env, token := installed(t)
		key := hashFile(t, filepath.Join(env.Layout.IdentityDir, "key.pem"))
		failEnroll(env, exec.Command("sh", "-c", "exit 3").Run())
		_, err := Reenroll(context.Background(), env, token)
		want := "failed: enrollment failed: fvpn-agent enroll stopped with exit status 3; the line above from fvpn-agent says why; the old identity was put back, and " + stopped + "; the token file " + token + " was kept"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if hashFile(t, filepath.Join(env.Layout.IdentityDir, "key.pem")) != key {
			t.Fatal("the old identity was not put back")
		}
		if _, err := os.Stat(token); err != nil {
			t.Fatal("the token file was not kept")
		}
	})

	t.Run("agent missing", func(t *testing.T) {
		env, token := installed(t)
		agent := filepath.Join(t.TempDir(), "fvpn-agent")
		failEnroll(env, exec.Command(agent).Run())
		_, err := Reenroll(context.Background(), env, token)
		got := refusalText(t, err, ExitFailed)
		if !strings.HasPrefix(got, "failed: enrollment failed: cannot run "+agent+": there is no such file; the old identity was put back") {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("no identity", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		token := filepath.Join(dir, "token-re")
		writeToken(t, token)
		_, err := Reenroll(context.Background(), env, token)
		want := "failed: there is no enrolled identity to retire: " + env.Layout.nodeFile() + " does not exist; install enrolls a node that has none"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("lock busy", func(t *testing.T) {
		env, token := installed(t)
		lk, err := nodelock.TryAcquire(env.Layout.LockPath)
		if err != nil {
			t.Fatal(err)
		}
		defer lk.Release()
		_, err = Reenroll(context.Background(), env, token)
		want := "busy: another installer or updater run holds the update lock " + env.Layout.LockPath + "; run this again when it has finished"
		if got := refusalText(t, err, ExitBusy); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("damaged first-boot settings", func(t *testing.T) {
		env, token := installed(t)
		if err := os.WriteFile(env.Layout.firstbootFile(), []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Reenroll(context.Background(), env, token)
		want := "failed: the first-boot settings " + env.Layout.firstbootFile() + " are not valid JSON"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
}

func Test6_2_RetireRefusalSaysWhatWasPutBack(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "retired")
	stopped := "the node's services stay stopped until reenroll succeeds or they are started again"
	err := retireRefusal(dest, &os.LinkError{Op: "rename", Err: syscall.EXDEV}, nil)
	want := "failed: cannot retire the identity into " + dest + ": it is on another file system; nothing had been moved yet, and " + stopped
	if got := refusalText(t, err, ExitFailed); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	err = retireRefusal(dest, &fs.PathError{Op: "mkdir", Path: dest, Err: syscall.EACCES}, nil)
	want = "failed: cannot retire the identity into " + dest + ": the folder " + dest + " could not be created: permission denied; nothing had been moved yet, and " + stopped
	if got := refusalText(t, err, ExitFailed); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	src := filepath.Join(dir, "node.json")
	if err := os.WriteFile(src, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(src, filepath.Join(dest, "node.json")); err != nil {
		t.Fatal(err)
	}
	err = retireRefusal(dest, &os.LinkError{Op: "rename", Old: filepath.Join(dir, "key.pem"), New: filepath.Join(dest, "key.pem"), Err: syscall.ENOSPC}, [][2]string{{src, filepath.Join(dest, "node.json")}})
	want = "failed: cannot retire the identity into " + dest + ": " + filepath.Join(dir, "key.pem") + " could not be moved there: the disk is full; the old identity was put back, and " + stopped
	if got := refusalText(t, err, ExitFailed); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("the moved file was not put back")
	}

	err = retireRefusal(dest, &os.LinkError{Op: "rename", Err: syscall.EIO}, [][2]string{{src, filepath.Join(dest, "gone.json")}})
	want = "failed: cannot retire the identity into " + dest + ": the move failed; the old identity could not all be put back, and what was not is still under " + dest + "; " + stopped
	if got := refusalText(t, err, ExitFailed); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func Test6_3_FirstBootSaysWhyItStopped(t *testing.T) {
	prepared := func(t *testing.T) *Env {
		env, _ := installed(t)
		if _, err := ImagePrepare(context.Background(), env, true); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(env.Layout.MachineID, []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		writeToken(t, env.Layout.firstbootToken())
		return env
	}

	t.Run("enrollment failed", func(t *testing.T) {
		env := prepared(t)
		failEnroll(env, exec.Command("sh", "-c", "exit 3").Run())
		_, err := FirstBoot(context.Background(), env)
		token := env.Layout.firstbootToken()
		want := "failed: enrollment failed: fvpn-agent enroll stopped with exit status 3; the line above from fvpn-agent says why; the token file " + token + " was kept, so first boot tries again at the next boot or when " + UnitFirstboot + " is started again"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if _, err := os.Stat(token); err != nil {
			t.Fatal("the token file was not kept")
		}
	})

	t.Run("damaged first-boot settings", func(t *testing.T) {
		env := prepared(t)
		if err := os.WriteFile(env.Layout.firstbootFile(), []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := FirstBoot(context.Background(), env)
		want := "failed: the first-boot settings " + env.Layout.firstbootFile() + " are not valid JSON"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("lock busy", func(t *testing.T) {
		env := prepared(t)
		lk, err := nodelock.TryAcquire(env.Layout.LockPath)
		if err != nil {
			t.Fatal(err)
		}
		defer lk.Release()
		_, err = FirstBoot(context.Background(), env)
		want := "busy: another installer or updater run holds the update lock " + env.Layout.LockPath + "; run this again when it has finished"
		if got := refusalText(t, err, ExitBusy); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
}

func Test6_2_EnrollWordsNameTheCause(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "fvpn-agent")
	if err := os.WriteFile(plain, []byte("not a program\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"exit status", exec.Command("sh", "-c", "exit 5").Run(), "fvpn-agent enroll stopped with exit status 5; the line above from fvpn-agent says why"},
		{"not executable", exec.Command(plain).Run(), "cannot run " + plain + ": it is not executable"},
		{"stopped", context.Canceled, "fvpn-agent enroll was stopped before it finished"},
		{"installer refusal", errf(ExitFailed, "failed", "the agent configuration X has no control_url"), "the agent configuration X has no control_url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := enrollWords(tc.err); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// commandFails makes the one host command line return err; other commands
// run as before.
func commandFails(env *Env, line string, err error) {
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		want := line
		if name == "curl" && len(args) == 4 {
			want = strings.ReplaceAll(line, "TEMP_KEY", strings.TrimSuffix(args[2], ".asc"))
		}
		if name == "gpg" && len(args) == 6 {
			want = strings.ReplaceAll(line, "TEMP_KEY", args[4])
		}
		if filepath.Base(name)+" "+strings.Join(args, " ") == want {
			return nil, err
		}
		return next(ctx, name, args...)
	}
}

// exitStatus is a real *exec.ExitError with the given status.
func exitStatus(t *testing.T, code int) error {
	t.Helper()
	err := exec.Command("sh", "-c", "exit "+strconv.Itoa(code)).Run()
	if err == nil {
		t.Fatal("sh exited 0")
	}
	return err
}

func Test6_3_InstallNamesWhatTheHostIsMissing(t *testing.T) {
	install := func(t *testing.T, env *Env, dir string) error {
		t.Helper()
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		return err
	}
	without := func(env *Env, missing ...string) {
		next := env.LookPath
		env.LookPath = func(name string) (string, error) {
			for _, m := range missing {
				if name == m {
					return "", exec.ErrNotFound
				}
			}
			return next(name)
		}
	}

	t.Run("programs", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		without(env, "nft", "conntrack", "tc")
		got := refusalText(t, install(t, env, dir), ExitDependency)
		want := "DEPENDENCY_UNAVAILABLE: the host programs nft, tc and conntrack are not installed; on Ubuntu 24.04 install them with apt-get install nftables iproute2 conntrack"
		if got != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
	})
	t.Run("one program", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		without(env, "ip")
		got := refusalText(t, install(t, env, dir), ExitDependency)
		want := "DEPENDENCY_UNAVAILABLE: the host program ip is not installed; on Ubuntu 24.04 install it with apt-get install iproute2"
		if got != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
	})
	failProbe := func(env *Env, action string, failure error) *string {
		var probe string
		next := env.Command
		env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name == "ip" && len(args) >= 3 && args[0] == "link" && args[1] == action {
				probe = args[2]
				return nil, failure
			}
			return next(ctx, name, args...)
		}
		return &probe
	}
	t.Run("no WireGuard", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		probe := failProbe(env, "add", exitStatus(t, 2))
		got := refusalText(t, install(t, env, dir), ExitDependency)
		want := "DEPENDENCY_UNAVAILABLE: cannot create a WireGuard interface: ip link add " + *probe + " type wireguard stopped with exit status 2; the line above from ip says why; this needs WireGuard in the kernel and permission to add network interfaces, as root on the host and not in an unprivileged container"
		if got != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
	})
	t.Run("probe interface left", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		probe := failProbe(env, "delete", exitStatus(t, 1))
		got := refusalText(t, install(t, env, dir), ExitDependency)
		want := "DEPENDENCY_UNAVAILABLE: cannot remove the WireGuard probe interface " + *probe + ": ip link delete " + *probe + " stopped with exit status 1; the line above from ip says why; remove it with ip link delete " + *probe + " and run this again"
		if got != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
	})
	t.Run("no systemctl", func(t *testing.T) {
		t.Setenv("FVPN_INSTALL_SERVICE_MANAGER", "")
		env := baseEnv(t, t.TempDir())
		env.AssumeSystemd = false
		env.Services = nil
		without(env, "systemctl")
		got := refusalText(t, requireSystemd(env), ExitDependency)
		want := "DEPENDENCY_UNAVAILABLE: the host program systemctl is not installed; on Ubuntu 24.04 install it with apt-get install systemd"
		if got != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
	})

	platform := []struct {
		name, osRelease, arch, kernel, want string
	}{
		{"other system", "ID=debian\nVERSION_ID=\"12\"\n", "amd64", "", "UNSUPPORTED_PLATFORM: this installer supports only Ubuntu 24.04 on amd64 or arm64, and OSRELEASE has ID debian and VERSION_ID 12"},
		{"other version", "ID=ubuntu\nVERSION_ID=\"22.04\"\n", "arm64", "", "UNSUPPORTED_PLATFORM: this installer supports only Ubuntu 24.04 on amd64 or arm64, and OSRELEASE has ID ubuntu and VERSION_ID 22.04"},
		{"other architecture", "ID=ubuntu\nVERSION_ID=\"24.04\"\n", "riscv64", "", "UNSUPPORTED_PLATFORM: this installer supports only Ubuntu 24.04 on amd64 or arm64, and this host's architecture is riscv64"},
		{"both", "ID=debian\nVERSION_ID=12\n", "386", "", "UNSUPPORTED_PLATFORM: this installer supports only Ubuntu 24.04 on amd64 or arm64, and OSRELEASE has ID debian and VERSION_ID 12, and this host's architecture is 386"},
		{"unnamed", "NAME=box\n", "amd64", "", "UNSUPPORTED_PLATFORM: this installer supports only Ubuntu 24.04 on amd64 or arm64, and OSRELEASE has no ID and no VERSION_ID"},
		{"odd value", "ID=\"a;b\"\nVERSION_ID=1\n", "amd64", "", "UNSUPPORTED_PLATFORM: this installer supports only Ubuntu 24.04 on amd64 or arm64, and OSRELEASE has ID \"a;b\" and VERSION_ID 1"},
		{"kernel", "ID=ubuntu\nVERSION_ID=24.04\n", "amd64", "Darwin 23.1.0", "UNSUPPORTED_PLATFORM: this host's kernel is Darwin 23.1.0, and the node needs Linux"},
	}
	for _, tc := range platform {
		t.Run(tc.name, func(t *testing.T) {
			env := baseEnv(t, t.TempDir())
			if err := os.WriteFile(env.Layout.OSRelease, []byte(tc.osRelease), 0o644); err != nil {
				t.Fatal(err)
			}
			env.Arch = tc.arch
			if tc.kernel != "" {
				env.Kernel = tc.kernel
			}
			_, err := Identify(env)
			got := refusalText(t, err, ExitPlatform)
			if want := strings.ReplaceAll(tc.want, "OSRELEASE", env.Layout.OSRelease); got != want {
				t.Fatalf("got  %s\nwant %s", got, want)
			}
		})
	}
	t.Run("no os-release", func(t *testing.T) {
		env := baseEnv(t, t.TempDir())
		if err := os.Remove(env.Layout.OSRelease); err != nil {
			t.Fatal(err)
		}
		_, err := Identify(env)
		got := refusalText(t, err, ExitPlatform)
		want := "UNSUPPORTED_PLATFORM: cannot read " + env.Layout.OSRelease + ": there is no such file; the installer reads it to check that this host runs Ubuntu 24.04"
		if got != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
	})
}

func Test6_3_NetbirdInstallSaysWhyItStopped(t *testing.T) {
	keep := "; the installer installs netbird only on a host without it and does not replace one, so put netbird 0.82.0 in its place or use a host without netbird"
	cases := []struct {
		name    string
		netbird bool
		missing []string
		line    string
		err     func(t *testing.T) error
		version string
		want    string
	}{
		{name: "curl and gpg", missing: []string{"curl", "gpg"},
			want: "DEPENDENCY_UNAVAILABLE: the host programs curl and gpg are not installed; on Ubuntu 24.04 install them with apt-get install curl gpg; the installer uses them to install netbird 0.82.0 from pkgs.netbird.io"},
		{name: "gpg", missing: []string{"gpg"},
			want: "DEPENDENCY_UNAVAILABLE: the host program gpg is not installed; on Ubuntu 24.04 install it with apt-get install gpg; the installer uses it to install netbird 0.82.0 from pkgs.netbird.io"},
		{name: "key fetch", line: "curl -fsSL -o TEMP_KEY.asc https://pkgs.netbird.io/debian/public.key", err: func(t *testing.T) error { return exitStatus(t, 6) },
			want: "DEPENDENCY_UNAVAILABLE: cannot fetch the NetBird repository key https://pkgs.netbird.io/debian/public.key: curl stopped with exit status 6; the line above from curl says why; check that this host can reach pkgs.netbird.io over HTTPS"},
		{name: "key convert", line: "gpg --batch --yes --dearmor -o TEMP_KEY TEMP_KEY.asc", err: func(t *testing.T) error { return exitStatus(t, 2) },
			want: "DEPENDENCY_UNAVAILABLE: cannot write the NetBird repository key to KEYRING: gpg --dearmor stopped with exit status 2; the line above from gpg says why"},
		{name: "package lists", line: "apt-get update", err: func(t *testing.T) error { return exitStatus(t, 100) },
			want: "DEPENDENCY_UNAVAILABLE: cannot read the package lists after adding the NetBird repository in APTLIST: apt-get update stopped with exit status 100; the line above from apt-get says why"},
		{name: "package install", line: "apt-get install -y --no-install-recommends netbird=0.82.0", err: func(t *testing.T) error { return exitStatus(t, 100) },
			want: "DEPENDENCY_UNAVAILABLE: cannot install netbird 0.82.0: apt-get install netbird=0.82.0 stopped with exit status 100; the line above from apt-get says why"},
		{name: "installed but wrong", version: "0.81.0\n",
			want: "NETBIRD_VERSION: after installing netbird 0.82.0 from pkgs.netbird.io, netbird reports version 0.81.0, and this release needs 0.82.0"},
		{name: "other version present", netbird: true, version: "9.9.9\n",
			want: "NETBIRD_VERSION: the netbird at /usr/bin/netbird reports version 9.9.9, and this release needs 0.82.0" + keep},
		{name: "silent version", netbird: true, version: "\n",
			want: "NETBIRD_VERSION: the netbird at /usr/bin/netbird reports version nothing, and this release needs 0.82.0" + keep},
		{name: "version unreadable", netbird: true, line: "netbird version", err: func(t *testing.T) error { return exitStatus(t, 1) },
			want: "NETBIRD_VERSION: cannot read the version of the netbird at /usr/bin/netbird: netbird version stopped with exit status 1, and this release needs netbird 0.82.0" + keep},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.layout()
			fill := strings.NewReplacer("KEYRING", l.Keyring, "APTLIST", l.AptList)
			base := env.LookPath
			env.LookPath = func(name string) (string, error) {
				if (name == "netbird" && !tc.netbird) || slices.Contains(tc.missing, name) {
					return "", exec.ErrNotFound
				}
				return base(name)
			}
			if tc.version != "" {
				next := env.Command
				env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
					if filepath.Base(name) == "netbird" && len(args) == 1 && args[0] == "version" {
						return []byte(tc.version), nil
					}
					return next(ctx, name, args...)
				}
			}
			if tc.line != "" {
				commandFails(env, fill.Replace(tc.line), tc.err(t))
			}
			fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
			_, err := Install(context.Background(), env, mustReq(t, dir, fx))
			got := refusalText(t, err, ExitDependency)
			want := fill.Replace(tc.want)
			if !tc.netbird {
				// The NetBird step runs inside the install journal, so
				// the refusal also says what install put back.
				want += "; install undid the changes this run had made"
			}
			if got != want {
				t.Fatalf("got  %s\nwant %s", got, want)
			}
			for _, left := range []string{l.Keyring, l.Keyring + ".asc", l.AptList} {
				if _, err := os.Lstat(left); !os.IsNotExist(err) {
					t.Fatalf("%s is still there after the refusal: %v", left, err)
				}
			}
		})
	}
}
