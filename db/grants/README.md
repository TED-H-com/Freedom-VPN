# Runtime database grants

`runtime.sql` is the least-privilege grant set for the database roles in the
[role contract](../../docs/db/README.md#roles-grants-and-retention). It replaces the broad staging grant block in
[deploy.md §3.3](../../docs/handover/deploy.md#33-running-forward-migrations-fvpn-migrate).

## Applying it

Create the six roles first ([deploy.md §3.2](../../docs/handover/deploy.md#32-least-privilege-database-roles-docsdbreadmemd)).
In the same step, the cluster administrator grants `fvpn_backup` its one cluster
role, once:

```sql
GRANT pg_read_all_data TO fvpn_backup;
```

`runtime.sql` does not do this. Only a role with `ADMIN` on `pg_read_all_data`, such
as the `postgres` superuser, may grant it, and the schema owner `fvpn_migrator` has
none, so the grant inside the file would fail with SQLSTATE 42501 and roll the whole
file back. The membership is cluster-wide and survives migrations, so it is not
repeated.

Then, as the schema owner, after every `fvpn-migrate up`:

```sh
FVPN_DATABASE_URL="$MIGRATOR_DSN" fvpn-migrate grants
```

The command runs `runtime.sql` in one transaction and prints how many tables each
runtime role can reach:

```text
current_database="fvpn"
runtime grants applied
fvpn_control tables=87
fvpn_worker tables=75
fvpn_recovery tables=27
fvpn_retention tables=0
fvpn_backup pg_read_all_data=true
```

The last line reads the membership above back: whether `fvpn_backup` can use the
privileges of `pg_read_all_data`. `false` means the cluster administrator has not
granted it yet, or granted it `WITH INHERIT FALSE`; the command then also prints the
statement to run on standard error, and logical exports as `fvpn_backup` cannot read
the tables until it is in place. The runtime grants themselves were applied, so the
command still exits 0; read that line rather than the exit status.

The command holds the migration advisory lock from the migration-state
check through commit.
While any of this release's migrations is pending, it changes no grant and says to
run `fvpn-migrate up` first, because the file is written for the schema they make.
When the database records a migration newer than this release carries, it changes
no grant either: the file's opening revoke would take the runtime roles'
privileges on the tables this release does not know, so run `fvpn-migrate grants`
from the release that carries that migration.

A missing role, or any other refusal from the server, rolls the whole file back and
is printed with its SQLSTATE and what to check, for example `runtime grants failed
(SQLSTATE 42704): role "fvpn_backup" does not exist; nothing was changed`, followed
by a note that the cluster administrator creates the runtime roles first. A lost
connection or an interruption before the commit also changes nothing. When the
database does not confirm the commit, the command says that every grant in the
file is in place or none is. If the grants were applied but the table counts or
the `pg_read_all_data` line could not be read back, it says which and why, and
exits 1. Reapplying the file is safe:
it first revokes every table, sequence and function privilege the roles hold in
the public schema, so it also removes the staging grants, and then grants the same
set again. Run it after each migration run, because a new table gets no runtime
privilege until then. `psql "$MIGRATOR_DSN" --single-transaction -v ON_ERROR_STOP=1
-f db/grants/runtime.sql` applies the same SQL but skips the migration-state
check and advisory lock. Use `fvpn-migrate grants` after `fvpn-migrate up`.

## What each role gets

| Role | Service | Grants |
|---|---|---|
| `fvpn_control` | `fvpn-control`, and `fvpn-netbird-inventory`, `fvpn-netbird-bootstrap`, `fvpn-billing-inventory`, `fvpn-fup-admin` and `fvpn-member-admin`, which read the same `control.json` and DSN | Table privileges for the SQL control can run. On `usage_checkpoints` it may update only the sequence columns ingest advances, never `ledger_epoch`. On `fup_member_overrides` it may update only the three revocation columns, so an override's rates and window stay as written. |
| `fvpn_worker` | `fvpn-worker` | Table privileges for the SQL the worker can run. It cannot write `usage_checkpoints` and only reads `worker_hold`. |
| `fvpn_recovery` | `fvpn-usage-admin` | Epoch rotation, ledger freeze, adjustments, setting or clearing the worker hold, queueing a usage projection rebuild and reading its status, and the read-only recovery readiness report. |
| `fvpn_retention` | `fvpn-retention-purge` | `EXECUTE` on `purge_retained` only; no table privilege. |
| `fvpn_backup` | `pg_dump` and read-only checks | `USAGE` on the schema here; `pg_read_all_data` comes from the cluster administrator's grant above. |
| `fvpn_migrator` | `fvpn-migrate` | Owns the schema; nothing is granted to it here. |

No role gets `TRUNCATE`, `REFERENCES`, `TRIGGER`, ownership or `CREATE` on the
schema, and no role may update or delete `audit_events`, `usage_events` or
`usage_samples`. Where a role only locks rows with `FOR UPDATE` or `FOR SHARE`,
which PostgreSQL allows only with some `UPDATE` privilege, the file grants
`UPDATE` on one column that a trigger already rewrites or freezes, so the grant
cannot change stored data.

## How the grants were derived

For each service's `main` package, a call graph built with rapid type analysis
gives the functions the binary can reach. Methods count as reachable only through
calls the code makes, not through reflection, because the services dispatch HTTP
handlers and jobs through ordinary interfaces. Every SQL string constant in those
functions was parsed for the tables it reads, inserts, updates, deletes and locks.
The trigger functions each write fires run as the calling role, so the tables they
touch were added for that role, recursively. `statements.json` records the result:
each SQL statement in service code with the roles whose binaries reach it, plus
statements the compiler folds from several literals, the `db.UpdateWithVersion`
statement for each table its callers pass, and statements the integration suites
issued from service code that are assembled at run time. A statement with no role
sits in code that no service binary reaches today.

## Tests

`grants_test.go` needs no database. It fails when a SQL literal in service code is
missing from `statements.json`, or when `statements.json` lists one that is gone,
and it keeps `runtime.sql` to plain grants for the known roles.

`grants_integration_test.go` runs in the PostgreSQL workflow. It creates
cluster-unique stand-ins for the roles, grants the backup stand-in
`pg_read_all_data` as the cluster administrator does, applies `runtime.sql` to a
freshly migrated database, and plans every whole statement with `EXPLAIN (GENERIC_PLAN)` under each
of its roles, which runs PostgreSQL's table, column and row-lock permission checks
without executing anything. It also checks the role contract above, that every
table is either granted or listed as unused, that statements outside a role's
grants fail, and that applying the file over the staging block leaves exactly the
runtime set.

`owner_integration_test.go` runs the production sequence with the same privileges
production has. It prepares an empty database as deploy.md §3.2 does, gives the
schema to a stand-in for `fvpn_migrator` that is not a superuser, and through
sessions that start as that role runs every migration and then `runtime.sql` twice.
Each step must succeed, the stand-in must own every object and the extension, and
the resulting privileges must equal those the other tests apply as the test
superuser. It also checks the read-back, including that a membership without
inheritance reads as `false`, and shows that the schema owner cannot grant
`pg_read_all_data`.

`EXPLAIN` does not fire triggers, so the trigger tables come from the derivation
above rather than from this test.

## Logical dump and restore

`logical_restore_integration_test.go` checks the logical restore path, step 2.1 of
[Phase 2 in the restore checklist](../../docs/handover/restore-drill.md#phase-2-restore-postgresql-17-and-freeze-usage-ingestion),
with these roles. The checklist's own example restores straight into `fvpn` without
preparing it; the sequence below is the one the test proves. The source is set up as
above and holds seeded rows, including a member and an identity binding that point
at each other and append-only audit rows. A custom-format dump runs as the
`fvpn_backup` stand-in, which reads only through `pg_read_all_data`. A
single-transaction `pg_restore` runs as the `fvpn_migrator` stand-in into a new,
empty database that the cluster administrator prepared as deploy.md §3.2 does. The
restored schema, with its owners and grants, must equal the source's, as must every
table's rows and every sequence. Migrations then report nothing pending,
`runtime.sql` reapplies as the owner and leaves the grants as they were, the
append-only guard refuses an update, `fvpn_control` reads members while
`fvpn_retention` cannot, and `purge_retained` still deletes old audit rows and
clears a closed member's personal fields.

Two more tests cover failures. Into a database that was not prepared, the restore
stops at the archive's first statement, which hands the `public` schema to the
migrator ("must be owner of schema public"), and creates nothing. Into a prepared
database where an index name is already taken, the restore creates every table and
loads every row before it fails on that index, and the whole transaction rolls back,
leaving the target as it was.

The tested sequence, with the production role names:

```sh
# 1. Dump as fvpn_backup.
pg_dump --format=custom -U fvpn_backup -d fvpn -f /backups/fvpn-logical.dump
```

```sql
-- 2. As the cluster administrator, prepare an empty database. On a new cluster,
--    first create the roles as in deploy.md §3.2 and grant pg_read_all_data to
--    fvpn_backup as in "Applying it" above.
CREATE DATABASE fvpn_restore;
\c fvpn_restore
GRANT ALL PRIVILEGES ON DATABASE fvpn_restore TO fvpn_migrator;
ALTER SCHEMA public OWNER TO fvpn_migrator;
```

```sh
# 3. Restore as fvpn_migrator in one transaction; any error rolls it all back.
pg_restore --single-transaction --exit-on-error -U fvpn_migrator -d fvpn_restore /backups/fvpn-logical.dump
# 4. Check migrations and reapply the runtime grants as fvpn_migrator.
FVPN_DATABASE_URL="$RESTORED_MIGRATOR_DSN" fvpn-migrate status
FVPN_DATABASE_URL="$RESTORED_MIGRATOR_DSN" fvpn-migrate grants
```

The test's commands are equivalent rather than identical: it logs in as the test
administrator and switches with `--role=fvpn_backup` or `--role=fvpn_migrator`, and
it pipes the archive to `pg_restore` instead of writing a file.
`--single-transaction` already implies `--exit-on-error`; the flag is spelled out so
the command reads the same on every version.

Restore into an empty database only: the dump carries the whole schema, so a
database that already ran `fvpn-migrate up` conflicts on the first object. A full
restore loads every table before `pg_restore` creates the triggers, foreign keys and
indexes, which the dump keeps for its last section, so neither the guards nor the
circular member and identity references get in the way, and both are in force
afterwards.

### A dump from an earlier release

`restore_upgrade_integration_test.go` checks that a dump taken by an earlier
release goes into a newer one the same way. The source stands at migration `00196`
with the seeded rows when it is dumped, and the full restore above brings it back
with `00197` and later reported pending. `fvpn-migrate up` and `fvpn-migrate grants`
as `fvpn_migrator` then complete it. The test upgrades the source in place the same
way and compares the two: the schema with its owners and grants, the applied
migrations and every table's rows must match. The migration log and the worker
hold row are left out of the row comparison because they record when the
migrations ran; the worker hold row must match apart from that time. The later
migrations work on the restored rows: `00197` seeds the released worker hold, and
`00198`'s purge target clears the restored closed member, whose email its check
constraint then refuses to put back. So restoring into a newer release is the
sequence above with `fvpn-migrate up` before `fvpn-migrate grants`:

```sh
FVPN_DATABASE_URL="$RESTORED_MIGRATOR_DSN" fvpn-migrate status   # later migrations pending
FVPN_DATABASE_URL="$RESTORED_MIGRATOR_DSN" fvpn-migrate up
FVPN_DATABASE_URL="$RESTORED_MIGRATOR_DSN" fvpn-migrate grants
```

### An account closed after the backup

`restore_closed_integration_test.go` runs the restore checklist's order for an
account closed after the restore point (step 3.2 and step 6.2b of the
[restore checklist](../../docs/handover/restore-drill.md)) across the full restore
above. The source holds a member with a grant, an active subscription row, an
authorized device and an open binding when `fvpn_backup` dumps it; the subscription
is then canceled and the account closed, which the dump does not hold. Restored as
`fvpn_migrator`, the account is open again at the dump's resource version and
entitlement revision. Through sessions that start as `fvpn_control`, it is
suspended, the subscription row is updated as the billing catch-up would, and it is
closed again: its device closes, its binding ends at the close and a closed
entitlement change is queued. The close in this test does not read subscriptions;
`fvpn-member-admin close`, which refuses while a subscription is still active, has
its own test. The second close records its own `closed_at`, so the closed-member
window runs from it: `purge_retained` as `fvpn_retention`, at the latest cutoff the
policy allows, clears a member closed before the dump and keeps the re-closed one.

### No data-only restore into a migrated schema

The same file shows why a data-only restore into a database that already ran
`fvpn-migrate up` is not a supported path. The test runs it as the schema owner
with `fvpn.restore` set, as the database README's earlier procedure did; neither
failure reaches a guard that reads the setting. The migrations seed rows of their
own in `fleet_config`, `retention_config`, `usage_ledger_epochs`,
`usage_ledger_state`, `usage_projection_generations` and `worker_hold`, and loading
the archive's copy of each of them stops on a duplicate key. With those tables
left out, the load still stops on a foreign key between members and identity
bindings, which reference each other through keys checked at once. In the
archive's order the binding comes first and stops on its member key; loaded ahead
of the bindings, members stop on their canonical identity key, so no order loads
both. Four more pairs reference each other the same way (plans and plan
revisions, policy definitions and revisions, nodes and node incarnations, usage
ledger epochs and recovery records), each through at least one key checked at
once. Each failed load rolls back. Use the full restore into an empty database instead,
then `fvpn-migrate up` when the release is newer.

`pg_dump` and `pg_restore` must be no older than the server. The tests take them
from `FVPN_TEST_PG_BINDIR` when it is set and must then run; the PostgreSQL workflow
points it at wrappers around `testdata/container-pgtool.sh`, which run the service
container's PostgreSQL 17 tools. Those tools see standard input but no files from
the test, so the tests pipe archives to them and pick tables with `--table` rather
than a list file. A relative `FVPN_TEST_PG_BINDIR` is resolved from the package
directory. Without the variable the tests use `PATH` and skip when the
tools are missing or older than the server.

## Changing the grants

When `grants_test.go` reports a new SQL literal, add it to `statements.json` as a
`"literal"` entry with the roles whose service runs that code: `fvpn_control` for
code under `apps/control` or a control-only domain path, `fvpn_worker` for jobs,
`fvpn_recovery` for `fvpn-usage-admin`, or an empty list when no service calls it
yet. Keep the file sorted by `sql`. Then run:

```sh
make -f mk/db.mk db-test
```

A permission failure names the role, table and statement. Add the narrowest grant
to `runtime.sql` that makes it pass, including any table a trigger on the written
table reads or writes, and keep the role contract checks passing. A new table needs
a grant or an entry in `noRuntimeAccess` in the integration test.
