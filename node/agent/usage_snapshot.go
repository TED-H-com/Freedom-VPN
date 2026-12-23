package agent

import (
	"context"
	"errors"
	"fmt"

	"github.com/TED-H-com/Freedom-VPN/node/internal/usagestore"
)

// Snapshot exit codes. ExitUsage (64) is still the host_reserve_bps failure.
const (
	// ExitSnapshotArgs is a bad invocation or an unusable config file.
	ExitSnapshotArgs = 2
	// ExitSnapshotAbsent means the usage database file is not there.
	ExitSnapshotAbsent = 3
	// ExitSnapshotLocked means SQLite stayed busy for the whole bounded wait.
	ExitSnapshotLocked = 4
	// ExitSnapshotCorrupt means the file is not a readable usage ledger.
	ExitSnapshotCorrupt = 5
)

// The stderr line of a failed snapshot opens with one of these, then says
// which file and why. Operators and the guides match the openings.
const (
	msgSnapshotAbsent  = "fvpn-agent: usage store is absent"
	msgSnapshotLocked  = "fvpn-agent: usage store is locked"
	msgSnapshotCorrupt = "fvpn-agent: usage store is corrupt"
)

// snapshotFailure is the stderr line for a snapshot that could not read the
// ledger at path. It names the file and says why in words, with no SQLite
// text, SQL or payload.
func snapshotFailure(path string, err error) (int, string) {
	switch {
	case errors.Is(err, usagestore.ErrAbsent):
		return ExitSnapshotAbsent, fmt.Sprintf("%s: there is no file at %s, and none was created. fvpn-agent run creates the ledger there once the node is enrolled; if it has, check state_dir in the configuration.", msgSnapshotAbsent, path)
	case errors.Is(err, usagestore.ErrLocked):
		return ExitSnapshotLocked, fmt.Sprintf("%s: another process kept %s busy for the whole one-second wait, so nothing was read. Run the snapshot again.", msgSnapshotLocked, path)
	}
	why := "it is not a usage ledger this agent can read"
	var ce *usagestore.CorruptError
	if errors.As(err, &ce) {
		why = ce.Reason
	}
	return ExitSnapshotCorrupt, fmt.Sprintf("%s: cannot read %s: %s. Nothing was changed.", msgSnapshotCorrupt, path, why)
}

// UsageSnapshot reads the ledger at cfg.UsageDBPath and returns the process
// status, the stdout bytes and a stderr line. Stdout is empty on failure.
// The stderr line names the file and says why; it has no SQL text or secret.
//
// The read does not create the database, does not migrate it, does not take
// the node update lock, and does not call the upload or ACK paths (§10.6).
func UsageSnapshot(ctx context.Context, cfg Config, jsonOut bool) (code int, stdout []byte, stderr string) {
	path := cfg.UsageDBPath()
	snap, err := usagestore.ReadSnapshot(ctx, path)
	if err != nil {
		code, msg := snapshotFailure(path, err)
		return code, nil, msg
	}
	var body []byte
	if jsonOut {
		body, err = snap.JSON()
	} else {
		body = []byte(snap.Text())
	}
	if err != nil || len(body) == 0 || body[len(body)-1] != '\n' {
		return ExitSnapshotCorrupt, nil, fmt.Sprintf("%s: the ledger at %s was read, but the snapshot could not be printed from it. Nothing was changed.", msgSnapshotCorrupt, path)
	}
	return 0, body, ""
}
