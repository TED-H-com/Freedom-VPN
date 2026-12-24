package installer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
)

func unconfirmedEnrollment() error {
	return errf(ExitFailed, "failed", "cannot confirm the agent's enrolled identity. Restore the matching identity files and agent database before retrying")
}

// node.json precedes CompleteEnrollment. A pending row with matching files
// must go back through agent enroll, which checks the certificate and key
// and commits the local transaction before attempting any network exchange.
func enrollmentCommitted(ctx context.Context, l Layout) (bool, error) {
	refused := unconfirmedEnrollment()
	info, err := os.Lstat(l.nodeFile())
	if errors.Is(err, os.ErrNotExist) {
		// The agent writes enrollment.json immediately before the request.
		// If it exists, never open a new database or generate a new key.
		request := filepath.Join(l.IdentityDir, "enrollment.json")
		if _, err := os.Lstat(request); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return false, refused
			}
			for _, path := range []string{request, filepath.Join(l.IdentityDir, "key.pem"), filepath.Join(l.StateDir, "agent.db")} {
				if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
					return false, refused
				}
			}
		}
		return false, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return false, refused
	}
	node, err := readNode(l)
	if err != nil || node.NodeID == "" || node.NodeIncarnationID == "" {
		return false, refused
	}
	return enrollmentRows(ctx, l, node, filepath.Join(l.StateDir, "agent.db"))
}

func enrollmentRows(ctx context.Context, l Layout, node nodeInfo, path string) (bool, error) {
	refused := unconfirmedEnrollment()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false, refused
	}
	db, err := openReadOnly(path)
	if err != nil {
		return false, refused
	}
	defer db.Close()
	var status, inc, id, committedInc string
	// agentstore versions 1 through 3 share these rows. Check the version
	// and identity in one snapshot before authorizing any retirement.
	err = db.QueryRowContext(ctx, `SELECT e.status, e.node_incarnation_id, COALESCE(i.node_id,''), COALESCE(i.node_incarnation_id,'')
		FROM enrollment e LEFT JOIN identity i ON e.id=i.id WHERE e.id=1
		AND (SELECT user_version FROM pragma_user_version) IN (1,2,3)`).Scan(&status, &inc, &id, &committedInc)
	if err != nil || inc != node.NodeIncarnationID {
		return false, refused
	}
	if status == "pending" && id == "" && committedInc == "" {
		for _, file := range []string{"key.pem", "cert.pem"} {
			if info, err := os.Lstat(filepath.Join(l.IdentityDir, file)); err != nil || !info.Mode().IsRegular() {
				return false, refused
			}
		}
		return false, nil
	}
	if status != "enrolled" || id != node.NodeID || committedInc != inc {
		return false, refused
	}
	return true, nil
}

// Keep the in-flight request in the agent's private working directories,
// separate from the old identity. Bind retries to the original token path
// without recording its name or reading the token.
type pendingReenrollment struct {
	Retiring      *retirement `json:"retiring,omitempty"`
	TokenPathHash string      `json:"token_path_hash,omitempty"`
	Origin        string      `json:"origin"`
	Pending       bool        `json:"pending"`
}

// An interrupted retirement is distinct from a pending request. No agent
// may run until all of this incarnation's files are out of its working tree.
type retirement struct {
	Directory   string `json:"directory"`
	Incarnation string `json:"incarnation"`
	Replacement bool   `json:"replacement,omitempty"`
}

func reenrollmentPath(l Layout) string { return filepath.Join(l.VarDir, "reenroll.pending") }

const reenrollmentRecovery = "Retry reenroll with the same token file path and original enrollment address, or run remove --purge to give up this installation and install again"

func readReenrollment(l Layout) (pendingReenrollment, bool, error) {
	var r pendingReenrollment
	path := reenrollmentPath(l)
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, false, nil
	}
	refused := errf(ExitFailed, "failed", "cannot read the pending reenrollment. Restore the intact reenroll.pending record before retrying. %s", reenrollmentRecovery)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0o600 {
		return r, false, refused
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &r) != nil || !r.Pending || (r.Origin != "" && originProblem(r.Origin, true) != "") {
		return r, false, refused
	}
	if move := r.Retiring; move != nil {
		if r.Origin == "" || r.TokenPathHash == "" || !validNodeID(move.Incarnation) ||
			!filepath.IsLocal(move.Directory) || move.Directory == "." || filepath.Base(move.Directory) != move.Directory {
			return r, false, refused
		}
	}
	return r, true, nil
}

func requireNoReenrollment(l Layout) error {
	_, pending, err := readReenrollment(l)
	if err != nil {
		return err
	}
	if pending {
		return errf(ExitFailed, "failed", "reenrollment is unfinished. %s", reenrollmentRecovery)
	}
	return nil
}

func tokenPathHash(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", errf(ExitFailed, "failed", "cannot resolve the token path. Retry reenroll with the absolute path to the original token file")
	}
	sum := sha256.Sum256([]byte(abs))
	return hex.EncodeToString(sum[:]), nil
}

func markReenrollment(l Layout, target, tokenHash string) error {
	return pendingReenrollment{Origin: target, Pending: true, TokenPathHash: tokenHash}.save(l)
}

func (r pendingReenrollment) save(l Layout) error {
	raw, err := marshalIndent(r)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(reenrollmentPath(l), raw, 0o600)
}

// An agent that has published a certificate or node record may have
// succeeded. A key and database alone precede the first request.
func neverAccepted(l Layout, err error) bool {
	for _, file := range []string{"cert.pem", "node.json"} {
		if _, statErr := os.Lstat(filepath.Join(l.IdentityDir, file)); !errors.Is(statErr, os.ErrNotExist) {
			return false
		}
	}
	_, statErr := os.Lstat(filepath.Join(l.IdentityDir, "enrollment.json"))
	return errors.Is(statErr, os.ErrNotExist) || statErr == nil && errors.Is(err, errEnrollmentRejected)
}

// Before retirement was journaled, a crash could leave only the enrolled
// database. The CLI would then report success and remove an unused token.
func checkPendingAgent(ctx context.Context, l Layout) error {
	path := filepath.Join(l.StateDir, "agent.db")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		// A legacy move may have taken the main file but left an
		// uncheckpointed commit behind. Do not open a fresh database
		// over the old sidecars without a known retirement destination.
		for _, suffix := range []string{"-wal", "-shm"} {
			if _, err := os.Lstat(path + suffix); !errors.Is(err, os.ErrNotExist) {
				return unconfirmedEnrollment()
			}
		}
		return nil
	}
	if err != nil || !st.Mode().IsRegular() {
		return unconfirmedEnrollment()
	}
	db, err := openReadOnly(path)
	if err != nil {
		return unconfirmedEnrollment()
	}
	defer db.Close()
	var safe bool
	err = db.QueryRowContext(ctx, `SELECT user_version IN (1,2,3)
		AND NOT EXISTS (SELECT 1 FROM identity)
		AND NOT EXISTS (SELECT 1 FROM enrollment WHERE status <> 'pending')
		FROM pragma_user_version`).Scan(&safe)
	if err != nil || !safe {
		return unconfirmedEnrollment()
	}
	return nil
}
