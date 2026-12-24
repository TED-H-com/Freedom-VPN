package installer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

// Commit a different node, then put a fresh token at the same path.
func wrongCandidate(t *testing.T, origin string) (*Env, string, nodeInfo) {
	t.Helper()
	env, token := installed(t)
	owner, err := readNode(env.Layout)
	if err != nil {
		t.Fatal(err)
	}
	usageOwner(t, env.Layout, owner)
	_, err = ReenrollAt(t.Context(), env, token, origin)
	if err == nil || !strings.Contains(err.Error(), wrongUsageOwner) || fileExists(token) {
		t.Fatalf("expected committed wrong node: %v", err)
	}
	writeToken(t, token)
	return env, token, owner
}

// Save an uncheckpointed commit as it would look after a process exit.
// Opening a new database on top of this WAL can silently discard the commit.
func leaveEnrollmentWAL(t *testing.T, store string) {
	t.Helper()
	db, err := sql.Open("sqlite", store)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA journal_mode=WAL;
 UPDATE enrollment SET status='pending';
 PRAGMA wal_checkpoint(TRUNCATE);
 UPDATE enrollment SET status='enrolled'`); err != nil {
		t.Fatal(err)
	}
	main, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	wal, err := os.ReadFile(store + "-wal")
	if err != nil || len(wal) == 0 {
		t.Fatal("missing enrollment WAL")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, store, string(main))
	mustWrite(t, store+"-wal", string(wal))
}

func TestAT07_InterruptedCorrection(t *testing.T) {
	for _, stage := range []struct {
		name             string
		legacy, splitWAL bool
	}{
		{"legacy", true, false}, {"legacy WAL", true, true},
		{"identity moved", false, false}, {"database moved", false, true},
	} {
		t.Run(stage.name, func(t *testing.T) {
			env, token, owner := wrongCandidate(t, testPublicOrigin)
			l := env.Layout
			key := filepath.Join(l.IdentityDir, "key.pem")
			store := filepath.Join(l.StateDir, "agent.db")
			var wal string
			if stage.splitWAL {
				leaveEnrollmentWAL(t, store)
				wal = hashFile(t, store+"-wal")
			}
			ledger, fresh, oldKey, oldDB := hashFile(t, l.usageDB()), hashFile(t, token), hashFile(t, key), hashFile(t, store)
			// Use the durable marker written by the correction, then stop
			// on either side of the database rename.
			pending, ok, err := readReenrollment(l)
			if err != nil || !ok {
				t.Fatal("missing pending marker")
			}
			dest := filepath.Join(l.RetiredDir, "20261201T000000Z")
			if stage.legacy {
				if err := os.Mkdir(dest, 0700); err != nil {
					t.Fatal(err)
				}
			} else {
				r, err := beginRetirement(t.Context(), env, pending.Origin, pending.TokenPathHash, true)
				if err != nil {
					t.Fatal(err)
				}
				dest = filepath.Join(l.RetiredDir, r.Retiring.Directory)
			}
			for _, name := range identityNames {
				if err := os.Rename(filepath.Join(l.IdentityDir, name), filepath.Join(dest, name)); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			retired := filepath.Join(dest, "state-agent.db")
			if stage.splitWAL {
				if err := os.Rename(store, retired); err != nil {
					t.Fatal(err)
				}
			}
			next := env.Command
			attempts := 0
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name != l.agentBin() || args[0] != "enroll" {
					return next(ctx, name, args...)
				}
				attempts++
				// An already-enrolled agent returns success without an
				// exchange and the CLI neutralizes the supplied token.
				if fileExists(store) {
					return nil, shredFile(token)
				}
				if stage.splitWAL && (fileExists(store+"-wal") || hashFile(t, retired+"-wal") != wal) {
					t.Fatal("started exchange with a split WAL")
				}
				if hashFile(t, retired) != oldDB || hashFile(t, token) != fresh || strings.Contains(readTrim(t, reenrollmentPath(l)), "retiring") {
					t.Fatal("started exchange before completing retirement")
				}
				owner.NodeIncarnationID = uuid.NewString()
				raw, err := marshalIndent(owner)
				if err != nil {
					t.Fatal(err)
				}
				mustWrite(t, l.nodeFile(), string(raw))
				mustWrite(t, key, "TEST ONLY fresh key")
				return nil, fakeEnrollmentDB(l, owner, uuid.NewString(), true)
			}
			r, err := Reenroll(t.Context(), env, token)
			if stage.legacy {
				if stage.splitWAL {
					if hashFile(t, store+"-wal") != wal {
						t.Fatal("lost the uncheckpointed enrollment")
					}
					store = retired
				}
				if err == nil || attempts != 0 || !fileExists(token) || hashFile(t, token) != fresh || hashFile(t, store) != oldDB {
					t.Fatalf("orphaned enrolled database reached agent or lost token: attempts=%d, error=%v", attempts, err)
				}
			} else if err != nil || attempts != 1 || r.IncarnationID != owner.NodeIncarnationID || fileExists(token) || fileExists(reenrollmentPath(l)) {
				t.Fatalf("did not finish interrupted retirement: attempts=%d, error=%v", attempts, err)
			}
			if hashFile(t, filepath.Join(dest, "key.pem")) != oldKey || hashFile(t, l.usageDB()) != ledger {
				t.Fatal("changed retired key or retained usage")
			}
		})
	}
}

func TestAT07_CorrectionRecordsFailedRetirement(t *testing.T) {
	env, token, _ := wrongCandidate(t, testPublicOrigin)
	l := env.Layout
	inc, fresh := readInc(t, l), hashFile(t, token)
	// Fail a real correction after the database move, before the last
	// NetBird directory. Recovery must keep the very same destination.
	if err := os.Rename(l.NetbirdEtc, l.NetbirdEtc+".saved"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, l.NetbirdEtc, "TEST ONLY blocked directory")
	calls := recordEnroll(t, env)
	_, err := Reenroll(t.Context(), env, token)
	p, ok, readErr := readReenrollment(l)
	if err == nil || len(*calls) != 0 || hashFile(t, token) != fresh || readErr != nil || !ok || p.Retiring == nil ||
		!p.Retiring.Replacement || p.Retiring.Incarnation != inc || p.Origin != testPublicOrigin {
		t.Fatalf("failed correction lost its retry binding: %v, %v", err, readErr)
	}
	dest := filepath.Join(l.RetiredDir, p.Retiring.Directory)
	db := hashFile(t, filepath.Join(dest, "state-agent.db"))
	mustRemove(t, l.NetbirdEtc)
	if err := os.Rename(l.NetbirdEtc+".saved", l.NetbirdEtc); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(l.NetbirdEtc, "remaining"), "TEST ONLY")
	_, err = Reenroll(t.Context(), env, token)
	if err == nil || !strings.Contains(err.Error(), wrongUsageOwner) || len(*calls) != 1 || fileExists(token) ||
		hashFile(t, filepath.Join(dest, "state-agent.db")) != db || !fileExists(filepath.Join(dest, "netbird-etc", "remaining")) {
		t.Fatalf("did not finish the recorded retirement before exchange: %v", err)
	}
}

func TestAT07_CorrectionPinsEffectiveOrigin(t *testing.T) {
	for _, mode := range []string{"implicit", "explicit", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			env, token, _ := wrongCandidate(t, "")
			l := env.Layout
			original := readJSONField(t, l.agentConfig(), "control_url")
			candidate, fresh := readInc(t, l), hashFile(t, token)
			cfg := strings.Replace(readTrim(t, l.agentConfig()), original, testAgentOrigin, 1)
			mustWrite(t, l.agentConfig(), cfg)
			calls := recordEnroll(t, env)
			if mode == "legacy" {
				hash, err := tokenPathHash(token)
				if err != nil {
					t.Fatal(err)
				}
				if err := markReenrollment(l, "", hash); err != nil {
					t.Fatal(err)
				}
				if _, err := Reenroll(t.Context(), env, token); err == nil || !strings.Contains(err.Error(), "--enroll-url") || len(*calls) != 0 || readInc(t, l) != candidate || hashFile(t, token) != fresh {
					t.Fatalf("legacy marker allowed an implicit destination: %v", err)
				}
			} else {
				if got := readJSONField(t, reenrollmentPath(l), "origin"); got != original {
					t.Errorf("pending origin %q, want %q", got, original)
				}
				if _, err := ReenrollAt(t.Context(), env, token, testAgentOrigin); err == nil || len(*calls) != 0 || readInc(t, l) != candidate || hashFile(t, token) != fresh {
					t.Fatal("allowed origin drift")
				}
			}
			url := original + "/"
			if mode == "implicit" {
				url = ""
			}
			// The stand-in commits another wrong node. Check where it went
			// and that the accepted token was not restored.
			_, err := ReenrollAt(t.Context(), env, token, url)
			if err == nil || !strings.Contains(err.Error(), wrongUsageOwner) || len(*calls) != 1 || (*calls)[0].ControlURL != original || fileExists(token) || readJSONField(t, l.agentConfig(), "control_url") != testAgentOrigin {
				t.Fatalf("retry did not enroll at the original origin: calls=%v, error=%v", *calls, err)
			}
		})
	}
}

func TestAT07_CorrectionRejectsUnsupportedAgentSchema(t *testing.T) {
	for _, when := range []string{"before", "during stop", "unversioned"} {
		t.Run(when, func(t *testing.T) {
			env, token, _ := wrongCandidate(t, testPublicOrigin)
			l := env.Layout
			key := filepath.Join(l.IdentityDir, "key.pem")
			candidate, original, fresh := readInc(t, l), hashFile(t, key), hashFile(t, token)
			change := func() {
				db, err := sql.Open("sqlite", filepath.Join(l.StateDir, "agent.db"))
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				stmt := "PRAGMA user_version=4"
				if when == "unversioned" {
					stmt = "PRAGMA user_version=0"
				}
				if _, err := db.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			}
			if when == "during stop" {
				env.Services = writeDuringStop{env.Services, change}
			} else {
				change()
			}
			calls := recordEnroll(t, env)
			if _, err := Reenroll(t.Context(), env, token); err == nil || len(*calls) != 0 || readInc(t, l) != candidate || hashFile(t, key) != original || hashFile(t, token) != fresh {
				t.Fatalf("unknown agent schema authorized retirement: calls=%d, error=%v", len(*calls), err)
			}
		})
	}
}

func TestENR03_SetupWaitNonblockingNode(t *testing.T) {
	env, _ := alreadyInstalled(t)
	l := env.Layout
	mustRemove(t, l.nodeFile())
	for _, withUsage := range []bool{false, true} {
		if withUsage {
			usageOwner(t, l, nodeInfo{NodeID: uuid.NewString(), NodeIncarnationID: uuid.NewString()})
		}
		if err := unix.Mkfifo(l.nodeFile(), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		done := make(chan error, 1)
		go func() { done <- NetbirdUp(ctx, env) }()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), "wait was stopped") {
				t.Errorf("expected cancellation, got %v", err)
			}
			mustRemove(t, l.nodeFile())
		case <-time.After(time.Second):
			// Release an old blocking reader so even a failing run can exit.
			f, err := os.OpenFile(l.nodeFile(), os.O_RDWR|unix.O_NONBLOCK, 0)
			if err != nil {
				t.Fatal(err)
			}
			mustRemove(t, l.nodeFile())
			_ = f.Close()
			<-done
			t.Errorf("FIFO blocked setup cancellation (usage=%v)", withUsage)
		}
		cancel()
	}
}

func TestENR03_SetupWaitLateKeyAndCancellation(t *testing.T) {
	env, _ := alreadyInstalled(t)
	key := filepath.Join(env.Layout.IdentityDir, "setup.key")
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		time.AfterFunc(59500*time.Millisecond, func() {
			if err := os.WriteFile(key, []byte("TEST ONLY"), 0600); err != nil {
				t.Error(err)
			}
		})
		calls := 0
		env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			calls++
			end, ok := ctx.Deadline()
			if name != "netbird" || args[0] != "up" || !ok || time.Until(end) != time.Minute {
				t.Error("late key did not get an independent client timeout")
			}
			return nil, nil
		}
		if err := NetbirdUp(t.Context(), env); err != nil || calls != 1 || time.Since(start) != 59600*time.Millisecond {
			t.Fatalf("late valid key: elapsed=%v calls=%d err=%v", time.Since(start), calls, err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := NetbirdUp(ctx, env); err == nil || !strings.Contains(err.Error(), "wait was stopped") || calls != 1 {
			t.Fatalf("canceled wait started a client: calls=%d error=%v", calls, err)
		}
	})
}
