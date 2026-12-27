package installer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
)

func usageOwner(t *testing.T, l Layout, n nodeInfo) {
	t.Helper()
	db, err := sql.Open("sqlite", l.usageDB())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE meta(id INTEGER PRIMARY KEY, node_id TEXT, incarnation_id TEXT);
		PRAGMA user_version=2;
		INSERT INTO meta VALUES (1, ?, ?)`, n.NodeID, n.NodeIncarnationID); err != nil {
		t.Fatal(err)
	}
}

func TestAT07_WrongNodeRefusedAndCorrected(t *testing.T) {
	env, token := installed(t)
	l := env.Layout
	original, err := readNode(l)
	if err != nil {
		t.Fatal(err)
	}
	usageOwner(t, l, original)
	before := hashFile(t, l.usageDB())
	services := &recordingServices{MemServices: env.Services.(*MemServices)}
	env.Services = services
	start := time.Now()
	_, err = Reenroll(t.Context(), env, token)
	if err == nil || !strings.Contains(err.Error(), "another node") || !strings.Contains(err.Error(), reenrollmentRecovery) || time.Since(start) > 5*time.Second {
		t.Fatalf("expected immediate identity refusal, elapsed %v, error %v", time.Since(start), err)
	}
	if calls := services.take(); slices.Contains(calls, "start "+UnitAgent) || slices.Contains(calls, "start "+UnitNetbirdUp) {
		t.Fatalf("started wrong identity: %v", calls)
	}
	if fileExists(token) || !fileExists(reenrollmentPath(l)) || fileExists(filepath.Join(l.IdentityDir, "setup.key")) || hashFile(t, l.usageDB()) != before {
		t.Fatal("lost pending recovery, retained a consumed token, wrote a key or changed usage")
	}
	other := filepath.Join(t.TempDir(), "replacement")
	writeToken(t, other)
	if _, err := Reenroll(t.Context(), env, other); err == nil || !fileExists(other) {
		t.Fatal("accepted another token path")
	}
	writeToken(t, token)
	next := env.Command
	correct := nodeInfo{NodeID: original.NodeID, NodeIncarnationID: uuid.NewString()}
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == l.agentBin() && args[0] == "enroll" {
			if fileExists(l.nodeFile()) || fileExists(filepath.Join(l.StateDir, "agent.db")) {
				t.Fatal("reused the committed wrong identity")
			}
			raw, err := marshalIndent(correct)
			if err != nil {
				t.Fatal(err)
			}
			mustWrite(t, l.nodeFile(), string(raw))
			mustWrite(t, filepath.Join(l.IdentityDir, "key.pem"), "TEST ONLY")
			return nil, fakeEnrollmentDB(l, correct, uuid.NewString(), true)
		}
		return next(ctx, name, args...)
	}
	if result, err := Reenroll(t.Context(), env, token); err != nil || result.IncarnationID != correct.NodeIncarnationID || fileExists(reenrollmentPath(l)) || hashFile(t, l.usageDB()) != before {
		t.Fatalf("corrected token did not recover: %v", err)
	}
}

func TestENR03_SetupWaitUsesCurrentIdentity(t *testing.T) {
	env, _ := alreadyInstalled(t)
	l := env.Layout
	owner := nodeInfo{NodeID: uuid.NewString(), NodeIncarnationID: uuid.NewString()}
	usageOwner(t, l, owner)
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		err := NetbirdUp(t.Context(), env)
		if err == nil || !strings.Contains(err.Error(), reenrollmentRecovery) || time.Since(start) > time.Second {
			t.Fatalf("wrong ledger elapsed %v, error %v", time.Since(start), err)
		}
	})
	// D-105 permits a new incarnation of this node. No stale failure from
	// the previous attempt may truncate the wait.
	node, err := readNode(l)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(l.usageDB()); err != nil {
		t.Fatal(err)
	}
	owner.NodeID = node.NodeID
	usageOwner(t, l, owner)
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if err := NetbirdUp(t.Context(), env); err == nil || time.Since(start) != 60*time.Second {
			t.Fatalf("slow enrollment elapsed %v, error %v", time.Since(start), err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := NetbirdUp(ctx, env); err == nil || time.Since(start) != 60*time.Second {
			t.Fatal("wait ignored cancellation")
		}
	})
}

func TestENR03_OnlyCurrentCommittedBootstrapRefusalEndsWait(t *testing.T) {
	env, _ := alreadyInstalled(t)
	l := env.Layout
	db, err := sql.Open("sqlite", filepath.Join(l.StateDir, "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT);
		INSERT INTO meta VALUES ('bootstrap_lost','1')`); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if err := NetbirdUp(t.Context(), env); err == nil || time.Since(start) > time.Second {
			t.Fatal("ignored terminal bootstrap refusal")
		}
	})
	if _, err := db.Exec(`UPDATE identity SET node_incarnation_id=?`, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if bootstrapRefused(t.Context(), l) {
		t.Fatal("stale refusal followed a different incarnation")
	}
}
