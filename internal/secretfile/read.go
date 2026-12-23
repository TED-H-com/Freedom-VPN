// Package secretfile reads local credentials without waiting for pipe writers.
package secretfile

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
)

// Return only path-free reasons for diagnostics. Never wrap a PathError.
var (
	ErrOpen       = errors.New("cannot open secret file")
	ErrRead       = errors.New("cannot read secret file")
	ErrNotRegular = errors.New("not a regular file")
	ErrTooLarge   = errors.New("secret file too large")
)

// ModeError reports the permission bits of the opened file.
type ModeError struct{ Mode os.FileMode }

func (*ModeError) Error() string { return "unsafe secret file permissions" }

// Read checks the opened file so a symlink swap during rotation cannot change
// which file is validated. forbidden is a mask of disallowed permission bits.
func Read(path string, limit int64, forbidden os.FileMode) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		for _, reason := range []error{fs.ErrNotExist, fs.ErrPermission, syscall.ENOTDIR} {
			if errors.Is(err, reason) {
				return nil, reason
			}
		}
		return nil, ErrOpen
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, ErrOpen
	}
	if st.IsDir() {
		return nil, syscall.EISDIR
	}
	if !st.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	if perm := st.Mode().Perm(); perm&forbidden != 0 {
		return nil, &ModeError{Mode: perm}
	}
	if st.Size() > limit {
		return nil, ErrTooLarge
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		clear(b)
		return nil, ErrRead
	}
	if int64(len(b)) > limit {
		clear(b)
		return nil, ErrTooLarge
	}
	return b, nil
}
