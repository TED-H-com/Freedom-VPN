package installer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// imageNotReady ends every image-prepare refusal after the units were
// stopped. The disk must not be cloned until a later run finishes (§6.3,
// ENR03), and that run needs the flag only while an identity is still there.
const imageNotReady = "this disk is not ready to clone until image-prepare --i-am-building-an-image runs again and finishes"

// imageRefusal names the image-prepare step that stopped and says the disk
// is not ready to clone.
func imageRefusal(format string, args ...any) error {
	return errf(ExitFailed, "failed", format+"; "+imageNotReady, args...)
}

// imageStillRunning says which unit did not stop. image-prepare stopped
// before it deleted anything, so the disk keeps its identity and state.
func imageStillRunning(unit, state string, stopErr error, after []string) error {
	why := ""
	if stopErr != nil {
		why = "the stop failed: " + unitWords(stopErr) + "; "
	}
	left := "did not delete any generated file or empty the machine ID"
	if len(after) > 0 {
		left = "did not stop " + andList(after) + ", and " + left
	}
	return imageRefusal("%s is still %s after image-prepare asked systemd to stop it; %simage-prepare stopped there: it %s", unit, state, why, left)
}

// firstBootRefusal names the first-boot step that stopped before
// enrollment. The token file is still there, so the unit's start condition
// still holds.
func firstBootRefusal(format string, args ...any) error {
	return errf(ExitFailed, "failed", format+"; first boot stopped before enrolling and kept the token file, so it tries again at the next boot or when "+UnitFirstboot+" is started again", args...)
}

// removeWords says in plain words why a file or directory could not be
// deleted.
func removeWords(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.Is(err, syscall.EROFS):
		return "the file system is read-only"
	case errors.Is(err, syscall.EBUSY):
		return "it is in use"
	case errors.Is(err, syscall.ENOTEMPTY), errors.Is(err, syscall.EEXIST):
		return "it is a directory that is not empty"
	case errors.Is(err, syscall.ENOTDIR):
		return "a file is where a directory should be"
	default:
		return "it could not be deleted"
	}
}

// deleteForImage deletes one generated file. A file that is already gone is
// what image-prepare wants; any other failure stops it, because a clone
// would carry the file (§6.3).
func deleteForImage(path, what string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return imageRefusal("cannot delete the %s %s: %s", what, path, removeWords(err))
	}
	return nil
}

// clearForImage deletes everything inside dir and keeps dir itself. A
// missing dir has nothing to clear.
func clearForImage(dir, what string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return imageRefusal("cannot read the %s directory %s: %s", what, dir, fileWords(err))
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if err := os.RemoveAll(path); err != nil {
			return imageRefusal("cannot delete the %s %s: %s", what, path, removeWords(err))
		}
	}
	return nil
}
