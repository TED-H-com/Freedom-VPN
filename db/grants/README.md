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
fvpn_control tables=86
fvpn_worker tables=74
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

A missing role, or any other error, rolls the whole file back and is printed with
its SQLSTATE, for example `runtime grants failed (SQLSTATE 42704): role
"fvpn_backup" does not exist; nothing was changed`. Reapplying the file is safe:
it first revokes every table, sequence and function privilege the roles hold in
the public schema, so it also removes the staging grants, and then grants the same
set again. Run it after each migration run, because a new table gets no runtime
privilege until then. `psql "$MIGRATOR_DSN" --single-transaction -v ON_ERROR_STOP=1
-f db/grants/runtime.sql` is equivalent.

## What each role gets

| Role | Service | Grants |
|---|---|---|
| `fvpn_control` | `fvpn-control`, and `fvpn-netbird-inventory`, `fvpn-netbird-bootstrap`, `fvpn-billing-inventory` and `fvpn-fup-admin`, which read the same `control.json` and DSN | Table privileges for the SQL control can run. On `usage_checkpoints` it may update only the sequence columns ingest advances, never `ledger_epoch`. On `fup_member_overrides` it may update only the three revocation columns, so an override's rates and window stay as written. |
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
