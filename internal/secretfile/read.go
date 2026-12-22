// Package secretfile reads local credentials without waiting for pipe writers.
package secretfile

import (
	"errors"
	"io"
	"os"
	"syscall"
)

var errRead = errors.New("cannot read secret file")

// Read checks the opened file so a symlink swap during rotation cannot change
// which file is validated. forbidden is a mask of disallowed permission bits.
func Read(path string, limit int64, forbidden os.FileMode) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errRead
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&forbidden != 0 || st.Size() > limit {
		return nil, errRead
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		clear(b)
		return nil, errRead
	}
	return b, nil
}
