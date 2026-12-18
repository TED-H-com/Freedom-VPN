package main

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
)

// The limits run gives each command, its statements and the locks they wait
// for. reason names them when one of them stopped a command.
const (
	runLimit       = 10 * time.Minute
	statementLimit = 5 * time.Minute
	lockLimit      = time.Minute
)

// reason says in words why a step stopped. A refusal from the database server
// keeps its message and SQLSTATE, as the runtime grants already report them,
// and never its detail, which can quote row values. A lost connection is named
// without the driver's text, which can carry the DSN's user and host. Any
// other error, such as one from the migration library, is passed on as it is.
func reason(ctx context.Context, err error) string {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Sprintf("it did not finish within %s", words(runLimit))
	case errors.Is(ctx.Err(), context.Canceled):
		return "it was interrupted before it finished"
	}
	var server *pgconn.PgError
	if errors.As(err, &server) {
		s := fmt.Sprintf("the database refused it: %s (SQLSTATE %s)", server.Message, server.Code)
		switch server.Code {
		case "42501": // insufficient_privilege
			s += "; the role in FVPN_DATABASE_URL lacks that privilege, and fvpn-migrate runs as the role that owns the schema"
		case "57014": // query_canceled, here by statement_timeout
			s += fmt.Sprintf("; fvpn-migrate stops a statement that runs longer than %s", words(statementLimit))
		case "55P03": // lock_not_available, here by lock_timeout
			s += fmt.Sprintf("; fvpn-migrate waits %s for a lock that another session holds", words(lockLimit))
		}
		return s
	}
	if strings.Contains(err.Error(), "failed to acquire lock") {
		return "another session held the migration lock for 5 minutes, so it gave up; another fvpn-migrate may still be running"
	}
	var connect *pgconn.ConnectError
	var network net.Error
	if errors.As(err, &connect) || errors.As(err, &network) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) || errors.Is(err, pgconn.ErrConnClosed) {
		return "the connection to the database was lost before it finished"
	}
	return err.Error()
}

// words writes a whole number of minutes the way the messages read.
func words(d time.Duration) string {
	if m := int(d / time.Minute); m != 1 {
		return fmt.Sprintf("%d minutes", m)
	}
	return "a minute"
}

// version writes a migration version as fvpn-migrate status lists it.
func version(v int64) string { return fmt.Sprintf("%05d", v) }

// list joins versions in words: "00150", "00150 and 00151", "00150, 00151 and 00152".
func list(vs []int64) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = version(v)
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// newestEmbedded is the newest migration this build carries, 0 when none.
func newestEmbedded(state db.MigrationState) int64 {
	if len(state.Status) == 0 {
		return 0
	}
	return state.Status[len(state.Status)-1].Source.Version
}

// outOfOrder lists the migrations this build carries that the database has not
// applied although it records a later one. fvpn-migrate applies migrations only
// in order, so up refuses while any is left.
func outOfOrder(state db.MigrationState) []int64 {
	var out []int64
	for _, s := range state.Status {
		if s.State == goose.StatePending && s.Source.Version < state.Newest {
			out = append(out, s.Source.Version)
		}
	}
	return out
}

// outOfOrderFailure says why up applied nothing when outOfOrder lists any.
func outOfOrderFailure(state db.MigrationState, missing []int64) string {
	noun, verb := "migration", "is"
	if len(missing) > 1 {
		noun, verb = "migrations", "are"
	}
	return fmt.Sprintf("migration failed: this release's %s %s %s not applied, but the database records the later migration %s; fvpn-migrate applies migrations only in order, so it applied nothing",
		noun, list(missing), verb, version(state.Newest))
}

// aheadNote names a database migrated past this build, or is empty. status and
// up print it on stderr and still exit 0: what this build carries is applied.
func aheadNote(state db.MigrationState) string {
	last := newestEmbedded(state)
	if state.Newest <= last {
		return ""
	}
	return fmt.Sprintf("note: the database records migration %s, newer than this release's newest, %s: it was migrated past this release, which was not built for its schema",
		version(state.Newest), version(last))
}

// upFailure says why up stopped. When a migration failed, it names the file,
// the reason, whether its changes were rolled back and which migrations this
// run applied before it; those stay applied. sources reads the migration file
// to learn whether it ran in a transaction.
func upFailure(ctx context.Context, err error, sources fs.FS) string {
	var partial *goose.PartialError
	if !errors.As(err, &partial) || partial.Failed == nil || partial.Failed.Source == nil {
		return "migration failed: " + reason(ctx, err) + "; run fvpn-migrate status to see which migrations are applied"
	}
	file := partial.Failed.Source.Path
	cause := partial.Err
	if cause == nil {
		cause = err
	}
	undone := "that migration ran in its own transaction, which was rolled back, so it changed nothing"
	if !inTransaction(sources, partial.Failed.Source.Path) {
		undone = "that migration runs outside a transaction, so the statements before the one that failed stay done"
	}
	var applied []int64
	for _, r := range partial.Applied {
		if r != nil && r.Source != nil {
			applied = append(applied, r.Source.Version)
		}
	}
	var before string
	switch len(applied) {
	case 0:
		before = "no migration was applied before it in this run"
	case 1:
		before = fmt.Sprintf("the migration before it in this run, %s, was applied and stays applied", version(applied[0]))
	default:
		before = fmt.Sprintf("the %d migrations before it in this run, %s to %s, were applied and stay applied", len(applied), version(applied[0]), version(applied[len(applied)-1]))
	}
	return fmt.Sprintf("migration failed: %s stopped: %s\n%s; %s", file, reason(ctx, cause), undone, before)
}

// inTransaction reports whether goose runs the migration file in a
// transaction, which it does unless the file says "-- +goose NO TRANSACTION".
// A file it cannot read counts as outside one, the claim that promises less.
func inTransaction(sources fs.FS, name string) bool {
	f, err := sources.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	lines.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for lines.Scan() {
		if strings.TrimSpace(lines.Text()) == "-- +goose NO TRANSACTION" {
			return false
		}
	}
	return lines.Err() == nil
}
