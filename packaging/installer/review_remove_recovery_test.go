package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAT06_CorrectRejectedReenrollment(t *testing.T) {
	for _, failure := range []string{"wrong route", "lab notice", "before send"} {
		t.Run(failure, func(t *testing.T) {
			env, token := installed(t)
			l := env.Layout
			old := readInc(t, l)
			next := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name != l.agentBin() || args[0] != "enroll" {
					return next(ctx, name, args...)
				}
				mustWrite(t, filepath.Join(l.IdentityDir, "key.pem"), "TEST ONLY candidate")
				n := nodeInfo{NodeIncarnationID: uuid.NewString()}
				request := uuid.NewString()
				if err := fakeEnrollmentDB(l, n, request, false); err != nil {
					t.Fatal(err)
				}
				if failure == "before send" {
					return nil, errors.New("TEST ONLY before request")
				}
				mustWrite(t, filepath.Join(l.IdentityDir, "enrollment.json"), request)
				why := "control_url does not lead to control's enrollment route (HTTP 404); enroll at control's public address, the installer's --enroll-url"
				prefix := ""
				if failure == "lab notice" {
					prefix = "TEST ONLY. test_mode requires isolated state_dir, identity_dir, journal_dir and test_timing_path.\n"
				}
				return []byte(prefix + "fvpn-agent: enrollment failed: " + why + "\n"), exitStatus(t, 1)
			}
			_, err := ReenrollAt(t.Context(), env, token, "https://wrong.example.invalid")
			if err == nil || !fileExists(token) {
				t.Fatal("missed refusal or lost token")
			}
			if fileExists(reenrollmentPath(l)) || !identityPresent(l) || readInc(t, l) != old {
				t.Errorf("definite failure stranded retirement: %v", err)
			}
			env.Command = next
			res, err := ReenrollAt(t.Context(), env, token, testPublicOrigin)
			if err != nil || res.IncarnationID == old || fileExists(token) {
				t.Fatalf("corrected origin: %v", err)
			}
		})
	}
}

func TestAT06_EnrollmentTimeoutKeepsBinding(t *testing.T) {
	env, token := installed(t)
	l := env.Layout
	next := env.Command
	request := filepath.Join(l.IdentityDir, "enrollment.json")
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name != l.agentBin() || args[0] != "enroll" {
			return next(ctx, name, args...)
		}
		mustWrite(t, filepath.Join(l.IdentityDir, "key.pem"), "TEST ONLY pending")
		id := uuid.NewString()
		if err := fakeEnrollmentDB(l, nodeInfo{NodeIncarnationID: uuid.NewString()}, id, false); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, request, id)
		return []byte("fvpn-agent: enrollment failed: control refused the enrollment (HTTP 408)\n"), exitStatus(t, 1)
	}
	if _, err := Reenroll(t.Context(), env, token); err == nil || !fileExists(reenrollmentPath(l)) || !fileExists(request) {
		t.Fatalf("timeout lost pending evidence: %v", err)
	}
}

// The last transport error can follow a successful request whose reply was lost.
func TestAT06_LastConnectionFailureKeepsPending(t *testing.T) {
	for _, tc := range []struct{ name, reason string }{
		{"dns", "the host name in control_url did not resolve"},
		{"refused", "nothing accepts connections at control_url's address"},
		{"unreachable", "control_url's address cannot be reached from this machine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, token := installed(t)
			l := env.Layout
			key, request := filepath.Join(l.IdentityDir, "key.pem"), filepath.Join(l.IdentityDir, "enrollment.json")
			old := hashFile(t, key)
			n := nodeInfo{NodeID: uuid.NewString(), NodeIncarnationID: uuid.NewString()}
			id := uuid.NewString()
			next := env.Command
			calls := 0
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name != l.agentBin() || args[0] != "enroll" {
					return next(ctx, name, args...)
				}
				calls++
				if calls == 1 {
					mustWrite(t, key, "TEST ONLY pending")
					if err := fakeEnrollmentDB(l, n, id, false); err != nil {
						t.Fatal(err)
					}
					mustWrite(t, request, id)
					return []byte("fvpn-agent: enrollment failed: " + tc.reason + "\n"), exitStatus(t, 1)
				}
				if readTrim(t, key) != "TEST ONLY pending" || readTrim(t, request) != id {
					t.Fatal("retry changed the request or key")
				}
				raw, err := marshalIndent(n)
				if err != nil {
					t.Fatal(err)
				}
				mustWrite(t, l.nodeFile(), string(raw))
				mustWrite(t, filepath.Join(l.IdentityDir, "cert.pem"), "TEST ONLY certificate")
				return nil, fakeEnrollmentDB(l, n, id, true)
			}
			_, err := Reenroll(t.Context(), env, token)
			if err == nil || !fileExists(reenrollmentPath(l)) || !fileExists(token) || identityPresent(l) || !fileExists(request) || readTrim(t, request) != id || readTrim(t, key) != "TEST ONLY pending" {
				t.Fatalf("last failure lost the pending binding: %v", err)
			}
			retired, err := filepath.Glob(filepath.Join(l.RetiredDir, "*", "key.pem"))
			if err != nil || len(retired) != 1 || hashFile(t, retired[0]) != old {
				t.Fatal("original identity was not kept retired")
			}
			r, err := Reenroll(t.Context(), env, token)
			if err != nil || calls != 2 || r.IncarnationID != n.NodeIncarnationID || fileExists(token) || fileExists(reenrollmentPath(l)) || hashFile(t, retired[0]) != old {
				t.Fatalf("retry failed to complete the same request: %v", err)
			}
		})
	}
}

const wantReenrollmentRecovery = "Retry reenroll with the same token file path and original enrollment address, or run remove --purge to give up this installation and install again"

func TestAT07_PurgePendingReenrollment(t *testing.T) {
	for _, stage := range []string{"normal", "interrupted"} {
		t.Run(stage, func(t *testing.T) {
			ctx, dir := t.Context(), t.TempDir()
			net := newRemovalNetwork()
			env := baseEnvWithNetwork(t, dir, net)
			l := env.Layout
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			req.EnrollURL = testPublicOrigin
			if _, err := Install(ctx, env, req); err != nil {
				t.Fatal(err)
			}
			old := readInc(t, l)
			token := filepath.Join(dir, "token-re")
			writeToken(t, token)
			key := filepath.Join(l.IdentityDir, "key.pem")
			request := filepath.Join(l.IdentityDir, "enrollment.json")
			next := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name != l.agentBin() || args[0] != "enroll" {
					return next(ctx, name, args...)
				}
				id := uuid.NewString()
				mustWrite(t, key, "TEST ONLY pending")
				mustWrite(t, request, id)
				if err := fakeEnrollmentDB(l, nodeInfo{NodeIncarnationID: uuid.NewString()}, id, false); err != nil {
					t.Fatal(err)
				}
				return []byte("fvpn-agent: enrollment failed: control could not finish the enrollment (HTTP 503)\n"), exitStatus(t, 1)
			}
			refused := func(_ *Result, err error) {
				t.Helper()
				msg := refusalText(t, err, ExitFailed)
				if !strings.Contains(msg, wantReenrollmentRecovery) {
					t.Errorf("missing recovery steps: %s", msg)
				}
			}
			refused(ReenrollAt(ctx, env, token, "https://wrong.example.invalid"))
			env.Command = next
			refused(ReenrollAt(ctx, env, token, testPublicOrigin))
			refused(Reenroll(ctx, env, token+".other"))
			refused(Install(ctx, env, req))
			refused(Upgrade(ctx, env, req.ManifestPath, req.ArtifactPath, req.TrustPath))
			refused(ImagePrepare(ctx, env, true))
			refused(Remove(ctx, env, false))
			if !net.netns || len(net.links) != 2 || !fileExists(filepath.Join(l.SystemdDir, UnitAgent)) {
				t.Fatal("plain removal changed the installation")
			}
			if stage == "interrupted" {
				net.fail = "netns delete fvpn"
				if _, err := Remove(ctx, env, true); err == nil || !net.netns || len(net.links) != 0 {
					t.Fatalf("expected partial network cleanup: %v", err)
				}
				net.fail = ""
			}
			for _, path := range []string{reenrollmentPath(l), key, request, filepath.Join(l.StateDir, "agent.db"), l.ownedFile()} {
				if !fileExists(path) {
					t.Fatalf("lost recovery evidence at %s", path)
				}
			}
			if r, err := Remove(ctx, env, true); err != nil || r.Status != statusRemoved {
				t.Fatalf("purge failed: %v", err)
			}
			if net.netns || len(net.links) != 0 || forwardingOn(l) || fileExists(l.sysctlFile()) {
				t.Fatal("purge left owned network objects")
			}
			for _, path := range []string{reenrollmentPath(l), l.IdentityDir, l.RetiredDir, l.StateDir, l.InstallDir} {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatalf("purge left %s: %v", path, err)
				}
			}
			writeToken(t, req.TokenFile)
			r, err := Install(ctx, env, req)
			if err != nil || r.IncarnationID == old || !unitActive(t, env.Services, UnitAgent) || readJSONField(t, l.firstbootFile(), "enroll_url") != testPublicOrigin {
				t.Fatalf("fresh installation failed: %v", err)
			}
		})
	}
}
