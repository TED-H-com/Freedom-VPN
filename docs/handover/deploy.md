# Production Deployment Runbook (`docs/handover/deploy.md`)

**目前交付：**[交付導覽](../DELIVERY.md)整理現有功能、操作入口與驗證範圍。下列 follow-up 快照保留各自當時的範圍與結果。

**Current delivery:** The [delivery guide](../DELIVERY.en.md) covers current capabilities, operating entrypoints and verification scope. The follow-up snapshots below retain their historical scope and outcomes.

**Archived cut:** [follow-up 112](follow-up-112.md), #726 at `e2613805` and the v1.0.1 source changes and verification limits.
**Earlier archived cut:** [follow-up 111](follow-up-111.md), #714 through #725 at `5ea308e6`; source-backed changes, verification boundaries and carried gaps.

For a first installation, the [first deployment walkthrough](first-deployment.md) orders the sections below for one central host and one exit node and adds a read-back after each step.

Installer 7 reporting inputs are required: a validated HTTPS control origin
(`--control-url`) and its readable server CA bundle (`--server-ca`). Generated
`result_url` appends `/api/v1/agent/update-results`; `mtls_ca` uses enrollment
server trust, and `mtls_cert` / `mtls_key` use the enrolled node identity.
`allowed_artifact_origins` contains exactly the control origin. Invalid inputs
fail before host changes; a same-release rerun repairs reporting fields and
server CA by rendering the generated configuration again. It preserves durable state and carries forward a valid `dns` object when `--dns-config` is omitted. Recheck the settings after a repair as described in §9.1.
**TEST ONLY.** The disposable installer image sets `container=docker` and
`FVPN_INSTALL_LAB=1` for `install --allow-loopback`, `--fault-after` and
`FVPN_INSTALL_SERVICE_MANAGER=file`. Use these only in an isolated HTTPS lab.
Never mount production state or keys.

Updates 11 (#346) closes the distinct artifact-origin
question by measurement: the list grants private / CGNAT exceptions only;
the measured non-private origin needs none, and no rejection occurred.

Updater 18 logs `result_url_missing` when sealing without reporting config and
keeps the original receipt pending. Explicit flush fails `VALIDATION_FAILED`
without a sink. After configuration repair, flush sends that identical receipt
once; only the central ACK establishes delivery. Node process restarts may now
adopt fully verified same-boot serving under the original valid lease and
deadline; failed qualification or OS reboot still closes forwarding. Use the
[operator reporting/restart procedure](operator-guide.md#reporting-and-restart-changes-at-344)
and [installer input reference](../node/install.md#authenticated-updater-reporting-f10-02-136-13103).

Initial and same-release installs retain the verified archive and envelope
before seed (#351). With the archive present, seed verifies a private copy and
the whole tree without fetching the artifact; only absence chooses the guarded
signed-URL download. Corrupt archives fail closed. This is offline seed, not
offline enrollment. See [operator changes at #351](operator-guide.md#operator-changes-at-351)
for this correction, the F9-INFLIGHT positive-cache limitation when choosing
`blocked_response_ttl`, and Dependabot #22's pending owner disposition.

Historical follow-up 17 cutoff: [follow-up 17 operator evidence](follow-up-17.md). #313
harness-proves the SECOPS-21 first-offer capture (2/0/0, delivery 4 > retained 3,
matching local digest and central 202); full restore was open for secops 13 at that cutoff.
Earlier restore measurements below retain their original cutoff.

This runbook guides operators through transitioning Freedom VPN from the local development and E2E lab stack (`deploy/devstack`) to production hosts (`§3`, `§5`–`§8`, `§10`–`§13`, `§15`–`§18`, `§21`).

The labels `[Verified on dev/test stack]` and `[production only]` retain the scope of the passages they accompany. Some configuration examples and inline API instructions have no label; neither an unlabeled example nor a correction in this cut is new execution evidence.

---

## 1. Architecture & Network Topology Overview (`§3`, `§16`, `§18.1`)

Carried gap: production Portal static hosting/SPA routing has no complete procedure here. Resolve it before using these endpoint examples. See the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps). The installer reaches both listeners: it enrolls at the public listener given as `--enroll-url` and runs at the agent listener given as `--control-url` ([authenticated updater reporting](../node/install.md#authenticated-updater-reporting-f10-02-136-13103), #565).

Freedom VPN v1 operates as a modular monolith in the central plane (`fvpn-control` + `fvpn-worker` sharing PostgreSQL 17 and a signing vault) paired with stateless/state-split Ubuntu 24.04 LTS exit nodes (`fvpn-agent`, `fvpn-updater`, `fvpn-watchdog`) and self-hosted NetBird CE (`0.82.0`) and AdGuard Home (`v0.107.59`).

| Component | Recommended Host / Placement | Exposed Endpoints / Ports | Documentation Example Address |
|---|---|---|---|
| **PostgreSQL 17** | Dedicated DB host or private subnet | `5432/tcp` (internal TLS only, never public) | `198.51.100.10:5432` (`db.internal.example.com`) |
| **`fvpn-control`** | Central API host (behind reverse proxy or direct TLS; see `trusted_proxies` note below) | `:8443/tcp` (Public HTTPS: OIDC, Webhooks, `/api/v1/agent/enroll`; Portal assets require separate hosting)<br>`:9443/tcp` (Agent mTLS: `/api/v1/agent/*` except enroll)<br>`127.0.0.1:9091/tcp` (Prometheus `/metrics`) | `https://vpn.example.com` (`198.51.100.20`)<br>`https://agent.vpn.example.com:9443` |
| **`fvpn-worker`** | Co-located with `fvpn-control` or dedicated worker host sharing the signing vault | `127.0.0.1:9092/tcp` (Prometheus `/metrics` & `/healthz`, `/readyz`) | `198.51.100.20` / `198.51.100.21` |
| **OIDC Identity Provider** | External managed OIDC or self-hosted IdP | `443/tcp` (HTTPS) | `https://id.example.com` |
| **NetBird CE (`0.82.0`)** | Dedicated overlay coordination host | `443/tcp` (Management API `/api`, gRPC, Signal, Relay)<br>`3478/udp` (STUN/TURN) | `https://netbird.example.com` (`198.51.100.30`) |
| **AdGuard Home (`v0.107.59`)** | Two dedicated resolver instances reachable over the overlay are the specification's recommended starting point for resilience (`§12.2`); the code accepts one, which has no redundancy | `53/udp`, `53/tcp` (Overlay DNS for `100.64.0.0/10`)<br>`8080/tcp` (Admin HTTP API, used by the host-local `fvpn-agent` resolver applier and operator administration) | `100.64.0.53`, `100.64.0.54` (IPv6: `2001:db8::53`, `2001:db8::54`) |
| **Release Origin** | Immutable HTTPS object storage / static origin (`§13.3`, `§16.2`) | `443/tcp` (HTTPS read-only to nodes) | `https://releases.example.com` (`203.0.113.10`) |
| **Exit Nodes** | Ubuntu 24.04 LTS (`amd64` or `arm64`) | WireGuard UDP port (`51820/udp`), outbound HTTPS (`443/tcp`, `9443/tcp`) | Public egress `192.0.2.20`, Overlay `100.64.0.100` |

> **Reverse-proxy (`trusted_proxies`) and multi-replica limiter rules (`#141`, `#169`, `#174`, `#182`, `#190`, `#215`, `#228`, `D-073`, `internal/config/proxies.go`, `internal/httpapi/middleware.go`, `internal/enrollment/revoke.go`, `docs/control/README.md`, `docs/control/AUTH.md`, [`docs/e2e/scenarios/gateway-principals.md`](../e2e/scenarios/gateway-principals.md)):** Production either terminates TLS on `fvpn-control` and leaves `trusted_proxies` (`FVPN_TRUSTED_PROXIES`) empty (so `X-Forwarded-For` is ignored and pre-authentication buckets key on the TCP peer `r.RemoteAddr`), or sets `trusted_proxies` to the reverse proxy's source CIDRs; a proxy that connects from several addresses is several CIDRs (each source address as a `/32` or a covering prefix), each at least `/8` (IPv4) or `/32` (IPv6); `0.0.0.0/0`, `::/0`, any shorter prefix, and IPv4-mapped IPv6 CIDRs are rejected by `config.ParseTrustedProxies` because `"trusting the world lets any peer choose its bucket"`; list proxy addresses only (an address inside a trusted CIDR is treated as a hop and skipped during the rightmost `X-Forwarded-For` walk, while `X-Real-IP` and RFC 7239 `Forwarded` stay ignored); under `#190`'s parse rule for `r.RemoteAddr` and `X-Forwarded-For`, bracketed input is never split, an unbracketed multi-colon string is parsed whole before a trailing port is removed, and eight hextets written with a zero-width `::` (`2001:db8:1::2:3:4:5:6`) are `2001:db8:1:2:3:4:5:6`, `/64` `2001:db8:1:2::/64`; on the agent listener (`:9443`), `X-Forwarded-For` is never read and the agent-listener ingress key is the verified leaf certificate's `urn:fvpn:node:<uuid>` URI SAN (`node:<uuid>`, so every still-usable serial of a node shares one burst during renewal overlap, with `sha256(leaf.Raw)` as the certificate-fingerprint fallback only for a verified leaf without that SAN, `#215`; taken with the class concurrency slot before `AuthenticateAgent`, while no verified chain is `401` before the limiter and inserts nothing), so an address-rewriting proxy does not choose the bucket; and replicas do not share in-memory limiter state, so replicas multiply the per-process budgets. By contrast (`D-073`, `#228`, `db/migrations/00187_identity_roaming_and_readiness_grace.sql`), cloned-identity roaming and interleaving detection (`D-072`, `#211`, `ObserveEndpointTx` in `internal/enrollment/revoke.go`) is durable in PostgreSQL `node_identity_endpoints` (`candidate_hash`, `candidate_first_seen_at`, `candidate_last_seen_at`) under a row lock (`SELECT ... FOR UPDATE`), so two `fvpn-control` replicas or a process restart never lose the roaming candidate. In the devstack lab (`#182`, `docs/e2e/scenarios/gateway-principals.md`), `control.json` sets `trusted_proxies` to the lab gateway's exact `/32` (`172.28.30.21/32` for `e2e`) and nginx appends `$proxy_add_x_forwarded_for`, verified by `gateway-principals` (`fvpn-e2e-nodeconfig http-burst`, `SECOPS-13`).

---

## 2. Repository `TEST ONLY` Inventory and Production Replacements (`§1`, `AGENTS.md §1, §3, §8`)

By engineering contract (`D-026`, `D-039`, `D-045`), no production binary compiles in signing keys or business defaults. Every `TEST ONLY` value present in repository examples, test fixtures (`*test`), or `deploy/devstack` must be replaced before production startup:

| Repository Location | Setting / Artifact | `TEST ONLY` Value in Repo | Production Replacement |
|---|---|---|---|
| `docs/control/config.example.json` | `public_origin`, `oidc_issuer`, `oidc_client_id` | `https://portal.example.invalid`, `https://idp.example.invalid`, `portal-example` | Real HTTPS portal origin (`https://vpn.example.com`), production OIDC issuer URL, and confidential OAuth client ID |
| `docs/members/config.example.json` | `live_mode` | `false` | `true` (enforces the Stripe live-mode event check in `Stripe.ParseEvent`) |
| `docs/members/config.example.json` | `price_ids` | `["TEST-ONLY-price-reference"]` | Approved live Stripe Price IDs (must match active `plan` policy payload [`price.provider_price_ref`](../../contracts/schemas/policies/plan-payload.schema.json)) |
| `docs/members/config.example.json` | `vault_active_key`, `vault_key_files` | `"TEST-ONLY-v1"`, `/run/secrets/TEST-ONLY-billing-vault-key` | Production key ID (e.g., `"vault-prod-2026-01"`) pointing to a `0600` file containing 32 bytes of CSPRNG output |
| `docs/members/config.example.json` | `grace_seconds`, `trial_max_seconds`, `grant_max_seconds` | `259200`, `604800`, `31622400` | Explicit business-approved durations (see [`calibration.md`](calibration.md)) |
| `internal/nodes/nodestest/config.go` | `netbird_deployment`, `netbird_token_file` | `"TEST ONLY"`, `"TEST ONLY synthetic token"` | Production deployment identifier (e.g., `"prod-main"`) and restricted NetBird service-user PAT file (`0600`) |
| `internal/nodes/nodestest/config.go` | `certificate_seconds`, `renewal_overlap_seconds`, `bootstrap_seconds`, `online_seconds`, `stuck_seconds` | `86400`, `300`, `60`, `180`, `600` | `online_seconds` is both the fleet online window and the central receipt-age offline threshold; calibrate production PKI and liveness windows (e.g., 7–30 day node certs with 24–72h overlap; see [`calibration.md`](calibration.md)) |
| `internal/nodes/nodestest/config.go` | `release_origins` | `["https://releases.example.invalid"]` | Exact HTTPS origin(s) of the immutable production release bucket (`["https://releases.example.com"]`) |
| `internal/nodes/nodestest/config.go` | `dns_resolver_ipv4`, `dns_resolver_ipv6` | `["100.64.0.53"]`, `["2001:db8::53"]` | Production AdGuard Home overlay listener IPs (at least 2 IPv4 addresses recommended per `§12.2`) |
| `docs/dns/config.example.json` | `upstreams`, `bootstrap_dns` | `["192.0.2.53:53", "[2001:db8::53]:53"]` | Production recursive upstream resolvers (`IP:port` literals only; never left to AdGuard defaults, `D-028`) |
| `internal/policies/policiestest/config.go` | `dns_upstream_profile` | `"TEST ONLY"` | Production upstream profile identifier matching `dns_profile` policy payloads (e.g., `"prod-recursive-v1"`) |
| `internal/usage/usagetest/config.go` | `signing_config_file` | Temp dir `usage-vault` | `/var/lib/fvpn/staging-authority/vault` (persistent `0700` directory outside PostgreSQL backup scope) |
| `tests/e2e/cmd/fvpn-e2e-prepare/main.go` | `host_reserve_bps` in `agent.json` | `1000000` (1 Mbps) | Measured host control-plane reserve per node NIC capacity (e.g., `20000000` for 20 Mbps; mandatory `> 0`, exits `64` if omitted, `D-034`) |
| `tests/e2e/cmd/fvpn-e2e-prepare/main.go` | `test_mode`, `test_exempt_v4` in `agent.json` | `true` | Omit or set `false` (`test_exempt_v4` is rejected by `fvpn-agent` when `test_mode` is `false`) |
| `tests/e2e/cmd/fvpn-e2e-prepare/main.go` | `-grace-seconds N` (`FVPN_E2E_GRACE_SECONDS`, `#182`, `SECOPS-04`) in `members.json` | `0..31622400` (default `0`, writes `grace_reason = "TEST ONLY finite grace override"` when `> 0`) | Lab-only prepare option (requires `E2E_RESET=1` or restarting both `fvpn-control` and `fvpn-worker`); set explicit business-approved `grace_seconds` and `grace_reason` in `/etc/fvpn/members.json` (`calibration.md`) |
| `node/updater/host.go` | `allow_loopback`, `allowed_artifact_origins` in `updater.json` | `true` / lab RFC1918 exemptions | Keep `allow_loopback: false` outside isolated `TEST ONLY` loopback tests. Preserve the installer-generated exact control origin in `allowed_artifact_origins`, including for private/CGNAT update-result delivery. Use `[]` only when no artifact, manifest or result origin requires a private/CGNAT exception; an origin entry never permits loopback or every private address (`D-046`). |
| `internal/dnspolicy/cmd/bootstrap/main.go` | AdGuard admin password | `"testonly-<hex>"` | A high-entropy username/password pair for each resolver target, under the [node credential rules](../node/README.md#configuration). A resolver that sets `credentials_file` uses that file's pair; a resolver that leaves it empty uses the shared pair in `dns.resolver_credentials_file`. Several resolvers may name one file. An agent built before #547 rejects `credentials_file`, so upgrade the agent before using it. |
| `contracts/vectors/*.json` | Ed25519 seed vectors | `"TEST ONLY - NOT A SECRET"` | Explicit [staging initialization](../pki/initialize.md) via `fvpn-vault-init`; separate offline `fvpn-release keygen` ([release process](../updates/release-process.md)). Production custody and anti-rollback are not implemented by FileProvider. |

With `test_mode` enabled, `fvpn-agent` prints this line once on standard error when `enroll`, `run` or `step` loads the configuration.

`TEST ONLY. test_mode requires isolated state_dir, identity_dir, journal_dir and test_timing_path.`

With `allow_loopback` enabled, `fvpn-updater` prints this line once on standard error when `run`, `recover`, `flush`, `apply` or `seed` loads the configuration. The `status` command prints no notice.

`TEST ONLY. allow_loopback requires a separate lab journal, release tree and trust directory.`

After parsing flags, each simulated service (origin, idp, payment and control) prints this line once on standard error.

`TEST ONLY. This service uses simulated data and credentials from the isolated E2E stack.`

Before removing or writing anything, `fvpn-e2e-prepare` checks that `-state` names `.agent/e2e-state-<prefix>` under the checkout root for this prefix. A symbolic link above the root is fine. If present, `.agent` and the state directory must be real directories. An unsafe path produces this refusal on standard error.

`TEST ONLY. -state must be this prefix's isolated .agent/e2e-state directory without symlinks.`

---

## 3. PostgreSQL 17 Provisioning, Roles, and WAL Archiving (`§3.1`, `§15.4`, `§17.2`)

### 3.1 PostgreSQL 17 Server & WAL Archiving Configuration

Provision PostgreSQL 17 on a dedicated volume with TLS enabled and continuous WAL archiving to an off-host object store so point-in-time recovery (PITR) meets the RPO target (`≤ 15 minutes` for central control-plane tables, `§17.2`).

For repository configuration, credentials, backup scripts and scheduled units, see the [backup guide](../ops/backups.md).

The isolated verifier starts with its own PostgreSQL configuration, HBA and ident outside restored PGDATA, retaining only this restore’s validated pgBackRest recovery settings. It does not boot restored production configuration or certify a production restart; see [the isolated verification boundary](../ops/backups.md#21-postgresql-17-wal-archiving-fragment-deploybackuppostgresfvpn-archivingconf).

PostgreSQL's connection limit must cover each worker's pool, each control process's pool (the `db.Open` default is 10), the migrator, backup, administrative and other clients, and PostgreSQL's reserved connections. One control and one worker at the default concurrency have a combined pool maximum of 34 connections; these are maxima, not the number of connections already open.

The fragment below does not provision the repository by itself. [Walkthrough Step 5](first-deployment.md#step-5-provision-the-first-backup-before-enabling-timers) gives first-host pgBackRest provisioning, the initial stanza and base backup, and an isolated verification before the timers. PostgreSQL archiving receives the repository credentials from the systemd drop-in `deploy/backup/systemd/postgresql-archiver-env.conf`, which loads `/etc/fvpn/secrets/pgbackrest-repo.env` into the unit that runs the server (#569).

In `postgresql.conf` `[production only]`:

For a database on its own host, [walkthrough Step 4](first-deployment.md#step-4-provision-postgresql-roles-and-migrations) gives the operator procedure for database TLS: a server certificate from the operator server CA, `hostssl` rules that reject plain connections from the central host, and DSN files with `sslmode=verify-full` and `sslrootcert=/etc/fvpn/certs/db-ca.pem`. Provision and verify them before using these TLS examples.

Both `-check-config` and `-check-connections` reject a remote database host without verified TLS and never connect to it. The packaged systemd units run `-check-config` before each start. A direct start without that check logs one warning and continues to open the database. The walkthrough’s journal step still counts lines containing “without verified TLS”.

若遠端資料庫主機未使用可驗證伺服器憑證與主機名稱的 TLS，`-check-config` 與 `-check-connections` 都會拒絕該設定，且不會連線至該主機。套件提供的 systemd 服務單元會在每次啟動前執行 `-check-config`。若您略過檢查直接啟動，服務會記錄一次警告，再繼續連線至資料庫。操作指南中統計系統日誌內含「without verified TLS」行數的步驟仍然適用。

```ini
ssl = on
ssl_cert_file = '/etc/postgresql/17/main/server.crt'
ssl_key_file = '/etc/postgresql/17/main/server.key'
password_encryption = scram-sha-256

# Continuous WAL archiving (§17.2)
wal_level = replica
archive_mode = on
archive_timeout = 300s
archive_command = 'pgbackrest --stanza=fvpn archive-push %p'
max_wal_senders = 5
```

**Historical follow-up 10 measurement — AT30 passed again (#265), run `0e8ff9a4-4fa1-4154-ae35-847a5be4d985` (`0e8ff9a4`), product `d9e28f8`, on the shared development host:** pre-replay database RPO **95.507504 s**, post-replay service usage RPO **0 s**, protocol RTO **93.532554563 s**, total outage RTO **106.868537734 s**. These are shared-host measurements, not production objectives. Historical #242 and #221 measurements remain separately dated below. SECOPS-16/17 closed against #240 (`past_due` admitted only while `paid` stays true); SECOPS-20 closed against #241 (D-079); SECOPS-18/19 revalidated, SECOPS-05 retained, D-077 proved through HTTP. SECOPS-21 stays open. AT29/AT31 were deferred to devstack follow-up 15 exports; those exports do not by themselves promote the full AT cases. Source: [AT30 Follow-up 10 archive](../e2e/at/secops/history/follow-up-10/AT30.md) and [exact JSON](../e2e/at/secops/history/follow-up-10/restore-reconcile.json). Security-ops follow-up 11 (#274) archived all 104 files byte-identical under D-098; its live AT29 / AT31 / AT30 runs were not executed. D-103 assigns the existing `fvpn-w4-secops-*` namespace to follow-up 12.

**Historical live AT30 (`#242`, run `42396951-2d9a-49f4-95c3-45f33d9519d5`, 2026-10-30 EDT): passed.** Isolated restore `7.17 s` with `6/6` checklist sections; `120.12 s` fail-safe negative without epoch rotation; retained replay `3/3` hashes with zero loss/duplicates/gaps; pre-replay DB RPO `90.301 s`, service RPO `0 s` / `0 B`, protocol RTO `112.35 s`, total outage RTO `121.88 s`. D-076 fenced the T0..T1 revoked device, an old idempotency replay kept the fence, fresh re-grant restored counted forwarding, and both the centrally revoked and newly enrolled negatives behaved correctly (SECOPS-18). During the hold, `node_observations.report_payload.usage` and `fvpn-agent usage snapshot` showed three unacked events / `2352` payload bytes, then zero after replay (SECOPS-19). The run predates the admin HTTP route and `NodeDetail.usage_outbox`; it exercised service-level re-authorization. See [restore drill §2.6](restore-drill.md#26-historical-follow-up-10-measurement--at30-passed-265) and [`docs/e2e/at/secops/AT30.md`](../e2e/at/secops/AT30.md) for the evidence and the separate historical #221 values.

After `complete-recovery`, **review devices fenced as authorization-unconfirmed and re-authorize explicitly** where the member is entitled (`D-076`, `D-077`, `D-081`, `#227`, `#238`, `#244`, `#247`). List them with `GET /api/v1/admin/devices?authorization_unconfirmed=true`; `authorization_unconfirmed_since` is the fence time. Use `POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize` (admin session, CSRF, fresh `Idempotency-Key`, no body). It returns `202` `member.device_authorize`, including the existing operation for an underlying authorized device; confirm `status: authorized` and `authorization_unconfirmed: false` after worker sync. Errors include `409 STATE_CONFLICT` for revoked devices and `409 DEVICE_LIMIT_REACHED`. Entitlement restoration does not clear the fence; re-authorization or revocation does. Migration `db/migrations/00188_device_authorization_fences.sql` stores the fence; correlate `device.authorization.external_withdrawal`, the worker log `device authorization unconfirmed during ledger restore`, and `fvpn_device_restore_fence_decisions_total`. See [Phase 6.3](restore-drill.md).

Portal follow-up 16 (#255) supplies `/admin/devices` with authorization-unconfirmed, status and member filters, filter-bound cursors, a confirmed Re-authorize action, a neutral receipt for an existing operation, and a separate paginated read-back until the grant is visible. The node detail also has the usage-outbox block. Operators may use the portal page or the API above; a 202 receipt alone is not a completed grant.

**SECOPS-21 remains open. Symptom:** security-ops follow-up 10 (#265) saw first post-restore offer generation `11` while the node retained `14`, despite #245's floor over `nodes.desired_config_generation`, `nodes.applied_config_generation` and stored desired-state history. Older offers raise `ErrStaleGeneration`. **Rule (D-095, #270):** stop control/worker, restore T0, and freeze-ingest before starting either service on the restored database. The compiler holds the first post-restore compile until a fresh observation from the current incarnation arrives after `usage_ledger_state.mode` left `normal`. The observable hold is `pending fresh observation after restore` (retryable `503 DEPENDENCY_UNAVAILABLE`, node drift `desired_state_restore_observation`, operation step `fresh_observation`). **Verification:** after a fresh applied `14` report, require first new offer `15`, node acceptance without `ErrStaleGeneration`, then a separate applied ACK and converged `config_generation.desired` / `config_generation.applied`. Completing recovery alone must not release the hold. D-099 is fixed at the HTTP layer in wire-nodes follow-up 29 (#277). `CompileTx` always proposes `max(desired, applied, stored)+1`; cache reuse is allowed for the cached generation or its ordinary one-step proposal only when no higher applied/stored generation exists and no restore observation is outstanding. Policies follow-up 8 (#286) promotes `TestAT30_D095_HTTPRestoreCacheProbe`: the exact 503 hold precedes offer `15` above retained `14`; the pre-#277 negative control fails with `304 / generation 11`. The fixture ACKs are simulated. Do not close SECOPS-21 from the compiler tests alone. Live closure requires the first delivered offer, a matching node-local accepted envelope/ETag, successful application and a separate real applied ACK; absence of a stale-generation log is insufficient. See the [HTTP fix note](../nodes/2026-10-31-secops-21-handover.md) and [live closure checklist](../policies/2026-10-31-secops-21-handover.md).

### 3.2 Least-Privilege Database Roles (`docs/db/README.md`)

Never run `fvpn-control` or `fvpn-worker` as `postgres` superuser. The six accounts below describe the role contract (`§15.3`, `§17.3`); `fvpn-migrate grants` in §3.3 applies the tested grant set that implements it (#583, [runtime grants](../../db/grants/README.md)).

| Role | Used By | Purpose |
|---|---|---|
| `fvpn_migrator` | `fvpn-migrate up`, `fvpn-migrate grants` | Schema owner; creates tables, functions, and base triggers (`db/migrations/*.sql`, one goose version per file). |
| `fvpn_control` | `fvpn-control`, and `fvpn-netbird-inventory`, `fvpn-netbird-bootstrap`, `fvpn-billing-inventory`, `fvpn-fup-admin` and `fvpn-member-admin` with control's DSN | CRUD on operational tables; `INSERT` + `SELECT` on `audit_events` and `usage_events` (no `UPDATE`/`DELETE` on append-only tables, `F-02`–`F-04`). |
| `fvpn_worker` | `fvpn-worker` | Claims `outbox_events`, reconciles NetBird/Stripe, publishes DNS resolver documents and refreshes threat feeds in `dns_feed_contents` and `dns_feed_refresh_state`, updates `usage_rollups`. |
| `fvpn_retention` | `fvpn-retention-purge` | Executes `SELECT purge_retained(...)` (`F-03`) for eligible `usage_event_payloads`, `audit_events` and `usage_rollups`, and clears closed members' personal fields (`closed_members`, #600), while recording an audit row; `fvpn-retention-purge.timer` runs it daily (#577). It does not purge service logs, which the journald drop-in keeps for 7 days (#578). |
| `fvpn_recovery` | `fvpn-usage-admin` | Executes usage ledger freeze, epoch rotation (`usage_recovery_records`, `usage_ledger_epochs`), and adjustments, and reads the recovery readiness report. |
| `fvpn_backup` | `pg_dump` / read-only verification | Logical read-only role (`pg_read_all_data`, granted once below by the cluster administrator). Physical pgBackRest uses the local `postgres` OS/cluster account over the Unix socket; see [backup roles](../ops/backups.md#23-least-privilege-database-roles-docshandoverdeploymd-32-docsdbreadmemd). |

Create the database and roles `[production only]`:

```sql
-- [mechanical-check: cluster-role-ddl]
CREATE DATABASE fvpn;
\c fvpn

CREATE ROLE fvpn_migrator WITH LOGIN PASSWORD 'REPLACE_WITH_SCRAM_SECRET_1';
CREATE ROLE fvpn_control  WITH LOGIN PASSWORD 'REPLACE_WITH_SCRAM_SECRET_2';
CREATE ROLE fvpn_worker   WITH LOGIN PASSWORD 'REPLACE_WITH_SCRAM_SECRET_3';
CREATE ROLE fvpn_retention WITH LOGIN PASSWORD 'REPLACE_WITH_SCRAM_SECRET_4';
CREATE ROLE fvpn_recovery WITH LOGIN PASSWORD 'REPLACE_WITH_SCRAM_SECRET_5';
CREATE ROLE fvpn_backup   WITH LOGIN PASSWORD 'REPLACE_WITH_SCRAM_SECRET_6';

GRANT ALL PRIVILEGES ON DATABASE fvpn TO fvpn_migrator;
ALTER SCHEMA public OWNER TO fvpn_migrator;
GRANT pg_read_all_data TO fvpn_backup;
```

The last statement stays with the cluster administrator: only a role with `ADMIN` on the predefined role `pg_read_all_data` can grant it, so `fvpn-migrate grants`, which runs as the schema owner, cannot (#604, [runtime grants](../../db/grants/README.md#applying-it)).

Provision separate runtime DSN files readable by the `fvpn` service user, each
with mode `0600`: `/etc/fvpn/secrets/database-control.url` uses `fvpn_control`,
and `/etc/fvpn/secrets/database-worker.url` uses `fvpn_worker`. The service
units in §7.2 select these files with `FVPN_DATABASE_URL_FILE`; the shared
`control.json` in §6.1 defaults to the control file.
`fvpn-retention-purge.service` selects `/etc/fvpn/secrets/database-retention.url`,
which uses `fvpn_retention` ([walkthrough Step 4](first-deployment.md#step-4-provision-postgresql-roles-and-migrations), #577). Keep the `fvpn_migrator`
DSN as a separate operator credential, supplied only to the migration commands
below. Never put it in either runtime DSN file or runtime service environment,
and leave `migrate_on_start: false` for normal service startup.

### 3.3 Running Forward Migrations (`fvpn-migrate`)

For an existing deployment, first run the [identity duplicate pre-check and remediation procedure](operator-guide.md#73-identity-continuity-client-rotation-and-duplicate-pre-check-d-052-134-137-139-docscontrolauthmd-docsmembersreadmemd). Historical duplicate issuer/subject groups block the uniqueness migration; there is no automatic merge.

Build and run `fvpn-migrate` using `FVPN_DATABASE_URL` (`fvpn-migrate` never logs or prints connection credentials):

`[Verified on dev/test stack]`
Provision database TLS and distribute the client CA before using the migrator DSN below, as in [walkthrough Step 4](first-deployment.md#step-4-provision-postgresql-roles-and-migrations); [§3.1](#31-postgresql-17-server--wal-archiving-configuration) gives the server settings.

```bash
CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -o /usr/local/bin/fvpn-migrate ./internal/db/cmd/fvpn-migrate

FVPN_DATABASE_URL="postgres://fvpn_migrator:PASSWORD@198.51.100.10:5432/fvpn?sslmode=verify-full&sslrootcert=/etc/fvpn/certs/db-ca.pem" \
  /usr/local/bin/fvpn-migrate up

FVPN_DATABASE_URL="postgres://fvpn_migrator:PASSWORD@198.51.100.10:5432/fvpn?sslmode=verify-full&sslrootcert=/etc/fvpn/certs/db-ca.pem" \
  /usr/local/bin/fvpn-migrate status
```

Expected output (`fvpn-migrate status` must list every file in `db/migrations/*.sql` — one goose version per file, including `00006` which aligns `purge_retained()` audit rows with canonical `<resource_type>:<uuid>` format per `D-035` — as `applied`):

```text
current_database="fvpn"
00001 applied
...
<last file> applied
```

`fvpn-migrate -h` prints usage on stderr and exits 0. A connection failure
gives the reason after `database connection failed`. If `up` fails on a
migration, stderr identifies the file, the database refusal and SQLSTATE
when available, the rollback and any earlier migrations that remain applied.
A missing version below an applied one stops `up` before it changes anything.
Investigate the history before proceeding. For a newer recorded version,
`status` and `up` can still exit 0 with a `note:` on stderr naming both
versions. Use the binaries from the release that migrated the database.

After migrations complete, apply the runtime grants as the schema owner. Run this again after every later `fvpn-migrate up`, because a new table gives no runtime role any privilege until then:

```bash
FVPN_DATABASE_URL="postgres://fvpn_migrator:PASSWORD@198.51.100.10:5432/fvpn?sslmode=verify-full&sslrootcert=/etc/fvpn/certs/db-ca.pem" \
  /usr/local/bin/fvpn-migrate grants
```

On a fresh PostgreSQL 17 database, `fvpn-migrate grants` after `fvpn-migrate up` reports these counts, including `device_peer_observations` for control and the worker. This example precedes the separate cluster grant for backups.

```text
current_database="fvpn"
runtime grants applied
fvpn_control tables=87
fvpn_worker tables=75
fvpn_recovery tables=27
fvpn_retention tables=0
fvpn_backup pg_read_all_data=false
```

After the one-time grant in §3.2, expect `true`. The last line checks that membership with `pg_has_role(..., 'USAGE')`. It reads `false` when the grant is missing or was made `WITH INHERIT FALSE`; the command then prints a warning naming the statement to run as the cluster administrator, and still exits 0, so read the line (#604).

`fvpn-migrate grants` (#583) runs [`db/grants/runtime.sql`](../../db/grants/runtime.sql) in one transaction. The command holds the migration advisory lock from the migration-state check through commit. It first revokes every table, sequence and function privilege the runtime roles hold in `public`, which also removes the broad staging grants that earlier revisions of this runbook applied, and then grants each role only the table and column privileges its own service's SQL needs, including the tables its trigger functions touch ([runtime grants](../../db/grants/README.md)). Control may update only the sequence columns of `usage_checkpoints` and the revocation columns of `fup_member_overrides`; only `fvpn_recovery` can change `usage_checkpoints.ledger_epoch` and `usage_ledger_state.current_epoch` and `mode`; the worker cannot write `usage_checkpoints` and only reads `worker_hold`; `fvpn_retention` holds only `EXECUTE` on `purge_retained`; `fvpn_backup` reads through the `pg_read_all_data` membership from §3.2, which the file does not grant. No role receives `TRUNCATE`, `REFERENCES`, `TRIGGER`, ownership, a role membership or `CREATE` on the schema, so the schema owner, which is not a superuser, can apply every statement; an integration test applies it that way (#604). A database refusal while applying the file rolls the transaction back and prints its SQLSTATE. The `db/grants` integration tests plan every service statement under its roles and check the [database privilege contract](../db/README.md#roles-grants-and-retention). Base triggers in `00004_guards.sql` (F-02, F-03, F-04) still guard `UPDATE`, `DELETE` and `TRUNCATE` on `audit_events`, `usage_events` and `usage_samples` whatever the grants, and the append-only guard still permits only authorized retention deletes on its listed targets.

`grants` applies nothing with pending migrations or a newer database.
For SQLSTATE `42704` create the runtime roles. For `42P01` or `42703` run
`fvpn-migrate up` first. If the connection fails at commit, either all
grants took effect or none did. Repeating `grants` is safe. A failed
read-back after commit leaves the grants applied.

---

## 4. External Dependencies Setup

### 4.1 OIDC Provider (`§9.1`, `§16.1`, `D-052`, `docs/control/AUTH.md`, `docs/members/README.md`, `docs/e2e/README.md`)

1. Configure a single OIDC issuer (`https://id.example.com`) shared by the Portal (`fvpn-control` / `fvpn-worker`) and NetBird (`§2 [S36]`, `§7.3`, `§9.1`, `§15.2`, `D-052`):
   Carried gap: the configured confidential-client secret at `/etc/fvpn/secrets/oidc.secret` must be supplied for control startup; the repository has no production secret-delivery procedure for this path. See the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps).
   - **Portal Client (`oidc_client_id`)**: Confidential client using Authorization Code + PKCE (`S256`).
     - Allowed Redirect URI: `https://vpn.example.com/auth/callback`
     - Subject identifier type: `public` (non-pairwise). The worker's `devices.discover` handler lists NetBird users (`GET /api/users`), excludes service and blocked accounts, and matches the observed NetBird user ID to `identity_bindings.subject` under `oidc_issuer`, writing `netbird_user_bindings` with `mapping_proof = "shared_issuer_public_subject:" + oidc_issuer` (`docs/members/README.md`). Pairwise or unknown subjects fail closed as `identity_unmapped` (`fvpn_netbird_identity_discovery_total{result="identity_unmapped"}`) and are excluded from `GET /api/v1/member/devices`; matching email addresses or display names is never used as identity evidence.
     - **Lab vs. production issuer note (`docs/e2e/README.md`):** In `deploy/devstack`, `netbird-server:0.82.0` uses its embedded Dex issuer (`https://netbird.example.invalid/oauth2`) and a lab token adapter (`tests/e2e/cmd/fvpn-e2e-idp`) that re-signs portal callback tokens with `TEST ONLY` `roles` and `amr: ["mfa"]`. Production deployments must configure an external OIDC provider shared by both portal and NetBird with real WebAuthn/TOTP MFA.
   - **Admin Role Claim & MFA (`§9.1`, `§16.1`)**:
     - Emit claim `roles` containing `"admin"` (or configure `admin_claim` and `admin_value` in `control.json`).
     - Enforce MFA at the IdP for administrators and emit `amr: ["mfa"]` (or a configured `mfa_acr` value). `/auth/login?role=admin` redirects to the IdP; the callback rejects an admin login with `403 FORBIDDEN` if neither `mfa_amr` nor `mfa_acr` matches (see [browser authentication](../control/AUTH.md)). `fvpn-control` requires re-authentication within `recent_auth_seconds` (`900s`) for high-risk mutations (`POST /api/v1/admin/nodes/{node_id}/revoke`, `DELETE /api/v1/admin/nodes/{node_id}`, `POST /api/v1/admin/update-batches`, `POST /api/v1/admin/policies/{definition_id}/activate`).

Keep `oidc_issuer` canonical and identical for control, worker, and NetBird identity discovery (`internal/members/issuer/issuer.go`, `docs/members/README.md`): lowercase `http`/`https` scheme and host, no default `:80`/`:443` port, no userinfo/query/fragment, and no **literal** trailing slash (`issuer.Canonical` trims only literal trailing `/` from the escaped path and preserves percent-encoded trailing slashes such as `%2F` or `%2f`, so `issuer.Validate` rejects non-canonical strings at startup and an issuer ending in `%2F` remains distinct from the unencoded path, `#139`). A portal client-ID rotation updates `identity_bindings.client_scope` in place and preserves the existing member identity (`#134`, `#137`); see [identity continuity and login role migration](operator-guide.md#73-identity-continuity-client-rotation-and-duplicate-pre-check-d-052-134-137-139-docscontrolauthmd-docsmembersreadmemd) and [control rate limiters](operator-guide.md#74-control-rate-limiters-and-dedicated-operation-classes-d-060-141-145-152-165-169-170-174-190-203-215-docscontrolreadmemd-docscontrolauthmd-internalconfigconfiggo-internalconfigproxiesgo-internalhttpapimiddlewarego-internalhttpapijsondocgo).

### 4.2 NetBird CE (`0.82.0` Management, Signal, Relay, STUN) (`§7.1`, `§7.2`, `docs/netbird/VERSIONS.md`)

1. Pin the server image to `netbirdio/netbird-server:0.82.0` (`sha256:7b5b53b2dc8bc25639f791cf72d47cf86911894ff3f8a97cb79bab9be958109c`) and dashboard `netbirdio/dashboard:v2.96.0`.
2. Configure `/etc/netbird/config.yaml` with persistent storage, TLS via reverse proxy (`https://netbird.example.com`), and the shared OIDC issuer `[production only]`:
   ```yaml
   server:
     listenAddress: ":8080"
     exposedAddress: "https://netbird.example.com"
     stunPorts: [3478]
     metricsPort: 9090
     healthcheckAddress: ":9000"
     logLevel: "warn"
     logFile: "console"
     authSecret: "REPLACE_WITH_64_HEX_CSPRNG"
     dataDir: "/var/lib/netbird"
     disableAnonymousMetrics: true
     disableGeoliteUpdate: true
     auth:
       issuer: "https://id.example.com"
       dashboardRedirectURIs:
         - "https://netbird.example.com/nb-auth"
         - "https://netbird.example.com/nb-silent-auth"
       cliRedirectURIs:
         - "http://localhost:53000/"
     store:
       engine: "sqlite"
       encryptionKey: "REPLACE_WITH_BASE64_32_BYTE_KEY"
   ```
3. **Mandatory Security Baseline (`§7.1`, `ISO01`)**:
   - Create a dedicated NetBird **Service User** with the `admin` role and generate a Personal Access Token (PAT). Write the PAT to `/etc/fvpn/secrets/netbird.token` (`chmod 0600`). Never place this token in `apps/portal` or on exit nodes.
   - Delete NetBird's built-in `Default` (`All-to-All`) access control policy before any member peer joins. `fvpn-netbird-bootstrap remove-default-policy` calls `internal/netbird.Client.RemoveDefaultPolicy`, and `fvpn-netbird-bootstrap access` calls `BootstrapAccess` to create the DNS access policies and nameserver group ([walkthrough Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) and [Step 16](first-deployment.md#step-16-wire-the-adguard-home-resolver), #571). Member-to-member traffic must be blocked at both the NetBird control plane and the exit-node `inet fvpn` nftables data plane.

### 4.3 AdGuard Home Resolvers (`v0.107.59`) (`§12`, `docs/dns/BACKEND.md`, `docs/dns/PRIVACY.md`)

1. Deploy **two** AdGuard Home instances (`v0.107.59`, image digest `sha256:5d5e3aef39a8c8906a324f0c2da0a6123929e459b57c1e3f05e401dca5c7bf02`) reachable on the overlay network (e.g., `100.64.0.53` and `100.64.0.54`). Two dedicated resolvers are the specification's recommended starting point for resilience (`§12.2`). The code accepts one resolver; one has no redundancy.
   Carried gap: production AdGuard bootstrap, service installation and host-local/overlay listener wiring are not provided here. The agent only applies to its configured host-local targets; the settings below alone do not create those resolvers. See the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps).
2. **Mandatory Privacy Hardening (`SEC02`, `§12.7`)**:
   Carried gap: the production service and listener provisioning needed to use this configuration is not supplied here; these settings alone do not start or wire the resolvers.
   - In `AdGuardHome.yaml` (`schema_version: 29`), ensure:
     - `querylog.enabled: false` and `querylog.file_enabled: false` (never log member DNS queries to disk or memory).
     - `statistics.enabled: false`.
     - `dns.anonymize_client_ip: true`.
     - `dns.fallback_dns: []` (never fall back to unconfigured public resolvers).
     - `filtering.filtering_enabled: true`, `filtering.protection_enabled: true`, `filtering.blocking_mode: nxdomain`.
   - Bind the directory `/opt/adguardhome/conf` (not the single file) when running under Docker so atomic `AdGuardHome.yaml` rewrites succeed.

### 4.4 Immutable Release Origin (`§13.3`, `§16.2`)

1. Provision an HTTPS origin (`https://releases.example.com`) backed by object storage or an immutable file server.
2. Enable write-once / object-lock rules so existing paths under `/<release_id>/*` cannot be overwritten.
3. Nodes only require outbound HTTPS `GET` access to `https://releases.example.com`; the release signing private key never touches the origin server or central API servers.

---

## 5. Key Ceremonies (`§6.4`, `§13.3`, `§16.2`, `§17.3`, `docs/pki/rotation.md`)

### 5.1 Central Signing Vault & Node CA Ceremony (`FileProvider`)

The central signing directory (`/var/lib/fvpn/staging-authority/vault`, mode `0700`) stores six central key purposes outside PostgreSQL backups (`§16.2`, `§17.2`):
- `node-ca` (ECDSA P-256): Signs node mTLS client certificates (`§6.4`).
- `bootstrap-secret` (AES-256-GCM): Encrypts one-time NetBird setup keys at rest in PostgreSQL (`§6.2`).
- `desired-state` (Ed25519): Signs node desired-state envelopes (`§14.7`).
- `lease` (Ed25519): Signs node serving leases (`§15.3`, `§16.3`).
- `recovery` (Ed25519): Signs usage checkpoint envelopes returned on `GET /api/v1/agent/usage-checkpoint` (`§10.8`, `§17.3`).
- `ledger-epoch` (Ed25519, **central-only**): Signs `usage_recovery_records` when rotating `ledger_epoch` (`§17.3`). Never exported into the node trust bundle.

### 5.2 Offline Release Signing Key Ceremony (`fvpn-release keygen`)

On an isolated build/release workstation (never on a central server or exit node), generate the Ed25519 `release` signing key and export its initial public trust store:

`[Verified on dev/test stack]`
```bash
CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -o /usr/local/bin/fvpn-release ./packaging/release/cmd/fvpn-release

/usr/local/bin/fvpn-release keygen \
  -key-id release-prod-2026-01 \
  -out /secure/offline/release-prod-2026-01.key.json \
  -trust-out /tmp/release-trust.json \
  -not-before 2026-01-01T00:00:00Z \
  -not-after 2027-01-01T00:00:00Z
```

Output:
```text
key_id=release-prod-2026-01
purpose=release
fvpn-release: private key stays on the build machine; do not copy it to nodes
```

### 5.3 Initializing the Central Vault and Pinning the Release Public Key

Carried gap: production custody and independent anti-rollback are not implemented. The following ceremony is for staging FileProvider only. See the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps).

For explicitly configured **FileProvider staging** environments, follow the [local vault initialization guide](../pki/initialize.md#prepare-the-inputs): build the PKI tools, prepare an operator-owned persistent parent directory, choose explicit key/CA windows, and independently verify the offline release public root. Production custody and anti-rollback are not implemented; FileProvider cannot detect whole-directory rollback or support divergent replicas ([rotation and restore](../pki/rotation.md)).

Run as the intended service account, using the prepared staging configuration and a destination that does not exist:

```bash
bin/linux_amd64/fvpn-vault-init \
  -config /secure/staging/ceremony.json \
  -out /var/lib/fvpn/staging-authority
bin/linux_amd64/fvpn-vault inspect \
  -vault /var/lib/fvpn/staging-authority/vault -check-keys
bin/linux_amd64/fvpn-vault export-trust \
  -vault /var/lib/fvpn/staging-authority/vault \
  -out /var/lib/fvpn/staging-authority/node-trust-export.json
```

Use the binary for the host architecture. The initializer creates six central keys, the matching self-signed node CA, the pinned release public root, `trust.json` and `receipt.json`. Inspection with `-check-keys` checks current active central key use; export reads public metadata only and requires a new output file outside the vault whose parent exists. See [key-use inspection](../pki/inspect.md#key-use-inspection) and [public trust export](../pki/inspect.md#public-trust-export).

Map the generated outputs explicitly, as described in [initialization](../pki/initialize.md#initialize-and-inspect):

- The generated `vault/` directory becomes `nodes.json:provider_directory` and `usage.json:signing_config_file`, both pointing at the same current authority.
- The generated `agent-ca.pem` becomes `nodes.json:ca_certificate_file` and `control.json:agent_ca_file`; use the receipt's `ca_key_id` as `nodes.json:ca_key_id`. This is the node client-certificate CA, not the server TLS certificate or the node's server trust file. A [node CA rollover](../pki/rotation.md#node-ca-rollover) needs the two settings in separate files, because `ca_certificate_file` holds exactly one certificate and the agent bundle holds the old and the new CA during the rollover; a separate copy for `ca_certificate_file` from the start saves a restart then (#624, #625).
- Deliver `trust.json` or the fresh export through an authenticated channel as the agent's `trust_bundle`; the installer uses `--trust-bundle` and defaults `--desired-trust` to that bundle. Keep the offline release public root as the installer's `--trust` input. See [Node trust files](../node/install.md#node-trust-files).

The initializer does not write the runtime JSON configurations or install services. Select runtime certificate and renewal windows separately. Its directories are mode `0700` and files mode `0600`, subject to the invoking umask; verify the intended service account can access the selected paths. A receipt, inspection or export proves local operations at its timestamp, not deployment or node adoption.

---

## 6. Central Configuration Files (`D-026`, `D-045`)

With the §7.2 service configuration, both processes read `/etc/fvpn/control.json`. Both units check the members, DNS, nodes, policies and usage files before startup. Control loads members, nodes, policies and usage at runtime. The worker also loads DNS. Loaded domain configuration files reject unknown JSON fields, trailing data and missing files with a setting error; see [Central composition](../control/COMPOSITION.md).

Use regular files of at most 1 MiB each for the main, members, DNS, policies and usage JSON files, the control TLS certificate chain, key and agent CA bundle, each active or retired node CA certificate, and `database_url_file`. The nodes JSON limit is 65,537 bytes. Whitespace counts. Set `installer_seconds` and `preinstalled_seconds` to 60–2,592,000 and supply 1–16 `return_urls` beginning with lowercase `https://`, each at most 2,048 bytes.

請您使用一般檔案。主設定、會員、DNS、政策與用量的 JSON 檔、控制服務的 TLS 憑證鏈、私密金鑰與代理程式 CA 憑證組合、每張現用或已停用的節點 CA 憑證，以及 `database_url_file`，每個檔案上限為 1 MiB。節點 JSON 檔上限為 65,537 位元組，空白字元也計入大小。請您將 `installer_seconds` 與 `preinstalled_seconds` 設為 60 至 2,592,000 秒，並在 `return_urls` 填入 1 至 16 個以小寫 `https://` 開頭的網址，每個網址最多 2,048 位元組。

PostgreSQL uses the explicit DSN first, then the selected service section, environment settings and defaults. A DSN can override `PGSERVICE` and `PGSERVICEFILE`. If the effective password is empty, pgx consults the selected password file even on a Unix socket. To suppress the lookup, set `passfile=''` in a keyword DSN or add `passfile=` to the URI query. An empty environment variable does not suppress `~/.pgpass`. A selected `/dev/null` is a device and fails preflight.

Use regular files of at most 1 MiB each for the selected service and password files, CA, client certificate and key, including home defaults. Socket-only connections skip TLS files. For TCP, pgx v5.11.0 reads the root CA even with `sslmode=disable` but skips the client pair unless `sslrootcert=system` forces `verify-full`. When Go system roots apply, preflight also checks `SSL_CERT_FILE` and eligible files directly in each `SSL_CERT_DIR` directory. Go manages OS defaults and the trust cache.

Use brackets only for IPv6 literals in a PostgreSQL URI. Malformed bracketed hosts are refused before driver parsing. Preflight checks file identity, size, mode and modification time around parsing. Keep paths and parent directories protected and stable through startup and TLS use. The driver reopens files, so a temporary swap, a change preserving metadata or a FIFO substituted after a check can still escape detection or block startup.

PostgreSQL 設定依序採用連線字串（DSN）、選定的服務區段、環境變數與預設值。DSN 可覆寫 `PGSERVICE` 和 `PGSERVICEFILE`。若最後採用的密碼為空，即使走 Unix 通訊端，pgx 也會查詢密碼檔。要停用查詢，請在關鍵字格式的 DSN 設定 `passfile=''`，或在 URI 查詢參數中加入 `passfile=`。將環境變數留空仍可能選用 `~/.pgpass`。若選用 `/dev/null`，預檢會因它是裝置檔而拒絕。

選用的服務設定檔、密碼檔、根 CA、用戶端憑證與私密金鑰（含家目錄的預設檔案）都須為不超過 1 MiB 的一般檔案。只走 Unix 通訊端時略過 TLS 檔案。使用 TCP 時，即使設定 `sslmode=disable`，pgx v5.11.0 仍會讀取根 CA，並略過用戶端憑證與金鑰，但 `sslrootcert=system` 會強制使用 `verify-full`。使用 Go 系統信任根時，預檢也涵蓋 `SSL_CERT_FILE` 與 `SSL_CERT_DIR` 各目錄下符合條件的檔案。作業系統預設值與信任快取由 Go 管理。

PostgreSQL URI 的方括號只用於 IPv6 位址。格式有誤時會在驅動程式解析前拒絕。系統會在解析前後比對檔案身分、大小、模式與修改時間。請保護檔案與上層目錄，在啟動及使用 TLS 期間保持不變。驅動程式會自行重新開檔，短暫替換或保留中繼資料的更動仍可能未被察覺，檢查後若換成具名管道也可能阻塞。

### 6.1 `/etc/fvpn/control.json`

The front check and `public_origin` require an ASCII host. An empty explicit port, as in `https://vpn.example.com:`, uses port 443.

Carried gap: the Portal hosting procedure carried in §1 is needed for these endpoint settings to serve the complete browser flow. The installer takes the public listener as `--enroll-url` and the agent listener as `--control-url` (#565).

Carried gap: create the central configuration/secret directories and service account with the access required in §7.2 before installing this file; that provisioning procedure remains absent.

Carried gap: the product does not issue server TLS certificates or distribute authenticated server trust. Supply the referenced `tls.crt`/`tls.key` and distribute authenticated server trust before startup; `agent-ca.pem` is the separate node-client CA output from §5.3. See the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps). [Walkthrough Step 7](first-deployment.md#step-7-issue-tls-certificates-and-plan-their-renewal) gives an operator procedure that installs a pair from the operator's server CA and plans its renewal. Control exports the earliest expiry of the chain it serves and of `agent_ca_file` as `fvpn_control_tls_certificate_not_after_seconds` on its metrics listener (#570). Control rereads its own pair every minute and serves a renewed pair without a restart, and the `server` value follows it (#618). It rereads `agent_ca_file` on the same interval, so a node CA can be added or dropped without a restart, and the `agent_ca` value follows the bundle it takes (#620). With `public_origin_tls_check_seconds` set, control also connects to the `public_origin` host at startup and then on that interval, verifies the certificate the HTTPS front serves against the central host's system trust store, and exports its earliest expiry as `fvpn_control_public_origin_tls_not_after_seconds` and the result as `fvpn_control_public_origin_tls_check_success`. It checks the NetBird management host from `netbird_url` in `members.json` the same way and exports `fvpn_control_netbird_tls_not_after_seconds` and `fvpn_control_netbird_tls_check_success`, unless that host and port are `public_origin`'s (#616). It checks the identity provider host from `oidc_issuer` the same way and exports `fvpn_control_oidc_issuer_tls_not_after_seconds` and `fvpn_control_oidc_issuer_tls_check_success`, unless that host and port are `public_origin`'s or `netbird_url`'s (#631). The setting accepts 300 to 86400 seconds, and the check is off when it is absent ([walkthrough Step 7](first-deployment.md#step-7-issue-tls-certificates-and-plan-their-renewal), #602).

Carried gap: provisioning the OIDC client-secret file consumed by this control configuration is still required; see [§4.1](#41-oidc-provider-91-161-d-052-docscontrolauthmd-docsmembersreadmemd-docse2ereadmemd).

```json
{
  "public_address": ":8443",
  "agent_address": ":9443",
  "metrics_address": "127.0.0.1:9091",
  "public_origin": "https://vpn.example.com",
  "public_origin_tls_check_seconds": 3600,
  "tls_certificate_file": "/etc/fvpn/secrets/tls.crt",
  "tls_key_file": "/etc/fvpn/secrets/tls.key",
  "agent_ca_file": "/etc/fvpn/secrets/agent-ca.pem",
  "database_url_file": "/etc/fvpn/secrets/database-control.url",
  "oidc_issuer": "https://id.example.com",
  "oidc_client_id": "fvpn-portal-prod",
  "oidc_secret_file": "/etc/fvpn/secrets/oidc.secret",
  "admin_claim": "roles",
  "admin_value": "admin",
  "mfa_amr": ["mfa"],
  "mfa_acr": [],
  "recent_auth_seconds": 900,
  "session_idle_seconds": 1800,
  "session_absolute_seconds": 43200,
  "login_ttl_seconds": 300,
  "idempotency_seconds": 604800,
  "read_timeout_seconds": 15,
  "write_timeout_seconds": 30,
  "idle_timeout_seconds": 60,
  "shutdown_seconds": 30,
  "browser_body_bytes": 1048576,
  "agent_body_bytes": 1048576,
  "usage_body_bytes": 8388608,
  "webhook_body_bytes": 1048576,
  "max_concurrent": 128,
  "control_db_max_connections": 10,
  "max_rate_principals": 10000,
  "trusted_proxies": [],
  "ingress_rate": { "per_second": 20, "burst": 60 },
  "browser_rate": { "per_second": 10, "burst": 30 },
  "agent_rate": { "per_second": 5, "burst": 10 },
  "heartbeat_rate": { "per_second": 1, "burst": 5 },
  "lease_rate": { "per_second": 1, "burst": 5 },
  "usage_rate": { "per_second": 2, "burst": 10 },
  "anonymous_rate": { "per_second": 2, "burst": 10 },
  "worker_concurrency": 4,
  "worker_lease_seconds": 60,
  "worker_job_seconds": 40,
  "worker_poll_seconds": 1,
  "worker_attempts": 10,
  "worker_backoff_seconds": 1,
  "worker_backoff_max_seconds": 300,
  "migrate_on_start": false,
  "members_config_file": "/etc/fvpn/members.json",
  "nodes_config_file": "/etc/fvpn/nodes.json",
  "dns_config_file": "/etc/fvpn/dns.json",
  "policies_config_file": "/etc/fvpn/policies.json",
  "usage_config_file": "/etc/fvpn/usage.json"
}
```

Control opens a PostgreSQL pool of `control_db_max_connections` connections, 10 unless the file sets it (#666). It accepts 10 to 60: 10 is the pool control opened before the setting existed, and 60 is the worker's pool limit below. Control and the worker both read this file and both refuse a value outside 10 to 60 at startup: each logs `invalid startup setting` naming `control_db_max_connections` and exits with status 1 before reading its database secret. The worker's own pool does not depend on it. `FVPN_CONTROL_DB_MAX_CONNECTIONS` in a unit's environment overrides the file. Each connection added to it adds one to the [connection budget](first-deployment.md#step-4-provision-postgresql-roles-and-migrations). `fvpn_control_db_request_connections` and `fvpn_control_db_multi_connection_requests_total` show how many connections each control request holds at once and which routes hold more than one (#668, [Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units)). Control opens at most one command transaction fewer than this size, so commands that take a second connection cannot hold every connection and wait on one another for one (#670).

The worker sizes its PostgreSQL pool using `worker_concurrency`, the largest connection peak registered by its event types, the peaks of its scheduled runners, and one connection for readiness. With the current registrations the maximum is 5 × `worker_concurrency` + 5: 25 at the default of 4. The pool limit is 60, so the largest accepted concurrency is 11 (a pool of 60). Configuration validation accepts larger values up to 1000, but the worker refuses 12 through 1000 at startup: it logs the budget error and exits with status 1 before reading its database secret.

### 6.2 `/etc/fvpn/members.json` (`members_config_file`)

Carried gap: create the central configuration/secret directories and service account with the access required in §7.2 before installing this file; that provisioning procedure remains absent.

Carried gap: production payment-provider/webhook setup and provisioning of the API key, webhook secrets and billing-vault key files below remain undocumented deployment work. The runtime reads these inputs; the example does not create them. See the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps).

```json
{
  "provider": "stripe",
  "api_key_file": "/etc/fvpn/secrets/stripe.key",
  "webhook_secret_files": [
    "/etc/fvpn/secrets/stripe-webhook-current.secret"
  ],
  "vault_active_key": "vault-prod-2026-01",
  "vault_key_files": {
    "vault-prod-2026-01": "/etc/fvpn/secrets/billing-vault-2026-01.key"
  },
  "live_mode": true,
  "price_ids": [
    "price_prod_standard_monthly"
  ],
  "return_urls": [
    "https://vpn.example.com/member/billing"
  ],
  "full_refund_policy": "revoke_original_period",
  "grace_seconds": 259200,
  "grace_reason": "payment_past_due_grace",
  "trial_max_seconds": 0,
  "grant_max_seconds": 2592000,
  "device_limit": 3,
  "portal_ttl_seconds": 60,
  "billing_lease_seconds": 120,
  "max_webhook_bytes": 1048576,
  "reconcile_seconds": 900,
  "device_sync_seconds": 60,
  "netbird_url": "https://netbird.example.com/api",
  "netbird_deployment": "prod-main",
  "netbird_token_file": "/etc/fvpn/secrets/netbird.token",
  "overlay_scope": "prod-overlay",
  "support_email": "support@example.com"
}
```

`full_refund_policy`, `grace_seconds`, `trial_max_seconds` and `billing_lease_seconds` in this example are owner decisions, not compiled defaults. [Prices, plans, and billing entitlements](calibration.md#11-prices-plans-and-billing-entitlements-51-9-21) names each one. `full_refund_policy` is `revoke_original_period` or `keep_original_period`; this example keeps `revoke_original_period`. Calibration's `test only` status means the repository example is not a silent default, and it leaves this choice in place. `grace_seconds` `259200` is Ted's `待決策` choice, the same duration as `72 * time.Hour` in `entitlement.TestConfig`; the accepted range is `0..31622400` seconds and `0` disables grace. `trial_max_seconds` `0` disables trials and is Ted's `待決策` choice for this production example. The [repository inventory](#2-repository-test-only-inventory-and-production-replacements-1-agentsmd-1-3-8) lists the TEST ONLY durations in `docs/members/config.example.json`, which are a different set from this choice. `billing_lease_seconds` `120` is the core team's choice within `1..600`. Calibration marks that setting `test only` because the repository fixture is a placeholder; this example's `120` is the chosen value.

The member billing page offers the plans `GET /member/me` lists in `checkout.plans`: every active plan for this provider whose `provider_price_ref` is in `price_ids` and whose stored price and device limit the page can show. It sends the chosen plan and a return address taken from `return_urls`: the first entry on the portal's own origin whose path is `/member/billing`, then any other entry on that origin, then the first entry. List the portal's billing page there, as this example does with `https://vpn.example.com/member/billing` for the `public_origin` `https://vpn.example.com`. If the response contains no return URLs the page hides both billing buttons. With no plan to offer it tells the member to contact support. The price the page shows is the plan payload's `price` (contract revision 16). Activating a plan does not compare it with the price the payment provider charges for that `provider_price_ref`, so after you activate or change a plan, and after you change a price at the payment provider, run the read-only check:

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-billing-inventory -config /etc/fvpn/control.json -prices
```

It reads the provider's price for each plan the page offers and marks the plan `match`, or `mismatch` with every difference in amount, currency, billing interval or price type. It also says why a plan the page leaves out is not offered and lists `price_ids` no active plan uses. Exit status 3 means a mismatch or no plan to offer; [checking plan prices against Stripe](../members/README.md#checking-plan-prices-against-stripe) describes each line. The check reads the price itself, so tax, coupons and currency presentation set in the Stripe dashboard stay to review there.

Members enter the NetBird management address in the NetBird app. `GET /member/me` returns it as `connection.management_url`, the scheme and host of `netbird_url` without its `/api` path (`https://netbird.example.com` in this example), and the member Getting Started page shows it with a copy button. `support_email` is optional: when set, it must be a bare address of at most 254 characters, `GET /member/me` returns it as `connection.support_email`, and the member web protection page asks members to send false-positive reports there; when absent, the page asks them to contact the team that runs the service (contract revision 17).

### 6.3 `/etc/fvpn/nodes.json` (`nodes_config_file`)

Carried gap: create the central configuration/secret directories and service account with the access required in §7.2 before installing this file; that provisioning procedure remains absent.

Carried gap: this example uses the staging FileProvider authority from §5.3; production custody and independent anti-rollback remain unimplemented.

```json
{
  "provider_directory": "/var/lib/fvpn/staging-authority/vault",
  "ca_certificate_file": "/etc/fvpn/secrets/agent-ca.pem",
  "ca_key_id": "0196ed00-0000-7000-8000-000000000010",
  "certificate_seconds": 604800,
  "renewal_overlap_seconds": 86400,
  "bootstrap_seconds": 600,
  "installer_seconds": 900,
  "preinstalled_seconds": 604800,
  "authorization_seconds": 3600,
  "online_seconds": 180,
  "stuck_seconds": 900,
  "reconcile_seconds": 60,
  "fetch_seconds": 30,
  "desired_state_seconds": 600,
  "netbird_url": "https://netbird.example.com/api",
  "netbird_deployment": "prod-main",
  "netbird_token_file": "/etc/fvpn/secrets/netbird.token",
  "dns_resolver_ipv4": [
    "100.64.0.53",
    "100.64.0.54"
  ],
  "dns_resolver_ipv6": [
    "2001:db8::53",
    "2001:db8::54"
  ],
  "release_origins": [
    "https://releases.example.com"
  ]
}
```

`online_seconds` also controls central receipt-age classification: stale at `min(90 seconds, online_seconds)`, offline at `online_seconds`. The `180`-second example therefore becomes stale at 90 seconds and offline at 180 seconds, visible only after a successful `node.staleness.sweep`. The sweep is scheduled at `min(reconcile_seconds, 60 seconds)` for valid positive configuration; dispatch and retries can delay it. See [liveness calibration](calibration.md#14-lease-durations-max_offline_seconds-node-lifetimes-and-health-attestation-61-64-13-163-165-d-053-d-058-d-074). The `180` in this example is the core team's owner decision. That calibration entry marks `online_seconds` `proposed`. The `180` in the [repository inventory](#2-repository-test-only-inventory-and-production-replacements-1-agentsmd-1-3-8) is the `internal/nodes/nodestest` TEST ONLY fixture.

### 6.4 `/etc/fvpn/dns.json` (`dns_config_file`, `D-028`, `D-054`, `D-058d`)

Carried gap: create the central configuration/secret directories and service account with the access required in §7.2 before installing this file; that provisioning procedure remains absent.

```json
{
  "upstreams": [
    "198.51.100.53:53",
    "[2001:db8::153]:53"
  ],
  "bootstrap_dns": [
    "198.51.100.53:53"
  ],
  "feed_update_cadence_seconds": 21600,
  "feed_max_removal_percent": 50
}
```
> **Note (`docs/dns/FEEDS.md`, `internal/config/dns.go`):** `feed_update_cadence_seconds` (default `21600` seconds / 6 hours, bounds `300..604800`, `D-054`) sets the worker's fallback threat-feed refresh cadence when a `threat_feed` policy revision omits `update_interval_seconds` (`D-058d`). `feed_max_removal_percent` (default `50`, bounds `0..50`, `D-054`) sets the shrink-guard threshold above which a refreshed feed is rejected with `shrink_limit_exceeded` while retaining the last-good approved content in `dns_feed_contents`.

### 6.5 `/etc/fvpn/policies.json` (`policies_config_file`)

Carried gap: create the central configuration/secret directories and service account with the access required in §7.2 before installing this file; that provisioning procedure remains absent.

```json
{
  "fup_mode": "shadow",
  "fup_sweep_seconds": 60,
  "fup_batch_size": 256,
  "dns_upstream_profile": "prod-recursive-v1"
}
```
> **Note (`§11.4`, `FUP04`)**: Start v1 production with `"fup_mode": "shadow"` until at least one full billing cycle of usage and tier transition logs is reviewed and calibrated (`calibration.md`). Control and the worker copy `fup_mode` into their engines at startup; after a restart, read back the loaded value from `fvpn_fup_mode_override` on both metrics listeners ([calibration §2.2](calibration.md#22-calibrating-fair-use-thresholds-from-shadow-mode-114-fup04), [walkthrough Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units), #575).

### 6.6 `/etc/fvpn/usage.json` (`usage_config_file`)

Carried gap: create the central configuration/secret directories and service account with the access required in §7.2 before installing this file; that provisioning procedure remains absent.

Carried gap: this example uses the staging FileProvider for usage/recovery signing; production custody and independent anti-rollback remain unimplemented.

`fvpn-retention-purge` reads the retention periods below once a day and purges each target up to the UTC midnight that period before the run ([walkthrough Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units), #577). `closed_member_retention_days` is optional and defaults to 30: members closed longer ago than that lose their email, display name, admin notes, suspension reason and device names, and their browser sessions are deleted (#600, [usage configuration](../usage/WIRING.md#5-configuration-internalconfigusagego-decision-d-045)).

```json
{
  "signing_config_file": "/var/lib/fvpn/staging-authority/vault",
  "raw_usage_retention_days": 90,
  "rollup_retention_months": 24,
  "audit_retention_days": 365,
  "closed_member_retention_days": 30,
  "projection_batch_size": 256
}
```

The database independently checks `retention_config` and refuses a cutoff newer than its minimum age (`raw_usage_days` 35 days, `rollup_months` 13 months, `audit_days` 180 days and `closed_member_days` 30 days by default). `fvpn-retention-purge` then reports that target with the setting to raise, still purges the others and exits 1, so keep each period at or above its database minimum. See [calibration §1.6](calibration.md#16-data-retention-periods-105-154-164-173-21) before changing these retention values.

Each failed target reports why, what was purged or remains uncertain and
what to do next. The last error counts failures across the four targets.
For an unconfirmed commit check the target’s `retention.purge` audit row
before interpreting the result. It is safe to run the purge again.

---

## 7. Deploying `fvpn-control`, `fvpn-worker`, and `apps/portal` (`§3.1`, `§14`, `§18`)

### 7.1 Building Central Binaries and Portal Assets

From the repository root build the ten central programs for the host
(use `-arch arm64` on arm64), the four systemd units and `central.sha256`.
Follow [first deployment Step 2](first-deployment.md#step-2-build-the-binaries-and-install-them-where-the-units-run-them)
for verification, installation in `/usr/local/bin/` and the separate PKI tools.

```bash
deploy/central/build-dist.sh -arch amd64 -out dist

(
  cd apps/portal
  npm ci
  npm run typecheck
  npm run lint
  npm test
  npm run build
)
```

Copy the contents of the `dist` directory built under `apps/portal` to
the document root in [portal-site.conf](../../apps/portal/nginx/portal-site.conf).
Include `favicon.svg`, `manifest.webmanifest` and the icons drawn at build
time by `apps/portal/home-icons.mjs`. Serve them from the same origin as control.
Install the site in `/etc/nginx/conf.d/` with the deployment’s hosts and
certificate paths. Copy [portal-headers.conf](../../apps/portal/nginx/portal-headers.conf)
to the path in the site’s three `include` lines. [First deployment Step 11](first-deployment.md#step-11-serve-the-portal-behind-the-https-front)
gives both destinations and checks the headers, page fallback and missing assets.

### 7.2 Starting `fvpn-control` and `fvpn-worker` under systemd

Carried gap: creation of the `fvpn` account/group and configuration/secret directories, with the access required below, remains deployment work. Binary installation from §7.1 must also be complete before the units can run. See the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps).

The units below ship in `deploy/central/systemd/` and in the Step 2 bundle. Install them as root. Both run as the unprivileged `fvpn` service account with the FileProvider staging layout from §5.3. Complete initialization first: the vault directory and its `lock` file must already exist, and the service account must be able to traverse the parent and read the private files. systemd rejects a missing `ReadWritePaths` entry. Both processes open `vault/lock` read/write even for reads; worker needs only that writable file. Control also persists incarnation revocations through a temporary `.state-*` file and replacement of `state.json`, so it needs the vault directory writable. The generated CA, receipt and trust exports outside `vault/` need no runtime write allowance. This is the [staging authority layout](../pki/initialize.md#initialize-and-inspect); production custody remains unimplemented.
`config.Load` reads JSON first, then applies `FVPN_<UPPERCASE_JSON_FIELD>`
overrides (`internal/config/config.go`). Both units can therefore share
`control.json` while explicitly selecting their own runtime DSN file:

Carried gap: production startup also depends on the server TLS and OIDC/billing-secret provisioning carried in §§4.1 and 6.1–6.2, and on the database TLS that §3.1 describes for a database on its own host. The staging FileProvider lacks production custody and anti-rollback. Apply the runtime grants in §3.3. Satisfy those prerequisites before treating these units as a production deployment.

```ini
# /etc/systemd/system/fvpn-control.service
[Unit]
Description=Freedom VPN Central Control API
After=network-online.target postgresql.service
Wants=network-online.target

[Service]
Type=simple
User=fvpn
Group=fvpn
Environment=FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url
WorkingDirectory=/etc/fvpn
ExecStartPre=/usr/local/bin/fvpn-control -config /etc/fvpn/control.json -check-config
ExecStart=/usr/local/bin/fvpn-control -config /etc/fvpn/control.json
Restart=on-failure
RestartSec=2s
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/fvpn/staging-authority/vault
ReadOnlyPaths=/etc/fvpn

[Install]
WantedBy=multi-user.target
```

```ini
# /etc/systemd/system/fvpn-worker.service
[Unit]
Description=Freedom VPN Background Worker
After=network-online.target fvpn-control.service
Wants=network-online.target

[Service]
Type=simple
User=fvpn
Group=fvpn
Environment=FVPN_METRICS_ADDRESS=127.0.0.1:9092
Environment=FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-worker.url
WorkingDirectory=/etc/fvpn
ExecStartPre=/usr/local/bin/fvpn-worker -config /etc/fvpn/control.json -check-config
ExecStart=/usr/local/bin/fvpn-worker -config /etc/fvpn/control.json
Restart=on-failure
RestartSec=2s
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/fvpn/staging-authority/vault/lock
ReadOnlyPaths=/etc/fvpn

[Install]
WantedBy=multi-user.target
```

After writing the configuration, run the following as root from `/etc/fvpn`,
with both services stopped. On upgrades check `fvpn-control -version` and
`fvpn-worker -version` against the intended build before restart. Each
prints its build line and exits 0 without loading settings.

```sh
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url /usr/local/bin/fvpn-control -config /etc/fvpn/control.json -check-config
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-worker.url FVPN_METRICS_ADDRESS=127.0.0.1:9092 /usr/local/bin/fvpn-worker -config /etc/fvpn/control.json -check-config
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url /usr/local/bin/fvpn-control -config /etc/fvpn/control.json -check-connections
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-worker.url FVPN_METRICS_ADDRESS=127.0.0.1:9092 /usr/local/bin/fvpn-worker -config /etc/fvpn/control.json -check-connections
```

Both units repeat the offline settings and file check in `ExecStartPre`.
Keep `netbird_token_file` private to `fvpn` (mode `0600`) in both domain
configurations. Each check prints one line per item and exits 1 if any
fail. The connection check repeats the offline checks and makes read-only
requests. For an accepted database configuration, both binaries test the connection to PostgreSQL. Each also reads the configured Stripe prices.
Control checks OIDC discovery. On an issuer mismatch the check says `the discovery document issuer must match oidc_issuer exactly, trailing slash included` without repeating either value.

The worker reads the NetBird group list once per distinct combination of `netbird_url`, `netbird_deployment`, `netbird_token_file` and effective timeout. The timeout is the shorter of `worker_job_seconds` and the adapter timeout (10 seconds for members, `fetch_seconds` for nodes).

背景工作服務會依 `netbird_url`、`netbird_deployment`、`netbird_token_file` 與實際逾時時間分組，每組只讀取一次 NetBird 群組清單。實際逾時時間取 `worker_job_seconds` 與介接程式逾時時間兩者中較短者（會員為 10 秒，節點為 `fetch_seconds`）。

The worker also fetches active threat feeds without storing them and checks release origins.
A provider failure can leave a service running with affected jobs or
checkout unavailable. See [the check results](../control/COMPOSITION.md#lifecycle-and-responsibilities).

Each binary opens its listeners together, then closes them. Control checks
`public_address`, `agent_address` and `metrics_address`. The worker checks
`metrics_address`. A running instance can occupy the ports. If startup logs
`listening address unusable`, check the address in the named setting for a
collision, an unavailable interface or an invalid or privileged port.
Follow [Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units)
for installation, daemon reload, enablement and startup. Compare the
`build` in each `effective configuration` log with the version read above.

For **TEST ONLY** isolated staging with the verified Linux server archive, use the [guided first start](first-deployment.md#guided-first-start-test-only) in place of the manual start. It checks both configurations and starts missing services, with readiness and shadow checks before boot enablement. Operators still remove and verify the NetBird default policy. An administrator publishes an exit separately.

Verify readiness `[Verified on dev/test stack]`:
```bash
curl -fsS https://vpn.example.com:8443/healthz
curl -fsS https://vpn.example.com:8443/readyz
```

---

## 8. Building & Registering the First Release and Seeding Initial Policies (`§13.3`, `§14.5`)

Before enrolling any exit node, register the initial node software release (`amd64` + `arm64`) and activate the baseline policy revisions (`release_support`, `fair_use`, `domain_rule_set`, `dns_profile`, `plan`).

Before registration check every `release storage` result in §7.2. The worker prints the host name only when it is safe to show. An empty explicit port uses port 443. For an international host the worker displays the ASCII form and sends the request using the configured host.
The worker sends one `HEAD` per distinct `release_origins` root within
`fetch_seconds` using the public-address-only download path. Verify the
files too. A release that fails verification needs a new ID and signature.

### 8.1 Packaging and Signing the Initial Node Release

Cross-compile the node binaries for both `linux/amd64` and `linux/arm64` (`AGENTS.md §3`, `§13.4`):

`[Verified on dev/test stack]`
```bash
for ARCH in amd64 arm64; do
  mkdir -p "dist/release-${ARCH}"
  CGO_ENABLED=0 GOTOOLCHAIN=local GOOS=linux GOARCH="${ARCH}" go build -trimpath -o "dist/release-${ARCH}/fvpn-agent"    ./node/agent/cmd/fvpn-agent
  CGO_ENABLED=0 GOTOOLCHAIN=local GOOS=linux GOARCH="${ARCH}" go build -trimpath -o "dist/release-${ARCH}/fvpn-updater"  ./node/updater/cmd/fvpn-updater
  CGO_ENABLED=0 GOTOOLCHAIN=local GOOS=linux GOARCH="${ARCH}" go build -trimpath -o "dist/release-${ARCH}/fvpn-watchdog" ./node/watchdog/cmd/fvpn-watchdog
  CGO_ENABLED=0 GOTOOLCHAIN=local GOOS=linux GOARCH="${ARCH}" go build -trimpath -o "dist/release-${ARCH}/fvpn-node-install" ./packaging/installer/cmd/fvpn-node-install
  install -d -m 0755 "dist/release-${ARCH}/lib/systemd"
  cp deploy/node/systemd/*.service deploy/node/systemd/*.timer "dist/release-${ARCH}/lib/systemd/"
  /usr/local/bin/fvpn-release package \
    -dir "dist/release-${ARCH}" \
    -out "dist/node-ubuntu2404-${ARCH}.tar.zst" \
    -mtime 1793299200
done
```

For the `build-input.json` fields, see the [release command inputs](../updates/release-process.md#commands).

Write the release evidence from the two packaged artifacts, in the same clean checkout and with the same toolchain and module cache. `build-manifest` consumes evidence metadata and an SBOM file or hash; `fvpn-release evidence` produces `sbom.spdx.json`, `NOTICES.txt` and `source.tar.zst`, and refuses binaries that were not built from a clean checkout and module licences that `packaging/release/license-review.json` does not cover ([walkthrough Step 13](first-deployment.md#step-13-produce-release-evidence-then-build-and-register-the-first-release)):

`[Verified on dev/test stack]`
```bash
/usr/local/bin/fvpn-release evidence \
  -artifact amd64=dist/node-ubuntu2404-amd64.tar.zst \
  -artifact arm64=dist/node-ubuntu2404-arm64.tar.zst \
  -repo . -modcache "$(go env GOMODCACHE)" -goroot "$(go env GOROOT)" \
  -base-url https://releases.example.com/<release_id>/ \
  -created "$(git log -1 --format=%ct)" \
  -include deploy/node/systemd \
  -license-review packaging/release/license-review.json \
  -out-dir dist/evidence
```

It prints `source_commit=` for `build-input.json`, the sha256 of each file and the licence of every component. Point `sbom_path` at `dist/evidence/sbom.spdx.json`. `make -f mk/release.mk release-dryrun` runs the same path with a test key.

Build, sign, and verify the release manifest envelope (`manifest.envelope.json`):

`[Verified on dev/test stack]`
```bash
/usr/local/bin/fvpn-release build-manifest \
  -in build-input.json \
  -out dist/manifest.signed.json

/usr/local/bin/fvpn-release sign \
  -signed dist/manifest.signed.json \
  -key /secure/offline/release-prod-2026-01.key.json \
  -out dist/manifest.envelope.json

/usr/local/bin/fvpn-release verify \
  -envelope dist/manifest.envelope.json \
  -trust /tmp/release-trust.json \
  -artifact amd64=dist/node-ubuntu2404-amd64.tar.zst \
  -artifact arm64=dist/node-ubuntu2404-arm64.tar.zst
```

If publishing `install.sh`, follow the [verified-download pin requirements](../node/install.md#verified-download-182-pkg01).

Upload `node-ubuntu2404-amd64.tar.zst`, `node-ubuntu2404-arm64.tar.zst`, `manifest.envelope.json`, `sbom.spdx.json`, `NOTICES.txt`, and `source.tar.zst` to `https://releases.example.com/<release_id>/`, then register the release with `fvpn-control` (`POST /api/v1/admin/releases`) and activate a `release_support` policy revision containing `<release_id>` in both `approved_release_ids` and `minimum_serving_version.serving_release_ids` (`§13.4`).

---

## 9. First Exit-Node Provisioning and Enrollment (`§6`, `§8`, `§13.5`, `§16.3`)

### 9.1 Node Host Prerequisites, Directory Layout, and Configuration (`AGENTS.md §4`, `node/enforce/apply.go`, `node/enforce/executor.go`)

On the Ubuntu 24.04 LTS exit node, install the user-space network executables invoked by `fvpn-agent`'s data-plane enforcement (`node/enforce/executor.go` `System`, `node/enforce/apply.go`):
- **`nft`** (`nftables` package): atomic `nft -f -` transactions and whole-ruleset `nft -j list ruleset` verification (`NftBatch`, `Executor.Output`, `node/enforce/verify_foreign.go`, [`docs/poc/G2-netlab.md`](../poc/G2-netlab.md), `#220`, `#241`, `D-079`). Under `#220` (`r14` M-3) and **`D-079` (`#241`)**, `VerifyServing` reads the entire host nftables ruleset: any foreign base chain outside `inet fvpn` on `prerouting`, `forward`, or `postrouting` in families `ip`, `ip6`, `inet`, or `bridge`, or on `ingress` or `egress` of `Datapath.MemberIngress` or `Datapath.Uplink` (including a `netdev`/`inet` `ingress`/`egress` chain with no device), that can mangle/rewrite payloads, set `meta mark` or `ct mark` (`MARK_SEMANTICS_VIOLATED`), `notrack`, NAT, `queue`, `drop`, `reject` (or has chain policy `drop` or `reject`), offload via `flow`/`xt` or attach a foreign `flowtable` to `Datapath.MemberIngress`/`Datapath.Uplink` (`FLOWTABLE_BYPASS`), or `jump`/`goto` into such a chain (or has no priority, an unknown hook, or an unresolvable jump target — `ISOLATION_POLICY_INVALID`), fails serving closed with `ISOLATION_POLICY_INVALID`, `MARK_SEMANTICS_VIOLATED`, or `FLOWTABLE_BYPASS` (detail includes `handle <n>`, while tolerating accept-only/match/counter/log foreign chains, `input`/`output` chains, family `arp`, and `ingress`/`egress` chains on other devices). Under **`D-079` (`#241`, `loopback_scoped` rule in `node/enforce/verify_foreign.go`)**, a foreign rule in an `ip`, `ip6`, or `inet` base chain on `prerouting`, `forward`, or `postrouting` whose first expressions are native `ip`/`ip6` `saddr` or `daddr` matches with `"=="` (`""`) on a literal IP or prefix contained in `127.0.0.0/8` or `::1` and whose remaining expressions are only benign or NAT statements is classified as `loopback_scoped` (`LoopbackEvidence`, `table <t> family <f> hook <h> priority <p> chain <c> handle <n> statement <s>`) and tolerated without failing serving closed (`xt` matches and chain/table names prove nothing), whereas non-loopback NAT still fails closed as `FLOWTABLE_BYPASS` with `handle <n>`. Production exit nodes must not run Docker or any other NAT for non-loopback traffic; `loopback_scoped` in the read-back evidence is informational (`deploy/devstack` `#240` is an e2e test lab, not a production topology).
- **`tc` and `ip`** (`iproute2` package): `tc -batch -` HTB/fq_codel shaping (`TCBatch` for writes and `Executor.Output` for reads) and `ip -j addr show dev <iface>` member-interface address read-back (`node/agent/memberpath.go`).
- **`conntrack`** (`conntrack` package): `node/enforce/apply.go` `deleteConntrack` runs `conntrack -D -s <ip>` and `conntrack -D -d <ip>` through `Executor.Output` for addresses selected by the agent's `planRevokes`: previous or pending `(addr, device_id, member_id)` identities absent from current bindings, represented by `addrID`, and both `tests/netlab/Dockerfile` and `deploy/devstack/Dockerfile.node` (`#153`, which also carries `tcpdump`) install `conntrack`. `SystemPlane.MissingExecutables()` (`node/agent/plane.go`, `#162`, `#166`) uses `enforce.Executor` directly to preflight `nft`, `tc`, and `ip` and calls `enforce.RequireConntrack(p.executor())` (`#156`, `#166`, `LookPath("conntrack")` -> `ISOLATION_POLICY_INVALID`, detail `"conntrack is not installed"`) at startup before installing the boot baseline: if any binary is missing, the agent keeps forwarding off with `safety_check_failed`, logs only the executable name, and reports `DEPENDENCY_UNAVAILABLE` at stage `preflight` plus failed `lease`, `qos`, and `source_binding` checks (`DEPENDENCY_UNAVAILABLE`). After the combined nftables and tc read-back in `verifyServing` succeeds in `enforce.Apply` (`#156`, `#159`, `#172`, `#196`, `#197`, `#202`), `Apply` populates `verified.Counters` and `verified.Samples` (`Samples` skips unbound devices and zero metadata) before running the `m.Revoke` loop and attempts `deleteConntrack` for every address in `m.Revoke`. If any `conntrack -D` call fails, `enforce.Apply` leaves the verified serving ruleset and QoS installed (`ApplyResult.Verified = true`, because `ip saddr != @allowed_v4` and `ip daddr != @allowed_v4` precede `ct state established,related accept` and drop packets for removed bindings immediately) and returns a typed `*ConntrackDeleteError{Pending, Failed}` (`IsConntrackDeleteFailure`). In `fvpn-agent` (`#166`, `#193`, `#202`, `node/agent/revocation.go`, `node/agent/sync.go`, `node/internal/agentstore/store.go`, `docs/node/README.md`), when `plane.Apply` returns `res.Verified == true` with `enforce.IsConntrackDeleteFailure(err)` and the durably reserved serving-`Apply` delete-batch count remains below 12 (`1..11`), the agent keeps the verified serving ruleset installed (`serving = true`), persists only the failed `(addr, device_id, member_id)` addresses (`Failed` plus any unattempted entries) under `pending_revocations` in local SQLite `meta` (merged with any newly revoked addresses on subsequent generations and retried on every apply tick until `conntrack -D` succeeds), keeps `internet_only`, `qos`, `source_binding`, and `meter_path` checks `passed` and the local watchdog heartbeat `serving`, and reports one `NodeError` (`code: ISOLATION_POLICY_INVALID`, `stage: "apply"`, `message: "conntrack delete pending; serving ruleset verified"` — one of the twelve revision-8 enforcement verification reasons in `contracts/openapi.yaml` `#164`). The agent durably reserves each whole delete batch before serving `Apply` can run a delete; a crash or an earlier failure consumes that slot even if no delete command runs. At **12 reserved batches** (`maxConntrackDeleteAttempts = 12`), including a stored count of 12 after restart, or if `conntrack` is missing after preflight, the agent stops serving and attempts the fail-closed baseline. In this conntrack-blocked state, `member_forwarding_enabled=false`, `safety_status=failed`, and `forwarding_block_reasons` includes `safety_check_failed`. With the baseline in force, `internet_only=failed` reports `ISOLATION_POLICY_INVALID` with the conntrack detail (`Conntrack delete exceeded the retry bound.` at the bound); otherwise it reports `ISOLATION_BASELINE_MISSING`, meaning isolation is not confirmed. Baseline-only cleanup may retry after exhaustion without authorizing forwarding. Successful cleanup of all pending identities clears the count and block; a successful apply with no pending revocations also clears them. A restart or a new generation alone does not reset the counter. For a retained Apply failure, the agent attempts the fail-closed baseline and does not acknowledge the generation while the failure is retained.

`[production only]`
```bash
apt-get update && apt-get install -y --no-install-recommends nftables iproute2 conntrack ca-certificates
```

Create the split directory hierarchy:

`[production only]`
```bash
install -d -m 0755 /opt/vpn-node/releases /etc/vpn-node
install -d -m 0700 /var/lib/vpn-node/identity /var/lib/vpn-node/state /var/lib/vpn-node/update-journal /var/lib/vpn-node/update-staging
```

Use `fvpn-node-install` for verified release extraction, the `current` symlink, trust files and generated agent/updater configuration; follow [what install changes](../node/install.md#what-install-changes-63) and [Node trust files](../node/install.md#node-trust-files).

Carried gap: real interface, address and route provisioning has no complete procedure here. The installer creates dummy links without addresses or routes; its success does not establish a working member/uplink path. AdGuard service/listener provisioning from §4.3 must also be completed before DNS application. See the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps).

After install, add the `dns` object to `/etc/vpn-node/agent.json` using the [node configuration example](../node/README.md#config-example), including `dns.resolvers` and, unless every resolver sets its own `credentials_file`, `dns.resolver_credentials_file`. The installer starts services but does not write `dns`; without it, a referenced resolver document fails closed with `not_run` / `DEPENDENCY_UNAVAILABLE`.

Provide each referenced credentials JSON file, following the [node credential rules](../node/README.md#configuration): regular file, mode `0600`, uid/gid `0:0`, exactly one hard link, and no symlink. The shared file holds the pair for every resolver without its own `credentials_file`; a resolver's own file holds that resolver's pair, and several resolvers may name one file. An agent built before #547 rejects an `agent.json` whose resolver sets `credentials_file` (it decodes with `DisallowUnknownFields`), so upgrade the agent before adding the field. Restart `fvpn-agent.service` after changing the `dns` configuration (`systemctl restart fvpn-agent.service`); `SIGHUP` re-reads only the credentials files the loaded configuration names, not `agent.json`.

Read back `dns_policy_evidence` in the admin node detail as described in [operator DNS evidence](operator-guide.md#51-how-threat-feeds-and-resolver-documents-are-published-and-delivered) and the [resolver outcome table](../node/README.md#config-example): for the referenced document, require matching document ID, digest and generation, outcome `applied`, and a passed `dns_policy` check. Missing evidence or successful document delivery alone does not prove apply.

`fvpn-node-install install --dns-config <file>` writes the `dns` object. The installer loads the result with the agent's own loader before any host change and refuses a file the agent would refuse with exit 64; a same-release re-run that changes the object reports `repaired`, stops the agent, writes `agent.json` and starts the agent again (#574, [walkthrough Step 16](first-deployment.md#step-16-wire-the-adguard-home-resolver)). Installer re-runs without the flag, including one for a newer release, keep the installed object, and refuse a `dns` object the agent would refuse before any host change ([installer re-runs](../node/install.md#re-run-63-at07), #566). After a hand edit to `dns`, restart the agent; a re-run that reports `already_current` does not restart it.

The following `agent.json` fields illustrate configuration inputs; use the installer's generated configuration and [control endpoint guidance](../node/install.md#authenticated-updater-reporting-f10-02-136-13103) for the selected origin. The installer also generates `updater.json`; this example alone is not a manual installation procedure.

Carried gap: complete the authenticated server trust distribution carried in §6.1 before using `server_ca_file` below. The `control_url` below is the agent listener; enrollment goes to the public listener given as `--enroll-url`.

```json
{
  "state_dir": "/var/lib/vpn-node/state",
  "identity_dir": "/var/lib/vpn-node/identity",
  "journal_dir": "/var/lib/vpn-node/update-journal",
  "updater_journal": "/var/lib/vpn-node/update-journal/journal.db",
  "lock_path": "/var/lib/vpn-node/update.lock",
  "control_url": "https://agent.vpn.example.com:9443",
  "server_ca_file": "/etc/vpn-node/ca.pem",
  "trust_bundle": "/etc/vpn-node/trust.json",
  "datapath": {
    "member_ingress": "fvmb0",
    "uplink": "fvup0",
    "snat": "192.0.2.20"
  },
  "egress_probe_target": "192.0.2.10:443",
  "agent_release": "2026.10.1",
  "release_id": "0196ed00-0000-7000-8000-000000000701",
  "renew_lead_seconds": 86400,
  "heartbeat_seconds": 10,
  "watchdog_stale_seconds": 30,
  "watchdog_interval_seconds": 5,
  "poll_seconds": 10,
  "observation_seconds": 30,
  "host_reserve_bps": 20000000,
  "netbird_backend": "kernel",
  "updater_recover": "/opt/vpn-node/current/fvpn-updater",
  "updater_config": "/etc/vpn-node/updater.json",
  "dns": {
    "resolvers": [
      { "id": "agh-primary", "admin_url": "http://127.0.0.1:8080", "dns_addr": "127.0.0.1:53" },
      { "id": "agh-secondary", "admin_url": "http://127.0.0.1:8081", "dns_addr": "127.0.0.2:53" }
    ],
    "resolver_credentials_file": "/etc/vpn-node/resolver-credentials.json"
  }
}
```
> **Important (`AGENTS.md §4`, `D-034`, `D-058a`, `D-058b`, `D-061`, `docs/node/README.md`, `node/agent/probe.go`)**:
> - `datapath.member_ingress` and `datapath.uplink` **must** start with `fv` (`^fv[a-z0-9_-]{1,13}$`) and must differ. `enforce.Render` unconditionally merges `datapath.snat/32` into `@host_v4` (`#172`, `node/enforce/render_nft.go`), drops non-53 member traffic to `@resolver_v4` via `ctbadns`, and unions `enforce.SpecDeniedV4()` with `ExtraDeniedV4` (`extra_denied_v4`, `node/enforce/model.go`, `docs/poc/G2-netlab.md`). When an exit node's uplink sits on a public on-link L2 subnet (outside RFC 1918 / `SpecDeniedV4()`), include that on-link prefix and upstream gateway IP in `extra_denied_v4` so `@denied_v4` blocks member packets addressed directly to adjacent uplink hosts or the gateway IP while allowing transit traffic routed through the gateway.
> - `host_reserve_bps` **must** be greater than zero (otherwise `fvpn-agent` exits with code `64` before touching the kernel).
> - `renew_lead_seconds` is how early the agent renews its serving lease, clamped to half the lease window, so the example's `86400` renews each lease halfway through. It does not set the node certificate's renewal: the agent renews its certificate by itself once a third of the certificate's lifetime is left, never later than five minutes before expiry (#628).
> - `dns.resolvers[]` (`1..8` host-local AdGuard Home targets, each with IP-literal `admin_url` and `dns_addr`, and an optional per-resolver `credentials_file`, `#547`) and `dns.resolver_credentials_file` (`D-061`, `#150`, `docs/node/README.md`, `node/agent/dnsconfig.go`) configure node-side resolver convergence (`node/dns.Applier`). The shared `resolver_credentials_file` is required only when at least one resolver omits `credentials_file`; the example uses the shared file for both resolvers. An agent built before `#547` rejects an `agent.json` whose resolver sets `credentials_file`, so upgrade the agent before adding it. Never place credentials inline in `agent.json`: each credentials file must be an absolute path to a regular file owned by `0:0` (`uid 0`, `gid 0`) with mode `0600` and a single hard link (`Nlink == 1`) containing `{"username":"...","password":"..."}`. `fvpn-agent run` loads the credentials at startup and re-reads every named credentials file on `SIGHUP` without stopping; wrong file ownership/group, mode, or hard-link count fails `dns_policy` closed (`FORBIDDEN`, detail `"Resolver credentials are not usable."`) without logging the secret or URL.
> - `egress_probe_target` (`host:port`) is the optional local fallback egress target for the node's `tunnel_probe` check. When the signed `DesiredState.egress_probe` field is non-null on an in-force desired state (`D-058a`), its `1..4` TCP IP-literal targets (default `timeout_ms: 2000`, bounds `100..10000`) override `egress_probe_target`; if a signed `egress_probe` is structurally invalid, `tunnel_probe` fails closed without falling back to the local target. `NodeCheck.detail` (`<= 500` single-line ASCII characters, sanitized by `D-058b` so URLs, tokens, paths, and SQL/stack fragments are never emitted) reports which source ran (`"Egress probe used the signed targets."`, `"Egress probe used the local target."`, `"Egress probe used no extra target."`, or `"Signed egress probe was rejected."`).
> - `updater_journal` is the absolute updater database **file** path, default `/var/lib/vpn-node/update-journal/journal.db`; URLs and relative paths are rejected. Set it to the database actually used by the updater. It is independent of `journal_dir`, which still locates the forwarding latch and health sidecars. Unavailable snapshots yield `update.generation: null`, not completion; a recovery entered at the `rollback` stage without stored health checks reports `stage: "rollback"` with a blank failed health profile (`blankHealth`, never a passed one, `#192`) so central accepts the failure instead of rejecting it with `422`; see [reading update evidence](operator-guide.md#45-reading-a-rolled-back-update-target-evidence-and-result-rejections-d-062-136-140-147-149-192).
> - In `/etc/vpn-node/updater.json` (`#142`, `#154`, `#156`, `#168`, `#171`, `#192`, `docs/updates/node-updater.md`, `docs/updates/node-health-attestation.md`, `docs/node/README.md`, `node/updater/probe.go`, `node/updater/probe_addresses.go`, `node/updater/host.go`, `node/updater/retain.go`, `node/enforce/prefixes.go`), the optional `probe_peer` block (`peer_id`, one `/32` `source_v4`, `1..4` public `/32` `destinations` with `proto` `"tcp"` or `"udp"` and `port` `1..65535`, optional `resolver_dns`) and optional `agent_config` path (default `/etc/vpn-node/agent.json`, regular file `<= 1 MiB` verified via `os.Lstat`, `O_NOFOLLOW|O_NONBLOCK`, `fstat` regular check, and `os.SameFile` so symlinks, FIFOs, and replaced files are refused as `agent_config_unavailable`; resolver credentials are never opened) configure `D-063` synthetic-probe health challenges (`45s` default challenge window). `probe_peer` is validated at `LoadConfig`, `Config.Engine()`, and every challenge issuance (`Engine.challengeProbe`) against: (1) `enforce.SpecDeniedV4()` (`#156`, every IANA IPv4 Special-Purpose Address Registry block with `Globally Reachable != True` plus multicast `224.0.0.0/4`, denying `192.88.99.0/24` while allowing globally reachable `192.31.196.0/24`, `192.52.193.0/24`, and `192.175.48.0/24`); (2) the host's live IPv4 global-unicast interface addresses (`net.InterfaceAddrs`, refusing an empty filtered global-unicast IPv4 list with `node_addresses_unavailable` in `#168`, and refusing any matching host IPv4 address as `source_v4` or destination while allowing other private/CGNAT `/32` overlay addresses as `source_v4`); and (3) the resolved/literal addresses of `control_url` (from `agent_config`) and updater `result_url` (when set), plus `dns.resolvers[].dns_addr` and `dns.resolvers[].admin_url` hosts (refused as destinations regardless of `resolver_dns` or port), sharing a `2s` DNS lookup deadline. Config load and `Engine()` fail closed with `updater: invalid probe_peer` (and malformed JSON fails with `updater: invalid config JSON`). If an input becomes unavailable or forbidden at challenge issuance (`#168`, `#171`, `#192`), `Engine.issueChallenge` logs `"health challenge probe omitted"` once per fixed `probeRefusal` class per `Engine`, writes `probe_omitted {peer_id, reason}` into `health-challenge.json` (mutually exclusive with `probe`, included in `Same`), commits `probe_omission/<txn_id>/<nonce>` in SQLite `meta` and `txn_events.detail` (`Journal.ProbeOmissions`) before challenge publication (`probe_omission/<txn_id>/<nonce>` rows in `meta` are pruned with their transaction via `cleanTxnNotes` on seal and `Retain` for terminal `txns` while the `txn_events` `probe_omitted` event stays, `#192`), and includes `probe_omitted` in local `health_attest` diagnostics; on the agent (`#171`), `ObservationReport.checks[name=tunnel_probe].detail` reports `"probe_omitted: <reason>"` (taking precedence over the `ProbeSource` sentence, without peer ID or address, retained across sidecar removal/consumption until a later probe/omission challenge) while `tunnel_probe` stays `not_run` and `data_health` stays `unknown` with forwarding closed, and `health-attest.json` is answered with the accepted reason token `"probe refused"`. **One-time compatibility boundary (`#168`):** because `healthattest.ReadChallenge` uses `DisallowUnknownFields`, agent binaries built before `#168` reject an omission-bearing challenge and fail closed; release notes and rollout plans must carry this boundary when updating across `#168`. Omitting `probe_peer` keeps probe-less challenges without reading any of these inputs.
> - Use the final AdGuard admin origin in `dns.resolvers[].admin_url`: redirects, including HTTP→HTTPS, fail apply. See the [resolver troubleshooting guidance](operator-guide.md#51-how-threat-feeds-and-resolver-documents-are-published-and-delivered).
> - Never set `test_mode: true` on production nodes.

For `agent.json` the agent names the rejected setting and file. For
`updater.json` the updater names all empty required settings together and
identifies the setting and file for an unreadable trust bundle or CA.

### 9.2 Issuing a One-Time Enrollment Token (`POST /api/v1/admin/enrollments`)

In **Add a Node** (`/admin/nodes/new`) or via API, issue an `installer` token
(default TTL 15 minutes / `900s` when omitted). The allowed lifetime is
1 minute to 720 hours (30 days), or `expires_in_seconds` from 60 to 2592000.
Use the shortest time that allows delivery.

`[Verified on dev/test stack]`
```bash
curl -fsS -X POST "https://vpn.example.com:8443/api/v1/admin/enrollments" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
  -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
  -H "Origin: https://vpn.example.com" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "delivery": "installer",
    "name": "tw-tpe-01",
    "region": "tw-tpe",
    "notes": "First production exit node tw-tpe-01"
  }'
```

The response carries `Cache-Control: no-store` and returns the one-time `token` (`EnrollmentCreated.token`, `§6.1`) on initial `201` creation alongside `token_sha256` (`Enrollment.token_sha256`, `#191`, `#195`, `#200`, the 64-character lowercase hex encoding of the stored SHA-256 verifier `node_enrollments.token_hash`, computed once from the plaintext token, also returned on idempotent replay, `getEnrollment`, and `revokeEnrollment` and recorded unredacted in `enrollment.created` `changes.after.token_sha256`).

### 9.3 Running `fvpn-agent enroll` on the Node

Give the installer the public listener as `--enroll-url` and the agent listener as `--control-url`. Enrollment then runs at the public listener and every later agent route at the agent listener, and `reenroll` and first boot enroll at the recorded `enroll_url` ([authenticated updater reporting](../node/install.md#authenticated-updater-reporting-f10-02-136-13103), #565). The server CA must authenticate both listeners.

Use a token for the same node record with `reenroll`. Before moving an identity, the installer verifies that the active agent protects `agent.db` during retirement. If verification fails, services and the token stay untouched. A proven conflict between the committed identity and retained usage stops activation before the `setup.key` wait. That token is spent. Check both records in control. With a compatible agent and a recorded token path hash, retry with a fresh token for the original node at the same `--token-file` path and enrollment address. A pending request blocks ordinary `remove`, `install`, release upgrades and `image-prepare`. If an older agent blocks a pending move, preserve all files and seek [operator recovery](../node/install-troubleshooting.md#re-enrollment-stopped).

請用同一筆節點紀錄的權杖執行 `reenroll`。移動身分前，安裝程式須確認目前的代理程式能在移動期間保護 `agent.db`。若無法確認，就不會停止服務或耗用權杖。若已寫入的身分與保留用量確屬不同節點，安裝程式會在等待 `setup.key` 前停止啟用。此時權杖已耗用，請在控制端核對兩筆紀錄。只有目前的代理程式相容且已記錄權杖路徑雜湊時，才能把原節點的新權杖放在原來的 `--token-file` 路徑，沿用原註冊位址重試。請求未完成時，系統會拒絕一般移除、`install`、版本升級與 `image-prepare`。若舊版代理程式使移動無法繼續，請保留所有檔案並洽[維運人員處理](../node/install-troubleshooting.md#排除安裝問題)。

Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again.

撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。

When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active.

復原預覽版本未完成的安裝時，由於當時的安裝程式只記錄停止要求，未記錄服務原本的執行狀態，因此可能會啟動原本已停止的服務。

For enrollment, use `fvpn-node-install` and its [token intake procedure](../node/install.md#token-intake-182-enr03): provide an existing regular mode-`0600` token file with `--token-file`, or use its interactive prompt. Follow [what install changes](../node/install.md#what-install-changes-63) for configuration and enrollment; the installer invokes `fvpn-agent enroll` with its generated agent configuration.

Before prompting or changing the host, an install that enrolls checks TLS
at `--enroll-url` (otherwise `--control-url`) using the server CA alone. It
sends no enrollment data. Exit 5 `DEPENDENCY_UNAVAILABLE` names the address,
its source and the problem. Supply all missing options together, for
example after `usage: --server-ca and --snat are not set`.

What happens during `fvpn-agent enroll` (`§6.1`–`§6.3`, `ENR01`–`ENR04`, `D-055`, `docs/nodes/WIRING.md`):
1. Generates an ECDSA P-256 private key inside `/var/lib/vpn-node/identity` (`0600`, never leaves the node) and submits a PKCS#10 CSR + `fvpn-enrollment-v1` proof to `POST /api/v1/agent/enroll`.
2. Receives `node_id`, `node_incarnation_id`, and the signed mTLS client certificate.
3. Zero-overwrites, syncs, and unlinks the token file passed to the agent (`agent.NeutralizeToken`): either the operator's `--token-file` path, or the installer's mode-`0600` `.enroll-token-*` file under the system temporary directory when it prompts. There is no fixed enrollment-token path.
4. Enrollment exits after token neutralization. The subsequent `fvpn-agent run` runtime calls `POST /api/v1/agent/bootstrap` over mTLS to fetch the one-time NetBird `setup_key` (subsequent calls return `410 BOOTSTRAP_CONSUMED`). Central (`node.provision.requested`) creates a single-use setup key whose `auto_groups` contain the shared staging group (`fvpn-unpublished-nodes`) and a dedicated empty per-enrollment correlation group (`fvpn-enroll-peer-<hash>`, `D-055`, `docs/nodes/WIRING.md`). During `node.peer.discover`, `fvpn-worker` (`DiscoverNodePeer`) correlates the unique non-ephemeral, userless peer in that correlation group without hostname, address, or timing inference, records `node:<node>:<incarnation>` in `external_bindings`, detaches and deletes the temporary correlation group with read-back, and commits `peer_readback`.

### 9.4 Node Host Installer (`fvpn-node-install`, `#239`), Installing systemd Units, and Publishing the Exit (`§5.1`, `§6.1`–`§6.5`, `§7.3`, `§13.5`, `§16.3`, `ENR01`–`ENR04`, `AT06`, `AT07`, `D-057`, `docs/node/install.md`)

For host provisioning and lifecycle commands, follow [`docs/node/install.md`](../node/install.md) (`#239`) and [operator guide §3.1](operator-guide.md#31-enrolling-a-new-node-or-reinstalling-an-existing-node-post-apiv1adminenrollments). That runbook covers verified install, `already_current` re-runs, `check`, staged `upgrade`, `remove`, [preview ownership review](../node/install.md#recover-preview-network-objects), `reenroll --token-file`, and `image-prepare` / `firstboot`. In particular, `/var/lib/vpn-node/update-staging/pending-release.json` is staging evidence, not confirmation that `current` moved; D-080 pending-file consumption is merged (#253), seed is merged (#269), and central installer-result acceptance is merged in fleet-update follow-up 10 (#273, D-089 / D-097), with keyed HTTP replay in #277. Installer mutations use journal-first rollback under `/var/lib/vpn-node/install/` and preserve `usage.db` on re-enrollment. AT07 still needs the assembled and hardware proofs listed in the operator guide.

Finish an interrupted installation before starting a new `reenroll`. If the installer restores the previous identity after a refusal, check the token and correct `--enroll-url` before retrying. A pending request keeps its original enrollment address. If enrollment committed but cleanup failed, delete the consumed token or move any replacement aside and retry `reenroll` with the original `--token-file` path, with no file there.

開始重新註冊前，請先完成中斷的安裝。若註冊遭拒且舊身分已還原，請核對權杖並修正 `--enroll-url` 後再試。若請求仍待處理，請沿用原註冊位址。若註冊已完成，但權杖檔案清理失敗，請刪除已使用的權杖檔案或移開替代檔案，再使用原本的 `--token-file` 路徑重試 `reenroll`，即使檔案已不存在也一樣。

For unit installation and startup, use `fvpn-node-install` as described in [what install changes](../node/install.md#what-install-changes-63), including the pinned NetBird client, its connection unit and the updater timer; installable archives carry units under `lib/systemd`. Install turns on IPv4 forwarding as its last host change, and `remove` undoes only what it changed ([what install changes](../node/install.md#what-install-changes-63), #567).

Run `fvpn-node-install check` without `--json` for a line explaining each
drift. Rerun the same install with the same flags for directory, mode,
unit file, forwarding and marker repairs only while the installer’s release
is still current. After an updater switch, inspect
`fvpn-updater status -config /etc/vpn-node/updater.json -text`. A failed unit step gives the
`systemctl` command and result. Check the unit’s last log line for a start
failure and `systemctl status` for a stop timeout.

Carried gap: complete the real node network and resolver provisioning before enrollment/publication verification; the installer does not supply those production procedures. See the [carried list](follow-up-51.md#existing-procedures-linked-and-carried-gaps).

Create or verify the target member group via `POST /api/v1/admin/groups` (`CreateAdminGroup`, `201 MemberGroup`, audited as `group.create` on `member_group:<id>`, `D-057`, `D-059`) or `GET /api/v1/admin/groups` (`ListAdminGroups`). Once the node reports healthy observations (`provisioning_state: "ready"`, `control_status: "online"`, `safety_status: "passed"`, `data_health: "healthy"`, and `checks` entries `internet_only`, `dns_policy`, and `tunnel_probe` with `status: "passed"`) in `GET /api/v1/admin/nodes/{node_id}`, publish the exit node via `PUT /api/v1/admin/nodes/{node_id}/publication` (`SetNodePublication` -> `exits.SetPublicationTx`, `docs/nodes/WIRING.md`) supplying `publication_intent: "published"`, `group_ids: ["<group_uuid>"]`, `If-Match: "<etag>"`, and `Idempotency-Key` (or pre-attach `member_group_ids` via `PATCH /api/v1/admin/nodes/{node_id}` and omit `group_ids` to preserve existing membership). Wait for the returned `202 Accepted` operation (`node.publish`) to reach `status: "succeeded"` with `publication_observed: "active"` and NetBird route read-back evidence (`netbird_route_readback`) before announcing the exit to members.

Central stale/offline status appears after a successful scheduled sweep; it does not replace the publication operation and route read-back above. Receipt-age classification does not change publication intent.

Historical follow-up 15 cutoff; current dispositions are in [follow-up 19](follow-up-19.md).

Installer ENR-06 (#266) historically failed first start because `/var/run/netbird.sock` was outside the packaged write allowlist and consumers could remove shared runtime state. Installer follow-up 3 (#279) fixes this: the daemon owns `/run/fvpn-netbird/netbird.sock` and shared `/run/vpn-node` survives consumer restarts. Offline seed and firstboot now pass with real daemons, but the required full journaled upgrade stays **red** at the absent meter checkpoint (`final_sample`, `CHECKPOINT_FAILED`, health null). Do not infer success from updater exit 0. See [installer follow-up 3](../node/install-followup3-2026-10-31.md). Devstack follow-up 15 remains historically `21 pass / 1 fail`; enrollment follow-up 6 (#288) now verifies ENR-06 startup on the fixed installer (AT06 376/0/0, AT07 26/5/0). Five AT07 rows remain blocked on installer-node exports and ENR-05; startup success does not close the full upgrade test. Updates follow-up 9 passed regular AT23–AT27 on `5575470`, while its separate installer extension remains blocked on measured F9-01…F9-05; [current dispositions](../ops/README.md#follow-up-15-acceptance-snapshot-2026-10-31-edt).

### 9.5 Configuring the Fleet Offline Lease Ceiling (`GET`/`PUT /api/v1/admin/fleet-config`, `D-065`, `#176`, `#179`, `§14.5`, `§16.3`, `AT29`, `docs/nodes/README.md`, `docs/nodes/WIRING.md`, `internal/nodes/httpwire/fleet_config.go`)

- **What `max_offline_lease_seconds` governs (`§16.3`, [`docs/nodes/README.md`](../nodes/README.md), [`docs/nodes/WIRING.md`](../nodes/WIRING.md)):**
  The singleton `fleet_config.max_offline_lease_seconds` governs the longest a node keeps serving member traffic on its last signed `ServingLeaseEnvelope` when `fvpn-control` is unreachable ($\text{node\_lease\_end} = \text{signed\_server\_time} + \text{max\_offline\_lease\_seconds}$ and $\text{member\_lease\_end} = \min(\text{signed\_server\_time} + \text{max\_offline\_lease\_seconds}, \text{effective\_service\_end}, \text{node\_lease\_end})$). Operators and acceptance harnesses (`AT29`) manage this ceiling through `GET`/`PUT /api/v1/admin/fleet-config` rather than editing `fleet_config` in SQL (`D-065`).
- **Range `60`–`86400` and why the floor is `60` (`D-065`, `#176`, `#179`, `node/agent/sync.go`):**
  `max_offline_lease_seconds` accepts integer values in **`60`–`86400`** seconds. The read-only field `default_max_offline_lease_seconds` is `86400` (`24` hours — the `§16.3` ceiling and migration seed, not a deployment recommendation; see [`calibration.md` §1.4](calibration.md)). The **`60` s floor** exists for test labs (`AT29` deadline faults) because `fvpn-agent` renews its serving lease at the configured `RenewLeadSeconds` lead (`renewLead` in `node/agent/engine.go`), clamped to half the lease window and then to at least one second, plus jitter for ordinary populated leases (`node/agent/sync.go`). The lead defaults to `120 s` and `heartbeat_seconds` to `10 s`; the Admin Portal warns below `900 s` (`15` minutes).
- **`GET` → strong `ETag` → `PUT` flow, HTTP outcomes (`428`/`412`/`409`/`422`), `fleet_config.update` audit, and lease timing (`internal/nodes/httpwire/fleet_config.go`, `TestD065_FleetConfigHTTPReadWrite`, `TestD065_AT29_FleetConfigOnlyChangesNewLeases`, `TestD065_FleetConfigReleaseWriterInterleaving`, `TestD065_FleetConfigMissingRowUsesIssuerDefault`):**
  1. `GET /api/v1/admin/fleet-config` returns `200 OK` `FleetConfig` and strong `ETag: "<resource_version>"` (if the singleton row is absent, `GET` returns `max_offline_lease_seconds: 86400`, `default_max_offline_lease_seconds: 86400`, `resource_version: "0"`, `updated_at: "1970-01-01T00:00:00Z"`, `ETag: "0"` without writing).
  2. `PUT /api/v1/admin/fleet-config` requires `If-Match: "<resource_version>"`, a UUID `Idempotency-Key`, `X-CSRF-Token`, `Origin`, and `{"max_offline_lease_seconds": <60..86400>, "reason": "<1..500 chars>"}`. It locks `fleet_config` (`SELECT ... FOR UPDATE`, serializing with `fleetupdate.CreateBatch` without modifying `generation` or release-support columns), increments `resource_version`, appends one `fleet_config.update` audit event on `fleet_config:00000000-0000-0000-0000-000000000001` (`operation_id: null`) containing both `before` (`{"max_offline_lease_seconds"}`) and `after` (`{"max_offline_lease_seconds", "resource_version", "updated_at", "reason"}`) snapshots (even on an accepted same-value write), and returns synchronous **`200 OK`** `FleetConfig` with the new strong `ETag` (creating zero `operations` or `outbox_events` rows).
  3. Missing `If-Match` returns `428 PRECONDITION_REQUIRED`; stale `If-Match` returns `412 RESOURCE_VERSION_CONFLICT` with `details.current_resource_version`; reusing an `Idempotency-Key` with a different payload returns `409 IDEMPOTENCY_CONFLICT` (whereas replaying the same key and payload returns the original `200 OK` body and `ETag` reconstructed from the immutable audit row keyed by `idempotency_requests.id`, so keep `audit_days` retention $\ge$ `idempotency_seconds`); and out-of-range values (`< 60` or `> 86400`), weak `If-Match`, bad `reason`, or unknown fields return `422 VALIDATION_FAILED`.
  4. Existing signed leases (`serving_leases`) and their replays keep their signed `max_offline_seconds`, `expires_at`, and Ed25519 signature; the next lease renewal (`POST /api/v1/agent/lease-renewals`) copies the updated `max_offline_lease_seconds` (`TestD065_AT29_FleetConfigOnlyChangesNewLeases`; see [`operator-guide.md` §3.6](operator-guide.md#36-configuring-the-fleet-offline-lease-ceiling-getput-apiv1adminfleet-config-d-065-d-067-176-179-206-145-163-at29-docsnodesreadmemd-docsnodeswiringmd-internalnodeshttpwirefleet_configgo) for full curl examples).

### Follow-up 16 restore evidence (2026-10-31 EDT)

Security-ops follow-up 12 (#301), run `dd845a7f-2660-431c-a8e6-c513108cc07d`,
passes AT30 on the shared development host: pre-replay database RPO **106.45 s**,
post-replay service usage RPO **0 s**, protocol RTO **66.90 s**, total outage RTO
**74.53 s**, replay **5 events / 5 hashes / 0 lost / 0 duplicate / 0 gaps**.
D-095's exact fresh-observation hold is proved. SECOPS-21 remains open: the
first probe/stored generation 16 exceeds retained 15, but first delivery,
matching local acceptance and the applied ACK remain unproven; capture is
pending devstack follow-up 18 / wire-nodes follow-up 32. Earlier measurements
remain historical, and no candidate-hardware guarantee follows. See the
[current acceptance snapshot](../ops/README.md#follow-up-16-acceptance-snapshot-2026-10-31-edt).
