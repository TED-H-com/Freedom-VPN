# Operator Guide (`docs/handover/operator-guide.md`)

**目前交付：**[交付導覽](../DELIVERY.md)整理現有功能、操作入口與驗證範圍。下列 follow-up 快照保留各自當時的範圍與結果。

**Current delivery:** The [delivery guide](../DELIVERY.en.md) covers current capabilities, operating entrypoints and verification scope. The follow-up snapshots below retain their historical scope and outcomes.

## 保留的節點驗證結果 / Retained node verification

管理介面的「保留的驗證結果」對應 `NodeDetail.serving_read`。`read_at` 是實際驗證讀取時間，沒有新的驗證讀取時，後續心跳不會替它更新時間；`source` 為套用設定時的 `apply` 或執行期間的 `live`。`candidate_generation` 是受檢世代，不是套用完成的 ACK；`verified=false` 表示該次驗證未通過。欄位缺省表示伺服器尚未提供這項投影；`null` 表示目前 incarnation 所選回報沒有可用結果，中央不會回找先前的非空值。`diagnostic` 是有長度限制、可能遭截短的文字，應原樣閱讀，不假設它是完整 JSON。即使 `verified=true`，也不能據此判定節點目前可轉送；仍須依目前的租約、政策及安全檢查判定。

The admin view's “Retained verification result” is `NodeDetail.serving_read`. `read_at` is the actual verifier read time; later heartbeats do not refresh it without a new verifier read. `source` is `apply` during configuration application or `live` during runtime checks. `candidate_generation` identifies the generation checked, not an applied-generation ACK; `verified=false` records a rejected read. An absent field means the server does not provide this projection; `null` means the selected current-incarnation observation has no available result, with no search back for an earlier non-null value. Treat `diagnostic` as bounded, possibly clipped text, not guaranteed complete JSON. Even `verified=true` does not establish permission to forward now; current lease, policy and safety checks still govern forwarding.

欄位語意 / Field semantics: [API contract](../contracts/README.md#revision-15)。已記錄的隔離驗證與剩餘限制 / Recorded isolation evidence and remaining limits: [D164 acceptance](../e2e/at/isolation/d164-acceptance.md)。

**Archived cut:** [follow-up 112](follow-up-112.md), #726 at `e2613805` and the v1.0.1 source changes and verification limits.
**Earlier archived cut:** [follow-up 111](follow-up-111.md), #714 through #725 at `5ea308e6`; source-backed changes, verification boundaries and carried gaps.

<a id="observation-records"></a>

**Observation records (#477).** From the [frozen Observations section](../../tests/handover/testdata/history/follow-up-47/docs_node_README.md.txt): `observation enqueued` is written “Once after a report is durably queued”, with fields “`report_id`, `observed_at` (UTC RFC 3339 with fractional seconds when present), `due_reason`”; `observation submission` is written “Once when each individual submission call finishes”, with fields “`report_ids`, matching `attempt_numbers`, `attempt_scope`, `process_id`, `boot_id`, `started_at`, `duration_ms`, `outcome`, `accepted_report_ids`, `http_status`, `error_code`, `transport_error_class`, `next_retry_at`, `retry_after_ms`”. The scope is explicit: “Attempt numbers start at 1 **per report per process**, increment once for each submission call, and reset on process restart. Correlate them with `boot_id` and `process_id`; correlate queueing and Central acceptance by report ID across restarts. `attempt_scope=process` makes that scope explicit.” Outcomes are `accepted`, `rejected`, `transport_error`, `timeout` or `unconfirmed_response`; `due_reason` is `closed_recovery_binding`, `first_report`, `serving_changed`, `state_changed` or `interval_elapsed`, in that precedence. The [frozen agent-core 52 note](../../tests/handover/testdata/history/follow-up-47/docs_node_followup52-2026-11-04.md.txt) states: “These receipts contain no report body, URL, response error message, credential, token or key. A deduplicated enqueue, idle Step, or waiting retry slot emits neither record.” A process killed inside a submission can lack its completion receipt; the durable uncertainty counter is unchanged. Acceptance still does not establish applied verification. Members' next assembled run reads these records; this cut makes no assembled live claim. In [members 24 (#481)](../../tests/handover/testdata/history/follow-up-48/docs_e2e_at_members_followup24-2026-11-04.md.txt) run dee8492f, “All nine native windows retain 18 stored observations, 18 enqueues and 18 submission attempts; every stored report has its enqueue and accepted attempt, and no in-window enqueue is absent from storage”, and in AT02 “Closed report `01a1a782-6b90-74a8-bcd6-c9a06650a2ec` is enqueued at **17:01:44.722Z**, observed at **17:01:44.720284884Z**, with **`closed_recovery_binding`**” and “Its attempt 1 finishes accepted at **17:01:44.730Z** (duration 6 ms; enqueue to completion **8 ms**)”.

## Restart measurements at #433

Members 18 run 2 (50117c68, #433) records **6.02 s serving readiness** and
**12.55 s counted recovery**, generation **66→66**. D-067 and the combined
same-generation restart still **FAIL**. These are observed times, not a
promised recovery bound or attribution to agent-core 37–43. Its three fresh
receive-only MTU-1280 TCP rows pass under D-151, separately from AT09 overall.
Run 1's reader rejected the production retire phase and never reached the
native matrix; its failures stay failed. [Full cut](follow-up-40.md).

Members 17's **6.01 / 12.70 s** at generation **63**, and members 6's
**36.976 / 41.695 s**, remain historical measurements. Follow-up 16's 401
cause remains unknown. F30-01 is the separate known update behaviour in
§4.3, with no merged fix or verified production restart procedure.

## Operator changes at #369

**Graceful stop:** agent-core 31 lets in-flight local agent work finish for
up to **10 s** after the safe boundary while control I/O stops with caller
cancellation. A stop before that boundary returns without starting the local
work. Real failures still fail closed; the bound does not extend a signed lease
or promise an outage ceiling. The restart lab requires a recorded graceful
exit; forced process death is a separate case.

**D-136 correction — confirmed with D-135 by the owner, 2026-11-03:**
a generation change can close every member on a node while its serving lease
still names another generation. The ordinary stale-lease path installs the
node-wide baseline and ACKs, renews, then Applies, verifies and heartbeats.
The verified deny-all candidate is used only when an Apply error is retained.
The `policy_missing` reason alone does not prove that a generation mismatch
caused a particular historical baseline. No finite outage ceiling is claimed.
D-136's fail-closed reading and D-135's bracket rule are unchanged: baseline →
next successful Apply, every loss counted, recovery required, never waived.
Historical failures stay failed. [Decision and evidence](follow-up-24.md#provisional-decisions-and-findings).

**D-137 / D-146 MTU scope — clamp on main (#432), 2026-11-03.**
New TCP connections of admitted members negotiate at most **1160 MSS** when
their SYN/SYN-ACK has a larger existing MSS option. Smaller and missing
options are untouched. The two non-verdict clamps sit immediately before
general upload/download accepts; DNS-service and probe accepts are unchanged.
No lower tunnel MTU is imposed. Already-established connections need a new
handshake to negotiate the ceiling. This covers IPv4 member forwarding over
standard WireGuard transport headers; extra encapsulation/IPv6 extension
headers need their own budget, and IPv6 overlay remains blocked under D-123.

Members 18 (#433) run 2 passes the receive-only 1280 TCP rows for dual
(IPv4 selected), IPv6 and explicit IPv4 underlays: 64,064 bytes and 64 exact
echoes each; member SYN 1240→1160, origin SYN-ACK 1460→1160, reverse datagrams
73/73 at most 1132 B, 74/74 at most 1152 B, and 72/72 at most 1132 B,
respectively; no PTB. **Provisional D-151** permits that row to pass only on
its unchanged byte predicate plus same-run proof of the MSS rewrite, every
reverse datagram fitting 1280 with none missing, and no PTB. Missing evidence
keeps the row blocked under D-137. Historical F8-02 failures stay failed.

Known-PMTU and routed-hop controls also pass in that run: routed IPv6 learns
1280 through PTB; routed IPv4 uses DF=0 fragmentation in transit, not measured
IPv4 PMTU discovery. **UDP and QUIC over a receive-only link without PTB
remain limitations** (§8.3; §19 AT09). Netlab 34's fixed IPv4 lab and members'
native fixture do not certify real platforms, relay-at-1280 or physical arm64.
[Evidence and limits](follow-up-40.md#members-18-433-two-assembled-runs).

## Operator changes at #356

**D-134 expiry window:** the absolute deadline D includes an intentional
100 ms installation reserve plus 1 ms truncation. The conservative transition
window is **[D−101 ms, D]**, never extra authorization after D. Count every
pre-D and renewal loss; literal zero pre-D loss is not established. Report the
full completed outer-guard distribution per run. The historical 52.596 ms
maximum is a measurement, not a guaranteed ceiling. An install overrun never
opens the guard; the closed generation-0 baseline replaces it atomically.
D-104 / D-120 / AT13 / AT29 predicates are unchanged.

**D-135 rollback — confirmed by the owner, 2026-11-03:** a failed
Apply closes every member on that node until the next successful Apply.
Rollback installs the node-wide generation-0 baseline, preserving revocation;
it does not restore the previous generation. Repeated failures can keep that
baseline indefinitely. The 100 ms bound is an install budget, not an outage
ceiling. Retain the admitted sibling's baseline→recovery bracket and every
lost packet; report the bracket, never waive it. A stronger availability
guarantee requires a separate enforcement design under D-133. Historical AT02
remains failed. [Evidence and owner boundary](follow-up-22.md).

The earlier operator changes below retain their dated scope.

## Operator changes at #351

**Positive DNS cache:** AdGuard v0.107.59 can replace a newer cached answer
with an older outstanding upstream reply that completes after client
abandonment but before its 10 s upstream timeout (F9-INFLIGHT, #345).
TTL is a maximum lifetime, not a minimum retention or cross-query consistency
promise. Independent resolver caches and whole-second expiry also matter.
No exposed setting orders these replies by authority version. When choosing
production `blocked_response_ttl`, retain this limitation; the value remains
the owner's decision. A cache setting is not a fix for this ordering behavior.
[Attribution and measured defaults](../dns/BACKEND.md#215-f10-03--positive-cache-and-ttl-measured-2026-10-31).

**Offline seed:** initial and same-release installs retain the verified archive
and envelope (#351's corrected guide). Seed verifies a private copy and the
whole installed tree without fetching the artifact while that archive exists.
Only an absent archive chooses the guarded signed-URL download. A corrupt or
unreadable archive stops seeding. Preserve the journal and `install/baseline.json`.
Correct the reported problem and rerun `install` with the same signed release
and archive. This can finish a first seed even when the journal has no current
release, provided the journal has no update history and the release matches
the installation record and `current`. Enrollment still needs control.
[Installer hand-off](../updates/node-updater.md#installer-hand-off-d-080-d-089-d-110).

For a node predating v1.0.1, use the verified new installer for the [upgrade](../node/install.md#upgrade). Switching the current release alone cannot add the [boot protection units](../node/install.md#units). The installer copies `fvpn-watchdog` outside the release tree so boot checks still work after rollback. If re-enrollment is pending and old boot files prevent activation, follow [`upgrade --repair-boot-only`](../node/install.md#repair-boot-protection-only). After `boot_repaired`, an accepted original identity can resume activation. Repair leaves the selected agent unchanged. If it cannot protect a pending identity move, preserve state and seek [operator recovery](../node/install-troubleshooting.md#re-enrollment-stopped). Resolve any [unmarked preview objects](../node/install.md#recover-preview-network-objects) separately.

**Dependabot #22:** remains open for owner disposition (#349). All minimatch
paths are development tooling; no production-bundle path was found.
`npm audit fix` changes nothing, and the complete 11.0.3 override breaks
jsx-a11y's nested-label rule after clean `npm ci`. Both dependency files stay
byte-identical. Do not apply that override or dismiss the alert as a repair.
This is a dependency-hygiene item, not a product defect.
[Portal investigation](../portal/DEV.md#development-dependency-advisory--2026-10-31-follow-up-19).

## Reporting and restart changes at #344

Installer 7 requires `--control-url` as a validated HTTPS origin and a readable
`--server-ca`. It generates `result_url` at
`POST /api/v1/agent/update-results`, server trust from that enrollment CA, and
the enrolled node's mTLS certificate/key paths. `allowed_artifact_origins` is
exactly the control origin. Invalid inputs fail before host changes. A
same-release rerun repairs reporting fields/server CA and preserves identity,
usage, updater journal and unrelated settings. `install --allow-loopback` is
an explicit **TEST ONLY** opt-in for an isolated HTTPS lab, false in production.
Updates 11 (#346) closes the artifact-origin question by measurement, with no
rejection: this list grants private / CGNAT exceptions, not an exclusive host
allowlist. The measured non-private artifact origin needs no exception. See [installer configuration](../node/install.md#authenticated-updater-reporting-f10-02-136-13103).

With `allow_loopback` enabled, `fvpn-updater` prints this line once on standard error when `run`, `recover`, `flush`, `apply` or `seed` loads the configuration. The `status` command prints no notice.

`TEST ONLY. allow_loopback requires a separate lab journal, release tree and trust directory.`

If sealing logs `result_url_missing`, the receipt remains **pending**, with its
original bytes and no ACK. Explicit `Engine.Flush` without a sink returns
`VALIDATION_FAILED`; local apply success is not central delivery. Repair the
reporting configuration, then run `fvpn-updater flush --config /etc/vpn-node/updater.json`
to transmit the identical pending receipt once. Verify the central ACK; do not
rebuild the receipt or rerun the update to manufacture a new result.
[Updater 18 evidence](follow-up-20.md#installer-7-and-updater-18--341--342).

After a short agent process restart on the same OS boot, a still-valid original
signed lease can retain serving without a new control response, intermediate
baseline or Apply. Adoption requires matching desired/applied generation,
the original clock anchor, a fresh serving heartbeat, eligible release,
fresh DNS/probe checks, full kernel/topology verification, healthy meter
ownership and clear identity/updater barriers. Operators can see retained then
adopted serving under the **same absolute deadline**. Ordinary stop checkpoints
the last usage delta and leaves its epoch open; updater withdrawal still
finalizes it. Failed qualification closes forwarding while keeping control
access; OS reboot or a lost anchor cannot adopt the old lease. Same-generation
repair queues the failed verifier report before repairing with the original
lease; recovery does not erase that observation. Retain agent/watchdog reason
logs and all baseline/heartbeat producer rows for isolation 10. This contract
does not identify ISO-F6-03's historical writer or establish zero pre-D loss.
[Agent 28 evidence and D-133](follow-up-20.md#agent-core-28--344-historical-writer-still-unattributed).

Historical follow-up 17 evidence cutoff: **#313**, main `7e044c71`. The
[follow-up 17 operator evidence](follow-up-17.md) records AT10 PASS under
D-120, D-118 activation, D-123 IPv6Block posture, DNS per-type replies, and
the three retained live failures. It distinguishes harness-proved results
from acceptance not yet proved; dated follow-up 15/16 sections retain their
historical status.

This guide defines the routine operational runbooks for Freedom VPN administrators (`§6`–`§15`, `§17`–`§18`).

For API examples, use the admin role cookie and obtain `ADMIN_CSRF_TOKEN` from `GET /auth/session?role=admin`; authenticated mutations also require the exact configured Origin ([control authentication](../control/AUTH.md)).

All administrative browser sessions require OIDC authentication with MFA (`amr: ["mfa"]` or configured `acr`) via `/auth/login?role=admin` (`§9.1`, `§16.1`). High-risk mutations (`POST /api/v1/admin/nodes/{node_id}/revoke`, `DELETE /api/v1/admin/nodes/{node_id}`, `POST /api/v1/admin/update-batches`, `POST /api/v1/admin/policies/{definition_id}/activate`) additionally require recent authentication within `recent_auth_seconds` (`900s`, `403 RECENT_AUTH_REQUIRED` if stale) and explicit confirmation in the Admin Portal (`§9.1`, `§16.1`, `§18.1`).

---

## 1. Daily and Weekly Operational Checklists (`§17.1`, `§18.1`)

Open `/admin`. A signed-in member can choose **Sign in as an administrator**
to sign in for that page. **Overview** links to filtered node, member and update lists. When no node is published
it shows the steps to the first exit. Confirm actual forwarding separately.

**Before starting the services.** Follow §7.2 of the [deployment runbook](deploy.md)
as `fvpn` with each unit’s environment. Check `fvpn-control -version` and
`fvpn-worker -version` against the intended build. Neither reads configuration.
Run `-check-config` on each binary with `-config /etc/fvpn/control.json`
after editing settings or if startup logs only a setting name. Both `-check-config` and `-check-connections` reject a remote database host without verified TLS and never connect to it. The packaged systemd units run `-check-config` before each start. A direct start without that check logs one warning and continues to open the database. The walkthrough’s journal step still counts lines containing “without verified TLS”. Keep `netbird_token_file` at `0600`.

Run `-check-connections` while stopped. It repeats the local checks, tests
the database connection if the configuration passes, reads each Stripe
price and tests local listeners.
Control reads OIDC discovery and opens `public_address`, `agent_address`
and `metrics_address` together. The worker reads NetBird groups with its
member and node credentials, rechecks the database URL before opening
the feed inventory pool, checks active feeds and release storage, and
opens `metrics_address`. Each closes its listeners. A failed check exits 1.
Read the count for failures that allow startup but delay access changes,
checkout, billing, feed refreshes or release verification. NetBird writes,
individual release files and client reachability need separate checks.
At startup compare `build` in `effective configuration` with the version
line. For `listening address unusable` check the address in the named setting, local
interface and port, including whether another process holds it.

The worker reads the NetBird group list once per distinct combination of `netbird_url`, `netbird_deployment`, `netbird_token_file` and effective timeout. The timeout is the shorter of `worker_job_seconds` and the adapter timeout (10 seconds for members, `fetch_seconds` for nodes).

On an issuer mismatch the check says `the discovery document issuer must match oidc_issuer exactly, trailing slash included` without repeating either value.

**Operator commands.** `-h` prints usage on stderr and exits 0 for
`fvpn-fup-admin`, `fvpn-member-admin`, `fvpn-usage-admin`,
`fvpn-retention-purge`, `fvpn-billing-inventory`, `fvpn-netbird-inventory`
and `fvpn-netbird-bootstrap`. A settings error identifies the flag or
setting and why the file cannot be read or parsed, without printing its
path or value. Check the file’s permissions, size, JSON and setting names.

For `fvpn-netbird-bootstrap` use the `fvpn_control` role as in
[Steps 12 and 16](first-deployment.md#step-12-enable-start-and-read-back-the-central-units).
A database failure explains why without printing the address.
`remove-default-policy` and the first paid-group read in `access` can be
retried unchanged. Once `access` starts writing, earlier changes survive
a database failure, interruption or timeout. Run it again with the same
arguments to make only the missing changes.

### 1.1 Daily Operator Tasks

1. **Review Admin Overview (`/admin`)**:
   - The overview reads `GET /api/v1/admin/nodes` and `GET /api/v1/admin/members` and checks the update batch when a node identifies one. If it flags an incomplete list, treat the counts as partial. Check online, stale and offline nodes (`control_status`) and member status.
   - Review policies and threat feeds (`threat_feed_status`), releases and the audit log separately with `GET /api/v1/admin/policies`, `GET /api/v1/admin/releases` and `GET /api/v1/admin/audit-events`. Check the ledger mode in `usage_ledger_state` (`normal`, `frozen` or `reconciling`).

   - The [portal’s 13-rule node summary](../portal/README.md#10-node-summary-181) describes only the listed node fields. Only `online_serving` gets the green success badge. The overview chooses the latest readable `last_seen_at` by parsed instant, displays the original API string, and uses the no-report label when none is readable.
2. **Inspect Failed or Stuck Asynchronous Operations (`GET /api/v1/admin/operations/{operation_id}`)**:
   - Check `fvpn_worker_operations{status}` on `127.0.0.1:9092/metrics` (#652): the count of operations that are `pending`, `running`, `failed` or `partially_succeeded`, with `fvpn_worker_operations_last_update_timestamp_seconds` for when one in each status last changed and `fvpn_worker_operations_oldest_update_seconds` for how long the one that changed least recently has gone without a change (`docs/control/WORKER.md`). Every worker exports the same fleet-wide values, so take the largest value across workers. A failed or partially succeeded operation that changed in the last day, or a pending or running one that has not changed for an hour, needs a look; the [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) gives the alerts. None of the three is exported while the worker cannot read them, and the worker logs `OPERATIONS_READ_FAILED` once.
   - List those operations with their error codes, the most recent change first:
     ```sql
     SELECT id, kind, status, resource_type, resource_id, error_code, updated_at
     FROM operations
     WHERE status IN ('pending', 'running', 'failed', 'partially_succeeded')
     ORDER BY updated_at DESC;
     ```
   - Check the Prometheus counter `fvpn_worker_dead_letters` on `127.0.0.1:9092/metrics` and inspect dead-letter outbox events (`00003_ledger_and_work.sql`, `00100_control.sql`, `docs/control/WORKER.md`):
     ```sql
     SELECT id, event_type, attempt, dead_lettered_at, last_error_code
     FROM outbox_events
     WHERE dead_lettered_at IS NOT NULL
     ORDER BY dead_lettered_at DESC, id;
     ```
   - Check that queued work is moving: the worker exports `fvpn_worker_outbox_due`, the undelivered outbox events that are due now, and `fvpn_worker_outbox_oldest_due_seconds`, how long the oldest of them has been due, on `127.0.0.1:9092/metrics` (#636, `docs/control/WORKER.md`). Every worker exports the same fleet-wide values, so take the largest value across workers. An oldest due age that keeps growing while `fvpn_worker_held` reads `0` and the ledger is in `normal` mode means the workers are not delivering: check the worker journals, `fvpn_worker_active` and the database connection budget. [Walkthrough Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) gives the alert. Neither gauge is exported while the worker cannot read them, and the worker logs `OUTBOX_BACKLOG_READ_FAILED` once. Each worker also exports `fvpn_worker_outbox_backlog_read_age_seconds`, the time since its own last successful read (#644). A value that keeps growing past five minutes means that worker has stopped reading its backlog, even while the two gauges still look healthy: check its journal and `fvpn_worker_active`, and the [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) alert.
   - Check that the usage ledger is in `normal` mode: `fvpn_worker_usage_ledger_mode{mode="normal"}` reads `1` on `127.0.0.1:9092/metrics` outside a restore (#660, `docs/control/WORKER.md`). A ledger left `frozen` or `reconciling` keeps the workers to recovery work and stops fair-use sweeps; `fvpn_worker_usage_ledger_mode_seconds` says how long ago a freeze, `begin-recovery` or `complete-recovery` last set it. Finish or investigate the recovery with [§6.1](#61-freezing-and-recovering-the-usage-ledger-freeze-begin-recovery-complete-recovery). The [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) gives the alert. Neither is exported while the worker cannot read them, and the worker logs `USAGE_LEDGER_READ_FAILED` once.
   - Check that billing webhooks are applied: `fvpn_worker_billing_inbox{status}` on `127.0.0.1:9092/metrics` counts the provider webhook events the worker has not applied yet, by `pending`, `processing` and `failed`, and `fvpn_worker_billing_inbox_oldest_seconds{status}` says how long ago the oldest in each status was received (#662, `docs/control/WORKER.md`). A webhook stays `failed` once its `billing.inbox_received` dispatch is dead-lettered, and the [billing guide](../billing/README.md) calls one that stays failed an anomaly to look into. A failed webhook whose `last_error_code` is `MEMBER_ALREADY_SUBSCRIBED` belongs to a member's second paid subscription and binds only once the first is no longer active; [a second paid subscription](../billing/README.md#a-second-paid-subscription) says what to do (#697). The [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) gives the alert. List the events that are not applied, the oldest first:
     ```sql
     SELECT id, event_type, processing_status, attempt, received_at, last_error_code
     FROM inbox_events
     WHERE processing_status <> 'succeeded'
     ORDER BY received_at, id;
     ```
     Neither gauge is exported while the worker cannot read them, and the worker logs `BILLING_INBOX_READ_FAILED` once.
   - Check that requests and jobs are not waiting for database connections: control on `127.0.0.1:9091/metrics` and each worker on `127.0.0.1:9092/metrics` export their own connection pool as `fvpn_control_db_pool_*` and `fvpn_worker_db_pool_*` (#664, `docs/control/README.md`, `docs/control/WORKER.md`). `_connections{state="acquired"}` at `_max_connections` means every connection is in use, a growing `_acquire_wait_seconds_total` means requests or jobs are waiting for one, and a growing `_canceled_acquires_total` means some gave up before they reached the database. Look for long-running statements in `pg_stat_activity`, and check the [connection budget](first-deployment.md#step-4-provision-postgresql-roles-and-migrations) before you raise `control_db_max_connections` for control (#666) or change `worker_concurrency` for a worker. For control, `fvpn_control_db_multi_connection_requests_total{route}` names the routes whose requests held more than one connection at once (#668). `fvpn_control_command_transaction_waits_total` growing while the pool alerts stay quiet means commands are queuing at control's command transaction limit, one fewer than `control_db_max_connections` (#670). The [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) gives the alerts.
3. **Check Exit Node Health & Update Batch Attention Flags (`/admin/nodes`, `/admin/updates`)**:
   - Investigate any node with `control_status != 'online'`, `safety_status != 'passed'`, `data_health = 'failed'`, any `checks` entry (`internet_only`, `dns_policy`, `tunnel_probe`) with `status != 'passed'`, or any update target flagged `needs_attention = true` or `unconfirmed = true`.
   - Check `fvpn_worker_update_targets{state}` and `fvpn_worker_update_targets_oldest_phase_seconds{state}` on `127.0.0.1:9092/metrics` (#656): the active targets of update batches still in progress that need attention, wait for their node or are in progress, and how long the oldest in each state has been in its current phase (`docs/control/WORKER.md`). Every worker exports the same fleet-wide values. A `needs_attention` count above 0 means a batch to open in `/admin/updates`, where the target's `error_code`, `stage` and `recovery_required` say what failed ([§4.4](#44-monitoring-targets-observation-authority-and-handling-needs_attention--unconfirmed-get-apiv1adminupdate-batchesbatch_id-d-068-140-150-189-docsupdatescentral-lifecyclemd-internalfleetupdateservinggo-internalfleetupdateprogressgo)); an `in_progress` age past an hour or a `waiting_online` age past a day needs the same look. The [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) gives the alerts. The gauges do not count `unconfirmed`, so keep checking that flag on the batch. Neither is exported while the worker cannot read them, and the worker logs `UPDATE_TARGETS_READ_FAILED` once.

   - Central status ages from the last accepted receipt (`last_seen_at`): stale at `min(90 seconds, online_seconds)` and offline at `online_seconds`. `node.staleness.sweep` is scheduled at `min(reconcile_seconds, 60 seconds)`; dispatch or retries can delay visibility. Investigation includes the last accepted receipt, worker/scheduler health and sweep dead letters. An accepted report restores `online`; status alone proves neither route withdrawal nor loss of lease-authorized forwarding. See [liveness calibration](calibration.md#14-lease-durations-max_offline_seconds-node-lifetimes-and-health-attestation-61-64-13-163-165-d-053-d-058-d-074).
   - The worker counts published exits on `127.0.0.1:9092/metrics`: `fvpn_worker_published_exits{control_status,safety_status}` by their node's control and safety status, and `fvpn_worker_published_exits_observed{publication_observed}` by observed publication state, read after each node schedule cycle (#633, `docs/control/WORKER.md`). Every worker exports the same fleet-wide counts, so take the largest value across workers. A published exit whose node is not `online`, whose safety status is not `passed` or whose publication is not `active` needs the investigation above; [walkthrough Step 17](first-deployment.md#step-17-publish-the-exit-and-read-back-end-to-end) gives the alerts. Neither gauge is exported while the worker cannot read them, and the worker logs `PUBLISHED_EXITS_READ_FAILED` once.
   - The worker counts every registered node, published or not, on `127.0.0.1:9092/metrics` (#658, `docs/control/WORKER.md`): `fvpn_worker_registered_nodes{control_status,safety_status}` by control and safety status, `fvpn_worker_registered_nodes_data_health{data_health}` by data health, and `fvpn_worker_registered_node_checks{check,status}` by each check in each node's latest accepted report and its status. Every worker exports the same fleet-wide counts, so take the largest value across workers. A node that is not `online`, whose safety status is not `passed` or whose data health is `failed`, and any `failed` check, needs the investigation above, also for a node whose exit is not published; so does a `not_run` count for `internet_only`, `dns_policy` or `tunnel_probe`. [Walkthrough Step 15](first-deployment.md#step-15-register-and-install-the-node) gives the alerts. None of them is exported while the worker cannot read them, and the worker logs `REGISTERED_NODES_READ_FAILED` once.
4. **Check Audit Anomalies (`fvpn_control_audit_rows_omitted_total`)**:
   - Check that `fvpn_control_audit_rows_omitted_total` on each control's `127.0.0.1:9091/metrics` did not increase over the last day (#650). It counts, by reason, each time an audit read omitted a stored row that does not fit the API contract, from `0` at control's start; the [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) gives the alert. Each increase matches a `WARN audit row omitted` line in the control journal with the row ID and reason; summed over reasons, the counter equals the `audit_anomalies_total` that line carries.

### 1.2 Weekly Operator Tasks

1. **Verify PostgreSQL Backup & WAL Archive Freshness (`§17.2`)**:
   - Confirm that daily base backups and continuous WAL archiving (`archive_timeout = 300s`) succeeded and that the latest restorable timestamp is within `< 15 minutes`.
   - Between these checks, the worker's `fvpn_worker_wal_*` gauges on `127.0.0.1:9092/metrics` show the database server's archiver: whether archiving is on, how long ago it last archived a WAL segment, and whether its last push failed (#638, `docs/control/WORKER.md`). [Walkthrough Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) gives alerts for the [backup guide's §5.1 thresholds](../ops/backups.md#5-monitoring--alerting-signals-165-172) and for a missing age, which means archiving is off, nothing has been archived since a statistics reset, or the worker cannot read the archiver; treat it as a failure.
   - `fvpn-backup-metrics.timer` writes the repository's state every 15 minutes to `/var/lib/fvpn-backup-metrics/fvpn-backup.prom` for a node_exporter textfile collector: whether the repository is ok, the backup sets of each type, sets with checksum errors, and the stop time of the newest full, differential and incremental backup (#640). The [backup guide's §5.2](../ops/backups.md#52-last-successful-base-backup-age-pgbackrest-info) gives alerts for a failed repository, a file the timer stopped writing, no backup in 26 hours and no full backup in 8 days. [Walkthrough Step 5](first-deployment.md#step-5-provision-the-first-backup-before-enabling-timers) enables the timer.
   - After each passing run, the daily verify unit replaces `/var/lib/fvpn-backup-metrics/fvpn-backup-verify.prom` beside it with the pass time, the local restore time, both archive lags and the applied migration count (#642). A failed run leaves the file, so the pass time ages; the [backup guide's §5.2](../ops/backups.md#52-last-successful-base-backup-age-pgbackrest-info) alerts when no verification has passed for 26 hours.
2. **Review Fair-Use Policy (FUP) Tier Distribution, Threat-Feed Refresh State & DNS Resolver Publication (`/admin/policies`)**:
   - Check `fvpn_worker_dns_profiles{state}` and `fvpn_worker_threat_feed_valid_until_seconds{feed_code}` on `127.0.0.1:9092/metrics` (#654): the active DNS profiles that the document lookup serves and does not serve, and when the approval of each active threat feed revision ends (`docs/control/WORKER.md`). Every worker exports the same fleet-wide values. An `unserved` count above 0 for more than 30 minutes, or a feed approval that ends within two weeks, needs a look; an ending approval needs a new threat feed revision with a later `valid_until`, activated with a profile revision that pins it. The [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) gives the alerts. Neither is exported while the worker cannot read them, and the worker logs `DNS_PUBLICATION_READ_FAILED` once.
   - Check `GET /api/v1/admin/policies?type=threat_feed` (`PolicyDefinition.threat_feed_status`, `D-054`, `D-058c`) and inspect `dns_publication_heads`, `dns_resolver_documents` (`00180_dns_publish.sql`), `dns_feed_refresh_state`, and `dns_feed_contents` (`00181_dns_feed_contents.sql`) to confirm all DNS profiles and threat feeds are healthy (`§12.2`, `§12.5`, `docs/dns/PUBLISH.md`, `docs/dns/FEEDS.md`):
     ```sql
     SELECT h.definition_id,
            d.profile_code,
            h.profile_revision_id,
            h.policy_generation,
            d.id AS document_id,
            d.document_sha256,
            h.status,
            h.updated_at
     FROM dns_publication_heads h
     JOIN dns_resolver_documents d
       ON d.definition_id = h.definition_id
      AND d.profile_revision_id = h.profile_revision_id
      AND d.policy_generation = h.policy_generation
     ORDER BY h.updated_at DESC;
     ```
     ```sql
     SELECT r.feed_revision_id,
            r.last_good_content,
            r.last_error_code,
            r.consecutive_failures,
            r.last_attempt_at,
            r.last_success_at,
            r.next_attempt_at,
            c.rule_count,
            c.size_bytes
     FROM dns_feed_refresh_state r
     LEFT JOIN dns_feed_contents c
       ON c.feed_revision_id = r.feed_revision_id
      AND c.content_sha256 = r.last_good_content
     ORDER BY r.last_attempt_at DESC NULLS LAST;
     ```
3. **Check the Scheduled Retention Purge (`purge_retained`, `§15.4`, `§16.4`, `F-03`)**:
   - `fvpn-retention-purge.timer` runs `fvpn-retention-purge` daily at 04:30 UTC as `fvpn_retention` (#577, [walkthrough Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units)). It purges raw usage payloads older than `raw_usage_retention_days`, usage rollups older than `rollup_retention_months` and audit events older than `audit_retention_days` from `usage.json`; `retention_config.raw_usage_days` enforces `>= 35` days and keeps payloads in months with `gap = TRUE`, and `retention_config.audit_days` enforces `>= 180` days. It also clears the email, display name, admin notes, suspension reason and device names of members closed longer ago than `closed_member_retention_days` (default 30; `retention_config.closed_member_days` enforces `>= 30` days), deletes their browser sessions and keeps their id, status and billing records (#600). Read the week's runs with `journalctl -u fvpn-retention-purge.service --since -7d --no-pager`: each run prints one JSON line per target with `deleted_rows`, or `cleared_members` for `closed_members`, and an `error` line gives the cause, the effect on that target and what to do next. Each worker also exports `fvpn_worker_retention_purge_last_timestamp_seconds`, when the newest successful purge of each target started, from the same `retention.purge` audit rows (#646). A target whose value is `0`, or more than 26 hours old, has not purged since the last daily run: read its line in the journal, and see the [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) alert.
   - On `cutoff violates retention policy` raise the named usage setting to the indicated `retention_config` minimum. For an unknown target run this release’s `fvpn-migrate up`. For missing privileges check the named database URL file and `fvpn_retention`. The next run retries a 30-second lock wait, a 30-minute statement timeout or repeated collisions. An interruption or the one-hour limit identifies targets left unstarted. Check connectivity after a lost connection. For an unconfirmed commit look for that target’s `retention.purge` audit row. Rerunning is safe. The last error counts failures across all four targets and the command exits 1.
   - Service logs are not a `purge_retained` target. The journald drop-in from [walkthrough Step 1](first-deployment.md#step-1-create-the-service-account-and-directories) removes them after 7 days on each host (#578).
   - To purge outside the schedule, run `systemctl start fvpn-retention-purge.service`, or connect as `fvpn_retention` and call the function directly `[production only]`:
     ```sql
     -- [mechanical-check: mutating-maintenance-sql]
     SELECT purge_retained('usage_event_payloads', now() - interval '90 days', 'weekly scheduled retention purge');
     SELECT purge_retained('audit_events',         now() - interval '365 days', 'weekly scheduled retention purge');
     ```
4. **Check Certificate & Signing Key Expiry Windows (`§6.4`, `§16.2`)**:
   - Run `fvpn-vault inspect -vault EXISTING_VAULT` against the service's vault and review each key's `state`, `not_before`, `not_after` and `window_status` for active keys within 14 days of `not_after`; follow [metadata inspection](../pki/inspect.md#metadata-inspection). Metadata inspection does not check private-key usability; use the documented `-check-keys` option when that check is needed. Node trust adoption is a separate check in [Node trust files](../node/install.md#node-trust-files). Between these checks, control's `fvpn_control_signing_key_not_after_seconds{purpose}` shows the `not_after` of the key it uses for each purpose except `release`, or `0` when it has none, so the [walkthrough's Step 6](first-deployment.md#step-6-initialize-the-central-signing-vault) alert fires two weeks before a key expires (#648).
   - The front check and `public_origin` require an ASCII host. An empty explicit port, as in `https://vpn.example.com:`, uses port 443.
   - Read the TLS expiry gauges on control's metrics listener with `curl -s http://127.0.0.1:9091/metrics | grep -E '^fvpn_control_(tls_certificate|public_origin_tls|netbird_tls|oidc_issuer_tls)_'`. `fvpn_control_tls_certificate_not_after_seconds` is the earliest expiry, in Unix seconds, of the chain control serves and of `agent_ca_file` (#570); the `server` value follows the pair control rereads every minute (#618), and the `agent_ca` value follows the `agent_ca_file` bundle control rereads on the same interval (#620). With `public_origin_tls_check_seconds` set, `fvpn_control_public_origin_tls_not_after_seconds` is the earliest expiry of the chain the HTTPS front serves at `public_origin`, and `fvpn_control_public_origin_tls_check_success` is `0` when the last check failed or could not connect; control then logs `public origin TLS check failed` with a `reason` (#602). The same setting checks the NetBird management host from `netbird_url`, where members' NetBird apps connect, as `fvpn_control_netbird_tls_not_after_seconds` and `fvpn_control_netbird_tls_check_success`, and logs `NetBird management TLS check failed` (#616). It also checks the identity provider host from `oidc_issuer`, where members sign in, as `fvpn_control_oidc_issuer_tls_not_after_seconds` and `fvpn_control_oidc_issuer_tls_check_success`, and logs `identity provider TLS check failed` (#631). Renew any certificate within 21 days of expiry by [walkthrough Step 7](first-deployment.md#step-7-issue-tls-certificates-and-plan-their-renewal); when the `agent_ca` value is the near one, roll the node CA over by [§8.4](#84-rolling-over-the-node-client-ca-node-ca). Control rereads its own pair every minute and serves a renewed pair to new connections without a restart; a pair it refuses leaves the working pair in place and is logged once as `control TLS certificate reload failed` with a `reason` (#618). Control rereads `agent_ca_file` the same way, and a bundle it refuses leaves the working bundle in place and is logged once as `control agent CA reload failed` with a `reason` (#620). The front check reads the front again on its next interval.

---

## 2. How to Read Operations, Audit Events, and OpenAPI Contract Status (`§14.4`, `§14.5`, `§15.3`, `D-029`, `D-056`, `D-057`, `D-059`, `D-070`, `D-071`, `D-072`)

### 2.1 Asynchronous Operations (`GET /api/v1/admin/operations/{operation_id}`, `GET /api/v1/member/operations/{operation_id}`)

The progress panel names the steps and their states. For a failed or
partly completed change, give support the explanation, error code and
operation ID. **Find this change in the audit log** opens the request at
`/admin/audit?request_id=…`.

Side-effecting commands that touch external systems (NetBird, AdGuard Home, node desired-state rollout) never block HTTP transactions on external I/O (`AGENTS.md §2, §4`). Instead, they commit desired state in PostgreSQL, enqueue an `outbox_events` row, and return `202 Accepted` with an `Operation` resource.

- **Important Contract (`AGENTS.md §4`)**: Desired state and observed state are always separate. A `202 Accepted` response means the intent is recorded—**never** that the external effect has completed.
- **Operation Kinds (`OperationKind`, `contracts/openapi.yaml`)**:
  - Node & release operations: `node.enroll`, `node.update`, `node.publish`, `node.disable`, `node.unpublish`, `node.revoke`, `node.retire`, `release.register`, `update_batch.create`, `update_batch.retry`
  - Member & billing operations: `checkout.create`, `member.update`, `member.suspend`, `member.unsuspend`, `member.grant`, `member.grant_revoke`, `member.device_authorize`, `member.device_revoke`
  - Policy operations: `policy.activate`
- **Operation Statuses (`operations.status`)**:
  - `pending` -> `running` -> `succeeded` | `partially_succeeded` | `failed` | `superseded`
- **Database Guard (`F-01`, `00005_evidence_and_deadlines.sql`)**:
  An operation row in `operations` cannot transition to `status = 'succeeded'` unless its JSONB `steps` array and `observed_refs` array are non-empty and every step with `required = true` has `status = 'succeeded'` and a non-empty `observed` evidence object (read-back proof from NetBird, AdGuard Home, or node observation).
- **Worker Contention Is Not Failure (`#205`, `#208`, `internal/members/runtime/runtime.go`, `docs/members/README.md`, `apps/portal/e2e/portal.spec.ts`)**:
  Operations are **never** marked `failed` because two worker goroutines handled the same member concurrently. In `internal/members/runtime/runtime.go` (`#205`), `SyncDevice` acquires a transaction-scoped non-blocking PostgreSQL advisory lock (`pg_try_advisory_lock(hashtextextended(device_id, 120))`) before device reconciliation and `SyncMember` acquires the same non-blocking advisory lock on `"member:" + member_id` before the NetBird side-effect pass and convergence transaction; if another worker goroutine already holds the lock, or if `db.ErrLeaseLost` or `entitlement.ErrConflict` (`resource_version` CAS conflict) occurs, the handler returns the error to the outbox dispatcher for normal retry without calling `failOperations`, keeping the operation's `netbird` step `pending` or `running` until the winning pass completes it. Discovery denials (`device.authorize` and `identity_binding.rejected`) for unmapped peers are audited once per decision transition (tracked in `external_bindings` under `external_kind = 'discovery_decision'`), attributed to `fleet_config:00000000-0000-0000-0000-000000000001` (`fleet_config`), never to an invented member (see §7.1 below). Portal follow-up 13 (`#208`, `apps/portal/e2e/portal.spec.ts`, restoring default worker concurrency `4` in `deploy/devstack/compose.yaml`) asserts that operations are never observed `failed` in the live suite.

The admin operation view exposes only bounded step failure causes, including `member_forwarding_unconfirmed`, the `data_path_probe` reason vocabulary (`forwarding_disabled`, `stale_generation`, `tunnel_not_passed`, `check_failed`, `serving_checks_unconfirmed`, `isolation_unconfirmed`, `readiness_unconfirmed`, `lease_unconfirmed`), `desired_state_unavailable`, the publication/read-back vocabulary, and `publish_rejected:<400..599>`. Other stored messages, and every member operation view, use `Step failed; quote the operation ID.`; a generic message is not evidence that no internal cause was recorded. See [control operations](../control/OPERATIONS.md), [node wiring](../nodes/WIRING.md), and `internal/operations/operations.go` for the allowlist.

After an upgrade, an operation marked `superseded` cannot confirm withdrawal. Check the new operation for the exit’s current intent. A `partially_succeeded` withdrawal confirms the central action only. The original installation has yet to acknowledge it.

升級後，狀態為 `superseded` 的作業無法證明路由已撤回。請查看依出口目前設定建立的新作業。撤回作業若顯示 `partially_succeeded`，表示僅確認中央端已處理，尚未收到原安裝身分的節點回報。

Inspecting an operation via API `[Verified on dev/test stack]`:
```bash
curl -fsS "https://vpn.example.com:8443/api/v1/admin/operations/${OPERATION_ID}" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}"
```

### 2.2 Audit Events (`GET /api/v1/admin/audit-events`)

In **Operations & Audit**, filter the full log by **Request ID**, **Actor ID**
or dates. Text search covers only the current page. Each action has a name
and its stored code. Changes appear one field per line with hidden values
identified. Follow a node, enrollment, member or update batch link to its
record, or a node actor link to the reporting node. For an operation choose
**Show progress** to inspect NetBird and exit steps.

Use **Audit history of this node** or **Audit history of this member** on
the corresponding page to limit the log to that record. **Show events for
all records** removes the restriction. To recover an enrollment status
page, filter for enrollments and choose **Open enrollment page**, or follow
the enrollment link under **Installs of this node**. Neither reveals the code.

Every administrative, member, agent, or system mutation appends an immutable row to `audit_events` in the same transaction (`§15.3`, `F-02`).

- **Canonical Formatting (`D-029`, `D-035`, `D-059`, `docs/control/OPERATIONS.md`)**:
  - `actor_role`: `admin` | `member` | `node` | `system`
  - `actor_id` (DB column `actor`): Canonical UUID (`audit.SystemActor.ID` is `00000000-0000-0000-0000-000000000003`; SQL `purge_retained()` uses `00000000-0000-0000-0000-000000000000` per `D-035`).
  - `resource`: Canonical `<resource_type>:<uuid>` where `<resource_type>` is one of the 15 contract `ResourceType` values (`node`, `exit`, `enrollment`, `member`, `member_device`, `member_group`, `entitlement_grant`, `checkout_session`, `policy_definition`, `policy_revision`, `release`, `update_batch`, `update_target`, `admin_identity`, `fleet_config`; system singleton `fleet_config:00000000-0000-0000-0000-000000000001`).
  - `result`: `succeeded` | `failed` | `denied`
  - `before` / `after`: Redacted JSON snapshots (secrets, tokens, private keys, and raw webhook payloads are never stored).

Querying audit events filtered by resource and action `[Verified on dev/test stack]`:
```bash
curl -fsS "https://vpn.example.com:8443/api/v1/admin/audit-events?resource=node:0196ed00-0000-7000-8000-000000000301&limit=20" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}"
```

### 2.3 OpenAPI Contract Inventory (`50` Operations) (`D-065`, `D-067`, `D-071`, `D-072`, `D-075`, `D-076`, `D-077`, `D-081`, `#164`, `#176`, `#179`, `#191`, `#195`, `#200`, `#206`, `#211`, `#213`, `#216`, `#217`, `#223`, `#238`, `#243`, `#244`, `docs/contracts/README.md`, `docs/nodes/WIRING.md`, `docs/portal/README.md`, `pkg/apierr/apierr.go`)

On the admin device list, filter by recorded traffic to see which members
used an exit. The latest retained nonzero sample gives the exit and the
end of its metering interval. A device can be authorized without a sample.
A sample does not tell you if the device is still online. For automation,
use `GET /api/v1/admin/devices?traffic_only=true`, follow `next_cursor` with
the same filters, and group by `member_id` even when display names match.

Use `connections_only=true` for devices with a positive NetBird observation.
`last_peer_connected_at` records that observation independently of traffic
and authorization. Neither timestamp proves a current connection.

`contracts/openapi.yaml` (OpenAPI `1.14.0`, revision 18) defines **50 HTTP operations** across `/api/v1`. All 50 are wired in `apps/control` on `main` (wire-nodes follow-up 17 `#179` wired `getFleetConfig` and `updateFleetConfig` at `GET`/`PUT /api/v1/admin/fleet-config` in `internal/nodes/httpwire/fleet_config.go`, `D-065`; wire-nodes follow-up 19 `#200` wired `listNodeIncarnations` at `GET /api/v1/admin/nodes/{node_id}/incarnations` in `internal/nodes/httpwire/handlers.go` and `internal/nodes/incarnations.go`, `ENR-03`; and wire-members follow-up 10 `#244` wired `listAdminDevices` at `GET /api/v1/admin/devices` and `authorizeMemberDevice` at `POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize` in `internal/members/httpadapter/reads.go` and `internal/members/httpadapter/commands.go`, `D-077`, `D-081`; see §3.1, §3.5, §3.6, §6.1, and §7.1 below):

Wire-members follow-up 11 (#297) registers `revokeMemberGrant`; the generated
fallback is retired for the configured application. D-105 central acceptance
merged #296: the current mTLS identity presents one retired same-node origin,
with enrollment strictly after retirement and interval end ≤ retirement plus
central `sampling_interval_bound_seconds` (D-112, default 10 s). Original event
identity/hash and the per-stream ACK are preserved. Node retention/upload
merged #299 and is active through agent-core follow-up 25's D-118 hook (#312);
usage AT follow-up 5 still owns live hand-off assertions. D-106's optional
nullable `ObservationReport.tc_evidence` has its producer helper in #295;
agent-core follow-up 25 (#312) wires the authoritative observation. Absent/null means no
retained read. Existing error rows remain unchanged.
Publication-gate cause stays in `Operation.steps[].message`, including
`member_forwarding_unconfirmed (lease_unconfirmed)`.

- **Node Incarnation History (`GET /api/v1/admin/nodes/{node_id}/incarnations`, `listNodeIncarnations`, `ENR-03`, `#191`, `#200`, `#210`, `internal/nodes/incarnations.go`, `internal/nodes/httpwire/handlers.go`)**:
  `ListNodeIncarnations` returns a cursor-paginated `NodeIncarnationList` (`limit` `1..100`, default `50`) ordered newest first (`created_at DESC, id DESC`). Each `NodeIncarnation` exposes `incarnation_id`, `bound_public_key_sha256` (lowercase hexadecimal encoding of `public_key_fingerprint`, the SHA-256 of the DER SubjectPublicKeyInfo), `bound_at`, `current` (`incarnation_id == nodes.current_incarnation_id`), `state` (`"active"` when `revoked_at IS NULL`, else `"retired"`), `retired_at` (`revoked_at`), `retire_reason` (`null` while active; when retired: `"reinstall"` if a later `node_incarnations` row exists for the same `node_id`, else `"revocation"` if `nodes.lifecycle_state` is `'revoked'` or `'retired'`, else `"supersession"`), and per-incarnation retained `usage` (`upload_bytes` and `download_bytes` decimal strings summed from accepted `usage_samples` rows for `(node_id, incarnation_id)`, plus `through` from `usage_checkpoints.updated_at`). Usage remains permanently attributed to the `(node_id, incarnation_id)` that produced it and never moves to a reinstalled incarnation.
- **Enrollment Token Digest (`Enrollment.token_sha256`, `ENR-02`, `#191`, `#195`, `#200`, `#210`, `internal/enrollment`, `internal/audit`)**:
  Every `Enrollment` and `EnrollmentCreated` response (`createEnrollment` initial `201` and idempotent replay, `getEnrollment`, `revokeEnrollment`) includes `token_sha256`, the 64-character lowercase hex encoding of the stored SHA-256 verifier (`node_enrollments.token_hash`), computed once from the plaintext token, while the plaintext `token` is returned only once on initial `201` creation (`EnrollmentCreated.token`) and never stored or replayed. The `enrollment.created` audit event records `changes.after.token_sha256` unredacted (exempt under the `_sha256` suffix rule in `internal/audit`) so operators can correlate the enrollment audit trail with the stored enrollment row without returning the plaintext token in ordinary reads.
- **Provisional Grant-Less Lease Block Reason & Error Code (`ForwardingBlockReason.awaiting_member_grants` and `ErrorCode.AWAITING_MEMBER_GRANTS`, `D-067`, `D-071`, `#191`, `#193`, `#198`, `#200`, `#206`, `#213`, `#216`, `#223`, `#238`, `#243`, `docs/portal/README.md`)**:
  Contract revision 11 (`#191`, `#213`) and revision 12 (`#238`, `contracts/examples/valid/ObservationReport.awaiting-member-grants.json`) define `ForwardingBlockReason.awaiting_member_grants` and `ErrorCode.AWAITING_MEMBER_GRANTS` (`apierr.AwaitingMemberGrants` in `pkg/apierr/codes.go`) so, in an otherwise healthy state with published, verified, unexpired desired state and nonempty desired device bindings, `fvpn-agent` (`#198`, `#216`) and `fvpn-control` (`#200`, `#206`, `#243`) report `forwarding_block_reasons: ["awaiting_member_grants"]`, the `lease`, `qos`, and `source_binding` checks as `failed` with `error_code: AWAITING_MEMBER_GRANTS`, one `errors[]` entry at `stage=lease` (`code: AWAITING_MEMBER_GRANTS`, `message: "Serving lease has no member grants yet."`), `safety_status: "passed"`, and `data_health: "healthy"` (never `lease_expired` or `LEASE_EXPIRED`) while a node holds an unexpired same-generation provisional lease with no member grants yet. Independent safety or probe failures retain their own codes and require investigation; the grant wait does not establish safety or data health (see §3.3 item 6 below and [`docs/portal/README.md` §6](../portal/README.md#6-operator-node-detail-notes-provisional-lease-waiting-copy--identity-conflict-d-067-d-071-d-072) for the Portal follow-up 14 `#223` rendering).
- **Cloned or Duplicated Node Identity Conflict Summary (`NodeDetail.identity_conflict`, `D-072`, `D-073`, `#211`, `#213`, `#217`, `#223`, `#228`, `00112_node_identity_conflicts.sql`, `00187_identity_roaming_and_readiness_grace.sql`, `internal/enrollment/revoke.go`, `internal/nodes/nodes.go`, `docs/pki/enrollment.md`, `docs/nodes/README.md`, `docs/portal/README.md`)**:
  Contract revision 11 (`#213`) adds nullable `NodeDetail.identity_conflict` (`NodeIdentityConflict`: `mapping_frozen`, `conflict_count`, `last_conflict_at`) to surface cloned-identity freezes (`D-072`, `#211`, with durable roaming candidates in `node_identity_endpoints` under `SELECT ... FOR UPDATE` per `D-073`, `#228`) and `D-055` discovery-ambiguity freezes (`mapping_frozen = true`). In `GET /api/v1/admin/nodes/{node_id}` (`internal/nodes/nodes.go` `GetNode`, `#217`), `identity_conflict` is projected for the node's current certificate incarnation (`nodes.current_incarnation_id` / `node_certificates.serial`) and participates in the node strong `ETag` (`If-None-Match` returns `304 Not Modified` when unchanged), and Portal follow-up 14 (`#223`) renders its three states on `/admin/nodes/{id}` (see [`docs/portal/README.md` §6](../portal/README.md#6-operator-node-detail-notes-provisional-lease-waiting-copy--identity-conflict-d-067-d-071-d-072) and the §3.5 runbook below).
- **Device re-authorization after a fenced restore (`MemberDevice.authorization_unconfirmed`, `GET /api/v1/admin/devices`, `POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize`, `D-076`, `D-077`, `D-081`, `SECOPS-18`, `#227`, `#238`, `#244`, `internal/members/httpadapter/handlers.go`, `internal/devices/service.go`, [`docs/members/README.md`](../members/README.md#restored-authorization-does-not-re-grant-d-076))**:
  Contract revision 12 (`#238`) and wire-members follow-up 10 (`#244`) wire read-only `MemberDevice.authorization_unconfirmed`, `listAdminDevices` (`GET /api/v1/admin/devices`), and `authorizeMemberDevice` (`POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize`) in `apps/control` on `main`. On `GET /api/v1/member/devices`, `main` (`#244`) **always** emits boolean `authorization_unconfirmed` on every `MemberDevice` (`true` while a `device_authorization_fences` row exists, `false` otherwise; optional in the contract, where absent means a server before `#244` does not project it yet); a fenced device reads `status: pending` and `authorization_unconfirmed: true`, the member cannot re-authorize the device, and a device-limit rejection never sets it. `GET /api/v1/admin/devices?authorization_unconfirmed=true` (`listAdminDevices`) is the operator "which devices need re-authorization after a restore" list: ordered by `(member_id, device_id)` with an opaque filter-bound keyset cursor (`400 MALFORMED_REQUEST` if a cursor is reused across different filters), supporting optional `member_id`, `authorization_unconfirmed`, and `status` filters (`status=pending` includes fenced rows whose underlying `member_devices.status` is still `authorized` because the projected status matches `GET /api/v1/member/devices`; `status=authorized` excludes fenced rows), and returning `AdminDevice` items with `authorization_unconfirmed` and `authorization_unconfirmed_since` (the fence row's `fenced_at` timestamp, or `null` when not fenced). `POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize` (`authorizeMemberDevice`, admin session, CSRF, new `Idempotency-Key`, no request body) is the only path that re-grants a fenced device and the ordinary admin authorization of a `pending` device: returns `202 Accepted` with operation kind `member.device_authorize` (when a fenced device's underlying `member_devices.status` is still `authorized`, `AuthorizeDevice` returns the device's existing `member.device_authorize` operation while deleting the fence and scheduling `device.sync` — confirmation is `GET /api/v1/admin/devices` or `GET /api/v1/member/devices` showing `status: authorized` and `authorization_unconfirmed: false` after the worker sync, not a new operation row), `404 NOT_FOUND` when the device does not belong to `member_id`, `409 STATE_CONFLICT` when `revoked`, and **`409 DEVICE_LIMIT_REACHED`** when authorizing a `pending` device would exceed the member's device allowance (`D-081`, corrected in `#247`: the shared `Conflict` response and `pkg/apierr` are authoritative). See §6.1 and §7.1 below.
- **Node usage outbox (`NodeDetail.usage_outbox`, `SECOPS-19`, `D-075`, `D-077 §2`, `#226`, `#238`, `#243`, `db/migrations/00189_node_incarnation_usage_outbox.sql`, `internal/nodes/nodes.go`, `internal/nodes/observations.go`, [`docs/nodes/README.md`](../nodes/README.md))**:
  Contract revision 12 (`#238`) and wire-nodes follow-up 25 (`#243`, migration `db/migrations/00189_node_incarnation_usage_outbox.sql`) project nullable `NodeDetail.usage_outbox` (`UsageOutboxStatus` fields plus required `observed_at` central receipt time of the accepted observation) on `GET /api/v1/admin/nodes/{node_id}` from `node_incarnations.usage_outbox` JSONB and `usage_outbox_observed_at`. Written in the `SubmitObservationTx` transaction that accepts a non-stale report carrying a `usage` block (the agent's zero shape is projected as zeros; a later report without a `usage` block leaves the stored summary intact; a new incarnation starts with `usage_outbox: null` — never absent on `main` after `#243`), `usage_outbox` participates in the node strong `ETag` (`304 Not Modified` on `If-None-Match`) because accepting an observation increments `nodes.resource_version`, and is strictly informational (never affecting `safety_status`, `provisioning_state`, readiness, leases, or publication; see §3.3 item 6 below).
- **Fleet Offline Lease Ceiling (`GET /api/v1/admin/fleet-config`, `PUT /api/v1/admin/fleet-config`, `D-065`, `#176`, `#179`, `internal/nodes/httpwire/fleet_config.go`)**:
  `GetFleetConfig` and `UpdateFleetConfig` expose the singleton `fleet_config.max_offline_lease_seconds` (`60..86400`, `default_max_offline_lease_seconds: 86400`) under strong `ETag` / `If-Match`, `Idempotency-Key`, and a required `reason`, recording an immutable `fleet_config.update` audit event with both `before` and `after` snapshots and returning synchronous `200 OK` `FleetConfig` (see §3.6 below for the operator workflow, HTTP status codes, and lease renewal timing).
- **Member Groups (`GET /api/v1/admin/groups`, `POST /api/v1/admin/groups`, `D-057`, `D-059`)**:
  `CreateAdminGroup` writes an immutable `member_groups` row (unique `code` and `name`), records a typed `group.create` audit event on `member_group:<id>`, and stores the idempotent `201 MemberGroup` receipt in one transaction (`replay` returns the original `201` body). `ListAdminGroups` orders by `code`, supports exact `code` filtering and cursor pagination, and counts every attached exit in `exit_count` (including unpublished or offline exits).
- **Authenticated Resolver Document Delivery (`GET /api/v1/agent/resolver-documents/{document_id}`, `D-056`)**:
  `GetResolverDocument` authorizes the mTLS-authenticated node's current incarnation and current or immediately previous desired-state generation before consulting `nodes.ResolverDocumentSource` (`store.NewDocumentReader(pool)`). Unknown and unissued document IDs both return `404 NOT_FOUND`. Validated responses stream the exact canonical RFC 8785 JSON bytes (`<= 1 MiB`) with `ETag: "sha256:<hex>"`. See §5.1 below and [node wiring](../nodes/WIRING.md) for signed issuance and periodic reconciliation.
- **Node Enforcement Verification Reasons in `ErrorCode` (contract revision 8 (#164), `docs/contracts/README.md`, `pkg/apierr/apierr.go`, `apps/portal/src/api/errors.ts`)**:
  Contract revision 8 (#164) adds the nine `node/enforce` verification reasons to the `ErrorCode` enum alongside the existing `METER_PATH_INVALID`, `ISOLATION_BASELINE_MISSING`, and `METER_EPOCH_CHANGE` codes (12 enforcement reasons in total): `ISOLATION_POLICY_INVALID`, `GENERATION_MISMATCH`, `HOOK_PRIORITY_MISMATCH`, `COUNTER_ORDER_INVALID`, `FLOWTABLE_BYPASS`, `DEVICE_CLASS_MISSING`, `QOS_CLASS_MISSING`, `MARK_SEMANTICS_VIOLATED`, and `PROBE_UNBOUNDED`. These codes are mirrored as report-only constants in `pkg/apierr` (without HTTP status mappings) and mapped to operator messages in `apps/portal/src/api/errors.ts`; they appear in `ObservationReport.errors[].code` (`NodeError.code`) and in the `error_code` field of the `source_binding`, `qos`, `lease`, `internet_only`, and `meter_path` entries of `ObservationReport.checks`, and are never returned as a browser-facing HTTP `Error.code`.

---

## 3. Enrolling, Classifying, Publishing, Revoking, Retiring Nodes, and Fleet Lease Config (`§6`, `§7`, `§14.5`, `§16.3`, `D-055`–`D-058`, `D-061`, `D-065`, `D-067`, `D-070`–`D-072`)

**Nodes** lists **Allowed member groups**, release versions and the latest
update state. Filter by **Region** or **Allowed member group** (including
**No groups attached**). The address keeps `region` and `group`. A name,
region or node ID search reads across matching pages. For **No name given**
or **No region given**, use **Name, region and groups** on the row.
Check the saved settings against the confirmed settings on the node.
In **Add a Node**, choose **Load more groups** if the group is missing
from a partial list. When you change a node’s groups, the portal keeps
the selected group IDs even if another group uses one as its code.
After a settings save returns `202`, publication waits for the refreshed
node and its `ETag`.

**Node status** shows the control connection, member traffic path, settings,
system, observed exit addresses and added and retired times. Read each
difference from the target and the recent errors. **No differences recorded.**
describes the recorded comparison only. Check the lease and forwarding too.

Portal pointers: `/admin/groups` lists and creates member groups; `/admin/nodes/{node_id}` shows attached groups and submits replacement attachments with publication under `If-Match`. Its checks table shows sanitized `NodeCheck.detail`. `/admin/policies/dns` shows threat-feed refresh status and the revision cadence. [Portal README](../portal/README.md) and [portal operations](../portal/OPERATIONS.md) remain authoritative for portal behavior; group IDs/codes are admin-only.

### 3.1 Enrolling a New Node or Reinstalling an Existing Node (`POST /api/v1/admin/enrollments`)

2026-11-01 — Installer follow-up 9 ([#378 roadmap row](../ROADMAP.md), [dated hand-off](../node/install-followup9-2026-11-01.md)): `fvpn-agent.service` sets `TimeoutStopSec=15s`; watchdog `Before=fvpn-agent.service` keeps it alive through a joint agent stop. Binary replacement waits up to 20 s per unit; a stop error or timeout journals `stop-failed` and rolls back before touching the candidate, `current` or units.

In **Add a Node**, choose the delivery and node. **Code valid for (hours)**
takes hours, including fractions. The portal rounds to the nearest second.
Use at least 1 minute and at most 720 hours (30 days). Leave the field
empty for the delivery default. The API takes `expires_in_seconds` from
60 to 2592000. Choose **Create one-time enrollment token**. Check the expiry
and use **Copy the code** before **Hide the code and show its status**.
The code is shown once and omitted from print. Keep it out of configuration.

- For a new installation enter it at the hidden prompt or use a regular
  mode-`0600` file with `--token-file`. For an existing installation use
  `reenroll` as below.
- For a pre-installed box supply `/var/lib/vpn-node/firstboot.token` with
  mode `0600` separately before first boot. Provide an address, DNS, an
  accurate clock and outbound access to control without a captive portal.
- **Enrollment status record** shows delivery, planned groups, notes,
  creation time and a link to the node. If an unused code is lost, choose
  **Revoke unused enrollment token**, enter the reason and confirm with
  **Revoke enrollment**. Issue a replacement. Revoking an already revoked
  enrollment returns it unchanged. After consumption revoke the node.

- **New Node**: Omit `node_id`. Set `delivery: "installer"` (default 15-minute TTL / `900s`) or `"preinstalled"` (default 7-day TTL / `604800s`), plus optional `name`, `region`, `notes`, and `member_group_ids`.
- **Enrollment Token Digest & Audit Trail (`Enrollment.token_sha256`, `ENR-02`, `#191`, `#195`, `#200`, `#210`, `internal/enrollment`, `internal/audit`)**:
  `POST /api/v1/admin/enrollments` returns the plaintext `token` (`EnrollmentCreated.token`) **only once** on initial `201` creation (`Cache-Control: no-store`). Every enrollment read (`createEnrollment` initial `201` and idempotent replay, `getEnrollment` at `GET /api/v1/admin/enrollments/{enrollment_id}`, and `revokeEnrollment` at `POST /api/v1/admin/enrollments/{enrollment_id}/revoke`) returns `token_sha256`—the 64-character lowercase hex encoding of the stored SHA-256 verifier (`node_enrollments.token_hash`), computed once from the plaintext token—and the `enrollment.created` audit event records `changes.after.token_sha256` unredacted (exempt under the `_sha256` suffix rule in `internal/audit`) so operators can verify enrollment provenance without storing or exposing the raw token.
- **Bootstrap & One-Off NetBird Correlation Group (`D-055`, `docs/nodes/WIRING.md`)**:
  When the enrolled node calls `POST /api/v1/agent/bootstrap` over mTLS, central (`node.provision.requested`) creates a single-use NetBird setup key (`usage_limit=1`, non-ephemeral) whose `auto_groups` contain `fvpn-unpublished-nodes` and a dedicated empty per-enrollment correlation group (`fvpn-enroll-peer-<hash>`). The worker's `node.peer.discover` handler (`DiscoverNodePeer`) correlates the unique non-ephemeral, userless peer in that correlation group without hostname, address, or timing inference, records `node:<node>:<incarnation>` in `external_bindings`, detaches and deletes the temporary correlation group with read-back, and commits `peer_readback`.
- **Discovery conflicts, cloned-identity conflicts (`D-072`), and withdrawal**: `correlation_unavailable_revoke_and_re_enroll` means the attempt has lost safe correlation; revoke that attempt and re-enroll. Never infer a peer from its hostname or IP. Revocation reads back deletion of the uniquely correlated peer even before discovery records `peer_id`; ambiguous membership (`D-055`) or a cloned/duplicated node certificate active from two incompatible compatibility domains inside the `120 s` active window (`D-072`, `#211`, `#213`; see §3.5 below) sets `node_incarnations.mapping_frozen = true` (irreversible DB trigger `pki_mapping_frozen`), fails closed (`provisioning_state = 'failed'`, `safety_status = 'failed'`, `member_forwarding_observed = false`), and requires `revokeNode` followed by a fresh enrollment (there is no unfreeze). See [node wiring](../nodes/WIRING.md#d-055-adversarial-read-back-and-withdrawal) and [PKI enrollment](../pki/enrollment.md).
- **Reinstalling an Existing Node & Incarnation History (`§6.2`, `00111_pki_reinstall.sql`, `AT07`, `ENR-03`, `#191`, `#200`, `#210`, `GET /api/v1/admin/nodes/{node_id}/incarnations`)**:
  1. First **revoke** the node's current incarnation (`POST /api/v1/admin/nodes/{node_id}/revoke`) so no active incarnation remains (`409 NODE_INCARNATION_ACTIVE` is returned if an incarnation is still active; `409 NODE_RETIRED` if the node was permanently retired).
  2. Choose **Make a reinstall code** on the revoked node’s row or page, or select the node by name under **Reinstall a revoked node** on **Add a Node**. The node keeps its name, region, groups and history. It stays disabled until published. For the API call `POST /api/v1/admin/enrollments` with `"node_id": "<existing_node_uuid>"` and `"delivery": "installer"`.
  3. On a host with the earlier installation, first confirm a [compatible active agent](../node/install-troubleshooting.md#re-enrollment-stopped). Run `fvpn-node-install reenroll --token-file <operator-token-file>` with a regular mode-`0600` file. It moves the old identity and agent store before invoking `fvpn-agent enroll`. Running the agent’s enrollment command alone while it still has an identity does nothing. On a replacement host follow [token intake](../node/install.md#token-intake-182-enr03). A new `incarnation_id` and mTLS certificate are issued under the same `node_id` (starting unfrozen with `mapping_frozen = false`).
  4. Inspect incarnation history via `GET /api/v1/admin/nodes/{node_id}/incarnations` (`listNodeIncarnations`, `internal/nodes/incarnations.go`): incarnations are ordered newest first (`created_at DESC, id DESC`). Once the reinstalled incarnation is enrolled, the prior incarnation shows `state: "retired"`, `current: false`, and `retire_reason: "reinstall"` (whereas a revoked or retired node with no later incarnation shows `retire_reason: "revocation"`, and a retired incarnation on a still-registered node with no later row shows `retire_reason: "supersession"`). Each incarnation retains its own `usage` (`upload_bytes`, `download_bytes`, `through`) summed per `(node_id, incarnation_id)`; usage from a retired incarnation never transfers to the new incarnation.
- **Read-Only Local Usage Ledger Snapshot & Pure-Read / `ledger_epoch` Rules (`fvpn-agent usage snapshot`, `#225`, `#232`, `ENR-05`, [`docs/node/usage-store.md`](../node/usage-store.md), [`docs/node/usage-upload.md`](../node/usage-upload.md), `node/agent/cmd/fvpn-agent/usage_snapshot.go`, `node/internal/usagestore/store.go`)**:
  Run `/opt/vpn-node/current/fvpn-agent usage snapshot -config /etc/vpn-node/agent-run.json [-json]` (or `-config /etc/vpn-node/agent.json [-json]`) on the node **before and after an installer re-run or controlled reinstall**, or whenever central shows a node's usage behind. It opens `state_dir/usage.db` strictly read-only (`mode=ro`, `PRAGMA query_only = ON`, `1 s` `SnapshotBusyTimeout`, one deferred SQLite read transaction, without taking `/var/lib/vpn-node/update.lock` or touching `agent.db`, nftables, or the network) and prints `UsageLedgerSnapshot` to stdout: `schema_version`, `node_id`, `node_incarnation_id`, `ledger_epoch` (`null` / `none` until a verified checkpoint is applied), `meter_epochs` (`{meter_epoch_id, state}` in `opened_order`, with `closed` and `current`), `last_event_seq`, `acked_through` (`central_acked_through`), `unacked_count`, `unacked_payload_bytes`, and `unacked_events` (`{event_seq, period_ids, records, payload_sha256}` in `event_seq` order, where each record has `member_id`, `device_id`, `binding_revision`, `period_id`, `upload_bytes`, and `download_bytes`, and `payload_sha256` is the stored lowercase 64-hex SHA-256 of the canonical event JSON). Exit codes are `0` (snapshot written), `1` (I/O or internal error), `2` (usage or config error), `3` (`usage store is absent`), `4` (`usage store is locked`), `5` (`usage store is corrupt`), and `64` (`host_reserve_bps` missing or zero). Failures name the file and explain the cause. An absent store is left absent until `fvpn-agent run` creates it after enrollment. Retry after a one-second lock wait. For corruption, check the reported file type, schema, ledger, counters or failing event hash, length or record. Configuration errors name the file and problem. A failed stdout write changes nothing. Under **usage-agent follow-up 2 (`#232`, [`docs/node/usage-store.md`](../node/usage-store.md), [`docs/node/usage-upload.md`](../node/usage-upload.md))**:
  1. **`OutboxStatus` and `fvpn-agent usage snapshot` are pure reads:** The forwarding gate (`gate_stopped`) is evaluated and persisted **only** by `meter.Health` -> `EvaluateGate` on the agent run loop, never by `(*usagestore.Store).OutboxStatus` (used by `ObservationReport.usage` and `usageupload` threshold checks) or `fvpn-agent usage snapshot`. Two reads with no commit and no ACK between them leave `usage.db`, its WAL, and its SHM byte-identical.
  2. **`ledger_epoch` stays `null` (`none`) until a verified recovery checkpoint is accepted:** On `UsageOutboxStatus`, `fvpn-agent usage snapshot`, and `UsageBatchRequest`, `ledger_epoch` remains `null` (text `none`) until a signed recovery checkpoint (`ApplyCheckpoint`, `recovery` purpose) has been verified and applied—even when `central_acked_through > 0` (a normal `SubmitUsageBatch` ACK advances `central_acked_through` and never sets `ledger_epoch`).
  Because `ApplyACK` archives outbox rows through the new watermark and updates `central_acked_through` (`acked_through`) in one SQLite write transaction, a concurrent `usage snapshot` observes either the pre-ACK `(acked_through, unacked_events)` pair or the post-ACK pair—**never a torn state**—and two snapshots with no commit or ACK between them are byte-identical (`TestSnapshotNotTornDuringACK` and `TestSnapshotFieldSetAndIdentical` in `node/internal/usagestore/snapshot_test.go`). Across an installer re-run that keeps `usage.db` on the same `(node_id, node_incarnation_id)` (`AT06`, `ENR-05`), the pre- and post-re-run snapshots must preserve the identical `node_id`, `node_incarnation_id`, `ledger_epoch`, `meter_epochs` IDs (`meter_epoch_id`), `last_event_seq`, `acked_through` watermark, and unacknowledged `unacked_events` (`event_seq`, `payload_sha256` hashes, and per-record byte totals).
- **Node host installer (`#239`, `AT07`)**: Follow [`docs/node/install.md`](../node/install.md) for `fvpn-node-install`, the verified-download bootstrap `deploy/node/install.sh`, and `deploy/node/systemd/` units. Ubuntu 24.04 LTS on amd64/arm64 and pinned NetBird `0.82.0` are the supported baseline; the kernel minimum remains 待實測.
  - `install` verifies the archive and release tree, then enrolls or resumes a pending enrollment until the local database confirms the identity. With `--enroll-url` it enrolls at the public listener and runs at the `--control-url` agent listener (#565). It checks the forwarding drop-in before changing units and enables IPv4 forwarding before activation (#567). A matching re-run can resume unfinished activation or seeding. With activation already complete and the files and settings intact, it repeats the baseline check. On success it returns `already_current` without restarting units or changing identity, `usage.db` or last-good state. Unit or directory mode drift, or IPv4 forwarding that was turned off, can return `repaired`. `--dns-config <file>` writes `agent.json`'s `dns` object once the agent's own loader accepts it, and a same-release re-run that changes it returns `repaired` and restarts the agent (#574). Re-runs without the flag keep the installed `dns` object (#566).
  - `check --json` is read-only: exit `0` means healthy, `2` means drifted.
  - Ordinary `upgrade` installs the verified boot helper and unit pair, stages the verified archive and `/var/lib/vpn-node/update-staging/pending-release.json`, then starts the updater service. It does not move `current`. The updater consumes it on its next `run` or `fvpn-updater apply --pending` (#253); staging is not a completed upgrade. Use `upgrade` once the update journal manages the release. Check the local seed and central result separately.
  - `remove` deletes the unit files and checks ownership before deleting network objects. Identity, `usage.db`, and update journal survive unless `--purge` is supplied. It never runs `nft flush ruleset`. It deletes the forwarding drop-in only if the installer created it and the text still matches, and sets IPv4 forwarding back to `0` only if the installer turned it on. After a committed first-boot enrollment, ordinary removal clears `firstboot.pending` so `install` can restore services without another enrollment. Both removal modes succeed on an empty host.
  - `reenroll --token-file <path>` retires identity and agent state under `/var/lib/vpn-node/identity.retired/<utc>/`, keeps `usage.db`, and enrolls a new incarnation. Under the node lock the new incarnation retires the old stream in place. It can upload pending events using the new certificate and the original `origin_incarnation_id`.

    Use a token for the same node record with `reenroll`. Before moving an identity, the installer verifies that the active agent protects `agent.db` during retirement. If verification fails, services and the token stay untouched. A proven conflict between the committed identity and retained usage stops activation before the `setup.key` wait. That token is spent. Check both records in control. With a compatible agent and a recorded token path hash, retry with a fresh token for the original node at the same `--token-file` path and enrollment address. A pending request blocks ordinary `remove`, `install`, release upgrades and `image-prepare`. If an older agent blocks a pending move, preserve all files and seek [operator recovery](../node/install-troubleshooting.md#re-enrollment-stopped).

    請用同一筆節點紀錄的權杖執行 `reenroll`。移動身分前，安裝程式須確認目前的代理程式能在移動期間保護 `agent.db`。若無法確認，就不會停止服務或耗用權杖。若已寫入的身分與保留用量確屬不同節點，安裝程式會在等待 `setup.key` 前停止啟用。此時權杖已耗用，請在控制端核對兩筆紀錄。只有目前的代理程式相容且已記錄權杖路徑雜湊時，才能把原節點的新權杖放在原來的 `--token-file` 路徑，沿用原註冊位址重試。請求未完成時，系統會拒絕一般移除、`install`、版本升級與 `image-prepare`。若舊版代理程式使移動無法繼續，請保留所有檔案並洽[維運人員處理](../node/install-troubleshooting.md#排除安裝問題)。

  - `image-prepare --i-am-building-an-image` removes generated identity and usage state for image creation; `firstboot` consumes a separate `0600` `/var/lib/vpn-node/firstboot.token`. Never put that token in the image. Move retired identities, temporary identity writes and staged tokens outside the image. Each clone needs its own token. Once enrollment commits, `fvpn-node-install firstboot` can resume `firstboot.pending` without another token.
  - Tokens use a `0600` regular `--token-file` (or the interactive prompt); `--token` on argv is refused with exit `64`. `latest` is refused. `install` uses journal-first rollback under `/var/lib/vpn-node/install/`. Exit codes are `0` success, `1` failed, `2` drifted, `3` busy, `4` unsupported platform, `5` dependency, `64` usage.
  - Without `--json`, `fvpn-node-install check` explains each drift. Repeat the same install for directory, mode, unit file, forwarding or marker repairs only while its release is current. Review and move aside a changed forwarding drop-in first. After an updater switch inspect the journal (§4.5). `fvpn-agent status -config /etc/vpn-node/agent.json` reads enrollment, certificate, lease, held and applied generations, forwarding and queued reports even on a full disk. `fvpn-watchdog check -config /etc/vpn-node/agent.json` reads the heartbeat and explains its decision without taking a lock or making changes.
  - Installer/container proofs enable the AT07 re-run (identity and `usage.db` preserved), controlled reinstall (`usage.db` retained), and image-clone preconditions. Assembled acceptance still owes ENR-02 central rejection of the retired certificate, retained historical node/ledger verification, and hardware clone boot. See [`docs/node/install.md`](../node/install.md) and the dated enrollment evidence below.
**What a refusal says.** See [installer diagnostics](../node/install.md#what-a-refusal-says) and [recovery steps](../node/install-troubleshooting.md) before retrying.

- Supply all missing flags together (for example `usage: --server-ca and --snat are not set`). Check the named file, mode or invalid origin. For a refused manifest check the signer, signature, release ID and component pins. For an archive check the architecture, size and SHA-256. Install the Ubuntu packages listed for missing commands. For example, `DEPENDENCY_UNAVAILABLE: the host programs nft, tc and conntrack are not installed; on Ubuntu 24.04 install them with apt-get install nftables iproute2 conntrack`. Check the WireGuard probe and systemd. An existing NetBird at another version is left untouched.
- Before prompting for a fresh enrollment, install checks TLS at `--enroll-url` or `--control-url`. Before stopping units for a new request, reenroll checks `--enroll-url`, recorded `enroll_url` or `agent.json`’s `control_url` in that order. Both use only the server CA and send no enrollment data. Exit 5 `DEPENDENCY_UNAVAILABLE` names the address, source and reason. The current identity and services remain in place.
- Exit 3 `busy` names the lock. A missing `node.json`, damaged settings file or unit still running after a stop prevents identity retirement. If `reenroll.pending` still records `retiring`, keep services stopped and both directories intact. Follow [interrupted re-enrollment recovery](../node/install-troubleshooting.md#re-enrollment-stopped) at the saved origin and absolute token path. For an older record without an origin, supply the original `--enroll-url` when retrying with a token. For a missing configuration, `fvpn-agent status -config missing.json` prints `fvpn-agent: cannot use the configuration at missing.json: there is no file there.` After an enrollment failure `fvpn-agent: enrollment failed:` explains the refusal or connection problem without disclosing the code. Finish an interrupted `install` before a new `reenroll`. After a definite refusal or an incompatible endpoint, check that the installer restored the previous identity. You can then correct `--enroll-url` and retry. If the request is still pending, keep the key, request and database together even after a connection failure. Services stay stopped after an enrollment failure. If enrollment committed but token cleanup failed, delete only the consumed token or move a replacement aside. Retry `reenroll` with the original `--token-file` path even though the file is now absent. If updating `updater.json` failed after enrollment, fix the named settings before starting services. For first boot inspect the unit’s log with the [first-boot journal command](../node/install.md#image-prepare-63-enr03). A failed enrollment keeps the token for another attempt at the next boot.
- `DOWNGRADE` compares both sequences and releases, `IMMUTABLE` compares manifest digests and `installed_state` names inconsistent records before staging. A write failure names its path. If the updater did not start after staging, inspect `fvpn-updater status -config /etc/vpn-node/updater.json`. A same-release reporting repair can stop unchanged on an unreadable `updater.json` or server CA.
- A partial install names the file, unit or unpack step, what was undone and the install journal if undo failed. Rollback leaves directories outside installer ownership alone and removes partial NetBird key downloads. A failed service start keeps the release and attempts to undo new starts. A running agent keeps its watchdog. For an open journal, correct the problem and repeat `install`. Read the reported systemd result and last log line, then inspect `journalctl -u <unit>`. For a stop timeout use `systemctl status <unit>`. Check which later units were never started.
- When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active.

  復原預覽版本未完成的安裝時，由於當時的安裝程式只記錄停止要求，未記錄服務原本的執行狀態，因此可能會啟動原本已停止的服務。

- For unmarked preview links or namespaces, [review ownership](../node/install.md#recover-preview-network-objects) before confirming anything. Keep the journals, `owned.json`, `preview-network.json` and `preview-network.id`. [Resolve missing records or incomplete marking](../node/install-troubleshooting.md#a-preview-network-object-has-no-ownership-mark) before removal or image preparation.
- A proven usage mismatch or a terminal bootstrap refusal can end the wait early. `fvpn-node-netbird-up.service` waits up to 60 seconds for `setup.key` and gives `netbird up` 60 seconds. The installer waits up to 120 seconds for the start, including on older unit files. On failure it checks systemd’s result and the last unit log line before stopping the job (5 seconds per query, 20 seconds to stop and 5 seconds for a separate state check). If cancellation is confirmed, check the setup key and NetBird connection, then retry the same command. If the cancellation cannot be confirmed, run `systemctl stop fvpn-node-netbird-up.service` and check that `systemctl is-active fvpn-node-netbird-up.service` prints `inactive` or `failed` before retrying.

  若已確認取消，請檢查設定金鑰與 NetBird 連線，再重試原指令。若無法確認已取消，請執行 `systemctl stop fvpn-node-netbird-up.service`，並確認 `systemctl is-active fvpn-node-netbird-up.service` 顯示 `inactive` 或 `failed` 後再重試。

- `NFT_MARKER` describes the conflicting contents of `inet fvpn_install` or failed command. A forwarding refusal names `/proc/sys/net/ipv4/ip_forward` and the value or read failure. `baseline_failed` identifies the current link or failing updater probe or seed. The installed release stays in place. After a central update `reenroll` can recover a missing signed manifest from the updater journal. If seeding fails, enrollment remains complete. Correct the problem and rerun `install` with the same signed release and archive.

  中央更新完成後，重新註冊作業可從更新程式日誌取得目前版本的已簽署資訊清單。若後續建立基準失敗，註冊仍已完成，請修正所回報的問題，再使用相同的已簽署發行版本及封存檔重新執行 `install`。

- Do not clone a disk after any `image-prepare` failure. Resolve the named file, running unit or disable failure and repeat `image-prepare --i-am-building-an-image` to completion. For first-boot machine ID failure check the named file before retrying. Both `remove` and `remove --purge` check each unit before disabling it. After requesting a stop, the installer accepts `inactive` or `failed` from a successful state query as proof that the unit has stopped. A failed query, an empty answer or any other state (including `unknown`) stops the cleanup. If disable fails with a missing file, systemd must also confirm absence. Preserve `owned.json` and the journal if an unmarked object blocks cleanup. Check ownership before retrying with the original purge choice. A failed daemon reload can leave removed units listed. A marker refusal lists work left undone and `remove --purge` names the first failed deletion in its [ordered list](../node/install.md#remove). Purge removes the installation journal and syncs its directory before deleting the ownership record. It checks the final directory deletion. After an interruption, fix the reported problem and repeat `remove --purge`.

  `remove` 與 `remove --purge` 都會在停用前逐一檢查服務單元。安裝程式要求停止服務後，只有在成功查詢到服務狀態為 `inactive` 或 `failed` 時，才視為服務已停止。若查詢失敗、未回傳狀態或回傳其他狀態（包括 `unknown`），清理作業就會停止。

- **Enrollment Acceptance Harness (`#173`, `#182`, `#187`, `#195`, `#200`, `#210`, `#229`, `#233`, `#239`, `#240`, `D-078`, [`docs/e2e/at/enrollment/RUN.md`](../e2e/at/enrollment/RUN.md), [`docs/e2e/at/enrollment/summary.md`](../e2e/at/enrollment/summary.md), [`docs/e2e/at/enrollment/requests.md`](../e2e/at/enrollment/requests.md), [`docs/e2e/at/enrollment/AT06.md`](../e2e/at/enrollment/AT06.md), [`docs/e2e/at/enrollment/AT07.md`](../e2e/at/enrollment/AT07.md), [`docs/e2e/RUN.md`](../e2e/RUN.md))**:
  The records-first enrollment acceptance driver (`tests/e2e/at/enrollment/run.py` and `tests/e2e/at/enrollment/live_test.go`, `#173`, `#187`, `#210`, `#229`) drives `AT06` (token delivery modes, expiry, single-use, correlation-group peer discovery, raw-token log/response redaction, and `ENR-02` `Enrollment.token_sha256` on `createEnrollment` initial `201` + replay, `getEnrollment`, `revokeEnrollment`, and unredacted `enrollment.created` `changes.after.token_sha256`) and `AT07` (CSR key-usage/SAN discipline, mTLS enforcement, revocation fence, reinstall under the same `node_id` with a new `incarnation_id`, retirement `409 NODE_RETIRED`, and `ENR-03` `GET /api/v1/admin/nodes/{node_id}/incarnations` before and after reinstall with `retire_reason: "reinstall"`, `bound_public_key_sha256`, and per-incarnation retained usage). Initially recorded as `blocked` on `ENR-01` because the orchestrator's assigned `66000` was never a legal port base, it runs on stack `w4-enroll` / port base `12000` after devstack follow-up 11 (`#182`) added slots `12000` and `6000` to the 10-slot port base table (`6000 + 6000*n`, `n = 0..9`), passing `95/95` subchecks in enrollment follow-up 1 (`#187`) and `105/105` executed subchecks (`46/46` in `AT06`, `59/59` in `AT07`, run `20261030T203711Z`) in enrollment follow-up 2 (`#210`). The linked living enrollment pages now hold enrollment follow-up 9 (`AT06` `662 pass / 0 blocked / 0 failed`, `AT07` `48 pass / 0 blocked / 0 failed`); the follow-up 1 to 3 results in this paragraph are historical, and `docs/e2e/RUN.md` is the shared lab hooks page. In **enrollment follow-up 3 (`#229`, run `60a7102e-b824-4927-a576-62033f458157` / `60a7102e`, [archived record](../e2e/at/enrollment/history/follow-up-3/summary.md))**, `ENR-08` is closed as a product gap (`ObserveEndpointTx` runs on production lease renewal and observation submit in `#211`, and `GET /api/v1/admin/nodes/{node_id}` projects `identity_conflict` in `#217`), **`AT06` is `blocked` (`254 pass / 1 blocked / 0 fail` — subset passed, case blocked)**, and **`AT07` is `blocked` (`15 pass / 7 blocked / 0 fail` — subset passed, case blocked)**. The single blocked item in `AT06` is `rate_limit_review`: two HTTP `429 RATE_LIMITED` responses on limiter class `browser` (`BrowserRate` `10/s`, burst `30` on `GET /api/v1/admin/audit-events` and `GET /api/v1/admin/nodes/{id}/incarnations`), where `audit_read`, `issue_reinstall`, and `incarnation_history` passed after honouring `Retry-After`. Under **`D-078` (`#229`)**, a `429` that carries `Retry-After` and whose retry succeeds is the limiter working as specified; harnesses report the counts as evidence, and calibration stays with `control` (control follow-up 21 `#233` reviewed `browser_rate` and confirmed `10/s` burst `30`; see §7.4 and [`calibration.md` §1.8](calibration.md)). `AT07` remains **subset passed, case blocked** in `#229` on `ENR-07` (`StartClonedIdentityFixture` in `#229` attached `node-clone` to the same IPv4 `/24` lab networks `172.28.38.0/24` and `192.0.11.0/24`, so `Observe` recorded one endpoint row, zero conflicts, and `identity_conflict: {mapping_frozen: false, conflict_count: 0, last_conflict_at: null}`; devstack follow-up 14 `#240` exported the second `/24` network `172.29.<slot>.0/24` and `RerunInstaller` / `ControlledReinstall` for `ENR-05` / `ENR-06` alongside `fvpn-node-install` `#239`).

### 3.2 Updating Node Region, Member Groups, or Capacity (`PATCH /api/v1/admin/nodes/{node_id}`)

**2026-11-03 — Restart with changed deny / host sets, at #407.** With
agent-core 36 (#401) on main, a restart on the same boot with a changed
`denied_v4`, `extra_denied_v4` or `host_v4` no longer adopts the previously
installed sets. Any growth, shrink or replacement refuses same-boot adoption:
the node takes its baseline, with member forwarding closed, and serves members
again only after its first full Apply, which installs the configured sets. A
busy node lock or a control timeout can delay that Apply; the node keeps the
baseline meanwhile, never the old sets, and no maximum delay is stated.
Unchanged sets, reordered or duplicated, still adopt. SIGHUP still does not
reload these fields. See the
[agent-core 36 dated hand-off](../node/followup36-restart-and-signals-2026-11-01.md).
Netlab 27 (#405) now detects sets changed underneath a running agent through
periodic live reads of exact denied_v4 / host_v4 interval coverage. Missing,
extra or tainted coverage fails closed with ISOLATION_POLICY_INVALID; serving
is withdrawn until a verified Apply. TestAT13_F27_PeriodicLiveSetDriftWithdrawsServing
proves withdrawal without another Apply, and
TestAT13_F27_UnrecordedApplyRefusesRestartAdoption proves baseline on restart
after an unrecorded Apply. See the [final #405 roadmap row](../ROADMAP.md).

**2026-11-03 — Refused-restart accounting fixed in #429 (r20 H-1).**
A refused same-boot adoption settles pending usage under durable attribution
before refreshing desired state or admitting replacement bindings. Boot and
usage epochs distinguish known identities from ambiguous crash history;
unknown ownership still produces an honest mapping-conflict gap. Settlement
failure keeps forwarding closed until recovery. The old unconditional retained-
model attribution is not a guarantee: 38–40 corrected its crash-window and
epoch limits. See [the merged judgments](../reviews/README.md#r20-to-r25-dispositions-at-the-follow-up-39-cutoff-2026-11-03-est).
This closes the r20 H-1 warning, without promising lossless accounting for
unknowable provenance or changing F30-01's separate update behavior in §4.3.

**2026-11-03 — Reload behavior after #429 (r24 H-1 fixed).**
Healthy unchanged enforcement is retained after the agent compares the complete
model and pending work under the node lock and freshly verifies the live rules,
allow elements and member path. A successful unchanged 304 poll no longer
performs a full Apply. Meter sampling, heartbeat, authorization checks and
watchdog expiry continue; retention never slides a signed deadline.

Lease renewals, changed authorization or model inputs (including device/member
deadlines, rates, sets and topology), pending revocations and required repair
still take their enforcement path. Failed live verification withdraws or
repairs according to the existing fail-closed rules. Sibling expiry re-decides
and Applies surviving bindings on the same tick; individual kernel cutoffs
remain independent, and last-binding or node-level expiry still closes.

Actual installs retain the current guard under **D-145**. In-flight TCP
segments can still drop during a reload. Netlab 30's seven traced missing
egresses matched guard drops; all observed reads recovered by retransmission,
worst 416.7 ms. Its windows/full suite were host-unqualified, and B1's earlier
1,501.4 ms failed read remains unexplained. The 28.5 ms median / 94.7 ms maximum
outer command brackets are historical measurements, not outages or guarantees.
Netlab 32 changed install order; #429 removes unnecessary unchanged-tick
installs. **No hitless hand-over is implemented and no C1 benefit is promised.**
C1 stays unimplemented; netlab 31/32's design and revision remain history.
Reopen only with field complaints or measured member-visible impact after
r24 H-1's merged fix. See [follow-up 39](follow-up-39.md).

**Scheduled acceptance boundary.** #424's at-isolation readiness fix is merged.
Local run 9f1bc0ff passes the two previously unlisted rows; this cut supplies
no first scheduled exercise. AT11's native platform matrix and AT13's full
fault matrix remain operator rows. The earlier 41456092596 AT10 pass inherited
readiness and is not qualified. **F30-01 remains known behaviour with no merged
fix or verified production restart procedure.**

First fetch the node (`GET /api/v1/admin/nodes/{node_id}`) and capture the response `ETag` header (`"<resource_version>"`). Supply `If-Match` and `Idempotency-Key` (`428 Precondition Required` if `If-Match` is missing; `412 Precondition Failed` if stale):

`[Verified on dev/test stack]`
```bash
curl -fsS -X PATCH "https://vpn.example.com:8443/api/v1/admin/nodes/${NODE_ID}" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
  -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
  -H "Origin: https://vpn.example.com" \
  -H "If-Match: \"${ETAG}\"" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "tw-tpe-01",
    "region": "tw-tpe",
    "member_group_ids": [
      "01950000-0000-7000-8000-000000000001"
    ],
    "capacity": {
      "down_bps": "900000000",
      "up_bps": "900000000",
      "member_down_bps_cap": "100000000",
      "member_up_bps_cap": "100000000"
    }
  }'
```
*(To clear an explicit capacity ceiling and revert to policy defaults, send `"clear_capacity": true` and omit `"capacity"`. Updating `member_group_ids` or `capacity` increments `desired_config_generation` and returns `202 Accepted` with a `node.update` operation; metadata-only changes to `name` or `notes` return `200 OK`. In the Admin Portal (`#235`, `apps/portal/src/pages/admin/AdminNodeDetailPage.tsx`), `/admin/nodes/{id}` caches the `ETag` from `202 Accepted` responses and shows the saved banner only after the post-save refetch settles.)*

### 3.3 Publishing, Disabling, and Unpublishing Exits (`PUT /api/v1/admin/nodes/{node_id}/publication`)

From a **Nodes** row choose **Publish exit**, **Unpublish** or **Stop exit forwarding** and give an audit reason. Unpublishing withdraws the offer. Stopping forwarding asks the node to stop before withdrawing routes. An offline node can continue until its lease expires. Follow the operation and read back the result.

Exit publication controls whether member devices route traffic through the node (`§5.2`, `§7.3`, `D-057`, `docs/nodes/WIRING.md`):
- `"published"`: Creates/enables the NetBird exit route (`0.0.0.0/0`) and `member-to-exit` policy for the exit's attached `exit_groups` (`group_ids` / `member_group_ids`), and sets `publication_intent: "published"` in the node's signed desired state. Requires the node to have a valid incarnation, `provisioning_state = "ready"`, an approved serving release (`409 MINIMUM_VERSION_VIOLATION` or `409 STATE_CONFLICT` otherwise), and non-empty `exit_groups` so `netbird_route_readback` can complete.
  - **Atomic group attachment (`D-057`, `exits.SetPublicationTx`):** `PublicationRequest.group_ids` is persisted atomically under the node/exit locks and `If-Match` alongside the publication intent, single generation/version advance, operation, outbox event, and `exit:<uuid>` audit row. Omitting `group_ids` preserves existing membership, `[]` clears it, and a non-empty array replaces it (`422` with `/group_ids` detail if any group UUID is unknown). `NodeDetail` exposes the sorted membership in both `group_ids` and `member_group_ids`. A group disappearing after validation also returns `422 VALIDATION_FAILED`, detail path `/group_ids`, message `unknown group`; the entire membership/publication transaction rolls back. Refresh the groups and node ETag before correcting and resubmitting.
- `"disabled"`: Temporarily removes the node from member exit routing (`node.disable`) while keeping the node enrolled and online for diagnostics or updates.
- `"unpublished"`: Withdraws the exit publication (`node.unpublish`).

`[Verified on dev/test stack]`
```bash
curl -fsS -X PUT "https://vpn.example.com:8443/api/v1/admin/nodes/${NODE_ID}/publication" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
  -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
  -H "Origin: https://vpn.example.com" \
  -H "If-Match: \"${ETAG}\"" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "publication_intent": "published",
    "group_ids": [
      "01950000-0000-7000-8000-000000000001"
    ],
    "reason": "Exit readiness checks verified"
  }'
```
Poll the returned operation and node detail; completion requires `status == "succeeded"` and `publication_observed == "active"`. A failed operation needs investigation, not indefinite polling.

If publication returns `422 NODE_NOT_SERVICEABLE` before creating an operation, inspect readiness, capacity, and baseline checks first.

**Publication `data_path_probe`, zero-binding rule, and attachment basis (`SECOPS-11`, `#148`, `#160`, `internal/nodes/publication_evidence.go`, `internal/nodes/publication_gate.go`, `internal/exits/publication_gate.go`, `docs/nodes/WIRING.md`):** `data_path_probe` fails with `NODE_NOT_SERVICEABLE` unless the current incarnation's selected observation satisfies `PublicationForwardingEvidence` for the issued signed `DesiredStateEnvelope` at the acknowledged generation:

1. The agent reports `member_forwarding_enabled: true`, `provisioning_state: ready`, `data_health: healthy`, `safety_status: passed`, `tunnel_probe: passed`, and a nonzero `applied_config_generation` at least as new as the operation's requested generation.
2. **With one or more `device_bindings` in the signed envelope:** `lease.lease_id` must be a nonzero UUID with `lease.expires_at` in the future, and `lease`, `qos`, and `source_binding` must all report `passed`.
3. **Zero-binding published generation (`device_bindings: []`, `#148`):** When the current incarnation's issued signed envelope (`desired_state_envelopes.payload->'signed'`) at the acknowledged generation has `publication_intent = "published"` and an explicit empty `device_bindings` list (`[]`), `lease`, `qos`, and `source_binding` may be `passed` or `not_run` and no armed member lease is required. Any check reporting `failed` still blocks publication (`check_failed`).
4. **Publication attachment basis, first-populated-generation gate, and `D-074` gated `node.publish` waiting state (`#160`, `#224`, `D-074`, `internal/nodes/publication_gate.go`, `internal/exits/publication_gate.go`, `docs/nodes/WIRING.md`):**
   - Before a `node.publish` operation completes, `RecordPublicationAttachmentTx` records `publication_attachment_state` and `publication_attachment_basis` (`empty_exception` when the acknowledged signed envelope had `device_bindings: []`, or `populated_verified` when it had one or more `device_bindings`) in `operations.observed_refs`.
   - **Gated `node.publish` waiting state (`D-074`, `#224`, `internal/nodes/publication_gate.go`, `docs/nodes/WIRING.md`):** When a `node.publish` operation stays `running` with `agent_policy` or `data_path_probe` in `status: "pending"`, `error_code: "NODE_NOT_SERVICEABLE"`, and `message: "member_forwarding_unconfirmed (lease_unconfirmed)"`, central is waiting for the node to apply the latest compiled configuration generation and report passing serving checks (`exits.publication_observed` remains unchanged, or `"withdrawn"` if an empty-exception route was withdrawn first); the step clears automatically on the next qualifying observation and worker pass, and transitions to `status: "failed"` (`publication_observed: "error"`) only if the worker retry budget (`worker_attempts` = 10 attempts, ~4.3–8.5 minutes of jittered exponential backoff from 1s to 300s) is exhausted, at which point you should verify node health and re-issue `PUT /api/v1/admin/nodes/{node_id}/publication`.
  D-107 (#287) appends the bounded cause for admin and node readers in revision 13 `Operation.steps[].message`; see the [dated publication diagnostics note](../nodes/2026-10-31-publication-gate-cause.md). D-074 is unchanged: held publication stays `running`; a polling timeout is not a failure. Display the diagnostic string directly, without interpreting it as a new reason enum. D-101 (#275) closed Portal CI red since #259 by obtaining a real serving lease via `POST /api/v1/agent/lease-renewals`; fixtures never fabricate lease evidence.
   - **What `publication_observed = 'withdrawn'` with cause `member_forwarding_unconfirmed` means and how it clears:** When the most recent succeeded `node.publish` operation used `empty_exception` and the first populated desired-state generation (`device_bindings` non-empty) is compiled, `QueuePublicationGateTx` queues a `node.publish` operation under `system:publication-gate` via `node.publication_changed`. While the node's observation is still on an older generation (`stale_generation`) or lacks passing `lease`, `qos`, and `source_binding` checks (`serving_checks_unconfirmed`), `failGatedPublish` under the per-node advisory lock (`fvpn:publication:<node_id>`) withdraws the NetBird route (`WithdrawExit`), confirms its absence or disabled state via `ReadExitState`, sets `exits.publication_observed = 'withdrawn'` while keeping `publication_intent = 'published'` (recording the fixed failure cause `member_forwarding_unconfirmed` with the specific gate reason in the step `reason`, bounded retry, and a D-029 `node.publish` transition audit on `exit:<id>` under `system:publication-gate`), and `CheckPublicationDelivery` withholds the populated desired-state envelope with retryable `503 DEPENDENCY_UNAVAILABLE` (`"Publication route verification pending."`) until withdrawal is confirmed. Once withdrawal is confirmed, the node fetches and applies the populated desired-state generation and submits an observation with passing `lease`, `qos`, and `source_binding` checks; observation progress then queues a fresh recovery `node.publish` operation under `system:publication-gate` that re-attaches and reads back the NetBird route, transitions `exits.publication_observed` back to `'active'` (with a D-029 `node.publish` audit), and establishes `publication_attachment_basis = 'populated_verified'`.
   - **`populated_verified` attachments never block delivery:** Once `populated_verified` is recorded, this gate never withdraws the route and never blocks `GET /api/v1/agent/desired-state` (`200 OK`), including when adding a second binding or revoking a device while NetBird is unavailable.
5. **Operation step `reason` vocabulary (`internal/nodes/publication_evidence.go`, `#243`):** When `data_path_probe` is held in `pending` (`D-074`, `#224`) or fails after retry exhaustion, the stored step `reason` records one bounded cause; for admins, `PublicationGateMessage` exposes it in the public step `message` as `<error_message> (<cause>)`, such as `member_forwarding_unconfirmed (lease_unconfirmed)`: `forwarding_disabled`, `stale_generation`, `tunnel_not_passed`, `check_failed`, `serving_checks_unconfirmed`, `isolation_unconfirmed`, `readiness_unconfirmed`, or `lease_unconfirmed` (`publicationForwardingFailure` in `#243` evaluates `check_failed` before `forwarding_disabled` so a node with `member_forwarding_enabled: false` and a failed `lease`, `qos`, or `source_binding` check such as `AWAITING_MEMBER_GRANTS` reports `check_failed`).
6. **Agent heartbeat `ObservationReport.forwarding_block_reasons`, reading the provisional window (`D-067`, `D-071`), lease `Retry-After`, host preflight, `VerifyServing` whole-ruleset & `D-079` loopback rules (`#220`, `#241`), bounded `conntrack -D` retries, revoke `nodes` step outcomes (`D-070`, `#217`), one-shot stale-generation grace (`#217`, `#228`), and `NodeDetail.usage_outbox` (`#226`, `#232`, `#238`, `#243`) (`#146`, `#156`, `#159`, `#162`, `#164`, `#166`, `#172`, `#191`, `#193`, `#194`, `#196`, `#197`, `#198`, `#200`, `#202`, `#206`, `#213`, `#216`, `#217`, `#220`, `#223`, `#226`, `#228`, `#232`, `#238`, `#241`, `#243`, `docs/node/README.md`, `docs/nodes/README.md`, `docs/portal/README.md`, `docs/poc/G2-netlab.md`, `node/agent/revocation.go`, `node/agent/decide.go`, `node/agent/plane.go`, `node/agent/sync.go`, `node/enforce/apply.go`, `node/enforce/verify.go`, `node/enforce/verify_foreign.go`, `internal/leases/leases.go`, `internal/nodes/nodes.go`, `internal/nodes/observations.go`):**
   - For grant-less lease reports, see the [provisional-window entry](#33-publishing-disabling-and-unpublishing-exits-put-apiv1adminnodesnode_idpublication) below. Revision 11 (`#213`, `#216`) names that provisional state `AWAITING_MEMBER_GRANTS`: the node lease for this generation is inside its anchored deadline and `config_generation` equals the desired generation, but `lease.members` is empty while desired `device_bindings` is non-empty. In an otherwise healthy state with published, verified, unexpired desired state and nonempty bindings, the `lease`, `qos`, and `source_binding` checks carry `AWAITING_MEMBER_GRANTS`, with the sole lease-stage error `Serving lease has no member grants yet.` and passed safety. A retained Apply error or missing dependency overrides those three check codes; the independent lease-stage awaiting-grant error remains. Safety and probe-derived data health are computed independently, so their failures retain their codes and require investigation. The grant wait itself is not a deadline failure or a malformed policy. A passed deadline stays `lease_expired` / `LEASE_EXPIRED` (`Serving lease is not in force.`). A generation mismatch stays `policy_missing` / `STALE_GENERATION`. An empty desired `device_bindings` list carries neither reason nor this code. The step that applies a new desired generation attempts a serving-lease renewal when eligible, subject to the existing attempt and retry gates, and admits bare IPv4 `allowed_ipv4` addresses in lease bindings as `/32`.
   - **Reading the provisional window (`D-067`, `D-071`, `#191`, `#193`, `#194`, `#198`, `#200`, `#201`, `#206`, `#213`, `#216`, `#223`, `node/agent/sync.go`, `node/agent/decide.go`, `internal/leases/leases.go`, `internal/nodes/nodes.go`, `internal/nodes/observations.go`, [`docs/portal/README.md` §6](../portal/README.md#6-operator-node-detail-notes-provisional-lease-waiting-copy--identity-conflict-d-067-d-071-d-072)):** A node that just restarted or just got published may receive a grant-less lease (`members: []`) from central (`RenewTx`, which includes member grants only when `lifecycle_state == "registered" && publication_intent == "published" && provisioning_state == "ready"`, the mapping is not frozen, and the group list is nonempty; `#194` also preserves `provisioning_state = "ready"` across concurrent generation advances once initial readiness is achieved) while `DesiredState.device_bindings` is non-empty. During this provisional window, an otherwise healthy node with published, verified, unexpired desired state and nonempty desired bindings reports the `lease`, `qos`, and `source_binding` checks as `failed` with `AWAITING_MEMBER_GRANTS`, one `errors[]` entry at `stage=lease` (`code: AWAITING_MEMBER_GRANTS`, `message: "Serving lease has no member grants yet."`), block reason `awaiting_member_grants` (`forwarding_block_reasons: ["awaiting_member_grants"]`), `safety_status` `passed`, and `data_health` `healthy`. For a grant-less lease, central sets `expires_at = issued_at + min(max_offline_seconds, 60s)` only when the node is published and registered and either not ready or its mapping is frozen; other grant-less leases keep the ordinary fleet offline expiry. The agent's planned grant-less renewal spacing starts at one heartbeat capped at `60 s` and doubles up to that cap; the renewal lead can shorten it and server `Retry-After` can lengthen it. **The grant wait alone is not an incident in that otherwise healthy state. Independent safety or probe failures retain their own codes and need investigation; an expired lease remains `LEASE_EXPIRED` / `lease_expired`.** (See [`docs/portal/README.md` §6](../portal/README.md#6-operator-node-detail-notes-provisional-lease-waiting-copy--identity-conflict-d-067-d-071-d-072) for how the Admin Portal renders this waiting state on `/admin/nodes/{id}`, `#223`.) If `AWAITING_MEMBER_GRANTS` / `awaiting_member_grants` persists beyond a few minutes, check desired bindings (`device_bindings` and exit group attachments) and the member's entitlement (`service_state: "active"` and an active subscription or finite grant), then check `fvpn-worker` (`outbox_events` and worker readiness/logs) and whether the node has reached `provisioning_state = "ready"`.
   - **D-087 (#250): every accepted grant-less lease has a renewal schedule, even before desired bindings arrive. Planned renewal spacing starts at one heartbeat capped at 60 s and doubles up to that cap; the lease renewal lead can shorten it and server `Retry-After` can lengthen it. A populated lease additionally needs a published generation with eligible member bindings, accepted readiness, and a responsive control service. A scheduled request slot is not completed I/O: ongoing work, request latency and server `Retry-After` can delay completion. Empty bindings do not stop renewal.** Planned slots do not bound actual attempts: ongoing work and request I/O can delay them.
   - **Single-attempt lease renewal and `Retry-After` (`#162`, `#166`, `node/internal/controlclient/api.go`, `node/agent/sync.go`, `node/agent/decide.go`):** `controlclient.Client.RenewLeaseOnce` returns `StatusError` (`RetryAfter`, `RetryAt`) immediately while `Client.RenewLease` waits out `Retry-After` without a second request. The agent normally calls `RenewLeaseOnce` at most once per step (`e.leaseAttempted`); verified closed-recovery generation catch-up can reset that attempt gate when a new applied generation becomes available, while still honouring monotonic `e.leaseRetryAt` (`Input.LeaseRetryPending`). The first identity freeze also explicitly resets the attempt and retry gates before its immediate renewal (`node/agent/freeze.go`). A valid lease remains authorized during `Retry-After`, subject to all other forwarding gates. When the lease check passes, its detail is `"Lease renewal is waiting for Retry-After; the current lease remains in force."` Backoff alone does not assign `RATE_LIMITED` to a failed lease check: generation mismatch, provisional grants and ordinary lease failure retain their precedence, and retained Apply or dependency errors override the lease, QoS and source-binding checks.
   - **D-085 live serving verification (#260, #264):** The agent verifies live nft/tc state three times per serving step: before reconciliation, after Apply before the ACK, and before the heartbeat. Each read has a budget of `min(1 s, min(heartbeat, poll)/2)`. The lab host measurement was **52.6 ms per serving step**; this is not a hardware guarantee. A rejected live generation read can enter eligible same-generation repair using the current lease: the failed read is reported first, then a successful repair verifies and acknowledges that generation. Without eligible successful repair, the agent withdraws serving with the specific reason and withholds acknowledgement. `ErrorCode.TC_FOREIGN_FILTER` is now the real 500-class, non-retryable, node-local code (#261): a foreign tc filter on a member-facing link fails the serving gate. D-093: a shared error-code enum change is a behavior change for every lane that looks codes up dynamically.
   - **D-090 containment boundary (#262):** After validating the datapath, `enforce.Quarantine(ctx, executor, model)` independently attempts to record recovery intent as an empty owned nft set `quarantine_<interface>` in `inet fvpn`, lower the applied model’s member-facing link, and install and read back the no-probe baseline; it never deletes foreign tc objects. `enforce.Quarantine` does not change the agent’s serving state: `rejectServing` calls the agent’s quarantine wrapper and then `withdraw`. Containment is confirmed when the link reads back down and the baseline is verified. A returned error means the quarantine procedure did not complete; a marker failure alone can return an error while containment is confirmed. The agent remains non-serving. Quarantine evidence in `ObservationReport.errors` uses `initial_quarantine` for the wrapper’s first call, `quarantine` for its latest call, and `apply_quarantine` for Apply’s own quarantine. The wrapper reports `quarantine_incomplete` at `quarantine` only when its own quarantine call returns an error. Agent-core follow-up 22 (#272) wires it at `rejectServing` through the Apply executor. Retained applied models survive baselines and restart as containment evidence only; live and Apply-triggered failures retain sanitized evidence. **The agent raises a link recorded by quarantine only after a clean full Apply verification with that link held down**. Clearing containment and restoring serving additionally require a passing member-path check (D-096: hashes of the pre-Apply local topology and the applied peers’ member route). Live lab: zero bypass packets after quarantine, control path still working. Another privileged daemon (NetBird) may raise a member link between steps: re-containment on the next step is proven, uninterrupted containment is not. Uplink filters are outside member-link containment. Netlab follow-up 14 (#285) now measures D-096 on the native IPv4 NetBird-owned path; D-108 keeps NetBird as the route/address owner while the agent waits. Installer-owned transit and IPv6 configurations remain outside that closure. D-100: topology expectations refresh only through a clean verified Apply of a newer published generation; no out-of-band override.
   - **Host prerequisites, `VerifyServing` whole-ruleset & `D-079` loopback rules (`#220`, `#241`), bounded `conntrack -D` retries, revoke `nodes` step outcomes (`D-070`, `#217`), and one-shot stale-generation grace (`#217`, `#228`) (`#156`, `#159`, `#162`, `#164`, `#166`, `#172`, `#193`, `#194`, `#196`, `#197`, `#202`, `#206`, `#216`, `#217`, `#220`, `#228`, `#241`, `node/agent/plane.go`, `node/agent/revocation.go`, `node/internal/agentstore/store.go`, `node/enforce/apply.go`, `node/enforce/verify.go`, `node/enforce/verify_foreign.go`, `internal/nodes/nodes.go`, `internal/nodes/observations.go`, `docs/nodes/README.md`, `docs/poc/G2-netlab.md`):**
     - `SystemPlane.MissingExecutables()` (`#162`, `#166`) uses `enforce.Executor` directly to preflight `nft`, `tc`, and `ip` and calls `enforce.RequireConntrack(p.executor())` at startup before installing the boot baseline; a missing binary keeps forwarding off with `safety_check_failed`, logs only the executable name, and reports `DEPENDENCY_UNAVAILABLE` at stage `preflight` plus failed `lease`, `qos`, and `source_binding` checks (`DEPENDENCY_UNAVAILABLE`).
     - **Whole-ruleset nftables read-back, foreign-chain verification (`#220`, `r14` M-3), and `D-079` loopback-scoped foreign rules (`#241`, `node/enforce/verify_foreign.go`, `node/enforce/doc.go`, [`docs/poc/G2-netlab.md`](../poc/G2-netlab.md)):** `VerifyServing` reads the **whole** host nftables ruleset (`nft -j list ruleset`), not only `table inet fvpn`. A base chain outside `inet fvpn` on `prerouting`, `forward`, or `postrouting` in families `ip`, `ip6`, `inet`, or `bridge`, or on `ingress` or `egress` of the member ingress (`Datapath.MemberIngress`) or uplink (`Datapath.Uplink`) device (including a `netdev` or `inet` `ingress`/`egress` chain with no device), that can rewrite payloads (`mangle`), set `meta mark` or `ct mark` (fails with `MARK_SEMANTICS_VIOLATED`), disable conntrack (`notrack`), NAT (`snat`, `dnat`, `masquerade`, `redirect`, `nat`), `queue`, `drop`, `reject` (or has chain policy `drop` or `reject`), offload via `flow`/`xt` or attach a foreign `flowtable` to `Datapath.MemberIngress`/`Datapath.Uplink` (fails with `FLOWTABLE_BYPASS`), or `jump`/`goto` into a chain containing any of those statements (or has no priority, an unknown hook, or an unresolvable jump target — fails with `ISOLATION_POLICY_INVALID`), fails serving verification closed (`member_forwarding_enabled=false`, `safety_status=failed`) with verification reason `ISOLATION_POLICY_INVALID`, `MARK_SEMANTICS_VIOLATED`, or `FLOWTABLE_BYPASS` (detail: `table <t> family <f> hook <h> priority <p> chain <c> statement <s>`, or with rule handle `table <t> family <f> hook <h> priority <p> chain <c> handle <n> statement <s>` when the rule carries a nonzero handle). Under **`D-079` (`#241`, `w1-netlab` follow-up 11, `node/enforce/verify_foreign.go`, [`docs/poc/G2-netlab.md`](../poc/G2-netlab.md))**, a foreign rule whose native `ip` or `ip6` `saddr` or `daddr` payload match (single address, prefix, address range, or anonymous set of addresses/prefixes/ranges) lies **entirely inside loopback** (`127.0.0.0/8` for `ip`, `::1/128` for `ip6`) cannot match member transit traffic (`100.64.0.0/10`) or non-loopback uplink traffic; `VerifyServing` accepts that scoped rule; `LoopbackEvidence` returns it as **`loopback_scoped`** in `[]ForeignEvidence` (`Class`, `Table`, `Family`, `Chain`, `Hook`, `Handle`, `HasHandle`, `Match`) instead of failing closed as `FLOWTABLE_BYPASS`. By contrast, `xt` matches and table/chain names (`DOCKER_OUTPUT`, `DOCKER_POSTROUTING`) prove nothing, `jump`/`goto` targets are still walked unless the jump rule itself is loopback-scoped, and any non-loopback NAT or packet rewrite on a crossed hook still fails closed (`FLOWTABLE_BYPASS`, `ISOLATION_POLICY_INVALID`, or `MARK_SEMANTICS_VIOLATED`) with `handle <n>` in the detail. Foreign tables and chains that only match, count (`counter`), `log`, `accept`, or `continue` are tolerated at any priority, as are `input` and `output` chains, family `arp`, and `ingress`/`egress` chains bound to devices other than `Datapath.MemberIngress` and `Datapath.Uplink`. **Operator consequence:** host firewall managers (`ufw`, `firewalld`) and Docker or any other NAT for non-loopback traffic must **not** run on a production exit node (`loopback_scoped` in read-back evidence is informational).
     - `VerifyServing` (`#172`, `node/enforce/verify.go`, `node/enforce/parse_nft.go`) accepts only the rendered model inside `inet fvpn`: every `accept` rule in `forward` must be a verified serving accept (member DNS to `@resolver_v4:53` after upload `@allowed_v4` drop, per-device upload/download accept after `@denied_v4` and `@host_v4` drops, or download `ct state established,related` after download `@allowed_v4` drop) or a verified probe accept (`ct state related` counts as established; upload and download `@allowed_v4` drops are tracked separately; `@resolver_v4` exact match, `@denied_v4`/`@host_v4` drops, and non-53 drop `ctbadns` to `@resolver_v4` are required with or without a probe; only chains `{forward, input, output, postrouting}` are allowed in `inet fvpn` keyed by `(family, table, name)` with duplicates rejected; `input` accepts before drops and `interval` flags on `allowed_v4`, `probe_v4`, `probe_dst_v4`, and `resolver_v4` are rejected). `Render` (`#172`) unconditionally merges `Datapath.SNAT/32` into `@host_v4` and unions `SpecDeniedV4()` with `ExtraDeniedV4` (when the node's uplink sits on a public on-link L2 subnet, the operator must include that prefix and gateway IP in `ExtraDeniedV4`).
     - In `enforce.Apply` (`#156`, `#159`, `#172`, `#196`, `#197`, `#202`, `#216`), after the combined nftables and tc read-back in `verifyServing` succeeds, `Apply` populates `verified.Counters` and `verified.Samples` (`Samples` skips unbound devices and zero metadata) before running the `m.Revoke` loop, and attempts `deleteConntrack` (`conntrack -D -s <ip>` and `conntrack -D -d <ip>`) for every address in `m.Revoke` before returning `*ConntrackDeleteError{Pending, Failed}` (`ApplyResult.Verified = true`), where revocation entries are keyed by `(addr, device_id, member_id)` (`addrID` in agent revocation planning), `pendingAfterFailure` retains distinct pending or previous identities whose address is both in `Failed` and in the address set returned by `planRevokes`. `planRevokes` omits current triples when collecting addresses, but retention then filters by address: a re-admitted triple can remain when another identity at the same address still requires revocation, and an address in local SQLite `applied_address` that was migrated with nil `DeviceID`/`MemberID` and later reassigned to a non-nil `(DeviceID, MemberID)` binding is queued for `conntrack -D` (`#216`) so pre-existing flows cannot survive reassignment.
     - **How to interpret `ISOLATION_POLICY_INVALID` on a serving vs. non-serving node, the 12-attempt fail-closed bound, and revoke `nodes` step outcomes (`D-070`):** Revoke `nodes` step outcomes are the captured outcomes in the next bullet. When `plane.Apply` returns `res.Verified == true` alongside a conntrack delete failure (`enforce.IsConntrackDeleteFailure(err)`) and the durably reserved serving-Apply delete-batch count remains below 12 (`1..11`), the verified nftables ruleset has already removed the revoked bindings from `@allowed_v4` and drops their upload and download packets ahead of `ct state established,related accept`. Therefore, `fvpn-agent` (`#166`) **keeps the verified serving ruleset installed (`member_forwarding_enabled: true`, local heartbeat `serving`, and `internet_only`, `qos`, `source_binding`, and `meter_path` checks `passed`)**, persists the failed `(addr, device_id, member_id)` entries under `pending_revocations` in local SQLite `meta` (merged with any newly dropped addresses on later generations and retried on every apply tick until `conntrack -D` succeeds), and reports one `NodeError` in `ObservationReport.errors` with `code: ISOLATION_POLICY_INVALID`, `stage: "apply"`, and `message: "conntrack delete pending; serving ruleset verified"`. By contrast, after **twelve durably reserved serving-Apply delete batches** leave deletes pending (`maxConntrackDeleteAttempts = 12`; a crash or earlier Apply failure can consume a slot before deletion, and restart does not reset the count) or immediately when the `conntrack` binary is missing after preflight, `fvpn-agent` stops serving and attempts the fail-closed baseline (`e.plane.Baseline`, implemented by `SystemPlane.Baseline` through `enforce.ApplyBaseline`). In this conntrack-blocked state, operators see `member_forwarding_enabled=false`, `safety_status=failed`, and `forwarding_block_reasons` includes `safety_check_failed`; other reasons can coexist. With the baseline in force, `internet_only=failed` has `error_code: ISOLATION_POLICY_INVALID` and detail `"Conntrack delete exceeded the retry bound."` or `"Conntrack is not installed."`; without it, `internet_only` fails with `ISOLATION_BASELINE_MISSING`, meaning isolation is not confirmed. A retained `stage: "apply"` error makes `lease`, `qos` and `source_binding` fail with its code: the enforcement check's reason when it is a valid API code, otherwise `HEALTH_CHECK_FAILED`. Without a retained Apply error, a missing executable makes those checks fail with `DEPENDENCY_UNAVAILABLE`. While either failure is retained, `forwarding_block_reasons` includes `safety_check_failed` and the agent does not acknowledge the generation. An Apply failure outside the verified conntrack-delete exception, or a live verification failure routed to `rejectServing`, stops serving and attempts the baseline. For an eligible live `GENERATION_MISMATCH`, `repairGeneration` reports the failure before retrying the same generation with the current lease. A successful repair clears the error without a baseline; a failed repair stops serving and attempts the baseline. Separately, `METER_PATH_INVALID` on `meter_path` means the backend is not `kernel` or the meter failed; it adds `meter_path_invalid` and by itself does not withhold the generation acknowledgement.
     - **Captured `nodes` step outcomes:** `BeginOperationCapture` starts the member/device operation capture before external synchronization; `FinishOperationCaptureTx` finishes it in the worker receipt transaction. Compiles for an unfinished capture record affected exits with node, incarnation and generation pins. Completion requires a finished capture and no pending target; every fresh pending target holds it, even without an isolation error. See [capture and acknowledgement](../../internal/nodes/operation_targets.go) and [database evidence and concurrency](11-database-and-retention.md#operation-captures-and-evidence).
       1. **Acknowledgement:** the applied generation must be at least the pin, issued to that node and reporting incarnation, and received by the database no earlier than compilation. Additions require clean, ready evidence. Verified fail-closed evidence can settle only targets where the subject is absent. Pending isolation is per target; the public step remains `pending` with `ISOLATION_POLICY_INVALID` and `member_forwarding_unconfirmed`, while `node.revoke_isolation_pending` / `node.revoke_isolation_resolved` retain reason/resolution audit evidence.
       2. **Outstanding removals:** every compile records removed subjects; capture imports their highest outstanding removal generation without lowering a newer addition pin. Replacement selection uses the highest prior envelope across incarnations. Later compiles do not move a finished capture’s pins; incomplete captures and pins survive retryable external failures and cannot time out into applied evidence.
       3. **Unconfirmed:** non-acknowledged targets become `unconfirmed` for revoked/retired lifecycle, missing or more-than-90-second-old observation/contact, or non-online status, with reasons `node_revoked`, `node_retired`, `observation_stale`, `contact_stale` and `node_offline`. Report-triggered observation age is relative to that report’s `observed_at`, and contact age to central receipt; the scheduled sweep uses its current time for both. Success can include unconfirmed targets and does not mean every target acknowledged.
       4. **Completion evidence:** an empty capture completes with `node_operation_capture:<capture UUID>` evidence, never `not_required`. Late eligible ACKs update targets without reopening success. Per-target outcomes are database/audit evidence; the API/UI has no target-detail surface. The public step fields remain `name`, `status`, `required`, `error_code`, `message` and `observed_at`.
     - **One-shot stale-generation grace (`#217`, `#228`, `r14` M-2, `D-075`, `db/migrations/00187_identity_roaming_and_readiness_grace.sql`, `internal/nodes/observations.go`, [`docs/nodes/README.md`](../nodes/README.md)):** While an incarnation is already `provisioning_state = "ready"`, it has at most one outstanding stale-observation allowance. To preserve readiness below the desired generation, the report must claim readiness, have effective safety `passed`, report a positive generation at least as high as the stored applied generation, and find `node_incarnations.stale_generation_grace_at IS NULL`; the reported-peer binding check must also pass when applicable. A further stale report with the mark set is downgraded to `"applying"`, even if the desired generation changed again. Under **`D-075` (`#228`, migration `00187_identity_roaming_and_readiness_grace.sql`)**, an observation that updates current node state sets the mark to `observed_at` only when grace preserves readiness; otherwise it clears the mark to `NULL`, including on catch-up or downgrade. Advancing the desired generation alone does not reset the mark. The inline query in `SubmitObservation` reads this domain column so **readiness and grace decisions never read `audit_events`** (`stale_generation_grace: true` remains in the `node.observation_applied` audit event payload as informational metadata; the grace decision uses the domain column).
     - **Live usage outbox status in observations and `NodeDetail.usage_outbox` (`SECOPS-19`, `D-075`, `D-077 §2`, `#226`, `#232`, `#238`, `#243`, `db/migrations/00189_node_incarnation_usage_outbox.sql`, `node/agent/usage_status.go`, `internal/nodes/nodes.go`, `internal/nodes/observations.go`, [`docs/node/README.md`](../node/README.md), [`docs/nodes/README.md`](../nodes/README.md), [`docs/node/usage-store.md`](../node/usage-store.md)):** Each `ObservationReport` (`POST /api/v1/agent/observations`) carries `ObservationReport.usage` (`UsageOutboxStatus`) read from the open local usage store (`state_dir/usage.db`, `(*usagestore.Store).OutboxStatus` under a `2 s` `usageStatusBoundDefault` bound): `ledger_epoch` (which stays `null` until a verified recovery checkpoint `ApplyCheckpoint` has been accepted, even when `central_acked_through > 0`, `#232`), `meter_epoch_id`, `last_durable_event_seq`, `central_acked_through`, `blocked_seq`, `unacked_event_count`, `unacked_payload_bytes` (`unacked_payload_bytes`), `oldest_unacked_at`, and `acked_archive_bytes` (sending the zero shape before the store is open or when a read fails, reusing the last successful status from the process on a `2 s` deadline timeout, logging `usage status available` or `usage status unavailable: <reason>` once per state transition, and never evaluating or persisting `gate_stopped` — which is evaluated only by `meter.Health` -> `EvaluateGate` on the agent run loop, `#232` — or adding an `errors[]` entry or changing `safety_status`, `provisioning_state`, or member forwarding). On `main` (`#226`, `#238`, `#243`, migration `db/migrations/00189_node_incarnation_usage_outbox.sql`), central stores `ObservationReport.usage` both inside `node_observations.report_payload` and on `node_incarnations.usage_outbox` JSONB + `usage_outbox_observed_at` in `SubmitObservationTx` whenever a non-stale report carries a `usage` block (the agent's zero shape is projected as zeros; a later report without a `usage` block leaves it intact; a new incarnation starts with `usage_outbox: null` — never absent), and projects **`NodeDetail.usage_outbox`** (`UsageOutboxStatus` fields + `observed_at`) on `GET /api/v1/admin/nodes/{node_id}` participating in the node strong `ETag` (`"<resource_version>"`, `304 Not Modified` on `If-None-Match`; operators can also read the node's local SQLite ledger directly via `fvpn-agent usage snapshot -config /etc/vpn-node/agent-run.json [-json]`, `#225`, `#232`).

The publication gate is agent evidence that forwarding is armed, not a traffic measurement. The [publication and forwarding evidence](../e2e/at/secops/publication.md) keeps the follow-up 4 negative operation-step refusal and successful zero-binding publication in [followup4-publication.json](../e2e/at/secops/followup4-publication.json) (`id` `SECOPS-11`) and then records a later populated publication on `446b6b0`. `publication.md` does not name `SECOPS-11`. The [members follow-up 3 forwarding record](../e2e/at/members/history/follow-up-3/forwarding-observation.md) proves counted member forwarding (`0 -> 2214/2411` bytes, origin `200`) once the client selects the advertised exit, [devstack follow-up 9 (`#153`)](../e2e/followup9-verification.md), [devstack follow-up 10 (`#170`)](../e2e/RUN.md), [devstack follow-up 13 (`#204`, `#219`)](../e2e/RUN.md), and [devstack follow-up 14 (`#240`, [`docs/e2e/runs/2026-10-31/followup14/run.md`](../e2e/runs/2026-10-31/followup14/run.md))](../e2e/runs/2026-10-31/followup14/run.md) install `conntrack` and `tcpdump` in `deploy/devstack/Dockerfile.node`, add real device revocation/replacement (`device-revoke`), a dedicated updater probe peer (`FVPN_E2E_PROBE=1`, `update-good` with `probe_omission_count=0`, exported as `Stack.ProbePeer`, `Stack.ProbeWatchContainer`, and `Stack.WaitForProbeDatagram` in `#204`), 60-peer native admission, and a **second real exit lab hook** (`Stack.StartSecondExit` / `EnrollAt(..., "node2")` via `deploy/devstack/compose.yaml` `second-exit` profile, verified by `TestSecondExit` / `second-exit` as an operator-run prerequisite for multi-exit `AT09` and `AT21`), and the [security-ops follow-up 5 records (`#165`)](../e2e/at/secops/history/follow-up-5/README.md) verify counted serving flow through the selected exit ([`counted-flow.json`](../e2e/at/secops/history/follow-up-5/counted-flow.json), `SECOPS-09` closed with `0 -> 399` upload / `0 -> 678` download bytes, `usage_events = 2`, `usage_rollups = 4`, and zero `probe_up`/`probe_down` leakage), post-revoke control/node coherence ([`post-revoke.json`](../e2e/at/secops/history/follow-up-5/post-revoke.json), `F3-02` passing), `AT29` deadline and watchdog faults ([`deadlines.json`](../e2e/at/secops/history/follow-up-5/deadlines.json)), and the `AT31` 2-device counted-capacity subset ([`capacity.json`](../e2e/at/secops/history/follow-up-5/capacity.json)). In addition, [portal follow-up 10 (`#175`), follow-up 13 (`#208`), follow-up 14 (`#223`), and follow-up 15 (`#235`)](../../apps/portal/e2e/portal.spec.ts) replace single-shot post-operation DOM reads with auto-retrying web-first Playwright assertions (`toBeVisible`, `not.toHaveCount(0)`, `toContainText`), `OperationBanner` settlement checks, live-suite assertions that operations are never observed `failed` under default worker concurrency `4`, operator copy for the provisional lease window (`awaiting_member_grants` / `AWAITING_MEMBER_GRANTS`) and `NodeDetail.identity_conflict` (`D-072`), and cached `202` `ETag` handling on `/admin/nodes/{id}` showing the saved banner only after the post-save refetch settles; [agent follow-up 14 (`#181`)](../../node/agent/review_d063_test.go) synchronizes meter review sampling via `manualUsage` / `Meter.Barrier` (`node/agent/engine_test.go`), proves `Meter.Run` skips an `ErrBusy` tick without losing counters (`TestMTR03_RunSkipsBusySampleWithoutLosingCounters` in `node/internal/meter/meter_test.go`), and pins the test clock in `TestProbeException_AbsentChallengeDoesNotInstall` (`node/agent/probeexc_test.go`); [devstack follow-up 11 (`#182`)](../e2e/followup11-verification.md), [devstack follow-up 12 (`#196`, `#199`)](../e2e/scenarios/device-revoke.md), [devstack follow-up 13 (`#204`, `#219`, run `4c97ebef`)](../e2e/scenarios/device-revoke.md) (`26 pass / 1 blocked / 0 fail`), and **[devstack follow-up 14 (`#240`, [`docs/e2e/runs/2026-10-31/followup14/run.md`](../e2e/runs/2026-10-31/followup14/run.md))](../e2e/runs/2026-10-31/followup14/run.md)** (**`29 pass / 0 blocked / 0 fail`** acceptance suite in run `4e3e9487-fe0f-4d88-a396-d5d5fa4a8e1d` and **`16 pass / 0 blocked / 0 fail`** harness export suite in run `0a687f3a-2351-4234-b43d-882109267967`, [`docs/e2e/README.md`](../e2e/README.md), [`docs/e2e/RUN.md`](../e2e/RUN.md), [`docs/e2e/requests.md`](../e2e/requests.md), [`docs/e2e/scenarios/gateway-principals.md`](../e2e/scenarios/gateway-principals.md), [`docs/e2e/scenarios/device-revoke.md`](../e2e/scenarios/device-revoke.md)) exercise lab `trusted_proxies` (`/32` gateway trust) and nginx `X-Forwarded-For` (`gateway-principals`, `fvpn-e2e-nodeconfig http-burst`), add the **TEST ONLY** finite-grace prepare option (`fvpn-e2e-prepare -grace-seconds N` / `FVPN_E2E_GRACE_SECONDS`, `SECOPS-04`), prove controlled stale-client revocation (`Stack.PauseNativeControl` `SIGSTOP` in `device-revoke` with 3-point `tcpdump` capture confirming `peer_tx_packets > 0`, `mor0_rx_packets == 0`, and `uplink_packets == 0` after `#196`) plus **strict post-revoke member-ingress proof on `fvmb0`** (`#219`, `Stack.InjectMemberIngress` and `Stack.ObserveMemberIngress` via `fvpn-netlab inject`: a frame injected on `fvmb0` with the revoked device's overlay IPv4 raises the `inet fvpn forward` drop counter `ctunku` by `1` while `u_<revoked_hex>` stays `0` and nothing leaves `fvup0` or reaches the origin, an admitted sibling device on the same member moves `u_<admitted_hex>` by `1` and reaches the origin, and the 4th replacement device is counted on the same agent PID; `ENR-05` and `ENR-06` `RerunInstaller` and `ControlledReinstall`, production `D-072` cloned-identity conflict across a second `/24` lab network `172.29.<slot>.0/24` on `node-clone`, `worker-restart` `SIGKILL` PID 1 with `/readyz` within `30 s`, `past_due` keeping `paid` `SECOPS-17`, and lab-only removal of Docker's embedded-DNS `ip nat` rules in the node container entrypoint all pass in `#240`), add read-only node resource telemetry (`Stack.StartNodeTelemetry` at `5s` cadence sampling cgroup v2 CPU/memory, process FDs, and `nf_conntrack_count` — workload measurement only, not hardware certification), and expand the port base table to 10 slots (`6000 + 6000*n`, `n = 0..9`: `12000` assigned to `w4-enroll`, `6000` reserved, `18000..60000` unchanged, `66000` rejected); [enrollment follow-up 3 (`#229`, run `60a7102e-b824-4927-a576-62033f458157`)](../e2e/at/enrollment/history/follow-up-3/summary.md) ([`requests.md`](../e2e/at/enrollment/history/follow-up-3/requests.md), [`AT06.md`](../e2e/at/enrollment/history/follow-up-3/AT06.md), [`AT07.md`](../e2e/at/enrollment/history/follow-up-3/AT07.md)) closes `ENR-08` on the production cloned-identity caller and records `AT06` (`254` passing, `1` blocked, `0` failed; blocked item is `rate_limit_review` browser-class `429`s on `GET /api/v1/admin/audit-events` and `GET /api/v1/admin/nodes/{id}/incarnations` that succeeded after `Retry-After` under `D-078`) and `AT07` (`15` passing, `7` blocked, `0` failed; blocked on `ENR-07` second-`/24` lab network export and `ENR-05`/`ENR-06` devstack wiring) as **subset passed, case blocked**; [members follow-up 5 (`#201`)](../e2e/at/members/history/follow-up-5/summary.md) and [follow-up 6 (`#231`, run `80db103b-622c-42b1-946d-4628daaa213d`)](../e2e/at/members/history/follow-up-6/summary.md) ([`README.md`](../e2e/at/members/history/follow-up-6/README.md), [`requests.md`](../e2e/at/members/history/follow-up-6/requests.md), [`AT02.md`](../e2e/at/members/history/follow-up-6/AT02.md), [`AT09.md`](../e2e/at/members/history/follow-up-6/AT09.md)) pass **`AT02`** (follow-up 6: `42/0` subchecks, proving strict post-withdrawal `fvmb0` ingress injection via `Stack.ObserveMemberIngress` where the revoked device `100.104.160.29` raises `ctunku` `0 -> 1` with `0` forwarded bytes and `0` device counter changes while the admitted sibling `100.104.242.187` moves `u_<sibling_hex>` `31 -> 32` and `d_<sibling_hex>` `22 -> 23` and reaches `fvup0` and `origin`), **`AT03`**, and **`AT08`** (`3 pass / 7 blocked / 0 fail` in each run; `382` and `384` passing subchecks, `0` failed subchecks), while the remaining `7` cases stay **subset passed, case blocked** on lab/device resources and follow-up 6's `AT09` measures the `D-067` / revision 11 provisional window (`awaiting_member_grants` + `AWAITING_MEMBER_GRANTS` at `stage=lease`, never `lease_expired`) after a `node2` cold restart on unchanged generation `23` at **`36.976 s`** to serving-ready and **`41.695 s`** to first counted member byte; [isolation follow-up 3 (`#207`, previously reported run `c359fa37-61e0-4469-9f73-5a1e60949c3b`)](../e2e/at/isolation/history/follow-up-3/summary.md) and [isolation follow-up 4 (`#237`, run `fa0074cc-3b1a-403d-b8c2-3a3439fe2b7e`)](../e2e/at/isolation/history/follow-up-4/summary.md) ([follow-up 4 run record](../e2e/at/isolation/history/follow-up-4/AT10.json); the follow-up 3 archive lists a different run) record that follow-up 3 (`#207`) passes `AT10` with counted positives on every destination case and records `AT11`, `AT12`, and `AT13` as **subset passed, case blocked** on designed gaps with owners (`AT13` `60 s` whole-node expiry via `PUT /api/v1/admin/fleet-config` and finite-member expiry under control loss pass; remaining subchecks blocked on `ISO-08`), while follow-up 4 (`#237`, run `fa0074cc-3b1a-403d-b8c2-3a3439fe2b7e` on `205633f` before `#240`/`#241`) failed closed before member admission because Docker's embedded DNS `table ip nat` (`OUTPUT -> DOCKER_OUTPUT` / `POSTROUTING -> DOCKER_POSTROUTING` `xt` `DNAT`/`SNAT` for `127.0.0.11`) triggered `#220` `FLOWTABLE_BYPASS` (`0 pass / 4 blocked / 0 fail` on assembled `AT10`–`AT13` while mechanism controls `lab-AT10`–`lab-AT13` passed); [current usage follow-up 7](../e2e/at/usage/README.md) has later results; the earlier [usage follow-up 2 (`#214`, previously reported run `2393df75-6261-42bc-99b4-df3c57c4b741`)](../e2e/at/usage/history/followup2/summary.md) (the archive lists a different run) recorded passes `AT14`–`AT18` live on counted serving flow while `AT19` was **subset passed, case blocked** (`USG-04` multi-device HTB contention and `USG-05` dynamic line-rate shaping); and [security-ops follow-up 8 (`#221`, run `0f5fb60d-f6a7-45c6-8ebe-175e0a480bd8`)](../e2e/at/secops/history/follow-up-8/AT30.md) and [follow-up 9 (`#242`, run `42396951-2d9a-49f4-95c3-45f33d9519d5`)](../e2e/at/secops/history/follow-up-9/AT30.md) ([`restore-reconcile.md`](../e2e/at/secops/history/follow-up-9/restore-reconcile.md), [`summary.md`](../e2e/at/secops/history/follow-up-9/summary.md), [`requests.md`](../e2e/at/secops/history/follow-up-9/requests.md)) measure the live `AT30` second half on `w4-secops`/`30000` (in `#221`, central database restored to `T0` in `3.64 s`, 2-minute `120.12 s` fail-safe negative, 5-step `fvpn-usage-admin` recovery protocol with `5/5` retained-node events replayed, `105.94 s` protocol RTO, `111.51 s` total outage RTO, `116.651 s` pre-replay database RPO, `0 s` post-replay service usage RPO, and provider reconciliation passed while `AT30` was blocked on `SECOPS-18`; in **follow-up 9 `#242`, run `42396951-2d9a-49f4-95c3-45f33d9519d5`**, **`AT30` passed live** — `1 pass / 4 blocked / 0 fail` across `AT28`–`AT32` — closing `SECOPS-18` `D-076` `#227`, `SECOPS-19` `#226` & `#225`, and `SECOPS-05` with `7.17 s` isolated PITR, `6/6` checklist sections, `120.12 s` fail-safe negative, `3/3` retained-node events `78833` B + `1` post-`T1` event `10160` B replayed, `90.301 s` pre-replay database RPO, `0 s` / `0 B` post-replay service usage RPO, `112.35 s` protocol RTO, `121.88 s` total outage RTO, `SECOPS-19` `3` unacked events / `"2352"` B during `reconciling` -> `0` after `complete-recovery`, and `D-076` fence + two negatives + `AuthorizeDevice` re-grant proven on `peerM2D2` `01a18f9b-a2a0-728f-8482-b08cc9b1a3ee`).

**Updated isolation evidence (`#237`, `#246`, 2026-10-30 EDT):** follow-up 4 was blocked before admission by Docker NAT. Follow-up 5 records AT10 `7 pass / 1 blocked / 0 fail`, AT11 `2 pass / 1 blocked / 0 fail`, AT12 `9 pass / 1 blocked / 0 fail`, AT13 `6 pass / 1 blocked / 0 fail`: **subset passed, case blocked** for every full AT. See the [dated acceptance table](../ops/README.md#follow-up-13-acceptance-snapshot-2026-10-30-edt); the older follow-up 3 measurements above are historical.

Production exit nodes must not run Docker or any other NAT for non-loopback traffic. D-079 `loopback_scoped` evidence is informational; `xt` matches and chain/table names prove nothing. Native loopback scope must be demonstrated by the verifier. See [calibration §1.7](calibration.md).

### 3.4 Node Egress Probe & Sanitized Check Details (`D-058a`, `D-058b`, `#171`, `node/agent/probe.go`, `node/agent/probeexc.go`)

Each node's observation report (`POST /api/v1/agent/observations`) includes three required checks (`internet_only`, `dns_policy`, `tunnel_probe`):
- **Signed `egress_probe` precedence (`D-058a`)**: When `DesiredState.egress_probe` is non-null on an in-force desired state (`1..4` TCP IP-literal targets, `timeout_ms` `100..10000` default `2000` ms), `fvpn-agent` dials every listed target and ignores the local `/etc/vpn-node/agent.json:egress_probe_target`. If a signed `egress_probe` is structurally invalid, `tunnel_probe` fails closed (`status: "failed"`, `data_health: "degraded"`) without falling back to the local target. When `DesiredState.egress_probe` is null or absent, the agent dials `egress_probe_target` if configured.
- **Sanitized `NodeCheck.detail` and `probe_omitted` precedence (`D-058b`, `#168`, `#171`, `docs/node/README.md`, `node/agent/probeexc.go`, `node/agent/attest.go`)**: `NodeCheck.detail` is bounded to `1..500` single-line printable ASCII characters and sanitized on both agent and central ingest so URLs, tokens, secret keys, file paths, SQL, and stack traces never enter `node_observations` or the Admin Portal. Normally, `tunnel_probe.detail` reports which egress probe source ran (`"Egress probe used the signed targets."`, `"Egress probe used the local target."`, `"Egress probe used no extra target."`, or `"Signed egress probe was rejected."`). When a live matching `health-challenge.json` carries `probe_omitted {peer_id, reason}` (`#168`, `#171`, because the updater's D-063 issuer refused the configured `probe_peer`), `tunnel_probe.detail` instead reports `"probe_omitted: <reason>"` (taking precedence over the `ProbeSource` sentence, never containing the peer ID or any address, and retained across sidecar removal or consumption until a later challenge carrying `probe` or `probe_omitted` replaces it), while `tunnel_probe` remains `status: "not_run"` and `data_health` remains `"unknown"` with member forwarding closed (`ProbeRan = false`).

Node detail also includes typed `dns_policy_evidence` from the selected current-incarnation observation. The admin node page labels it as node-reported and shows document ID, digest, generation, outcome, applied time, error code and per-feed evidence. `null` means not reported; neither a newer desired policy nor successful document delivery is substituted as proof of apply. Members see the explanation at `/member/dns-protection`; support must inspect the admin evidence for them.

**2026-11-01 — Node diagnostics (#386).** Adding a trace, or another foreign
nft table or rule, to a node closes that node by design when it fails the
fail-closed verifier: `ISOLATION_POLICY_INVALID` makes the agent install the
deny baseline until the rule is removed and serving verification succeeds.
The TEST ONLY unscoped `meta nftrace set 1` in a foreign `mangle` table caused
this in devstack 25; it was harness interference, not a product defect.
Diagnose from the member side, or capture packets without touching the node's
ruleset. See the [dated devstack 26 analysis](../e2e/runs/2026-11-01/followup26/analysis.md).

**RELATED ICMP on main (D-147, #432).** IPv4 fragmentation-needed
(type 3, code 4) from spec-denied outer sources now reaches an admitted member
when conntrack marks it RELATED to an allowed member connection. The three
resolver/denied/host-source accepts meter it once as **download**, using the
device's existing counter and priority. Isolation 19's four source-set lab
rows pass with exact usage, including overlap. This grants no upload access
to those sources, probe exception, unsolicited download or IPv6 forwarding.
Time-exceeded and every other ICMP from spec-denied sources still drop, so
**traceroute still gets no reply from those hops**. D-152 confirms upload
denial at the applicable destination rule, with zero upload usage; rule order
is unchanged. Isolation's assembled run is blocked at capacity PATCH 412,
so the real-node D-147 row is not exercised. [Cut evidence](follow-up-40.md).

**Members F11-01 (D-148) remains OPEN and upstream-dependent.** There is no
product, pin, daemon or architecture change. The orchestrator reported the
::1 response-source boundary with public evidence in
[NetBird discussion 8473](https://github.com/netbirdio/netbird/discussions/8473)
on 2026-11-03. This assigns no common cause to the other historical delivery
failures and promises no resolution date.

### 3.5 Revoking (`POST .../revoke`), Retiring (`DELETE /api/v1/admin/nodes/{node_id}`), Incarnation History (`GET /api/v1/admin/nodes/{node_id}/incarnations`), and Cloned-Identity Conflict Runbook (`D-072`, `#211`, `#213`, `#217`, `#223`)

- **Revoke (`POST /api/v1/admin/nodes/{node_id}/revoke`)**:
  Choose **Revoke** on the row and supply a reason. This revokes the node’s current mTLS client certificate (`node_certificates`) and serving lease centrally. Track the operation through route withdrawal and identity cleanup. Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again. Withdrawing the revoked installation’s route needs no peer, nameserver or policy list. Unpublishing or disabling an exit still removes both the route and the access policy. The worker checks the route’s binding, stable name, ID and owning peer under the deployment lock and confirms withdrawal from the route list. It leaves a replacement’s route alone. If the temporary enrollment group remains, identity cleanup still checks policies, routes and nameservers for references to that group. An offline machine can still use the lease it holds until its deadline (`AT07`, `AT13`, `internal/nodes/httpwire/revocation_adapter.go`). The `node_id` remains in `revoked` state and can be reinstalled with a new incarnation (`§6.2`).

  撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。撤回該節點的路由時，無須讀取對等端、名稱伺服器或政策清單。取消發布或停用出口時，仍會移除路由及存取政策。若註冊用的暫時群組仍存在，後續清理身分時仍須確認政策、路由及名稱伺服器是否引用該群組。

- **Retire (`DELETE /api/v1/admin/nodes/{node_id}`)**:
  Permanently decommissions the node (`lifecycle_state = 'retired'`). A retired node can never be re-enrolled (`409 NODE_RETIRED`), while historical usage events and audit logs remain intact (`§7.1`).
- **Incarnation History & Per-Incarnation Retained Usage (`GET /api/v1/admin/nodes/{node_id}/incarnations`, `listNodeIncarnations`, `ENR-03`, `#191`, `#200`, `#210`, `internal/nodes/incarnations.go`)**:
  Lists every incarnation of `node_id` newest first (`created_at DESC, id DESC`, cursor-paginated). Each item reports `state` (`"active"` vs. `"retired"`), `current`, `bound_public_key_sha256`, `bound_at`, `retired_at`, `retire_reason` (`null` while active; `"reinstall"` when a later incarnation exists for the same `node_id`; `"revocation"` when `nodes.lifecycle_state` is `'revoked'` or `'retired'` with no later incarnation; `"supersession"` when retired while the node remains registered without a later row), and retained `usage` (`upload_bytes`, `download_bytes`, `through`) summed per `(node_id, incarnation_id)` from accepted `usage_samples` and `usage_checkpoints`. Usage is retained per incarnation across revocations and reinstalls.
- **Cloned or Duplicated Node Identity Runbook (`D-072`, `D-073`, `#211`, `#213`, `#217`, `#223`, `#228`, `00112_node_identity_conflicts.sql`, `00187_identity_roaming_and_readiness_grace.sql`, `internal/enrollment/revoke.go`, `internal/nodes/nodes.go`, `internal/nodes/observations.go`, [`docs/pki/enrollment.md`](../pki/enrollment.md), [`docs/nodes/README.md`](../nodes/README.md), [`docs/portal/README.md` §6](../portal/README.md#6-operator-node-detail-notes-provisional-lease-waiting-copy--identity-conflict-d-067-d-071-d-072))**:
  - **What the product detects**: On authenticated `agent-mtls` requests (`POST /api/v1/agent/lease-renewals` and `POST /api/v1/agent/observations`; GET routes never touch `node_identity_endpoints` or `node_identity_conflicts`), `httpapi.New` attaches the verified leaf certificate and coarsened client compatibility domain (`httpapi.ClientCompatibilityDomain`, derived via `requestRateKey` honouring `X-Forwarded-For` only when `r.RemoteAddr` is in configured `trusted_proxies`, coarsened to **IPv4 `/24`** or **IPv6 `/48`**, and SHA-256 hashed server-side as `"fvpn:node-endpoint:v1|" + domain` into `node_identity_endpoints.endpoint_hash`; raw client IPs and CIDRs are never stored in PostgreSQL, emitted in `audit_events`, or logged). Inside the caller's transaction (`RenewServingLease` before lease issuance and `SubmitObservation`), `Enrollment.ObserveEndpointTx` (`internal/enrollment/revoke.go`) locks the `node_identity_endpoints` row with `SELECT ... FOR UPDATE` (`D-073`, `#228`) and checks whether the same node certificate / incarnation (`(node_id, incarnation_id)`) is active from two incompatible compatibility domains interleaved inside the **`120 s` active window (`DefaultIdentityActiveWindow = 120 * time.Second` / `120s`)**:
    - **Roaming rule (`X → Y`, not a conflict; durable under `D-073` `#228`, `db/migrations/00187_identity_roaming_and_readiness_grace.sql`)**: A single clean handoff from domain `X` to domain `Y` (`Y` first seen while `X` was seen inside `120 s` — **Roaming rule (`X → Y`, not a conflict)**) is treated as **roaming** (DHCP lease renewal, dual-WAN failover, or ISP renumbering): `X` stays mapped in `node_identity_endpoints` while `Y` is durably persisted as the roaming candidate in `node_identity_endpoints` (`candidate_hash`, `candidate_first_seen_at`, `candidate_last_seen_at`) under `SELECT ... FOR UPDATE` — so two `fvpn-control` replicas or a process restart never lose the candidate state — and promoted to `endpoint_hash` (clearing the candidate columns) only after `X` has been quiet for a full `120 s` (`now - last_seen_at >= 120s`).
    - **Interleaving rule (conflict)**: It is a cloned-identity conflict when requests interleave `X → Y → X` while `Y` is still inside the `120 s` active window (`now - candidate_last_seen_at < 120s`), when `Y` and `X` are both seen within one `120 s` window twice (`candidate_last_seen_at >= candidate_first_seen_at` and `last_seen_at >= candidate_first_seen_at`), or when a third compatibility domain `Z` (`Z != X` and `Z != Y`) appears while both `X` and `Y` are inside the `120 s` active window.
  - **What happens**: Central records a conflict row in `node_identity_conflicts` (incrementing `conflict_count` and updating `last_observed_at` on repeats), sets `node_incarnations.mapping_frozen = true` (guarded by the irreversible `pki_mapping_frozen` database trigger), skips all automatic external identity mapping updates (`node.peer.observe`, `node.peer.discover`, `node.provision.requested`, `EnsureNodePeer`, `DiscoverNodePeer`, `PublishExit`), forces `SubmitObservation` to the `D-055` terminal incarnation state (`provisioning_state = 'failed'`, `safety_status = 'failed'`, `member_forwarding_observed = false` — forwarding off), and emits one `node.identity.conflict` audit event on `node:<node_id>` (`actor_role = 'node'`, `result = 'failed'`, `changes.after` containing only `incarnation_id`, `conflict_count`, and `observed_at`) when the conflict first freezes the incarnation (subsequent requests while frozen emit no duplicate audit event).
  - **How it shows (`GET /api/v1/admin/nodes/{node_id}`, `#217`, `#223`)**: `NodeDetail.identity_conflict` (`D-072`, contract revision 11 `#213`, projected by `GetNode` in `internal/nodes/nodes.go` `#217`) exposes `{mapping_frozen, conflict_count, last_conflict_at}` for the node's current certificate incarnation (`nodes.current_incarnation_id` / `node_certificates.serial`) and **participates in the node strong `ETag`** (`If-None-Match` returns `304 Not Modified` when unchanged, and changes as soon as a conflict is recorded):
    - When `identity_conflict.mapping_frozen: true` (with `conflict_count` and `last_conflict_at`), central detected simultaneous activity from incompatible network domains for the node's current certificate incarnation and froze automatic identity mapping: `provisioning_state = 'failed'`, `safety_status = 'failed'`, member forwarding withdrawn (`member_forwarding_observed = false`), and `PublishExit` refused; the only way out is `revokeNode` + re-enrol (the new incarnation resets the projection).
    - `mapping_frozen: false, conflict_count: 0` (`last_conflict_at: null`) is the normal state once an endpoint observation row exists for the current serial (`identity_conflict: null` before the first endpoint observation or when `current_certificate_serial` is unset).
    - This shares the `mapping_frozen` flag (and `pki_mapping_frozen` trigger) with the **`D-055` discovery-ambiguity freeze** (`recordDiscoveryFailure` in `apps/worker/jobs_nodes.go`; a `D-055` freeze without an endpoint-domain conflict projects `mapping_frozen = true`, `conflict_count = 0`, and `last_conflict_at = null`). Operators can also inspect `GET /api/v1/admin/audit-events?resource=node:<node_id>&action=node.identity.conflict`, and Portal follow-up 14 (`#223`) renders these three states on `/admin/nodes/{id}` (quiet line / nothing / frozen badge with a link to the revoke action; see [`docs/portal/README.md` §6](../portal/README.md#6-operator-node-detail-notes-provisional-lease-waiting-copy--identity-conflict-d-067-d-071-d-072)).
  - **D-084 complete on the server (#254, #259):** The freeze transaction atomically marks the incarnation frozen / not ready / safety failed and clamps every matching stored lease beyond transaction time + 60 s to that deadline (migration 00190 permits only shortening `expires_at`). Signed envelopes and same-ID replay are unchanged; agents learn the terminal freeze through the separately delivered `identity_frozen` response (contracts revision 13; emitted since #267, consumed since #272). A server clamp alone is not a 60-second packet-stop guarantee.
  - **D-088 response (#261, #267):** `ObservationAccepted.identity_frozen` is an optional boolean. `true` means this incarnation was frozen as a cloned identity; otherwise it is absent. Main emits it on new reports, report-ID replays and HTTP idempotency-key replays as a live annotation of the current incarnation, preserving the immutable receipt. Agent-core follow-up 22 (#272) consumes it as a durable incarnation latch: the triggering response withdraws forwarding, drops member grants, persists the latch, writes a non-serving heartbeat and renews at once. Frozen observations and renewals omit generation ACKs; absent/false never unfreezes, and restart cannot reopen the identity. The contract’s within-one-heartbeat stop rule is now consumed, subject to the containment limits below.
  - **Only resolution**: Call `revokeNode` (`POST /api/v1/admin/nodes/{node_id}/revoke`), then enrol the node again (`POST /api/v1/admin/enrollments` with `"node_id": "<node_id>"` followed by `fvpn-agent enroll`); the new incarnation starts unfrozen (`mapping_frozen = false`) and resets the `identity_conflict` projection while historical `node_identity_conflicts` rows remain on the retired incarnation. **There is no unfreeze operation.**
  - **Stated limitation**: Two clones inside one `/24` or `/48` are not distinguishable; a multi-homed exit presenting two addresses is the operator’s declaration, not a clone (D-072, §11).

`[Verified on dev/test stack]`
```bash
curl -fsS -X POST "https://vpn.example.com:8443/api/v1/admin/nodes/${NODE_ID}/revoke" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
  -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
  -H "Origin: https://vpn.example.com" \
  -H "If-Match: \"${ETAG}\"" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{"reason": "Host maintenance / key compromise precaution"}'
```

### 3.6 Configuring the Fleet Offline Lease Ceiling (`GET`/`PUT /api/v1/admin/fleet-config`, `D-065`, `D-067`, `#176`, `#179`, `#206`, `§14.5`, `§16.3`, `AT29`, `docs/nodes/README.md`, `docs/nodes/WIRING.md`, `internal/nodes/httpwire/fleet_config.go`)

- **What `max_offline_lease_seconds` governs (`§16.3`, [`docs/nodes/README.md`](../nodes/README.md), [`docs/nodes/WIRING.md`](../nodes/WIRING.md))**:
  `fleet_config.max_offline_lease_seconds` governs the longest a node keeps serving member traffic on its last signed `ServingLeaseEnvelope` when `fvpn-control` is unreachable. On each lease issuance or renewal (`POST /api/v1/agent/lease-renewals` / `RenewServingLease`), `RenewTx` in `internal/leases` stamps `max_offline_seconds = fleet_config.max_offline_lease_seconds` and computes:
  $$\text{node\_lease\_end} = \text{signed\_server\_time} + \text{max\_offline\_lease\_seconds}$$
  $$\text{member\_lease\_end} = \min(\text{signed\_server\_time} + \text{max\_offline\_lease\_seconds},\ \text{effective\_service\_end},\ \text{node\_lease\_end})$$
  *(When `RenewTx` in `internal/leases/leases.go` issues a provisional grant-less lease with `members: []` for a published, registered node that is not yet `ready`, whose mapping is frozen, or that renews while `usage_ledger_state.mode` is `frozen` or `reconciling` (`#541`, even when the node is ready and unfrozen), central caps `expires_at` to `issued_at + min(max_offline_seconds, 60s)` under `leases.ProvisionalGrantlessLeaseSeconds = 60` (`D-067` backstop, `#206`) when 60 seconds is shorter than the fleet maximum; other grant-less leases retain ordinary offline expiry; see §3.3 item 6 above.)* Once a node's monotonic deadline for its applied generation expires without a fresh signed lease, `fvpn-agent` fails closed (`member_forwarding_enabled: false`, `ObservationReport.forwarding_block_reasons` includes `lease_expired`) and withdraws member forwarding while keeping the control channel up. Operators and acceptance harnesses (`AT29`, `AT13`) configure this ceiling through `GET`/`PUT /api/v1/admin/fleet-config` rather than writing `fleet_config` in SQL (`D-065`). It does not alter any member-facing API or portal view.
- **Range `60`–`86400` and why the floor is `60` (`D-065`, `#176`, `#179`, `node/agent/sync.go`)**:
  `max_offline_lease_seconds` must be an integer in **`60`–`86400`** seconds (`1` minute to `24` hours). The read-only field `default_max_offline_lease_seconds` is always `86400` (`24` hours — the `§16.3` ceiling and migration seed, not a deployment recommendation; see [`calibration.md` §1.4](calibration.md)). The **`60` s floor** is a test-lab floor (`AT29` deadline faults) chosen so renewal still runs ahead of expiry: `fvpn-agent` renews its serving lease at the configured `RenewLeadSeconds` lead (`renewLead` in `node/agent/engine.go`), clamped to half the lease window and then to at least one second, plus jitter for ordinary populated leases (`node/agent/sync.go`). The lead defaults to `120 s` and `heartbeat_seconds` to `10 s`; the default lead is `30 s` on a `60 s` window before jitter. The Admin Portal warns when an operator enters a value below `900 s` (`15` minutes).
- **`GET` → strong `ETag` → `PUT` flow with `If-Match`, `Idempotency-Key`, and `reason` (`internal/nodes/httpwire/fleet_config.go`, `TestD065_FleetConfigHTTPReadWrite`, `TestD065_FleetConfigMissingRowUsesIssuerDefault`, `TestD065_FleetConfigReleaseWriterInterleaving`)**:
  1. **Read current config and `ETag` (`GET /api/v1/admin/fleet-config`):** Returns `200 OK` `FleetConfig` (`max_offline_lease_seconds`, `default_max_offline_lease_seconds: 86400`, `resource_version`, `updated_at`) and strong `ETag: "<resource_version>"`. If the singleton row (`fleet_config.id = 00000000-0000-0000-0000-000000000001`) is absent in an unseeded database, `GET` returns the issuer default (`max_offline_lease_seconds: 86400`, `default_max_offline_lease_seconds: 86400`, `resource_version: "0"`, `updated_at: "1970-01-01T00:00:00Z"`, `ETag: "0"`) without writing (`TestD065_FleetConfigMissingRowUsesIssuerDefault`).
  2. **Update (`PUT /api/v1/admin/fleet-config`):** Supply the quoted strong `If-Match: "<resource_version>"` header, a UUID `Idempotency-Key`, `X-CSRF-Token`, `Origin`, and JSON body `{"max_offline_lease_seconds": <60..86400>, "reason": "<1..500 chars>"}` (`reason` is trimmed and required). Inside the shared HTTP request transaction, `UpdateFleetConfig` ensures the singleton exists (`INSERT ... resource_version = 0 ON CONFLICT DO NOTHING`, so `If-Match: "0"` inserts the missing row and advances to version `"1"`), locks the singleton row (`SELECT ... FOR UPDATE`, serializing with `fleetupdate.CreateBatch` and release-support writers without touching `generation` or release-support columns, `TestD065_FleetConfigReleaseWriterInterleaving`), checks `If-Match`, updates `max_offline_lease_seconds`, `resource_version = resource_version + 1`, and `updated_at = clock_timestamp()`, records the `fleet_config.update` audit event, completes the idempotency record (`ResourceType: "fleet_config"`, `ResponseStatus: 200`, `OperationID: nil`), and returns synchronous **`200 OK`** `FleetConfig` with the new strong `ETag` (creating zero `operations` or `outbox_events` rows).

  `[Verified on dev/test stack]`
  ```bash
  # 1. Read the current FleetConfig and capture the strong ETag ("<resource_version>")
  ETAG=$(curl -fsSI "https://vpn.example.com:8443/api/v1/admin/fleet-config" \
    -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
    | awk -F': ' 'tolower($1)=="etag"{gsub(/\r|"/,"",$2); print $2}')

  # 2. Update max_offline_lease_seconds with If-Match, Idempotency-Key, and a reason
  curl -fsS -X PUT "https://vpn.example.com:8443/api/v1/admin/fleet-config" \
    -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
    -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
    -H "Origin: https://vpn.example.com" \
    -H "If-Match: \"${ETAG}\"" \
    -H "Idempotency-Key: $(uuidgen)" \
    -H "Content-Type: application/json" \
    -d '{
      "max_offline_lease_seconds": 3600,
      "reason": "Tighten offline serving lease ceiling to 1 hour for maintenance window"
    }'
  ```
- **HTTP error outcomes (`428` / `412` / `409` / `422`, `internal/nodes/httpwire/fleet_config.go`, `TestD065_FleetConfigHTTPReadWrite`)**:
  - **`428 PRECONDITION_REQUIRED`**: Missing `If-Match` header (`"If-Match header is required."`).
  - **`412 RESOURCE_VERSION_CONFLICT`**: Stale `If-Match` ETag; the error envelope includes `details.current_resource_version` with the current decimal-string `resource_version`.
  - **`409 IDEMPOTENCY_CONFLICT`**: Reusing an `Idempotency-Key` with a different request payload (`max_offline_lease_seconds` or `reason`). Replaying the same `Idempotency-Key` with the identical payload (`replayFleetConfig`) returns `200 OK` with the original `FleetConfig` body and `ETag` reconstructed from the immutable `audit_events.after_diff` row keyed by the command reservation UUID `idempotency_requests.id` (the plaintext `Idempotency-Key` is never stored), even after subsequent writes have advanced `fleet_config`.
  - **`422 VALIDATION_FAILED`**: `max_offline_lease_seconds` outside `60..86400` (e.g., `59` or `86401`), empty or `> 500`-character `reason`, unknown JSON fields, or weak/malformed `If-Match` (`W/"..."`). (`400 MALFORMED_REQUEST` is returned if `Idempotency-Key` is missing or invalid; `403 FORBIDDEN` for a member session or missing/invalid CSRF token.)
- **Audit event `fleet_config.update` with both snapshots (`internal/nodes/httpwire/fleet_config.go`, `TestD065_FleetConfigHTTPReadWrite`)**:
  Every accepted `PUT /api/v1/admin/fleet-config` (including an accepted same-value write) appends one immutable `audit_events` row in the same transaction with `action = "fleet_config.update"`, `actor_role = "admin"`, `resource = "fleet_config:00000000-0000-0000-0000-000000000001"`, `operation_id = null`, `result = "succeeded"`, `before = {"max_offline_lease_seconds": <before>}`, and `after = {"max_offline_lease_seconds": <after>, "resource_version": "<ver>", "updated_at": "<rfc3339>", "reason": "<reason>"}`. Because idempotent replay reconstructs the original `200 OK` snapshot from this audit row, keep `audit_days` retention at least as long as `idempotency_seconds` (`180` days vs. `7` days default).
- **Lease timing (`TestD065_AT29_FleetConfigOnlyChangesNewLeases`, `internal/nodes/httpwire/fleet_config_integration_test.go`, [`docs/nodes/README.md`](../nodes/README.md))**:
  Updating `max_offline_lease_seconds` does **not** rewrite or revoke already-issued signed leases (`serving_leases`): existing leases retain their signed `max_offline_seconds`, `expires_at`, and Ed25519 signature, and a replay of an existing renewal (the same `renewal_request_id`, or the same `Idempotency-Key`) returns its stored envelope without a freshness check. While `usage_ledger_state.mode` is `frozen` or `reconciling`, a replay whose stored envelope still has member grants is refused with `DEPENDENCY_UNAVAILABLE` (HTTP 503) and `usage ledger recovery in progress` (`#541`); an envelope with no members is still returned as stored. A missing ledger row, a failed read or an unknown mode fails earlier with `usage ledger state unavailable`. The next lease issuance or renewal (`POST /api/v1/agent/lease-renewals`) reads `fleet_config.max_offline_lease_seconds` inside the issuance transaction and copies the new window into the newly signed `ServingLeaseEnvelope`.

---

## 4. Running an Update Batch, Health Attestation, and Handling `needs_attention` & `unconfirmed` (`§13`, `D-053`, `docs/updates/central-lifecycle.md`, `docs/updates/node-updater.md`, `docs/updates/node-health-attestation.md`)

### 4.1 Registering a Release and Updating `release_support` (`§13.3`, `§13.4`)

Before registration check the worker’s `release storage` result for
each distinct origin in `release_origins`. Only safe host names appear. An empty explicit port uses port 443. For an international host the worker displays the ASCII form and sends the request using the configured host. One `HEAD` of the root within
`fetch_seconds` checks public address resolution, TLS and reachability.
Check the individual files separately. If verification fails, sign again
under a new release ID.

In **Releases & Updates**, inspect **Registered releases** for version,
sequence, fleet default, supported architectures, signature, approval,
continued use, compatibility and registration time before updating.
Choose **Load more releases** if the list is incomplete. A `202` accepts
the request for verification. Wait for the portal to report the outcome
and check the refreshed list before using the release.

1. Build and sign the release (`amd64` + `arm64`) using `fvpn-release` and upload artifacts to `https://releases.example.com/<release_id>/` (see [`deploy.md` §8](deploy.md)).
2. Register the signed manifest envelope via `POST /api/v1/admin/releases` (`ReleaseRegisterRequest`):
   `[Verified on dev/test stack]`
   ```bash
   curl -fsS -X POST "https://vpn.example.com:8443/api/v1/admin/releases" \
     -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
     -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
     -H "Origin: https://vpn.example.com" \
     -H "Idempotency-Key: $(uuidgen)" \
     -H "Content-Type: application/json" \
     -d "{
       \"manifest_url\": \"https://releases.example.com/${RELEASE_ID}/manifest.envelope.json\",
       \"manifest\": $(cat dist/manifest.envelope.json)
     }"
   ```
3. Create and activate a `release_support` policy revision (`POST /api/v1/admin/policies` -> `POST /api/v1/admin/policies/{definition_id}/activate`) that includes `${RELEASE_ID}` in both `approved_release_ids` and `minimum_serving_version.serving_release_ids` (`approved_release_ids` must be a subset of `serving_release_ids`, and `revoked_release_ids` must be disjoint from both, `AT27`).

### 4.2 Creating an `all_nodes` Update Batch (`POST /api/v1/admin/update-batches`)

In v1, fleet updates use `scope: "all_nodes"` and `set_fleet_default: true` (`§13.4`, `§13.10.1`), guarded by `expected_generation` (the current `fleet_config.generation` decimal string; mismatch returns `409 STATE_CONFLICT`).

The portal supplies `expected_generation` from the fleet it read. If the
list is incomplete, choose **Load more nodes** before relying on the
count or concluding that no update is running. Review the node count
and enter **Reason for this update**. Offline, unpublished
and enrolling nodes are included. Revoked and retired nodes are excluded.
The update preserves identity, publication settings and member usage.
If the reply is lost, retry on the same page with the same release and
reason to reuse the original generation and request key. Changing either
the release or the reason starts a new command.

`[Verified on dev/test stack]`
```bash
curl -fsS -X POST "https://vpn.example.com:8443/api/v1/admin/update-batches" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
  -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
  -H "Origin: https://vpn.example.com" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d "{
    \"release_id\": \"${RELEASE_ID}\",
    \"scope\": \"all_nodes\",
    \"set_fleet_default\": true,
    \"expected_generation\": \"${FLEET_GENERATION}\",
    \"reason\": \"Roll out release 2026.10.1 to all active nodes\"
  }"
```

### 4.3 Node Update Execution, `D-053` Health Attestation, and Rollback (`node/updater`, `docs/updates/node-updater.md`, `docs/updates/node-health-attestation.md`)

<a id="f30-01"></a>

**F30-01 at the #468 cutoff — closed.** In devstack 35's acceptance run
**8a436a87**, the candidate's boot recovery waited for its parent's
`update.lock`, then cleared, and the candidate served members; `lease-expiry`
passed afterward. Closure is credited to updater 24 **#446**, agent-core 49
**#454** and updater 25 **#463**. While the parent holds the live lock,
recovery is deferred and retried on later Steps as one tracked child. Central
can see `applying` with `recovery_required` and issue a zero-grant lease during
this interval. Terminal recovery failures stay fail-closed.

That run's `fvpn-updater run` met **no lock contention**: it exited 0 with no
`update lock wait` record, so its first acquisition succeeded. **D-158's wait was not exercised in that run**; devstack 36 records it below. No merged change is credited
with avoiding devstack 34's earlier collision; no date is promised for later
work. See the [cut's evidence](follow-up-45.md).

**Devstack 36 (#476), run c17589fa:** `update-good` exits 0 after a **446 ms** wait; its entire output is the single record quoted from the [dated run analysis](../e2e/runs/2026-11-04/followup36/analysis.md): `{"time":"2026-11-04T14:45:49.495505375Z","level":"INFO","msg":"update lock wait","command":"run","waited_ms":446,"acquired":true,"budget_ms":10000}`. Lock samples show the running agent holding `update.lock` within this wait. This is the first devstack run to record D-158's wait. **Stale-then-live contention is unobserved.** `update-bad` exits 1 with `HASH_MISMATCH: artifact` and no wait record; `lease-expiry` passes. This first run with agent-core 51, updater 26 and D-162 together credits no change to any one of them; F30-01 stays closed.

**Updater exit statuses (D-034g, D-155):** `0` means the command completed without an operation error; it does not authorize member forwarding. `1` means another failure, including stale-holder details `lock boot id`, `lock pid`, `lock process` and `lock start time`. `2` means only `ErrMembersBlocked`, and takes precedence if an error also matches busy. `3` (`ExitBusy`) means `UPDATE_BUSY` with detail exactly `lock`: recovery has not completed and can be retried after the live holder releases the lock. `64` means usage or flag error. `run`, `recover`, `apply`, `seed` and configured `flush` can return `3`; read-only `status` takes no update lock and returns `0` on a successful read or `1` on failure. Live busy stderr remains `fvpn-updater: updater: UPDATE_BUSY: lock`.

For `recover -agent`, exit `4` (`ExitAgentPending`) means the lock was acquired and an open transaction needs an independent updater. On 3 or 4 the agent blocks forwarding, supplies meter and health evidence and retries. On 4 it also requests a nonblocking start of `fvpn-updater.service` at most once a minute. If systemd refuses, forwarding stays blocked until independent recovery finishes. If an older updater rejects `-agent` with 64, the agent uses its built-in locked check.

Under D-158, `fvpn-updater run`, `seed`, `apply` and standalone `flush` poll every 20 ms, return exit 1 with the final stale-holder detail after five consecutive stale answers, reset that count on every live answer (including empty or unreadable metadata), and return exit 3 on the first live answer at or past the 10-second budget measured from the first attempt, never before that budget; stale answers can extend the wait nominally about 100 ms past it, filesystem work and scheduling can add elapsed time, and `recover` and standalone `Retain` keep their prompt five-attempt window.

The one `update lock wait` record requires a first-attempt `ErrBusy`, including a later cancellation; a non-busy first error and cancellation before any attempt write none.

Source: [updater 26, Requests item 1 (frozen)](../../tests/handover/testdata/history/follow-up-46/docs_updates_node-followup26-2026-11-04.md.txt).

<a id="d156-release-rule"></a>

**D-156 release rule (#454): ship the agent and watchdog together.**
The pending-adoption receipt keeps the predecessor's original heartbeat age
and kernel deadline without claiming serving. A stalled successor remains
bounded by the old staleness limit or the kernel deadline. An older watchdog
with a newer agent withdraws a node early during a same-boot restart, which
is the conservative side. r22 M-3's protection remains in place.

<a id="r28-h-1"></a>

**r28 H-1 / Isolation F20-01 — fixed on main by #447.**
The tunnel probe and local work now use a context independent of the control
request budget, so hanging control requests do not spend the probe's allowance.
Isolation 21 #452 supplies live evidence: its short whole-node expiry passes
D-140 and qualifies under D-142. Spec **§16.3 and §17.1** still require
serving until the lease deadline while the other conditions hold. The original
F20-01 run stays failed; this result does not supply r28 M-1's separate
member-expiry live coverage. See the [current review disposition](../reviews/README.md#follow-up-44-dispositions).

<a id="at02-closed-recovery"></a>

**Known behaviour at #481 — AT02 deny-all after a closed recovery.**
Agent-core 50's change is merged in **#461 under D-157**: after a verified
closed recovery, the node renews as soon as central accepts its clean report,
at most once per recovery. The opportunity is consumed on dispatch; D-067
continues otherwise, including after an empty answer. Members 22 **#467** run
**3eb3960d** measured **one early renewal**, 67.8 ms after the closed recovery,
then a one-member lease and verified serving Apply. The **deny-all interval
was 205 ms with 8 losses**, down from members 21's historical **4.968 s and
241 losses**. Exact central readiness timing was not retained. The measurement
answers this finding; it is no zero-loss availability promise. Members 23 **#473** run
**6a25221b** adds **one early renewal**, 63.9 ms after the closed recovery,
and a **179 ms deny-all with 7 losses** before verified serving. D-157 is
in both runs; no timing change is credited to a merge. Members 24 **#481** run **dee8492f** records “producer `9879ce69-34b6-4fa6-9165-cb4619bc9fde`: closed Apply **540**, renewal request **545**, populated generation-14 lease `4b88acc1-5ff1-4618-9f40-6f1a4f06064c`, serving Apply **546**”, where “The renewal starts **66.406460 ms** after closed Apply ends; exactly one request and zero baseline writes lie before serving” and “The deny-all interval after closed Apply is **187.308830 ms / seven losses**; Apply plus wait is **304.961112 ms / 13 losses**”.

<a id="tcp-reload-guard"></a>

**Known behaviour — TCP retransmission across reload guards (#462).**

A TCP segment crossing one reload's member guard can be dropped and wait for retransmission (about 200 ms in the measured lab); a retry can hit a later reload's guard, so the guard's sub-100 ms duration is not a TCP read-latency bound.

When `fvpn-updater` executes a signed `UpdateIntent`:
1. **Preflight & Verification (`AT23`–`AT25`, `AT27`)**:
   - Acquires `/var/lib/vpn-node/update.lock` (`UPDATE_BUSY` if held), checks `now < authorization_expires_at` (`AUTHORIZATION_EXPIRED` if expired), verifies `release_id` is in `serving_release_ids` and not in `revoked_release_ids` (`MINIMUM_VERSION_VIOLATION` / `RELEASE_REVOKED`), checks disk headroom (`free >= size_bytes + installed_size_bytes + required_free_bytes`, adding the signed `RequiredFreeBytes` without an enforced 512 MiB floor; staging separately needs `size_bytes`), downloads the manifest and archive from an HTTPS origin matching `release_origins`, verifies Ed25519 signatures and SHA-256 digests (`HASH_MISMATCH` on tamper), and checks schema compatibility.
2. **Switch & `D-053` Challenge-Response Health Attestation**:
   - Atomically switches `/opt/vpn-node/current` to `releases/<target_release_id>`, writes `/var/lib/vpn-node/update-journal/health-challenge.json` with a random 64-hex `nonce`, `release_id`, `issued_at`, and `expires_at` (`HealthChallengeTTL = 45s`), and restarts `fvpn-agent`.
   - Polls `/var/lib/vpn-node/update-journal/health-attest.json` every `250ms` for up to `30s` (`HealthAttestWait = 30s`) with `maxCheckAttempts = 8` bounding entries into the transaction check step, not periodic retries. There is no configurable updater check interval; failed health begins rollback immediately.
   - All five `UpdateHealth` checks (`processes`, `identity_and_state`, `internet_only`, `dns_policy`, `tunnel_probe`) must report `"passed"`. The attestation must match the live challenge, release, transaction, node, incarnation and boot IDs, its nonce and validity window; observed agent and NetBird versions must match the manifest components. See [health attestation](../updates/node-health-attestation.md) for the exact file contract.
3. **Automatic Rollback & Fail-Closed Latch (`AT26`, `UPD03`–`UPD05`)**:
   - If health attestation fails, `fvpn-updater` rolls `/opt/vpn-node/current` back to `last_good_release_id` (`maxRollbackAttempts = 3` bounds entries into the transaction rollback step; there is no configurable rollback interval) **only** if `last_good_release_id` is still in `serving_release_ids`, not in `revoked_release_ids`, and passes its own fresh `D-053` challenge-response health attestation (`status: "rolled_back"`, exit code `1`).
   - If no valid rollback target exists or rollback health attestation fails, `fvpn-updater` writes `/var/lib/vpn-node/update-journal/forwarding.blocked`, forces the fail-closed `inet fvpn` baseline (blocking all member forwarding while keeping control/SSH up), and records `status: "failed"`, `recovery_required: true`, `error_code: "ROLLBACK_FAILED"` (exit code `2`).

**Bounded synthetic probes (`§13.9`, `D-063`, `D-064`, `#142`, `#144`, `#150`, `#154`, `#156`, `#162`, `#168`, `#170`, `#171`, `#192`, `docs/updates/node-updater.md`, `docs/updates/node-health-attestation.md`, `node/updater/probe.go`, `node/updater/probe_addresses.go`, `node/updater/retain.go`, `docs/node/README.md`, `docs/poc/G2-netlab.md`):**
- **Reading the result.** For an issued probe, the dedicated peer must send traffic through the live exception in both directions. Both `probe_up` and `probe_down` must increase while member counters stay unchanged. The updater checks the measured deltas again at its final decision. A claimed pass without that evidence can leave `probe_traversal_missing` in `txn_events`. Only the allowed TCP or UDP sockets and their established replies count. Resolver DNS and related ICMP cannot satisfy this check. Without a configured probe, `overlay_up` or `overlay_partial` confirms only overlay liveness and the answer omits `traversal`. Check [version compatibility and rollback diagnostics](../updates/node-health-attestation.md#what-traversal-proves) before updating.
- If the read budget expires between samples, the agent rechecks the caller, issuance deadline, challenge, quarantine state and update lock. If all still permit the probe, it keeps the last completed comparison’s reason, `probe_no_traffic` or `probe_one_way`. A read that runs over budget, caller cancellation, an expired issuance or challenge, or a budget that ends before the first comparison gives `probe_timeout`. The candidate fails in all these cases.
- **Updater `probe_peer` configuration, per-issuance address validation, and `probe_omitted` evidence (`#142`, `#154`, `#156`, `#168`, `#171`, `#192`, `node/updater/probe.go`, `node/updater/probe_addresses.go`, `node/updater/host.go`, `node/updater/retain.go`, `node/enforce/prefixes.go`, `docs/updates/node-health-attestation.md`):** `/etc/vpn-node/updater.json` accepts an optional `probe_peer` object (`peer_id` nonblank up to 128 bytes with no ASCII control characters, `source_v4` one IPv4 `/32` prefix, `destinations` `1..4` public IPv4 `/32` destination objects with `addr_v4`, `proto` `"tcp"` or `"udp"`, and `port` `1..65535`, and optional `resolver_dns`) plus optional `agent_config` (default `/etc/vpn-node/agent.json`, regular file `<= 1 MiB` verified via `os.Lstat`, `O_NOFOLLOW|O_NONBLOCK`, `fstat` regular check, and `os.SameFile` so symlinks, FIFOs, and replaced files fail closed as `agent_config_unavailable`; resolver credentials never opened). `probe_peer` is validated at `LoadConfig`, `Config.Engine()`, and every `issueChallenge` (`Engine.challengeProbe`) against:
  1. `enforce.SpecDeniedV4()` (`#156`): every IANA IPv4 Special-Purpose Address Registry block with `Globally Reachable != True` plus multicast `224.0.0.0/4` (`0.0.0.0/8`, `10.0.0.0/8`, `100.64.0.0/10`, `127.0.0.0/8`, `169.254.0.0/16` and `169.254.169.254/32`, `172.16.0.0/12`, `192.0.0.0/24`, `192.0.2.0/24`, `192.88.99.0/24` RFC 7526 6to4 relay anycast, `192.168.0.0/16`, `198.18.0.0/15`, `198.51.100.0/24`, `203.0.113.0/24`, `224.0.0.0/4`, `240.0.0.0/4`, `255.255.255.255/32`; globally reachable `192.31.196.0/24`, `192.52.193.0/24`, and `192.175.48.0/24` are allowed);
  2. the host's live IPv4 global-unicast interface addresses (`net.InterfaceAddrs`, refusing an empty filtered global-unicast IPv4 list with `node_addresses_unavailable` in `#168`, and refusing any matching host IPv4 address as `source_v4` or destination; other private/CGNAT `/32` overlay addresses remain valid as `source_v4`); and
  3. the resolved/literal addresses of `control_url` (from `agent_config`) and updater `result_url` (when set), plus `dns.resolvers[].dns_addr` and `dns.resolvers[].admin_url` hosts (refused as destinations regardless of `resolver_dns` or port), sharing a `2s` DNS lookup deadline.
  Config load and `Config.Engine()` fail closed with `updater: invalid probe_peer` (and malformed JSON fails with `updater: invalid config JSON` without echoing values, `SEC02`). If an input becomes unavailable or forbidden at challenge issuance (`#168`, `#171`, `#192`), `Engine.issueChallenge` logs `"health challenge probe omitted"` once per fixed `probeRefusal` class per `Engine` (`malformed`, `denied_destination`, `node_source`, `node_destination`, `control_destination`, `resolver_destination`, `agent_config_unavailable`, `node_addresses_unavailable`, `control_addresses_unavailable`, or `resolver_addresses_unavailable`), writes `probe_omitted {peer_id, reason}` into `health-challenge.json` (mutually exclusive with `probe`, included in `Same`), commits `probe_omission/<txn_id>/<nonce>` in SQLite `meta` and `txn_events.detail` (`Journal.ProbeOmissions`) before publishing the challenge (under `#192`, `probe_omission/<txn_id>/<nonce>` rows in `meta` are pruned with their transaction via `cleanTxnNotes` on seal and `Retain` for terminal `txns`, while the append-only `txn_events` `probe_omitted` event stays), and includes `probe_omitted` in local `health_attest` diagnostics (`fvpn-updater status`). On the agent (`#171`), a live matching challenge carrying `probe_omitted` sets `ObservationReport.checks[name=tunnel_probe].detail` to `"probe_omitted: <reason>"` (without peer ID or address, retained across sidecar removal/consumption until a later probe or omission challenge), leaves `tunnel_probe` `not_run` and `data_health` `unknown` with forwarding closed, and answers `health-attest.json` with the existing accepted reason token `"probe refused"`. **One-time compatibility boundary (`#168`):** because `healthattest.ReadChallenge` uses `DisallowUnknownFields`, agent binaries built before `#168` reject an omission-bearing challenge and fail closed; release notes and update rollout plans must account for this boundary when updating across `#168`. With `probe_peer` absent, none of these inputs is read (in `deploy/devstack` `#170`, `FVPN_E2E_PROBE=1` provisions a dedicated `probe-client` peer and read-only `probe-watch` observer on UDP `:4443`, passing `update-good` with `probe_omission_count = 0` and `probe_traversal_verified = true`).
- **Agent amended `D-064` probe exception and durable issuance (`#150`, `#162`, `docs/node/README.md`, `node/agent/probeexc.go`, `node/agent/plane.go`, `node/agent/attest.go`):** Under amended `D-064` (`#162`), the `§13.9` probe exception is installed **only** while another process holds `/var/lib/vpn-node/update.lock` (`nodelock.TryAcquire` returns `nodelock.ErrBusy`; `updateLockHeld` never waits for or keeps the lock) and a live `health-challenge.json` names this process and matches `Same`. Both installation and removal use `ApplyBaselineModel` (`BaselineModel`): a serving node withdraws member forwarding (`e.withdraw`) before installing the probe exception on the baseline model (zero member bindings), and cleanup re-applies the bare baseline (`bare.Probe = nil`). Both `installProbeException` and `answerHealth` validate the challenge window (`issued_at < now < expires_at`, `>= 1s` left, window `<= 300s`) using `trustedNow`. Any node-local destination (`datapath.snat` or any discovered `host_v4` address) on any port and every `enforce.SpecDeniedV4()` destination (including `192.88.99.0/24`) are refused by `challengeProbe` before dry-render, along with member peer IDs, non-`/32` sources, and current member binding collisions. Before touching the kernel, `installProbeException` records durable `probe_issuance` (`{nonce, hash, issued_at, deadline_ns, spent, cleared}`, where `hash` is the canonical JSON challenge SHA-256 digest without storing the destination list, `SEC02`) in `agentstore` (`Meta` / `SetMeta`). That first write spends the attempt. Even an interrupted issuance cannot resume after a restart. Installation and measurement reserve time for removal within the original deadline. Only a newer challenge with a different nonce can run. A failed baseline restore clears `baselineOK`. A failed write of the cleared state clears `storageOK`. Either failure leaves forwarding off and the probe result is `probe_clear_failed`. `probe_up` and `probe_down` counters are excluded from member usage, and `fvpn-watchdog` never installs a probe exception.
- **Troubleshooting `PROBE_UNBOUNDED` and probe DNS carve-out (`#144`, `#156`, `docs/poc/G2-netlab.md`, `node/enforce/verify.go`):** In `node/enforce`, the `@probe_v4` and `@probe_dst_v4` sets fail closed (`PROBE_UNBOUNDED` / `ReasonProbeUnbounded`) on prefixes wider than `/32`, `nft -j` prefix or port-range objects, over-long lifetimes (`max(timeout, expires) > 300s` or `expires` exceeding the model's remaining window plus `1s` slack), `> 4` destinations (`ProbeMaxDestinations = 4`), or any overlap with a member binding's `AllowedV4`. When `ResolverDNS` is enabled on the probe (`#156`, `verifyProbe`, `verifyResolverSet`), `VerifyBaseline` and `VerifyServing` require the probe DNS carve-out to be at most one TCP and one UDP accept rule from `saddr @probe_v4` to `daddr @resolver_v4` port 53 (`iif` member ingress, `oif` uplink) with `@resolver_v4` matching the exact configured resolver IPv4 addresses; any wider probe rule fails closed with `ISOLATION_POLICY_INVALID`. Inspect `/etc/vpn-node/updater.json:probe_peer`, `/etc/vpn-node/updater.json:agent_config`, the active `health-challenge.json`, and the `inet fvpn` `probe_v4` / `probe_dst_v4` sets; see [`docs/poc/G2-netlab.md`](../poc/G2-netlab.md) for the enforcement rules and proof cases.

**Installer → updater hand-off (D-080 / D-089; #253, #258, #269):** `fvpn-node-install upgrade` stages `update-staging/pending-release.json`; the updater consumes it on its next `run` or `fvpn-updater apply --pending`. The retained signed envelope travels as `manifest_path` plus `request_id`. `boot_id` comes from `/proc/sys/kernel/random/boot_id`; a missing `desired-state.json` is no work (fresh node exit `0`, no forwarding block).

Operator sequence: **install → verified seeded baseline → staged upgrade → journaled apply → local result → central acceptance**. `fvpn-updater seed --config --manifest --tree` (#269) verifies the signed archive from staged `update-staging/<sha>.tar.zst` or the signed artifact URL, compares tree hashes with the live release, and commits seed evidence atomically and idempotently. `status` shows the seeded baseline. A seeded baseline is not a health pass; a local apply is not central acceptance. The installer probes seed support and records the result in `install/baseline.json` / `check --json`; an older updater records `not seeded (updater without seed)` (the #258 measurement).

On matching pushes and pull requests, the Installer workflow runs lint, library tests and builds for linux/amd64 and linux/arm64. Starting the workflow by hand also runs the `lab` job on a hosted `ubuntu-24.04` runner. It runs `make -f mk/installer.mk installer-test` with systemd as PID 1 in privileged containers.

The suite checks bootstrap, dependency and token refusals, install and repair, rollback, re-enrollment on the same node with retained usage, removal with and without purge, and first boot on two clones. It compares WireGuard probe interface names and indexes before and after installation attempts. Upgrade cases cover seed, downgrade refusal, journaled apply, result reporting and a stopped probe. When the updater refuses to seed the same release, the suite checks that the installed release, the updater’s recorded baseline and the node identity are unchanged, the previous install journal is kept under a new name and seeding succeeds on retry. It replays an interrupted rollback and checks real systemd output to confirm cancellation of a stalled NetBird start.

The [boot tests](../../tests/installer/boot_test.go) queue the packaged units under real systemd with delayed network and agent startup. They interrupt `switched` and `rolling_back`, then check the journal, running binaries, health evidence and forwarding block. With the timer stopped, a separate test interrupts `checking` and checks that the agent requests an independent updater run.

**Historical record.** The checkpoint failure and test counts below refer to the earlier installer run. See the [later checkpoint and upgrade evidence](../node/install-followup5-2026-10-31.md) for the subsequent local run.

Revision 13 defines `UpdateResultSource` as `[central, installer]` (default `central`). An installer-applied result uses `source: installer`, a node-minted job id and only a published release; it is never a batch result. Central acceptance is merged in fleet-update follow-up 10 (#273, D-089 / D-097). The release must be verified, approved, supported, non-revoked and trusted under the existing eligibility check; for an unknown release central answers `404` and the updater retains durable retries; `409` is terminal for an ineligible release. Immutable receipts live in `installer_update_results` (migration 00191 with Down). Exact replay returns the stored ACK, conflicting evidence returns `409 ACK_CONFLICT`, and verified success updates the node version without completing a central job or batch. `NodeUpdateSummary` projects the current incarnation’s latest installer result with `source: installer`, `batch_id: null`; a current central job wins. #277 fixes keyed HTTP replay by normalized node identity; enrollment also returns `next: /api/v1/agent/desired-state`. The full installer hand-off is still **not end-to-end**: the required journaled upgrade fails before switch at the absent meter checkpoint.

Historical follow-up 15 cutoff; current dispositions are in [follow-up 19](follow-up-19.md).

Both updater units have removed `refresh-boot-id` and no longer make `/etc/vpn-node` writable. Historically, the installer follow-up 2 systemd container lifecycle gate did not run because the shared host exhausted `fs.inotify.max_user_instances=128`. Installer follow-up 3 (#279) now verifies install, offline seed and firstboot with real daemons. The NetBird daemon owns `/run/fvpn-netbird/netbird.sock`; the shared runtime survives consumer restarts. The required `TestD089_RealSeedThenJournaledUpgrade` remains **red**: missing `state/meter.checkpoint` produces `CHECKPOINT_FAILED` at `final_sample`, null health and a rolled-back result even though the updater exits 0. The privileged suite is 9 pass / 1 required fail. Agent-core follow-up 24 owns the meter checkpoint; candidate release identity/health also needs integration. The offline suite uses a TEST ONLY NetBird `up` adapter, so real registration and AT07 reruns remain required. See [installer follow-up 3](../node/install-followup3-2026-10-31.md) and the [updates F9-01…F9-05 requests](../e2e/at/updates/history/follow-up-9/requests.md).


### 4.4 Monitoring Targets, Observation Authority, and Handling `needs_attention` & `unconfirmed` (`GET /api/v1/admin/update-batches/{batch_id}`, `D-068`, `#140`, `#150`, `#189`, `docs/updates/central-lifecycle.md`, `internal/fleetupdate/serving.go`, `internal/fleetupdate/progress.go`)

**Overview** and **Releases & Updates** find the batch named by eligible
nodes, choosing the newest by creation time if several are named. When
none is named the updates page says so. If a read fails, retry it. The
overview count stays unknown. On a node, **Open update batch** follows
that node’s job. Check the version, generation and state. Until the batch
can be read, use its ID.

**Update batch progress** names the release, initiator, reason, restart
choice, start and last change times and batch ID. Filter one state at a
time. For example, append `?target_state=failed` to
`GET /api/v1/admin/update-batches/{batch_id}`. The filter matches the
reported state exactly. Counts still cover the batch. Use the same filter
with each cursor. Unknown states return `422 VALIDATION_FAILED`.

Use **Retry this node's update** with a reason on the node page for one
retryable failure. **Retry failed nodes** on the batch retries eligible
failures. The panel explains when none qualify. If the failed-target
search ends early, control decides whether a retry can proceed. Track the
new attempt through its reported result.

`GET /api/v1/admin/update-batches/{batch_id}` embeds a cursor-paginated `targets` list (`?cursor=...&limit=...`; `targets_url` points to the same endpoint, `Contract Facts`). Operators see `unconfirmed` and `needs_attention` on each `UpdateTarget` in `GET /api/v1/admin/update-batches/{batch_id}` (`internal/fleetupdate/progress.go`) and as status badges on `/admin/updates` ([`apps/portal/src/pages/admin/AdminFleetUpdatesPage.tsx`](../../apps/portal/src/pages/admin/AdminFleetUpdatesPage.tsx), `§13.10`):

| Flag / State | Meaning | What Clears It / Operator Action |
|---|---|---|
| **`unconfirmed: true`** | Central lacks an agreeing authenticated observation for this job's exact `job_id`, `generation`, and `incarnation_id` (or the job has not been issued, or the latest matching heartbeat reported `current_release_id` / `last_good_release_id` values that disagree with the accepted result on `nodes`). | Cleared (`unconfirmed: false`) when an authenticated `POST /api/v1/agent/observations` arrives for the same `incarnation_id` carrying both the exact `update.job_id` and `update.generation` of the job and `current_release_id` / `last_good_release_id` values that match `nodes`. Compare `last_result_at`, `last_observed_at`, and the node's `update` object; flushing a result alone does not clear `unconfirmed`. |
| **`needs_attention: true`** | Failed, rolled-back or blocked job; stored attention flag (including applying/checking beyond configured `nodes.json:stuck_seconds`); or `already_current` inconsistent with the observed release. | Inspect target `error_code`, `stage`, `recovery_required`, `previous_release_id`, `health`, `candidate_health`, and local `fvpn-updater status`. Fix the underlying cause before calling `POST /api/v1/admin/update-batches/{batch_id}/retry`. |

**Observation authority rules (`D-068`), null-only heartbeat seeding, current-job attribution, and `update_observation.unexpected_release` (`#140`, `#150`, `#155`, `#167`, `#189`, `docs/updates/central-lifecycle.md`, `internal/fleetupdate/serving.go`, `node/agent/observe.go`):**
1. **Recorded release advances only through an accepted update result, and pre-result heartbeat seeding is null-only (`D-068`, `#140`, `#155`, `#167`, `#189`, `Service.observeTx`, `auditUnexpectedRelease`):** A node's recorded `nodes.current_release_id` advances **only** through an accepted `UpdateResult` (`SubmitResultTx`). Pre-result heartbeat seeding and `update_observation.unexpected_release` audits bind to the node's current job (`effectiveJob := jobID`, falling back to `n.job` only for the legacy sequence adapter when `jobID == nil`, `#167`, `#189`). Before the current incarnation has any accepted result (`update_results` row with `ack->>'accepted' = 'true'`), a heartbeat seeds `nodes.current_release_id` **only when `nodes.current_release_id` is `NULL`** (a fresh incarnation with no recorded release, `#189`), the reported `last_good_release_id` agrees with the recorded `nodes.last_good_release_id` (`null` agreeing with `null`, `#167`), and `current_release_id` is either a release already recorded in `nodes.last_good_release_id` or the current job's issued target (`targetRelease`, eligible **only** when the reported job is the node's current non-superseded job `equalID(effectiveJob, n.job)`, its `execution_incarnation_id` matches the authenticated incarnation, and its `NodeUpdateIntent` has been issued `j.issued != nil`, `#167`, `#189` — preventing a pre-intent or post-reinstall heartbeat from overwriting `nodes.current_release_id` or poisoning `attempt_release_id` in `update_jobs.observed_evidence`). If `nodes.current_release_id` is already non-null (for example, carried across a guarded reinstall under the same `node_id` or after initial seeding) or `last_good_release_id` disagrees, heartbeats never overwrite `nodes.current_release_id` or `nodes.last_good_release_id` (`#167`, `#189`). Heartbeats never establish `nodes.last_good_release_id` (only accepted results do), and `fleet_node_state.recovery_required` is derived from the recorded `last_good_release_id`, never an unverified heartbeat claim. Once at least one accepted result exists for the incarnation, only accepted results change `nodes.current_release_id`, `nodes.last_good_release_id`, and `fleet_node_state.recovery_required` (a heartbeat can raise `recovery_required` if the recorded `last_good_release_id` is in `revoked_release_ids`, never clear it).
2. **Superseded-attempt heartbeats do not move the batch read model (`D-068`, `#189`):** A generation-bearing heartbeat is attributed only to the node's current, non-superseded job (`update.job_id == fleet_node_state.current_job_id`; `equalID(effectiveJob, n.job)`). Heartbeats carrying a superseded attempt's `job_id` (including after a same-generation batch retry creates a new `update_jobs` row at the same generation) do not move the batch read model (`last_observed_at`, `unconfirmed`, or `observed_update_generation` / `last_update_generation`), do not seed `nodes.current_release_id`, and do not emit `update_observation.unexpected_release` audits.
3. **How to read `update_observation.unexpected_release` (`#155`, `#167`, `#189`):** Before the incarnation's first accepted result, any other release reported in `current_release_id` or `last_good_release_id` on a heartbeat for the node's current job (`effectiveJob == n.job`) is ignored for the version columns, withholds confirmation (`unconfirmed = true`), and appends at most one D-029 audit event `update_observation.unexpected_release` (`actor_role: node`, `actor_id: <node_uuid>`, `resource: node:<node_uuid>`, `result: failed`, `after: {"job_id", "release_id"}` bound to `effectiveJob`, `#167`, `#189`) per distinct `(job_id, release_id)` under the fleet lock. Because a fresh node incarnation starts with `nodes.current_release_id = NULL` and `nodes.last_good_release_id = NULL` (its boot release is centrally recorded only by its first accepted update result), a pre-apply heartbeat from a fresh node under its first job reports its boot release (`!= targetRelease`), which produces **one `update_observation.unexpected_release` audit for that boot release and job**—this single audit for a fresh node under its first job is expected, not a fault. By contrast, an `update_observation.unexpected_release` audit naming an unapproved/unexpected release or appearing on a node whose version columns were already recorded warrants inspecting `/opt/vpn-node/current`, `/etc/vpn-node/agent.json:release_id`, and `journal.db`.
4. **Disagreeing heartbeat withholds confirmation:** If a heartbeat for the current job's `job_id` and `generation` reports a `current_release_id` or `last_good_release_id` that differs from the accepted values on `nodes` (or an untargeted pre-result release), central keeps the recorded values on `nodes`, leaves `last_update_generation` behind the job's generation, and keeps `UpdateTarget.unconfirmed = true` until an agreeing heartbeat arrives.
5. **Jobless reports record arrival only:** An observation report without both `update.job_id` and `update.generation` updates `last_observed_at` only; the numeric generation high-water mark (`last_update_generation`) and serving release are unchanged. `ObserveReportTx` validates `update.state` and `update.stage` against the generated contract enums in the domain before writing or confirming anything.
6. **Node-side release provenance (`#150`, `docs/node/README.md`, `node/agent/observe.go`):** On the node, `ObservationReport.current_release_id` defaults to the running binary's configured `release_id`; `journal.db` pointers override `current_release_id` only when the journal snapshot has a valid nonzero `job_id` at `locally_succeeded` or `rolled_back`.

### 4.5 Reading a Rolled-Back Update, Target Evidence, and Result Rejections (`D-062`, `#136`, `#140`, `#147`, `#149`, `#192`)

1. **Target and Portal evidence (`#136`, `#147`, `internal/fleetupdate/progress.go`, `docs/updates/central-lifecycle.md`):** On `GET /api/v1/admin/update-batches/{batch_id}`, the central target mapper populates `previous_release_id`, `health`, and `candidate_health` on each `UpdateTarget` from the latest attempt's latest current accepted receipt (`ack.accepted = true` and `accepted_as_history = false`) and sets them to explicit JSON `null` when no current accepted receipt exists (`candidate_health` is populated only when the accepted result state is `rolled_back` and is `null` otherwise; history-only and rejected receipts never overwrite them). For `rolled_back`, `current_release_id` names the restored release, `previous_release_id` names the failed candidate, `health` describes the restored release, `candidate_health` describes the failed candidate (`null` if rollback began before candidate checks), and `error_code` retains the candidate failure. On `/admin/updates` ([`apps/portal/src/pages/admin/AdminFleetUpdatesPage.tsx`](../../apps/portal/src/pages/admin/AdminFleetUpdatesPage.tsx), [`docs/portal/OPERATIONS.md`](../portal/OPERATIONS.md)), admins see the restored health, failed candidate health, and candidate release on a rolled-back target, and an explicit "not yet reported" state for a target without a receipt. An empty manifest `rollback.allowed_release_ids` adds no restriction, while a nonempty list must include the restored release; serving, trust, revocation, and schema checks still apply.
2. **Local journal inspection (`node/updater`):** On the node, read the journal without starting an update:
   ```bash
   /opt/vpn-node/current/fvpn-updater status -config /etc/vpn-node/updater.json
   ```
   JSON is the default. Add `-text` for the same snapshot in words.
   For example, `fvpn-updater status -config missing.json` reports
   `fvpn-updater: cannot use the configuration at missing.json: there is no file there.`
   If the command cannot start, check the named file, missing settings,
   value type, ranges, origins, `probe_peer` and `result_url`. A bad trust
   bundle, certificate pair or CA names the setting and file. For an
   unreadable journal check the path, file type, schema and updater version.
   Alternatively use `status -journal /var/lib/vpn-node/update-journal/journal.db` (file, not directory; do not combine with `-config`). Inspect `candidate_health`, `candidate_health_json`, `health`, `journal_stage`, `recovery_required`, `last_result_state` and `last_rejection`. The snapshot is local durable evidence, not central completion. Restoration of a healthy binary alone does not prove member forwarding resumed; recheck publication, lease and serving checks.
3. **Result validation, failed-result cause, rollback recovery without stored health (`#192`), and conflict bounds (`#140`, `#192`, `internal/fleetupdate/results.go`, `node/updater/engine.go`, `docs/updates/node-updater.md`):** Every `failed` result requires a non-null `error_code` regardless of stage (omitting the required `error_code` property returns `422 VALIDATION_FAILED` before the result transaction, without a receipt; an otherwise valid, job-bound `failed` result with `error_code: null` returns `422 VALIDATION_FAILED` with a rejection receipt; either rejection leaves the job and target projection as they were). A valid pre-health failure (`claim` through `start`) can carry `health: null` with a non-null `error_code`. Acceptance changes the job to `failed` with `needs_attention: true` only when the job is nonterminal and its state can advance to the reported state. A result can be accepted as history; an older nonterminal job may still advance its own ledger, but historical acceptance does not update the current node observation. On the node, `toRecovery` adds `blankHealth` only when no health was passed in, the error stage is `api.UpdateStageRollback`, and `txnHasHealth` finds no stored transaction health. `blankHealth` sets `processes`, `internet_only`, `dns_policy` and `tunnel_probe` to `failed`; `identity_and_state` comes from `checkPersistent(view)` and can be `passed`. `api.UpdateHealth` contains these five statuses and has no detail field. An existing health profile is retained; a pre-health recovery such as `migrate` does not receive this rollback fallback. For conflicting replays (`409 ACK_CONFLICT` when a known `result_id` arrives with different payload bytes), central writes the `update_result_conflicts` row and the `update_result.conflict` audit event once per `(result_id, conflicting_hash)` in a single transaction; replaying an already-recorded conflicting hash returns `409 ACK_CONFLICT` with no new row or audit ([central lifecycle](../updates/central-lifecycle.md#terminal-evidence-and-receipts-d-062)). Do not rewrite journal payloads or result IDs manually.
4. **Updater delivery states:** The updater retains 409 as `conflict` and other permanent 4xx (except 429) as `rejected`, stops resending those rows, and allows later results through. `last_rejection` contains bounded HTTP/API/local codes. Transport failures, 5xx and 429 remain pending; 429 honors `Retry-After` across restarts. After correcting connectivity, `fvpn-updater flush -config /etc/vpn-node/updater.json` can send pending results; successful flush alone does not mean every result was accepted.
5. **Recovery latch:** If `recovery_required` is true or rollback fails, retain the fail-closed latch and follow [node recovery](../updates/node-updater.md); investigate locally or revoke and re-enroll if recovery cannot restore a supported release. Do not remove the latch to claim success.

**Direct terminal result and acceptance evidence (`#129`, `#135`, `#149`, `#158`, `#177`, `#186`, `#204`, `#212`, [`docs/updates/central-lifecycle.md`](../updates/central-lifecycle.md)):** Central accepts a validated current-job terminal result (`succeeded`, `failed`, or `rolled_back`) directly from `queued` without requiring an earlier `applying` or `checking` receipt. The [updates follow-up 4 acceptance record](../e2e/at/updates/history/follow-up-4/README.md) passes `AT23`–`AT27`, the [updates follow-up 5 record (`#158`)](../e2e/at/updates/history/follow-up-5/summary.md) ([pre-result seeding](../e2e/at/updates/history/follow-up-5/pre-result.md), [probe issuance](../e2e/at/updates/history/follow-up-5/probe-issuance.md)) passes `AT23`, `AT25`, and `AT26`, the [updates follow-up 6 record (`#177`)](../e2e/at/updates/history/follow-up-6/summary.md) passes `AT26` (`rolled_back` with revision 7 `previous_release_id`, `health`, and `candidate_health` evidence) with `AT23` and `AT25` blocked on `F5-02` and `AT24` and `AT27` blocked on `F6-02`, and resolves `F5-01` (fresh pre-result case `c` emits one bounded `update_observation.unexpected_release` audit and keeps null columns under `#167`'s `last_good_release_id` agreement rule), the [updates follow-up 7 record (`#186`)](../e2e/at/updates/history/follow-up-7/summary.md) ([requests](../e2e/at/updates/history/follow-up-7/requests.md)) passes fresh `AT24`, `AT26`, and `AT27` and resolves `F6-02` while `AT23` and `AT25` keep their follow-up 6 blocked records, and [updates follow-up 8 (`#212`, previously reported run `d50da75fd14fc72c`)](../e2e/at/updates/history/follow-up-8/summary.md) (the archive lists a different run) on a fresh `#204` stack (`w4-updates` / `42000`, after devstack follow-up 13 `#204` exported `Stack.ProbePeer`, `Stack.ProbeWatchContainer`, and `Stack.WaitForProbeDatagram`, resolving `F5-02`) passes all five **`AT23`**, **`AT24`**, **`AT25`**, **`AT26`**, and **`AT27`** in one live run (`AT23` and `AT25` verify live `probe-client` -> `node` -> `probe-watch` traversal with `probe_omission_count = 0`; `AT24` and `AT27` are governed by `D-068` `#189` and the **incarnation-wide accepted-result authority rule** in [`docs/updates/central-lifecycle.md`](../updates/central-lifecycle.md), `F6-02`: once any `UpdateResult` is accepted for an incarnation, heartbeats cannot seed `nodes.current_release_id` or emit `update_observation.unexpected_release` audits on subsequent jobs for that incarnation, so pre-result seeding on a later batch requires a fresh node incarnation and product behavior is not weakened). Physical `arm64` execution remains recorded as a real-hardware item (`§9`).

Retrying failed/rolled-back targets in a batch (`UpdateBatchRetryRequest`) `[Verified on dev/test stack]`:
```bash
curl -fsS -X POST "https://vpn.example.com:8443/api/v1/admin/update-batches/${BATCH_ID}/retry" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
  -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
  -H "Origin: https://vpn.example.com" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d "{
    \"target_ids\": [\"${TARGET_ID}\"],
    \"reason\": \"Disk space cleared on node; retry attempt\"
  }"
```

---

## 5. Threat Feeds, Resolver Document Publication, and `dns.feed.refresh_failed` Runbook (`§12`, `D-054`, `D-056`, `D-058c`, `D-058d`, `D-061`, `docs/dns/PUBLISH.md`, `docs/dns/FEEDS.md`, `docs/node/README.md`)

### 5.1 How Threat Feeds and Resolver Documents Are Published and Delivered

In **Web & DNS Policy**, use **Check a domain against the active DNS profile**.
The check uses the rule set revisions and feeds that profile references.
An unreadable revision leaves the result unknown. After publishing a rule
set, activate a profile revision that references it and check each node’s
applied state.

Distinguish **No refresh status reported yet**
from **No verified copy yet**. The former leaves failure counts unknown.
Check the source, license, approval period and last refresh. A policy with
no active revision still needs activation. The worker’s `-check-connections`
fetches each active source once using `feed_max_removal_percent` from
`dns_config_file` without storing the result. The `threat feed <feed_code>`
line shows the result without the URL. Failed refreshes leave the last
good list in place. A profile with no good copy for a required feed waits.

Threat-feed `attribution: null` (or omission) is accepted. A non-null blank or whitespace-only note is rejected in source validation, policy validation (`/payload/attribution`, `schema_invalid`) and before worker fetch; null does not bypass source URL, host, port or size checks. See [contract conventions](../contracts/README.md) and `internal/dnspolicy/sources.go`.

1. **Threat-Feed Refresh (`dns.feed.refresh`, `00181_dns_feed_contents.sql`, `00182_dns_feed_review.sql`, `D-054`)**:
   - Activating a `threat_feed` policy revision enqueues `dns.feed.refresh` in `outbox_events` and requires both `desired_state_compile` and `dns_feed_refresh` steps (`observed_refs.dns_feed_content`) on the `policy.activate` operation (`00182_dns_feed_review.sql`).
   - `fvpn-worker` fetches `source_url` over HTTPS (`NewSourceHTTPClient` with SSRF protection rejecting loopback, RFC1918, CGNAT `100.64.0.0/10`, link-local, multicast, ULA, and documentation literals, and refusing redirects), verifies the exact SHA-256 against the revision's pinned `content_sha256` on bootstrap, normalizes domains via IDNA, enforces the removal guard (`feed_max_removal_percent`, default `50%`) and addition cap (`MaxAdditionPercent = 100%`), and writes immutable entries to `dns_feed_contents` and status to `dns_feed_refresh_state` (fenced by `activation_generation` and `last_receipt`).
   - `GET /api/v1/admin/policies?type=threat_feed` exposes `PolicyDefinition.threat_feed_status` (`D-058c`) with `approved_content_sha256`, `last_good_content_sha256`, `rule_count`, `last_attempt_status` (`never`, `success`, `failed`), `consecutive_failures`, `next_due_at`, and bounded `last_error_code`.
2. **Resolver Document Compilation (`dns.publish`, `00180_dns_publish.sql`, `00182_dns_feed_review.sql`, `D-056`)**:
   - Activating a `dns_profile` requires both `desired_state_compile` and `dns_document` steps (`observed_refs.dns_document`). `fvpn-worker` compiles a deterministic canonical JSON `resolver_document` (`kind = "resolver_document"`, `schema_version = 1`), stores it in `dns_resolver_documents`, and advances `dns_publication_heads` (`dns_profile_feeds_eligible` ensures all referenced threat-feed revisions remain active and within `[valid_from, valid_until)`).
   - The desired-state compiler includes the eligible resolver reference before hashing/signing and records issuance in the same transaction. `node.resolver_documents.reconcile` delivers changed references for the one active fleet DNS profile to current registered nodes, including unpublished nodes, without another publication command. Its schedule is bounded by `min(nodes.json:reconcile_seconds, 60)` seconds, subject to dispatcher/dependency success, not an apply SLA. Equal references cause no generation/ETag churn; unavailable documents retain last-good, while ambiguous profiles or invalid documents fail closed ([node wiring](../nodes/WIRING.md)).
3. **Node Delivery, Verification & Local AdGuard Home Credentials (`node/agent/resolver.go`, `node/dns`, `D-056`, `D-061`, `docs/node/README.md`, `docs/nodes/WIRING.md`)**:
   - `GetResolverDocument` (`GET /api/v1/agent/resolver-documents/{document_id}`) authorizes the mTLS-authenticated node's current incarnation and current/previous desired-state generation via `RecordIssuedResolverDocumentTx` and streams the canonical RFC 8785 bytes (`ETag: "sha256:<hex>"`). See §5.1 below and [node wiring](../nodes/WIRING.md) for signed issuance and periodic reconciliation.
   - On the exit node (`D-061`, `#150`, `docs/node/README.md`, `node/agent/dnsconfig.go`), `agent.json` configures `dns.resolvers[]` (`1..8` host-local AdGuard Home targets with IP-literal `admin_url` and `dns_addr`) and `dns.resolver_credentials_file` (an absolute path to a regular JSON file `{"username","password"}` with mode `0600`, owned by `0:0`, and a single hard link `Nlink == 1`). A resolver may name its own `credentials_file` under the same rules (`#547`); the shared file is then required only for resolvers that omit it, and several resolvers may name one file. An agent built before `#547` rejects an `agent.json` whose resolver sets `credentials_file`, so upgrade the agent before adding it. `fvpn-agent run` loads every named credentials file at startup and re-reads them on `SIGHUP` without stopping; wrong file mode, non-root owner/group, or multiple hard links refuses the check (`FORBIDDEN`, detail `"Resolver credentials are not usable."`) without logging the secret or URL.
   - `fvpn-agent` verifies the exact byte length (`size_bytes`) and SHA-256 (`content_sha256`) before parsing, applies the policy to all configured AdGuard Home instances via `node/dns.Applier` (with automatic rollback on partial failure), and reports `ObservationReport.dns_policy_evidence` (`outcome`: `applied`, `failed`, `partial`, or `not_run`, plus `feeds[]` evidence). `dns_policy` is recorded as `applied` (`passed`) only when the applier's read-back `DocumentHash` (case-insensitive, trimmed) and decimal `PolicyGeneration` match the signed `ResolverDocumentRef`; any digest or generation mismatch reports `failed` / `VALIDATION_FAILED` (`#150`, `node/agent/resolver.go`).

The agent's `dns_policy` check passes only after the exact document ID and digest in the in-force desired state have been applied. A revoked/expired policy cannot be attested as passed from desired state alone; missing resolver application support reports `not_run` / `DEPENDENCY_UNAVAILABLE` (see [node runtime](../node/README.md)).

**Redirecting AdGuard admin listener:** The node's resolver admin client refuses every HTTP redirect, including same-host port changes. An AdGuard admin origin behind an HTTP→HTTPS redirect makes policy apply fail with an error such as `HTTP 307 from GET /control/dns_info`. Configure `dns.resolvers[].admin_url` to the final permitted origin directly, with usable TLS trust if HTTPS, then restart the agent for the configuration change. Credential-only changes can use `SIGHUP`. The client omits the redirect location and credentials from errors; the agent exposes `failed` / `VALIDATION_FAILED` / `Resolver policy was not applied.` rather than the raw origin (`node/dns/client.go`, `node/agent/resolver.go`).

### 5.2 Troubleshooting `dns.feed.refresh_failed` (`docs/dns/FEEDS.md`)

When a threat-feed fetch fails (`fetch_failed`, `http_status`, `read_failed` -> `DEPENDENCY_UNAVAILABLE`; `content_mismatch` -> `HASH_MISMATCH`; `oversize`, `content_too_large` -> `PAYLOAD_TOO_LARGE`; `invalid_config`, `invalid_size`, `outside_validity`, `ssrf_refused`, `parse_error`, `zero_rules`, `delta_breach` -> `VALIDATION_FAILED`), `fvpn-worker` retains `last_good_content` in `dns_feed_refresh_state`, increments `consecutive_failures` and `fvpn_dns_feed_refresh_total`, and appends an `audit_events` row with `action = 'dns.feed.refresh_failed'`.

Inspect failed threat feeds and recent audit events:
```sql
SELECT r.feed_revision_id,
       r.last_good_content,
       r.last_error_code,
       r.consecutive_failures,
       r.last_attempt_at,
       r.last_success_at,
       r.next_attempt_at,
       c.content_sha256 AS retained_sha256,
       c.rule_count AS retained_rules
FROM dns_feed_refresh_state r
LEFT JOIN dns_feed_contents c
  ON c.feed_revision_id = r.feed_revision_id
 AND c.content_sha256 = r.last_good_content
WHERE r.consecutive_failures > 0
ORDER BY r.last_attempt_at DESC NULLS LAST;
```
- **`content_mismatch` (`HASH_MISMATCH`)**: Bootstrap bytes differ from the reviewed snapshot pin. Confirm the intended upstream version and approve + activate a new `threat_feed` revision with the reviewed `content_sha256`.
- **`delta_breach` (`VALIDATION_FAILED`)**: Upstream feed removed more than `feed_max_removal_percent` (default `50%`) of entries relative to either the previous last-good or the bootstrap snapshot, or added more than `MaxAdditionPercent` (`100%`) relative to the bootstrap snapshot. Verify whether the upstream list was truncated or materially replaced before approving a new revision.

---

## 6. Freezing, Recovering, and Adjusting the Usage Ledger (`§10.8`, `§10.9`, `§17.3`)

The `fvpn-usage-admin` CLI operates directly against PostgreSQL and the central signing vault (`/var/lib/fvpn/staging-authority/vault`) and records an append-only `audit_events` row for every mutation.

### 6.1 Freezing and Recovering the Usage Ledger (`freeze`, `begin-recovery`, `complete-recovery`)

`fvpn-usage-admin` reports database refusals with SQLSTATE and the next
action without exposing the database address. Check `fvpn_recovery` and
`fvpn-migrate grants` for `42501` or the primary for `25006`. After a lost connection,
repeat reads. If a commit may have succeeded, check `recovery-status`
for a freeze or recovery change and the worker hold after a freeze.
Even after a lock refusal, before retrying `hold-worker` or `release-worker`
check `held`, `reason`, `changed_by` and `updated_at` in `worker_hold`.
Have an authorized operator using `fvpn_worker` compare the owner and time
with `worker.hold` and `worker.release` in `audit_events`. Leave newer holds
in place. In [restore step 3.2](restore-drill.md#phase-3-rotate-ledger_epoch-and-start-central-services-173-steps-26),
confirm the hold belongs to this restore before replacing its reason
or releasing it. Before repeating
`rebuild-projection`, find the [queued event](../usage/WIRING.md#4-operator-cli--admin-operations-internalusagecmdfvpn-usage-admin) and run
`projection-rebuild-status --event-id` with its ID. Check `drill-down`
for the member and month before another `adjust`. A failed hold read may follow a successful
freeze. If a later wait fails, `rebuild-projection --wait` names the event
already queued.

Use this sequence whenever central PostgreSQL is restored from backup or when investigating a ledger anomaly (see [`restore-drill.md`](restore-drill.md) for full `AT30` details). After a restore, keep `fvpn-control` and `fvpn-worker` stopped through `freeze` and `begin-recovery`, start control alone, and start the worker only after the recorded withdrawals are re-applied ([restore steps 2.3 to 3.2](restore-drill.md#phase-3-rotate-ledger_epoch-and-start-central-services-173-steps-26)). While the ledger is not `normal`, the worker claims only its recovery types and publication withdrawals ([durable worker jobs](../control/WORKER.md#usage-ledger-recovery-mode)):

`[Verified on dev/test stack]`
```bash
# 1. Freeze ingestion (nodes receive retryable 503 DEPENDENCY_UNAVAILABLE and retain local SQLite events)
/usr/local/bin/fvpn-usage-admin --config /etc/fvpn/control.json \
  freeze \
  --actor "${ADMIN_ACTOR_UUID}" \
  --reason "Maintenance / ledger recovery"

# 2. Rotate ledger_epoch, recompute stream watermarks from committed rows, and enter reconciling mode
/usr/local/bin/fvpn-usage-admin --config /etc/fvpn/control.json \
  begin-recovery \
  --actor "${ADMIN_ACTOR_UUID}" \
  --reason "Reconcile streams after restore" \
  --restored-to "2026-10-29T18:02:00Z" \
  --affected-since "2026-10-01T00:00:00Z"

# 3. After nodes pull signed checkpoints and finish replay, return to normal mode
#    Refused with STATE_CONFLICT (nothing changed) unless the ledger is reconciling, no current
#    stream has a replay gap central has seen (waiting_for=replay), and the worker's billing and
#    member catch-up has finished (waiting_for=catch_up). --wait retries every 5 s and prints
#    each new reason on stderr; --skip-catch-up <reason> skips only the catch-up, audited.
#    The JSON result lists catch_up and dead_lettered_since_recovery (#551, #552, #553).
#    Since #592 it is also refused while a serving node has not reported, returned its lost
#    usage events or applied its newest desired state (waiting_for=nodes, see recovery-status),
#    and --wait waits for that too. For a node that is down or being replaced, name it with
#    --accept-waiting-node <node-uuid> (repeatable) and --accept-waiting-reason <text>: it
#    completes with that node still waiting, and the JSON result and the audit row list
#    accepted_waiting_nodes and the reason.
/usr/local/bin/fvpn-usage-admin --config /etc/fvpn/control.json \
  complete-recovery \
  --actor "${ADMIN_ACTOR_UUID}" \
  --wait 30m

# 4. After complete-recovery (D-076, D-077, D-081, #227, #238, #244): list devices fenced as
#    authorization-unconfirmed via GET /api/v1/admin/devices?authorization_unconfirmed=true
#    (listAdminDevices, correlated with audit action device.authorization.external_withdrawal
#    and worker log "device authorization unconfirmed during ledger restore") and re-authorize
#    explicitly via POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize
#    (authorizeMemberDevice, 202 member.device_authorize) where the member is entitled;
#    see §7.1 below and restore-drill.md Phase 5.2 / Phase 6.3.
```

- **Reading the ledger mode on the worker (#660)**: on a running worker, `fvpn_worker_usage_ledger_mode{mode}` on `127.0.0.1:9092/metrics` reads `frozen` after step 1, `reconciling` after step 2 and `normal` again after step 3, and `fvpn_worker_usage_ledger_mode_seconds` restarts from `0` at each of them, also at a repeated freeze. Every worker exports the same values. The [walkthrough's Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units) alerts when the ledger stays out of `normal` mode for a day.

- **Inspecting a node's local SQLite usage ledger (`fvpn-agent usage snapshot`, `#225`, `#232`) and `ObservationReport.usage` / `NodeDetail.usage_outbox` (`SECOPS-19`, `#226`, `#232`, `#238`, `#243`, `db/migrations/00189_node_incarnation_usage_outbox.sql`)**:
  When a node's usage watermark in `usage_checkpoints` lags central or before/after an installer re-run (`AT06`, `ENR-05`), run `/opt/vpn-node/current/fvpn-agent usage snapshot -config /etc/vpn-node/agent-run.json [-json]` (`#225`, `#232`, [`docs/node/usage-store.md`](../node/usage-store.md), [`docs/node/usage-upload.md`](../node/usage-upload.md)) on the node to read `state_dir/usage.db` (`mode=ro`, `query_only`, `1 s` `SnapshotBusyTimeout`, no update lock; see §3.1 for all fields, exit codes `0`/`1`/`2`/`3`/`4`/`5`/`64`, the `ApplyACK` single-transaction non-torn invariant, the `#232` pure-read rule that `gate_stopped` is evaluated only by `meter.Health` -> `EvaluateGate` on the run loop, and the `#232` rule that `ledger_epoch` stays `null` / `none` until a verified recovery checkpoint `ApplyCheckpoint` is accepted even when `central_acked_through > 0`). Central also stores each heartbeat's live `ObservationReport.usage` (`UsageOutboxStatus`, `#226`, `SECOPS-19`: `last_durable_event_seq`, `central_acked_through`, `blocked_seq`, `unacked_event_count`, `unacked_payload_bytes`, `oldest_unacked_at`, `acked_archive_bytes`, `ledger_epoch`, `meter_epoch_id`) inside `node_observations.report_payload` and, on `main` (`#238`, `#243`, migration `db/migrations/00189_node_incarnation_usage_outbox.sql`), projects **`NodeDetail.usage_outbox`** (`UsageOutboxStatus` fields + `observed_at`) on `GET /api/v1/admin/nodes/{node_id}` participating in the strong node `ETag` (`"<resource_version>"`, `304 Not Modified` on `If-None-Match`; see §2.3 and §3.3 item 6).
**Historical follow-up 10 measurement — AT30 passed again (#265), run `0e8ff9a4-4fa1-4154-ae35-847a5be4d985` (`0e8ff9a4`), product `d9e28f8`, on the shared development host:** pre-replay database RPO **95.507504 s**, post-replay service usage RPO **0 s**, protocol RTO **93.532554563 s**, total outage RTO **106.868537734 s**. These are shared-host measurements, not production objectives. Historical #242 and #221 measurements remain separately dated below. SECOPS-16/17 closed against #240 (`past_due` admitted only while `paid` stays true); SECOPS-20 closed against #241 (D-079); SECOPS-18/19 revalidated, SECOPS-05 retained, D-077 proved through HTTP. SECOPS-21 stays open. AT29/AT31 were deferred to devstack follow-up 15 exports; those exports do not by themselves promote the full AT cases. Source: [AT30 Follow-up 10 archive](../e2e/at/secops/history/follow-up-10/AT30.md) and [exact JSON](../e2e/at/secops/history/follow-up-10/restore-reconcile.json). Security-ops follow-up 11 (#274) archived all 104 files byte-identical under D-098; its live AT29 / AT31 / AT30 runs were not executed. D-103 assigns the existing `fvpn-w4-secops-*` namespace to follow-up 12.

Portal follow-up 16 (#255) supplies `/admin/devices` with authorization-unconfirmed, status and member filters, filter-bound cursors, a confirmed Re-authorize action, a neutral receipt for an existing operation, and a separate paginated read-back until the grant is visible. The node detail also has the usage-outbox block. Operators may use the portal page or the API above; a 202 receipt alone is not a completed grant.

- **Post-restore desired-state generation floor (`SECOPS-21`, `#245`)**:
  **SECOPS-21 remains open. Symptom:** security-ops follow-up 10 (#265) saw first post-restore offer generation `11` while the node retained `14`, despite #245's floor over `nodes.desired_config_generation`, `nodes.applied_config_generation` and stored desired-state history. Older offers raise `ErrStaleGeneration`. **Rule (D-095, #270):** stop control/worker, restore T0, and freeze-ingest before starting either service on the restored database. The compiler holds the first post-restore compile until a fresh observation from the current incarnation arrives after `usage_ledger_state.mode` left `normal`. The observable hold is `pending fresh observation after restore` (retryable `503 DEPENDENCY_UNAVAILABLE`, node drift `desired_state_restore_observation`, operation step `fresh_observation`). **Verification:** after a fresh applied `14` report, require first new offer `15`, node acceptance without `ErrStaleGeneration`, then a separate applied ACK and converged `config_generation.desired` / `config_generation.applied`. Completing recovery alone must not release the hold. D-099 is fixed at the HTTP layer in wire-nodes follow-up 29 (#277). `CompileTx` always proposes `max(desired, applied, stored)+1`; cache reuse is allowed for the cached generation or its ordinary one-step proposal only when no higher applied/stored generation exists and no restore observation is outstanding. Policies follow-up 8 (#286) promotes `TestAT30_D095_HTTPRestoreCacheProbe`: the exact 503 hold precedes offer `15` above retained `14`; the pre-#277 negative control fails with `304 / generation 11`. The fixture ACKs are simulated. Do not close SECOPS-21 from the compiler tests alone. Live closure requires the first delivered offer, a matching node-local accepted envelope/ETag, successful application and a separate real applied ACK; absence of a stale-generation log is insufficient. See the [HTTP fix note](../nodes/2026-10-31-secops-21-handover.md) and [live closure checklist](../policies/2026-10-31-secops-21-handover.md).

### 6.2 Inspecting Member Usage Breakdown & Recording Adjustments (`drill-down`, `adjust`)

Each upload and download adjustment must be between `-9007199254740991`
and `9007199254740991` bytes. An out-of-range value stops the command
before any write. If the commit reply is lost, check `drill-down` for the
member and month before adjusting again. For a worker hold or rebuild,
follow the [read-back steps](../usage/WIRING.md#4-operator-cli--admin-operations-internalusagecmdfvpn-usage-admin)
before taking further action.

Raw `usage_events` and `usage_samples` are immutable (`F-02`). If a member requires a usage credit or correction, record an explicit signed adjustment in `usage_adjustments` (`§10.9`):

`[Verified on dev/test stack]`
```bash
# Inspect member total, watermarks, per-node and per-device breakdown for a UTC month
/usr/local/bin/fvpn-usage-admin --config /etc/fvpn/control.json \
  drill-down \
  --member-id "${MEMBER_ID}" \
  --period "2026-10"

# Record a signed byte delta (negative values credit/reduce counted usage; floored at 0 on read)
/usr/local/bin/fvpn-usage-admin --config /etc/fvpn/control.json \
  adjust \
  --member-id "${MEMBER_ID}" \
  --period "2026-10" \
  --upload-bytes -1073741824 \
  --download-bytes -5368709120 \
  --actor "${ADMIN_ACTOR_UUID}" \
  --reason "Support ticket #1042: credit during node maintenance window"
```

---

## 7. Suspending Members, Managing Grants, and FUP Overrides (`§5.1`, `§9.3`, `§11`, `§14.5`)

### 7.1 Suspending and Reactivating a Member (`PATCH /api/v1/admin/members/{member_id}`)

In **Members**, search by name, email address or member ID. Search reads
across pages within the selected state. Control filters by effective
entitlement before limiting each page. Narrow the filter if the search
stops early. The list and member page show the applied fair-use tier.
**No tier applied** covers shadow mode or a first evaluation still pending.
**Normal** is tier 0. Higher tiers appear as **Adjusted, tier {index}**.

Check **Access and service dates** for the plan, grace end, cancellation
and last access calculation. Review the month’s total and completeness.
Under **Payment provider subscription** compare the provider status with
**Matches the provider**, **Not checked yet** or **Mismatch found**.
Check **Registered devices** for the affected devices. If the group list
on the member page is incomplete, enter the exact **Group code** and
choose **Find group**.

Choose **Suspend** or **Resume** on the row, or use
**Suspend or resume service** on the member page. Check who suspended service, when and why.
Only the applicable action appears. Give a reason. A later payment cannot
lift a suspension. Closed accounts show the close time and omit settings,
suspension and new grants. Existing grants can still be withdrawn.

Suspending a member (`"admin_suspended": true`) requests withdrawal of member forwarding across all exit nodes and withdraws access from all of the member's NetBird peers via an asynchronous `member.suspend` operation (`AT04`, `docs/members/README.md`). Payment webhooks never auto-unsuspend an admin-suspended member (`§9.3`).

`[Verified on dev/test stack]`
```bash
# Fetch current member ETag first via GET /api/v1/admin/members/${MEMBER_ID}
curl -fsS -X PATCH "https://vpn.example.com:8443/api/v1/admin/members/${MEMBER_ID}" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
  -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
  -H "Origin: https://vpn.example.com" \
  -H "If-Match: \"${ETAG}\"" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "admin_suspended": true,
    "suspension_reason": "Terms of service violation / abuse report"
  }'
```
To reactivate, send `"admin_suspended": false` and `"suspension_reason": ""` with the new `If-Match` ETag (`member.unsuspend` operation).

Plan downgrades keep the oldest authorizations (`authorized_at`, then device ID); excess devices become `pending` and are withdrawn. Loss of entitlement withdraws access; restoration readmits only previously authorized, non-revoked devices with verified mappings within the current quota. Removed exit groups trigger policy withdrawal on previously serving nodes too. Discovery saves verified connections for known devices before trying to admit new peers. A failed admission can be retried. Discovery records a device authorization denial only when the decision changes, including when the denial reason changes. Every explicit authorization attempt by an administrator is audited. This also applies to mapped peers that remain ineligible. **Do not read the absence of repeated denials as stalled discovery.** A successful admission clears the stored denial in the same transaction. `identity_binding.rejected` is separately deduplicated through `noteDiscoveryDecision`. A `device.authorize` denial uses the peer's existing device row when present, otherwise a known member; `fleet_config:00000000-0000-0000-0000-000000000001` (`fleet_config`) is the fallback when neither is known, never to an invented member. Likewise (`#205`, `#208`), operations are never marked `failed` because two worker goroutines handled the same member concurrently (`SyncDevice` and `SyncMember` use non-blocking `pg_try_advisory_lock` in namespace `120` and return `db.ErrLeaseLost` / `entitlement.ErrConflict` for retry without calling `failOperations`; see §2.1 above). See [members operations](../members/README.md#quota-withdrawals-and-finite-binding-history).

系統自動探索裝置時，只有在授權判定結果變更（包括拒絕原因變更）時，才會寫入拒絕授權的稽核紀錄。管理員每次主動嘗試授權，都會留下稽核紀錄。

- **`D-076`, `D-077`, and `D-081` — A Restored Older Device Authorization Never Re-Grants By Itself (`#227`, `#238`, `#242`, `#244`, `SECOPS-18`, `db/migrations/00188_device_authorization_fences.sql`, `internal/devices/worker.go`, `internal/devices/service.go`, `internal/members/httpadapter/handlers.go`, [`docs/members/README.md`](../members/README.md#restored-authorization-does-not-re-grant-d-076))**:
  After a ledger restore, `SyncDevice` fences any device whose authorization central cannot confirm (when `member_devices.status = 'authorized'`, `device_authorization_observations.observed_authorized = true`, and preflight `ObservePeer` reports the peer withdrawn from the expected paid group in NetBird, confirmed by a second `ObservePeer` in the same sync pass, with no newer `member.device_revoke` operation or `device.revoke` audit event): the peer stays withdrawn (`allow=false`, `Adapter.SetAuthorization` is called with that value and an empty group list), the member read-back (`GET /api/v1/member/devices`) shows `pending` and `MemberDevice.authorization_unconfirmed: true` (`#238`, `#244`, always emitted as a boolean on `main`, where `true` means fenced in `device_authorization_fences` and `false` otherwise; absent on a server that does not project the field yet), one audit `device.authorization.external_withdrawal` records successful creation of the protective fence, not an authorization denial (`resource = "member_device:<device_id>"`, `actor = system`, `result = "succeeded"`; `changes.after` contains `member_id`, `peer_id`, `observed_groups` and `reason: "external_withdrawal"`), the durable mark is a row in `device_authorization_fences` (`db/migrations/00188_device_authorization_fences.sql`, columns `device_id`, `fenced_at`, `observed_group_ids`, joined to `member_devices` on `id = device_id` for `member_id`, `peer_id`, and `status`, while the reason is recorded in the `device.authorization.external_withdrawal` audit event and the worker log line `device authorization unconfirmed during ledger restore`), and `fvpn_device_restore_fence_decisions_total` counts the decisions on the worker registry. Entitlement restoration does not clear a fence; only an explicit re-authorization (`AuthorizeDevice`, operation kind `member.device_authorize`, actor `system` or `admin`, new idempotency key) or a revoke does (`RevokeDevice` / `member.device_revoke`, through `deleteAuthorizationFence`). On `main` (`#238`, `#244`, `D-077`, `D-081`):
  1. **Discovering fenced devices (`GET /api/v1/admin/devices?authorization_unconfirmed=true`, `listAdminDevices`):** Returns the operator list of devices needing re-authorization after a restore, ordered by `(member_id, device_id)` with an opaque filter-bound keyset cursor (`400 MALFORMED_REQUEST` if reused across different filters) and optional `member_id` and `status` filters (`status=pending` includes fenced rows; `status=authorized` excludes fenced rows). Each `AdminDevice` carries `authorization_unconfirmed: true` and `authorization_unconfirmed_since` set to `device_authorization_fences.fenced_at` (`null` when not fenced). Operators can also correlate `GET /api/v1/admin/audit-events?resource_type=member_device&resource_id=<device_id>` (or `resource=member_device:<device_id>&action=device.authorization.external_withdrawal`, followed by `action=device.authorize` on re-grant) and the worker log line `device authorization unconfirmed during ledger restore` (fields `device_id`, `member_id`, `peer_id`, `ledger_mode`).
  2. **Re-authorizing a fenced device (`POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize`, `authorizeMemberDevice`):** Admin session + CSRF + new `Idempotency-Key` (no request body) is the only path that re-grants a fenced device and the ordinary admin authorization of a `pending` device. It deletes the `device_authorization_fences` row in the same transaction, writes a `device.authorize` audit event on `member_device:<device_id>`, enqueues `device.sync`, and returns `202 Accepted` with operation kind `member.device_authorize` (when a fenced device's underlying `member_devices.status` row is still `authorized`, `AuthorizeDevice` returns the device's existing `member.device_authorize` operation — confirm completion by checking `GET /api/v1/admin/devices` or `GET /api/v1/member/devices` for `status: authorized` and `authorization_unconfirmed: false` after the worker sync, not by expecting a new operation row). Error responses: `404 NOT_FOUND` when the device does not belong to `member_id`, `409 STATE_CONFLICT` when the device is `revoked`, and **`409 DEVICE_LIMIT_REACHED`** (`D-081`, corrected in `#247`: the shared `Conflict` response and `pkg/apierr` are authoritative) when authorizing a `pending` device would exceed the member's plan allowance.
  As stated in [`docs/members/README.md`](../members/README.md#restored-authorization-does-not-re-grant-d-076):
  > While `usage_ledger_state.mode` is `frozen` or `reconciling`, each device that `SyncDevice` newly fences is logged once as `device authorization unconfirmed during ledger restore` with `device_id`, `member_id`, `peer_id`, and `ledger_mode`, and counted in `fvpn_device_restore_fence_decisions_total` on the worker registry. Those device ids need an explicit re-authorization decision after `complete-recovery` if the member is still entitled.
  *(As [`docs/members/README.md`](../members/README.md#restored-authorization-does-not-re-grant-d-076) adds: "A restored `member_devices.status=authorized` row and `device_authorization_observations.observed_authorized=true` do not re-grant. The peer stays withdrawn until `AuthorizeDevice` (`member.device_authorize`, `system` or `admin`, new idempotency key) deletes `device_authorization_fences`. Do not delete that table in the restore transaction.")*

### 7.2 Issuing Finite Entitlement Grants (`POST /api/v1/admin/members/{member_id}/grants`)

Choose **Give access** on the member row or **Give access for a limited time**
on the member page. Supply a UTC end time and reason. If the member
has no plan, both forms require **Plan revision for this grant**. Use
**Load more plans** if needed. The API example below assumes an existing
plan. Otherwise supply `plan_revision_id` too. A grant for a
suspended member counts only after resumption while the grant is valid.

Manual entitlement grants (`GrantCreateRequest`) require a `source` (`admin_grant`, `compensation`, `trial`, or `migration`), a `reason`, and a finite `[valid_from, valid_until)` interval bounded by `members.json:grant_max_seconds` (`F-05` rejects unbounded grants):

`[Verified on dev/test stack]`
```bash
curl -fsS -X POST "https://vpn.example.com:8443/api/v1/admin/members/${MEMBER_ID}/grants" \
  -H "Cookie: __Host-fvpn-admin=${ADMIN_SESSION}" \
  -H "X-CSRF-Token: ${ADMIN_CSRF_TOKEN}" \
  -H "Origin: https://vpn.example.com" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "source": "admin_grant",
    "valid_from": "2026-10-29T00:00:00Z",
    "valid_until": "2026-11-05T00:00:00Z",
    "reason": "7-day courtesy access while billing issue is resolved"
  }'
```
*(Grant creation returns `202 Accepted` with a `member.grant` operation on `entitlement_grant:<grant_id>`. Revision 14 adds `POST /api/v1/admin/members/{member_id}/grants/{grant_id}/revoke` with `ReasonRequest`, admin session + CSRF and `Idempotency-Key`; `202` carries `member.grant_revoke` and the same audit action. Devices it authorized move to pending within one heartbeat through D-050 / D-081. A missing/wrong-member grant returns `404 RESOURCE_NOT_FOUND`; a new command for an already revoked or expired grant returns `409 STATE_CONFLICT`; same-key replay returns the original operation. Wire-members follow-up 11 (#297) implements this route. D-117: all grants are finite (`valid_until` NOT NULL + `isfinite` since migration 00001); far-future grants can be withdrawn too. Worker `member.grant_revoked` joins the fence batch from #291. Finite expiry via `members.reconcile` remains separate. D-119: a finite grant's deadline means expiry; a plan change at a boundary is a billing-issued replacement grant, with no scheduled plan-change contract.)*

- **Fair-Use Enforcement Reach and `fair_use.applying` Convergence (`#222`, `§11.4`–`§11.8`, [`docs/policies/README.md`](../policies/README.md), [`docs/usage/README.md`](../usage/README.md), `internal/desiredstate/compiler.go`, `internal/usage/queries.go`)**:
  - **What triggers desired-state recompilation on serving exits:** The `policy.activated` payload identifies the policy kind in `type`. A `fair_use` or `plan` activation first schedules and flushes a Fair-Use sweep of active members, limited by the configured batch size. The evaluation job is `fup.evaluate`; `Engine.persistEvaluation` enqueues `fup.member_generation_changed` when the member generation advances. For `policy.activated` with `type = "fair_use"` and for `fup.member_generation_changed`, the policies worker passes the claimed event directly through `recompilePolicyEvent` to `Compiler.RecompileBatch` when a compiler is available. The compiler selects published registered exits carrying the affected members, including current envelopes that already name them; a fair-use activation selects that scope for all members.
  - **When `fair_use.applying` stays `true` and when it clears:** In the owning member's `GET /api/v1/member/usage` response, `fair_use` carries `api.FairUseStatus` from `GetMemberStatus` / `GetAdminMemberStatus` in `internal/fup/engine.go`. For enforce mode with a positive generation and an ack reader, the engine reads carrying-exit acknowledgments; `fair_use.applying` is `true` while `PendingNodes > 0`. It clears when no carrying exit remains pending, including when no published exit carries the member. Shadow mode reports `applying: false`. The admin-member detail route remains valid for member administration; it does not own this usage response.
  - **Carrying-exit acknowledgements and liveness:** In enforce mode with a positive member generation, an exit that has not acknowledged keeps `applying` `true`. An ACK requires the applied generation to reach the current envelope generation, the envelope's member rate-policy generation to reach the member generation, current node safety to be `passed`, an unfrozen current-incarnation mapping, and the latest stored observation to say `safety_status = 'passed'` and `control_status = 'online'`. The query checks neither that observation's age nor the node's current `control_status`. An acknowledged exit that later goes offline or stale stays counted as acknowledged while the other ACK conditions still hold; that liveness change alone does not make `applying` `true` again. `applying: false` does not show that every carrying exit is live now. Check the node's current `control_status`, `last_observed_at` and `last_seen_at` for liveness — "look at the node", not "look at the policy". A member with no published carrying exit reports `applying: false` regardless of the state of a `policy.activate` operation.
  - D-091 (#263): `fair_use.applying` counts ACKs only from current, safe carrying exits. Zero published carrying exits gives `applying=false` with summary `no published exit carries this member`. An exit whose node safety is not passed or whose current incarnation is frozen in `node_identity_endpoints.mapping_frozen` remains pending and cannot count as an ACK. The freeze flag is keyed by incarnation. The registered-node fallback reading `checks.applied_policy_refs` is deleted (r15 M-5). `pending desired-state compilation` applies only to a non-empty carrying set with no envelopes. Restore device review follows [the owner's Step 6](../usage/restore-runbook.md#step-6-review-devices-fenced-during-the-restore-d-076--d-077): list all fenced devices with pagination, review entitlement and central revocation, explicitly authorize eligible devices, then verify the worker result and read-back; never delete fences in the restore transaction.
  - **Plan activations (#590):** a `plan` activation (`policy.activated` with `type = "plan"`) runs the Fair-Use sweep and calls no compiler, and it needs none. Each entitlement keeps the plan revision it was computed from (`entitlements.plan_revision_id`), so activating a newer plan revision changes no exit's signed plan rate or exit groups; new checkouts use the newer revision. A member reaches it only when its entitlement is recomputed, and that `member.entitlement_changed` recompiles the exits that carry the member (`TestPlanActivationLeavesExitStateUnchanged`, `#222`).

### 7.3 Identity Continuity, Client Rotation and Duplicate Pre-Check (`D-052`, `#134`, `#137`, `#139`, `docs/control/AUTH.md`, `docs/members/README.md`)

One member is identified by canonical `(issuer, subject)`, independent of the portal client ID (`client_scope`). Both browser login (`internal/auth/store.go`) and NetBird identity discovery (`internal/devices/identity.go`) normalize issuers through `internal/members/issuer.Canonical` (`internal/members/issuer/issuer.go`):
- `issuer.Canonical` lowercases the `http`/`https` scheme and host, removes default ports (`:80` for `http`, `:443` for `https`), and trims only **literal** trailing slashes (`/`) from the escaped path while preserving percent-encoded trailing slashes (`%2F`, `%2f`) and other percent-encoded bytes as written (`#139`, `docs/members/README.md`).
- For an operator configuring `oidc_issuer` in `control.json`, `issuer.Validate` requires the configured string to equal its `issuer.Canonical` form at startup (no uppercase scheme/host, no default port, no literal trailing slash, no userinfo, query, or fragment). Because `%2F` is preserved, an issuer path ending in `%2F` is a distinct canonical issuer from the unencoded path; never rely on percent-encoded slashes collapsing onto an unencoded path.
- Control and worker must use the same shared issuer and public subjects.
- When an existing `(issuer, subject)` binding logs in after a portal `client_id` rotation (`#134`, `#137`), `PostgresStore.Login` (`internal/auth/store.go` `updateMemberBindingScope`) executes a single `UPDATE identity_bindings SET client_scope=$2, verified_at=clock_timestamp() WHERE id=$1` (enabled by the mutable-`client_scope` trigger in `db/migrations/00186_identity_bindings_client_scope_mutable.sql`) and appends one `identity_binding.proof_updated` audit event carrying the binding ID and fixed reason `client_scope_updated`. The old savepoint and `verified_at`-only fallback were removed in `#137`; subsequent logins from the rotated client see the stored `client_scope` and do not repeat `identity_binding.proof_updated`. It never creates a duplicate member or links accounts by email. See [auth](../control/AUTH.md) and [members](../members/README.md).

Before applying forward migrations to an existing deployment, run this read-only, count-only pre-check:

```sql
SELECT count(*) AS duplicate_identity_groups
FROM (
  SELECT issuer, subject
  FROM identity_bindings
  GROUP BY issuer, subject
  HAVING count(*) > 1
) AS conflicts;
```

The issuer/subject uniqueness migration locks and repeats this check; any duplicate group aborts it with SQLSTATE `23505` and only the group count. The pre-check does not replace the migration's locked check. If nonzero, stop the upgrade and have the identity owner investigate historical bindings and their dependent members, devices, grants and billing/audit history in an authorized private maintenance session. A duplicate login fails closed with `403 FORBIDDEN`. There is no merge tool or automatic merge by design: obtain a reviewed data-remediation plan from the member/control owners, preserve identity/history, then rerun the count and migrations after resolving the ambiguity. Do not delete arbitrary bindings, guess from email, bypass the unique constraint, or put raw subjects/issuers into tickets or logs.

The requested browser role now lives in `oidc_login_flows.role` (`admin` or `member`). The role migration backfills legacy verifier prefixes; the reader accepts that legacy format for one release so in-flight logins can complete. A requested admin role still requires the configured admin claim and MFA. Do not manually edit login-flow verifiers ([auth](../control/AUTH.md)).

Current limiter calibration (#252, D-083 / D-078): browser `10/s`, burst `30` **per authenticated session UUID** (the earlier “session” scope held the account id); admin list `read_rate` `30/s`, burst `60` per authenticated session UUID; ingress `20/s`, burst `60` per class and address. Login IPv6 `/64` keying and agent node-URN keying are unchanged. `GET /admin/operations` is not a collection in the contract; only `GET /api/v1/admin/operations/{operation_id}` exists. #233's `TestFollowup21_BrowserClassCalibration` remains the browser pattern proof; #252 adds `TestAT06_BrowserBucketsUseAuthenticatedSessionRows` and the r15 group-cap proofs.

### 7.4 Control Rate Limiters and Dedicated Operation Classes (`D-060`, `#141`, `#145`, `#152`, `#165`, `#169`, `#170`, `#174`, `#190`, `#203`, `#215`, `docs/control/README.md`, `docs/control/AUTH.md`, `internal/config/config.go`, `internal/config/proxies.go`, `internal/httpapi/middleware.go`, `internal/httpapi/jsondoc.go`)

- **Connection-address principal and `trusted_proxies` (`#141`, `#174`, `#190`, `internal/config/proxies.go`, `internal/httpapi/middleware.go`, `docs/control/README.md`, `docs/control/AUTH.md`):** Pre-authentication `ingress` (per class), `anonymous`, and browser `login` limiters key IPv4 (including IPv4-mapped IPv6) per `/32` address and IPv6 per canonical `/64` prefix so a single IPv6 `/64` allocation cannot mint a fresh bucket per `/128` and exhaust `max_rate_principals` (default `10000`). With `trusted_proxies` (`FVPN_TRUSTED_PROXIES`) empty (the default) or when the TCP peer (`r.RemoteAddr`) is outside the configured CIDRs, forwarding headers are ignored and the principal is the TCP peer. When the TCP peer belongs to a listed CIDR in `trusted_proxies` (validated by `config.ParseTrustedProxies`: each CIDR must be at least `/8` for IPv4 or `/32` for IPv6, rejecting `0.0.0.0/0`, `::/0`, shorter prefixes, and IPv4-mapped IPv6 CIDRs because `"trusting the world lets any peer choose its bucket"`), the public listener walks `X-Forwarded-For` from the right, skips trusted hops (entries that themselves match `trusted_proxies`), and uses the rightmost untrusted address (at most `64` entries examined; a missing header or a chain of only trusted hops keeps the TCP peer). Under `#190`'s parse rule, bracketed input (`[addr]` or `[addr]:port`) is never split by the unbracketed port helper; an unbracketed multi-colon string is parsed whole before a trailing port is removed; and eight hextets written with a zero-width `::` (`2001:db8:1::2:3:4:5:6`) are `2001:db8:1:2:3:4:5:6`, `/64` `2001:db8:1:2::/64`. Any TCP peer or chosen `X-Forwarded-For` entry that is not a parseable IPv4 or IPv6 address fails closed with HTTP `429 RATE_LIMITED` (`Retry-After`, counted on `limiter="address"`, never falling back to an entry further left and never inserted into the principal map). `X-Real-IP` and RFC 7239 `Forwarded` stay ignored even from a trusted peer; the agent mTLS listener never reads `X-Forwarded-For` (and mTLS `subject` keys, the login concurrency gate, access logs, and metric labels are unchanged).
- **Per-class limiter tables, separate `anonymous` class table, mTLS certificate-before-insert, bounded LRU eviction scanning, and concurrency metric (`#169`, `#190`, `#215`, `internal/httpapi/middleware.go`, `docs/control/README.md`, `docs/control/AUTH.md`):** Pre-authentication connection limiters are partitioned into per-class `ingress[class]` tables (`browser`, `read`, `agent`, `heartbeat`, `lease`, `usage`, `anonymous`), unauthenticated `anonymous` routes (`EnrollNode`, `ReceiveProviderWebhook`) use the dedicated `anonymousLim` table separate from the authenticated `subjects` table, and each table is independently capped at `max_rate_principals = 10000`. In each `anonymous` table (`ingress[anonymous]` and `anonymousLim`), one `/48` may hold at most `min(max_rate_principals/2, 64)` resident anonymous `/64` slots (`64` by default; integer division gives zero at `max_rate_principals=1`). At the cap, idle replacement is allowed only within the same group, never by evicting another group (#252). On the agent mTLS listener, no verified chain is `401 UNAUTHENTICATED` before the limiter; a verified leaf keys ingress by its `urn:fvpn:node:<uuid>` URI SAN (`node:<uuid>`), so every still-usable serial of a node shares one burst during renewal overlap, and `sha256(leaf.Raw)` is the key only for a verified leaf without that SAN (`gates[class]` is taken before `AuthenticateAgent`, and a failed authentication has spent the token). When the table is full, eviction walks from the tail to the first bucket idle at full tokens or idle for more than an hour, bounded by `max_rate_principals`; a table with no eligible bucket returns `429`. When the per-class concurrency gate (`gates[class]`, configurable `max_concurrent = 128` by default) is full, `httpapi.New` increments `fvpn_control_rate_limited_total{class, limiter="concurrency"}` before writing `429 RATE_LIMITED`.
- **Browser login vs. session buckets, `D-078`, and control follow-up 21 calibration (`D-060`, `D-078`, `#229`, `#233`, [`docs/control/AUTH.md`](../control/AUTH.md#browser-class-calibration), `internal/httpapi/middleware_browser_rate_test.go`, [`calibration.md` §1.8](calibration.md)):** `control.json:login_rate` defaults to `per_second: 1`, `burst: 40` per address/prefix key for `/api/v1/auth/login` and `/api/v1/auth/callback`; `/api/v1/auth/session`, `/api/v1/auth/logout`, and ordinary browser/admin routes (excluding admin list reads in `read_rate`) use the separate `browser_rate` (`BrowserRate`, authenticated session UUID) bucket (`per_second: 10`, `burst: 30` in `internal/config/config.go` `Defaults()`). After OIDC verification, `login_subject_per_minute` defaults to `10` per canonical `(issuer, client_id, subject)`. Under **`D-078` (`#229`)**, a `429 RATE_LIMITED` response that carries `Retry-After` and whose retry succeeds is the limiter working as specified: acceptance harnesses report the `429` counts as evidence (such as the two `browser`-class `429` responses on `GET /api/v1/admin/audit-events` and `GET /api/v1/admin/nodes/{id}/incarnations` in enrollment follow-up 3 run `60a7102e`), and calibration stays with `control`. **Control follow-up 21 (`#233`, [`docs/control/AUTH.md`](../control/AUTH.md#browser-class-calibration), `TestFollowup21_BrowserClassCalibration` in `internal/httpapi/middleware_browser_rate_test.go`)** reviewed `browser_rate` against the portal's request fan-out and confirmed **`browser_rate` stays `per_second: 10`, `burst: 30`**: `BrowserRate` is half the `20/s` burst `60` `browser` pre-auth `ingress[browser]` address table on both axes so two operator sessions behind one address can each spend a full subject burst without tripping the address bucket; the heaviest portal mount (`/admin`) is `3` GETs, a composed operator view of node detail + update batch + incarnation page + audit page is `5` GETs, a node-detail write + two query invalidations + `60 ms`/`120 ms`/`240 ms`... operation polls stays under `10` browser requests in the first second, and current classification puts `GET /api/v1/admin/devices` (`ListAdminDevices`) in `read`; ordinary browser mutations such as `POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize` (`D-077`) remain in `browser`.
- **Five routes with dedicated rate classes (`#145`, `docs/control/README.md`, `internal/config/config.go`, `internal/httpapi/middleware.go`):** The router matches the loaded PascalCase OpenAPI `operationId` values so high-frequency agent and webhook routes use their own buckets instead of falling into the `agent` (`per_second: 5`, `burst: 10`) or `browser` (`per_second: 10`, `burst: 30`) tag buckets:

| Operation ID | Route | Rate Class & Config Key | Default Rate (`per_second` / `burst`) | Configured Body Limit |
|---|---|---|---|---|
| `EnrollNode` | `POST /api/v1/agent/enrollments` | `anonymous` (`anonymous_rate`) | `2` / `10` (per address / `/64`) | `agent_body_bytes` (`1 MiB`) |
| `ReceiveProviderWebhook` | `POST /api/v1/webhooks/payment/{provider}` | `anonymous` (`anonymous_rate`) | `2` / `10` (per address / `/64`) | `webhook_body_bytes` (`1 MiB`) |
| `SubmitObservation` | `POST /api/v1/agent/observations` | `heartbeat` (`heartbeat_rate`) | `1` / `5` (per node principal) | `agent_body_bytes` (`1 MiB`) |
| `RenewServingLease` | `POST /api/v1/agent/lease-renewals` | `lease` (`lease_rate`) | `1` / `5` (per node principal) | `agent_body_bytes` (`1 MiB`) |
| `SubmitUsageBatch` | `POST /api/v1/agent/usage-batches` | `usage` (`usage_rate`) | `2` / `10` (per node principal) | `usage_body_bytes` (`8 MiB`) |

  > **Note on pre-`2026-10-30` measurements (`#145`):** Until `#145` (`2026-10-30`), `classify` matched camelCase operation IDs while the router loaded PascalCase IDs from `contracts/openapi.yaml`, so those five routes shared the `agent` or `browser` tag buckets. Capacity and rate-limit figures recorded before `2026-10-30` for those five streams are superseded.
- **Request-body limits and 4-step check order (`#161`, `#169`, `#190`, `SECOPS-15` closed, `docs/control/AUTH.md`, `internal/httpapi/middleware.go`, `internal/httpapi/jsondoc.go`):** Every request body is bounded before JSON or OpenAPI validation (`browser_body_bytes = 1 MiB` for `browser`, `agent_body_bytes = 1 MiB` for `agent`/`heartbeat`/`lease`/`EnrollNode`, `webhook_body_bytes = 1 MiB` for `ReceiveProviderWebhook`, and `usage_body_bytes = 8 MiB` for `SubmitUsageBatch` in `docs/control/config.example.json`; `config.Defaults()` uses the same `1 MiB` browser / agent / webhook and `8 MiB` usage caps; `config.Load` starts from those defaults):
  1. **Size (`http.MaxBytesReader`):** A body above the class cap returns `413 PAYLOAD_TOO_LARGE` (`"Request body exceeds the configured limit."`).
  2. **JSON well-formedness (inline request middleware, skipped for webhooks, `#161`, `#169`, `#190`):** Bodies up to `canonjson.MaxBytes` (`1 MiB`, the signed-document bound) pass `canonjson.Canonicalize`. On the agent mTLS listener, an identity callback is set and those bodies also pass the single streaming walk `walkChecked` (`internal/httpapi/jsondoc.go`). Larger bodies in `(1 MiB, class cap]` (`SubmitUsageBatch` above `1 MiB` up to `8 MiB`) pass `checkLargeJSON` (`internal/httpapi/middleware.go`), which runs `walkChecked` and, for a streamable request schema, the schema check in the same walk. The streaming walk enforces the `canonjson` ruleset (valid UTF-8, no UTF-8 BOM, no unescaped ASCII control characters or NUL bytes, no lone UTF-16 surrogates, no duplicate object keys at any nesting level after unescaping, max depth `256`, integers within `±(2^53-1)` with no fraction, exponent, leading zero, or `-0`, and no trailing data); invalid JSON returns `400 MALFORMED_REQUEST` (`"Invalid JSON document."`).
  3. **Schema (`openapi3filter.ValidateRequest` or streaming schema check, skipped for webhooks, `#190`):** Returns `422 VALIDATION_FAILED`. Under `#190`, a body above `1 MiB` with a streamable schema (`SubmitUsageBatch`) is schema-checked during the single streaming walk and sets the `ExcludeRequestBody` field of `openapi3filter.Options` so `openapi3filter` does not `json.Unmarshal` the body.
  4. **Identity (`identityFieldMatches` called by the identity callback of the single streaming walk for agent mTLS, `#169`, `#190`):** Identity (`node_id`, `node_incarnation_id`, `incarnation_id`, including nested usage events) is read during the single streaming walk (no `json.Unmarshal` of the body) and returns `403 INCARNATION_MISMATCH` on mismatch; a body above `1 MiB` with a streamable schema sets `ExcludeRequestBody`; an operation with no owner returns `501 NOT_IMPLEMENTED` without a third decode; and the check order for a large body is `400 MALFORMED_REQUEST` syntax, `422 VALIDATION_FAILED` schema, `403 INCARNATION_MISMATCH` identity (`#190`). (`fvpn_control_rate_limited_total` counts `429` only, not `413` or `400`.) D-115 (#296) delegates body identity checks only for `submitUsageBatch` with a schema-valid top-level `origin_incarnation_id` to the usage service, which validates and audits the origin; authentication and validation remain enforced, and no-origin batches and all other operations retain recursive identity checks.
- **Live measurements, 60-peer admission figures, gateway notes, and secops follow-up 7 verdicts (`#152`, `#161`, `#165`, `#170`, `#178`, `#182`, `#203`, [`docs/e2e/at/secops/history/follow-up-7/summary.md`](../e2e/at/secops/history/follow-up-7/summary.md), [`docs/e2e/at/secops/limiter.md`](../e2e/at/secops/limiter.md), [`docs/e2e/at/secops/limiter.json`](../e2e/at/secops/limiter.json), [`docs/e2e/at/secops/capacity.json`](../e2e/at/secops/capacity.json), [`docs/e2e/at/secops/deadlines.json`](../e2e/at/secops/deadlines.json), [`docs/e2e/at/secops/node-telemetry.json`](../e2e/at/secops/node-telemetry.json), [`docs/e2e/at/secops/gateway-inventory.json`](../e2e/at/secops/gateway-inventory.json), [`docs/e2e/at/secops/history/follow-up-7/secret-scan.json`](../e2e/at/secops/history/follow-up-7/secret-scan.json), [`docs/e2e/at/secops/history/follow-up-7/requests.md`](../e2e/at/secops/history/follow-up-7/requests.md), [`docs/e2e/scenarios/gateway-principals.md`](../e2e/scenarios/gateway-principals.md), [`docs/e2e/RUN.md`](../e2e/RUN.md)):**
  - **Rate limiters and body bounds (`#152`, `#161`, `#165`, `#178`, `#203`, `AT28`, `SECOPS-14`, `SECOPS-15`):** `heartbeat` (`SubmitObservation`, burst `5`) and `lease` (`RenewServingLease`, burst `5`) refused at request `6` with `429 RATE_LIMITED` and `Retry-After: 1`; `usage` (`SubmitUsageBatch`, burst `10`), `enrollment` (`EnrollNode`, burst `10`), `webhook` (`ReceiveProviderWebhook`, burst `10`), and `anonymous_shared` (`EnrollNode` + `ReceiveProviderWebhook` from one address) refused at request `11` with `Retry-After: 1`; 20/20 concurrent browser logins from one address completed with `HTTP 200` on `/` (`SECOPS-14` resolved); in security-ops follow-up 6 (`#178`) and follow-up 7 (`#203`, run `ab96acac-8713-485a-9c29-88f20110e2e5`, `docs/e2e/at/secops/limiter.json`), `120` anonymous `POST /api/v1/webhooks/payment/stripe` requests from one client produced `10 × 400` + `110 × 429` (`Retry-After: 1`) while concurrent authenticated admin `GET /api/v1/admin/nodes` and mTLS `RenewServingLease` requests returned `200` (`cross_class_isolation_verified = true` after `#169`); and `SubmitUsageBatch` accepted valid payloads at `1,048,576` B (`1 MiB`), `2,097,152` B (`2 MiB`), `8,388,607` B (`8 MiB - 1`), and `8,388,608` B (`8 MiB`) with `HTTP 200`, rejected `8,388,609` B (`8 MiB + 1`) with `413 PAYLOAD_TOO_LARGE`, rejected malformed JSON with `400 MALFORMED_REQUEST`, and rejected `SubmitObservation` at `1,048,577` B (`1 MiB + 1`) with `413 PAYLOAD_TOO_LARGE` (`SECOPS-15` closed).
  - **`SECOPS-10` 60-peer native admission and counted-traffic figures (`#170`, `#178`, `#203`, follow-up 6 [summary](../e2e/at/secops/history/follow-up-6/summary.md) and follow-up 7 [summary](../e2e/at/secops/history/follow-up-7/summary.md), `docs/e2e/at/secops/capacity.json`, `docs/e2e/at/secops/node-telemetry.json`, `docs/e2e/at/secops/gateway-inventory.json` — shared development host, not candidate hardware):** After devstack follow-up 10 (`#170`) raised lab nginx to `worker_processes 2` × `worker_connections 4096` with a `.128/25` dynamic member address pool, security-ops follow-up 6 (`#178`) and follow-up 7 (`#203`, run `ab96acac-8713-485a-9c29-88f20110e2e5`) measured `20` users × `3` devices = `60` real native NetBird peers (`60/60` `authorized`, `60/60` distinct `/32` `overlay_ipv4`, `0` failed operations) on fresh stacks (`w4-secops` / `30000`) **on the shared development host, not candidate hardware**:
    1. **Sequential `20×3` admission profile (`#178`, `admission_60_peer`):** total admission wall `904.360 s`, per-peer join `p50 / p95 / p99 / max` = `14,892.523 / 16,451.805 / 18,000.086 / 18,000.086 ms`; `600/600` concurrent `GET /api/v1/member/devices` reads (`20` users × `30` iterations) returned `200` (`0` errors, `0` foreign device IDs) at `p50 / p95 / p99 / max` = `9.616 / 16.413 / 17.969 / 34.084 ms`; gateway socket inventory (`gateway-inventory.json`) recorded `398` established TCP sockets, `441` open FDs (`ulimit -n = 1,048,576`), `time_wait = 0`, and `0` listener drops across `2` nginx workers (`worker_connections = 4096`).
    2. **Concurrent `ScaleNativeMembers` helper profile (`#178`, `admission_60_peer_scale_helper`, 4-worker NetBird join pool):** total admission wall `300.386 s`; `600/600` concurrent `GET /api/v1/member/devices` reads returned `200` (`0` errors, `0` foreign device IDs) at `p50 / p95 / p99 / max` = `10.721 / 47.604 / 56.136 / 95.367 ms`; gateway socket inventory recorded `385` established TCP sockets, `429` open FDs, and `0` listener drops.
    3. **Follow-up 7 60-peer counted-traffic, `5,960`-read, and `5 s` telemetry profile (`#203`, run `ab96acac-8713-485a-9c29-88f20110e2e5`, `capacity.json`, `node-telemetry.json`):** `60/60` admitted native peers (`296.017 s` via `ScaleNativeMembers`) generated counted traffic (`60/60` counted peers with positive `usage_events` and `usage_rollups`, `node1` `39,600` up / `69,480` down bytes across `50` devices and `node2` `7,920` up / `13,896` down bytes across `10` devices); `5,960/5,960` concurrent `GET /api/v1/member/devices` reads returned `200` (`0` non-`200`, `0` wrong-member responses, `p50 / p95 / p99 / max` = `25.81 / 96.32 / 149.94 / 302.18 ms`); and `82` node telemetry samples at `5 s` cadence recorded `0` errors (`max_fds: 18`, `max_conntrack: 422`).
    *(Because these measurements come from the shared development host, not candidate hardware, production candidate hardware certification remains tracked under `§9`.)*
  - **Lab gateway `trusted_proxies`, `X-Forwarded-For`, and secret-scan hygiene (`#170`, `#178`, `#182`, `#203`, `docs/e2e/scenarios/gateway-principals.md`, `docs/e2e/at/secops/secret-scan.json`, `SECOPS-13`, `SECOPS-16`, `D-066`):** Devstack follow-up 11 (`#182`) configures `trusted_proxies: ["<gateway-ipv4>/32"]` (`172.28.30.21/32` for `e2e`) in `control.json` and `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for` on the lab nginx `:8443` server; `gateway-principals` (`fvpn-e2e-nodeconfig http-burst`, verified in `#182` and `#203` `limiter.json`) proves that exhausting the `anonymous_rate` bucket (`10 × 400`, then `5 × 429`) from `node1` behind the gateway leaves `node2`'s independent bucket unthrottled (`200`/`400`, `0 × 429`) and fails closed with `429 RATE_LIMITED` (`limiter="address"`) when a trusted peer sends a malformed rightmost-untrusted `X-Forwarded-For` token (`SECOPS-13`). In `SECOPS-16` (`#178`, security-ops follow-up 6, [archived record](../e2e/at/secops/history/follow-up-6/secret-scan.json); `#203`, follow-up 7, [archived record](../e2e/at/secops/history/follow-up-7/secret-scan.json); the living `docs/e2e/at/secops/secret-scan.json` is follow-up 10), ordinary log/capture/DB/metrics/API streams scanned clean (`0` leaks across `135` retained streams in each of the two phases in `#178` and `158` ordinary streams in `#203`), while the `60` transient `/var/run/fvpn-nb-login-*.log` files inside client containers are root-owned `0600` (`42–43` bytes) created via `os.OpenFile(..., 0o600)` before `defer os.Remove(...)` and classified as protected non-retained credentials under `D-066`.
  - **Security-ops follow-up 7, follow-up 8, and follow-up 9 case verdicts (`#203`, run `ab96acac-8713-485a-9c29-88f20110e2e5`; `#221`, run `0f5fb60d-f6a7-45c6-8ebe-175e0a480bd8`; `#242`, run `42396951-2d9a-49f4-95c3-45f33d9519d5`, follow-up 7 [summary](../e2e/at/secops/history/follow-up-7/summary.md) and [requests](../e2e/at/secops/history/follow-up-7/requests.md); follow-up 8 [summary](../e2e/at/secops/history/follow-up-8/summary.md), [AT30](../e2e/at/secops/history/follow-up-8/AT30.md), [restore-reconcile](../e2e/at/secops/history/follow-up-8/restore-reconcile.md) and [requests](../e2e/at/secops/history/follow-up-8/requests.md); follow-up 9 [summary](../e2e/at/secops/history/follow-up-9/summary.md), [AT30](../e2e/at/secops/history/follow-up-9/AT30.md), [restore-reconcile](../e2e/at/secops/history/follow-up-9/restore-reconcile.md) and [requests](../e2e/at/secops/history/follow-up-9/requests.md)):** In **security-ops follow-up 9 (`#242`, run `42396951-2d9a-49f4-95c3-45f33d9519d5`)**, **`AT30` is `passed` live** (`1 pass / 4 blocked / 0 fail` across `AT28`–`AT32`, closing `SECOPS-18`, `SECOPS-19`, and `SECOPS-05`), while `AT28`, `AT29`, `AT31`, and `AT32` remain **`blocked`** with passed subsets:
    - **`AT28`:** full status blocked; the full case was not rerun ([`docs/e2e/at/secops/AT28.md`](../e2e/at/secops/AT28.md); scoped evidence [`SECOPS-16.json`](../e2e/at/secops/SECOPS-16.json); earlier measurements in [follow-up 9 history](../e2e/at/secops/history/follow-up-9/AT28.json)). `SECOPS-20` (trusted-proxy principal isolation, per-class rate limiters, `8 MiB` `SubmitUsageBatch` body boundary, and secret-scan checks passed; follow-up 8 `#221` also verified `#205` unmapped-peer discovery-denial audit deduplication across two worker cycles with `audit_events` count `= 1` on `fleet_config:00000000-0000-0000-0000-000000000001`).
    - **`AT29`:** subset passed, case blocked on `w3-devstack-e2e` `past_due` payment truth (`SECOPS-17`, closed in devstack follow-up 14 `#240`), established TCP/UDP member transports, and `needs operator run` guest clock rollback (`clock_settime`) — `D-065` fleet API (`GET`/`PUT /api/v1/admin/fleet-config` with `428`/`412`/idempotent replay/`fleet_config.update` audit and `max_offline_lease_seconds: 60`, restored to `86400`), finite grace (`FVPN_E2E_GRACE_SECONDS=90`), paid/grant/lease cutoff (`495/869` -> `0/0` bytes at expiry) and recovery (`0 -> 1320/2316` bytes), and watchdog/component clock checks passed in `deadlines.json`.
    - **Historical live `AT30` (`#242`, run `42396951-2d9a-49f4-95c3-45f33d9519d5`, 2026-10-30 EDT): passed.** Isolated restore `7.17 s` with `6/6` checklist sections; `120.12 s` fail-safe negative without epoch rotation; retained replay `3/3` hashes with zero loss/duplicates/gaps; pre-replay DB RPO `90.301 s`, service RPO `0 s` / `0 B`, protocol RTO `112.35 s`, total outage RTO `121.88 s`. D-076 fenced the T0..T1 revoked device, an old idempotency replay kept the fence, fresh re-grant restored counted forwarding, and both the centrally revoked and newly enrolled negatives behaved correctly (SECOPS-18). During the hold, `node_observations.report_payload.usage` and `fvpn-agent usage snapshot` showed three unacked events / `2352` payload bytes, then zero after replay (SECOPS-19). The run predates the admin HTTP route and `NodeDetail.usage_outbox`; it exercised service-level re-authorization. See [restore drill §2.6](restore-drill.md#historical-follow-up-9-242) and [follow-up 9 AT30](../e2e/at/secops/history/follow-up-9/AT30.md) for the `#242` evidence and [follow-up 8 AT30](../e2e/at/secops/history/follow-up-8/AT30.md) for the historical `#221` values.
    - **`AT31`:** subset passed, case blocked on forced-relay control and candidate hardware (`60/60` counted peers, `5,960/5,960` HTTP `200` device reads with `0` wrong-member responses, `82` node telemetry samples at `5 s` cadence with `0` errors, and two-exit traffic passed in `capacity.json` and `node-telemetry.json`).
    - **`AT32`:** subset passed, case blocked on bulk final per-stream attribution in `w3-devstack-e2e` follow-up 12 and physical origins/platforms (`SECOPS-16` ordinary log scan and protected artifact lifecycle under `D-066`, plus `scope-review.json`, passed).

### 7.3 Giving a Member a Time-Limited Fair-Use Override (`fvpn-fup-admin`, `§11.1`, `FUP04`)

Besides overrides carried in a `fair_use` policy revision, `fvpn-fup-admin` (#587) gives one member a time-limited rate override, ends it early, lists the member's overrides and recomputes the member. It reads control's configuration and runs as the `fvpn_control` role ([policies §5.1](../policies/README.md#51-operator-command-fvpn-fup-admin)):

```bash
runuser -u fvpn -- /usr/local/bin/fvpn-fup-admin -config /etc/fvpn/control.json set \
  -member "${MEMBER_ID}" -actor "${ADMIN_IDENTITY_ID}" \
  -down-bps 20000000 -up-bps 5000000 -priority 1 -for 72h -reason "Support ticket: travel week"
```

`-actor` is an id that the `admins` command lists. Each change writes an audit event with that administrator as the actor and recomputes the member at once. The override ends by itself at its `valid_until`, and `revoke` ends it early. If the recompute fails after the change is recorded, the command exits non-zero with the change in place; run `recompute` for the member once the cause is fixed. In `shadow` mode the override is recorded and audited, but nodes do not shape by it.

If no `fair_use` policy is active, `recompute` changes nothing. A recorded
`set` or `revoke` stands even when recomputation exits 1. Activate a policy
in **Plans & Fair Use**, then run `recompute`. If a connection failed
during `set` or `revoke`, run `list` before trying again. Reads and
`recompute` are safe to repeat.

### 7.5 Closing a Member Account (`fvpn-member-admin`, `§9.2`)

`fvpn-member-admin` (#609) shows a member account and closes it through the service's admin-only close. It reads control's configuration and runs as the `fvpn_control` role ([members README](../members/README.md#closing-an-account-fvpn-member-admin)):

Both member and fair-use commands explain database failures without
printing the connection address. Check `fvpn-migrate grants` for `42501`,
`fvpn-migrate status` for `42P01`, `42703` or `42883`, and the primary for
`25006`. A lock wait, timeout, collision or lost session is identified.
After a lost connection, `show` and `close` can be run again.

```bash
runuser -u fvpn -- /usr/local/bin/fvpn-member-admin -config /etc/fvpn/control.json show -member "${MEMBER_ID}"
runuser -u fvpn -- /usr/local/bin/fvpn-member-admin -config /etc/fvpn/control.json close \
  -member "${MEMBER_ID}" -actor "${ADMIN_IDENTITY_ID}" -version "${RESOURCE_VERSION}" \
  -reason "Support ticket: member asked to close the account"
```

`show` prints the account's status, `resource_version`, entitlement state and every subscription with the provider status its webhook recorded; it leaves out the name, email and notes, which the administrator console shows. Cancel any live subscription in the Stripe Dashboard first: `close` refuses while a subscription's provider status is anything but `canceled` or `incomplete_expired`. It also refuses an `-actor` that `admins` does not list and a `-version` other than the member's current `resource_version`, so a change made since `show` stops it. Closing sets the account and its devices to closed, ends the device bindings and recomputes the entitlement to `closed` in one transaction, with a `member.close` audit event naming the administrator; the queued entitlement change has the worker withdraw the devices from NetBird and recompile the affected nodes' policy, as for a suspension. A closed member cannot sign in or start a checkout, and closing cannot be undone. The reason is required but only a hash of it is stored, so keep it in the support ticket. The daily retention purge clears the account's personal fields once it has been closed for `closed_member_retention_days` ([walkthrough Step 12](first-deployment.md#step-12-enable-start-and-read-back-the-central-units)).

---

## 8. Key and Secret Rotation Runbooks (`§6.4`, `§16.2`, `docs/pki/rotation.md`)

### 8.1 Rotating Central Ed25519 Signing Keys (`desired-state`, `lease`, `recovery`, `ledger-epoch`)

Use the [central key commands](../pki/keys.md) and [central signing-key rotation runbook](../pki/rotation.md#central-signing-keys) for the four purposes above. Choose validity and overlap explicitly; neither has a recommended production default.
1. **Inspect and Rotate**:
   Run `fvpn-vault inspect -vault EXISTING_VAULT` ([inspection and export](../pki/inspect.md)), then `fvpn-vault-keys rotate` with the inspected ledger revision, expected active key ID (or `none`), purpose, validity and overlap. Check the exit code and result document. The new key signs immediately; the previous key becomes `retired` with a capped verification window. Overlap does not make the new key known to nodes that have not adopted its trust bundle. Within a minute, control's `fvpn_control_signing_key_not_after_seconds` for that purpose shows the new key's `not_after` (#648).
2. **Export, Distribute and Confirm Trust**:
   Run `fvpn-vault export-trust -vault EXISTING_VAULT -out NEW_FILE`, deliver the public bundle through an already authenticated channel, and confirm adoption using [Node trust files](../node/install.md#node-trust-files): desired-state changes need both `trust.json` and `desired-trust.json`, lease/recovery changes need `trust.json`, and ledger-epoch changes need no node file. Follow the documented agent restart and fresh updater invocation actions. Active, retired and revoked public records remain in the export; ledger-epoch, node-ca and bootstrap-secret are not exported. Delivery alone is not adoption.
3. **Emergency Compromise**:
   Inspect again and run `fvpn-vault-keys revoke` with the expected purpose and ledger revision. Revoking an active signer requires `-revoke-active` and leaves no signer until a fresh `fvpn-vault-keys rotate` with the newly inspected revision and `-expect-active-key none`. Urgently distribute and confirm the updated revocation bundle for node-verified purposes, then re-issue authorizations once a replacement signer is available. A known revoked signature causes `pkg/envelope` to reject the envelope even alongside another valid signature. Follow the [command outcomes](../pki/keys.md) after lost output or uncertain durability; do not retry blindly.

### 8.2 Rotating the Offline Release Signing Key (`fvpn-release` & `fvpn-release-trust-v1`)

1. On the offline build machine, generate the new release signing key (`fvpn-release keygen -key-id release-prod-2027-01 ...`).
2. Follow the [release process](../updates/release-process.md): `fvpn-release trust-update` creates one `fvpn-release-trust-v1` update with exactly one of `-add`, `-retire` or `-revoke`, signed by one release key of the current trust that is not revoked and is within its validity window. A retired key still signs until its `not_after` ([central key commands](../pki/keys.md), [release process](../updates/release-process.md)). Add the new root first; a root handover uses separate updates at consecutive revisions, with the new root signing the later retirement or revocation of the old root.
3. Follow the [release verification trust runbook](../pki/rotation.md#release-verification-trust): inspect the central vault, export its current trust, check the update with `fvpn-release trust-verify` against that export and release revision, then run `fvpn-vault-keys apply-release-update` with the inspected ledger revision ([command reference and outcomes](../pki/keys.md)). Export the resulting public trust and distribute it to `/etc/vpn-node/release-trust.json` using the [Node trust files](../node/install.md#node-trust-files) process actions. Nodes consume the export, not the update envelope. Confirm adoption of the added root before signing releases solely with it or proceeding to the second update; after lost output, inspect the vault to recognise an already-applied update rather than retrying blindly.

### 8.3 Rotating Stripe Webhook Secrets and Billing Vault Keys (`members.json`)

- **Stripe Webhook Secret**:
  1. Create a new webhook signing secret in Stripe alongside the existing one.
  2. Add the new secret file path to `members.json:webhook_secret_files` (keep both current and old files in the array) and reload `fvpn-control`.
  3. Retire the old secret in Stripe and remove its path from `webhook_secret_files`.
- **Billing PII Vault Key (`billing.Vault`)**:
  1. Generate a new 32-byte random key file (`0600`), add it to `members.json:vault_key_files` under a new key ID (e.g., `"vault-prod-2027-01"`), keeping `"vault-prod-2026-01"` in the map so existing ciphertexts decrypt cleanly.
  2. Set `"vault_active_key": "vault-prod-2027-01"` and restart `fvpn-control` and `fvpn-worker`.

### 8.4 Rolling Over the Node Client CA (`node-ca`)

Follow the [node CA rollover](../pki/rotation.md#node-ca-rollover) when the node CA key or its certificate nears the end of its window. Control and the worker take retired node CA certificates in `nodes.json:retired_ca_certificate_files`, so nodes on the old CA renew onto the new one without being enrolled again (#624).
1. Give `ca_certificate_file` its own copy of the CA certificate, apart from `agent_ca_file`, and restart control and the worker once.
2. Run `fvpn-vault-keys rotate -purpose node-ca` with the inspected revision and active key, then `fvpn-vault-keys node-ca-certificate` for the new key ([command reference](../pki/keys.md#node-ca-certificate), #625). The previous key stops issuing at the rotation, so enrollments and renewals fail until step 3 is done.
3. Point `ca_key_id` and `ca_certificate_file` at the new key and certificate, list the old certificate in `retired_ca_certificate_files`, put both certificates in `agent_ca_file`, and restart control and the worker straight away.
4. Once no unexpired certificate from the old CA remains, which takes at most `certificate_seconds`, remove the retired entry, restart control and the worker, and leave only the new certificate in `agent_ca_file`.

### Follow-up 15 containment and deadline boundary (2026-10-31 EDT)

D-100 (#276) permits topology recapture only after a clean verified Apply of a
newer published generation; the real-emission `identity_frozen` consumer passes
HTTP/database/mTLS integration. Its local serving plane is a fixture, not a
full published-node acceptance run. r16 M-1 separately identifies a failed
freeze-persistence path; agent-core follow-up 24 owns that fix.

D-108 closes D-096 for the pinned native IPv4 NetBird-owned member interface:
NetBird 0.82.0 stays the route/address owner and the agent waits; no agent route
writer and no D-100 override. Netlab follow-up 14 (#285) measured 10 recoveries,
median **54.4 ms**, worst **78.6 ms**, without route/address repair. All 10
deliberate reconnects raised the link in **1.8–2.0 s** windows with **zero
redirected frames**. These upper bounds include verification, peer readiness
and a one-second harness hold; they are not production recovery deadlines.
Next-step re-containment is measured; uninterrupted containment is not.
Installer-owned transit and IPv6 configurations remain outside this closure.
See [G2 follow-up 14](../poc/G2-followup14.md).

The separate recovery latch after `TC_FOREIGN_FILTER` plus a newer generation
is reproduced and assigned to agent-core follow-up 24. The original ISO-F6-01
tc object's creator is still unknown. D-106 requires clean serving read-back
on the observation. Revision 14 (#289) supplies optional nullable
`ObservationReport.tc_evidence`; netlab follow-up 16 (#295) supplies the detached typed read-back helper, while
agent-core follow-ups 24/25 still own recovery and observation wiring. Never turn
absent evidence into a passing check.

D-104 requires deadlines at the renderer's true precision, without a
whole-second floor. Agent-core follow-up 23 reproduced early cutoff with 2.9 s
remaining rendered as 2 s; its diagnostic lab exit 0 is not acceptance.
Netlab follow-up 15 (#290) now implements monotonic absolute member deadlines
with a measured **1 ms quantum**, **100 ms guarded-install bound**, and nft
text read-back (JSON read-back loses this precision). A stalled install keeps
the temporary member-forwarding drop guard closed. The enforce-level trace
records last positive **D−100.7 ms**, first drop **D−0.8 ms**, and no later
positive. This is measured on kernel 7.0.0-38 / nft 1.0.9; other kernels,
physical arm64 and suspend remain unmeasured. See the [deadline contract and
trace](../poc/G2-deadline-contract-2026-10-31.md).
**AT13 stays failed** pending agent-core follow-ups 24/25 and isolation
follow-up 8 re-assertion. Isolation follow-up 7 is assisted: AT12 passes, AT10 /
AT11 remain blocked and AT13 fails. Its results do not replace the pinned
follow-up 5 or final follow-up 6 claims. See the [dated acceptance
snapshot](../ops/README.md#follow-up-15-acceptance-snapshot-2026-10-31-edt) and
[agent-core note](../node/followup23-2026-10-31.md).

### Follow-up 16 operator actions and limits (2026-10-31 EDT)

At main `982c209` through #303, an `authorization_unconfirmed` device is
neither bound nor leased (r16 H-1, #291). Both initial and locked lease queries
exclude open fences, and the worker recompiles current signed envelopes still
binding a fenced device before acknowledging its detecting sync job. Explicit
re-authorization remains required; unfenced siblings remain eligible. This is
central proof, not a measured live propagation deadline. r16 M-1 failed freeze
persistence remains pending agent-core follow-up 24.

For installer receipts, #300 closes r16 M-2 / L-1: accepted rollback restores
current and last-good release pointers. D-110 uses `internal/installerjob` to
derive the UUIDv5 identity from claim namespace, verified manifest digest and
authenticated incarnation. Central rejects a new mismatched ID with
`409 STATE_CONFLICT`, reason `job_id_mismatch`; accepted legacy replay remains
valid. Main's updater still mints the legacy whole-record ID until updater
follow-up 15 merges. New receipts from that producer cannot be treated as
accepted. D-114's one-time re-derivation or retirement of unaccepted legacy
outbox receipts is pending that updater change. D-111 seeds a null baseline
only from an eligible release, retains failure evidence without candidate
promotion, and never invents health. Migration 00191's Down/Up round trip is
proved; it does not authorize production schema rollback. See the
[installer result rules](../updates/2026-10-31-installer-results-d110-d111.md).

D-105 central acceptance is merged (#296). Use a separate batch for each
origin; the outer identity is the authenticated current presenter and nested
events keep the retired identity, sequence and digest. A mixed batch is
rejected before ledger/checkpoint mutation. ACKs belong to the original stream,
so a retired-tail ACK cannot advance the current cursor. Origin retirement and
presenter enrollment come from central; retired certificates are refused at
mTLS. D-112 bounds each interval end by retirement plus
`sampling_interval_bound_seconds` (default 10 s); node sampling must stay ≤
that bound. #299 pins the meter's 10 s default and implements retained-stream
upload, but the production hook in `node/agent/usage.go` is inactive pending
agent-core follow-up 25 (D-118). Usage AT follow-up 5 and the enrollment rerun
must prove counted hand-off after activation. The revision 14 sampling-history
wording is superseded by D-112, not an instruction to infer a historical interval.

The devstack follow-up 17 run (#294) remains **8 pass / 1 blocked / 3 fail**.
Its [owner-chain proof](../e2e/runs/2026-10-31/followup17/a7c41436-82b3-4665-b75c-e2887f2e1009/installer-owner-chain.md)
shows the legacy fifth chain causing `HOOK_PRIORITY_MISMATCH`. Installer
follow-up 4 (#302) implements D-116: the exact empty legacy marker is migrated
on rerun/upgrade into hookless `inet fvpn_install`; `inet fvpn` keeps exactly
four rendered chains. Enforcement stays strict. F9-01 is confirmed with the
real pinned daemon and packaged unit. The installer suite is **10 pass / 1 fail**;
the full journaled upgrade stays **red** at `final_sample` / `CHECKPOINT_FAILED`
with no genuine meter checkpoint, pending updater follow-up 15 / agent-core
follow-up 24. A process exit 0 is not terminal success. Baseline-verifier proof
on the installer node does not claim serving: netlab follow-up 17 scope tests
and devstack follow-up 18's serving fixture rerun remain pending.

Netlab follow-up 16 (#295) locates the ISO-F6-01 latch in `node/agent`, not the
verifier: `noteApply` retains `applyError`; `needRenew`, `ackApplied` and
`renewAppliedLease` stop; `leaseGenerationStale` leaves `policy_missing`, and
`verifyCurrentServing` returns early while non-serving. The library recovers
when all injected foreign objects are removed and a clean newer generation
is applied; an empty filter block with a foreign clsact still present remains
rejected. Agent-core follow-ups 24/25 must fix recovery and wire D-106
`tc_evidence`. **AT13 stays failed** until isolation follow-up 8 re-asserts
assembled continuity and denial. The original foreign object's creator is
still unproven; this call path explains the subsequent latch.

Portal follow-up 18 (#293) displays the publication-gate cause beside the
pending step's `error_code`, including timeout diagnostics. D-074 remains:
a held publication stays `running`; a polling timeout is not a failure.
The [D-093 audit table](../portal/DEV.md) has 15 entries, 13 open;
D093-06 / D093-10 are retired. D093-12 remains open: the harness still writes
`release_verifications.state=verified` by SQL, and the release-verification
fixture transport decision is pending. A fixture result is not real agent
kernel or updater evidence.

Historical follow-up 12 AT30 measurement (#301), run `dd845a7f-2660-431c-a8e6-c513108cc07d`:
**passed**, pre-replay database RPO **106.45 s**, post-replay service usage RPO
**0 s**, protocol RTO **66.90 s**, total outage RTO **74.53 s**, replay
**5 events / 5 hashes / 0 lost / 0 duplicate / 0 gaps**. D-095 gives the exact
retryable 503 `DEPENDENCY_UNAVAILABLE`, pending fresh observation and drift
field; desired 10 and stored count 9 remain unchanged while the agent is
stopped. SECOPS-21 remains open: first probe/stored generation 16 exceeds
retained 15, but first-offer delivery / local acceptance / ACK are unproven.
Devstack follow-up 18 / wire-nodes follow-up 32 must capture them. AT29
transport sub-cases and AT31 bounded relay pass, while full AT29 / AT31 stay
blocked on the guest-clock/manual-withdrawal rows and candidate hardware /
60-peer mixed relay. See the [dated acceptance snapshot](../ops/README.md#follow-up-16-acceptance-snapshot-2026-10-31-edt).

The foreground network lab reserves its prefix before building, tags images
per run and removes only the container it started. Two runs can hold slots at
once. `FVPN_LAB_SLOT_WAIT_SECONDS` sets the wait from 0 to 300 seconds
(default 300). Use unique disk scratch under `.agent/tmp` for TMPDIR/GOTMPDIR
and clean it without shell cleanup traps.
