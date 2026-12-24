package installer

import (
	"context"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

const wrongUsageOwner = "the retained usage database belongs to another node. Supply a new token for the original node"

// Only a committed local identity and an authoritative, different ledger
// owner prove a conflict. D-105 explicitly permits different incarnations.
// The agent retries transient store failures and does not bootstrap until
// settlement succeeds. Neither an active service nor an old heartbeat can
// distinguish those failures from a permanently incompatible identity.
func usageConflict(ctx context.Context, l Layout) bool {
	n, err := readNode(l)
	if err != nil || !ledgerMismatch(ctx, l, n) {
		return false
	}
	committed, err := enrollmentCommitted(ctx, l)
	return err == nil && committed
}

func ledgerMismatch(ctx context.Context, l Layout, n nodeInfo) bool {
	info, err := os.Lstat(l.usageDB())
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if !validNodeID(n.NodeID) || !validNodeID(n.NodeIncarnationID) {
		return false
	}
	db, err := openReadOnly(l.usageDB())
	if err != nil {
		return false
	}
	defer db.Close()
	var owner, incarnation string
	if err := db.QueryRowContext(ctx, `SELECT node_id, incarnation_id FROM meta
		WHERE id=1 AND (SELECT user_version FROM pragma_user_version) IN (1,2)`).Scan(&owner, &incarnation); err != nil ||
		!validNodeID(owner) || !validNodeID(incarnation) || owner == n.NodeID {
		return false
	}
	return true
}

func validNodeID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}

// These durable agent flags are terminal for this incarnation only.
// Ignore absent or still-initializing stores and never inspect journal text.
func bootstrapRefused(ctx context.Context, l Layout) bool {
	n, err := readNode(l)
	if err != nil || !validNodeID(n.NodeID) || !validNodeID(n.NodeIncarnationID) {
		return false
	}
	path := filepath.Join(l.StateDir, "agent.db")
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return false
	}
	db, err := openReadOnly(path)
	if err != nil {
		return false
	}
	defer db.Close()
	var terminal bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM meta WHERE value='1'
		AND key IN ('revoked','identity_frozen','bootstrap_lost'))
		FROM identity i JOIN enrollment e ON i.id=e.id AND e.node_incarnation_id=i.node_incarnation_id
		WHERE i.id=1 AND e.status='enrolled' AND i.node_id=? AND i.node_incarnation_id=?
		AND (SELECT user_version FROM pragma_user_version) IN (1,2,3)`,
		n.NodeID, n.NodeIncarnationID).Scan(&terminal)
	return err == nil && terminal
}
