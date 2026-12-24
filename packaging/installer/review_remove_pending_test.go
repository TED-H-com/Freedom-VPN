package installer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Use the agent's two durable rows. node.json is published before the
// transaction which commits identity and marks enrollment as enrolled.
func fakeEnrollmentDB(l Layout, n nodeInfo, request string, commit bool) error {
	if err := os.MkdirAll(l.StateDir, 0700); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", filepath.Join(l.StateDir, "agent.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`PRAGMA user_version=3;
 CREATE TABLE IF NOT EXISTS enrollment(id INTEGER PRIMARY KEY, enrollment_request_id TEXT, node_incarnation_id TEXT, status TEXT);
 CREATE TABLE IF NOT EXISTS identity(id INTEGER PRIMARY KEY, node_id TEXT, node_incarnation_id TEXT);
 INSERT OR IGNORE INTO enrollment VALUES(1,?,?,'pending')`, request, n.NodeIncarnationID)
	if err != nil || !commit {
		return err
	}
	_, err = db.Exec(`UPDATE enrollment SET status='enrolled' WHERE id=1;
 INSERT INTO identity VALUES(1,?,?)`, n.NodeID, n.NodeIncarnationID)
	return err
}

func TestAT06_CommitAfterNodeFile(t *testing.T) {
	for _, op := range []string{"install", "firstboot"} {
		t.Run(op, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			run := func() (*Result, error) { return Install(t.Context(), env, req) }
			if op == "firstboot" {
				if _, err := run(); err != nil {
					t.Fatal(err)
				}
				if _, err := ImagePrepare(t.Context(), env, true); err != nil {
					t.Fatal(err)
				}
				writeToken(t, l.firstbootToken())
				run = func() (*Result, error) { return FirstBoot(t.Context(), env) }
			}
			calls := 0
			n := nodeInfo{NodeID: uuid.NewString(), NodeIncarnationID: uuid.NewString()}
			request := uuid.NewString()
			next := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name != l.agentBin() || args[0] != "enroll" {
					return next(ctx, name, args...)
				}
				calls++
				if calls == 1 {
					for _, file := range []string{"key.pem", "cert.pem"} {
						mustWrite(t, filepath.Join(l.IdentityDir, file), "TEST ONLY")
					}
					raw, err := marshalIndent(n)
					if err != nil {
						t.Fatal(err)
					}
					mustWrite(t, l.nodeFile(), string(raw))
					if err := fakeEnrollmentDB(l, n, request, false); err != nil {
						t.Fatal(err)
					}
					return nil, errors.New("TEST ONLY interruption before commit")
				}
				if readInc(t, l) != n.NodeIncarnationID {
					t.Fatal("incarnation replaced")
				}
				return nil, fakeEnrollmentDB(l, n, request, true)
			}
			if _, err := run(); err == nil || unitActive(t, env.Services, UnitAgent) {
				t.Fatal("activated before commit")
			}
			result, err := run()
			if err != nil || calls != 2 || result.IncarnationID != n.NodeIncarnationID || !unitActive(t, env.Services, UnitAgent) {
				t.Fatalf("retry skipped agent recovery or lost identity: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestAT06_ResumeAcceptedEnrollment(t *testing.T) {
	for _, op := range []string{"reenroll-lost", "reenroll-malformed", "install-malformed"} {
		t.Run(op, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			run := func() (*Result, error) { return Install(t.Context(), env, req) }
			reenroll := strings.HasPrefix(op, "reenroll")
			oldKey := ""
			key := filepath.Join(l.IdentityDir, "key.pem")
			if reenroll {
				if _, err := run(); err != nil {
					t.Fatal(err)
				}
				oldKey = hashFile(t, key)
				writeToken(t, req.TokenFile)
				run = func() (*Result, error) { return Reenroll(t.Context(), env, req.TokenFile) }
			}
			n := nodeInfo{NodeID: uuid.NewString(), NodeIncarnationID: uuid.NewString()}
			request := uuid.NewString()
			paths := []string{key, filepath.Join(l.IdentityDir, "csr.pem"), filepath.Join(l.IdentityDir, "enrollment.json"), filepath.Join(l.StateDir, "agent.db")}
			hashes := map[string]string{}
			check := func() {
				t.Helper()
				for _, p := range paths {
					if hashFile(t, p) != hashes[p] {
						t.Fatalf("accepted pending %s replaced", filepath.Base(p))
					}
				}
			}
			calls := 0
			next := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name != l.agentBin() || args[0] != "enroll" {
					return next(ctx, name, args...)
				}
				calls++
				if calls == 1 {
					mustWrite(t, key, "TEST ONLY pending")
					mustWrite(t, paths[1], "TEST ONLY request")
					mustWrite(t, paths[2], `{"enrollment_request_id":"`+request+`","node_incarnation_id":"`+n.NodeIncarnationID+`"}`)
					if err := fakeEnrollmentDB(l, n, request, false); err != nil {
						t.Fatal(err)
					}
					for _, p := range paths {
						hashes[p] = hashFile(t, p)
					}
				} else {
					check()
				}
				if calls < 3 {
					if strings.HasSuffix(op, "lost") {
						return nil, fmt.Errorf("TEST ONLY lost response: %w", exitStatus(t, 1))
					}
					return nil, fmt.Errorf("TEST ONLY HTTP 201 invalid certificate_not_after: %w", exitStatus(t, 1))
				}
				raw, err := marshalIndent(n)
				if err != nil {
					t.Fatal(err)
				}
				mustWrite(t, l.nodeFile(), string(raw))
				mustWrite(t, filepath.Join(l.IdentityDir, "cert.pem"), "TEST ONLY certificate")
				return nil, fakeEnrollmentDB(l, n, request, true)
			}
			for i := 1; i <= 2; i++ {
				_, err := run()
				if err == nil || calls != i || !fileExists(req.TokenFile) || unitActive(t, env.Services, UnitAgent) || strings.Contains(err.Error(), "TEST ONLY") {
					t.Fatalf("lost pending evidence or exposed response: calls=%d err=%v", calls, err)
				}
				check()
				if i == 1 && op == "reenroll-malformed" {
					// Never let the agent mint another binding if either half of the
					// pending request becomes inaccessible between attempts.
					for _, path := range []string{key, paths[3]} {
						if err := os.Rename(path, path+".saved"); err != nil {
							t.Fatal(err)
						}
						if _, err := run(); err == nil || calls != i {
							t.Fatal("resumed with incomplete pending binding")
						}
						if err := os.Rename(path+".saved", path); err != nil {
							t.Fatal(err)
						}
						check()
					}
				}
				if reenroll {
					if _, err := Install(t.Context(), env, req); err == nil || calls != i {
						t.Fatal("install bypassed pending reenrollment")
					}
					check()
				}
			}
			result, err := run()
			if err != nil || calls != 3 || result.IncarnationID != n.NodeIncarnationID || fileExists(req.TokenFile) {
				t.Fatalf("retry failed: calls=%d err=%v", calls, err)
			}
			if reenroll {
				retired, err := filepath.Glob(filepath.Join(l.RetiredDir, "*", "key.pem"))
				if err != nil || len(retired) != 1 || hashFile(t, retired[0]) != oldKey {
					t.Fatal("did not preserve exactly the original retired identity")
				}
			}
		})
	}
}
