package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/node/agent/reenrollment"
	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/google/uuid"
)

// identityNames are the agent identity files (§6.1). reenroll moves them.
// It does not delete them (§6.2, AT07).
var identityNames = []string{
	"key.pem", "cert.pem", "csr.pem", "ca.pem", "setup.key", "setup.meta",
	"node.json", "enrollment.json", "renew.csr",
}

// stateNamesBound are incarnation-bound files. The usage store is not in
// this list. usagestore.Open returns ErrIdentity when the node or
// incarnation differs and does not upload that file. usageupload resends
// stored canonical bytes and has no re-home path. Central rejects a batch
// whose incarnation disagrees with the mTLS identity (403). The old
// incarnation's unacknowledged events stay on disk, unuploaded.
var stateNamesBound = []string{"agent.db", "agent.db-wal", "agent.db-shm", "desired-state.json"}

// The update lock keeps current on the tree verified by ReenrollAt.
// A rollback can leave an older agent behind a compatible boot helper.
func supportsRetirement(ctx context.Context, env *Env, l Layout) bool {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	out, err := env.output(ctx, l.agentBin(), reenrollment.ProtocolCommand)
	return err == nil && ctx.Err() == nil && string(out) == reenrollment.ProtocolReply
}

// Reenroll stops serving, retires the local identity, and enrolls a new
// incarnation with fvpn-agent (§6.2, AT07). The usage store is not moved.
// It enrolls at the origin that install recorded.
func Reenroll(ctx context.Context, env *Env, tokenFile string) (*Result, error) {
	return ReenrollAt(ctx, env, tokenFile, "")
}

// ReenrollAt is Reenroll with an explicit enrollment origin. A non-empty
// enrollURL replaces the recorded origin for this and later enrollments;
// empty uses the recorded one.
func ReenrollAt(ctx context.Context, env *Env, tokenFile, enrollURL string) (result *Result, err error) {
	if env == nil {
		env = &Env{}
	}
	l := env.layout()
	operation, lk, err := lockInstaller(ctx, l)
	if err != nil {
		return nil, err
	}
	defer operation.Release()
	defer lk.Release()
	prior, resume, err := readReenrollment(l)
	if err != nil {
		return nil, err
	}
	recovery := reenrollmentRecovery
	// Check the marker while still holding the operation lock. This covers
	// failures during both enrollment and activation, but excludes refusals
	// that restored the old identity and failures after enrollment completed.
	defer func() {
		if err == nil {
			return
		}
		if _, statErr := os.Lstat(reenrollmentPath(l)); !errors.Is(statErr, os.ErrNotExist) {
			e := AsError(err)
			err = errf(e.Exit, e.Code, "%s. %s", e.Msg, recovery)
		}
	}()
	// A new retirement must never overlap an unsealed install. A pending
	// request from an older build has priority over rollback on every path.
	if !resume {
		journal, err := readInstallJournal(l)
		if err != nil {
			return nil, err
		}
		if journal.Phase == "open" {
			return nil, errf(ExitFailed, "failed", "the install journal is still open. Rerun the interrupted install before retrying reenroll")
		}
	}
	var committed bool
	if prior.Retiring == nil {
		committed, err = enrollmentCommitted(ctx, l)
		if err != nil {
			return nil, err
		}
	}
	tokenHash, err := tokenPathHash(tokenFile)
	if err != nil {
		return nil, err
	}
	if resume && prior.TokenPathHash != "" && prior.TokenPathHash != tokenHash {
		return nil, errf(ExitFailed, "failed", "the pending reenrollment used a different --token-file path")
	}
	// Control can accept a token for another node. The old request is
	// then committed, so a corrected token must get a fresh key and
	// incarnation. Keep both identities and the original retry binding.
	replace := resume && committed && prior.TokenPathHash != "" && usageConflict(ctx, l)
	if replace && !fileExists(tokenFile) {
		return nil, errf(ExitFailed, "failed", "%s", wrongUsageOwner)
	}
	var tokenInfo os.FileInfo
	if resume && committed && !replace {
		// The agent commits before neutralizing the file. It may have
		// failed to remove it, or a new token may now occupy that path.
		// Never overwrite a replacement during recovery.
		if _, err := os.Lstat(tokenFile); !errors.Is(err, os.ErrNotExist) {
			return nil, consumedTokenRefusal()
		}
	} else {
		if err := checkTokenFile(tokenFile, "--token-file"); err != nil {
			return nil, err
		}
		tokenInfo, err = os.Lstat(tokenFile)
		if err != nil || !tokenInfo.Mode().IsRegular() {
			return nil, errf(ExitFailed, "failed", "the token file changed. Check the original file and retry reenroll")
		}
	}
	if err := requireSystemd(env); err != nil {
		return nil, err
	}
	if !resume && !identityPresent(l) {
		return nil, errf(ExitFailed, "failed", "there is no enrolled identity to retire: %s does not exist; install enrolls a node that has none", l.nodeFile())
	}
	if !resume && !committed {
		return nil, errf(ExitFailed, "failed", "the current enrollment is incomplete. Finish install or first boot before reenrolling")
	}
	recorded, err := readFirstboot(l)
	if err != nil {
		return nil, err
	}
	target, from := recorded.EnrollURL, "the enroll_url recorded in "+l.firstbootFile()
	if enrollURL != "" {
		cfg, loadErr := updater.LoadConfig(l.updaterConfig())
		target, err = enrollOrigin(enrollURL, loadErr == nil && cfg.AllowLoopback)
		if err != nil {
			return nil, err
		}
		from = "--enroll-url"
	}
	if resume {
		if prior.Origin == "" {
			// Older markers omitted the default. A restored agent.json
			// cannot establish where an earlier request was sent.
			if enrollURL == "" && (!committed || replace) {
				return nil, errf(ExitFailed, "failed", "the pending reenrollment did not record an origin. Specify the original address with --enroll-url")
			}
		} else if enrollURL != "" && target != prior.Origin {
			return nil, errf(ExitFailed, "failed", "the pending reenrollment used a different origin")
		} else {
			target = prior.Origin
		}
	} else {
		if target == "" {
			current, ok := agentControlURL(l)
			from = "control_url in " + l.agentConfig()
			cfg, loadErr := updater.LoadConfig(l.updaterConfig())
			target, err = originFlag(from, current, loadErr == nil && cfg.AllowLoopback)
			if !ok || err != nil {
				return nil, errf(ExitFailed, "failed", "cannot determine the enrollment origin. Restore %s before retrying", from)
			}
		}
		if err := reenrollReach(ctx, env, l, target, from); err != nil {
			return nil, err
		}
	}
	if err := verifyCurrentTree(ctx, l); err != nil {
		return nil, errf(ExitFailed, "failed", "%s", err)
	}
	if err := requireBootUnits(ctx, env); err != nil {
		return nil, err
	}
	// Activation of an accepted original identity needs no further moves.
	newRetirement := !resume || replace
	if (newRetirement || prior.Retiring != nil) && !supportsRetirement(ctx, env, l) {
		recovery = "Keep the pending record, identity, usage and token intact. Pending reenrollment blocks a normal upgrade. Ask the operator to restore a verified compatible current agent"
		return nil, errf(ExitFailed, "failed", "cannot confirm that the current agent protects the database during retirement. A verified compatible release must be active before retrying reenroll")
	}
	// A unit that is still running after its stop keeps using the identity,
	// so reenroll stops there before it moves anything.
	for i, unit := range stopOrder {
		if unit == UnitBaseline {
			if err := checkBootOwner(ctx, env); err != nil {
				return nil, err
			}
		}
		state, stopErr, queryErr := stopAndCheck(ctx, env.services(), unit)
		if resume && (queryErr != nil || unitRunning(state)) {
			return nil, errf(ExitFailed, "failed", "cannot confirm that %s stopped. Stop the service before retrying", unit)
		}
		if queryErr != nil {
			return nil, errf(ExitFailed, "failed", "cannot confirm that %s stopped: %s; reenroll kept the old identity and the token file", unit, unitWords(queryErr))
		}
		if unitRunning(state) {
			return nil, reenrollStillRunning(unit, state, stopErr, stopOrder[:i], stopOrder[i+1:])
		}
	}
	if err := requireBootUnits(ctx, env); err != nil {
		return nil, err
	}
	var dest string
	var moved [][2]string
	if newRetirement {
		prior, err = beginRetirement(ctx, env, target, tokenHash, replace)
		if err != nil {
			return nil, err
		}
	}
	if prior.Retiring != nil {
		// A service started just before publication could already have
		// passed its marker check. Confirm it is still stopped before
		// touching the store. Later starts see the durable retirement.
		if state, err := env.services().Active(ctx, UnitAgent); err != nil || unitRunning(state) {
			return nil, errf(ExitFailed, "failed", "cannot confirm that %s remains stopped. Stop the service before retrying", UnitAgent)
		}
		dest = filepath.Join(l.RetiredDir, prior.Retiring.Directory)
		if err := finishRetirement(ctx, l, prior.Retiring, dest, &moved); err != nil {
			// A fresh, synchronous failure can put the old identity
			// back. An interrupted move must retain its retry record.
			if !resume && restore(moved) == nil && syncRetirement(l, dest) == nil && clearActivation(reenrollmentPath(l)) == nil {
				return nil, errf(ExitFailed, "failed", "%s. The old identity is in place and services remain stopped", AsError(err).Msg)
			}
			return nil, err
		}
		if err := markReenrollment(l, target, tokenHash); err != nil {
			return nil, errf(ExitFailed, "failed", "cannot confirm the pending reenrollment record. Restore disk access")
		}
	} else if !committed {
		if err := checkPendingAgent(ctx, l); err != nil {
			return nil, err
		}
		if prior.Origin == "" {
			prior.Origin = target
			if err := prior.save(l); err != nil {
				return nil, stepRefusal(err, "cannot record the original enrollment address")
			}
		}
	}
	if newRetirement || !committed {
		if err := enrollAgent(ctx, env, l, tokenFile, target); err != nil {
			if done, checkErr := enrollmentCommitted(ctx, l); checkErr == nil && done && fileExists(tokenFile) {
				return nil, consumedTokenRefusal()
			}
			if !resume && neverAccepted(l, err) && discardRejected(l) == nil && clearActivation(reenrollmentPath(l)) == nil {
				if errors.Is(err, errEnrollmentRejected) {
					return nil, errf(ExitFailed, "failed", "enrollment was refused before completion. %s. Check the token and retry reenroll with the correct --enroll-url", putBack(dest, moved))
				}
				return nil, errf(ExitFailed, "failed", "enrollment failed: %s; %s; the token file %s was kept", enrollWords(err), putBack(dest, moved), tokenFile)
			}
			return nil, errf(ExitFailed, "failed", "enrollment failed: %s. Services remain stopped. Keep the pending identity and database together", enrollWords(err))
		}
		if err := shredOriginal(tokenFile, tokenInfo); err != nil {
			return nil, consumedTokenRefusal()
		}
	}
	if usageConflict(ctx, l) {
		return nil, errf(ExitFailed, "failed", "%s", wrongUsageOwner)
	}
	if recorded.EnrollURL != target {
		if err := recordEnrollURL(l, target); err != nil {
			return nil, identityRefusal("%s", AsError(err).Msg)
		}
	}
	if err := refreshUpdaterIdentity(l); err != nil {
		return nil, err
	}
	_ = lk.Release()
	for _, unit := range startOrder {
		if err := startUnit(ctx, env.services(), unit); err != nil {
			return nil, startRefusal(unit, "the node enrolled with its new identity", err)
		}
	}
	if err := checkActivation(ctx, env.services()); err != nil {
		return nil, errf(ExitFailed, "failed", "%s. Check the service", AsError(err).Msg)
	}
	node, err := readNode(l)
	if err != nil {
		return nil, err
	}
	if err := clearActivation(reenrollmentPath(l)); err != nil {
		return nil, err
	}
	// Enrollment is complete. A baseline failure must be retried through
	// same-release install, without retiring the new identity again.
	baseline, err := seedBaseline(ctx, env)
	if err != nil {
		return nil, errf(ExitFailed, "baseline_failed", "reenrollment completed. %s", AsError(err).Msg)
	}
	return &Result{
		Status: statusReenrolled, IncarnationID: node.NodeIncarnationID, Baseline: baseline,
		Message: "identity retired under identity.retired; usage store kept",
	}, nil
}

// restore moves the retired files back, newest first. It tries every file
// and returns the first error, so the caller can say what was left behind.
func restore(moved [][2]string) error {
	var first error
	for i := len(moved) - 1; i >= 0; i-- {
		if err := os.Rename(moved[i][1], moved[i][0]); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// putBack moves the retired files back and says whether the old identity is
// in place after a reenroll stopped. The units were stopped first and stay
// stopped.
func putBack(dest string, moved [][2]string) string {
	const stopped = "the node's services stay stopped until reenroll succeeds or they are started again"
	if len(moved) == 0 {
		return "nothing had been moved yet, and " + stopped
	}
	if restore(moved) != nil {
		return "the old identity could not all be put back, and what was not is still under " + dest + "; " + stopped
	}
	return "the old identity was put back, and " + stopped
}

// reenrollStillRunning says which unit did not stop. reenroll stopped
// before it moved anything, so the node keeps its old identity.
func reenrollStillRunning(unit, state string, stopErr error, before, after []string) error {
	why := ""
	if stopErr != nil {
		why = "the stop failed: " + unitWords(stopErr) + "; "
	}
	left := "did not move the identity, so the node keeps its old identity"
	if len(after) > 0 {
		left = "did not stop " + andList(after) + ", and " + left
	}
	stayed := ""
	if len(before) > 0 {
		stayed = "; " + andList(before) + " stay stopped until reenroll succeeds or they are started again"
	}
	return errf(ExitFailed, "failed", "%s is still %s after reenroll asked systemd to stop it; %sreenroll stopped there: it %s%s", unit, state, why, left, stayed)
}

// retireRefusal says why the identity could not be moved under dest,
// naming the file or folder of the step that failed, and puts back what
// was moved.
func retireRefusal(dest string, err error, moved [][2]string) error {
	step := ""
	var le *os.LinkError
	var pe *fs.PathError
	switch {
	case errors.As(err, &le) && le.Old != "":
		step = le.Old + " could not be moved there: "
	case errors.As(err, &pe) && pe.Path != "":
		switch pe.Op {
		case "mkdir":
			step = "the folder " + pe.Path + " could not be created: "
		case "chmod":
			step = "the mode of " + pe.Path + " could not be set: "
		case "open", "readdirent", "readdir":
			step = "the folder " + pe.Path + " could not be read: "
		default:
			step = pe.Path + ": "
		}
	}
	return errf(ExitFailed, "failed", "cannot retire the identity into %s: %s%s; %s", dest, step, moveWords(err), putBack(dest, moved))
}

// moveWords says in plain words why a file could not be moved or a
// folder made for it.
func moveWords(err error) string {
	switch {
	case errors.Is(err, syscall.EXDEV):
		return "it is on another file system"
	case errors.Is(err, syscall.ENOTEMPTY):
		return "something else is already at that path"
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EROFS),
		errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.EISDIR), errors.Is(err, syscall.EEXIST),
		errors.Is(err, fs.ErrNotExist):
		return writeWords(err)
	}
	return "the move failed"
}

// Recheck the stopped candidate before persisting the destination, original
// token path hash and effective origin together, ahead of the first rename.
func beginRetirement(ctx context.Context, env *Env, target, tokenHash string, replace bool) (pendingReenrollment, error) {
	l := env.layout()
	node, err := readNode(l)
	if err != nil || !validNodeID(node.NodeIncarnationID) || replace && !ledgerMismatch(ctx, l, node) {
		return pendingReenrollment{}, unconfirmedEnrollment()
	}
	if done, err := enrollmentRows(ctx, l, node, filepath.Join(l.StateDir, "agent.db")); err != nil || !done {
		return pendingReenrollment{}, unconfirmedEnrollment()
	}
	stamp := env.now().UTC().Format("20060102T150405Z")
	dest := filepath.Join(l.RetiredDir, stamp)
	if err := os.MkdirAll(l.RetiredDir, 0o700); err != nil {
		return pendingReenrollment{}, retireRefusal(dest, err, nil)
	}
	// Never merge two retired identities when the clock repeats a second.
	if err := os.Mkdir(dest, 0700); errors.Is(err, os.ErrExist) {
		unique, err := os.MkdirTemp(l.RetiredDir, stamp+"-*")
		if err != nil {
			return pendingReenrollment{}, retireRefusal(dest, err, nil)
		}
		dest = unique
	} else if err != nil {
		return pendingReenrollment{}, retireRefusal(dest, err, nil)
	}
	if err := os.Chmod(l.RetiredDir, 0o700); err != nil && !os.IsNotExist(err) {
		return pendingReenrollment{}, retireRefusal(dest, err, nil)
	}

	prior := pendingReenrollment{Origin: target, Pending: true, TokenPathHash: tokenHash,
		Retiring: &reenrollment.Retirement{Directory: filepath.Base(dest), Incarnation: node.NodeIncarnationID, Replacement: replace}}
	if err := fsutil.SyncDir(l.RetiredDir); err != nil {
		return pendingReenrollment{}, retireRefusal(dest, err, nil)
	}
	if err := prior.save(l); err != nil {
		return pendingReenrollment{}, stepRefusal(err, "cannot record the pending retirement")
	}
	return prior, nil
}

// A retry can see files on both sides of the rename. Never overwrite
// an earlier retirement or open a database while its WAL is split.
func finishRetirement(ctx context.Context, l Layout, r *reenrollment.Retirement, dest string, moved *[][2]string) error {
	st, err := os.Lstat(dest)
	if err != nil || !st.IsDir() || !trustedReleaseEntry(st) {
		return unconfirmedEnrollment()
	}
	candidate := l
	if _, err := os.Lstat(l.nodeFile()); errors.Is(err, os.ErrNotExist) {
		candidate.IdentityDir = dest
	}
	node, err := readNode(candidate)
	if err != nil || node.NodeIncarnationID != r.Incarnation || r.Replacement && !ledgerMismatch(ctx, l, node) {
		return unconfirmedEnrollment()
	}
	store := filepath.Join(l.StateDir, "agent.db")
	_, statErr := os.Lstat(store)
	dbMoved := errors.Is(statErr, os.ErrNotExist)
	if dbMoved && candidate.IdentityDir != dest {
		// The database is always moved after the entire identity.
		return unconfirmedEnrollment()
	}
	if !dbMoved {
		// An unexpected new main file cannot explain the old WAL. Do
		// not even open that pair, or overwrite either database.
		if _, err := os.Lstat(filepath.Join(dest, "state-agent.db")); !errors.Is(err, os.ErrNotExist) {
			return unconfirmedEnrollment()
		}
		if done, err := enrollmentRows(ctx, candidate, node, store); err != nil || !done {
			return unconfirmedEnrollment()
		}
	}
	move := func(src, dst string) error {
		if _, err := os.Lstat(src); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		if err := retireFile(src, dst); err != nil {
			return err
		}
		*moved = append(*moved, [2]string{src, dst})
		return nil
	}
	for _, name := range identityNames {
		if err := move(filepath.Join(l.IdentityDir, name), filepath.Join(dest, name)); err != nil {
			return stepRefusal(err, "cannot finish retiring the identity into %s", dest)
		}
	}
	for _, name := range stateNamesBound {
		if err := move(filepath.Join(l.StateDir, name), filepath.Join(dest, "state-"+name)); err != nil {
			return stepRefusal(err, "cannot finish retiring the identity into %s", dest)
		}
	}
	if dbMoved {
		if done, err := enrollmentRows(ctx, candidate, node, filepath.Join(dest, "state-agent.db")); err != nil || !done {
			return unconfirmedEnrollment()
		}
	}
	if err := moveTree(l.NetbirdLib, filepath.Join(dest, "netbird-lib"), moved); err != nil {
		return stepRefusal(err, "cannot finish retiring the identity into %s", dest)
	}
	if err := moveTree(l.NetbirdEtc, filepath.Join(dest, "netbird-etc"), moved); err != nil {
		return stepRefusal(err, "cannot finish retiring the identity into %s", dest)
	}

	return syncRetirement(l, dest)
}

func syncRetirement(l Layout, dest string) error {
	for _, dir := range []string{l.IdentityDir, l.StateDir, l.NetbirdLib, l.NetbirdEtc,
		filepath.Join(dest, "netbird-lib"), filepath.Join(dest, "netbird-etc"), dest} {
		if err := fsutil.SyncDir(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			return stepRefusal(err, "cannot save retirement of %s", dir)
		}
	}
	return nil
}

func retireFile(src, dst string) error {
	if _, err := os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
		return os.ErrExist
	}
	return os.Rename(src, dst)
}

func moveTree(src, dst string, moved *[][2]string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	for _, e := range entries {
		from := filepath.Join(src, e.Name())
		to := filepath.Join(dst, e.Name())
		if err := retireFile(from, to); err != nil {
			return err
		}
		*moved = append(*moved, [2]string{from, to})
	}
	return nil
}

func refreshUpdaterIdentity(l Layout) error {
	_, err := updater.LoadConfig(l.updaterConfig())
	if err != nil {
		why := "it is not a valid updater configuration; " + l.updaterBin() + " status -config " + l.updaterConfig() + " says which setting is wrong"
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
			why = fileWords(err)
		}
		return identityRefusal("cannot read the updater configuration %s: %s", l.updaterConfig(), why)
	}
	node, err := readNode(l)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(node.NodeID)
	if err != nil {
		return errf(ExitFailed, "failed", "the node identity file %s has a node_id that is not a UUID", l.nodeFile())
	}
	inc, err := uuid.Parse(node.NodeIncarnationID)
	if err != nil {
		return errf(ExitFailed, "failed", "the node identity file %s has a node_incarnation_id that is not a UUID", l.nodeFile())
	}
	// Preserve the configured fallback (including its absence). LoadConfig
	// resolves the kernel boot id for runtime use, not for writing to disk.
	original, err := os.ReadFile(l.updaterConfig())
	if err != nil {
		return identityRefusal("cannot read the updater configuration %s: %s", l.updaterConfig(), fileWords(err))
	}
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(original, &cfg); err != nil || cfg == nil {
		return identityRefusal("the updater configuration %s is not a JSON object", l.updaterConfig())
	}
	cfg["node_id"], _ = json.Marshal(id)
	cfg["incarnation_id"], _ = json.Marshal(inc)
	raw, err := marshalIndent(cfg)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(l.updaterConfig(), raw, 0o644); err != nil {
		return identityRefusal("cannot write the updater configuration %s: %s", l.updaterConfig(), writeWords(err))
	}
	return nil
}

// identityRefusal stops after enrollment, before any service starts: the
// agent holds its new identity and the updater settings do not name it yet.
func identityRefusal(format string, args ...any) error {
	return errf(ExitFailed, "failed", "%s; the agent has enrolled with its new identity, but the updater settings do not name it yet, so the node's services were not started", fmt.Sprintf(format, args...))
}

// Only called after all prior incarnation files have been retired and
// the first attempt is known to have failed before acceptance.
func discardRejected(l Layout) error {
	for _, dir := range []struct {
		path  string
		names []string
	}{{l.IdentityDir, identityNames}, {l.StateDir, stateNamesBound}} {
		for _, name := range dir.names {
			if err := os.Remove(filepath.Join(dir.path, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func consumedTokenRefusal() error {
	return errf(ExitFailed, "failed", "enrollment committed but token cleanup is unconfirmed. Delete the consumed token file or move any replacement aside")
}
