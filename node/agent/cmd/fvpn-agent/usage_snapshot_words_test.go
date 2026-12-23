package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/internal/usagestore"
)

// A configuration the snapshot cannot use names the file and says what is
// wrong, after the opening operators match. A missing host_reserve_bps keeps
// its fixed line and exit 64.
func TestUsageSnapshotConfigErrorsInWords(t *testing.T) {
	dir := t.TempDir()
	base := map[string]any{}
	raw, err := os.ReadFile(writeRunConfig(t, dir))
	must(t, err)
	must(t, json.Unmarshal(raw, &base))
	write := func(name string, body []byte) string {
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, body, 0o600))
		return p
	}
	without := func(name, key string) string {
		c := map[string]any{}
		for k, v := range base {
			c[k] = v
		}
		delete(c, key)
		b, err := json.Marshal(c)
		must(t, err)
		return write(name, b)
	}
	for _, tc := range []struct {
		path, why string
	}{
		{filepath.Join(dir, "missing.json"), "there is no file there"},
		{dir, "it is a directory, not a file"},
		{write("broken.json", []byte(`{"state_dir" 1}`)), "it is not valid JSON (at byte 14)"},
		{write("unknown.json", []byte(`{"enrollment_token": "x"}`)), `it names a setting this agent does not know ("enrollment_token")`},
		{without("no-ca.json", "server_ca_file"), "server_ca_file is not set"},
	} {
		var stdout, stderr bytes.Buffer
		code := usageSnapshotTo([]string{"-config", tc.path}, &stdout, &stderr)
		want := "fvpn-agent: configuration error: cannot use the configuration at " + tc.path + ": " + tc.why + ". Nothing was read.\n"
		if code != agent.ExitSnapshotArgs || stdout.Len() != 0 || stderr.String() != want {
			t.Fatalf("code %d out %q\nerr  %q\nwant %q", code, stdout.String(), stderr.String(), want)
		}
		noRawErrorText(t, stderr.String())
	}
	var stdout, stderr bytes.Buffer
	if code := usageSnapshotTo([]string{"-config", without("no-reserve.json", "host_reserve_bps")}, &stdout, &stderr); code != agent.ExitUsage || stderr.String() != hostReserveLine+"\n" {
		t.Fatalf("no reserve: %d %q", code, stderr.String())
	}
}

type refusingWriter struct{ err error }

func (w refusingWriter) Write([]byte) (int, error) { return 0, w.err }

// A snapshot that standard output refuses says so and why, and exits 1.
func TestUsageSnapshotWriteFailureInWords(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeRunConfig(t, dir)
	db := filepath.Join(dir, "state", "usage.db")
	must(t, os.MkdirAll(filepath.Dir(db), 0o700))
	st, err := usagestore.Open(db, uuid.MustParse("93bc18d9-26c2-4ec4-bf5b-0c70df89b0cb"), uuid.MustParse("d1c5d642-f6ac-4ca4-bcd6-5460d491a2e0"), usagestore.Options{})
	must(t, err)
	must(t, st.Close())
	var stderr bytes.Buffer
	code := usageSnapshotTo([]string{"-config", cfgPath, "-json"}, refusingWriter{&os.PathError{Op: "write", Path: "/dev/stdout", Err: syscall.EPIPE}}, &stderr)
	want := "fvpn-agent: usage snapshot failed: the ledger was read, but standard output did not take the snapshot (the program reading it closed the pipe). Nothing was changed; run it again.\n"
	if code != 1 || stderr.String() != want {
		t.Fatalf("code %d %q\nwant %q", code, stderr.String(), want)
	}
	noRawErrorText(t, stderr.String())

	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("write: %w", syscall.EPIPE), "the program reading it closed the pipe"},
		{&os.PathError{Op: "write", Path: "/dev/stdout", Err: syscall.ENOSPC}, "the disk is full"},
		{fmt.Errorf("write: %w", os.ErrClosed), "it is closed"},
		{errors.New("short write"), "the write failed"},
	} {
		if got := writeWords(tc.err); got != tc.want {
			t.Fatalf("writeWords(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
