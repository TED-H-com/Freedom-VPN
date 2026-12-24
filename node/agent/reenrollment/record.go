// Package reenrollment reads the installer's durable reenrollment marker.
// The installer alone writes it. Agent startup must observe the same phase
// before SQLite can create a database or recover an outstanding WAL.
package reenrollment

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// The verified current agent must acknowledge the startup guard before
// the installer can rely on it across a reboot during retirement.
const (
	ProtocolCommand = "reenroll-protocol"
	ProtocolReply   = "fvpn-reenroll-v1 guard-retiring\n"
)

// Record binds retries to the original origin and token path without
// storing the token or its filename.
type Record struct {
	Retiring      *Retirement `json:"retiring,omitempty"`
	TokenPathHash string      `json:"token_path_hash,omitempty"`
	Origin        string      `json:"origin"`
	Pending       bool        `json:"pending"`
}

// Retirement is present from before the first rename until the installer
// has reunited and synced the incarnation's database and sidecars.
type Retirement struct {
	Directory   string `json:"directory"`
	Incarnation string `json:"incarnation"`
	Replacement bool   `json:"replacement,omitempty"`
}

// Path returns the marker beside the node's state directory.
func Path(varDir string) string { return filepath.Join(varDir, "reenroll.pending") }

// Read returns a zero record when there is no marker. A malformed or
// unreadable marker cannot establish that retirement has finished.
func Read(varDir string) (Record, error) {
	var r Record
	f, err := os.OpenFile(Path(varDir), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0o600 {
		return r, os.ErrInvalid
	}
	raw, err := io.ReadAll(f)
	if err != nil || json.Unmarshal(raw, &r) != nil || !r.Pending {
		return Record{}, os.ErrInvalid
	}
	return r, nil
}
