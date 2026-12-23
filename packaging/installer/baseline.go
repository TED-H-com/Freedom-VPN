package installer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/packaging/release"
	"github.com/google/uuid"
)

// BaselineResult records the installed updater's own verification, never a
// journal entry manufactured by the installer. Probe stderr is retained so
// an older updater is distinguishable from a broken seed invocation.
type BaselineResult struct {
	Status       string         `json:"status"`
	ManifestPath string         `json:"manifest_path,omitempty"`
	TreePath     string         `json:"tree_path,omitempty"`
	Probe        CommandResult  `json:"probe"`
	Seed         *CommandResult `json:"seed,omitempty"`
}

// CommandResult is the exit code and stderr of a seed probe or invocation.
// ExitCode -1 means the process could not be started.
type CommandResult struct {
	ExitCode int    `json:"exit_code"`
	Stderr   string `json:"stderr"`

	// err is why the command did not succeed, for the words of a refusal.
	// baseline.json keeps only the exit code and stderr.
	err error
}

func captureCommand(ctx context.Context, env *Env, name string, args ...string) CommandResult {
	var stderr bytes.Buffer
	var err error
	r := CommandResult{}
	if env.Command != nil {
		var out []byte
		out, err = env.Command(ctx, name, args...)
		stderr.Write(out)
	} else if !env.AllowHost {
		err = errors.New("host command refused")
	} else {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = cleanEnv(os.Environ())
		cmd.Stderr = &stderr
		err = cmd.Run()
	}
	r.Stderr = stderr.String()
	r.err = err
	if err != nil {
		r.ExitCode = -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			r.ExitCode = ee.ExitCode()
		} else if r.Stderr == "" {
			r.Stderr = err.Error()
		}
	}
	return r
}

func seedBaseline(ctx context.Context, env *Env) (*BaselineResult, error) {
	l := env.layout()
	r := &BaselineResult{Status: "failed"}
	finish := func(cause error) (*BaselineResult, error) {
		raw, err := marshalIndent(r)
		if err == nil {
			err = fsutil.WriteFileAtomic(l.baselineFile(), raw, 0o600)
		}
		fmt.Fprintf(env.stderr(), "baseline: %s (seed probe exit %d, stderr %q)\n", r.Status, r.Probe.ExitCode, r.Probe.Stderr)
		if err != nil {
			return r, errf(ExitFailed, "baseline_failed", "cannot record the baseline result in %s: %s. Restore write access and rerun install with the same release", l.baselineFile(), writeWords(err))
		}
		return r, cause
	}
	r.Probe = captureCommand(ctx, env, l.updaterBin(), "seed", "--help")
	if r.Probe.ExitCode == 64 && strings.Contains(r.Probe.Stderr, `unknown command "seed"`) {
		r.Status = "not seeded (updater without seed)"
		return finish(nil)
	}
	// Go flag help may exit 64. Recognize seed-specific help, not general
	// usage or an arbitrary failed probe. Follow-up 14 owns the CLI contract.
	help := strings.Contains(r.Probe.Stderr, "-manifest") && strings.Contains(r.Probe.Stderr, "-tree")
	if r.Probe.ExitCode != 0 && !(r.Probe.ExitCode == 64 && help) {
		return finish(errf(ExitFailed, "baseline_failed", "updater seed probe failed: %s, so the installer cannot tell whether this updater can record the installed release; %s", seedWords(l.updaterBin()+" seed --help", r.Probe, false), baselineKept))
	}
	tree, err := filepath.EvalSymlinks(l.CurrentLink)
	if err != nil {
		return finish(errf(ExitFailed, "baseline_failed", "cannot follow the current release link %s: %s, so the updater has no release to record; %s", l.CurrentLink, fileWords(err), baselineKept))
	}
	id, err := uuid.Parse(filepath.Base(tree))
	if err != nil || id == uuid.Nil || tree != l.releaseDir(id.String()) {
		return finish(errf(ExitFailed, "baseline_failed", "the current release link %s points to %s, which is not a release directory in %s, so the updater does not record it; %s", l.CurrentLink, tree, l.ReleasesDir, baselineKept))
	}
	r.TreePath, r.ManifestPath = tree, l.releaseManifest(id.String())
	if _, err := os.Lstat(r.ManifestPath); errors.Is(err, os.ErrNotExist) {
		if err := restoreSeedManifest(ctx, l, id.String()); err != nil {
			return finish(errf(ExitFailed, "baseline_failed", "cannot restore the current manifest from the update journal. Rerun install with the signed release %s and its archive", id))
		}
	}
	seed := captureCommand(ctx, env, l.updaterBin(), "seed", "--config", l.updaterConfig(), "--manifest", r.ManifestPath, "--tree", tree)
	r.Seed = &seed
	if seed.ExitCode != 0 {
		return finish(errf(ExitFailed, "baseline_failed", "updater seed failed: %s; %s", seedWords(l.updaterBin()+" seed", seed, true), baselineKept))
	}
	r.Status = "seeded"
	return finish(nil)
}

// baselineKept says what a baseline refusal leaves in place. Seeding runs
// after the release is installed, and a refusal undoes none of it.
const baselineKept = "the installed release stays in place, and check --json baseline shows what the updater printed. Correct the problem and rerun install with the same release"

// seedWords says why a seed probe or seed run did not succeed. With said,
// it adds the first line the updater printed, which names its reason.
func seedWords(what string, r CommandResult, said bool) string {
	if r.err == nil {
		return fmt.Sprintf("%s stopped with exit status %d", what, r.ExitCode)
	}
	s := childWords(what, "", r.err)
	var exited *exec.ExitError
	if said && errors.As(r.err, &exited) && exited.ExitCode() >= 0 {
		if line := firstLine(r.Stderr); line != "" {
			s += ", saying " + strconv.Quote(line)
		}
	}
	return s
}

// firstLine is the first nonempty line after test notices, cut to 200 bytes.
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "TEST ONLY.") {
			return cutLine(line)
		}
	}
	return ""
}

func readBaseline(l Layout) *BaselineResult {
	raw, err := os.ReadFile(l.baselineFile())
	if err != nil {
		return &BaselineResult{Status: "not recorded"}
	}
	var r BaselineResult
	if json.Unmarshal(raw, &r) != nil || r.Status == "" {
		return &BaselineResult{Status: "unreadable"}
	}
	return &r
}

// Central updates keep the envelope under its digest. Recover the installer's
// copy from the journal's active release and let seed reverify it normally.
func restoreSeedManifest(ctx context.Context, l Layout, id string) error {
	db, err := openReadOnly(filepath.Join(l.UpdateJournal, "journal.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	var raw []byte
	var digest string
	if err := db.QueryRowContext(ctx, `SELECT manifest_envelope, manifest_sha256 FROM releases
		WHERE release_id=? AND release_id=(SELECT value FROM meta WHERE key='current_release_id')`, id).Scan(&raw, &digest); err != nil {
		return err
	}
	sum, err := release.EnvelopeSHA256(raw)
	if err != nil || sum != digest {
		return errUnverifiedTree
	}
	return fsutil.WriteFileAtomic(l.releaseManifest(id), raw, 0600)
}
