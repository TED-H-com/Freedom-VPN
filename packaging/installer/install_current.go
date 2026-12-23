package installer

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/packaging/release"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// installCurrent runs under the node lock. Read the journal directly, even
// when the seed receipt is stale. Calling the installed updater for status
// here would run a binary before checking its tree against the archive.
func installCurrent(ctx context.Context, l Layout) (cur installedState, has, journaled bool, err error) {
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
	refused := errf(ExitFailed, "installed_state", "cannot reconcile the current release with the update journal %s, so install stopped before changing the release", path)
	if err != nil || !st.Mode().IsRegular() || !has || linkErr != nil {
		return cur, has, false, refused
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(50)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return cur, has, false, refused
	}
	defer db.Close()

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
	if id == "" && !seeded && !history && target == l.releaseDir(cur.ReleaseID) {
		return cur, has, true, nil
	}
	var record struct {
		Signed api.ReleaseManifest `json:"signed"`
	}
	sum, err := release.EnvelopeSHA256(raw)
	if err != nil || sum != digest || json.Unmarshal(raw, &record) != nil || record.Signed.ReleaseId.String() != id ||
		target != l.releaseDir(id) || (id == cur.ReleaseID && digest != cur.ManifestSHA256) {
		return cur, has, false, refused
	}
	cur.ReleaseID, cur.ManifestSHA256 = id, digest
	cur.ReleaseSequence = record.Signed.ReleaseSequence.String()
	return cur, has, true, nil
}
