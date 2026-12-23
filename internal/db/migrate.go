package db

import (
	"context"
	"slices"

	"github.com/TED-H-com/Freedom-VPN/db/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

const migrationLockID int64 = 0x4656504e4d4947

// withMigrations avoids goose global configuration. Its session advisory lock
// serializes both migration initialization and execution across processes.
func withMigrations(pool *pgxpool.Pool, fn func(*goose.Provider) error) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockID(migrationLockID))
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS, goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}
	return fn(provider)
}

// Migrate applies forward migrations only (§15.5). Use a DDL-capable identity;
// normal control/worker identities should not own tables or execute DDL.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	return withMigrations(pool, func(p *goose.Provider) error { _, err := p.Up(ctx); return err })
}

// MigrationStatus reports the embedded migrations against the database.
func MigrationStatus(ctx context.Context, pool *pgxpool.Pool) (status []*goose.MigrationStatus, err error) {
	err = withMigrations(pool, func(p *goose.Provider) error { var e error; status, e = p.Status(ctx); return e })
	return
}

// MigrationState is what the database records against the migrations this
// build embeds: the status of each embedded migration, oldest first, and the
// newest version the database records. Newest is higher than every embedded
// version when the database was migrated past this build.
type MigrationState struct {
	Status []*goose.MigrationStatus
	Newest int64
}

// ReadMigrationState reads MigrationStatus and the newest version the database
// records, each under the migration lock.
func ReadMigrationState(ctx context.Context, pool *pgxpool.Pool) (state MigrationState, err error) {
	err = withMigrations(pool, func(p *goose.Provider) error {
		var e error
		if state.Status, e = p.Status(ctx); e != nil {
			return e
		}
		state.Newest, e = p.GetDBVersion(ctx)
		return e
	})
	return
}

// BeginMigrationCheck returns the migration state under Goose's advisory lock.
// The caller must commit or roll back the returned transaction to release it.
func BeginMigrationCheck(ctx context.Context, pool *pgxpool.Pool) (pgx.Tx, MigrationState, error) {
	// Let Goose initialize its version table and enumerate the embedded sources.
	// None of the database state read here is authoritative for the grant check.
	status, err := MigrationStatus(ctx, pool)
	if err != nil {
		return nil, MigrationState{}, err
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return nil, MigrationState{}, err
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::bigint)`, migrationLockID); err != nil {
		_ = tx.Rollback(ctx)
		return nil, MigrationState{}, err
	}
	// A separate statement takes a fresh snapshot after any wait for a migrator.
	var newest int64
	var applied []int64
	err = tx.QueryRow(ctx, `SELECT coalesce(max(version_id),0), array_agg(version_id) FILTER (WHERE is_applied)
		FROM goose_db_version`).Scan(&newest, &applied)
	if err != nil {
		_ = tx.Rollback(ctx)
		return nil, MigrationState{}, err
	}
	for i, s := range status {
		status[i] = &goose.MigrationStatus{Source: s.Source, State: goose.StatePending}
		if slices.Contains(applied, s.Source.Version) {
			status[i].State = goose.StateApplied
		}
	}
	return tx, MigrationState{Status: status, Newest: newest}, nil
}
