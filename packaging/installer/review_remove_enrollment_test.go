package installer

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAT07_InstallRetriesAfterLateForwardingConflict(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
	request := filepath.Join(l.IdentityDir, "enrollment.json")
	store := filepath.Join(l.StateDir, "agent.db")
	hashes := map[string]string{}
	next := env.Command
	calls := 0
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		out, err := next(ctx, name, args...)
		if name == l.agentBin() && args[0] == "enroll" && err == nil {
			calls++
			mustWrite(t, request, `{"enrollment_request_id":"`+uuid.NewString()+`"}`)
			mustWrite(t, store, readTrim(t, request))
			for _, path := range []string{filepath.Join(l.IdentityDir, "key.pem"), l.nodeFile(), request, store} {
				hashes[path] = hashFile(t, path)
			}
			writeHostFile(t, l.sysctlFile(), "net.ipv4.ip_forward = 0\n")
		}
		return out, err
	}
	_, err := Install(t.Context(), env, req)
	if err == nil || !strings.Contains(err.Error(), l.sysctlFile()) || calls != 1 || fileExists(req.TokenFile) {
		t.Fatalf("expected a late conflict after consuming the token, calls %d, error %v", calls, err)
	}
	for path, want := range hashes {
		if hashFile(t, path) != want {
			t.Fatalf("rollback changed %s", path)
		}
	}
	mustRemove(t, l.sysctlFile())
	if _, err := Install(t.Context(), env, req); err != nil || calls != 1 || !forwardingOn(l) {
		t.Fatalf("retry failed or repeated enrollment, calls %d, error %v", calls, err)
	}
	for path, want := range hashes {
		if hashFile(t, path) != want {
			t.Fatalf("retry replaced %s", path)
		}
	}
}
