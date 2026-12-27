# First deployment walkthrough: one central host and one exit node

This walkthrough takes an operator from empty hosts to one central host and one published exit node. The central host runs PostgreSQL 17, `fvpn-control`, `fvpn-worker`, the portal's static files behind an HTTPS front, NetBird CE and one AdGuard Home resolver. The exit node is a single Ubuntu 24.04 host. The [deployment runbook](deploy.md) remains the reference for each component. This file supplies the order and the procedures that the runbook still leaves open, and it links to the runbook instead of repeating it. Each step says what it does, gives commands or configuration with placeholders, and ends with a read-back that shows the step worked. Steps marked **Operator procedure** use tools outside this repository, or combine product behaviour in a way that has not been run end to end on real hosts. Treat them as a plan to check, not as tested evidence.

Placeholders use angle brackets. Example names use `example.com`. Example addresses use the documentation ranges `192.0.2.0/24`, `198.51.100.0/24` and `203.0.113.0/24`. Generated secrets are never shown. Commands write them only to files.

## Before you start

For an isolated **TEST ONLY** rehearsal, the Linux server archive includes a [guided first start](#guided-first-start-test-only) for the two central services in Step 12. It can resume after an interruption. You still provision the dependencies, verify NetBird policy removal and complete the remaining checks. Use separate test keys for [signed node releases](../updates/release-process.md). Keep member access closed. Only an administrator can publish the exit in Step 17.

The operator decides everything below that spends money, creates provider accounts, changes DNS for a real domain, enables live payments or serves real users. Nothing in this walkthrough does any of these on its own.

- **Hosts.**
  - One central host with systemd, PostgreSQL 17, Docker (used by the backup verify unit, `deploy/backup/systemd/fvpn-backup-verify.service`) and console access.
  - One exit host running Ubuntu 24.04, amd64 or arm64 (`packaging/release/manifest.go:17`). It needs one public network card and console access, because Step 14 renames that card.
  - One offline build workstation for the release signing key and for builds ([release key ceremony](deploy.md#52-offline-release-signing-key-ceremony-fvpn-release-keygen)).
- **Names.** This walkthrough uses five names:
  - `vpn.example.com` is the portal and its HTTPS front. It is also the `public_origin`.
  - `control.example.com` is the control listeners on ports 8443 and 9443.
  - `netbird.example.com` is NetBird.
  - `id.example.com` is the identity provider.
  - `releases.example.com` is the release origin.
  
  The operator owns the real domain and creates the DNS records.
- **Identity provider.** An OIDC provider that issues an MFA claim and the admin claim, with the redirect `https://vpn.example.com/auth/callback`. Control builds the redirect as `public_origin` plus `/auth/callback`, and it runs discovery when it starts, so the provider must be reachable before Step 12. See [OIDC provider](deploy.md#41-oidc-provider-91-161-d-052-docscontrolauthmd-docsmembersreadmemd-docse2ereadmemd).
- **Payment provider.** A Stripe account with test mode available. Live mode is a later, separate decision (Step 9).
- **Release signing key.** Generate the key with `fvpn-release keygen` on the offline workstation, as in [the key ceremony](deploy.md#52-offline-release-signing-key-ceremony-fvpn-release-keygen). Only the public trust file leaves that workstation.
- **Server CA for control.** An operator-held CA that issues the certificate control serves on both listeners (Step 7). Nodes pin this CA.
- **A checkout of this repository** at the release commit for source builds, backup automation and exit node packaging. Commands below run from the repository root unless they say otherwise. For the central services alone, follow `server/START.txt` in the verified Linux archive. It includes the binaries, vault tools, units, portal and configuration examples used below.

## Step 1. Create the service account and directories

This step creates the `fvpn` account that both central units run as (`User=fvpn` in [the units](deploy.md#72-starting-fvpn-control-and-fvpn-worker-under-systemd)), and the directories they read. Configuration files are owned by root and readable by the `fvpn` group, so the services can read them but cannot change them. Secret files that a service reads are owned by `fvpn` with mode `0600`, because the NetBird token reader refuses a file that has any group or other permission (`internal/netbird/words.go:26`). `config.ReadSecret`, which reads the other secrets, checks neither owner nor mode (`internal/config/config.go:265`), so for those files these modes are the operator's protection. The vault parent is owned by `fvpn`, because the vault is created as that account ([vault initialization](../pki/initialize.md#prepare-the-inputs)).

```sh
useradd --system --user-group --no-create-home --shell /usr/sbin/nologin fvpn
install -d -o root -g fvpn -m 0750 /etc/fvpn /etc/fvpn/secrets /etc/fvpn/certs
install -d -o fvpn -g fvpn -m 0700 /var/lib/fvpn
install -d -o root -g root -m 0755 /srv/fvpn-portal
```

Read-back:

```sh
id fvpn
stat -c '%n %U:%G %a' /etc/fvpn /etc/fvpn/secrets /etc/fvpn/certs /var/lib/fvpn /srv/fvpn-portal
```

Expect `root:fvpn 750` for the three `/etc/fvpn` paths, `fvpn:fvpn 700` for `/var/lib/fvpn` and `root:root 755` for `/srv/fvpn-portal`.

**Service logs.** The specification's recommended service log retention is 7 days, the value stored in `retention_config.service_log_days` (`db/migrations/00003_ledger_and_work.sql:168`). No product code reads that column, and the database purge does not cover logs. The units log to the systemd journal, so the journal's own retention applies. Write the shipped drop-in, `deploy/journald/50-fvpn-service-logs.conf`, and restart journald. It applies to every unit on the host:

```sh
install -d -m 0755 /etc/systemd/journald.conf.d
cat > /etc/systemd/journald.conf.d/50-fvpn-service-logs.conf <<'EOF'
# /etc/systemd/journald.conf.d/50-fvpn-service-logs.conf
# Keeps service logs for 7 days, the recommended service log retention
# (spec §15.4, §16.4) stored in retention_config.service_log_days.
# journald applies it to every unit on the host. MaxFileSec starts a new
# journal file each day, so an entry is removed 7 to 8 days after it was
# written.
[Journal]
MaxRetentionSec=7day
MaxFileSec=1day
EOF
systemctl restart systemd-journald
```

Read-back:

```sh
systemd-analyze cat-config systemd/journald.conf | grep -E '^Max(Retention|File)Sec='
```

It prints `MaxRetentionSec=7day` and `MaxFileSec=1day`. journald starts a new journal file each day and removes a file once its newest entry is older than 7 days, so an entry stays 7 to 8 days. When `service_log_days` changes, change `MaxRetentionSec` to match on every host.

## Step 2. Build the binaries and install them where the units run them

**Using the server archive.** [Verify the archive](../../packaging/distribution/VERIFY.md), then run `sha256sum -c central.sha256` inside `server/`. Follow the first-install commands in `START.txt` once, skipping anything already done in Step 1. Install from `bin/` and `systemd/` and keep the entire verified directory together, including `activate.py` beside `systemd/`. Prepare the installed examples through Step 11. Skip the flat build below. Never overwrite an existing configuration with examples.

**Building from source.** This step turns build output into the files that the `ExecStart` lines name. The units run `/usr/local/bin/fvpn-control` and `/usr/local/bin/fvpn-worker`. The backup verify unit runs `/usr/local/bin/fvpn-migrate` (`deploy/backup/systemd/fvpn-backup-verify.service`). On the build workstation run the [central bundle builder](../../deploy/central/build-dist.sh) from the repository root. Choose `-arch arm64` for an arm64 host.

```sh
deploy/central/build-dist.sh -arch amd64 -out dist
```

This builds the ten programs below, including the bootstrap command for Steps 12 and 16, the restore inventories and the [operator commands](operator-guide.md#75-closing-a-member-account-fvpn-member-admin-92). It copies the control, worker and retention services and the retention timer from `deploy/central/systemd/` and lists all fourteen files in `central.sha256`.

Copy `dist/` to the central host over an authenticated channel, then install the binaries there:

```sh
cd <copied-dist-directory>
sha256sum -c central.sha256
install -o root -g root -m 0755 fvpn-control fvpn-worker fvpn-usage-admin fvpn-migrate fvpn-netbird-bootstrap fvpn-netbird-inventory fvpn-billing-inventory fvpn-fup-admin fvpn-member-admin fvpn-retention-purge /usr/local/bin/
```

Build the PKI tools with `make -f mk/pki.mk pki-build` as in [vault initialization](../pki/initialize.md#prepare-the-inputs). Copy the binaries for the host architecture the same way.

Read-back:

```sh
sha256sum /usr/local/bin/fvpn-control /usr/local/bin/fvpn-worker /usr/local/bin/fvpn-usage-admin /usr/local/bin/fvpn-migrate /usr/local/bin/fvpn-netbird-bootstrap /usr/local/bin/fvpn-netbird-inventory /usr/local/bin/fvpn-billing-inventory /usr/local/bin/fvpn-fup-admin /usr/local/bin/fvpn-member-admin /usr/local/bin/fvpn-retention-purge
```

Each hash must equal its line in `central.sha256`. Keep the copied directory until Step 12, which installs all four units from it.

## Step 3. Generate random keys and write secret files

This step creates every secret the central host needs, without printing any of them. Each command runs with `umask 077`, so new files are root-owned with mode `0600`. Files that a central service must read are then handed to the `fvpn` account, still with mode `0600`. Use the names that the configuration in Step 10 points at.

**Generated keys.** The billing vault key must be exactly 32 raw bytes. Its key id is 1 to 255 characters (`internal/billing/crypto.go:27`). Write it with `openssl rand -out`, which adds no newline:

```sh
umask 077
openssl rand -out /etc/fvpn/secrets/billing-vault-<vault-key-id>.key 32
```

NetBird's `authSecret` and store `encryptionKey` go into NetBird's own configuration ([NetBird CE](deploy.md#42-netbird-ce-0820-management-signal-relay-stun-71-72-docsnetbirdversionsmd)). The pgBackRest repository passphrase goes into `/etc/fvpn/secrets/pgbackrest-repo.env` ([key separation](../ops/backups.md#4-encryption--key-separation-contract-162-172)). Generate each one into its own root-only file, then move the value into place with an editor. Do not paste it into a terminal command, a ticket or a chat.

```sh
umask 077
install -d -m 0700 /root/fvpn-generated
openssl rand -hex 32    > /root/fvpn-generated/netbird-auth-secret
openssl rand -base64 32 > /root/fvpn-generated/netbird-store-key
openssl rand -base64 48 > /root/fvpn-generated/pgbackrest-cipher-pass
```

**Provider-issued secrets.** These are the OIDC client secret, the NetBird service-user token, the Stripe API key and the Stripe webhook signing secret. Paste each one into a file with echo turned off:

```sh
umask 077
stty -echo; IFS= read -r VALUE; stty echo
printf '%s\n' "$VALUE" > /etc/fvpn/secrets/<name>; unset VALUE
```

**Service read access.** Hand each file that `fvpn-control` or `fvpn-worker` reads to the `fvpn` account. Keep the mode at `0600`: both services refuse a `netbird_token_file` in the nodes or members configuration with any group or other permission (`internal/netbird/words.go`). A bootstrap or inventory error starting `NetBird did not accept the token in netbird_token_file` with HTTP 401 calls for checking and replacing the service-user token.

```sh
chown fvpn:fvpn /etc/fvpn/secrets/<name>
chmod 0600 /etc/fvpn/secrets/<name>
```

Keep `/etc/fvpn/secrets/pgbackrest-repo.env` as `root:postgres 0600`. systemd reads an `EnvironmentFile` as root before it drops privileges, so the backup services do not need group access.

Read-back:

```sh
stat -c '%n %s %U:%G %a' /etc/fvpn/secrets/*
```

The vault key shows size `32`. Every file a central service reads shows `fvpn:fvpn 600`, and `pgbackrest-repo.env` shows `root:postgres 600`. No file is readable by other users. Remove `/root/fvpn-generated` once its values are in place.

## Step 4. Provision PostgreSQL, roles and migrations

Review the [PostgreSQL file checks](../db/README.md) for each role. If the role needs no password file, set `passfile=''` in a keyword DSN or add `passfile=` to the URI query. A selected password file must be a regular file no larger than 1 MiB, even over a Unix socket.

Follow [PostgreSQL provisioning](deploy.md#31-postgresql-17-server--wal-archiving-configuration), [roles](deploy.md#32-least-privilege-database-roles-docsdbreadmemd) and [migrations](deploy.md#33-running-forward-migrations-fvpn-migrate). On a single central host there is one more option. A database on its own host follows the TLS procedure after the read-back below.

**Operator procedure: local socket with peer authentication.** The services can connect over the local Unix socket with peer authentication. Then no database password exists, and no database TLS is needed, because the traffic never leaves the host. The product does not check `sslmode` or the host in the DSN (`internal/db/db.go:27` passes it to `pgx`). The steps are:

1. Create the roles from the runbook with `LOGIN` and no password.
2. Map the operating-system accounts to them in `pg_ident.conf`.
3. Add the map lines in `pg_hba.conf` above the default `local` lines.
4. Reload PostgreSQL.

```text
# pg_ident.conf
fvpn      fvpn       fvpn_control
fvpn      fvpn       fvpn_worker
fvpn      fvpn       fvpn_retention
fvpnmig   postgres   fvpn_migrator

# pg_hba.conf (above the default local lines)
local  fvpn  fvpn_control,fvpn_worker,fvpn_retention  peer map=fvpn
local  fvpn  fvpn_migrator                           peer map=fvpnmig
```

Write the runtime DSN files. They hold no secret, but keep them in the secrets directory with the same modes:

```sh
printf '%s\n' 'postgres:///fvpn?host=/var/run/postgresql&user=fvpn_control' > /etc/fvpn/secrets/database-control.url
printf '%s\n' 'postgres:///fvpn?host=/var/run/postgresql&user=fvpn_worker'  > /etc/fvpn/secrets/database-worker.url
printf '%s\n' 'postgres:///fvpn?host=/var/run/postgresql&user=fvpn_retention' > /etc/fvpn/secrets/database-retention.url
chown fvpn:fvpn /etc/fvpn/secrets/database-control.url /etc/fvpn/secrets/database-worker.url /etc/fvpn/secrets/database-retention.url
chmod 0600 /etc/fvpn/secrets/database-control.url /etc/fvpn/secrets/database-worker.url /etc/fvpn/secrets/database-retention.url
runuser -u postgres -- env FVPN_DATABASE_URL='postgres:///fvpn?host=/var/run/postgresql&user=fvpn_migrator' /usr/local/bin/fvpn-migrate up
```

Then apply the least-privilege runtime grants, which give each role only what its service needs ([migrations](deploy.md#33-running-forward-migrations-fvpn-migrate), [runtime grants](../../db/grants/README.md)). Run this again after every later `fvpn-migrate up`:

```sh
runuser -u postgres -- env FVPN_DATABASE_URL='postgres:///fvpn?host=/var/run/postgresql&user=fvpn_migrator' /usr/local/bin/fvpn-migrate grants
```

`fvpn-migrate` takes `up`, `status` or `grants`, and it reads `FVPN_DATABASE_URL`. `grants` runs `db/grants/runtime.sql` in one transaction and prints the number of tables each runtime role can reach; a missing role rolls it back and is named in the error. On fresh PostgreSQL 17 after `fvpn-migrate up`, before the separate cluster grant, the last line reads `fvpn_backup pg_read_all_data=false`. A value of `true` confirms the runbook's one-time `GRANT pg_read_all_data TO fvpn_backup`, which the cluster administrator runs with the roles because the schema owner cannot grant a predefined role; `false` comes with a warning naming that statement (#604).

`fvpn-migrate -h` prints usage and exits 0. Apply all migrations. Check that `00203_reinstall_applied_generation.sql` is included so a reinstall can clear the previous installation’s applied generation. On failure, `up` identifies the migration, the database refusal and SQLSTATE, what rolled back and which earlier migrations remain applied. A gap below an applied version stops `up`. If `up` or `status` exits 0 with a `note:` about a newer migration, use that release’s binaries. Pending or newer migrations prevent `grants` from changing anything. The command holds the migration advisory lock from the migration-state check through commit. Check roles for `42704` and run `up` for `42P01` or `42703`. A lost connection at commit is safe to retry. A failed read-back leaves the grants in place. See [deployment §3.3](deploy.md#33-running-forward-migrations-fvpn-migrate).

**Connection budget.** The worker's pool holds up to 5 × `worker_concurrency` + 5 connections: 25 at the default of 4, and 60 at 11, the largest value the worker accepts (`apps/worker/pool_budget.go:100`, [control.json](deploy.md#61-etcfvpncontroljson)). Control opens up to `control_db_max_connections`, 10 unless [control.json](deploy.md#61-etcfvpncontroljson) sets it and at most 60 (#666). `fvpn-usage-admin`, `fvpn-db-sweep` and `fvpn-migrate` each open up to 10, the pool default (`internal/db/db.go:31`), and `fvpn-retention-purge` opens 1. At the default concurrency that is about 66 connections when all of them run at once, before `psql` sessions and the backup tools. PostgreSQL's default `max_connections` of 100 covers this. A host where it was lowered needs it raised, and a PostgreSQL restart, before the services start. Each step up in `worker_concurrency` adds 5, so 10 comes to about 96 and 11 to about 101, one over the default: a `worker_concurrency` of 11 needs `max_connections` raised. Each connection added to `control_db_max_connections` adds one more: at 60, with the default `worker_concurrency`, the budget comes to about 116, which also needs `max_connections` raised. Once they run, control and each worker report the size their pool took as `fvpn_control_db_pool_max_connections` and `fvpn_worker_db_pool_max_connections` (Step 12).

Read-back:

```sh
runuser -u postgres -- env FVPN_DATABASE_URL='postgres:///fvpn?host=/var/run/postgresql&user=fvpn_migrator' /usr/local/bin/fvpn-migrate status
runuser -u fvpn -- psql 'postgres:///fvpn?host=/var/run/postgresql&user=fvpn_control' -Atc 'select current_user'
runuser -u fvpn -- psql 'postgres:///fvpn?host=/var/run/postgresql&user=fvpn_retention' -Atc "select current_user, has_function_privilege('purge_retained(text,timestamptz,text)', 'execute')"
runuser -u postgres -- psql -Atc "select current_setting('max_connections')::int >= 100"
```

Every migration is `applied`, the second command prints `fvpn_control`, the third prints `fvpn_retention|t` once the runtime grants have run, and the fourth prints `t`.

**Operator procedure: a database on its own host.** Use this instead of the socket procedure when PostgreSQL runs on another machine, such as the runbook's `db.internal.example.com`. Every service connection then crosses the network, so each one uses a password and TLS that checks the database host's name. Use `sslmode=verify-full` for every host in the DSN, including fallback hosts. Unix sockets and loopback addresses stay local.

Both `-check-config` and `-check-connections` reject a remote database host without verified TLS and never connect to it. The packaged systemd units run `-check-config` before each start. A direct start without that check logs one warning and continues to open the database. The walkthrough’s journal step still counts lines containing “without verified TLS”.

若遠端資料庫主機未使用可驗證伺服器憑證與主機名稱的 TLS，`-check-config` 與 `-check-connections` 都會拒絕該設定，且不會連線至該主機。套件提供的 systemd 服務單元會在每次啟動前執行 `-check-config`。若您略過檢查直接啟動，服務會記錄一次警告，再繼續連線至資料庫。操作指南中統計系統日誌內含「without verified TLS」行數的步驟仍然適用。

On the database host:

1. Issue a server certificate for `db.internal.example.com` from the operator server CA that also issues control's certificate in Step 7. Install it with a key that only PostgreSQL can read:

   ```sh
   install -o postgres -g postgres -m 0644 <issued.crt> /etc/postgresql/17/main/server.crt
   install -o postgres -g postgres -m 0600 <issued.key> /etc/postgresql/17/main/server.key
   ```

2. Set these in `/etc/postgresql/17/main/postgresql.conf`, with the database host's private address:

   ```text
   listen_addresses = 'localhost,198.51.100.10'
   ssl = on
   ssl_cert_file = '/etc/postgresql/17/main/server.crt'
   ssl_key_file = '/etc/postgresql/17/main/server.key'
   ssl_min_protocol_version = 'TLSv1.3'
   password_encryption = 'scram-sha-256'
   ```

3. Add these lines above the default lines in `pg_hba.conf`, with the central host's private address. The first admits the four roles only over TLS. The second refuses the central host without TLS. Every other network address has no matching line, so PostgreSQL refuses it:

   ```text
   hostssl    fvpn  fvpn_control,fvpn_worker,fvpn_retention,fvpn_migrator  <central-host-ip>/32  scram-sha-256
   hostnossl  all   all                                                    <central-host-ip>/32  reject
   ```

4. Restart PostgreSQL (`systemctl restart postgresql@17-main`), and let only the central host reach port `5432` in the host or provider firewall.
5. Run Step 5 on this host, not on the central host, because the archiver and the backup units belong where PostgreSQL runs. First create the secrets directory with `install -d -m 0755 /etc/fvpn` and `install -d -m 0700 /etc/fvpn/secrets`, then write `pgbackrest-repo.env` into it as Step 3 describes.

On the central host, install the CA that issued the database certificate as `/etc/fvpn/certs/db-ca.pem`, mode `0644`, the name the runbook's DSNs use. When it is the server CA, this is a copy of the `server-ca.pem` that Step 7 installs. Then generate one password for each role. Hex needs no escaping in a URL:

```sh
umask 077
install -d -m 0700 /root/fvpn-generated
for role in fvpn_control fvpn_worker fvpn_retention fvpn_migrator; do openssl rand -hex 32 > /root/fvpn-generated/db-$role; done
```

Write the DSN files from them. `printf` is a shell builtin, so no password appears in a process list. Use the host name that the certificate names. A DSN with the address fails `verify-full` unless the certificate lists that address too:

```sh
umask 077
for role in fvpn_control fvpn_worker fvpn_retention fvpn_migrator; do
  printf 'postgres://%s:%s@db.internal.example.com:5432/fvpn?sslmode=verify-full&sslrootcert=/etc/fvpn/certs/db-ca.pem\n' \
    "$role" "$(cat /root/fvpn-generated/db-$role)" > /etc/fvpn/secrets/database-${role#fvpn_}.url
done
chown fvpn:fvpn /etc/fvpn/secrets/database-control.url /etc/fvpn/secrets/database-worker.url /etc/fvpn/secrets/database-retention.url
chmod 0600 /etc/fvpn/secrets/database-control.url /etc/fvpn/secrets/database-worker.url /etc/fvpn/secrets/database-retention.url
```

`database-migrator.url` stays `root:root 0600`, because only an operator runs migrations. Once the runbook's roles exist, copy the four password files to the database host over SSH into a directory only `postgres` can read, and set the passwords there. psql reads each file itself, so no password appears in a command line or the shell history. PostgreSQL stores only the SCRAM hash. Keep `log_statement` at its default of `none` while this runs, so the statements are not logged:

```sh
ssh root@db.internal.example.com 'install -d -o postgres -g postgres -m 0700 /run/fvpn-db'
scp /root/fvpn-generated/db-fvpn_* root@db.internal.example.com:/run/fvpn-db/
ssh root@db.internal.example.com 'chown postgres:postgres /run/fvpn-db/db-fvpn_* && runuser -u postgres -- psql -v ON_ERROR_STOP=1 -d fvpn' <<'SQL'
\set pw `cat /run/fvpn-db/db-fvpn_control`
ALTER ROLE fvpn_control PASSWORD :'pw';
\set pw `cat /run/fvpn-db/db-fvpn_worker`
ALTER ROLE fvpn_worker PASSWORD :'pw';
\set pw `cat /run/fvpn-db/db-fvpn_retention`
ALTER ROLE fvpn_retention PASSWORD :'pw';
\set pw `cat /run/fvpn-db/db-fvpn_migrator`
ALTER ROLE fvpn_migrator PASSWORD :'pw';
SQL
ssh root@db.internal.example.com 'rm -rf /run/fvpn-db'
rm -f /root/fvpn-generated/db-fvpn_*
```

Run migrations and the runtime grants from the central host:

```sh
FVPN_DATABASE_URL="$(cat /etc/fvpn/secrets/database-migrator.url)" /usr/local/bin/fvpn-migrate up
FVPN_DATABASE_URL="$(cat /etc/fvpn/secrets/database-migrator.url)" /usr/local/bin/fvpn-migrate grants
```

Read-back:

```sh
FVPN_DATABASE_URL="$(cat /etc/fvpn/secrets/database-migrator.url)" /usr/local/bin/fvpn-migrate status
FVPN_DATABASE_URL="$(sed 's/sslmode=verify-full/sslmode=disable/' /etc/fvpn/secrets/database-migrator.url)" /usr/local/bin/fvpn-migrate status; echo "exit=$?"
```

Every migration is `applied`. The second command must fail with `database connection failed` followed by the reason and a non-zero exit, because `pg_hba.conf` refuses the central host without TLS. After Step 12, check the running services with the first command on the database host. Run the second on the central host to check that neither unit logged the warning.

```sh
runuser -u postgres -- psql -d fvpn -Atc "select a.usename, s.ssl, s.version from pg_stat_activity a join pg_stat_ssl s using (pid) where a.usename in ('fvpn_control','fvpn_worker') group by 1, 2, 3"
journalctl -u fvpn-control.service -u fvpn-worker.service --no-pager | grep -c 'without verified TLS'
```

The first prints `fvpn_control|t|TLSv1.3` and `fvpn_worker|t|TLSv1.3`, and the second prints `0`.

## Step 5. Provision the first backup before enabling timers

This step creates the pgBackRest repository and stanza. It takes the first full backup and proves it restores in isolation. Only after that does it enable the timers. The [backup guide](../ops/backups.md#31-production-schedule-deploybackupsystemd) points here for first-host provisioning. These commands use the product's own scripts and units.

1. Create the writable directories that the units name (`ReadWritePaths` in `deploy/backup/systemd/fvpn-backup-full.service`). Install the repository configuration from Profile A of `deploy/backup/pgbackrest.conf.example`, as in [repository configuration](../ops/backups.md#22-pgbackrest-repository-configuration-deploybackuppgbackrestconfexample). Then install the scripts and units, but do not enable anything yet:

   ```sh
   install -d -o postgres -g postgres -m 0750 /var/log/pgbackrest /var/spool/pgbackrest /var/lib/pgbackrest
   install -d -m 0755 /etc/pgbackrest /usr/local/lib/fvpn/backup
   install -o root -g postgres -m 0640 deploy/backup/pgbackrest.conf.example /etc/pgbackrest/pgbackrest.conf
   install -m 0755 deploy/backup/backup.sh deploy/backup/restore-pitr.sh deploy/backup/verify.sh deploy/backup/repo-copy.py deploy/backup/backup-metrics.py /usr/local/lib/fvpn/backup/
   install -m 0644 deploy/backup/archive-state.sql deploy/backup/post-restore-checklist.sql /usr/local/lib/fvpn/backup/
   cp deploy/backup/systemd/fvpn-backup-*.service deploy/backup/systemd/fvpn-backup-*.timer /etc/systemd/system/
   systemctl daemon-reload
   ```

   Edit `/etc/pgbackrest/pgbackrest.conf` to the chosen object store.

   The commands above need pgBackRest on the host. Install it from the same PostgreSQL apt repository that supplies PostgreSQL 17. The verify image pins pgBackRest 2.60.0 (`deploy/backup/postgres/Dockerfile:8`), so hold the host to the same release. Then the verifier reads the repository with the version that wrote it:

   ```sh
   apt-get install -y --no-install-recommends 'pgbackrest=2.60.0-*'
   apt-mark hold pgbackrest
   pgbackrest version
   ```

   The last command prints `pgBackRest 2.60.0`.

2. **Give the archiver its repository environment.** The [archiving fragment](../ops/backups.md#21-postgresql-17-wal-archiving-fragment-deploybackuppostgresfvpn-archivingconf) pushes each WAL segment with `pgbackrest archive-push`, which needs the repository passphrase and object-store keys. `deploy/backup/systemd/postgresql-archiver-env.conf` is a systemd drop-in that loads `/etc/fvpn/secrets/pgbackrest-repo.env` into the PostgreSQL server, the same file the backup units load. Debian and Ubuntu packages run the server in `postgresql@17-main.service`. With other packages, put the same file in the drop-in directory of the unit that runs the server. Install the drop-in and the fragment, include the fragment's directory, then restart PostgreSQL:

   ```sh
   install -d -m 0755 /etc/systemd/system/postgresql@17-main.service.d /etc/postgresql/conf.d
   install -m 0644 deploy/backup/systemd/postgresql-archiver-env.conf /etc/systemd/system/postgresql@17-main.service.d/50-fvpn-pgbackrest-env.conf
   install -m 0644 deploy/backup/postgres/fvpn-archiving.conf /etc/postgresql/conf.d/50-fvpn-archiving.conf
   grep -qxF "include_dir = '/etc/postgresql/conf.d'" /etc/postgresql/17/main/postgresql.conf ||
     printf "\ninclude_dir = '/etc/postgresql/conf.d'\n" >> /etc/postgresql/17/main/postgresql.conf
   systemctl daemon-reload
   systemctl restart postgresql@17-main.service
   ```

   Read-back:

   ```sh
   systemctl show -p EnvironmentFiles postgresql@17-main.service
   runuser -u postgres -- psql -Atc "select setting, sourcefile from pg_settings where name = 'archive_command'"
   ```

   The first command names `/etc/fvpn/secrets/pgbackrest-repo.env`. The second prints the `pgbackrest` command and `/etc/postgresql/conf.d/50-fvpn-archiving.conf`. PostgreSQL does not start while the environment file is missing, because archiving without it would fail on every WAL segment until `pg_wal` filled the disk. The `check` in the next item proves that a segment reaches the repository.

3. Create the stanza, check archiving, take the first full backup and force a WAL switch. `backup.sh` takes `stanza-create`, `check`, `full`, `diff`, `wal-switch`, `info` and `metrics` (`deploy/backup/backup.sh:9`). `systemd-run` loads the root-only environment file in the same way the units do:

   ```sh
   run_backup() {
     systemd-run --wait --pipe --uid=postgres --gid=postgres \
       -p EnvironmentFile=/etc/fvpn/secrets/pgbackrest-repo.env \
       /usr/local/lib/fvpn/backup/backup.sh --stanza fvpn --db-user postgres --db-name fvpn "$1"
   }
   run_backup stanza-create
   run_backup check
   systemctl start fvpn-backup-full.service
   run_backup wal-switch
   run_backup info
   ```

4. Build the verify image under the name that `verify.sh` uses by default (`deploy/backup/verify.sh:20`), the same way the drill builds it (`tests/backup/drill_integration_test.go:116`). Then run one isolated verification:

   ```sh
   docker build -t fvpn-w4-ops-backups-postgres:17 deploy/backup/postgres
   systemctl start fvpn-backup-verify.service
   journalctl -u fvpn-backup-verify.service -n 80 --no-pager
   ```

5. Only after the verification passes, enable the schedule, and write the metrics file once now rather than at the timer's next quarter hour:

   ```sh
   systemctl enable --now fvpn-backup-full.timer fvpn-backup-diff.timer fvpn-backup-verify.timer fvpn-backup-metrics.timer
   systemctl start fvpn-backup-metrics.service
   cat /var/lib/fvpn-backup-metrics/fvpn-backup.prom
   cat /var/lib/fvpn-backup-metrics/fvpn-backup-verify.prom
   ```

   The metrics timer runs `backup.sh metrics` every 15 minutes and replaces `/var/lib/fvpn-backup-metrics/fvpn-backup.prom` with the repository's backup state (#640). The verification in item 4 wrote `/var/lib/fvpn-backup-metrics/fvpn-backup-verify.prom`, and the daily verify unit replaces it after each PASS with the pass time and the run's measurements (#642). Point the host's node_exporter textfile collector at `/var/lib/fvpn-backup-metrics` and add the alerts in the [backup guide's §5.2](../ops/backups.md#52-last-successful-base-backup-age-pgbackrest-info).

Read-back:

- `systemctl status fvpn-backup-full.service` shows the run succeeded.
- `run_backup info` lists one full backup.
- The verify journal ends with a JSON report whose `status` is `PASS` (`deploy/backup/verify.sh:359`).
- `systemctl list-timers 'fvpn-backup-*'` shows the four timers.
- The metrics file has `fvpn_backup_repository_ok 1`, `fvpn_backup_sets{type="full"} 1` and a `fvpn_backup_last_stop_timestamp_seconds{type="full"}` line. Before the first full backup it has `fvpn_backup_repository_ok 0` and the unit fails, because pgBackRest reports a stanza with no valid backups.
- The verify file has a `fvpn_backup_verify_last_pass_timestamp_seconds` line from the run in item 4, and its `fvpn_backup_verify_local_restore_seconds` is the report's `local_restore_verify_ms` in seconds.

If verification does not pass, leave the timers disabled and fix the repository first. A repository that has never restored is not a backup.

## Step 6. Initialize the central signing vault

Run the staging FileProvider ceremony as the `fvpn` account, as described in [vault initialization](deploy.md#53-initializing-the-central-vault-and-pinning-the-release-public-key). For example, `runuser -u fvpn -- bin/linux_amd64/fvpn-vault-init -config <ceremony.json> -out /var/lib/fvpn/staging-authority`. The output `agent-ca.pem` becomes `agent_ca_file` in Step 10, and `trust.json` becomes the node's trust bundle in Step 15. FileProvider is staging custody only. See [What this walkthrough does not cover](#what-this-walkthrough-does-not-cover).

Read-back: `fvpn-vault inspect -vault /var/lib/fvpn/staging-authority/vault -check-keys` succeeds, and `stat -c '%U %a' /var/lib/fvpn/staging-authority/vault` prints `fvpn 700`.

Once control runs, it exports when each vault key it uses expires on its metrics listener, `127.0.0.1:9091` by default (`apps/control/signingexpiry.go`, #648). `fvpn_control_signing_key_not_after_seconds{purpose}` has one series for each of the six purposes the ceremony created: `desired-state`, `lease`, `recovery`, `ledger-epoch`, `node-ca` and `bootstrap-secret`. The value is that purpose's active key's `not_after` in Unix seconds, for `node-ca` the key named by `nodes.json:ca_key_id`, or `0` when control has no usable key of that purpose or cannot read the vault. Past that time control cannot sign that kind of document, issue node certificates or seal bootstrap secrets, and nodes waiting for a new lease or desired state stop serving. Control rereads the vault every minute, so a rotation shows without a restart. Alert two weeks ahead, the same margin as the operator guide's weekly key check; the expression also fires on `0`:

```text
fvpn_control_signing_key_not_after_seconds - time() < 14 * 86400
```

Read-back on the central host, after Step 12:

```sh
curl -s http://127.0.0.1:9091/metrics | grep '^fvpn_control_signing_key_not_after_seconds'
```

It prints six lines, none of them `0`. `date -u -d @<value>` of each line matches, to the second, the `not_after` that `fvpn-vault inspect` shows for that purpose's active key. A failed read is logged once as `control signing key expiry read failed` with a `reason`.

## Step 7. Issue TLS certificates and plan their renewal

Control uses one certificate for both listeners. It loads the pair at startup (`apps/control/server.go:146`) and rereads both files every minute, so a renewed pair reaches new connections without a restart (`apps/control/certreload.go`). The public listener on `:8443` serves it with TLS 1.3 (`apps/control/server.go:221`). The agent listener on `:9443` serves it too, and it requires a client certificate from a CA in `agent_ca_file` (`apps/control/server.go:401`). Control rereads that bundle every minute as well, so a node CA can be added or dropped without a restart (`apps/control/agenttrust.go`). The listener defaults come from `internal/config/config.go:99`. Browsers never see this certificate, because the HTTPS front terminates their connections. That is why it can come from the operator's server CA instead of a public CA. This walkthrough uses three certificates:

| Certificate | Covers | Issued by | Renewal |
|---|---|---|---|
| Front | `vpn.example.com`, `netbird.example.com` | A public CA chosen by the operator | Replace the files, then reload the front (`systemctl reload nginx`) |
| Control | `control.example.com` | Operator server CA | Replace `/etc/fvpn/certs/control.crt` and `control.key` with the `install` commands below. Control rereads both files every minute and serves the new pair to new connections; no restart is needed |
| Node client | One node incarnation | Vault `node-ca` | Automatic. The node agent renews over mTLS (`POST /agent/certificates/renew`, `contracts/openapi.yaml`) once a third of the certificate's lifetime is left, never later than five minutes before expiry (`certRenewLead` in `node/agent/engine.go`, #628). `renew_lead_seconds` in `agent.json` is the serving lease's renewal lead, not this one. Lifetimes come from `certificate_seconds` and `renewal_overlap_seconds` ([`nodes.json`](deploy.md#63-etcfvpnnodesjson-nodes_config_file)) |

Install the control pair readable by the service: `install -o root -g fvpn -m 0640 <issued.crt> /etc/fvpn/certs/control.crt` and `install -o root -g fvpn -m 0640 <issued.key> /etc/fvpn/certs/control.key`. Install the issuing CA as `/etc/fvpn/certs/server-ca.pem`, mode `0644`. The front uses it to verify control, and nodes receive it as `--server-ca`.

Keep the control certificate's issuer stable. Nodes pin `/etc/vpn-node/ca.pem` from `--server-ca`. To change the issuer, first deliver a bundle that holds both the old and the new CA by running the installer again with that bundle and the other Step 15 flags, `--enroll-url` included. A same-release rerun rewrites the server CA ([installer reporting inputs](../node/install.md#authenticated-updater-reporting-f10-02-136-13103)). The rerun keeps the node's `dns` object from Step 16. Only then switch the control certificate. Node CA rotation is covered in [key rotation and restore](../pki/rotation.md#key-rotation-and-restore-runbook).

Read-back, after Step 12:

```sh
openssl s_client -connect control.example.com:8443 -servername control.example.com -CAfile /etc/fvpn/certs/server-ca.pem -verify_return_error </dev/null 2>/dev/null | openssl x509 -noout -subject -enddate
```

The subject and expiry match the certificate you installed. With `-verify_return_error` the handshake fails, and nothing is printed, if the chain does not verify against the server CA.

Control exports its own expiry dates on its metrics listener, `127.0.0.1:9091` by default (`apps/control/certexpiry.go`). `fvpn_control_tls_certificate_not_after_seconds{certificate="server"}` is the earliest expiry in the chain that both listeners serve. `{certificate="agent_ca"}` is the earliest expiry in `agent_ca_file`. Both are Unix seconds. The `server` value changes when control takes a renewed pair, within a minute of the files changing, and the `agent_ca` value changes when control takes a changed `agent_ca_file`, also within a minute. Until both files hold a matching pair whose certificate is valid now, control keeps serving the old pair and logs `control TLS certificate reload failed` with a `reason`, once for each refusal. A bundle control refuses, such as one with no CA valid now, leaves the working bundle in place and is logged once as `control agent CA reload failed` with a `reason`. Have the monitoring system that scrapes this listener alert three weeks ahead:

```text
fvpn_control_tls_certificate_not_after_seconds - time() < 21 * 86400
```

Read-back on the central host:

```sh
curl -s http://127.0.0.1:9091/metrics | grep '^fvpn_control_tls_certificate_not_after_seconds'
```

Both lines are present. `date -u -d @<value>` of the `server` line matches the `-enddate` above. After a renewal, wait a minute and run both read-backs again: the `server` line and `-enddate` show the new expiry, and `journalctl -u fvpn-control.service --since -10min | grep 'TLS certificate reload'` shows `control TLS certificate reloaded`. After changing `agent_ca_file`, wait a minute: the `agent_ca` line shows the earliest expiry in the new bundle, and `journalctl -u fvpn-control.service --since -10min | grep 'agent CA reload'` shows `control agent CA reloaded`. When the `agent_ca` value is the one close to expiry, the node CA is rolled over rather than renewed in place: follow the [node CA rollover](../pki/rotation.md#node-ca-rollover) (#624, #625).

Control can also check the certificate that members see. With `public_origin_tls_check_seconds` set in `control.json` (Step 10), control connects to the `public_origin` host at startup and then on that interval. It makes a TLS handshake the way a browser does, sends no request, and verifies the served chain against the central host's system trust store for that host name (`apps/control/frontcheck.go`). `fvpn_control_public_origin_tls_not_after_seconds{host="vpn.example.com"}` is the earliest expiry in the chain the front presented: the verified chain without its trust anchor, or every certificate served when verification fails, so an expired certificate still shows its date. It keeps its value from the last check that received a chain. `fvpn_control_public_origin_tls_check_success{host="vpn.example.com"}` is `1` when the last handshake verified, and `0` when it failed or could not connect. Each failure is logged as `public origin TLS check failed` with a fixed `reason` (`connect`, `timeout`, `expired`, `hostname`, `unknown_authority`, `verification` or `handshake`), never the TLS error text, and a failed check never stops control. Control reads the system trust store once, at startup, so restart it after changing that store. Members' NetBird apps connect to the host of `netbird_url` in `members.json` (`netbird.example.com`), so with the same setting control checks that host the same way, on the same interval, and exports `fvpn_control_netbird_tls_not_after_seconds{host="netbird.example.com"}` and `fvpn_control_netbird_tls_check_success{host="netbird.example.com"}`. Its failures are logged as `NetBird management TLS check failed` with the same reasons. When `netbird_url` names the same host and port as `public_origin`, the front check already covers it and no second check runs (#616). Members sign in at the host of `oidc_issuer` (`id.example.com`), so control checks that host the same way too and exports `fvpn_control_oidc_issuer_tls_not_after_seconds{host="id.example.com"}` and `fvpn_control_oidc_issuer_tls_check_success{host="id.example.com"}`. Its failures are logged as `identity provider TLS check failed` with the same reasons. When `oidc_issuer` names the same host and port as `public_origin` or `netbird_url`, as with an issuer NetBird embeds, that check already covers it, no third check runs and these two gauges are not exported (#631). The front check and `public_origin` require an ASCII host. An empty explicit port, as in `https://vpn.example.com:`, uses port 443. Alert on all six gauges.

```text
fvpn_control_public_origin_tls_not_after_seconds - time() < 21 * 86400
fvpn_control_public_origin_tls_check_success == 0
fvpn_control_netbird_tls_not_after_seconds - time() < 21 * 86400
fvpn_control_netbird_tls_check_success == 0
fvpn_control_oidc_issuer_tls_not_after_seconds - time() < 21 * 86400
fvpn_control_oidc_issuer_tls_check_success == 0
```

Read-back on the central host, after Step 12 and with the front serving the Step 11 site:

```sh
curl -s http://127.0.0.1:9091/metrics | grep -E '^fvpn_control_(public_origin|netbird|oidc_issuer)_tls_'
```

Both lines are present with `host="vpn.example.com"`, and the success line reads `1`. If the first check ran before the front or its DNS record was ready, the success line reads `0` until the next interval; restart control to check again at once. `date -u -d @<value>` of the expiry line matches the front's certificate, unless an intermediate in its chain expires sooner:

```sh
openssl s_client -connect vpn.example.com:443 -servername vpn.example.com </dev/null 2>/dev/null | openssl x509 -noout -enddate
```

The central host must resolve `vpn.example.com` to the front, and its system trust store must hold the front's CA, which a certificate from a public CA meets.

## Step 8. Install NetBird CE

Install NetBird `0.82.0`, write its configuration and create the service-user token, as in [NetBird CE](deploy.md#42-netbird-ce-0820-management-signal-relay-stun-71-72-docsnetbirdversionsmd). Store the token as `/etc/fvpn/secrets/netbird.token` with the Step 3 modes. Its management API URL ends in `/api`, which both `nodes.json` and `members.json` require (`internal/config/nodes.go:71`, `internal/config/members.go:61`).

NetBird starts with a built-in `Default` policy that lets every peer reach every other peer. Step 12 removes it with `fvpn-netbird-bootstrap`, before the worker starts, because the tool reads the central configuration from Step 10. The DNS policies and the nameserver group come in Step 16, because they need the paid groups from Step 13 and the resolver peer.

## Step 9. Set up the payment provider in test mode

Use `live_mode: false` only in an isolated test deployment with its own database, provider accounts, vault, state and keys. Live Stripe payments and real provider sign-in with MFA still need field testing.

The runtime accepts only `provider: "stripe"` and an explicit `live_mode` (`internal/config/members.go:65`). It drops any event whose `livemode` differs from `live_mode` (`internal/billing/stripe.go:197`).

1. In the Stripe dashboard, in test mode, create the product and recurring price that the plan sells. The price id goes into `price_ids`, and the plan you activate in Step 13 names it as `provider_price_ref` with the same amount, currency and interval.
2. Create a test-mode API key, and store it as `/etc/fvpn/secrets/stripe.key` (Step 3). The runtime calls Checkout Sessions, Billing Portal Sessions, Subscriptions, Invoices, Invoice Payments and Refunds (`internal/billing/stripe.go:251`, `:297`, `:322`, `:416`, `:439`, `:473`). `fvpn-billing-inventory` uses the same key and also reads Events and Prices (`internal/billing/events.go:62`, `internal/billing/prices.go:58`). Give a restricted key exactly those permissions; Events and Prices need read access only.
3. Create a test-mode webhook endpoint at `https://vpn.example.com/api/v1/webhooks/stripe`. This is the contract path `/webhooks/{provider}` under the server base `/api/v1` (`contracts/openapi.yaml`). Set its API version to `2026-09-30.endive`. Relevant events with any other version are rejected (`internal/billing/stripe.go:23`, `:207`). Subscribe to:
   - the `customer.subscription.*` events;
   - the `invoice.*` events;
   - `checkout.session.completed`;
   - `charge.refunded`.
   
   These are the events the runtime acts on (`internal/billing/stripe.go:202`). Store the signing secret as `/etc/fvpn/secrets/stripe-webhook-current.secret`. Signatures older or newer than five minutes fail (`internal/billing/stripe.go:171`). Keep the central clock synchronized.
4. Set `return_urls` to `["https://vpn.example.com/member/billing"]`. Use 1–16 URLs beginning with lowercase `https://`, each at most 2,048 bytes. This example uses the portal's billing route (`apps/portal/src/App.tsx:68`).

In Step 10 both services read each `price_ids` entry with the key in `api_key_file`. Check for a refused or wrong-mode key, an unreachable provider, a missing or archived price, or a one-time or metered price. The checks identify affected plans without printing the key. `fvpn-billing-inventory` checks the key and webhook secret files first and describes failed Stripe requests with their HTTP status when available.

After testing the complete payment flow in isolation, the operator can provision a separate live deployment with fresh production storage and credentials. Start it with `live_mode: true`, its own price IDs and a live webhook endpoint with its own signing secret. For later key and secret rotation, see [rotating webhook secrets and vault keys](operator-guide.md#83-rotating-stripe-webhook-secrets-and-billing-vault-keys-membersjson).

Read-back, after Step 12:

- Send a test event from the Stripe dashboard. The dashboard shows a `2xx` response.
- A member checkout with a Stripe test card returns to `/member/billing`.

## Step 10. Write the central configuration files

From a verified Linux server archive, install the six JSON files in `server/examples/` under `/etc/fvpn/`. The [control](../control/config.example.json), [member](../members/config.example.json), [DNS](../dns/config.example.json) and [usage](../usage/usage-config.example.json) examples need your own paths and values. The other two files reproduce deployment §§6.3 and 6.5. Use absolute paths inside the JSON so the operator tools also work outside the units’ working directory.

Write `/etc/fvpn/control.json`, `/etc/fvpn/members.json`, `/etc/fvpn/nodes.json`, `/etc/fvpn/dns.json`, the policies file and `/etc/fvpn/usage.json` from [central configuration](deploy.md#6-central-configuration-files-d-026-d-045). Own them `root:fvpn` with mode `0640`. For this topology:

- **`control.json`.**
  - `public_origin` is `https://vpn.example.com`, an HTTPS origin with no path (`internal/config/config.go:221`).
  - `trusted_proxies` is `["127.0.0.1/32"]`, because the front connects from loopback. Prefixes shorter than `/8` for IPv4 are refused (`internal/config/proxies.go:13`).
  - `tls_certificate_file` and `tls_key_file` point at the Step 7 pair.
  - `agent_ca_file` points at the vault's `agent-ca.pem`.
  - `oidc_secret_file` points at its Step 3 file.
  - `public_origin_tls_check_seconds` is `3600`, so control checks the certificates of the front, the NetBird management host and the identity provider every hour (Step 7). It accepts 300 to 86400; leaving it out turns the check off (`internal/config/config.go:209`).
  - Leave `migrate_on_start` false.
- **The policies file.** Launch with `"fup_mode": "shadow"`, so fair use is measured but no fair-use cap reaches members until the thresholds are calibrated ([calibration](calibration.md#22-calibrating-fair-use-thresholds-from-shadow-mode-114-fup04)).
- **`members.json`.** Keep `live_mode: false` and all test credentials in the separate test deployment from Step 9. Use the test price id, the Step 9 files and `vault_key_files` pointing at the Step 3 vault key. Set `support_email` to the address members write to for help; the member web protection page names it, and the member Getting Started page shows the scheme and host of `netbird_url`, including the port if set, as the server address members enter in the NetBird app (`internal/config/members.go:101`).
- **`nodes.json`.**
  - Keep the file within 65,537 bytes including whitespace. Set `installer_seconds` and `preinstalled_seconds` to 60–2,592,000. See [file limits for the other settings and PostgreSQL](../control/COMPOSITION.md#lifecycle-and-responsibilities).
  - `release_origins` is `["https://releases.example.com"]`.
  - `dns_resolver_ipv4` is `["<central-overlay-ip>"]`, the central host's NetBird address from Step 16. At least one resolver address is required (`internal/config/nodes.go:74`). If it is not known yet, finish Step 16's NetBird peer part first.

Read-back: `runuser -u fvpn -- cat /etc/fvpn/control.json >/dev/null` succeeds. On the guided path, Step 12 runs the checks for you. On the manual path, with both units stopped, run [the four checks in deployment §7.2](deploy.md#72-starting-fvpn-control-and-fvpn-worker-under-systemd) under the service account with each unit’s environment. `-check-config` checks the files and settings offline. `-check-connections` repeats that check, tests the database connection if the settings pass and reads Stripe prices. Control also reads OIDC discovery. On an issuer mismatch the check says `the discovery document issuer must match oidc_issuer exactly, trailing slash included` without repeating either value.

The worker reads the NetBird group list once per distinct combination of `netbird_url`, `netbird_deployment`, `netbird_token_file` and effective timeout. The timeout is the shorter of `worker_job_seconds` and the adapter timeout (10 seconds for members, `fetch_seconds` for nodes). The worker also checks each active threat feed without saving it and sends one `HEAD` to the root of each distinct release origin within `fetch_seconds`. Check that each host resolves to public addresses, answers and serves a certificate the worker trusts. Check each `release storage` result before Step 13. The worker omits unsafe host names. An empty explicit port uses port 443. For an international host the worker displays the ASCII form and sends the request using the configured host. A failed verification requires signing again under a new release ID.

Each service then opens its listening addresses together and closes them. A failed check exits 1. Read the count even when the service can start. Provider failures can prevent checkout, billing, NetBird changes or feed refreshes. Check actual client reachability, NetBird writes and individual release files separately.

## Step 11. Serve the portal behind the HTTPS front

Control does not serve portal files. Its public listener answers only `/healthz`, `/readyz`, `/api/v1/*` and the `/auth/*` browser routes, and every response carries `Cache-Control: no-store` (`apps/control/server.go:177`, `internal/httpapi/middleware.go:184`). The portal calls the API at the relative base `/api/v1` (`apps/portal/src/api/client.ts:70`). So one HTTPS front must serve both the static files and the API on the same origin.

**Operator procedure: front and SPA fallback.** Build the portal on the build workstation as in [building portal assets](deploy.md#71-building-central-binaries-and-portal-assets). `apps/portal/vite.config.ts` sets no output directory, so Vite writes to its default, `apps/portal/dist`. Copy that directory's contents to `/srv/fvpn-portal`. Include the manifest, favicon and generated home-screen icons. Copy [portal-headers.conf](../../apps/portal/nginx/portal-headers.conf) to `/etc/nginx/snippets/fvpn-portal-headers.conf` and [portal-site.conf](../../apps/portal/nginx/portal-site.conf) to `/etc/nginx/conf.d/portal-site.conf`. Replace the example hosts and certificate paths and load the site on the HTTPS front.

For the release archive, copy the contents of `server/portal/` and use both nginx files in `server/examples/` at the same paths. The site file is reproduced here for comparison.

```nginx
# The HTTPS front for the portal and control's public routes, for
# /etc/nginx/conf.d/. Replace vpn.example.com, control.example.com and the
# certificate paths with the deployment's own, copy the built portal (the
# contents of apps/portal/dist) to /srv/fvpn-portal, and copy
# portal-headers.conf to /etc/nginx/snippets/fvpn-portal-headers.conf.
#
# Control does not serve portal files and sends its own headers on its routes,
# so only the locations that serve portal files include the portal headers.
# Logs carry no addresses and no query strings.
log_format fvpn_safe '$server_name $request_method $status $upstream_status';
server {
    listen 443 ssl;
    server_name vpn.example.com;
    ssl_certificate     /etc/fvpn/front/vpn.example.com.fullchain.pem;
    ssl_certificate_key /etc/fvpn/front/vpn.example.com.key.pem;
    # Upstream errors can include the client address and the entire request
    # line, including sign-in codes. Discard this server's error diagnostics.
    # You lose connection and TLS failure details. Monitor the sanitized access
    # log below for the response status and upstream status (for example, 502).
    error_log /dev/null;
    access_log /var/log/nginx/fvpn-portal.log fvpn_safe;
    root /srv/fvpn-portal;
    index index.html;
    # At or above max_webhook_bytes in members.json: Stripe webhooks arrive here.
    client_max_body_size 4m;

    location ~ ^/(api/|auth/|readyz$|healthz$) {
        proxy_pass https://127.0.0.1:8443;
        proxy_ssl_trusted_certificate /etc/fvpn/certs/server-ca.pem;
        proxy_ssl_verify on;
        proxy_ssl_name control.example.com;
        proxy_ssl_server_name on;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    # Each release names its built files anew, so a browser asks for the page
    # again every time and gets the current release's file names.
    location = /index.html {
        include /etc/nginx/snippets/fvpn-portal-headers.conf;
        add_header Cache-Control "no-cache" always;
        try_files /index.html =404;
    }

    # A named built file never changes, so a browser may keep it. A file that
    # is not there is an error, never the page: an open page from an older
    # release then fails plainly instead of running HTML as a script. The
    # keep line has no `always`, so nginx adds it only to a file it served
    # and never to that error.
    location /assets/ {
        include /etc/nginx/snippets/fvpn-portal-headers.conf;
        add_header Cache-Control "public, max-age=31536000, immutable";
        try_files $uri =404;
    }

    # Every other path is a portal page; the router in index.html draws it.
    location / {
        include /etc/nginx/snippets/fvpn-portal-headers.conf;
        add_header Cache-Control "no-cache" always;
        try_files $uri $uri/ /index.html;
    }
}
```

Keep `include /etc/nginx/snippets/fvpn-portal-headers.conf;` inside each of `location = /index.html`, `location /assets/` and `location /`. The page and fallback use `no-cache`. Built assets that exist get `public, max-age=31536000, immutable`. Each location sets its own cache headers, so moving the include to server level loses the browser protections. Control sends its own headers on proxied routes. The front logs no query strings. The lab front in `deploy/devstack/nginx.conf` does not supply these portal headers.

Keep `client_max_body_size` at or above `max_webhook_bytes` in `members.json`. The Stripe webhook arrives through this front. Port `8443` must be reachable from the front and, while a node enrolls in Step 15, from the exit host's public address.

Read-back, after Step 12:

```sh
curl -fsS https://vpn.example.com/healthz
curl -fsS https://vpn.example.com/member/billing | grep -c 'id="root"'
curl -sS -o /dev/null -w '%{http_code}\n' https://vpn.example.com/api/v1/not-a-route
curl -sI https://vpn.example.com/member/billing | grep -ci "frame-ancestors 'none'"
curl -sI https://vpn.example.com/member/billing | grep -i '^cache-control'
curl -s -o /dev/null -w '%{http_code}\n' https://vpn.example.com/assets/not-there.js
```

Expect `ok`, then `1` (the SPA fallback served `index.html`), then `404` from control. The last three checks should give `1`, a `Cache-Control` header with `no-cache` and `404`. A missing built asset must never return the application page.

## Step 12. Enable, start and read back the central units

Choose one startup path. After either one, continue with the [shared checks](#checks-after-either-startup-path).

### Guided first start (TEST ONLY)

Work as root in the verified `server/` directory with Python 3.10+, curl, runuser and systemd. Use a dedicated, isolated Linux test deployment, a fresh migrated database with grants, test providers and separate keys. Keep public access closed. There must be no members or queued exit changes. Starting the worker can process jobs.

- Use the unprivileged `fvpn` user and group, the Step 10 paths and both unmodified packaged units under `/etc/systemd/system/`. No drop-ins. Check manager and process overrides privately, especially `FVPN_*`, `PG*`, `SSL_CERT_*` and proxy settings. Do not copy environment contents into diagnostics.
- Use unique lowercase JSON keys in `control.json` and `policies.json`. Set `migrate_on_start` and billing `live_mode` to false. Point `policies_config_file` at `/etc/fvpn/policies.json` with `fup_mode` set to `shadow`. Use the packaged role DSN files. Control must answer on loopback port 8443, with control and worker metrics on `127.0.0.1` ports 9091 and 9092 respectively.
- Replace `control.example.com` with the control certificate DNS name alone. The helper verifies TLS on loopback with `/etc/fvpn/certs/server-ca.pem`. For a different test CA, add `--ca-file` with its absolute path to preflight, apply and status. Keep files unchanged throughout. Run one preflight or apply at a time. If another is running, let it finish.

```sh
python3 -I activate.py dry-run
/usr/local/bin/fvpn-control -version
/usr/local/bin/fvpn-worker -version
systemctl daemon-reload
python3 -I activate.py preflight --control-host control.example.com
```

`dry-run` only prints the plan. Match both installed builds to the verified archive. Preflight runs both `-check-config` checks as `fvpn` and requires test billing. For stopped units it runs `-check-connections`, contacting dependencies and temporarily binding ports. For a running unit it probes readiness and shadow mode instead. It changes no unit. Stop on any error.

The helper needs access to each running process’s executable and environment under `/proc`. With `Type=simple`, systemd can report a start before the service binary runs. Immediately after its own start request, the helper allows up to two seconds for the systemd launcher to switch to the installed binary with the same PID and invocation ID. A change of process or an unverified environment stops activation. Investigate locally without copying environment contents into a report.

Confirm that the configured NetBird deployment is the dedicated test instance. Remove its default policy and check the result yourself.

```sh
(cd /etc/fvpn && runuser -u fvpn -- /usr/bin/env -i FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url /usr/local/bin/fvpn-netbird-bootstrap -config /etc/fvpn/control.json remove-default-policy)
```

Require `{"status":"done","step":"remove-default-policy"}`. Read the NetBird policy list again and verify no source or destination uses `All`. The flag below signals your confirmation. The helper does not remove or inspect those policies. Only after both prerequisites are true, run each command and check its exit status.

```sh
python3 -I activate.py apply --control-host control.example.com --confirm-test-only --default-policy-removed
python3 -I activate.py status --control-host control.example.com
```

`apply` repeats preflight, starts only missing services and verifies control before starting the worker. Both `/readyz` responses must be HTTP 200. Control must return `ready` followed by a newline. The worker must return an empty body. HTTP 202 is pending. The helper rechecks both services and their shadow metrics before enabling any units that are still disabled at boot. `status` only observes. Require both services to be active, ready, in shadow mode and enabled. This does not verify the HTTPS front or authorize an exit.

**Resume after a failure.** A unit may still be running. Keep access closed, let any pending job settle and run `status`. Inspect the affected journal privately. For a failed unit, fix the cause before using `systemctl reset-failed` on that unit. If the worker is running alone, stop it and investigate. If settings changed or are uncertain, stop worker then control, correct the inputs and repeat preflight. Recheck the two confirmations and repeat `apply` and `status`. The helper never stops or restarts services. Skip the manual start below.

首次啟動引導僅供隔離測試。先用 `dry-run` 查看計畫，再執行 `preflight`。確認是專用的測試環境，且沒有會員或待處理的出口變更。請自行移除 NetBird 的預設政策並讀回清單，確認沒有政策使用 `All`，才可執行 `apply`。中斷時用 `status` 查看狀態。若設定有變或無法確認，先停 Worker 再停 Control，修正後重做預檢。確認條件仍成立後重跑 `apply` 與 `status`。兩個服務皆就緒後仍須完成後續檢查，出口須由管理員另行上架。

### Manual first start

First remove NetBird's `Default` policy. `fvpn-netbird-bootstrap` reads NetBird's URL, deployment and token from the nodes configuration that `control.json` names. It takes the adapters' lock in the control database, so it never races the worker (`internal/netbird/cmd/fvpn-netbird-bootstrap/main.go`). Run it as the service account, which can read those files:

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-netbird-bootstrap -config /etc/fvpn/control.json remove-default-policy
```

It prints `{"status":"done","step":"remove-default-policy"}`, and a rerun prints the same. It refuses, and deletes nothing, when a policy other than `Default` uses the `All` group (`internal/netbird/operations.go:478`). Afterwards the NetBird policy list has no policy whose source or destination is `All`.

A settings failure names the flag or setting and the reason without disclosing the configured path or value. A database failure as `fvpn_control` gives the reason without the database address. For `remove-default-policy` it leaves NetBird unchanged and the same command can run again.

Install the two [service units](deploy.md#72-starting-fvpn-control-and-fvpn-worker-under-systemd) from Step 2’s verified directory. If you already installed them from the server archive, skip the first line below. Check the builds, start control first, check it, and only then start the worker.

```sh
install -o root -g root -m 0644 fvpn-control.service fvpn-worker.service /etc/systemd/system/
/usr/local/bin/fvpn-control -version
/usr/local/bin/fvpn-worker -version
systemctl daemon-reload
systemctl enable --now fvpn-control.service
systemctl is-active fvpn-control.service
journalctl -u fvpn-control.service -n 50 --no-pager
curl -fsS --cacert /etc/fvpn/certs/server-ca.pem https://control.example.com:8443/readyz
systemctl enable --now fvpn-control.service fvpn-worker.service
systemctl is-active fvpn-worker.service
curl -fsS http://127.0.0.1:9092/readyz
curl -s http://127.0.0.1:9091/metrics | grep '^fvpn_fup_mode_override.* 1$'
curl -s http://127.0.0.1:9092/metrics | grep '^fvpn_fup_mode_override.* 1$'
```

### Checks after either startup path

Match the `build` field in each `effective configuration` record to its version line. If `listening address unusable` appears, check the address and port in the named setting, including whether another service holds the port. The worker opens its metrics listener before starting jobs.

`/readyz` on control pings the database (`apps/control/server.go:192`). The worker serves `/metrics`, `/healthz` and `/readyz` on its metrics address (`apps/worker/worker.go:1107`), which the unit sets to `127.0.0.1:9092`. On the guided path, also run the two metrics commands from the manual block to inspect the individual values. The two `grep` lines read back the fair-use mode each running engine loaded from the policies file (`internal/fup/metrics.go`). Control prints two lines, for `engine="policies"` and `engine="usage"`, and the worker prints one, for `engine="policies"`. Each must show `mode="shadow"`. Both services also log `fair-use mode override loaded` at startup. Editing the policies file does not change a running engine, so after any change restart both units and read these lines again. The agent listener must refuse a client without a certificate:

```sh
curl -sS --cacert /etc/fvpn/certs/server-ca.pem https://control.example.com:9443/healthz; echo "exit=$?"
```

Expect a TLS handshake failure and a non-zero exit. Both units show `active`, and readiness through the front works as in Step 11.

**Worker hold.** To keep the worker from processing queued work while you check the system, hold it before the combined enable command above. The hold lives in the database, so a worker that starts or restarts while it is set claims nothing until you release it ([worker hold](../usage/WIRING.md#worker-hold)). Set it first:

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-usage-admin -config /etc/fvpn/control.json hold-worker --actor <admin-uuid> --reason "first start, checking read-backs"
```

Once the worker runs, `curl -s http://127.0.0.1:9092/metrics | grep '^fvpn_worker_held 1$'` prints the line, and the worker journal shows `worker held` once. When the read-backs pass, [verify the owner and time of the hold](../usage/WIRING.md#worker-hold). Leave a newer hold in place. Once the owner confirms release, run

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-usage-admin -config /etc/fvpn/control.json release-worker --actor <admin-uuid> --reason "read-backs passed"
curl -s http://127.0.0.1:9092/metrics | grep '^fvpn_worker_held 0$'
```

Each command prints the hold as JSON. Setting or clearing a hold writes an audit event. Releasing an already cleared hold writes none. The worker reads the change on its next poll, so wait a few seconds before the last `grep`. On a first deployment the hold is optional, because starting control first and checking it before the worker already orders the units. A host firewall that keeps the public ports closed until these read-backs pass is still an **operator procedure**. After a restore, set the hold before the worker starts ([post-restore Step 6](../ops/backups.md#step-6-start-fvpn-control--trigger-node-archive-replay-173-steps-49)).

**Outbox backlog.** Changes reach NetBird, the nodes and billing as outbox events that the worker delivers. The worker reads how many undelivered events are due now and how long the oldest of them has been due, at most every 15 seconds, or every `worker_poll_seconds` when that is longer (#636):

```sh
curl -s http://127.0.0.1:9092/metrics | grep -E '^fvpn_worker_outbox_(due|oldest_due_seconds|backlog_read_age_seconds) '
```

All three lines print. Once the worker runs with the hold released, the oldest due age stays at a few seconds at most on an idle system; while the hold is set it grows, because nothing is claimed. Every worker exports the same fleet-wide due count and oldest due age, so alert on their largest value across workers. Alert when the oldest due event has waited more than five minutes while the hold is clear, and when no worker exports the gauge, which also happens while the read fails:

```text
max(fvpn_worker_outbox_oldest_due_seconds) > 300 unless max(fvpn_worker_held) == 1
absent(fvpn_worker_outbox_due)
```

A failed read is logged once as `OUTBOX_BACKLOG_READ_FAILED`. During a restore's recovery modes the worker claims only recovery work, so other events wait and the first alert fires until `complete-recovery`; silence it for the recovery, or leave the recovery out with the usage ledger mode below.

`fvpn_worker_outbox_backlog_read_age_seconds` is each worker's own time since it last read the backlog successfully, or since it started (#644). It stays below about a minute with the default poll and job times, keeps growing while the read fails, and keeps growing when every claim loop is stuck in a job and the two gauges above keep their last values. The read continues while the hold is set and during recovery. Alert for each worker when it has not read its backlog for five minutes. The five minutes leave room for the default times; when `worker_poll_seconds` or `worker_job_seconds` is set higher, raise the threshold by their sum:

```text
fvpn_worker_outbox_backlog_read_age_seconds > 300
```

**WAL archiving.** Right after the backlog, the worker reads the database server's WAL archiver under its own 5 second timeout (#638):

```sh
curl -s http://127.0.0.1:9092/metrics | grep -E '^fvpn_worker_wal_'
```

With the archiving fragment from Step 5 in place, `fvpn_worker_wal_archiving` reads `1`, and Step 5's first backup archived a segment, so `fvpn_worker_wal_last_archived_age_seconds` prints too. With `archive_timeout = 300s` the age stays under about five minutes plus the time a push takes. The age grows by the worker's own clock between reads, so it keeps rising if the worker stops reading. Alert on the [backup guide's §5.1](../ops/backups.md#5-monitoring--alerting-signals-165-172) warning and critical thresholds, on a failed last push, and on a missing age, which also covers archiving turned off and a failed read:

```text
max(fvpn_worker_wal_last_archived_age_seconds) > 360
max(fvpn_worker_wal_last_archived_age_seconds) > 600
max(fvpn_worker_wal_archive_failing) == 1
absent(fvpn_worker_wal_last_archived_age_seconds)
```

A failed read is logged once as `WAL_ARCHIVER_READ_FAILED`. These gauges describe the server's archiver, not the repository: `backup.sh info` in the backup guide's §5.2 still shows whether the WAL reached it.

**Retention purge.** `fvpn-retention-purge` calls the database's `purge_retained` once for each of its four targets: raw usage payloads, usage rollups, audit events and closed members (`internal/db/cmd/fvpn-retention-purge/main.go`). It takes each period from the usage configuration that `control.json` names and cuts at the UTC midnight at or before that age. The database refuses a cutoff newer than its own `retention_config` minimum, which is 35 days, 13 months, 180 days and 30 days by default. It deletes only payloads that clean rollups cover. For a member closed before the cutoff it deletes nothing: it clears the email, display name, admin notes, suspension reason and device names, signs out the member's browser sessions and marks the member cleared, and it keeps the member's id, status, closure date, sign-in binding and billing records. It records one `retention.purge` audit row for each target. So each period in `usage.json` must be at least the matching database value; `closed_member_retention_days` is optional and defaults to 30. Service logs are not purged. First print the cutoffs without connecting to the database:

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-retention-purge -config /etc/fvpn/control.json -dry-run
```

It prints one JSON line for each of the four targets, with its setting, its cutoff and `"dry_run":true`. Then install the units from the directory copied in Step 2, run the purge once and enable the daily timer:

```sh
cd <copied-dist-directory>
install -o root -g root -m 0644 fvpn-retention-purge.service fvpn-retention-purge.timer /etc/systemd/system/
systemctl daemon-reload
systemctl start fvpn-retention-purge.service
journalctl -u fvpn-retention-purge.service -n 5 --no-pager
systemctl enable --now fvpn-retention-purge.timer
systemctl list-timers fvpn-retention-purge.timer --no-pager
```

The service runs as `fvpn` with the `fvpn_retention` DSN, and `systemctl start` returns once the purge has finished. The journal shows three lines with `deleted_rows`, a `closed_members` line with `cleared_members`, and no `error`; each count is `0` on a new database. When `usage.json` asks for less than the database keeps, that target's line has an `error` naming the setting to raise, the other targets still run, and the unit fails, so `systemctl --failed` lists it. The timer starts the purge at 04:30 UTC with up to 15 minutes' delay, after the nightly backup and its verification, and catches up on a missed run after boot.

Each failed target says why, what was purged and what to check. The final error counts failed targets out of four. For an unconfirmed commit look up that target’s `retention.purge` audit row. A repeat run is safe. On the database host, read back the audit trail:

```sh
runuser -u postgres -- psql -d fvpn -Atc "select after_diff->>'table', after_diff->>'deleted_rows' from audit_events where action='retention.purge' order by occurred_at desc limit 4"
```

It prints `closed_members`, `audit_events`, `usage_rollups` and `usage_event_payloads`, each with the count that the journal showed; for `closed_members` the audit's `deleted_rows` is the number of members cleared.

On the central host, the worker reads when the newest successful purge of each target started from the same audit rows, right after the WAL archiver (#646). Allow 15 seconds after the run for its next read:

```sh
curl -s http://127.0.0.1:9092/metrics | grep '^fvpn_worker_retention_purge_last_timestamp_seconds'
```

It prints four lines, one for each target, each with the Unix time at which the run above started that target's purge. A target with no successful purge in the audit history reads `0`. The value is the same on every worker and stays where it is between the daily runs, so alert on how long ago it was. Alert when a target has not purged successfully for 26 hours, which leaves room for the timer's 04:30 UTC start and its delay of up to 15 minutes, and when no worker exports the gauge, which also happens while the read fails:

```text
time() - max by (target) (fvpn_worker_retention_purge_last_timestamp_seconds) > 93600
absent(fvpn_worker_retention_purge_last_timestamp_seconds)
```

A failed read is logged once as `RETENTION_PURGE_READ_FAILED`. A target that keeps failing, for example because `usage.json` asks for less than the database keeps, fires the first alert 26 hours after its last success. After a restore the value is the newest purge that the restored history holds, until the purge that the [backup guide](../ops/backups.md#32-retention--post-restore-data-minimization-164-172) runs before the cluster returns to service.

**Operations that need attention.** Right after the retention purges, the worker reads the operations that are `pending`, `running`, `failed` or `partially_succeeded` (#652):

```sh
curl -s http://127.0.0.1:9092/metrics | grep -E '^fvpn_worker_operations(_oldest_update_seconds|_last_update_timestamp_seconds)?[{]'
```

It prints twelve lines, three for each status. `fvpn_worker_operations` is the count in the status, `fvpn_worker_operations_oldest_update_seconds` how long ago the operation that changed least recently last changed, and `fvpn_worker_operations_last_update_timestamp_seconds` the Unix time at which the one that changed most recently last changed; a status with no operation reads `0` on all three. The values are the same on every worker. A failed or partially succeeded operation stays in its status until it is retried, so its count does not return to `0` by itself. Alert when an operation failed or partially succeeded in the last day, when an operation has been `pending` or `running` for an hour without a change, and when no worker exports the gauges, which also happens while the read fails:

```text
time() - max by (status) (fvpn_worker_operations_last_update_timestamp_seconds{status=~"failed|partially_succeeded"}) < 86400
max by (status) (fvpn_worker_operations_oldest_update_seconds{status=~"pending|running"}) > 3600
absent(fvpn_worker_operations)
```

The first alert clears a day after the last such change; the operator guide's daily check lists the operations with their error codes. An hour is well past the default retry budget of a worker event, about 4 to 9 minutes of backoff with `worker_attempts` 10 and `worker_backoff_max_seconds` 300, so raise it if you raised those. A fleet update batch's operation stays `running` without a change while its targets apply the release, so during a rollout the second alert can fire for it: read the batch with `GET /api/v1/admin/update-batches/{batch_id}` before you treat it as stuck. A failed read is logged once as `OPERATIONS_READ_FAILED`.

**DNS profiles and threat feed approvals.** Right after the operations, the worker reads whether each active DNS profile can be served and when each threat feed approval ends (#654):

```sh
curl -s http://127.0.0.1:9092/metrics | grep -E '^fvpn_worker_(dns_profiles|threat_feed_valid_until_seconds)[{]'
```

It prints `fvpn_worker_dns_profiles` for `served` and `unserved`, both `0` until a DNS profile is activated, and one `fvpn_worker_threat_feed_valid_until_seconds` line for each threat feed code with an active revision, none before the first. A profile is unserved while the document lookup refuses its resolver document: from its activation until the worker publishes it, after its head is withdrawn, and once a threat feed approval it pins ends or is replaced. Test your own feed before approval. Release tests used sample lists. Every feed approval has a `valid_until`, the time in that line; from then the worker does not fetch the feed and the profiles that pin it are unserved. The values are the same on every worker. Alert when a profile stays unserved, when a feed approval ends within two weeks, and when no worker exports the gauges, which also happens while the read fails:

```text
max(fvpn_worker_dns_profiles{state="unserved"}) > 0
min by (feed_code) (fvpn_worker_threat_feed_valid_until_seconds) - time() < 14 * 86400
absent(fvpn_worker_dns_profiles)
```

Give the first alert a `for` of 30 minutes, since a newly activated profile is unserved until it is published. Activating a new revision of a threat feed unserves the profiles that pin the old revision, so activate a profile revision that pins the new one right after it; the operator guide's weekly DNS check lists the heads and the feed refresh state. A failed read is logged once as `DNS_PUBLICATION_READ_FAILED`.

**Fleet update targets.** Right after the DNS profiles, the worker reads the targets of the fleet update batches still in progress (#656):

```sh
curl -s http://127.0.0.1:9092/metrics | grep -E '^fvpn_worker_update_targets(_oldest_phase_seconds)?[{]'
```

It prints `fvpn_worker_update_targets` and `fvpn_worker_update_targets_oldest_phase_seconds` for `needs_attention`, `waiting_online` and `in_progress`, all `0` until the first update batch. A target needs attention when the update batch API flags it: its update failed, rolled back or was blocked, it stayed applying or checking past `nodes.json:stuck_seconds`, or it reported already current on another release. A target waits online while central waits for its node to come online, and it is in progress from then until its update succeeds. Finished batches are not counted, so a flag clears when its batch finishes; the batch operation's status keeps any failure. The values are the same on every worker. Alert when a target needs attention, when the oldest target in progress has been in one phase for an hour, when a target has waited a day for its node, and when no worker exports the gauges, which also happens while the read fails:

```text
max(fvpn_worker_update_targets{state="needs_attention"}) > 0
max(fvpn_worker_update_targets_oldest_phase_seconds{state="in_progress"}) > 3600
max(fvpn_worker_update_targets_oldest_phase_seconds{state="waiting_online"}) > 86400
absent(fvpn_worker_update_targets)
```

Downloading and verifying are not covered by the stuck window, so the second alert is the one that catches an update that stops partway. A target that has waited a day means its node has stayed offline that long, and the batch stays open until the node comes back. The operator guide's handling of `needs_attention` lists what to look at on the target. A failed read is logged once as `UPDATE_TARGETS_READ_FAILED`.

**Usage ledger mode.** Right after the update targets, the worker reads the usage ledger's mode and how long since it was last set (#660):

```sh
curl -s http://127.0.0.1:9092/metrics | grep -E '^fvpn_worker_usage_ledger_mode(_seconds)?([{]| )'
```

On a new deployment `fvpn_worker_usage_ledger_mode` reads `1` for `normal` and `0` for `frozen` and `reconciling`, and `fvpn_worker_usage_ledger_mode_seconds` counts from the migration that created the ledger. A freeze, `begin-recovery` and `complete-recovery` each restart the age from `0`. While the ledger is not `normal` the workers claim only recovery work and fair-use sweeps do not run, and nodes keep their usage events locally while it is frozen. Every worker exports the same values. Alert when the ledger has stayed out of `normal` mode for a day, and when no worker exports the gauge, which also happens while the read fails. Once a restore drill has measured how long your recovery takes, a shorter threshold can replace the day:

```text
max(fvpn_worker_usage_ledger_mode{mode!="normal"}) > 0 and min(fvpn_worker_usage_ledger_mode_seconds) > 86400
absent(fvpn_worker_usage_ledger_mode)
```

To keep the outbox backlog alert above quiet during a recovery, add `unless max(fvpn_worker_usage_ledger_mode{mode="normal"}) == 0` to its first expression. A failed read is logged once as `USAGE_LEDGER_READ_FAILED`.

**Billing webhooks not applied.** Right after the usage ledger mode, the worker reads the billing provider webhook events it has not applied yet (#662):

```sh
curl -s http://127.0.0.1:9092/metrics | grep -E '^fvpn_worker_billing_inbox(_oldest_seconds)?[{]'
```

It prints six lines, two for each of `pending`, `processing` and `failed`: `fvpn_worker_billing_inbox` is the count of events in the status and `fvpn_worker_billing_inbox_oldest_seconds` how long ago the oldest of them was received; a status with no event reads `0` on both. Every worker exports the same values. A webhook the worker could not apply stays `failed` once its dispatch is dead-lettered, which the [billing guide](../billing/README.md) calls an anomaly to look into. Alert when an event has waited more than an hour in any status, and when no worker exports the gauge, which also happens while the read fails:

```text
max(fvpn_worker_billing_inbox_oldest_seconds) > 3600
absent(fvpn_worker_billing_inbox)
```

An hour is well past the default retry budget of a worker event, as for the operations above. While the worker hold is set no webhook is applied, so the first alert can fire during a restore. The operator guide's daily check lists the events that are not applied. A failed read is logged once as `BILLING_INBOX_READ_FAILED`.

**Audit rows omitted.** An administrator's audit read (`GET /admin/audit-events`) skips a stored row whose value does not fit the API contract, and control logs `audit row omitted` with the row ID and a fixed reason; the code that wrote the row owns the fix. Control counts each skip on its metrics listener (`apps/control/auditomitted.go`, #650):

```sh
curl -s http://127.0.0.1:9091/metrics | grep '^fvpn_control_audit_rows_omitted_total'
```

It prints eight lines, one for each reason (`occurred_at`, `actor_type`, `actor_id`, `result`, `action`, `resource_type`, `resource_id` and `changes`), each `0` on a new deployment. Each control counts its own reads from `0` at startup, and a row read twice counts twice, so alert on any increase over a day:

```text
increase(fvpn_control_audit_rows_omitted_total[1d]) > 0
```

When it fires, the control journal's `audit row omitted` lines name each row and its reason.

**Database connection pools.** Control and each worker send their database work through one connection pool, and each exports its own on its metrics listener, read from the pool at every scrape (`internal/db/poolmetrics`, #664):

```sh
curl -s http://127.0.0.1:9091/metrics | grep '^fvpn_control_db_pool_'
curl -s http://127.0.0.1:9092/metrics | grep '^fvpn_worker_db_pool_'
```

Each prints eight lines. `_max_connections` is the pool's size: 10 for control at the default `control_db_max_connections` and 25 for a worker at the default `worker_concurrency` of 4, as the connection budget in Step 4 counts them. `_connections{state}` counts the connections in use by a request or job (`acquired`), waiting in the pool (`idle`) and being opened (`constructing`). The counters start from `0` when the process starts: `_acquires_total` counts the connections handed out, `_waited_acquires_total` those that found no idle connection and waited for one to be released or opened, `_acquire_wait_seconds_total` the seconds they waited, and `_canceled_acquires_total` the acquires whose request or job ended before they got one, which never reached the database. Opening a connection counts as waiting, so the waits grow a little while a pool fills after startup. Seen from outside, a request or job waiting for a connection looks like a slow database. Alert when a process's waits add up to at least one second per second over five minutes, which means something was waiting for a connection the whole time, and when any acquire gave up within an hour:

```text
rate(fvpn_control_db_pool_acquire_wait_seconds_total[5m]) >= 1
rate(fvpn_worker_db_pool_acquire_wait_seconds_total[5m]) >= 1
increase(fvpn_control_db_pool_canceled_acquires_total[1h]) > 0
increase(fvpn_worker_db_pool_canceled_acquires_total[1h]) > 0
```

When the first alert fires while `_connections{state="acquired"}` reads the pool's size, every connection is in use: look for long-running statements in `pg_stat_activity` before you raise `control_db_max_connections` for control or change `worker_concurrency` for a worker; both change the connection budget in Step 4. A database that stops accepting new connections in time also shows as canceled acquires.

**Connections per request.** Control also records how many of its pool's connections each request on its public and agent listeners held or waited for at once (`internal/db/heldconns`, #668):

```sh
curl -s http://127.0.0.1:9091/metrics | grep -E '^fvpn_control_db_(request_connections|multi_connection_requests_total)'
```

`fvpn_control_db_request_connections` is a histogram observed when each request's handler returns: its `le="0"` bucket counts the requests that took no connection, such as `/healthz`, and its `le="1"` bucket those that took at most one at a time. `fvpn_control_db_multi_connection_requests_total{route}` counts the requests that reached more than one, by the route label of `fvpn_control_http_requests_total`, and has no series until one does. Only acquires made with the request's own context count, and the worker's pool is not counted this way. A request that holds one connection while it waits for a second needs two free at once; for commands, the limit below keeps one free. When the pool alerts above fire for control, read the counter: the routes that grew in the same hour are the requests that needed more than one connection, which a larger `control_db_max_connections` gives room for. When the `le="1"` bucket equals `_count`, every request took at most one connection, so control's waits come from how many requests run at once or how long their statements take.

**Command transactions.** Every admin or member change, and every agent post sent with an `Idempotency-Key`, runs as a command in one database transaction. Control opens at most one fewer of them at once than `control_db_max_connections`, 9 at the default, so usage uploads and node certificate and device revocation commands, which take a second connection while their transaction is open, cannot hold every connection and wait on one another for one (#670):

```sh
curl -s http://127.0.0.1:9091/metrics | grep -E '^fvpn_control_command_transaction'
```

`fvpn_control_command_transactions_limit` is that limit and `fvpn_control_command_transactions` the command transactions open now. `fvpn_control_command_transaction_waits_total` counts the commands that found every slot taken and waited for one. Waiting commands take slots in arrival order, and one still waiting when its request ends answers `DEPENDENCY_UNAVAILABLE` without having written anything, so its client can send it again with the same key. When the counter grows while control's pool alerts above stay quiet, commands are queuing at the limit rather than waiting for connections: raise `control_db_max_connections` within the connection budget in Step 4. The limit prevents that stall only while no request holds more than two connections at once, which is so while the `le="2"` bucket of `fvpn_control_db_request_connections` equals `_count`.

## Step 13. Produce release evidence, then build and register the first release

The manifest needs an SBOM, a notices file and a source archive. `build-manifest` only reads `sbom_url`, `sbom_path` or `sbom_sha256`, `notices_url` and `source_url` (`packaging/release/manifest.go:35`). `fvpn-release evidence` writes all three from the packaged artifacts (`packaging/release/evidence.go`). Package both architectures as in [packaging the initial node release](deploy.md#81-packaging-and-signing-the-initial-node-release). Then, on the same build workstation, in the same clean checkout of the release commit and with the same Go toolchain and module cache:

```sh
fvpn-release evidence \
  -artifact amd64=dist/node-ubuntu2404-amd64.tar.zst \
  -artifact arm64=dist/node-ubuntu2404-arm64.tar.zst \
  -repo . -modcache "$(go env GOMODCACHE)" -goroot "$(go env GOROOT)" \
  -base-url https://releases.example.com/<release_id>/ \
  -created "$(git log -1 --format=%ct)" \
  -include deploy/node/systemd \
  -license-review packaging/release/license-review.json \
  -out-dir dist/evidence
```

It writes `dist/evidence/sbom.spdx.json` (SPDX 2.3), `dist/evidence/NOTICES.txt` and `dist/evidence/source.tar.zst`. The source archive holds the Go files the four node binaries compile, `go.mod`, `go.sum` and the systemd units, so the binaries can be rebuilt from it. The command refuses:

- a binary that was not built from a clean git checkout with `-trimpath`, `CGO_ENABLED=0` and `GOOS=linux`, or whose revision, Go version or main module differs from the others;
- a checkout whose `HEAD` is not that revision, or that has uncommitted changes;
- a module whose licence text it does not recognise, unless `license-review.json` has an entry for that exact module version. A new module or a new version needs a new entry, and writing it is a review the operator owns.

It prints `source_commit=<revision>` for `build-input.json`, the sha256 of each file, and one line per component with its licence. Read that list before you publish.

Point the `evidence` block of `build-input.json` at the HTTPS URLs where these three files will be published under `https://releases.example.com/<release_id>/`, and point `sbom_path` at `dist/evidence/sbom.spdx.json`. Then build, sign, verify, upload and register as in [packaging the initial node release](deploy.md#81-packaging-and-signing-the-initial-node-release) and [release commands](../updates/release-process.md#commands). Activate the initial policies, including the plan whose paid group Step 16 needs.

`make release-dryrun` runs the same path in CI with a test key (`tests/release/dry-run.sh`). It checks that two evidence runs write the same bytes, rebuilds every node binary from the source archive, and signs and verifies a test manifest.

Read-back:

- `fvpn-release verify -envelope manifest.envelope.json -trust <release-trust.json> -artifact amd64=dist/node-ubuntu2404-amd64.tar.zst -artifact arm64=dist/node-ubuntu2404-arm64.tar.zst` succeeds.
- `curl -fsSI https://releases.example.com/<release_id>/sbom.spdx.json` returns `200`.
- After the worker reconciles the plan, a group whose name starts with `fvpn-paid-` exists in NetBird (`internal/netbird/operations.go:234`).
- `runuser -u fvpn -- /usr/local/bin/fvpn-billing-inventory -config /etc/fvpn/control.json -prices` prints the plan with `"action":"match"` and exits with status 0. A `mismatch` line names each difference between the plan and the Stripe price from Step 9 ([checking plan prices against Stripe](../members/README.md#checking-plan-prices-against-stripe)).

## Step 14. Prepare the exit host's real datapath

The exit agent forwards member traffic from the member interface to the uplink interface. It applies source NAT to the uplink address. Both interface names must match `^fv[a-z0-9_-]{1,13}$` and must differ (`node/agent/config.go:21`, `packaging/installer/config.go:24`). The defaults are `fvmb0` for members and `fvup0` for the uplink.

A refused interface name identifies its flag. The installer lists missing host commands together with their Ubuntu packages. For example, when `nft`, `tc` and `conntrack` are missing it recommends `apt-get install nftables iproute2 conntrack`. Install the named packages and check the WireGuard probe and systemd before retrying. An installed NetBird version other than the pin is left in place.

The installer creates a **dummy** link for either name only when no link of that name exists. It checks each new link twice, applies the alias `managed-by=fvpn-node-install` and verifies it before confirming creation (`packaging/installer/isolation.go`). Removal verifies ownership again. A dummy uplink forwards nothing. So the real uplink must already be named `fvup0` before Step 15.

Install the host packages and directories from [node host prerequisites](deploy.md#91-node-host-prerequisites-directory-layout-and-configuration-agentsmd-4-nodeenforceapplygo-nodeenforceexecutorgo).

**Operator procedure: rename the uplink.** Use the console, not SSH over the card being renamed. With netplan, match the card by MAC address and rename it:

```yaml
network:
  version: 2
  ethernets:
    uplink:
      match:
        macaddress: "<uplink-mac>"
      set-name: fvup0
      addresses: [203.0.113.10/24]
      routes:
        - to: default
          via: 203.0.113.1
```

Apply it and reboot. Because `fvup0` exists before the installer runs, the installer creates no dummy for it and never lists the real card as its own. The `--snat` value in Step 15 is the uplink's IPv4 address, here `203.0.113.10`. It must not be loopback (`packaging/installer/config.go:193`).

The member interface is NetBird's own interface. The installer tells NetBird to use the member name (`--interface-name`, `packaging/installer/image.go`). But the installer creates its dummy `fvmb0` before NetBird starts. This repository does not show whether NetBird `0.82.0` replaces an existing link of that name. Check it after Step 15 (see that step's read-back).

The installer turns on IPv4 forwarding in Step 15. It writes `/etc/sysctl.d/60-fvpn-node.conf` and sets the running value (`packaging/installer/forwarding.go:25`), and `remove` undoes only what it changed ([what install changes](../node/install.md#what-install-changes-63)). Nothing is needed here.

**Service logs.** Write the same journal drop-in on the exit host as in [Step 1](#step-1-create-the-service-account-and-directories), restart journald and read it back the same way. The agent, watchdog, updater and NetBird units then follow the same 7-day retention.

Read-back, before Step 15:

```sh
ip -br addr show fvup0
ip route show default
```

`fvup0` holds `203.0.113.10/24`, and the default route uses `dev fvup0`.

## Step 15. Register and install the node

**Why two URLs.** Enrollment and runtime use different control listeners:

- **Enrollment** needs the public listener. The agent posts to `/api/v1/agent/enroll`.
- **Runtime** needs the agent listener. Bootstrap, desired state, observations and updater results are agent mTLS routes (`node/agent/sync.go:467`, `packaging/installer/config.go:311`).

Each listener refuses the other's routes with `Use the authenticated listener.` (`internal/httpapi/middleware.go:487`). So the installer takes both: `--enroll-url` is the public listener and `--control-url` is the agent listener. It enrolls once at the enroll URL with a temporary copy of the agent config, then writes only the agent listener into `agent.json` and `updater.json` (`packaging/installer/enroll.go:30`, [install docs](../node/install.md#authenticated-updater-reporting-f10-02-136-13103)). It records the enroll URL so that `reenroll` and first boot use it too. The lab uses the same split (`tests/e2e/cmd/fvpn-e2e-prepare/main.go:386`). On real hosts this is an **operator procedure** that has not been run end to end.

Use a token for the same node record with `reenroll`. Before moving an identity, the installer verifies that the active agent protects `agent.db` during retirement. If verification fails, services and the token stay untouched. A proven conflict between the committed identity and retained usage stops activation before the `setup.key` wait. That token is spent. Check both records in control. With a compatible agent and a recorded token path hash, retry with a fresh token for the original node at the same `--token-file` path and enrollment address. A pending request blocks ordinary `remove`, `install`, release upgrades and `image-prepare`. If an older agent blocks a pending move, preserve all files and seek [operator recovery](../node/install-troubleshooting.md#re-enrollment-stopped).

請用同一筆節點紀錄的權杖執行 `reenroll`。移動身分前，安裝程式須確認目前的代理程式能在移動期間保護 `agent.db`。若無法確認，就不會停止服務或耗用權杖。若已寫入的身分與保留用量確屬不同節點，安裝程式會在等待 `setup.key` 前停止啟用。此時權杖已耗用，請在控制端核對兩筆紀錄。只有目前的代理程式相容且已記錄權杖路徑雜湊時，才能把原節點的新權杖放在原來的 `--token-file` 路徑，沿用原註冊位址重試。請求未完成時，系統會拒絕一般移除、`install`、版本升級與 `image-prepare`。若舊版代理程式使移動無法繼續，請保留所有檔案並洽[維運人員處理](../node/install-troubleshooting.md#排除安裝問題)。

Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again.

撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。

When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active.

復原預覽版本未完成的安裝時，由於當時的安裝程式只記錄停止要求，未記錄服務原本的執行狀態，因此可能會啟動原本已停止的服務。

1. Issue a one-time token as in [issuing an enrollment token](deploy.md#92-issuing-a-one-time-enrollment-token-post-apiv1adminenrollments). Save it on the exit host as `/root/fvpn-stage/enroll.token`, mode `0600`. This example uses `--token-file`. Without it, interactive install prompts for the code. The agent shreds the file after successful enrollment.
2. Install, following [verified download](../node/install.md#verified-download-182-pkg01) and [what install changes](../node/install.md#what-install-changes-63). `--server-ca` is the Step 7 server CA, and it must authenticate both listeners. `--trust-bundle` is the Step 6 trust bundle. `--host-reserve-bps` is required and has no default; it is a business decision.

   ```sh
   fvpn-node-install install \
     --manifest manifest.envelope.json --artifact node-ubuntu2404-amd64.tar.zst \
     --trust release-trust.json --server-ca server-ca.pem --trust-bundle trust.json \
     --enroll-url https://control.example.com:8443 \
     --control-url https://control.example.com:9443 \
     --token-file /root/fvpn-stage/enroll.token \
     --host-reserve-bps <decided reserve> --datapath-member fvmb0 --datapath-uplink fvup0 --snat 203.0.113.10 \
     --netbird-management-url https://netbird.example.com --json
   ```

   Before prompting or changing the host, install checks TLS at `--enroll-url` (otherwise `--control-url`) using only the server CA and sends no enrollment data. Exit 5 `DEPENDENCY_UNAVAILABLE` names the address, its source and why the check failed. Correct that first.

3. After success remove `/root/fvpn-stage`, and close port `8443` to the exit host again. Open it again only while a node runs `reenroll` or a prepared image's first boot.

Read-back:

```sh
grep '"control_url"' /etc/vpn-node/agent.json
grep '"enroll_url"' /etc/vpn-node/firstboot.json
grep -E '"result_url"|"allowed_artifact_origins"' -A1 /etc/vpn-node/updater.json
fvpn-node-install check --json
test -s /var/lib/vpn-node/identity/setup.key && echo bootstrapped
ip -d link show fvmb0
```

- `agent.json` and `updater.json` both name `https://control.example.com:9443`.
- `firstboot.json` names `https://control.example.com:8443`.
- `check` reports the release, the units and no drift. Omit `--json` for a description of each drift and the repair it permits.
- `setup.key` exists, which proves the bootstrap succeeded over mTLS.
- `ip -d link show fvmb0` should report a `wireguard` link. If it still reports `dummy`, keep the exit unpublished. Check the alias, `/var/lib/vpn-node/install/owned.json` and the workload inventory before moving or deleting anything. Coordinate with the owner and remove only a confirmed unused installer dummy. Verify the NetBird interface again. A replacement link with that name can stop [removal](../node/install.md#remove) because it no longer matches the installer’s mark or type.

The node also appears in the admin node list.

**Node health.** On the central host, the worker counts every registered node, published or not, by its control and safety status, its data health and each check in its latest accepted report, and reads the counts again after each node schedule cycle, at most a minute apart (#658). Once the node's first report is accepted, it counts as online:

```sh
curl -s http://127.0.0.1:9092/metrics | grep -E '^fvpn_worker_registered_node(s|s_data_health|_checks)[{].*[}] [1-9]'
```

For this first node it prints one `fvpn_worker_registered_nodes` line with `control_status="online"` and the node's safety status, one `fvpn_worker_registered_nodes_data_health` line and a `fvpn_worker_registered_node_checks` line for each check the node reported. Until its first report is accepted, an enrolled node counts as `offline` with safety status and data health `unknown`. Every worker exports the same fleet-wide counts, so alert on the largest value across workers. Alert when a registered node is not online, when its safety status is not `passed`, when its data health is `failed`, when a node reports a failed check, and when no worker exports the counts, which also happens while the read fails:

```text
max(fvpn_worker_registered_nodes{control_status!="online"}) > 0
max(fvpn_worker_registered_nodes{safety_status!="passed"}) > 0
max(fvpn_worker_registered_nodes_data_health{data_health="failed"}) > 0
max(fvpn_worker_registered_node_checks{status="failed"}) > 0
absent(fvpn_worker_registered_nodes)
```

These cover a node before its exit is published and after it is unpublished; the published exit counts in Step 17 cover the exits members can select. A node keeps its last report's checks while it is stale or offline. A failed read is logged once as `REGISTERED_NODES_READ_FAILED`. While the worker hold is set, the staleness sweep waits, so a node does not turn stale or offline in these counts.

**Later nodes and the fleet default.** Until you create the first update batch, the fleet default is empty and a new node keeps the release it was installed with. After that, a node that authenticates with no job bound to it gets a one-node first-sync batch for the fleet default (`internal/fleetupdate/intent.go:99`, `:118`), as the spec requires for nodes added after a batch (UPD-A02). Central jobs are ordered by update generation, and only the installer's `upgrade` staging compares release sequences ([node updater](../updates/node-updater.md)). So a node installed from a newer bundle than the fleet default is moved back to the fleet default release. Install later nodes from the fleet default's bundle, or create an update batch for the newer release before you enroll them ([batch lifecycle](../updates/central-lifecycle.md#batch-lifecycle)).

## Step 16. Wire the AdGuard Home resolver

**What the code allows.** Four facts decide where the resolver can sit:

1. The exit agent applies resolver documents only to **host-local** AdGuard targets. `admin_url` and `dns_addr` must be loopback, or a private or link-local address assigned to an interface on the exit host itself (`node/agent/dnsconfig.go:186`). It checks the result with a DNS query to `dns_addr` over UDP, and retries over TCP only when the answer is truncated (`internal/dnspolicy/dnsclient.go:67`).
2. Members may send DNS only to the `dns_resolver_ipv4` addresses (`internal/config/nodes.go:35`). On the exit, that traffic is forwarded only from the member interface out of the uplink (`node/enforce/render_nft.go:153`).
3. The exit's input chain drops everything that arrives on the member interface, and everything from `100.64.0.0/10` (`node/enforce/render_nft.go:238`, `:239`). So members cannot reach a resolver on the exit host, and the exit host cannot use overlay addresses for its own traffic.
4. In the [runbook's design](deploy.md#43-adguard-home-resolvers-v010759-12-docsdnsbackendmd-docsdnsprivacymd), members reach the resolver at its NetBird overlay address, peer to peer. Two resolvers are recommended. One resolver is accepted, but it has no redundancy. This walkthrough deploys one, on the central host. A second resolver means a second host, and adding one is the operator's decision.

For a two-host installation the [bundled policy relay](../dns/relay.md) connects the exit agent's loopback target to the central resolver. This link carries policy API calls and synthetic checks. Member DNS still uses the NetBird policy below.

**Central resolver.**

1. Install the NetBird client, the same pinned version, on the central host. Register it with a one-off setup key. Its overlay address is `<central-overlay-ip>`.
2. Run AdGuard Home `v0.107.59` from the pinned digest ([image pin](../dns/BACKEND.md#11-container-image-pin)). Mount the configuration directory, not the file. The flags follow the lab service in `deploy/devstack/compose.yaml`:

   ```sh
   docker run -d --name fvpn-adguard --restart unless-stopped --network host \
     -v /opt/adguardhome/conf:/opt/adguardhome/conf -v /opt/adguardhome/work:/opt/adguardhome/work \
     docker.io/adguard/adguardhome:v0.107.59@sha256:5d5e3aef39a8c8906a324f0c2da0a6123929e459b57c1e3f05e401dca5c7bf02 \
     --no-check-update -c /opt/adguardhome/conf/AdGuardHome.yaml -w /opt/adguardhome/work
   ```

3. In `AdGuardHome.yaml`:
   - bind the admin interface to `127.0.0.1`;
   - bind DNS to `<central-overlay-ip>` and `127.0.0.1`;
   - set `allowed_clients` to the overlay range and loopback;
   - apply the privacy settings from [the runbook](deploy.md#43-adguard-home-resolvers-v010759-12-docsdnsbackendmd-docsdnsprivacymd) and [hardened settings](../dns/BACKEND.md#3-hardened-resolver-settings-125-127);
   - create one admin user for this resolver.
   
   The node agent writes the upstream, filtering and privacy settings itself when it applies a document ([endpoints used](../dns/BACKEND.md#4-control-api-endpoints-used-by-adguardadapter)).

**NetBird access for DNS.** `fvpn-netbird-bootstrap access` creates what members need to reach the resolver (`internal/netbird/operations.go:523`):

- a group for the resolver peer;
- one TCP policy and one UDP policy on port `53`, from every paid group to that group;
- a nameserver group that sends `<central-overlay-ip>`, UDP port 53, to the paid groups as primary.

It also creates an admin-ops policy from the admin peers to the ops peers, on the TCP ports given. With no `-admin-peer`, that policy reaches no one. Take the central host's peer ID from the NetBird peer list, then run:

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-netbird-bootstrap -config /etc/fvpn/control.json access \
  -resolver <central-peer-id>=<central-overlay-ip> -ops-port 22
```

It uses the paid groups that the worker created in Step 13 (`internal/netbird/paidgroups.go`). It refuses when none exist yet, and when the peer's NetBird address is not `<central-overlay-ip>`. It prints the number of paid groups it used. Run it again whenever a new plan adds a paid group; a rerun with nothing new changes nothing.

A failed first database read as `fvpn_control` changes nothing. The command explains the failure without the database address. Once `access` begins making changes, they survive a later database error, interruption or timeout. Repeat the same arguments to apply only what is still missing.

**Operator procedure: the exit's host-local target.** Use the verified Linux kit for each host architecture. Follow [relay setup](../dns/relay.md#setup) with the central role first, then the exit. The example exit endpoints below match the bundled templates. The exit cannot reach `<central-overlay-ip>`, because of fact 3. If you supply your own relay it must meet all of these:

- it listens on exit loopback;
- it carries TCP for the admin API, and UDP plus TCP for DNS (an SSH local forward carries only TCP, so it cannot pass the UDP check);
- it reaches the central resolver over the public network;
- it protects admin traffic in transit;
- the central host admits it only from the exit's public address.

Without a `dns` object, a referenced resolver document reports `not_run` / `DEPENDENCY_UNAVAILABLE`. With a `dns` object whose target does not answer, the outcome is `failed`. Neither outcome passes `dns_policy` (`node/agent/resolver.go:107`, `:205`, [node DNS configuration](../node/README.md#config-example)). Once the relay works, write its local end into a file such as `/root/fvpn-dns.json`, with a credential file for each resolver, and give it to the installer:

```json
{
  "resolvers": [
    {
      "id": "central",
      "admin_url": "http://127.0.0.1:954",
      "dns_addr": "127.0.0.1:953",
      "credentials_file": "/etc/vpn-node/resolver-central.json"
    }
  ]
}
```

Run the Step 15 install command again with the same flags, `--enroll-url` included, leave out `--token-file` because the node already has its identity, and add `--dns-config /root/fvpn-dns.json`. Install checks the object with the agent's own loader before it changes the host, writes it as `agent.json`'s `dns` object, and restarts the agent; the run prints `repaired`. A refused file exits 64 and changes nothing ([installer reruns](../node/install.md#re-run-63-at07)). On a new node, the same flag can go on the first install in Step 15 instead.

- **Per-resolver credentials.** `credentials_file` is optional for each resolver. The shared `resolver_credentials_file` is needed only when some resolver has no file of its own (`node/agent/dnsconfig.go:57`, `:74`). Each file must be a regular `{"username","password"}` file of at most 4096 bytes, owned `0:0` with mode `0600` and exactly one hard link. Write it with `umask 077` and the no-echo method from Step 3.
- **Upgrade agents first.** An agent built before `credentials_file` existed rejects this `agent.json`, because it decodes strictly (`node/agent/config.go:87`). On an existing fleet, upgrade every agent before giving any of them a configuration that uses the field. A first deployment from this release has no older agents.
- **When changes apply.** An install run whose `--dns-config` changes the object restarts the agent itself. After a hand edit to `dns`, restart the agent (`systemctl restart fvpn-agent.service`). `SIGHUP` reloads only the credential files.
- **Installer reruns.** A rerun without `--dns-config`, including one for a newer release, keeps the installed `dns` object (`packaging/installer/agentdns.go:21`). It refuses, before changing the host, a `dns` object that the agent would refuse, and leaves `agent.json` as it was ([installer reruns](../node/install.md#re-run-63-at07)).

Read-back:

- From a member device on the overlay: `dig @<central-overlay-ip> example.com` answers.
- In the admin node detail, `dns_policy_evidence` for the referenced document shows the matching document id, digest and generation, outcome `applied`, and a passed `dns_policy` check ([evidence](operator-guide.md#51-how-threat-feeds-and-resolver-documents-are-published-and-delivered)).
- Without a working relay, expect `not_run` or `failed`, and treat DNS policy as not applied.

## Step 17. Publish the exit and read back end to end

In the admin node detail, refresh the node report. Resolve registration, safety, DNS or identity warnings before publication. A node can lack a verified data path until forwarding starts. Check the applied generation and selected groups. Refreshing does not publish anything.

After the operation completes, compare the observed route and forwarding state with the target. In the member setup page, match the exit name in NetBird. Generate a transfer to an approved test destination. From the test member’s admin page, choose **Check exit traffic** and refresh the records. Compare the device, interval end and reporting node with this test. A delayed or older record is inconclusive. Use direct route and packet observations for platform acceptance.

Stop here during a central-only rehearsal. For an authorized end-to-end test, the administrator must explicitly publish the exit and set the fleet lease ceiling, as in [the installer and publication](deploy.md#94-node-host-installer-fvpn-node-install-239-installing-systemd-units-and-publishing-the-exit-51-6165-73-135-163-enr01enr04-at06-at07-d-057-docsnodeinstallmd) and [fleet configuration](deploy.md#95-configuring-the-fleet-offline-lease-ceiling-getput-apiv1adminfleet-config-d-065-176-179-145-163-at29-docsnodesreadmemd-docsnodeswiringmd-internalnodeshttpwirefleet_configgo). Publishing creates a NetBird route for `0.0.0.0/0` through the exit peer, distributed to the paid groups (`internal/netbird/operations.go:390`).

Read-back:

```sh
nft list chain inet fvpn input
sysctl net.ipv4.ip_forward
```

- The input chain on the exit holds the member-interface drop and the `100.64.0.0/10` drop.
- `net.ipv4.ip_forward` reads `1`.
- A test member in test mode can do all of the following: sign in with MFA, check out with a Stripe test card, register a device, select the exit, and reach the internet with the exit's address as its source.

On the central host, the worker counts published exits by their node's control and safety status and by observed publication state, and reads both counts again after each node schedule cycle, at most a minute apart (#633). Once the publish operation has succeeded, the exit shows as online, passed and active:

```sh
curl -s http://127.0.0.1:9092/metrics | grep -E '^fvpn_worker_published_exits(_observed)?[{].*[}] [1-9]'
```

The two lines read `fvpn_worker_published_exits{control_status="online",safety_status="passed"} 1` and `fvpn_worker_published_exits_observed{publication_observed="active"} 1`. Every worker exports the same fleet-wide counts, so alert on the largest value across workers. Alert when a published exit's node is not online, when its safety status is not `passed`, when a published exit is not `active` for 15 minutes, which leaves a gated publish time for its retries, and when no worker exports the counts, which also happens while the read fails:

```text
max(fvpn_worker_published_exits{control_status!="online"}) > 0
max(fvpn_worker_published_exits{safety_status!="passed"}) > 0
max(fvpn_worker_published_exits_observed{publication_observed!="active"}) > 0
absent(fvpn_worker_published_exits)
```

A failed read is logged once as `PUBLISHED_EXITS_READ_FAILED`. While the worker hold is set, the staleness sweep waits, so a published exit's node does not turn stale or offline in these counts; `fvpn_worker_held` reads `1` then (Step 12).

## What this walkthrough does not cover

- **Real-device acceptance.** This walkthrough does not certify member devices or the acceptance runs. The read-backs above show that each component started. They are not acceptance evidence.
- **Production key custody and anti-rollback.** The vault in Step 6 is staging FileProvider custody. The product cannot detect a rollback of the whole directory, and it has no production custody ([key rotation and restore](../pki/rotation.md#key-rotation-and-restore-runbook), and the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps)).
- **Live payments and real users.** Provisioning a separate deployment with `live_mode: true`, publishing real DNS records and opening the service to members are operator decisions. This walkthrough does not make them.
- **Restore and monitoring.** See [point-in-time restore](../ops/backups.md#6-point-in-time-restore-pitr-procedure-deploybackuprestore-pitrsh), the [post-restore protocol](../ops/backups.md#7-ordered-post-restore-reconciliation-protocol-173-174-at30) and [monitoring signals](../ops/backups.md#5-monitoring--alerting-signals-165-172). After a restore, and before the worker starts, `fvpn-netbird-inventory` lists the NetBird peers and routes that the restored records do not explain, such as a device enrolled after the restore point. It changes nothing; exit status 3 means at least one line says `withdraw` ([the inventory](../netbird/ADAPTER.md#operations-and-api-calls)):

  ```sh
  runuser -u fvpn -- /usr/local/bin/fvpn-netbird-inventory -config /etc/fvpn/control.json -restore-point 2027-01-15T03:00:00Z
  ```

  To withdraw what it marks `withdraw`, run it again naming each peer and route, with an administrator identity from `fvpn-fup-admin admins` and a reason. It removes each named peer from every paid group and turns each named route off, audits each change, and prints the report again; it refuses the whole run, changing nothing, if anything named is not marked `withdraw`. The IDs below are placeholders for the `peer_id` and `route_id` of the lines it printed:

  ```sh
  runuser -u fvpn -- /usr/local/bin/fvpn-netbird-inventory -config /etc/fvpn/control.json -restore-point 2027-01-15T03:00:00Z \
    -actor ADMIN_IDENTITY_UUID -reason "post-restore withdrawal" -withdraw-peer PEER_ID -disable-route ROUTE_ID
  ```

  `fvpn-billing-inventory` does the same for payments: it lists every Stripe subscription that the restored database does not hold, such as one started after the restore point. Rerun it with `-replay` to queue a billing event that binds each `replay` line once the worker runs; a `manual` line needs an operator decision; exit status 3 means at least one of either ([the subscription inventory](../billing/README.md#subscription-inventory-after-a-restore)):

  A database error omits the address. If `-replay` stops partway, it counts work already queued. Repeat the command safely. NetBird inventory can also be repeated after a failed initial read. After a withdrawal, read back without the change flags. Earlier successful changes stand, and an audit failure identifies a missing or uncertain audit event for a change already made.

  ```sh
  runuser -u fvpn -- /usr/local/bin/fvpn-billing-inventory -config /etc/fvpn/control.json -restore-point 2027-01-15T03:00:00Z
  ```

  With `-events` it also lists the Stripe events since 72 hours before the restore point, such as a renewal paid after it, and marks `replay` each one the restored inbox lacks for a subscription it holds; `-events -replay` queues a reconciliation for each `replay` line, and exit status 3 means at least one `replay` or `pending` ([provider events](../billing/README.md#provider-events-after-the-restore-point)):

  ```sh
  runuser -u fvpn -- /usr/local/bin/fvpn-billing-inventory -config /etc/fvpn/control.json -restore-point 2027-01-15T03:00:00Z -events
  ```

  Before `complete-recovery`, `fvpn-usage-admin recovery-status` reports everything `complete-recovery` waits for: the replay gaps and the catch-up, and for each node whether it has reported since the restore, whether central again holds every usage event the restore lost from it, and whether the node applied the newest desired state. It changes nothing; exit status 3 means something still waits. `complete-recovery` refuses while a node waits, unless the operator names that node with `--accept-waiting-node` and gives `--accept-waiting-reason`, which the audit row records ([recovery readiness](../usage/WIRING.md#recovery-readiness)):

  ```sh
  runuser -u fvpn -- /usr/local/bin/fvpn-usage-admin -config /etc/fvpn/control.json recovery-status
  ```
- **What the product cannot do yet.** Each item below has an operator procedure above, where one exists:
  - The optional DNS relay serves one fixed exit per instance. You supply its CA, host certificates and source address rules (Step 16).
  - It recognises only common licence texts. Any other module needs a reviewed entry in `packaging/release/license-review.json` before `fvpn-release evidence` accepts it (Step 13).
  - It sends no alerts itself. Control exports its own certificate expiry, when each vault signing key it uses expires (Step 6), how many audit rows its reads omitted and the state of its database connection pool (Step 12) and, with `public_origin_tls_check_seconds` set, the expiry and verification result of the certificates of the front, the NetBird management host and the identity provider for the operator's monitoring (Step 7). The worker exports every registered node by its statuses, data health and checks (Step 15), published exits by their node's statuses and by observed publication state (Step 17), and the outbox backlog, how long since each worker last read it, the database's WAL archiving, when each retention purge target last succeeded, the operations that are pending, running, failed or partially succeeded, whether each active DNS profile can be served, when each threat feed approval ends, the targets of fleet update batches that need attention, wait for their node or are in progress, the usage ledger's mode and how long since it was set, the billing webhook events not yet applied, and the state of its own database connection pool (Step 12). The backup metrics timer writes the repository's newest backup of each type to a file for a node_exporter textfile collector, and the daily verify unit writes when it last passed to another file there (Step 5).
