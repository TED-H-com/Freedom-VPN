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
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"modernc.org/sqlite"

	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

// SnapshotBusyTimeout is how long a snapshot waits when SQLite is busy.
// The wait is bounded. It is not the node update lock.
const SnapshotBusyTimeout = time.Second

// sqlite result codes. Extended codes keep the primary code in the low byte.
const (
	sqliteError    = 1  // SQLITE_ERROR
	sqlitePerm     = 3  // SQLITE_PERM
	sqliteBusy     = 5  // SQLITE_BUSY
	sqliteLocked   = 6  // SQLITE_LOCKED
	sqliteReadOnly = 8  // SQLITE_READONLY
	sqliteIOErr    = 10 // SQLITE_IOERR
	sqliteCorrupt  = 11 // SQLITE_CORRUPT
	sqliteFull     = 13 // SQLITE_FULL
	sqliteCantOpen = 14 // SQLITE_CANTOPEN
	sqliteAuth     = 23 // SQLITE_AUTH
	sqliteNotADB   = 26 // SQLITE_NOTADB
)

// CorruptError says why a snapshot could not use the file as a usage ledger.
// errors.Is(err, ErrCorrupt) holds for it. Reason is plain words: it never
// holds SQLite's own text, SQL or a payload.
type CorruptError struct {
	Reason string
}

func (e *CorruptError) Error() string {
	return "usagestore: usage store is corrupt: " + e.Reason
}

// Is makes a CorruptError match ErrCorrupt.
func (e *CorruptError) Is(target error) bool { return target == ErrCorrupt }

func corrupt(format string, args ...any) error {
	return &CorruptError{Reason: fmt.Sprintf(format, args...)}
}

// statWords says why the ledger's path could not be looked at.
func statWords(err error) string {
	switch {
	case errors.Is(err, syscall.ENOTDIR):
		return "part of its path is a file, not a directory"
	case errors.Is(err, fs.ErrPermission):
		return "this user may not look in the folder that holds it"
	}
	return "it cannot be looked at"
}

// typeWords says what is at the ledger's path instead of a file.
func typeWords(mode fs.FileMode) string {
	if mode.IsDir() {
		return "it is a directory, not a file"
	}
	return "it is not a regular file"
}

// sqliteWords says why SQLite could not read the file, from the primary
// result code alone.
func sqliteWords(code int) string {
	switch code {
	case sqliteNotADB:
		return "it is not a SQLite database"
	case sqliteCorrupt:
		return "SQLite found the database file damaged"
	case sqliteCantOpen, sqlitePerm, sqliteReadOnly, sqliteAuth:
		return "SQLite could not open it; check that this user may read it and the -wal and -shm files beside it"
	case sqliteIOErr:
		return "the disk returned an error while SQLite read it"
	case sqliteFull:
		return "the disk is full"
	case sqliteError:
		return "its tables are not the usage ledger's"
	}
	return "SQLite could not read it"
}

// readWords says why a read inside the snapshot failed.
func readWords(err error) string {
	var se *sqlite.Error
	if errors.As(err, &se) {
		return sqliteWords(se.Code() & 0xff)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "it has no ledger record in its meta table"
	}
	return "SQLite could not read it"
}

// versionWords says why the file's schema version is not one this reader
// takes.
func versionWords(v int) string {
	switch {
	case v == 0:
		return "it is a SQLite database that holds no usage ledger (its schema version is 0)"
	case v > schemaVersion:
		return fmt.Sprintf("a newer fvpn-agent wrote it (schema version %d; this one reads versions 1 and %d), so read it with that release's fvpn-agent", v, schemaVersion)
	}
	return fmt.Sprintf("its schema version %d is not one this agent reads (1 and %d)", v, schemaVersion)
}

// Snapshot is one consistent read of the local usage ledger (§10.5, §10.6).
// Decimal fields are canonical decimal strings (§10.4). Sequences and byte
// totals never pass through float64.
//
// JSON object order is the field order below. A nil LedgerEpoch is JSON null.
// Empty slices are empty arrays. The lab name UsageLedgerSnapshot is this
// object, plus one trailing newline, from `fvpn-agent usage snapshot -json`.
type Snapshot struct {
	SchemaVersion       int            `json:"schema_version"`
	NodeID              string         `json:"node_id"`
	NodeIncarnationID   string         `json:"node_incarnation_id"`
	LedgerEpoch         *string        `json:"ledger_epoch"`
	MeterEpochs         []MeterEpoch   `json:"meter_epochs"`
	LastEventSeq        string         `json:"last_event_seq"`
	AckedThrough        string         `json:"acked_through"`
	UnackedCount        int            `json:"unacked_count"`
	UnackedPayloadBytes string         `json:"unacked_payload_bytes"`
	UnackedEvents       []UnackedEvent `json:"unacked_events"`
}

// MeterEpoch is one counter generation (§10.7). State is current or closed.
type MeterEpoch struct {
	MeterEpochID string `json:"meter_epoch_id"`
	State        string `json:"state"`
}

// UnackedEvent is one outbox row. PayloadSHA256 is the immutable hash of
// the stored canonical payload, the bytes the uploader resends (§10.5).
type UnackedEvent struct {
	EventSeq      string          `json:"event_seq"`
	PeriodIDs     []string        `json:"period_ids"`
	Records       []UnackedRecord `json:"records"`
	PayloadSHA256 string          `json:"payload_sha256"`
}

// UnackedRecord is one device row inside an unacknowledged event, copied
// from the stored payload.
type UnackedRecord struct {
	MemberID        string `json:"member_id"`
	DeviceID        string `json:"device_id"`
	BindingRevision string `json:"binding_revision"`
	PeriodID        string `json:"period_id"`
	UploadBytes     string `json:"upload_bytes"`
	DownloadBytes   string `json:"download_bytes"`
}

type storedPayload struct {
	NodeID            string         `json:"node_id"`
	NodeIncarnationID string         `json:"node_incarnation_id"`
	EventSeq          string         `json:"event_seq"`
	PayloadSHA256     string         `json:"payload_sha256"`
	Records           []storedRecord `json:"records"`
}

type storedRecord struct {
	MemberID        string `json:"member_id"`
	DeviceID        string `json:"device_id"`
	BindingRevision string `json:"binding_revision"`
	PeriodID        string `json:"period_id"`
	UploadBytes     string `json:"upload_bytes"`
	DownloadBytes   string `json:"download_bytes"`
}

// JSON encodes the snapshot as one compact object and a trailing newline.
func (s Snapshot) JSON() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Text is the operator table. It contains the same facts as JSON.
func (s Snapshot) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "schema_version: %d\n", s.SchemaVersion)
	fmt.Fprintf(&b, "node_id: %s\n", s.NodeID)
	fmt.Fprintf(&b, "node_incarnation_id: %s\n", s.NodeIncarnationID)
	epoch := "none"
	if s.LedgerEpoch != nil {
		epoch = *s.LedgerEpoch
	}
	fmt.Fprintf(&b, "ledger_epoch: %s\n", epoch)
	b.WriteString("meter_epochs:\n")
	if len(s.MeterEpochs) == 0 {
		b.WriteString("none\n")
	} else {
		for _, ep := range s.MeterEpochs {
			fmt.Fprintf(&b, "%s %s\n", ep.State, ep.MeterEpochID)
		}
	}
	fmt.Fprintf(&b, "last_event_seq: %s\n", s.LastEventSeq)
	fmt.Fprintf(&b, "acked_through: %s\n", s.AckedThrough)
	fmt.Fprintf(&b, "unacked_count: %d\n", s.UnackedCount)
	fmt.Fprintf(&b, "unacked_payload_bytes: %s\n", s.UnackedPayloadBytes)
	b.WriteString("unacked_events:\n")
	b.WriteString("event_seq period_id member_id device_id binding_revision upload_bytes download_bytes payload_sha256\n")
	for _, ev := range s.UnackedEvents {
		if len(ev.Records) == 0 {
			fmt.Fprintf(&b, "%s - - - - - - %s\n", ev.EventSeq, ev.PayloadSHA256)
			continue
		}
		for _, r := range ev.Records {
			fmt.Fprintf(&b, "%s %s %s %s %s %s %s %s\n",
				ev.EventSeq, r.PeriodID, r.MemberID, r.DeviceID, r.BindingRevision,
				r.UploadBytes, r.DownloadBytes, ev.PayloadSHA256)
		}
	}
	return b.String()
}

// ReadSnapshot reads path without creating it and without writing the ledger.
// The connection is mode=ro and query_only. One deferred read transaction
// covers the schema version, the cursor, the meter epochs and every
// unacknowledged payload. A commit of ApplyACK is therefore either fully
// before this view or fully after it (§10.6).
func ReadSnapshot(ctx context.Context, path string) (Snapshot, error) {
	return readSnapshot(ctx, path, SnapshotBusyTimeout)
}

func readSnapshot(ctx context.Context, path string, busy time.Duration) (Snapshot, error) {
	if path == "" {
		return Snapshot{}, ErrAbsent
	}
	st, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Snapshot{}, ErrAbsent
		}
		return Snapshot{}, corrupt("%s", statWords(err))
	}
	if !st.Mode().IsRegular() {
		return Snapshot{}, corrupt("%s", typeWords(st.Mode()))
	}
	if busy <= 0 {
		busy = SnapshotBusyTimeout
	}
	ms := busy.Milliseconds()
	if ms < 1 {
		ms = 1
	}
	dsn := "file:" + path + "?mode=ro&_pragma=busy_timeout(" + strconv.FormatInt(ms, 10) + ")&_pragma=query_only(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return Snapshot{}, corrupt("SQLite could not open it")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	snap, err := readSnapshotDB(ctx, db)
	if err != nil {
		if errors.Is(err, ErrCorrupt) || errors.Is(err, ErrLocked) || errors.Is(err, ErrAbsent) {
			return Snapshot{}, err
		}
		if isSQLiteBusy(err) {
			return Snapshot{}, ErrLocked
		}
		return Snapshot{}, corrupt("%s", readWords(err))
	}
	return snap, nil
}

func isSQLiteBusy(err error) bool {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	code := se.Code() & 0xff
	return code == sqliteBusy || code == sqliteLocked
}

func readSnapshotDB(ctx context.Context, db *sql.DB) (Snapshot, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Snapshot{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var userVersion int
	if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&userVersion); err != nil {
		return Snapshot{}, err
	}
	if userVersion != 1 && userVersion != schemaVersion {
		return Snapshot{}, corrupt("%s", versionWords(userVersion))
	}

	var nodeID, incID string
	var openEpoch, ledger sql.NullString
	var nextSeq, acked int64
	err = tx.QueryRowContext(ctx, `SELECT node_id, incarnation_id, next_seq, acked_through, open_epoch, ledger_epoch
		FROM meta WHERE id = 1`).Scan(&nodeID, &incID, &nextSeq, &acked, &openEpoch, &ledger)
	if err != nil {
		return Snapshot{}, err
	}
	if nextSeq < 1 || acked < 0 || acked > nextSeq-1 {
		return Snapshot{}, corrupt("its sequence counters disagree (next sequence %d, acknowledged through %d)", nextSeq, acked)
	}
	if _, err := canonicalUUID(nodeID); err != nil {
		return Snapshot{}, corrupt("its node ID is not a UUID")
	}
	if _, err := canonicalUUID(incID); err != nil {
		return Snapshot{}, corrupt("its incarnation ID is not a UUID")
	}
	var maxSeq int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM events`).Scan(&maxSeq); err != nil {
		return Snapshot{}, err
	}
	if maxSeq < 0 || maxSeq >= nextSeq {
		return Snapshot{}, corrupt("it holds event %d, but it has assigned sequences only through %d", maxSeq, nextSeq-1)
	}

	epochs, err := readMeterEpochs(ctx, tx, openEpoch)
	if err != nil {
		return Snapshot{}, err
	}
	events, nbytes, err := readUnacked(ctx, tx, nodeID, incID, acked, nextSeq-1)
	if err != nil {
		return Snapshot{}, err
	}

	snap := Snapshot{
		SchemaVersion:       1, // Snapshot format is independent of SQLite migrations.
		NodeID:              nodeID,
		NodeIncarnationID:   incID,
		MeterEpochs:         epochs,
		LastEventSeq:        decstr.U64(uint64(nextSeq - 1)).String(),
		AckedThrough:        decstr.U64(uint64(acked)).String(),
		UnackedCount:        len(events),
		UnackedPayloadBytes: decstr.U64(nbytes).String(),
		UnackedEvents:       events,
	}
	if ledger.Valid && ledger.String != "" {
		if _, err := canonicalUUID(ledger.String); err != nil {
			return Snapshot{}, corrupt("its ledger epoch is not a UUID")
		}
		v := ledger.String
		snap.LedgerEpoch = &v
	}
	if err := tx.Commit(); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

// errEpochs is a meter epoch list that does not agree with the open epoch
// meta records.
var errEpochs = &CorruptError{Reason: "its open meter epoch does not agree with its list of meter epochs"}

func readMeterEpochs(ctx context.Context, tx *sql.Tx, open sql.NullString) ([]MeterEpoch, error) {
	rows, err := tx.QueryContext(ctx, `SELECT epoch_id, closed_at FROM epochs ORDER BY opened_at, epoch_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var openID string
	if open.Valid {
		openID = open.String
	}
	var out []MeterEpoch
	var sawCurrent bool
	for rows.Next() {
		var id string
		var closed sql.NullString
		if err := rows.Scan(&id, &closed); err != nil {
			return nil, err
		}
		if _, err := canonicalUUID(id); err != nil {
			return nil, corrupt("a meter epoch ID is not a UUID")
		}
		state := "closed"
		if !closed.Valid || closed.String == "" {
			if openID == "" || id != openID || sawCurrent {
				return nil, errEpochs
			}
			state = "current"
			sawCurrent = true
		} else if id == openID {
			return nil, errEpochs
		}
		out = append(out, MeterEpoch{MeterEpochID: id, State: state})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if openID != "" && !sawCurrent {
		return nil, errEpochs
	}
	if out == nil {
		out = []MeterEpoch{}
	}
	return out, nil
}

func readUnacked(ctx context.Context, tx *sql.Tx, nodeID, incID string, acked, last int64) ([]UnackedEvent, uint64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT seq, payload, payload_sha256, payload_len
		FROM events WHERE state = 'outbox' ORDER BY seq`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []UnackedEvent{}
	var total uint64
	for rows.Next() {
		var seq int64
		var payload []byte
		var columnHash string
		var payloadLen int64
		if err := rows.Scan(&seq, &payload, &columnHash, &payloadLen); err != nil {
			return nil, 0, err
		}
		if seq <= acked {
			return nil, 0, corrupt("event %d is waiting to be sent, but the ledger counts events through %d as acknowledged", seq, acked)
		}
		if seq > last {
			return nil, 0, corrupt("event %d is waiting to be sent, but the ledger has assigned sequences only through %d", seq, last)
		}
		if payloadLen != int64(len(payload)) || payloadLen < 0 {
			return nil, 0, corrupt("event %d is not the length it records", seq)
		}
		ev, err := unackedFromPayload(uint64(seq), payload, columnHash, nodeID, incID)
		if err != nil {
			return nil, 0, err
		}
		n := uint64(len(payload))
		if total > ^uint64(0)-n {
			return nil, 0, corrupt("its unacknowledged payload byte total overflows")
		}
		total += n
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func badRecord(seq uint64) error {
	return corrupt("event %d has a record with a value that is not valid", seq)
}

func unackedFromPayload(seq uint64, payload []byte, columnHash, nodeID, incID string) (UnackedEvent, error) {
	sum, err := canonjson.HashHex(payload, "payload_sha256")
	if err != nil {
		return UnackedEvent{}, corrupt("event %d is not a canonical JSON event", seq)
	}
	if sum != columnHash || !hex64(sum) {
		return UnackedEvent{}, corrupt("event %d fails its hash check", seq)
	}
	var body storedPayload
	if err := json.Unmarshal(payload, &body); err != nil {
		return UnackedEvent{}, corrupt("event %d is not a canonical JSON event", seq)
	}
	if body.PayloadSHA256 != sum {
		return UnackedEvent{}, corrupt("event %d fails its hash check", seq)
	}
	if body.NodeID != nodeID || body.NodeIncarnationID != incID {
		return UnackedEvent{}, corrupt("event %d names another node or incarnation", seq)
	}
	if body.EventSeq != decstr.U64(seq).String() {
		return UnackedEvent{}, corrupt("event %d records another sequence number", seq)
	}
	recs := make([]UnackedRecord, 0, len(body.Records))
	periods := []string{}
	seenPeriod := map[string]bool{}
	seenDevice := map[string]bool{}
	for _, r := range body.Records {
		if _, err := canonicalUUID(r.MemberID); err != nil {
			return UnackedEvent{}, badRecord(seq)
		}
		if _, err := canonicalUUID(r.DeviceID); err != nil {
			return UnackedEvent{}, badRecord(seq)
		}
		if seenDevice[r.DeviceID] {
			return UnackedEvent{}, badRecord(seq)
		}
		seenDevice[r.DeviceID] = true
		if err := canonicalDecimal(r.BindingRevision); err != nil || r.BindingRevision == "0" {
			return UnackedEvent{}, badRecord(seq)
		}
		if err := canonicalDecimal(r.UploadBytes); err != nil {
			return UnackedEvent{}, badRecord(seq)
		}
		if err := canonicalDecimal(r.DownloadBytes); err != nil {
			return UnackedEvent{}, badRecord(seq)
		}
		if r.PeriodID == "" || strings.ContainsAny(r.PeriodID, " \t\r\n") {
			return UnackedEvent{}, badRecord(seq)
		}
		recs = append(recs, UnackedRecord(r))
		if !seenPeriod[r.PeriodID] {
			seenPeriod[r.PeriodID] = true
			periods = append(periods, r.PeriodID)
		}
	}
	if periods == nil {
		periods = []string{}
	}
	return UnackedEvent{
		EventSeq: decstr.U64(seq).String(), PeriodIDs: periods, Records: recs, PayloadSHA256: sum,
	}, nil
}

func canonicalUUID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil || id.String() != s {
		return uuid.Nil, fmt.Errorf("usagestore: uuid")
	}
	return id, nil
}

func canonicalDecimal(s string) error {
	n, err := decstr.Parse(s)
	if err != nil || n.String() != s {
		return ErrCorrupt
	}
	return nil
}

func hex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
