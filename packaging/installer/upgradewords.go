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

	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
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
	case errors.Is(err, syscall.EISDIR):
		return "it is a directory"
	case errors.Is(err, fs.ErrNotExist):
		return "a directory in its path is missing"
	case errors.Is(err, syscall.EEXIST):
		return "something else is already at that path"
	case errors.Is(err, syscall.ENOTEMPTY):
		return "it is a directory that is not empty"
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
	case errors.Is(err, errUnverifiedTree):
		return errUnverifiedTree.Error()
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
	return "putting back the files this run had changed also failed: " + undoCause(err) + "; the install journal " + l.journalFile() + " lists each file and where the copy of what it held before is kept"
}

// undoWords says whether the install journal undid what a failed install
// run had changed: directories, files, links, the nft marker, IPv4
// forwarding and a NetBird package it had added.
func undoWords(err error, l Layout) string {
	if err == nil {
		return "install undid the changes this run had made"
	}
	return "undoing the changes this run had made also failed: " + undoCause(err) + "; the install journal " + l.journalFile() + " lists each change"
}

// undoCause is why the first undo step failed: the journal's own refusal or
// why the file could not be put back.
func undoCause(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Msg
	}
	return writeWords(err)
}

// stepRefusal names the file step that failed and why it could not be
// written. An installer error already names its step and is kept.
func stepRefusal(err error, format string, args ...any) error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return errf(ExitFailed, "failed", "%s: %s", fmt.Sprintf(format, args...), writeWords(err))
}

// readRefusal is stepRefusal for a step that only reads a path.
func readRefusal(err error, format string, args ...any) error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return errf(ExitFailed, "failed", "%s: %s", fmt.Sprintf(format, args...), fileWords(err))
}

// installFailure keeps the code and exit status of the step that stopped an
// install run, says why in one line and says what the rollback did.
func installFailure(err, undo error, l Layout, enrollmentStarted bool) error {
	var e *Error
	if !errors.As(err, &e) {
		e = errf(ExitFailed, "failed", "%s", oneLine(err.Error()))
	}
	result := undoWords(undo, l)
	if enrollmentStarted {
		if undo == nil {
			result = "install undid the other host changes"
		}
		result = "install kept the enrollment identity and state for retry; " + result
	}
	return &Error{Exit: e.Exit, Code: e.Code, Msg: e.Msg + "; " + result}
}

// unitStopRefusal says that stopping unit failed and records that in the
// install journal; a journal that cannot take the record is named too.
func unitStopRefusal(j *Journal, unit, format string, args ...any) error {
	e := errf(ExitFailed, "failed", format, args...)
	if err := j.Note("stop-failed", unit, unit, e.Error()); err != nil {
		e.Msg += "; " + undoCause(err)
	}
	return e
}

// startFailure says why install stopped after the release was in place.
// That rollback keeps the release and stops only the services this run
// started.
func (j *Journal) startFailure(ctx context.Context, err error) error {
	undo := j.Rollback(ctx)
	var e *Error
	if !errors.As(err, &e) {
		e = errf(ExitFailed, "failed", "%s", oneLine(err.Error()))
	}
	kept := "the release stays installed, and install stopped the services this run had started"
	if j.keptWatchdog {
		kept = "the release stays installed and the watchdog remains active to protect the running agent"
	}
	if undo != nil {
		kept = "the release stays installed, but stopping the services this run had started also failed: " + undoCause(undo) + "; run install again to retry the unfinished rollback"
	}
	return &Error{Exit: e.Exit, Code: e.Code, Msg: e.Msg + "; " + kept}
}

// unpackWords says why the updater's unpacker refused a release archive
// whose size and SHA-256 already matched the signed manifest.
func unpackWords(err error) string {
	var op *updater.OpError
	if !errors.As(err, &op) {
		return writeWords(err)
	}
	switch op.Code {
	case apierr.DiskSpaceLow:
		return "the disk does not have room for the unpacked release"
	case apierr.SizeMismatch:
		return "it unpacks to more than the manifest's installed size"
	case apierr.HashMismatch:
		return "it is not a zstd-compressed archive"
	default:
		if op.Detail == "" {
			return "it holds an entry the installer does not unpack"
		}
		return "it holds an entry the installer does not unpack (" + op.Detail + ")"
	}
}
