package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"syscall"
)

// errStatusRelease is the updater status naming a current release that is
// not a release ID.
var errStatusRelease = errors.New("invalid current release in updater status")

// writeWords says in plain words why a file or directory could not be
// created or written.
func writeWords(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.Is(err, syscall.ENOSPC):
		return "the disk is full"
	case errors.Is(err, syscall.EROFS):
		return "the file system is read-only"
	case errors.Is(err, syscall.ENOTDIR):
		return "a file is where a directory should be"
	case errors.Is(err, fs.ErrNotExist):
		return "a directory in its path is missing"
	default:
		return "it could not be written"
	}
}

// downgradeWords says why release id cannot replace the installed release
// cur: its sequence is lower, or the same under another release ID. The
// installed values come from files on the host, so they are quoted when
// they hold anything unusual.
func downgradeWords(curID, curSeq, id, seq string) string {
	if seqCmp(curSeq, seq) == 0 {
		return fmt.Sprintf("release %s has sequence %s, the same as the installed release %s; only a release with a higher sequence can replace it", id, seq, plainValue(curID))
	}
	return fmt.Sprintf("release %s has sequence %s, lower than sequence %s of the installed release %s; the installer never moves a node back to an older release", id, seq, plainValue(curSeq), plainValue(curID))
}

// immutableWords says why a release cannot be installed again from another
// manifest.
func immutableWords(id, installedSHA, sha string) string {
	return fmt.Sprintf("release %s is already installed from the manifest with SHA-256 %s, and this manifest has SHA-256 %s; a release keeps the one signed manifest it was installed from, so use that manifest or a newer release", id, plainValue(installedSHA), sha)
}

// installedStateRefusal says why upgrade cannot tell which release the node
// runs. Nothing has been staged or changed when it is returned.
func installedStateRefusal(why string) error {
	return errf(ExitFailed, "installed_state", "cannot tell which release this node runs: %s; upgrade stopped before staging anything", why)
}

// installedProblem says why installed.json does not name the installed
// release.
func installedProblem(l Layout) string {
	path := l.installedFile()
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("cannot read %s: %s", path, fileWords(err))
	}
	var st installedState
	if json.Unmarshal(raw, &st) != nil {
		return path + " is not valid JSON"
	}
	return path + " names no release"
}

// updaterStatusWords says why `fvpn-updater status` could not say which
// release is current. The command's own output is captured, not shown, so
// the words say how to see it.
func updaterStatusWords(l Layout, journal string, err error) string {
	see := fmt.Sprintf("; run %s status --journal %s to see why", l.updaterBin(), journal)
	var exited *exec.ExitError
	var notRun *exec.Error
	var notStarted *fs.PathError
	var syntax *json.SyntaxError
	var typed *json.UnmarshalTypeError
	switch {
	case errors.As(err, &exited), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return childWords("fvpn-updater status", "", err) + see
	case errors.As(err, &notRun), errors.As(err, &notStarted) && notStarted.Op == "fork/exec":
		return childWords("fvpn-updater status", "", err)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf("the update journal %s is missing", journal)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Sprintf("cannot read the update journal %s: permission denied", journal)
	case errors.As(err, &syntax), errors.As(err, &typed):
		return "fvpn-updater status did not print its status as JSON" + see
	case errors.Is(err, errStatusRelease):
		return "fvpn-updater status names a current release that is not a release ID" + see
	default:
		return "fvpn-updater status could not read the update journal" + see
	}
}

// journalWriteWords says why the install journal could not replace path: its
// own refusal (a symbolic link) or why the write failed.
func journalWriteWords(path string, err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Msg
	}
	return "cannot replace " + path + ": " + writeWords(err)
}

// rollbackWords says whether the install journal put back what a failed run
// had changed.
func rollbackWords(err error, l Layout) string {
	if err == nil {
		return "the install journal put back every file this run had changed"
	}
	return "putting back the files this run had changed also failed: " + writeWords(err) + "; the install journal " + l.journalFile() + " lists each file and where the copy of what it held before is kept"
}
