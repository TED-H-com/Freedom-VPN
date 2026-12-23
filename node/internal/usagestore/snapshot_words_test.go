package usagestore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
)

// outboxStore is a ledger with one open meter epoch and one unacknowledged
// event (sequence 1), so each case below breaks one thing in it.
func outboxStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	s := openTest(t, Options{})
	at := time.Date(2026, 10, 28, 14, 0, 0, 0, time.UTC)
	epoch := openEpoch(t, s, []Counter{counterAt(testDev, testMem, "upload", 0, 0, 7)}, at)
	if _, err := s.Commit(ctx, Commit{
		Epoch: epoch, Counters: []Counter{counterAt(testDev, testMem, "upload", 1, 5, 7)},
		BootID: "boot-1", SampledAt: at.Add(10 * time.Second),
		Event: &Draft{
			EpochID: epoch, Start: at, End: at.Add(10 * time.Second), Quality: "complete",
			Records: []DraftRecord{{
				MemberID: testMem, DeviceID: testDev, BindingRevision: 7, PeriodID: "2026-10", Upload: 5,
			}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSnapshot(ctx, s.Path()); err != nil {
		t.Fatalf("untouched ledger: %v", err)
	}
	return s
}

// rewritePayload edits event 1's payload and stores it with the matching
// column hash and length. With keepHash the payload's own payload_sha256 is
// set to that hash too, so only the edited value is wrong.
func rewritePayload(t *testing.T, s *Store, keepHash bool, edit func(map[string]any)) {
	t.Helper()
	ctx := context.Background()
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT payload FROM events WHERE seq = 1`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	body := map[string]any{}
	if err := dec.Decode(&body); err != nil {
		t.Fatal(err)
	}
	edit(body)
	out, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := canonjson.HashHex(out, "payload_sha256")
	if err != nil {
		t.Fatal(err)
	}
	if keepHash {
		body["payload_sha256"] = sum
		if out, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE events SET payload = ?, payload_sha256 = ?, payload_len = ? WHERE seq = 1`, out, sum, len(out)); err != nil {
		t.Fatal(err)
	}
}

func execAll(t *testing.T, s *Store, stmts ...string) {
	t.Helper()
	for _, q := range stmts {
		if _, err := s.db.ExecContext(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func wantReason(t *testing.T, name string, err error, why string) {
	t.Helper()
	var ce *CorruptError
	if !errors.Is(err, ErrCorrupt) || !errors.As(err, &ce) {
		t.Fatalf("%s: %v, want a corrupt ledger", name, err)
	}
	if ce.Reason != why {
		t.Fatalf("%s:\n got %q\nwant %q", name, ce.Reason, why)
	}
	if err.Error() != "usagestore: usage store is corrupt: "+why {
		t.Fatalf("%s: error text %q", name, err.Error())
	}
	for _, raw := range []string{"sqlite:", "SQL logic", "(1)", "(11)", "(14)", "(26)", "malformed", "no such", "unable to open"} {
		if strings.Contains(ce.Reason, raw) {
			t.Fatalf("%s: reason carries driver text %q: %q", name, raw, ce.Reason)
		}
	}
}

// A ledger the snapshot cannot use says which check it failed, in words.
func TestSnapshotSaysWhyTheLedgerIsCorrupt(t *testing.T) {
	ctx := context.Background()
	newID := "b91a511c-0af5-48af-85cb-eb69c4a0070c"
	for _, tc := range []struct {
		name   string
		break_ func(*Store)
		why    string
	}{
		{"version 0", func(s *Store) { execAll(t, s, `PRAGMA user_version = 0`) },
			"it is a SQLite database that holds no usage ledger (its schema version is 0)"},
		{"version 3", func(s *Store) { execAll(t, s, `PRAGMA user_version = 3`) },
			"a newer fvpn-agent wrote it (schema version 3; this one reads versions 1 and 2), so read it with that release's fvpn-agent"},
		{"no meta row", func(s *Store) { execAll(t, s, `DELETE FROM meta`) },
			"it has no ledger record in its meta table"},
		{"no epochs table", func(s *Store) { execAll(t, s, `DROP TABLE epochs`) },
			"its tables are not the usage ledger's"},
		{"acked past next", func(s *Store) { execAll(t, s, `UPDATE meta SET acked_through = 5`) },
			"its sequence counters disagree (next sequence 2, acknowledged through 5)"},
		{"acked below zero", func(s *Store) { execAll(t, s, `UPDATE meta SET acked_through = -1`) },
			"its sequence counters disagree (next sequence 2, acknowledged through -1)"},
		{"next zero", func(s *Store) { execAll(t, s, `DELETE FROM events`, `UPDATE meta SET next_seq = 0`) },
			"its sequence counters disagree (next sequence 0, acknowledged through 0)"},
		{"node id", func(s *Store) { execAll(t, s, `UPDATE meta SET node_id = 'x'`) },
			"its node ID is not a UUID"},
		{"incarnation id", func(s *Store) { execAll(t, s, `UPDATE meta SET incarnation_id = 'x'`) },
			"its incarnation ID is not a UUID"},
		{"event past next", func(s *Store) { execAll(t, s, `UPDATE meta SET next_seq = 1`) },
			"it holds event 1, but it has assigned sequences only through 0"},
		{"ledger epoch", func(s *Store) { execAll(t, s, `UPDATE meta SET ledger_epoch = 'x'`) },
			"its ledger epoch is not a UUID"},
		{"meter epoch id", func(s *Store) { execAll(t, s, `UPDATE epochs SET epoch_id = 'x'`) },
			"a meter epoch ID is not a UUID"},
		{"open epoch unset", func(s *Store) { execAll(t, s, `UPDATE meta SET open_epoch = NULL`) },
			"its open meter epoch does not agree with its list of meter epochs"},
		{"open epoch elsewhere", func(s *Store) { execAll(t, s, `UPDATE meta SET open_epoch = '`+newID+`'`) },
			"its open meter epoch does not agree with its list of meter epochs"},
		{"open epoch closed", func(s *Store) { execAll(t, s, `UPDATE epochs SET closed_at = '2026-10-28T15:00:00Z'`) },
			"its open meter epoch does not agree with its list of meter epochs"},
		{"open epoch missing", func(s *Store) {
			execAll(t, s, `UPDATE epochs SET closed_at = '2026-10-28T15:00:00Z'`, `UPDATE meta SET open_epoch = '`+newID+`'`)
		}, "its open meter epoch does not agree with its list of meter epochs"},
		{"two open epochs", func(s *Store) {
			execAll(t, s, `INSERT INTO epochs (epoch_id, opened_at, open_reason, boot_id)
				VALUES ('`+newID+`', '2026-10-28T15:00:00Z', 'baseline', 'boot-1')`)
		}, "its open meter epoch does not agree with its list of meter epochs"},
		{"acknowledged outbox", func(s *Store) { execAll(t, s, `UPDATE meta SET acked_through = 1`) },
			"event 1 is waiting to be sent, but the ledger counts events through 1 as acknowledged"},
		{"length", func(s *Store) { execAll(t, s, `UPDATE events SET payload_len = payload_len + 1`) },
			"event 1 is not the length it records"},
		{"not json", func(s *Store) { execAll(t, s, `UPDATE events SET payload = 'not json', payload_len = 8`) },
			"event 1 is not a canonical JSON event"},
		{"node id not text", func(s *Store) {
			rewritePayload(t, s, true, func(b map[string]any) { b["node_id"] = 5 })
		}, "event 1 is not a canonical JSON event"},
		{"hash column", func(s *Store) { execAll(t, s, `UPDATE events SET payload_sha256 = '`+strings.Repeat("0", 64)+`'`) },
			"event 1 fails its hash check"},
		{"hash column case", func(s *Store) { execAll(t, s, `UPDATE events SET payload_sha256 = upper(payload_sha256)`) },
			"event 1 fails its hash check"},
		{"hash in payload", func(s *Store) {
			rewritePayload(t, s, false, func(b map[string]any) { b["payload_sha256"] = strings.Repeat("0", 64) })
		}, "event 1 fails its hash check"},
		{"other node", func(s *Store) {
			rewritePayload(t, s, true, func(b map[string]any) { b["node_id"] = newID })
		}, "event 1 names another node or incarnation"},
		{"other incarnation", func(s *Store) {
			rewritePayload(t, s, true, func(b map[string]any) { b["node_incarnation_id"] = newID })
		}, "event 1 names another node or incarnation"},
		{"other sequence", func(s *Store) {
			rewritePayload(t, s, true, func(b map[string]any) { b["event_seq"] = "2" })
		}, "event 1 records another sequence number"},
	} {
		s := outboxStore(t)
		tc.break_(s)
		_, err := ReadSnapshot(ctx, s.Path())
		wantReason(t, tc.name, err, tc.why)
	}
}

// Each value a record carries is checked; any bad one names the event.
func TestSnapshotSaysWhichEventHasABadRecord(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"member", func(r map[string]any) { r["member_id"] = "x" }},
		{"device", func(r map[string]any) { r["device_id"] = "x" }},
		{"binding revision", func(r map[string]any) { r["binding_revision"] = "07" }},
		{"zero binding revision", func(r map[string]any) { r["binding_revision"] = "0" }},
		{"upload", func(r map[string]any) { r["upload_bytes"] = "-5" }},
		{"download", func(r map[string]any) { r["download_bytes"] = "1e3" }},
		{"empty period", func(r map[string]any) { r["period_id"] = "" }},
		{"spaced period", func(r map[string]any) { r["period_id"] = "2026 10" }},
	} {
		s := outboxStore(t)
		rewritePayload(t, s, true, func(b map[string]any) {
			recs := b["records"].([]any)
			tc.edit(recs[0].(map[string]any))
		})
		_, err := ReadSnapshot(ctx, s.Path())
		wantReason(t, tc.name, err, "event 1 has a record with a value that is not valid")
	}
	s := outboxStore(t)
	rewritePayload(t, s, true, func(b map[string]any) {
		recs := b["records"].([]any)
		b["records"] = append(recs, recs[0])
	})
	_, err := ReadSnapshot(ctx, s.Path())
	wantReason(t, "same device twice", err, "event 1 has a record with a value that is not valid")
}

// What is at the path, or what SQLite makes of it, says why the file is not
// a ledger. A missing file stays absent and is not created.
func TestSnapshotSaysWhyTheFileIsNotALedger(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	missing := filepath.Join(dir, "gone", "usage.db")
	_, err := ReadSnapshot(ctx, missing)
	var ce *CorruptError
	if !errors.Is(err, ErrAbsent) || errors.As(err, &ce) {
		t.Fatalf("absent %v", err)
	}
	if _, err := os.Stat(filepath.Dir(missing)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("absent snapshot created a folder")
	}
	if _, err := ReadSnapshot(ctx, ""); !errors.Is(err, ErrAbsent) {
		t.Fatalf("empty path %v", err)
	}

	folder := filepath.Join(dir, "folder.db")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = ReadSnapshot(ctx, folder)
	wantReason(t, "directory", err, "it is a directory, not a file")

	fifo := filepath.Join(dir, "fifo.db")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = ReadSnapshot(ctx, fifo)
	wantReason(t, "fifo", err, "it is not a regular file")

	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = ReadSnapshot(ctx, filepath.Join(plain, "usage.db"))
	wantReason(t, "file in path", err, "part of its path is a file, not a directory")

	garbage := filepath.Join(dir, "garbage.db")
	if err := os.WriteFile(garbage, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = ReadSnapshot(ctx, garbage)
	wantReason(t, "garbage", err, "it is not a SQLite database")

	empty := filepath.Join(dir, "empty.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = ReadSnapshot(ctx, empty)
	wantReason(t, "empty", err, "it is a SQLite database that holds no usage ledger (its schema version is 0)")

	s := outboxStore(t)
	path := s.Path()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	damaged := filepath.Join(dir, "damaged.db")
	bad := append([]byte(nil), raw...)
	for i := 4096; i < 4096+200 && i < len(bad); i++ {
		bad[i] = 0xab
	}
	if err := os.WriteFile(damaged, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = ReadSnapshot(ctx, damaged)
	wantReason(t, "damaged", err, "SQLite found the database file damaged")

	// The -wal file beside it is a directory, so SQLite cannot open the
	// database read-only.
	walDir := filepath.Join(dir, "wal.db")
	if err := os.WriteFile(walDir, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(walDir+"-wal", 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = ReadSnapshot(ctx, walDir)
	wantReason(t, "wal directory", err, "SQLite could not open it; check that this user may read it and the -wal and -shm files beside it")

	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("a failed snapshot changed the ledger")
	}
}

// The word helpers cover the causes a root test run cannot produce.
func TestSnapshotWords(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&fs.PathError{Op: "stat", Path: "/x", Err: syscall.ENOTDIR}, "part of its path is a file, not a directory"},
		{&fs.PathError{Op: "stat", Path: "/x", Err: syscall.EACCES}, "this user may not look in the folder that holds it"},
		{&fs.PathError{Op: "stat", Path: "/x", Err: syscall.ELOOP}, "it cannot be looked at"},
	} {
		if got := statWords(tc.err); got != tc.want {
			t.Fatalf("statWords(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
	if got := typeWords(fs.ModeDir | 0o700); got != "it is a directory, not a file" {
		t.Fatal(got)
	}
	if got := typeWords(fs.ModeSocket); got != "it is not a regular file" {
		t.Fatal(got)
	}
	open := "SQLite could not open it; check that this user may read it and the -wal and -shm files beside it"
	for code, want := range map[int]string{
		1:  "its tables are not the usage ledger's",
		3:  open,
		8:  open,
		10: "the disk returned an error while SQLite read it",
		11: "SQLite found the database file damaged",
		13: "the disk is full",
		14: open,
		23: open,
		26: "it is not a SQLite database",
		7:  "SQLite could not read it",
	} {
		if got := sqliteWords(code); got != want {
			t.Fatalf("sqliteWords(%d) = %q, want %q", code, got, want)
		}
	}
	if got := readWords(fmt.Errorf("meta: %w", sql.ErrNoRows)); got != "it has no ledger record in its meta table" {
		t.Fatal(got)
	}
	if got := readWords(errors.New("driver: bad connection")); got != "SQLite could not read it" {
		t.Fatal(got)
	}
	for v, want := range map[int]string{
		0:  "it is a SQLite database that holds no usage ledger (its schema version is 0)",
		-1: "its schema version -1 is not one this agent reads (1 and 2)",
		3:  "a newer fvpn-agent wrote it (schema version 3; this one reads versions 1 and 2), so read it with that release's fvpn-agent",
	} {
		if got := versionWords(v); got != want {
			t.Fatalf("versionWords(%d) = %q, want %q", v, got, want)
		}
	}
	ce := &CorruptError{Reason: "why"}
	if !errors.Is(fmt.Errorf("wrapped: %w", ce), ErrCorrupt) || errors.Is(ce, ErrAbsent) || errors.Is(ce, ErrLocked) {
		t.Fatal("CorruptError must match ErrCorrupt and nothing else")
	}
}
