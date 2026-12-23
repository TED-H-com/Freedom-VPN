package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/internal/secretfile"
)

// The main, members, DNS, policies and usage files each allow 1 MiB.
// Nodes retains its existing 65537-byte limit. Whitespace counts.
const (
	jsonLimit     = 1 << 20
	nodeJSONLimit = 65537
)

type jsonFile struct {
	kind, setting           string
	limit                   int64
	open, invalid, trailing string
}

// Read the entire bounded regular file before decoding. In particular,
// the end of a limited reader cannot stand in for the file's real EOF.
func readJSON(path string, dst any, spec jsonFile) *FileError {
	data, err := secretfile.Read(path, spec.limit, 0)
	if err != nil {
		switch {
		case errors.Is(err, secretfile.ErrTooLarge), errors.Is(err, secretfile.ErrNotRegular):
			name := spec.kind
			if spec.setting == "-config" {
				name = "the -config file"
			}
			return fileFailed(name+" must be a regular file of at most "+sizeWords(spec.limit), spec.kind, spec.setting, stepDecode, err, spec.limit)
		case errors.Is(err, syscall.EISDIR):
			return fileFailed(spec.invalid, spec.kind, spec.setting, stepDecode, err, spec.limit)
		default:
			return fileFailed(spec.open, spec.kind, spec.setting, stepOpen, err, spec.limit)
		}
	}
	defer clear(data)
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return fileFailed(spec.invalid, spec.kind, spec.setting, stepDecode, err, spec.limit)
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fileFailed(spec.trailing, spec.kind, spec.setting, stepTrailing, err, spec.limit)
	}
	return nil
}
