package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

func TestENR03_InstallChecksForwardingAccess(t *testing.T) {
	for _, name := range []string{"off", "on", "drop-in directory"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			path := l.ProcIPForward
			if name == "on" {
				mustWrite(t, path, "1\n")
			}
			if name == "drop-in directory" {
				path = l.SysctlDir
				if err := os.MkdirAll(path, 0o555); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Chmod(path, 0o400); err != nil {
				t.Fatal(err)
			}
			// A privileged test runner can bypass ordinary file permissions.
			canProceed := name == "on" || unix.Access(path, unix.W_OK) == nil
			_, err := Install(t.Context(), env, req)
			enrolled := strings.Contains(joinedCalls(env), "fvpn-agent enroll")
			if canProceed {
				if err != nil || !enrolled {
					t.Fatalf("unnecessary forwarding refusal: %v", err)
				}
			} else if err == nil || enrolled || !fileExists(req.TokenFile) {
				t.Fatal("attempted enrollment before confirming forwarding write access")
			}
		})
	}
}

func TestENR03_InstallChecksBeforeEnrollment(t *testing.T) {
	for _, failure := range []string{"forwarding", "drop-in", "updater", "install record"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			switch failure {
			case "forwarding":
				mustWrite(t, l.ProcIPForward, "2\n")
			case "drop-in":
				blockWithDir(t, l.sysctlFile())
			case "updater":
				blockWithDir(t, l.updaterConfig())
			case "install record":
				blockWithDir(t, l.installedFile())
			}
			if _, err := Install(t.Context(), env, req); err == nil {
				t.Fatal("expected refusal")
			}
			if strings.Contains(joinedCalls(env), "fvpn-agent enroll") || !fileExists(req.TokenFile) {
				t.Fatal("attempted enrollment before checking prerequisites")
			}
		})
	}
}

func TestAT07_InstallPreservesEnrollmentOnRollback(t *testing.T) {
	for _, failure := range []string{"updater write", "response lost"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			key := filepath.Join(l.IdentityDir, "key.pem")
			request := filepath.Join(l.IdentityDir, "enrollment.json")
			store := filepath.Join(l.StateDir, "agent.db")
			command := env.Command
			var calls int
			var keyHash, requestHash, storeHash, incarnation string
			var node []byte
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name != l.agentBin() || args[0] != "enroll" {
					return command(ctx, name, args...)
				}
				calls++
				if calls > 1 {
					if failure != "response lost" || hashFile(t, key) != keyHash || hashFile(t, store) != storeHash {
						t.Fatal("retry replaced the original request")
					}
					return nil, os.WriteFile(l.nodeFile(), node, 0o600)
				}
				if err := writeFakeIdentity(l); err != nil {
					t.Fatal(err)
				}
				incarnation = readInc(t, l)
				mustWrite(t, request, `{"enrollment_request_id":"`+uuid.NewString()+`","node_incarnation_id":"`+incarnation+`"}`)
				mustWrite(t, store, readTrim(t, request))
				keyHash, requestHash, storeHash = hashFile(t, key), hashFile(t, request), hashFile(t, store)
				if failure == "response lost" {
					node = []byte(readTrim(t, l.nodeFile()))
					mustRemove(t, l.nodeFile())
					return nil, errors.New("TEST ONLY lost response")
				}
				// The path became unusable only after the agent enrolled.
				blockWithDir(t, l.updaterConfig())
				return nil, nil
			}
			if _, err := Install(t.Context(), env, req); err == nil || calls != 1 {
				t.Fatalf("missing injected failure after enrollment: %v, calls %d", err, calls)
			}
			if fileExists(l.CurrentLink) || fileExists(l.agentConfig()) || readTrim(t, l.ProcIPForward) != "0" {
				t.Fatal("unrelated host changes survived rollback")
			}
			if !fileExists(key) || !fileExists(request) || !fileExists(store) {
				t.Fatal("rollback removed enrollment identity or state")
			}
			if failure == "updater write" {
				if fileExists(req.TokenFile) {
					t.Fatal("consumed token retained")
				}
				if err := os.RemoveAll(l.updaterConfig()); err != nil {
					t.Fatal(err)
				}
			}
			r, err := Install(t.Context(), env, req)
			if err != nil || r.IncarnationID != incarnation || hashFile(t, key) != keyHash || hashFile(t, request) != requestHash || hashFile(t, store) != storeHash {
				t.Fatalf("retry did not keep the same enrollment: %v", err)
			}
		})
	}
}
