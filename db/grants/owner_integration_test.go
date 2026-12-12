//go:build integration

package grants

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ownerDB is an isolated, unmigrated database set up the way deploy.md §3.2 sets up
// production. As the cluster administrator, newOwnerDB creates NOLOGIN stand-ins
// for fvpn_migrator, the runtime roles and fvpn_backup, gives the migrator every
// database privilege and the public schema, and grants the backup stand-in
// pg_read_all_data. owner connects as the test user but starts every session as
// the migrator stand-in, which is not a superuser, so whatever runs through it has
// only the privileges fvpn-migrate has in production.
type ownerDB struct {
	grantDB // pool is the test superuser on this database
	dsn     string
	owner   *pgxpool.Pool
}

func (o ownerDB) migrator() string { return o.role("fvpn_migrator") }

func newOwnerDB(t *testing.T) ownerDB {
	t.Helper()
	pool, dsn := dbtest.NewUnmigratedWithDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var canCreate bool
	if err := pool.QueryRow(ctx, `SELECT rolsuper OR rolcreaterole FROM pg_roles WHERE rolname = current_user`).Scan(&canCreate); err != nil {
		t.Fatal(err)
	}
	if !canCreate {
		t.Skip("the test database user cannot create roles")
	}
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	o := ownerDB{grantDB: grantDB{pool: pool, suffix: hex.EncodeToString(b)}, dsn: dsn}
	names := []string{}
	for _, r := range append([]string{"fvpn_migrator", "fvpn_backup"}, Roles...) {
		names = append(names, pgx.Identifier{o.role(r)}.Sanitize())
	}
	// Registered after dbtest's cleanup, so it runs first: DROP OWNED removes the
	// migrator's objects here and every stand-in's privileges, including those on
	// the database itself, before the roles go. A database created later in the
	// test is dropped before this runs.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		list := strings.Join(names, ", ")
		if _, err := pool.Exec(ctx, "DROP OWNED BY "+list); err != nil {
			t.Errorf("drop owned by test roles: %v", err)
		}
		if _, err := pool.Exec(ctx, "DROP ROLE IF EXISTS "+list); err != nil {
			t.Errorf("drop test roles: %v", err)
		}
	})
	for _, n := range names {
		if _, err := pool.Exec(ctx, "CREATE ROLE "+n+" NOLOGIN"); err != nil {
			t.Fatalf("create role: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, "GRANT pg_read_all_data TO "+pgx.Identifier{o.role("fvpn_backup")}.Sanitize()); err != nil {
		t.Fatalf("grant pg_read_all_data: %v", err)
	}
	o.prepare(t, pool)
	o.owner = o.ownerPool(t, dsn)
	return o
}

// prepare runs deploy.md §3.2's database statements on the database admin is
// connected to: the migrator gets every database privilege and owns schema public.
func (o ownerDB) prepare(t *testing.T, admin *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var name string
	if err := admin.QueryRow(ctx, "SELECT current_database()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	mig := pgx.Identifier{o.migrator()}.Sanitize()
	for _, stmt := range []string{
		"GRANT ALL PRIVILEGES ON DATABASE " + pgx.Identifier{name}.Sanitize() + " TO " + mig,
		"ALTER SCHEMA public OWNER TO " + mig,
	} {
		if _, err := admin.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

// ownerPool opens dsn with every session started as the migrator stand-in.
func (o ownerDB) ownerPool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	return rolePool(t, dsn, o.migrator())
}

// rolePool opens dsn with every session started as role, which must not be a
// superuser. The role is a startup parameter, so it survives RESET ALL.
func rolePool(t *testing.T, dsn, role string) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test database config")
	}
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	cfg.ConnConfig.RuntimeParams["role"] = role
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "60000"
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "10000"
	cfg.MaxConns = 4
	db.ConfigureUTC(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("open pool as %s failed", role)
	}
	t.Cleanup(pool.Close)
	var who string
	var super bool
	if err := pool.QueryRow(ctx, `SELECT current_user, rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&who, &super); err != nil {
		t.Fatal(err)
	}
	if who != role || super {
		t.Fatalf("sessions run as %s (superuser %v), want the non-superuser %s", who, super, role)
	}
	return pool
}

// runtimePrivileges lists the stand-ins' privileges with the suffix removed and
// the schema owner's own entries left out, so two databases compare.
func (g grantDB) runtimePrivileges(t *testing.T, owner string) []string {
	t.Helper()
	var out []string
	for _, p := range g.privileges(t) {
		if owner != "" && strings.HasPrefix(p, owner+" ") {
			continue
		}
		out = append(out, strings.ReplaceAll(p, "_"+g.suffix, ""))
	}
	slices.Sort(out)
	return out
}

// TestGrants_SchemaOwnerAppliesRuntimeSQL runs what fvpn-migrate up and
// fvpn-migrate grants run (db.Migrate, then runtime.sql twice), as the migrator,
// which is not a superuser and holds only what deploy.md §3.2 gives it. Each step must
// succeed, and the migrator must own every object and extension; the members of
// the trusted btree_gist extension belong to the bootstrap superuser, as
// PostgreSQL arranges for trusted extensions. The resulting privileges must
// equal the set the other tests check, which they apply as the test superuser.
func TestGrants_SchemaOwnerAppliesRuntimeSQL(t *testing.T) {
	o := newOwnerDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := db.Migrate(ctx, o.owner); err != nil {
		t.Fatalf("migrate as the schema owner: %v", err)
	}
	for _, q := range []string{
		`SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public' AND c.relowner <> $1::regrole`,
		`SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'public' AND p.proowner <> $1::regrole
			AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e')`,
		`SELECT count(*) FROM pg_type ty JOIN pg_namespace n ON n.oid = ty.typnamespace WHERE n.nspname = 'public' AND ty.typowner <> $1::regrole
			AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_type'::regclass AND d.deptype = 'e'
				AND d.objid IN (ty.oid, ty.typelem))`,
		`SELECT count(*) FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE n.nspname = 'public' AND e.extowner <> $1::regrole`,
	} {
		var foreign int
		if err := o.pool.QueryRow(ctx, q, o.migrator()).Scan(&foreign); err != nil {
			t.Fatal(err)
		}
		if foreign != 0 {
			t.Errorf("%d objects in public are not owned by the schema owner: %s", foreign, q)
		}
	}
	var gist bool
	if err := o.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
		WHERE e.extname = 'btree_gist' AND n.nspname = 'public' AND e.extowner = $1::regrole)`, o.migrator()).Scan(&gist); err != nil {
		t.Fatal(err)
	}
	if !gist {
		t.Error("btree_gist is not installed in public by the schema owner, so the extension check above proved nothing")
	}
	var want []string
	for pass := 1; pass <= 2; pass++ {
		if err := ApplySQL(ctx, o.owner, o.script(RuntimeSQL)); err != nil {
			t.Fatalf("pass %d: runtime.sql as the schema owner (SQLSTATE %s): %v", pass, sqlState(err), err)
		}
		got := o.runtimePrivileges(t, o.migrator())
		if pass == 1 {
			want = got
			continue
		}
		if !slices.Equal(got, want) {
			t.Fatalf("reapplying runtime.sql as the schema owner changed the privileges: %d entries, then %d", len(want), len(got))
		}
	}
	ref := newGrantDB(t)
	if superuser := ref.runtimePrivileges(t, ""); !slices.Equal(want, superuser) {
		for _, p := range superuser {
			if !slices.Contains(want, p) {
				t.Errorf("missing when the schema owner applies runtime.sql: %s", p)
			}
		}
		for _, p := range want {
			if !slices.Contains(superuser, p) {
				t.Errorf("extra when the schema owner applies runtime.sql: %s", p)
			}
		}
	}
	if len(want) < 100 {
		t.Fatalf("runtime grants produced %d entries", len(want))
	}
	if ok, err := roleReadsAllData(ctx, o.owner, o.role("fvpn_backup")); err != nil || !ok {
		t.Errorf("backup stand-in reads all data = %v, %v; want true", ok, err)
	}
	// A membership without INHERIT is still a membership, but pg_dump cannot read
	// through it, so the read-back must say false.
	if _, err := o.pool.Exec(ctx, "GRANT pg_read_all_data TO "+pgx.Identifier{o.role("fvpn_control")}.Sanitize()+" WITH INHERIT FALSE"); err != nil {
		t.Fatal(err)
	}
	if ok, err := roleReadsAllData(ctx, o.owner, o.role("fvpn_control")); err != nil || ok {
		t.Errorf("a membership granted WITH INHERIT FALSE reads all data = %v, %v; want false", ok, err)
	}
}

// TestGrants_SchemaOwnerCannotGrantPredefinedRoles pins why runtime.sql leaves
// fvpn_backup's membership to the cluster administrator: the schema owner holds no
// ADMIN on pg_read_all_data, so the grant would fail and roll the whole file back.
func TestGrants_SchemaOwnerCannotGrantPredefinedRoles(t *testing.T) {
	o := newOwnerDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, err := o.owner.Exec(ctx, "GRANT pg_read_all_data TO "+pgx.Identifier{o.role("fvpn_control")}.Sanitize())
	if sqlState(err) != "42501" {
		t.Fatalf("schema owner granting pg_read_all_data: got %v, want permission denied (42501)", err)
	}
}
