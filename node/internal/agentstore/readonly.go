package agentstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// ErrNoDatabase means the agent database does not exist yet, or exists but
// holds no agent schema. A node that has never enrolled or started is in this
// state.
var ErrNoDatabase = errors.New("agentstore: no agent database")

// OpenReadOnly opens an existing agent database for reading only. It never
// creates the database, migrates the schema or writes to it, so a status read
// cannot change what the running agent sees (§17.1). A schema newer than this
// binary is refused, as Open refuses it.
//
// While the agent has the database open, its -wal and -shm files exist and
// the reader shares them, so it sees what the agent last committed. When
// there is no -wal file, the agent closed the database cleanly and every
// change is already in the main file; the reader then opens it immutable, so
// it creates no side files and needs no free space. The agent only appends to
// the -wal file until a checkpoint, so an agent that starts during the read
// does not change the main file under it.
func OpenReadOnly(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("agentstore: empty path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoDatabase
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("agentstore: %s is not a regular file", path)
	}
	q := url.Values{"mode": {"ro"}, "_pragma": {"query_only(1)", "busy_timeout(2000)"}}
	if _, err := os.Lstat(abs + "-wal"); errors.Is(err, os.ErrNotExist) {
		q.Set("immutable", "1")
	} else if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: abs, RawQuery: q.Encode()}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	var v int
	if err := db.QueryRowContext(context.Background(), `PRAGMA user_version`).Scan(&v); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("agentstore: schema version: %w", err)
	}
	if v == 0 {
		_ = db.Close()
		return nil, ErrNoDatabase
	}
	if v > schemaVersion {
		_ = db.Close()
		return nil, fmt.Errorf("agentstore: schema %d is newer than supported %d", v, schemaVersion)
	}
	return &Store{db: db, path: path}, nil
}

// View runs fn against one consistent snapshot of the database, so values
// read in fn all come from the same committed state. fn may only call read
// methods on the Store it is given.
func (s *Store) View(ctx context.Context, fn func(*Store) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	return fn(&Store{db: s.db, path: s.path, rd: tx})
}

// OutboxStatus counts the observation outbox for a status read.
type OutboxStatus struct {
	Pending  int
	Accepted int
	Conflict int
	// OldestPendingAt is when the first report still waiting for a 202, the
	// one the agent sends next, was queued. Attempts are not counted here:
	// the attempts column is an uncertainty marker, not a count of sends.
	OldestPendingAt time.Time
	// NewestAcceptedAt is when control accepted the last report it accepted.
	// Reports are sent oldest first, so that is the newest accepted row.
	NewestAcceptedAt time.Time
}

// OutboxStatus reads the outbox counts. Rows keep insertion order in rowid,
// which does not depend on how a time string sorts.
func (s *Store) OutboxStatus(ctx context.Context) (OutboxStatus, error) {
	var out OutboxStatus
	rows, err := s.q().QueryContext(ctx, `SELECT status, COUNT(*) FROM outbox GROUP BY status`)
	if err != nil {
		return OutboxStatus{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return OutboxStatus{}, err
		}
		switch status {
		case OutboxPending:
			out.Pending = n
		case OutboxAccepted:
			out.Accepted = n
		case OutboxConflict:
			out.Conflict = n
		}
	}
	if err := rows.Err(); err != nil {
		return OutboxStatus{}, err
	}
	if out.Pending > 0 {
		var at string
		if err := s.q().QueryRowContext(ctx, `SELECT created_at FROM outbox WHERE status = ? ORDER BY rowid LIMIT 1`, OutboxPending).
			Scan(&at); err != nil {
			return OutboxStatus{}, err
		}
		if out.OldestPendingAt, err = parseTime(at); err != nil {
			return OutboxStatus{}, err
		}
	}
	if out.Accepted > 0 {
		var at string
		if err := s.q().QueryRowContext(ctx, `SELECT accepted_at FROM outbox WHERE status = ? ORDER BY rowid DESC LIMIT 1`, OutboxAccepted).
			Scan(&at); err != nil {
			return OutboxStatus{}, err
		}
		if out.NewestAcceptedAt, err = parseTime(at); err != nil {
			return OutboxStatus{}, err
		}
	}
	return out, nil
}

// NewestObservation returns the body of the observation queued last, whatever
// its status. ok is false when the outbox is empty.
func (s *Store) NewestObservation(ctx context.Context) (payload []byte, ok bool, err error) {
	err = s.q().QueryRowContext(ctx, `SELECT payload FROM outbox ORDER BY rowid DESC LIMIT 1`).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return payload, true, nil
}
