package installer

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

// Exercise the installed executable for the probe. Enrollment itself stays
// on the local fixture. Both releases carry the same agent version metadata.
func TestAT07_RetirementRequiresGuardedCurrent(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	install := func(seq, body string) {
		t.Helper()
		stub := []byte("#!/bin/sh\nexit 0\n")
		fx, err := buildReleaseFixtureAt(filepath.Join(dir, "release-"+seq), unitDir(t), uuid.NewString(), seq, map[string][]byte{
			"fvpn-agent": []byte("#!/bin/sh\n" + body), "fvpn-updater": stub, "fvpn-watchdog": stub, "fvpn-node-install": stub,
		}, installerTestNow())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Install(t.Context(), env, mustReq(t, dir, fx)); err != nil {
			t.Fatal(err)
		}
	}
	install("1", "echo 'usage: fvpn-agent' >&2\nexit 2\n")
	token := filepath.Join(dir, "retry")
	writeToken(t, token)
	inc := readInc(t, l)
	probes := 0
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == l.agentBin() && len(args) == 1 && args[0] == "reenroll-protocol" {
			probes++
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > queryTimeout {
				t.Fatal("unbounded agent probe")
			}
			return exec.CommandContext(ctx, name, args...).Output()
		}
		return next(ctx, name, args...)
	}
	checkGuardRefusal(t, env, token)
	if probes != 1 || !unitActive(t, env.Services, UnitAgent) || fileExists(reenrollmentPath(l)) {
		t.Fatal("old current was not probed before retirement")
	}
	install("2", "echo 'fvpn-reenroll-v1 guard-retiring'\n")
	result, err := Reenroll(t.Context(), env, token)
	if err != nil || probes != 2 || result.IncarnationID == inc || fileExists(token) || fileExists(reenrollmentPath(l)) || !unitActive(t, env.Services, UnitAgent) {
		t.Fatalf("retry with guarded current: probes=%d, error=%v", probes, err)
	}
}

func checkGuardRefusal(t *testing.T, env *Env, token string) {
	t.Helper()
	l := env.Layout
	identity, state := trustHostSnapshot(t, l.IdentityDir), trustHostSnapshot(t, l.StateDir)
	fresh := hashFile(t, token)
	services := &recordingServices{MemServices: env.Services.(*MemServices)}
	next := env.Command
	defer func() { env.Services, env.Command = services.MemServices, next }()
	env.Services = services
	calls := recordEnroll(t, env)
	_, err := Reenroll(t.Context(), env, token)
	if err == nil || !strings.Contains(err.Error(), "current agent") || !strings.Contains(err.Error(), "compatible release") || strings.Contains(err.Error(), "--purge") {
		t.Errorf("expected actionable compatibility refusal, got %v", err)
	}
	if ops := services.take(); len(ops) != 0 || len(*calls) != 0 {
		t.Errorf("unsafe service or enrollment operations: %v, exchanges=%d", ops, len(*calls))
	}
	if !fileExists(token) || hashFile(t, token) != fresh || !maps.Equal(identity, trustHostSnapshot(t, l.IdentityDir)) || !maps.Equal(state, trustHostSnapshot(t, l.StateDir)) {
		t.Fatal("incompatible current changed the token, identity or stores")
	}
}

func TestAT07_RetirementGuardOnRetry(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		name := "wrong node"
		if interrupted {
			name = "interrupted move"
		}
		t.Run(name, func(t *testing.T) {
			env, token, _ := wrongCandidate(t, testPublicOrigin)
			l := env.Layout
			if interrupted {
				prior, _, err := readReenrollment(l)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := beginRetirement(t.Context(), env, prior.Origin, prior.TokenPathHash, true); err != nil {
					t.Fatal(err)
				}
			}
			marker := hashFile(t, reenrollmentPath(l))
			next := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if name == l.agentBin() && args[0] == "reenroll-protocol" {
					if interrupted {
						return []byte("fvpn-reenroll-v2 unknown\n"), nil
					}
					return nil, nil // Silent success is insufficient.
				}
				return next(ctx, name, args...)
			}
			checkGuardRefusal(t, env, token)
			if hashFile(t, reenrollmentPath(l)) != marker {
				t.Fatal("changed the pending recovery record")
			}
		})
	}
}

func TestAT07_AcceptedResumeOnLegacyCurrent(t *testing.T) {
	env, token := installed(t)
	l := env.Layout
	owner, err := readNode(l)
	if err != nil {
		t.Fatal(err)
	}
	usageOwner(t, l, owner)
	ledger, key := hashFile(t, l.usageDB()), hashFile(t, filepath.Join(l.IdentityDir, "key.pem"))
	hash, err := tokenPathHash(token)
	if err != nil {
		t.Fatal(err)
	}
	if err := markReenrollment(l, testPublicOrigin, hash); err != nil {
		t.Fatal(err)
	}
	mustRemove(t, token)
	if err := env.Services.Stop(t.Context(), UnitAgent); err != nil {
		t.Fatal(err)
	}
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == l.agentBin() {
			t.Fatalf("activation-only retry invoked agent %s", args[0])
		}
		return next(ctx, name, args...)
	}
	r, err := Reenroll(t.Context(), env, token)
	if err != nil || r.IncarnationID != owner.NodeIncarnationID || fileExists(reenrollmentPath(l)) || !unitActive(t, env.Services, UnitAgent) ||
		hashFile(t, l.usageDB()) != ledger || hashFile(t, filepath.Join(l.IdentityDir, "key.pem")) != key {
		t.Fatalf("accepted enrollment did not activate intact: %v", err)
	}
}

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
 CREATE TEMP TABLE issued AS SELECT * FROM identity;
 DELETE FROM identity;
 UPDATE enrollment SET status='pending';
 PRAGMA wal_checkpoint(TRUNCATE);
 BEGIN;
 UPDATE enrollment SET status='enrolled';
 INSERT INTO identity SELECT * FROM issued;
 COMMIT`); err != nil {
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

// Start the actual agent without running the system or control loops. The
// test executable is unpackaged. Use only the fixture's config and boot ID.
func startDuringReenroll(t *testing.T, l Layout) error {
	t.Helper()
	cfg, err := agent.LoadConfig(l.agentConfig())
	if err != nil {
		t.Fatal(err)
	}
	cfg.CurrentReleasePath = filepath.Join(l.OptDir, "unpackaged")
	e, err := agent.Start(agent.Options{Config: cfg})
	if err != nil {
		return err
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	return nil
}

// The child still starts with reenroll.pending present, after the retiring
// field is cleared. Supply the test exchange result in the real schema.
func commitAfterRetirement(t *testing.T, l Layout, n nodeInfo) error {
	t.Helper()
	if err := startDuringReenroll(t, l); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", filepath.Join(l.StateDir, "agent.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	now := installerTestNow().Format(time.RFC3339)
	_, err = db.Exec(`BEGIN;
 INSERT INTO enrollment(id,enrollment_request_id,node_incarnation_id,status,node_id,created_at,enrolled_at)
 VALUES (1,?1,?2,'enrolled',?3,?4,?4);
 INSERT INTO identity VALUES (1,?3,?2,'1',?4,'TEST ONLY');
 COMMIT`, uuid.NewString(), n.NodeIncarnationID, n.NodeID, now)
	return err
}

func TestAT07_InterruptedCorrection(t *testing.T) {
	for _, stage := range []struct {
		name             string
		legacy, splitWAL bool
		reboot, complete bool
	}{
		{name: "legacy", legacy: true}, {name: "legacy WAL", legacy: true, splitWAL: true},
		{name: "identity moved"}, {name: "database moved", splitWAL: true},
		{name: "restart after main rename", splitWAL: true, reboot: true},
		{name: "restart after all moves", splitWAL: true, reboot: true, complete: true},
	} {
		t.Run(stage.name, func(t *testing.T) {
			env, token, owner := wrongCandidate(t, testPublicOrigin)
			l := env.Layout
			key := filepath.Join(l.IdentityDir, "key.pem")
			store := filepath.Join(l.StateDir, "agent.db")
			var wal string
			if stage.reboot {
				// Replace the minimal stand-in with the real agent schema.
				n, err := readNode(l)
				if err != nil {
					t.Fatal(err)
				}
				mustRemove(t, store)
				if err := commitAfterRetirement(t, l, n); err != nil {
					t.Fatal(err)
				}
			}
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
				pending, err = beginRetirement(t.Context(), env, pending.Origin, pending.TokenPathHash, true)
				if err != nil {
					t.Fatal(err)
				}
				dest = filepath.Join(l.RetiredDir, pending.Retiring.Directory)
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
			if stage.reboot {
				sidecar := store + "-wal"
				if stage.complete {
					var moved [][2]string
					if err := finishRetirement(t.Context(), l, pending.Retiring, dest, &moved); err != nil {
						t.Fatal(err)
					}
					sidecar = retired + "-wal"
				}
				mustWrite(t, l.ProcBootID, uuid.NewString())
				err := startDuringReenroll(t, l)
				if !errors.Is(err, agent.ErrRetiring) || fileExists(store) || !fileExists(sidecar) || hashFile(t, sidecar) != wal {
					t.Errorf("startup while retiring: error=%v working database=%v WAL present=%v", err, fileExists(store), fileExists(sidecar))
				}
				if hashFile(t, token) != fresh || hashFile(t, l.usageDB()) != ledger {
					t.Fatal("startup changed token or usage")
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
				if stage.reboot {
					return nil, commitAfterRetirement(t, l, owner)
				}
				return nil, fakeEnrollmentDB(l, owner, uuid.NewString(), true)
			}
			if stage.complete {
				// An unexplained working DB alongside a retired main
				// file must be preserved for operator investigation.
				db, err := sql.Open("sqlite", store)
				if err != nil {
					t.Fatal(err)
				}
				_, err = db.Exec("CREATE TABLE unrelated(id INTEGER PRIMARY KEY)")
				if closeErr := db.Close(); err != nil || closeErr != nil {
					t.Fatalf("unexpected DB fixture: %v, %v", err, closeErr)
				}
				unexpected := hashFile(t, store)
				if _, err := Reenroll(t.Context(), env, token); err == nil || attempts != 0 ||
					hashFile(t, store) != unexpected || hashFile(t, retired) != oldDB || hashFile(t, token) != fresh {
					t.Fatalf("unexplained working store was discarded or used: %v", err)
				}
				if err := os.Rename(store, store+".saved"); err != nil {
					t.Fatal(err)
				}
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
			if stage.reboot {
				if err := startDuringReenroll(t, l); err != nil {
					t.Fatalf("agent blocked after reenrollment: %v", err)
				}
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
