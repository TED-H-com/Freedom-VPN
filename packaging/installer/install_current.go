package installer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/packaging/release"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// Keep in sync with the agent's read-only update journal snapshot.
const maxJournalSchema = 2

// installCurrent runs under the node lock. Read the journal directly, even
// when the seed receipt is stale. Calling the installed updater for status
// here would run a binary before checking its tree against the archive.
func installCurrent(ctx context.Context, l Layout) (cur installedState, has, journaled bool, err error) {
	return journalCurrent(ctx, l, false)
}

func journalCurrent(ctx context.Context, l Layout, upgrade bool) (cur installedState, has, journaled bool, err error) {
	cur, has = readInstalled(l)
	path := filepath.Join(l.UpdateJournal, "journal.db")
	seeded := readBaseline(l).Status == "seeded"
	st, err := os.Lstat(path)
	target, linkErr := filepath.EvalSymlinks(l.CurrentLink)
	if os.IsNotExist(err) && !seeded {
		if has && linkErr == nil && target != l.releaseDir(cur.ReleaseID) {
			return cur, has, false, errf(ExitFailed, "installed_state", "the current release differs from the install record and the update journal is missing")
		}
		return cur, has, false, nil
	}
	refused := errf(ExitFailed, "installed_state", "cannot reconcile the current release with the update journal %s. Restore the matching journal and release link before retrying", path)
	if err != nil || !st.Mode().IsRegular() || !has || linkErr != nil {
		return cur, has, false, refused
	}
	db, err := openReadOnly(path)
	if err != nil {
		return cur, has, false, refused
	}
	defer db.Close()

	// Match the schema range accepted by the agent's update snapshot.
	// Recovery creates the file before its first migration transaction.
	// Version zero alone cannot distinguish that interruption from old data.
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return cur, has, false, refused
	}
	if version == 0 && !upgrade && !seeded && target == l.releaseDir(cur.ReleaseID) {
		_, baselineErr := os.Lstat(l.baselineFile())
		pending, err := activationPending(filepath.Join(l.InstallDir, "activation.pending"))
		var empty bool
		if os.IsNotExist(baselineErr) && err == nil && pending && db.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM sqlite_schema) AND (SELECT page_count FROM pragma_page_count)<=1").Scan(&empty) == nil && empty {
			return cur, has, true, nil
		}
	}
	if version < 1 || version > maxJournalSchema {
		return cur, has, false, errf(ExitFailed, "installed_state", "unsupported update journal schema. Restore a compatible journal or use the matching installer before retrying")
	}

	// Recovery can initialize an empty journal before the first activation
	// succeeds. Only the original install may retry in that state (§13.5).
	var id, digest string
	var raw []byte
	var busy, history bool
	err = db.QueryRowContext(ctx, `
		SELECT COALESCE(m.value, ''), COALESCE(r.manifest_sha256, ''), r.manifest_envelope,
			EXISTS(SELECT 1 FROM meta WHERE key='terminal_outcome' AND value='recovery_required')
			OR EXISTS(SELECT 1 FROM jobs WHERE phase != 'done')
			OR EXISTS(SELECT 1 FROM txns WHERE stage NOT IN ('locally_succeeded','rolled_back','recovery_required')),
			EXISTS(SELECT 1 FROM releases) OR EXISTS(SELECT 1 FROM jobs) OR EXISTS(SELECT 1 FROM txns)
			OR EXISTS(SELECT 1 FROM result_outbox) OR EXISTS(SELECT 1 FROM result_history)
			OR EXISTS(SELECT 1 FROM meta WHERE key='last_good_release_id' AND value != '')
		FROM (SELECT (SELECT value FROM meta WHERE key='current_release_id') AS value) m
		LEFT JOIN releases r ON r.release_id=m.value`).Scan(&id, &digest, &raw, &busy, &history)
	if err != nil || busy {
		return cur, has, false, refused
	}
	if id == "" && !seeded && target == l.releaseDir(cur.ReleaseID) {
		if !history {
			if _, err := activationPending(filepath.Join(l.InstallDir, "activation.pending")); err != nil {
				return cur, has, false, refused
			}
			// Earlier builds cleared activation.pending before seed. A valid
			// history-free journal still pins install to the recorded release
			// and digest, even when the seed receipt was never written.
			return cur, has, true, nil
		}
		// A failed checkpoint before the first switch leaves a sealed job
		// but no current journal release. Only upgrade may replay it (D-110).
		var failedOnly bool
		if upgrade && db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM jobs)
			AND NOT EXISTS(SELECT 1 FROM jobs WHERE outcome IS NOT 'failed')
			AND NOT EXISTS(SELECT 1 FROM txns WHERE destructive!=0 OR stage!='rolled_back')
			AND NOT EXISTS(SELECT 1 FROM meta WHERE key='last_good_release_id' AND value!='')`).Scan(&failedOnly) == nil && failedOnly {
			return cur, has, true, nil
		}
	}
	var record struct {
		Signed api.ReleaseManifest `json:"signed"`
	}
	sum, err := release.EnvelopeSHA256(raw)
	if err != nil || sum != digest || json.Unmarshal(raw, &record) != nil || record.Signed.ReleaseId.String() != id ||
		(id == cur.ReleaseID && digest != cur.ManifestSHA256) {
		return cur, has, false, refused
	}
	if target != l.releaseDir(id) {
		return cur, has, false, errf(ExitFailed, "installed_state", "the current release link %s points to %s, not to the directory of release %s. Restore the matching release link before retrying", l.CurrentLink, target, id)
	}
	cur.ReleaseID, cur.ManifestSHA256 = id, digest
	cur.ReleaseSequence = record.Signed.ReleaseSequence.String()
	return cur, has, true, nil
}

func openReadOnly(path string) (*sql.DB, error) {
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(50)"}
	return sql.Open("sqlite", u.String())
}

var errUnverifiedTree = errors.New("cannot verify the current programs. Restore the verified release and its matching records before retrying")

// Recheck the actual target before invoking any installed program. A
// journaled switch can leave installed.json pointing at an older release.
// The updater retains the verified tree digest even after archive cleanup.
func verifyCurrentTree(ctx context.Context, l Layout) error {
	target, err := filepath.EvalSymlinks(l.CurrentLink)
	id := filepath.Base(target)
	parsed, parseErr := uuid.Parse(id)
	if err != nil || parseErr != nil || parsed.String() != id || target != l.releaseDir(id) || !trustedRelease(l, target) {
		return errUnverifiedTree
	}
	path := filepath.Join(l.UpdateJournal, "journal.db")
	if st, err := os.Lstat(path); err == nil && (!st.Mode().IsRegular() || !trustedReleaseEntry(st)) {
		return errUnverifiedTree
	}
	if db, err := openReadOnly(path); err == nil {
		defer db.Close()
		var want string
		var version int
		if db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version) == nil && version > maxJournalSchema {
			return errUnverifiedTree
		}
		if version >= 1 && db.QueryRowContext(ctx, "SELECT tree_hash FROM releases WHERE release_id=? AND release_id=(SELECT value FROM meta WHERE key='current_release_id')", id).Scan(&want) == nil {
			got, err := fsutil.TreeHash(target)
			if err != nil || want != got {
				return errUnverifiedTree
			}
			return nil
		}
	}
	cur, has := readInstalled(l)
	if !has || cur.ReleaseID != id {
		return errUnverifiedTree
	}
	raw, err := readRegular(l.releaseManifest(id))
	if err != nil {
		return errUnverifiedTree
	}
	digest, err := release.EnvelopeSHA256(raw)
	var record struct {
		Signed api.ReleaseManifest `json:"signed"`
	}
	if err != nil || digest != cur.ManifestSHA256 || json.Unmarshal(raw, &record) != nil || record.Signed.ReleaseId.String() != id {
		return errUnverifiedTree
	}
	v := Verified{Manifest: record.Signed}
	archive := filepath.Join(l.StagingDir, releaseArtifact(v, cur.Arch).Sha256+".tar.zst")
	if err := verifyRelease(archive, target, cur.Arch, v, l, false); err != nil {
		return errUnverifiedTree
	}
	return nil
}
