package agentstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// dirState lists the files in dir with their size, change time and bytes.
func dirState(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		body := ""
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			body = string(b)
		}
		lines = append(lines, e.Name()+" "+info.Mode().String()+" "+info.ModTime().String()+" "+body)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// A status read opens only a database that already holds the agent schema,
// and it never creates, migrates or changes a file (§17.1).
func Test17_1_ReadOnlyOpenNeverCreatesOrChangesTheDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.db")

	if _, err := OpenReadOnly(path); !errors.Is(err, ErrNoDatabase) {
		t.Fatalf("missing file: %v", err)
	}
	if got := dirState(t, dir); got != "" {
		t.Fatalf("a read of a missing database created files:\n%s", got)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	empty := dirState(t, dir)
	if _, err := OpenReadOnly(path); !errors.Is(err, ErrNoDatabase) {
		t.Fatalf("empty file: %v", err)
	}
	if got := dirState(t, dir); got != empty {
		t.Fatalf("a read of an empty file changed the directory:\n%s\nwas\n%s", got, empty)
	}
	if err := os.WriteFile(path, []byte("this is not a database file, it is text"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := OpenReadOnly(path); err == nil || errors.Is(err, ErrNoDatabase) {
		if s != nil {
			_ = s.Close()
		}
		t.Fatalf("text file: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenReadOnly(dir); err == nil || errors.Is(err, ErrNoDatabase) {
		t.Fatalf("directory: %v", err)
	}

	w, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	req, inc := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	if err := w.PutPendingEnrollment(ctx, req, inc, at); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	// The agent is stopped: there is no -wal file, and the read adds none.
	closed := dirState(t, dir)
	if strings.Contains(closed, "agent.db-wal") {
		t.Fatalf("a clean close left a -wal file:\n%s", closed)
	}
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	err = r.View(ctx, func(v *Store) error {
		e, ok, err := v.Enrollment(ctx)
		if err != nil || !ok || e.RequestID != req || e.Status != StatusPending {
			t.Fatalf("enrollment %+v %v %v", e, ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetMeta(ctx, "status_probe", "1"); err == nil {
		t.Fatal("a read-only store accepted a write")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if got := dirState(t, dir); got != closed {
		t.Fatalf("a read of a stopped agent's database changed the directory:\n%s\nwas\n%s", got, closed)
	}

	// The agent is running: the read shares its -wal file and sees what it
	// committed last, and neither the database nor the -wal file changes.
	w, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.SetMeta(ctx, "revoked", "1"); err != nil {
		t.Fatal(err)
	}
	mainFile, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wal, err := os.ReadFile(path + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	r, err = OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok, err := r.Meta(ctx, "revoked"); err != nil || !ok || v != "1" {
		t.Fatalf("revoked %q %v %v", v, ok, err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	for name, before := range map[string][]byte{path: mainFile, path + "-wal": wal} {
		after, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after, before) {
			t.Fatalf("%s changed during a read", filepath.Base(name))
		}
	}
}

// A database from a newer agent is refused, as Open refuses it.
func Test17_1_ReadOnlyOpenRefusesANewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.db")
	w, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err := OpenReadOnly(path); err == nil || !strings.Contains(err.Error(), "schema 99 is newer") {
		if s != nil {
			_ = s.Close()
		}
		t.Fatalf("newer schema: %v", err)
	}
	// Both opens name the schemas, so fvpn-agent can say the database is
	// from a newer release without reading the text.
	for name, open := range map[string]func(string) (*Store, error){"Open": Open, "OpenReadOnly": OpenReadOnly} {
		s, err := open(path)
		var newer *SchemaNewerError
		if !errors.As(err, &newer) || newer.Found != 99 || newer.Supported != schemaVersion {
			if s != nil {
				_ = s.Close()
			}
			t.Fatalf("%s: %#v", name, err)
		}
	}
}

// View reads one committed state: a write the agent commits while the read
// is in progress shows only in the next read.
func Test17_1_ViewReadsOneSnapshot(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "agent.db")
	w, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.SetMeta(ctx, "revoked", "0"); err != nil {
		t.Fatal(err)
	}
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	err = r.View(ctx, func(v *Store) error {
		if got, _, err := v.Meta(ctx, "revoked"); err != nil || got != "0" {
			t.Fatalf("first read %q %v", got, err)
		}
		if err := w.SetMeta(ctx, "revoked", "1"); err != nil {
			t.Fatal(err)
		}
		if got, _, err := v.Meta(ctx, "revoked"); err != nil || got != "0" {
			t.Fatalf("a write showed inside the snapshot: %q %v", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := r.Meta(ctx, "revoked"); err != nil || got != "1" {
		t.Fatalf("next read %q %v", got, err)
	}
}

// OutboxStatus counts reports by state and names the oldest report still
// waiting and the last one control accepted. NewestObservation is the report
// queued last, whatever its state.
func Test17_1_OutboxStatusCountsReportsByState(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "agent.db")
	w, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if st, err := r.OutboxStatus(ctx); err != nil || st != (OutboxStatus{}) {
		t.Fatalf("empty outbox %+v %v", st, err)
	}
	if _, ok, err := r.NewestObservation(ctx); ok || err != nil {
		t.Fatalf("empty outbox has a newest report: %v %v", ok, err)
	}

	at := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	ids := make([]uuid.UUID, 5)
	for i := range ids {
		ids[i] = uuid.Must(uuid.NewV7())
		if err := w.Enqueue(ctx, ids[i], []byte(`{"n":`+string(rune('0'+i))+`}`), at.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.MarkAccepted(ctx, ids[0], at.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := w.MarkAccepted(ctx, ids[1], at.Add(11*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := w.MarkConflict(ctx, ids[2]); err != nil {
		t.Fatal(err)
	}
	if err := w.BumpAttempt(ctx, ids[3], "control did not answer"); err != nil {
		t.Fatal(err)
	}
	st, err := r.OutboxStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := OutboxStatus{
		Pending: 2, Accepted: 2, Conflict: 1,
		OldestPendingAt:  at.Add(3 * time.Minute),
		NewestAcceptedAt: at.Add(11 * time.Minute),
	}
	if !st.OldestPendingAt.Equal(want.OldestPendingAt) || !st.NewestAcceptedAt.Equal(want.NewestAcceptedAt) ||
		st.Pending != want.Pending || st.Accepted != want.Accepted || st.Conflict != want.Conflict {
		t.Fatalf("outbox %+v want %+v", st, want)
	}
	payload, ok, err := r.NewestObservation(ctx)
	if err != nil || !ok || string(payload) != `{"n":4}` {
		t.Fatalf("newest %q %v %v", payload, ok, err)
	}
}
