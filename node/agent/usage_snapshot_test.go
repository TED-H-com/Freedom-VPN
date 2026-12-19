package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/internal/usagestore"
)

// A failed snapshot keeps the opening operators match, then names the file
// and says why.
func TestUsageSnapshotFailureNamesTheFileAndWhy(t *testing.T) {
	const path = "/var/lib/vpn-node/state/usage.db"
	for _, tc := range []struct {
		name string
		err  error
		code int
		want string
	}{
		{"absent", fmt.Errorf("read: %w", usagestore.ErrAbsent), ExitSnapshotAbsent,
			"fvpn-agent: usage store is absent: there is no file at " + path + ", and none was created. fvpn-agent run creates the ledger there once the node is enrolled; if it has, check state_dir in the configuration."},
		{"locked", usagestore.ErrLocked, ExitSnapshotLocked,
			"fvpn-agent: usage store is locked: another process kept " + path + " busy for the whole one-second wait, so nothing was read. Run the snapshot again."},
		{"corrupt with reason", fmt.Errorf("read: %w", &usagestore.CorruptError{Reason: "event 4 fails its hash check"}), ExitSnapshotCorrupt,
			"fvpn-agent: usage store is corrupt: cannot read " + path + ": event 4 fails its hash check. Nothing was changed."},
		{"corrupt without reason", usagestore.ErrCorrupt, ExitSnapshotCorrupt,
			"fvpn-agent: usage store is corrupt: cannot read " + path + ": it is not a usage ledger this agent can read. Nothing was changed."},
	} {
		code, msg := snapshotFailure(path, tc.err)
		if code != tc.code || msg != tc.want {
			t.Fatalf("%s: %d %q\nwant %d %q", tc.name, code, msg, tc.code, tc.want)
		}
	}
}

// UsageSnapshot reports the ledger path from state_dir and prints nothing
// to stdout when the read fails.
func TestUsageSnapshotFailureUsesTheStateDirPath(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{StateDir: dir}
	db := filepath.Join(dir, "usage.db")
	code, out, msg := UsageSnapshot(context.Background(), cfg, true)
	want := "fvpn-agent: usage store is absent: there is no file at " + db + ", and none was created. fvpn-agent run creates the ledger there once the node is enrolled; if it has, check state_dir in the configuration."
	if code != ExitSnapshotAbsent || out != nil || msg != want {
		t.Fatalf("absent %d %q %q", code, out, msg)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatal("snapshot created the ledger")
	}
	if err := os.WriteFile(db, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, msg = UsageSnapshot(context.Background(), cfg, false)
	want = "fvpn-agent: usage store is corrupt: cannot read " + db + ": it is not a SQLite database. Nothing was changed."
	if code != ExitSnapshotCorrupt || out != nil || msg != want {
		t.Fatalf("corrupt %d %q %q", code, out, msg)
	}
}
