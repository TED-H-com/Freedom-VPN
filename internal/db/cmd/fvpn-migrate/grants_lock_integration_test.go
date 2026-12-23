//go:build integration

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/db/grants"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type grantsTrace func(string)

func (f grantsTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	f(data.SQL)
	return ctx
}
func (grantsTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Stop the old command at the transaction boundary and again at the first
// revoke. The second deployment uses the same advisory key as Goose.
func Test15_5_GrantsSerializeWithMigration(t *testing.T) {
	ctx := t.Context()
	all := versions(t)
	for _, when := range []string{"before transaction", "before revoke"} {
		t.Run(when, func(t *testing.T) {
			pool, _ := migrated(t)
			cfg := pool.Config()
			triggered, advanced := false, false
			cfg.ConnConfig.Tracer = grantsTrace(func(sql string) {
				if triggered || (when == "before transaction" && !strings.HasPrefix(strings.ToLower(sql), "begin")) || (when == "before revoke" && sql != grants.RuntimeSQL) {
					return
				}
				triggered = true
				tx, err := pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, int64(0x4656504e4d4947)).Scan(&advanced); err != nil {
					t.Fatal(err)
				}
				if !advanced {
					return
				}
				if _, err = tx.Exec(ctx, `INSERT INTO goose_db_version(version_id,is_applied) VALUES($1,true)`, all[len(all)-1]+1); err != nil {
					t.Fatal(err)
				}
				if _, err = tx.Exec(ctx, `CREATE TABLE newer(id int); GRANT SELECT ON newer TO PUBLIC`); err != nil {
					t.Fatal(err)
				}
				if err = tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}
			})
			older, err := pgxpool.NewWithConfig(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer older.Close()
			var out, diag bytes.Buffer
			code := applyGrants(ctx, older, &out, &diag)
			if !triggered {
				t.Fatal("grant transaction not reached")
			}
			if when == "before revoke" && advanced {
				t.Error("a newer migration committed between the state check and the grant script")
			}
			if when == "before transaction" && (!advanced || code != 1 || !strings.Contains(diag.String(), "newer than this release")) {
				t.Errorf("old grants did not refuse the newly advanced database: %s", diag.String())
			}
		})
	}
}
