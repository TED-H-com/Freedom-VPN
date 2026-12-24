package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
)

// Journal records each host change before it happens (§6.3). Phase open
// means a crash should undo records[Commit:]. Seal moves Commit forward so
// a later service-start failure does not delete an identity whose enrollment
// token was already consumed (§6.2). The journal directory itself is created
// before the first record, because the record has to land somewhere, and
// rollback never removes it.
type Journal struct {
	env           *Env
	path          string
	file          journalFile
	beforeRestart func() error
	keptWatchdog  bool
}

type journalFile struct {
	BootRepair bool     `json:"boot_repair,omitempty"`
	Phase      string   `json:"phase"`
	Commit     int      `json:"commit"`
	Undone     bool     `json:"undone"`
	Records    []Record `json:"records"`
}

// Record is one intended host change and the previous value.
type Record struct {
	ForwardingCleanupPending bool   `json:"forwarding_cleanup_pending,omitempty"`
	Action                   string `json:"action"`
	Path                     string `json:"path"`
	Prev                     string `json:"prev,omitempty"`
	PrevMode                 string `json:"prev_mode,omitempty"`
	Mode                     string `json:"mode,omitempty"`
	Backup                   string `json:"backup,omitempty"`
	Data                     string `json:"data,omitempty"`
	Sticky                   bool   `json:"sticky,omitempty"`
	Confirmed                bool   `json:"confirmed,omitempty"`
	Undone                   bool   `json:"undone,omitempty"`
	Note                     string `json:"note,omitempty"`
	// Rollback can run after the prior ownership record has been restored.
	PreviewCreation *previewCreation `json:"preview_creation,omitempty"`
}

func (j *Journal) flush() error {
	raw, err := json.MarshalIndent(j.file, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return fsutil.WriteFileAtomic(j.path, raw, 0o600)
}

// Installation and removal must agree on which changes still need undo.
func readInstallJournal(l Layout) (journalFile, error) {
	var f journalFile
	path := l.journalFile()
	raw, err := readRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		why := fileWords(err)
		if errors.Is(err, os.ErrInvalid) {
			why = "it is not a regular file"
		}
		return f, errf(ExitFailed, "failed", "cannot read the install journal %s: %s. Restore the original regular file and retry the same command", path, why)
	}
	if json.Unmarshal(raw, &f) != nil || !f.validPhase() {
		return f, errf(ExitFailed, "failed", "the install journal %s is damaged. Restore the last intact journal and rerun install before removing the node", path)
	}
	return f, nil
}

func (f journalFile) validPhase() bool {
	if f.Commit < 0 || f.Commit > len(f.Records) {
		return false
	}
	switch f.Phase {
	case "open":
		return !f.Undone
	case "committed":
		return !f.Undone && f.Commit == len(f.Records)
	case "rolled_back":
		return f.Undone
	default:
		return false
	}
}

// prepareJournal rolls back an open attempt and rotates the file so the
// next attempt starts clean. A committed or already-rolled-back file is
// rotated and left as evidence.
func prepareJournal(env *Env) error {
	return prepareJournalForRestart(context.Background(), env, nil)
}

func prepareJournalForRestart(ctx context.Context, env *Env, before func() error) error {
	l := env.layout()
	path := l.journalFile()
	f, err := readInstallJournal(l)
	if err != nil || f.Phase != "open" {
		return err
	}
	j := &Journal{env: env, path: path, file: f, beforeRestart: before}
	if err := j.Rollback(ctx); err != nil {
		return errf(ExitFailed, "failed", "an earlier run stopped part way, and undoing its changes failed: %s; the install journal %s lists each change", undoCause(err), path)
	}
	if err := rotateJournal(env, path); err != nil {
		e := AsError(err)
		return errf(e.Exit, e.Code, "%s; the changes of the earlier run that stopped part way were undone first", e.Msg)
	}
	return nil
}

func rotateJournal(env *Env, path string) error {
	stamp := env.now().UTC().Format("20060102T150405.000000000Z")
	dest := filepath.Join(env.layout().InstallDir, "journal-"+stamp+".json")
	if err := os.Rename(path, dest); err != nil && !os.IsNotExist(err) {
		return stepRefusal(err, "cannot move the install journal %s to %s", path, dest)
	}
	return nil
}

func openJournal(env *Env) (*Journal, error) {
	return openOperationJournal(env, false)
}

func openOperationJournal(env *Env, repair bool) (*Journal, error) {
	l := env.layout()
	if repair {
		// Refuse a replaced daemon before rotating the existing journal.
		c, err := readBootClaim(l)
		if err != nil {
			return nil, err
		}
		if err := c.checkRepairDaemon(l); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(l.InstallDir, 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(l.journalFile()); err == nil {
		if err := rotateJournal(env, l.journalFile()); err != nil {
			return nil, err
		}
	}
	if err := os.Chmod(l.InstallDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(l.blobDir(), 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(l.blobDir(), 0o700); err != nil {
		return nil, err
	}
	j := &Journal{env: env, path: l.journalFile(), file: journalFile{Phase: "open", BootRepair: repair}}
	if err := j.flush(); err != nil {
		return nil, err
	}
	return j, nil
}

func (j *Journal) record(rec Record) error {
	j.file.Records = append(j.file.Records, rec)
	if err := j.flush(); err != nil {
		return errf(ExitFailed, "failed", "cannot write the install journal %s: %s", j.path, writeWords(err))
	}
	return nil
}

// The agent persists its key and CSR in identity and the pending request
// in state before contacting control. Even an error can mean control has
// committed (§6.2). Persist just these exceptions before invoking the agent.
func (j *Journal) protectEnrollment(l Layout) error {
	for i := range j.file.Records {
		r := &j.file.Records[i]
		if (r.Action == "mkdir" || r.Action == "chmod") && (r.Path == l.IdentityDir || r.Path == l.StateDir) {
			r.Sticky = true
		}
	}
	if err := j.flush(); err != nil {
		return stepRefusal(err, "cannot preserve enrollment state in the install journal %s", j.path)
	}
	return nil
}

// Seal keeps every record so far across a later rollback (§6.2).
func (j *Journal) Seal() error {
	j.file.Commit = len(j.file.Records)
	j.file.Phase = "open"
	return j.flush()
}

// Finish marks the attempt committed. Nothing is undone after this.
func (j *Journal) Finish() error {
	j.file.Commit = len(j.file.Records)
	j.file.Phase = "committed"
	j.file.Undone = false
	return j.flush()
}

// isDirOrLinkToDir reports whether an existing path can hold a directory:
// a directory, or a symbolic link to one, such as /var on another disk.
func isDirOrLinkToDir(st os.FileInfo, path string) bool {
	if st.IsDir() {
		return true
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return false
	}
	target, err := os.Stat(path)
	return err == nil && target.IsDir()
}

// Rollback undoes records after Commit, once. Missing files are ignored.
// Paths outside the installer layout are never removed (§6.3).
func (j *Journal) Rollback(ctx context.Context) error {
	if j.file.Undone {
		return nil
	}
	// Keep dependencies in reverse order, but a failed operation must not
	// strand unrelated host changes (e.g. the repository key or sysctl file).
	var first error
	var restart []*Record
	var blocked []string
	var servicesBlocked, networkBlocked, reloadBlocked bool
	for i := len(j.file.Records) - 1; i >= j.file.Commit; i-- {
		r := &j.file.Records[i]
		if r.Undone {
			continue
		}
		if r.Action == "stop" {
			if r.Prev == "inactive" || r.Prev == "failed" {
				r.Undone = true
			} else {
				restart = append(restart, r)
			}
			continue
		}
		if r.Action == "start" && servicesBlocked || (r.Action == "netns" || r.Action == "link") && networkBlocked || r.Action == "reload" && reloadBlocked {
			continue
		}
		if r.Path != "" && slices.ContainsFunc(blocked, func(path string) bool {
			return path == r.Path || strings.HasPrefix(path, r.Path+string(os.PathSeparator))
		}) {
			continue
		}
		if err := j.rollbackRecord(ctx, r); err != nil {
			if first == nil {
				first = err
			}
			l := j.env.layout()
			if r.Data == UnitBaseline || l.bootFile(r.Path) {
				// Keep the boot dependency and its evidence together until retry.
				blocked = append(blocked, l.bootHelper(), l.bootOwnership(), l.baselineUnit(), filepath.Join(l.SystemdDir, UnitNetbird))
				reloadBlocked = true
			}
			switch r.Action {
			case "start":
				servicesBlocked = true
			case "link", "netns":
				networkBlocked = true
			case "enable":
				blocked = append(blocked, filepath.Join(j.env.layout().SystemdDir, r.Data))
				reloadBlocked = true
			case "write", "mkdir", "chmod", "symlink":
				blocked = append(blocked, r.Path)
				if filepath.Dir(r.Path) == j.env.layout().SystemdDir {
					reloadBlocked = true
				}
			}
			continue
		}
		r.Undone = true
		// Persist a confirmed disable before deleting its unit file. After
		// removal is-enabled may no longer have an answer.
		if r.Action == "enable" {
			if err := j.flush(); err != nil {
				return stepRefusal(err, "cannot save unit rollback progress in %s, restore write access and retry install", j.path)
			}
		}
	}
	// Restart only when the prior tree, settings and unit state are intact.
	// Persist progress before releasing the shared lock for the first start.
	if first == nil && len(restart) > 0 {
		first = j.flush()
		for _, r := range restart {
			if first != nil {
				break
			}
			first = j.rollbackRecord(ctx, r)
			if first == nil {
				r.Undone = true
			}
		}
	}
	if first != nil {
		j.file.Phase = "open"
		if saveErr := j.flush(); saveErr != nil {
			return errf(ExitFailed, "failed", "%s; cannot save rollback progress in %s: %s. Restore write access and retry install", undoCause(first), j.path, writeWords(saveErr))
		}
		return first
	}
	j.file.Undone = true
	j.file.Phase = "rolled_back"
	return j.flush()
}

func (j *Journal) rollbackRecord(ctx context.Context, rec *Record) error {
	if rec.Action != "sysctl" {
		return j.undo(ctx, *rec)
	}
	if rec.Path != j.env.layout().ProcIPForward || rec.Prev != "0" {
		return errf(ExitFailed, "failed", "rollback refused to change %s: it is not the IPv4 forwarding setting %s that install turns on", rec.Path, j.env.layout().ProcIPForward)
	}
	return restoreIPForward(j.env.layout(), rec.ForwardingCleanupPending, func() error {
		rec.ForwardingCleanupPending = true
		if err := j.flush(); err != nil {
			return stepRefusal(err, "cannot record forwarding cleanup in %s, restore write access and retry", j.path)
		}
		return nil
	})
}

func (j *Journal) undo(ctx context.Context, rec Record) error {
	if rec.Data == UnitBaseline && (rec.Action == "enable" || rec.Action == "start" || rec.Action == "stop") {
		if err := checkBootOwner(ctx, j.env); err != nil {
			return err
		}
	}
	switch rec.Action {
	case "mkdir":
		if rec.Prev != "absent" || rec.Sticky {
			return nil
		}
		if !j.env.layout().owns(rec.Path) {
			return outsideRefusal("remove the directory", rec.Path)
		}
		if err := os.RemoveAll(rec.Path); err != nil && !os.IsNotExist(err) {
			return stepRefusal(err, "cannot remove the directory %s, which this run created", rec.Path)
		}
		return nil
	case "chmod":
		if rec.Sticky {
			return nil
		}
		mode, err := parseMode(rec.PrevMode)
		if err != nil {
			return errf(ExitFailed, "failed", "cannot put back the mode of %s: the install journal records no earlier mode it can read", rec.Path)
		}
		if err := os.Chmod(rec.Path, mode); err != nil && !os.IsNotExist(err) {
			return stepRefusal(err, "cannot put back the mode of %s to %04o", rec.Path, mode.Perm())
		}
		return nil
	case "write":
		if l := j.env.layout(); rec.Path == l.baselineUnit() || rec.Data != "" && l.bootFile(rec.Path) {
			// An interrupted write may still have its original bytes. Never
			// delete a replacement, including on retry of an older journal.
			if _, err := os.Lstat(rec.Path); !os.IsNotExist(err) && !trustedBootFile(rec.Path, rec.Data) {
				if old, err := readRegular(rec.Backup); err == nil && trustedBootFile(rec.Path, bootDigest(old)) {
					return nil
				}
				return bootConflict(rec.Path)
			}
		}
		if l := j.env.layout(); rec.Path == l.sysctlFile() {
			present, matches, err := forwardingDropIn(l)
			if err != nil {
				return readRefusal(err, "check the forwarding file %s before retrying rollback", rec.Path)
			}
			if present && !matches {
				return nil
			}
		}
		if !j.env.layout().owns(rec.Path) {
			return outsideRefusal("remove or restore", rec.Path)
		}
		if rec.Prev == "absent" {
			if err := os.Remove(rec.Path); err != nil && !os.IsNotExist(err) {
				return stepRefusal(err, "cannot remove %s, which this run wrote", rec.Path)
			}
			return nil
		}
		if rec.Backup == "" {
			return nil
		}
		if err := copyFile(rec.Backup, rec.Path, parseModeOr(rec.PrevMode, 0o600)); err != nil {
			return restoreRefusal(err, rec.Path, rec.Backup)
		}
		return nil
	case "symlink":
		if !j.env.layout().owns(rec.Path) {
			return outsideRefusal("change the link", rec.Path)
		}
		if err := os.Remove(rec.Path); err != nil && !os.IsNotExist(err) {
			return stepRefusal(err, "cannot remove the link %s, which this run changed", rec.Path)
		}
		if rec.Prev != "" && rec.Prev != "absent" {
			if err := os.Symlink(rec.Prev, rec.Path); err != nil {
				return stepRefusal(err, "cannot point %s back to %s", rec.Path, rec.Prev)
			}
		}
		return nil
	case "nft-table":
		// Legacy journals named the agent's table. D-116 leaves it intact.
		return nil
	case "nft-marker-table":
		if rec.Data != j.env.layout().markerTable() {
			return errf(ExitFailed, "failed", "rollback refused to delete the nft table %s: it is not the installer's marker table %s", plainValue(rec.Data), j.env.layout().markerTable())
		}
		return removeMarker(ctx, j.env)
	case "netns", "link":
		if rec.Action == "netns" && rec.Data != j.env.layout().NetnsName || rec.Action == "link" && !ifNameRE.MatchString(rec.Data) {
			return errf(ExitFailed, "failed", "invalid network object in the install journal. Restore the correct journal before retrying install")
		}
		if !rec.Confirmed {
			if present, err := ipObjectPresent(ctx, j.env, rec.Action, rec.Data); err != nil || !present {
				return err
			}
			return errf(ExitFailed, "failed", "creation of %s %s was not confirmed. Check its owner and move it aside before retrying install", rec.Action, rec.Data)
		}
		return removeIPObject(ctx, j.env, rec.Action, rec.Data, rec.PreviewCreation)
	case "enable":
		if !slices.Contains(requiredUnits, rec.Data) {
			return errf(ExitFailed, "failed", "unknown enabled unit. Restore the install journal before retrying")
		}
		// Legacy rollback saved progress only after removing the files.
		// Require evidence this attempt created the unit and that it is
		// gone. Never interpret an is-enabled error as "disabled".
		path := filepath.Join(j.env.layout().SystemdDir, rec.Data)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) && slices.ContainsFunc(j.file.Records[j.file.Commit:], func(r Record) bool {
			return r.Action == "write" && r.Path == path && r.Prev == "absent"
		}) {
			return nil
		}
		services := j.env.services()
		if err := services.Disable(ctx, rec.Data); err != nil {
			return errf(ExitFailed, "failed", "cannot disable %s: %s. Restore systemd access and retry install", rec.Data, unitWords(err))
		}
		if enabled, err := services.Enabled(ctx, rec.Data); err != nil || enabled {
			return errf(ExitFailed, "failed", "cannot confirm that %s is disabled. Check systemd and retry install", rec.Data)
		}
		return nil
	case "reload":
		if err := j.env.services().DaemonReload(ctx); err != nil {
			return errf(ExitFailed, "failed", "cannot reload the restored units: %s. Restore systemd access and retry install", unitWords(err))
		}
		return nil
	case "start":
		services := j.env.services()
		if rec.Data == UnitWatchdog {
			// A repair can add protection to an already running agent. There
			// is no agent start to undo in that case, even on a crash retry.
			startedAgent := slices.ContainsFunc(j.file.Records[j.file.Commit:], func(r Record) bool { return r.Action == "start" && r.Data == UnitAgent })
			if !startedAgent {
				if state, err := services.Active(ctx, UnitAgent); err == nil && state == "active" {
					j.keptWatchdog = true
					return nil
				}
			}
			if err := confirmAgentStopped(ctx, services); err != nil {
				return err
			}
		}
		if err := services.Stop(ctx, rec.Data); err != nil {
			return errf(ExitFailed, "failed", "cannot stop %s: %s", rec.Data, unitWords(err))
		}
		if rec.Data == UnitAgent {
			return confirmAgentStopped(ctx, services)
		}
		return nil
	case "stop":
		if !slices.Contains(requiredUnits, rec.Data) {
			return errf(ExitFailed, "failed", "unknown stopped unit. Restore the install journal before retrying")
		}
		if err := verifyCurrentTree(ctx, j.env.layout()); err != nil {
			return errf(ExitFailed, "failed", "cannot restart %s: %s", rec.Data, err)
		}
		if j.beforeRestart != nil {
			if err := j.beforeRestart(); err != nil {
				return errf(ExitFailed, "failed", "cannot release the update lock before restarting %s. Check the lock and retry install", rec.Data)
			}
			j.beforeRestart = nil
		}
		if err := startUnit(ctx, j.env.services(), rec.Data); err != nil {
			return errf(ExitFailed, "failed", "cannot restart %s: %s", rec.Data, unitWords(err))
		}
		return nil
	case "package":
		if rec.Data != "netbird" {
			return errf(ExitFailed, "failed", "cannot confirm package ownership. Check package history and reconcile the install journal before retrying")
		}
		if !rec.Confirmed {
			present, err := netbirdPackage(ctx, j.env)
			if err != nil || !present {
				return err
			}
			return errf(ExitFailed, "failed", "netbird is installed but ownership was not confirmed. Check APT history, run apt-get remove netbird only if this install added it, then retry install")
		}
		if err := j.env.run(ctx, "apt-get", "remove", "-y", rec.Data); err != nil {
			return errf(ExitFailed, "failed", "cannot remove the package %s that this run installed: %s", plainValue(rec.Data), childWords("apt-get remove "+rec.Data, "apt-get", err))
		}
		present, err := netbirdPackage(ctx, j.env)
		if err != nil {
			return err
		}
		if present {
			return errf(ExitFailed, "failed", "netbird is still installed. Check apt-get remove netbird and retry install")
		}
		return nil
	default:
		return nil
	}
}

func confirmAgentStopped(ctx context.Context, services ServiceManager) error {
	state, err := services.Active(ctx, UnitAgent)
	if err != nil || (state != "inactive" && state != "failed") {
		return errf(ExitFailed, "failed", "kept %s running because %s could not be confirmed stopped", UnitWatchdog, UnitAgent)
	}
	return nil
}

// Chmod records the previous mode and sets mode. A matching mode is a no-op,
// so a re-run can repair a drifted directory without a new journal record (§6.3).
func (j *Journal) Chmod(path string, mode os.FileMode) error {
	st, err := os.Stat(path)
	if err != nil {
		return readRefusal(err, "cannot read the mode of %s", path)
	}
	if st.Mode().Perm() == mode.Perm() {
		return nil
	}
	if err := j.record(Record{
		Action: "chmod", Path: path,
		PrevMode: fmt.Sprintf("%04o", st.Mode().Perm()),
		Mode:     fmt.Sprintf("%04o", mode.Perm()),
	}); err != nil {
		return err
	}
	if err := os.Chmod(path, mode); err != nil {
		return stepRefusal(err, "cannot set the mode of %s to %04o", path, mode.Perm())
	}
	return nil
}

// MkdirAll records every missing path, then creates it. sticky is set on
// VarDir and InstallDir, which rollback keeps as the evidence of the attempt,
// and on a directory outside the installer layout, such as the apt sources
// directory, which rollback never removes (§6.3).
func (j *Journal) MkdirAll(path string, mode os.FileMode) error {
	path = filepath.Clean(path)
	var missing []string
	for cur := path; ; {
		st, err := os.Lstat(cur)
		if err == nil {
			if !isDirOrLinkToDir(st, cur) {
				return errf(ExitFailed, "failed", "cannot create the directory %s: %s is not a directory, and the installer does not replace it", path, cur)
			}
			break
		}
		if !os.IsNotExist(err) {
			return readRefusal(err, "cannot look at %s", cur)
		}
		missing = append(missing, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	l := j.env.layout()
	for i := len(missing) - 1; i >= 0; i-- {
		p := missing[i]
		sticky := p == l.VarDir || p == l.InstallDir || !l.owns(p)
		if err := j.record(Record{
			Action: "mkdir", Path: p, Prev: "absent",
			Mode: fmt.Sprintf("%04o", mode.Perm()), Sticky: sticky,
		}); err != nil {
			return err
		}
		if err := os.Mkdir(p, mode); err != nil && !os.IsExist(err) {
			return stepRefusal(err, "cannot create the directory %s", p)
		}
		if err := os.Chmod(p, mode); err != nil {
			return stepRefusal(err, "cannot set the mode of %s to %04o", p, mode.Perm())
		}
	}
	return nil
}

// WriteFile records the previous bytes, then replaces the file.
func (j *Journal) WriteFile(path string, data []byte, mode os.FileMode) error {
	var digest string
	if j.env.layout().bootFile(path) {
		digest = bootDigest(data)
	}
	return j.replaceFileWithDigest(path, mode, digest, func() error { return fsutil.WriteFileAtomic(path, data, mode) })
}

func (j *Journal) replaceFile(path string, mode os.FileMode, write func() error) error {
	return j.replaceFileWithDigest(path, mode, "", write)
}

func (j *Journal) replaceFileWithDigest(path string, mode os.FileMode, digest string, write func() error) error {
	prev := "absent"
	prevMode := ""
	backup := ""
	if st, err := os.Lstat(path); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return errf(ExitFailed, "failed", "%s is a symbolic link, and the installer replaces only regular files", path)
		}
		if !st.Mode().IsRegular() {
			return errf(ExitFailed, "failed", "%s is not a regular file. Move it aside before retrying install", path)
		}
		prev = "present"
		prevMode = fmt.Sprintf("%04o", st.Mode().Perm())
		backup = filepath.Join(j.env.layout().blobDir(), fmt.Sprintf("%d-%s", len(j.file.Records), filepath.Base(path)))
		if err := copyFile(path, backup, 0o600); err != nil {
			return stepRefusal(err, "cannot keep a copy of %s in %s before replacing it", path, backup)
		}
	} else if !os.IsNotExist(err) {
		return readRefusal(err, "cannot look at %s", path)
	}
	if err := j.record(Record{
		Action: "write", Path: path, Prev: prev, PrevMode: prevMode, Data: digest,
		Mode: fmt.Sprintf("%04o", mode.Perm()), Backup: backup,
	}); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return stepRefusal(err, "cannot create the directory %s", filepath.Dir(path))
	}
	if err := write(); err != nil {
		return stepRefusal(err, "cannot write %s", path)
	}
	if err := os.Chmod(path, mode); err != nil {
		return stepRefusal(err, "cannot set the mode of %s to %04o", path, mode.Perm())
	}
	return nil
}

// Symlink records the previous target, then points link at target.
// target is stored verbatim (§13.5 relative current link).
func (j *Journal) Symlink(link, target string) error {
	prev := "absent"
	if t, err := os.Readlink(link); err == nil {
		prev = t
	} else if !os.IsNotExist(err) {
		return readRefusal(err, "cannot read the link %s", link)
	}
	if err := j.record(Record{Action: "symlink", Path: link, Prev: prev, Data: target}); err != nil {
		return err
	}
	if err := fsutil.SwitchSymlink(link, target); err != nil {
		return stepRefusal(err, "cannot point %s to %s", link, target)
	}
	return nil
}

func (j *Journal) Note(action, path, data, note string) error {
	return j.record(Record{Action: action, Path: path, Data: data, Note: note, Prev: "absent"})
}

// Persist a backup before recording it. On restore, a short write must
// leave the complete live version recognizable by the next rollback.
func copyFile(src, dst string, mode os.FileMode) error {
	in, err := openRegular(src)
	if err != nil {
		return err
	}
	defer in.Close()
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if st, err := os.Lstat(dst); err == nil && !st.Mode().IsRegular() {
		return os.ErrInvalid
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	out, err := os.CreateTemp(dir, ".journal-copy-*")
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			_ = out.Close()
			_ = os.Remove(out.Name())
		}
	}()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	if err := out.Chmod(mode); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Rename(out.Name(), dst); err != nil {
		return err
	}
	published = true
	return fsutil.SyncDir(dir)
}

func parseMode(s string) (os.FileMode, error) {
	var m uint32
	if _, err := fmt.Sscanf(s, "%o", &m); err != nil {
		return 0, err
	}
	return os.FileMode(m), nil
}

func parseModeOr(s string, def os.FileMode) os.FileMode {
	m, err := parseMode(s)
	if err != nil {
		return def
	}
	return m
}

// outsideRefusal says that rollback left path alone because it lies outside
// the installer's own paths, which rollback never changes (§6.3).
func outsideRefusal(what, path string) error {
	return errf(ExitFailed, "failed", "rollback refused to %s %s: it is outside the installer layout", what, path)
}

// restoreRefusal says why rollback could not put back the earlier file at
// path from the copy it kept: the copy could not be read, or the file could
// not be written.
func restoreRefusal(err error, path, backup string) error {
	var pe *fs.PathError
	// The regular-file check can fail before the backup is opened.
	if errors.As(err, &pe) && pe.Path == backup {
		return errf(ExitFailed, "failed", "cannot put back the earlier %s: its copy %s could not be read: %s", path, backup, fileWords(err))
	}
	return stepRefusal(err, "cannot put back the earlier %s from its copy %s", path, backup)
}

// A recorded intent is not proof of creation. Persist confirmation only
// after verifying the created object or installed package.
func (j *Journal) confirmCreation() error {
	rec := &j.file.Records[len(j.file.Records)-1]
	rec.Confirmed = true
	if err := j.flush(); err != nil {
		return stepRefusal(err, "cannot record creation of %s %s, check the journal before retrying install", rec.Action, rec.Data)
	}
	return nil
}
