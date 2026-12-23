// Package grants carries the least-privilege runtime grants for the database roles
// (Project Spec §15.3, §17.3) and the statements they were derived from. README.md
// in this directory explains both files.
package grants

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RuntimeSQL revokes the runtime roles' privileges in the public schema and grants
// each one only what its service needs. It names the roles fvpn_control,
// fvpn_worker, fvpn_recovery, fvpn_retention and fvpn_backup.
//
//go:embed runtime.sql
var RuntimeSQL string

//go:embed statements.json
var statementsJSON []byte

// Roles are the runtime roles RuntimeSQL grants table or function privileges to.
// RuntimeSQL gives fvpn_backup only USAGE on the schema; its pg_read_all_data
// membership is cluster role DDL that BackupReadsAllData reports.
var Roles = []string{"fvpn_control", "fvpn_worker", "fvpn_recovery", "fvpn_retention"}

// Statement is one SQL statement a service can issue and the roles it runs under.
type Statement struct {
	SQL string `json:"sql"`
	// Roles is empty when no service binary reaches the code that holds the statement.
	Roles []string `json:"roles"`
	// Source is "literal" (a string literal in service code), "folded" (literals the
	// compiler joins into one statement), "versioned" (db.UpdateWithVersion's statement
	// for one table) or "observed" (assembled at run time and seen in the integration
	// suites).
	Source string `json:"source"`
	// Plan is false for a fragment that is not a whole statement.
	Plan bool `json:"plan"`
}

type statementsFile struct {
	Roles      []string    `json:"roles"`
	Statements []Statement `json:"statements"`
}

// Statements returns the statement inventory in statements.json.
func Statements() ([]Statement, error) {
	var f statementsFile
	if err := json.Unmarshal(statementsJSON, &f); err != nil {
		return nil, fmt.Errorf("parse statements.json: %w", err)
	}
	return f.Statements, nil
}

// Apply runs RuntimeSQL in one transaction. The caller must own the schema and the
// tables (fvpn_migrator) and the roles must exist; any error before the commit rolls
// everything back, and a failed commit is a *CommitError.
func Apply(ctx context.Context, pool *pgxpool.Pool) error {
	return ApplySQL(ctx, pool, RuntimeSQL)
}

// BackupReadsAllData reports whether fvpn_backup can use pg_read_all_data's
// privileges. The cluster administrator grants that membership with the roles
// (docs/handover/deploy.md §3.2); RuntimeSQL does not, because the schema owner
// cannot grant a predefined role. It checks USAGE, not MEMBER: a membership
// granted WITH INHERIT FALSE, or held by a NOINHERIT role, is a member that
// pg_dump still cannot read through.
func BackupReadsAllData(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	return roleReadsAllData(ctx, pool, "fvpn_backup")
}

func roleReadsAllData(ctx context.Context, pool *pgxpool.Pool, role string) (bool, error) {
	var ok bool
	err := pool.QueryRow(ctx, `SELECT pg_has_role($1, 'pg_read_all_data', 'USAGE')`, role).Scan(&ok)
	return ok, err
}

// ApplySQL runs a grant script, such as RuntimeSQL with substituted role names, in
// one transaction. An error before the commit leaves nothing applied; a failed
// commit comes back as a *CommitError.
func ApplySQL(ctx context.Context, pool *pgxpool.Pool, script string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return ApplyAndCommit(ctx, tx, script)
}

// ApplyAndCommit runs the grant script in the caller's transaction so the
// migration lock covers the grant check through commit. The caller defers rollback.
func ApplyAndCommit(ctx context.Context, tx pgx.Tx, script string) error {
	if _, err := tx.Exec(ctx, script, pgx.QueryExecModeSimpleProtocol); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return &CommitError{Err: err}
	}
	return nil
}

// CommitError is what ApplySQL returns when the database did not confirm the
// commit. When the server refused the commit, errors.As finds its
// *pgconn.PgError and nothing was applied. Otherwise, such as when the
// connection was lost while committing, the script may or may not be in place;
// it is one transaction, so it is all of it or none.
type CommitError struct{ Err error }

func (e *CommitError) Error() string { return "commit: " + e.Err.Error() }

func (e *CommitError) Unwrap() error { return e.Err }
