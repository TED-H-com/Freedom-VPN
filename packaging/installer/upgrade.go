package installer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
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
	return upgrade(ctx, env, manifestPath, artifactPath, trustPath, false)
}

// RepairBoot uses the same verified archive and downgrade checks as Upgrade.
// It never hands off a release, starts services or changes enrollment state.
func RepairBoot(ctx context.Context, env *Env, manifestPath, artifactPath, trustPath string) (*Result, error) {
	return upgrade(ctx, env, manifestPath, artifactPath, trustPath, true)
}

func upgrade(ctx context.Context, env *Env, manifestPath, artifactPath, trustPath string, repair bool) (*Result, error) {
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
	defer func() { _ = lk.Release() }()
	if err := requireFinishedPreview(l); err != nil {
		return nil, err
	}
	if repair {
		if _, _, err := readReenrollment(l); err != nil {
			return nil, err
		}
		if journal, err := readInstallJournal(l); err != nil || journal.Phase == "open" && !journal.BootRepair {
			return nil, errf(ExitFailed, "failed", "cannot repair boot protection during an unfinished install")
		}
	} else if err := requireNoReenrollment(l); err != nil {
		return nil, err
	}
	if err := recoverJournal(ctx, env, &lk); err != nil {
		return nil, err
	}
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
	if info, err := os.Lstat(l.StagingDir); err == nil && !info.IsDir() {
		return nil, errf(ExitFailed, "failed", "release %s was not staged: cannot create the staging directory %s: a file is where a directory should be", id, l.StagingDir)
	}
	if err := verifyCurrentTree(ctx, l); err != nil {
		return nil, installedStateRefusal(err.Error())
	}
	if !repair {
		if err := checkBootOwner(ctx, env); err != nil {
			return nil, err
		}
		if err := reconcileMarker(ctx, env); err != nil {
			return nil, err
		}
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
	// The supplied path may change. Both extraction and the updater
	// handoff use the same private copy checked against the signed digest.
	if err := retainArchive(l, nil, artifactPath, p.Arch, verified); err != nil {
		return nil, err
	}
	staged := filepath.Join(l.StagingDir, releaseArtifact(verified, p.Arch).Sha256+".tar.zst")
	if err := extractRelease(staged, dest, p.Arch, verified, l); err != nil {
		return nil, err
	}
	if repair {
		if _, err := loadOwned(l); err != nil {
			return nil, err
		}
		if err := upgradeBootUnits(ctx, env, id, nil); err != nil {
			return nil, err
		}
		return &Result{Status: "boot_repaired", ReleaseID: id, Message: "Verified boot protection installed. No release switch requested. Resume the pending operation."}, nil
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
	if err := upgradeBootUnits(ctx, env, id, raw); err != nil {
		return nil, err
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
	// The updater takes the node lock itself. Do not launch the writer under it.
	if current, err := filepath.EvalSymlinks(l.CurrentLink); err == nil && current == dest && !baselineActive(ctx, env.services()) {
		if err := startUnit(ctx, env.services(), UnitBaseline); err != nil {
			return nil, errf(ExitFailed, "failed", "release %s was staged but starting %s failed: %s", id, UnitBaseline, unitWords(err))
		}
	}
	return &Result{
		Status: statusStaged, ReleaseID: id, ManifestSHA256: verified.SHA,
		ManifestPath: manifest, RequestID: requestID,
		UpdaterCommand: cmd,
		Message:        "staged; updater run completed; inspect fvpn-updater status for the apply result",
	}, nil
}

// Journal the helper, both units, the claim, enablement and handoff together.
// Never undo the first successful migration to an ungated daemon on a
// pending-record fault. A previous verified set can instead be restored.
func upgradeBootUnits(ctx context.Context, env *Env, id string, pending []byte) error {
	l := env.layout()
	protected := bootFilesMatch(l) && baselineEnabled(ctx, env.services()) && probeBootHelper(ctx, env, l.bootHelper()) == nil
	repair := pending == nil
	if err := checkBaselineFragment(ctx, env); err != nil {
		return err
	}
	legacy := false
	if _, err := bootOwnership(l); err != nil {
		if !repair || !legacyBootPair(l, id) {
			return err
		}
		legacy = true
	}
	j, err := openOperationJournal(env, repair)
	if err != nil {
		return stepRefusal(err, "cannot start the install journal in %s", l.InstallDir)
	}
	fail := func(err error) error { return installFailure(err, j.Rollback(context.WithoutCancel(ctx)), l, false) }
	if err := installUnitSet(ctx, j, id, []string{UnitBaseline, UnitNetbird}, []string{UnitBaseline}, legacy); err != nil {
		return fail(err)
	}
	if !repair {
		if !protected {
			if err := j.Seal(); err != nil {
				return fail(err)
			}
		}
		if err := j.WriteFile(l.pendingUpgrade(), pending, 0600); err != nil {
			return fail(err)
		}
	}
	commit := j.file.Commit
	if err := j.Finish(); err != nil {
		j.file.Commit = commit
		j.file.Phase = "open"
		return fail(err)
	}
	return nil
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
	journal := filepath.Join(l.UpdateJournal, "journal.db")
	if _, err := os.Lstat(journal); os.IsNotExist(err) && (target != l.releaseDir(cur.ReleaseID) || readBaseline(l).Status == "seeded") {
		return refused("the update journal %s is missing", journal)
	}
	cur, _, _, err = journalCurrent(ctx, l, true)
	if err != nil {
		return refused("%s", AsError(err).Msg)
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
