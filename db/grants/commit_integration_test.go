//go:build integration

package grants

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5/pgconn"
)

// TestGrants_ARefusedCommitIsACommitErrorAndAppliesNothing proves ApplySQL
// reports a commit the server refuses as a *CommitError, that the server's
// refusal is still found through it, and that nothing the script did stays. A
// deferred constraint trigger raises at commit, after every statement ran.
func TestGrants_ARefusedCommitIsACommitErrorAndAppliesNothing(t *testing.T) {
	pool := dbtest.NewUnmigrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	script := `
CREATE TABLE commit_probe (id int);
CREATE FUNCTION commit_probe_refuse() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'refused at commit';
END $$;
CREATE CONSTRAINT TRIGGER commit_probe_refuse AFTER INSERT ON commit_probe
	DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION commit_probe_refuse();
INSERT INTO commit_probe VALUES (1);
`
	err := ApplySQL(ctx, pool, script)
	var commit *CommitError
	if !errors.As(err, &commit) {
		t.Fatalf("ApplySQL = %v, want a *CommitError", err)
	}
	var server *pgconn.PgError
	if !errors.As(err, &server) || server.Code != "P0001" || server.Message != "refused at commit" {
		t.Fatalf("the server's refusal is not found through %v", err)
	}
	var table *string
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.commit_probe')::text`).Scan(&table); err != nil || table != nil {
		t.Fatalf("the script's table stayed after the refused commit: %v %v", table, err)
	}
	if err := ApplySQL(ctx, pool, `CREATE TABLE commit_probe (id int);`); err != nil {
		t.Fatalf("a script that commits: %v", err)
	}
}
