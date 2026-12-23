package installer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

// pendingRelease hands verification inputs to the updater's journaled apply
// path (D-080, D-089). TreePath and UpdaterCommand are informational only.
type pendingRelease struct {
	ReleaseID      string `json:"release_id"`
	ManifestPath   string `json:"manifest_path"`
	RequestID      string `json:"request_id"`
	ManifestSHA256 string `json:"manifest_sha256"`
	ArtifactPath   string `json:"artifact_path"`
	TreePath       string `json:"tree_path"`
	UpdaterCommand string `json:"updater_command"`
}

// Upgrade verifies an archive, stages it under releases/<release_id>, and
// asks the updater to run. A busy lock exits without staging (§13.5).
func Upgrade(ctx context.Context, env *Env, manifestPath, artifactPath, trustPath string) (*Result, error) {
	if env == nil {
		env = &Env{}
	}
	p, err := Identify(env)
	if err != nil {
		return nil, err
	}
	if err := requireSystemd(env); err != nil {
		return nil, err
	}
	verified, err := VerifyArchive(manifestPath, artifactPath, trustPath, p.Arch, env.now())
	if err != nil {
		return nil, err
	}
	l := env.layout()
	operation, lk, err := lockInstaller(ctx, l)
	if err != nil {
		return nil, err
	}
	defer operation.Release()
	defer lk.Release()
	cur, err := upgradeCurrent(ctx, env)
	if err != nil {
		return nil, err
	}
	id := verified.Manifest.ReleaseId.String()
	if seqCmp(cur.ReleaseSequence, verified.Manifest.ReleaseSequence.String()) > 0 ||
		(cur.ReleaseID != id && seqCmp(cur.ReleaseSequence, verified.Manifest.ReleaseSequence.String()) == 0) {
		return nil, errf(ExitFailed, "DOWNGRADE", "%s", downgradeWords(cur.ReleaseID, cur.ReleaseSequence, id, verified.Manifest.ReleaseSequence.String()))
	}
	if cur.ReleaseID == id && cur.ManifestSHA256 != verified.SHA {
		return nil, errf(ExitFailed, "IMMUTABLE", "%s", immutableWords(id, cur.ManifestSHA256, verified.SHA))
	}
	if err := reconcileMarker(ctx, env); err != nil {
		return nil, err
	}

	dest := l.releaseDir(id)
	notStaged := func(what, path string, err error) error {
		return errf(ExitFailed, "failed", "release %s was not staged: cannot %s %s: %s", id, what, path, writeWords(err))
	}
	if err := os.MkdirAll(l.StagingDir, 0o700); err != nil {
		return nil, notStaged("create the staging directory", l.StagingDir, err)
	}
	if err := os.Chmod(l.StagingDir, 0o700); err != nil {
		return nil, notStaged("set the mode of the staging directory", l.StagingDir, err)
	}
	if err := os.MkdirAll(l.ReleasesDir, 0o755); err != nil {
		return nil, notStaged("create the releases directory", l.ReleasesDir, err)
	}
	if err := extractRelease(artifactPath, dest, p.Arch, verified, l); err != nil {
		return nil, err
	}
	sum, err := fileSHA(artifactPath)
	if err != nil {
		return nil, errf(ExitFailed, "failed", "release %s was not staged: cannot read the archive %s: %s", id, artifactPath, fileWords(err))
	}
	staged := filepath.Join(l.StagingDir, sum+".tar.zst")
	if err := copyFile(artifactPath, staged, 0o644); err != nil {
		return nil, notStaged("copy the archive to", staged, err)
	}
	manifest := l.releaseManifest(id)
	if err := fsutil.WriteFileAtomic(manifest, verified.Raw, 0o600); err != nil {
		return nil, notStaged("write the release manifest", manifest, err)
	}
	requestID := uuid.NewString()
	cmd := l.updaterBin() + " run -config " + l.updaterConfig()
	pending := pendingRelease{
		ReleaseID: id, ManifestSHA256: verified.SHA, ManifestPath: manifest, RequestID: requestID,
		ArtifactPath: staged, TreePath: dest, UpdaterCommand: cmd,
	}
	raw, err := marshalIndent(pending)
	if err != nil {
		return nil, err
	}
	if err := fsutil.WriteFileAtomic(l.pendingUpgrade(), raw, 0o600); err != nil {
		return nil, notStaged("write the pending release record", l.pendingUpgrade(), err)
	}
	if err := lk.Release(); err != nil {
		return nil, err
	}
	// The updater takes the same lock. Do not hold it across run.
	if _, err := os.Stat(l.updaterConfig()); err != nil {
		return &Result{
			Status: statusStaged, ReleaseID: id, ManifestSHA256: verified.SHA,
			ManifestPath: manifest, RequestID: requestID,
			UpdaterCommand: cmd,
			Message:        "staged; the updater was not started because its settings " + l.updaterConfig() + " cannot be used",
		}, errf(ExitFailed, "updater_failed", "release %s is staged, but the updater settings %s cannot be used: %s, so the updater was not started; the updater applies the staged release on its next run once those settings are back",
			id, l.updaterConfig(), fileWords(err))
	}
	if err := env.services().Start(ctx, UnitUpdater); err != nil {
		return &Result{
			Status: statusStaged, ReleaseID: id, ManifestSHA256: verified.SHA,
			ManifestPath: manifest, RequestID: requestID,
			UpdaterCommand: cmd,
			Message:        "staged; the updater run did not succeed; fvpn-updater status says what it did with the release",
		}, errf(ExitFailed, "updater_failed", "release %s is staged, but starting %s failed: %s; fvpn-updater status says what the updater did with the release",
			id, UnitUpdater, unitWords(err))
	}
	return &Result{
		Status: statusStaged, ReleaseID: id, ManifestSHA256: verified.SHA,
		ManifestPath: manifest, RequestID: requestID,
		UpdaterCommand: cmd,
		Message:        "staged; updater run completed; inspect fvpn-updater status for the apply result",
	}, nil
}

// upgradeCurrent runs under the shared lock, before any staging or marker
// mutation. installed.json is install history: after a journaled switch the
// immutable, digest-checked journal envelope supplies the active sequence.
// Like the agent's release identity reader, this opens SQLite read-only and
// never initializes or migrates it. Unreadable evidence must not permit staging.
func upgradeCurrent(ctx context.Context, env *Env) (installedState, error) {
	l := env.layout()
	refused := func(format string, args ...any) (installedState, error) {
		return installedState{}, installedStateRefusal(fmt.Sprintf(format, args...))
	}
	cur, has := readInstalled(l)
	if !has {
		return refused("%s", installedProblem(l))
	}
	if _, err := decstr.Parse(cur.ReleaseSequence); err != nil {
		return refused("%s records release sequence %s, which is not a whole number", l.installedFile(), plainValue(cur.ReleaseSequence))
	}
	target, err := filepath.EvalSymlinks(l.CurrentLink)
	if err != nil {
		return refused("cannot follow the current release link %s: %s", l.CurrentLink, fileWords(err))
	}
	if target != l.releaseDir(cur.ReleaseID) || readBaseline(l).Status == "seeded" {
		journal := filepath.Join(l.UpdateJournal, "journal.db")
		st, err := readUpdaterStatus(ctx, env, true)
		switch {
		case err != nil:
			return refused("%s", updaterStatusWords(l, journal, err))
		case st == nil, st.CurrentReleaseID == "":
			return refused("the update journal %s records no current release", journal)
		case st.RecoveryRequired:
			return refused("the updater reports that recovery is required, so no installed release is known to be safe; %s status --journal %s says why", l.updaterBin(), journal)
		}
		u := url.URL{Scheme: "file", Path: journal, RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(50)"}
		db, err := sql.Open("sqlite", u.String())
		if err != nil {
			return refused("cannot open the update journal %s", journal)
		}
		defer db.Close()
		var raw []byte
		var digest string
		if err := db.QueryRowContext(ctx, `SELECT manifest_envelope, manifest_sha256 FROM releases WHERE release_id = ?`, st.CurrentReleaseID).Scan(&raw, &digest); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return refused("the update journal %s has no record of the current release %s", journal, st.CurrentReleaseID)
			}
			return refused("cannot read the current release %s from the update journal %s", st.CurrentReleaseID, journal)
		}
		hash, err := canonjson.HashHex(raw)
		if err != nil || hash != digest {
			return refused("the update journal's record of the current release %s does not match its SHA-256", st.CurrentReleaseID)
		}
		var record struct {
			Signed api.ReleaseManifest `json:"signed"`
		}
		if json.Unmarshal(raw, &record) != nil || record.Signed.ReleaseId.String() != st.CurrentReleaseID {
			return refused("the update journal's record of the current release %s is not that release's signed manifest", st.CurrentReleaseID)
		}
		cur.ReleaseID, cur.ManifestSHA256 = st.CurrentReleaseID, digest
		cur.ReleaseSequence = record.Signed.ReleaseSequence.String()
	}
	if _, err := decstr.Parse(cur.ReleaseSequence); err != nil {
		return refused("the current release %s has sequence %s, which is not a whole number", cur.ReleaseID, plainValue(cur.ReleaseSequence))
	}
	id, err := uuid.Parse(cur.ReleaseID)
	if err != nil || id == uuid.Nil || id.String() != cur.ReleaseID {
		return refused("%s names release %s, which is not a release ID", l.installedFile(), plainValue(cur.ReleaseID))
	}
	if target != l.releaseDir(cur.ReleaseID) {
		return refused("the current release link %s points to %s, not to the directory of release %s", l.CurrentLink, target, cur.ReleaseID)
	}
	return cur, nil
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
