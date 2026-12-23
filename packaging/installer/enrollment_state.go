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

// node.json precedes CompleteEnrollment. A pending row with matching files
// must go back through agent enroll, which checks the certificate and key
// and commits the local transaction before attempting any network exchange.
func enrollmentCommitted(ctx context.Context, l Layout) (bool, error) {
	refused := errf(ExitFailed, "failed", "cannot confirm the agent's enrolled identity. Restore the matching identity files and agent database before retrying")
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
	path := filepath.Join(l.StateDir, "agent.db")
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false, refused
	}
	db, err := openReadOnly(path)
	if err != nil {
		return false, refused
	}
	defer db.Close()
	var status, inc, id, committedInc string
	err = db.QueryRowContext(ctx, `SELECT e.status, e.node_incarnation_id, COALESCE(i.node_id,''), COALESCE(i.node_incarnation_id,'')
		FROM enrollment e LEFT JOIN identity i ON e.id=i.id WHERE e.id=1`).Scan(&status, &inc, &id, &committedInc)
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
	TokenPathHash string `json:"token_path_hash,omitempty"`
	Origin        string `json:"origin"`
	Pending       bool   `json:"pending"`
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
	raw, err := marshalIndent(pendingReenrollment{Origin: target, Pending: true, TokenPathHash: tokenHash})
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
