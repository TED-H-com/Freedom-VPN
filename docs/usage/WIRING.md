# Usage Ledger & Audit Reader Control and Worker Wiring (`docs/usage/WIRING.md`)

This document describes how the central Usage Ledger (`internal/usage`) and Audit Reader (`internal/audit`) are wired into the central HTTP API (`apps/control/wire_usage.go`), background worker (`apps/worker/jobs_usage.go`), and operator CLI (`internal/usage/cmd/fvpn-usage-admin`) via the composition seam (`docs/control/COMPOSITION.md`, decision D-026), implementing Project Spec v1.0 §10.9, §11.6, §14.2, §14.3, §14.8, §15.4, §16.3, §17.3, and acceptance cases `AT14`–`AT17`, `AT19`, and `AT30`.

---

## 1. Control Domain Composition (`apps/control/wire_usage.go`)

`usage()` (`NewUsageDomain(nil, nil, nil)`) is registered in `apps/control/handlers.go` (`Domains()`) and constructs `UsageHandler` from `control.Dependencies{Config, Pool}`:

| OpenAPI `operationId` | Method & Path | Listener / Auth Role | Headers | Status | Description |
|---|---|---|---|---|---|
| `submitUsageBatch` | `POST /api/v1/agent/usage-batches` | Agent mTLS (`auth.Agent`) | Optional `Idempotency-Key` (UUID) | `200 OK` (`403`, `409`, `422`, `503`) | Extracts `(NodeID, IncarnationID)` from the mTLS principal (`auth.FromContext(ctx)`). When `Idempotency-Key` is supplied, persists the canonical JSON (`pkg/canonjson`, ≤ 1 MiB) of `api.UsageBatchResult` in `usage_batch_replays` (`db/migrations/00131_usage_batch_replay.sql`) inside `httpapi.Transaction(ctx)` keyed by `db.IdempotencyRecord.ID` with the record's `expiry`, and replays the exact `UsageBatchResult` across restarts via `UsageHandler.Replay` (or rejects conflicting payload hashes with `409 IDEMPOTENCY_CONFLICT`). Expired rows are deleted both by the `usage_batch_replays_cleanup_on_idempotency` trigger on `idempotency_requests` and by `UsageHandler.RunCleanup`. Returns `503 DEPENDENCY_UNAVAILABLE` (`retryable = true`) when the ledger is frozen, `409 LEDGER_EPOCH_MISMATCH` on stale `ledger_epoch`, and never ACKs uncommitted events. Enqueues `fup.evaluate` outbox jobs for affected `(member_id, period_id)` pairs. |
| `getUsageCheckpoint` | `GET /api/v1/agent/usage-checkpoint` | Agent mTLS (`auth.Agent`) | — | `200 OK` | Returns the node incarnation's current `api.UsageCheckpointEnvelope` signed with `envelope.PurposeRecovery` (`"recovery"`, §16.3) using the PKI signing provider (`usage.NewProviderSigner`). |
| `getMemberUsage` | `GET /api/v1/member/usage` | Public (`auth.Member`) | Optional `?period_id=YYYY-MM`, `?granularity=month\|day` | `200 OK` | Returns the authenticated member's `api.MemberUsage` with live `FairUseStatus` when the fair-use lookup (`GetMemberStatus`) is available and succeeds. |

> Note: `GET /api/v1/admin/audit-events` (`listAuditEvents`) is mounted via `audit.Store` in `apps/control/server.go` (`core()`). Per decision D-035 and base migration `00006_purge_retained_audit_format.sql`, `internal/audit/audit.go` uses a single canonical format (`resource = <api.ResourceType>:<uuid>`, UUID actor, `result` ∈ `succeeded|failed|denied`) while counting and skipping malformed rows per page (§14.8).

### Transitional `501 Not Implemented` Responses Removed

Wave 3 removes the transitional `501 Not Implemented` fallback for all three usage endpoints:
- `POST /api/v1/agent/usage-batches` (`submitUsageBatch`)
- `GET /api/v1/agent/usage-checkpoint` (`getUsageCheckpoint`)
- `GET /api/v1/member/usage` (`getMemberUsage`)

---

## 2. Signing Purposes (`internal/usage/signer.go`, `internal/signing`)

`usage.NewProviderSigner(p signing.Provider)` bridges the central PKI signing provider to `usage.Signer` with strict purpose separation (§16.3, §17.3):

| Document / Table | `usage.Config` Field | `usage.Signer` Method | `signing.Purpose` | `envelope.Purpose` | Consumers |
|---|---|---|---|---|---|
| `api.UsageCheckpointEnvelope` (`GET /api/v1/agent/usage-checkpoint`) | `Config.Signer` | `SignCheckpoint(ctx, checkpoint)` | `signing.Recovery` | `envelope.PurposeRecovery` (`"recovery"`) | Node agents (`fvpn-agent`, via node trust bundle) |
| `usage_recovery_records.signed_envelope` (`BeginRecovery`) | `Config.LedgerEpochSigner` | `SignRecoveryRecord(ctx, record)` | `signing.LedgerEpoch` | `envelope.PurposeLedgerEpoch` (`"ledger-epoch"`) | Central ledger & audit verification (central-only purpose) |

---

## 3. Worker Domain Composition (`apps/worker/jobs_usage.go`)

`usage()` (`NewUsageDomain(nil)`) is registered in `apps/worker/jobs.go` (`Domains()`) and returns a `worker.Built` whose `Jobs` registry and `Context` decorator (`WithUsage`) wire the following `outbox_events` handler without reading environment variables or opening separate database pools:

| Outbox `event_type` | Producer | Worker Handler Behavior & Evidence Reference |
|---|---|---|
| `usage.projection_rebuild` | `fvpn-usage-admin rebuild-projection` (`usage.Service.QueueProjectionRebuild`) | Runs `usage.Service.RebuildProjection(ctx)` to rebuild `usage_rollups` and `usage_rollup_details` into a new `projection_generation` from committed `usage_samples` and `usage_adjustments`, checks the new totals against the samples and only then switches readers to it (§10.9, §15.4). The receipt is `usage_projection_generation:<n>`, the generation readers now use. The event is not on the recovery list, so it waits while the ledger is `frozen` or `reconciling`. |

Raw usage payload retention is not a worker job: `fvpn-retention-purge` purges `usage_event_payloads` with the other retention targets on its timer, so the worker role has no `EXECUTE` on `purge_retained`.

---

## 4. Operator CLI & Admin Operations (`internal/usage/cmd/fvpn-usage-admin`)

Because backup restore/recovery (`FreezeIngest`, `BeginRecovery`, `CompleteRecovery`), admin drill-down (`GetMemberDrillDown`), and ledger adjustments (`CreateAdjustment`) are operator/maintenance workflows outside the 50-operation HTTP contract, they are exposed both on `usage.Service` and through the operator CLI `go run ./internal/usage/cmd/fvpn-usage-admin`:

| Subcommand | Service Method | Audit Action & Resource | Description |
|---|---|---|---|
| `freeze --actor <uuid> --reason <text>` | `svc.FreezeIngest` | `usage_ledger.freeze` on `fleet_config:00000000-0000-0000-0000-000000000001` (metadata `usage_ledger_id = 00000000-0000-0000-0000-000000000130`, D-051) | Freezes central usage ingestion (`503 DEPENDENCY_UNAVAILABLE` on `POST /agent/usage-batches`). Moving out of `normal` also sets the [worker hold](#worker-hold) in the same transaction unless it is already set, with the reason `held for restore recovery: <reason>` and a `worker.hold` audit event whose metadata adds `set_by = usage_ledger.freeze`. Freezing a frozen ledger changes neither. The output adds the `worker_hold` row. |
| `begin-recovery --actor <uuid> --reason <text> [--new-epoch <uuid>] [--restored-to RFC3339] [--affected-since RFC3339]` | `svc.BeginRecovery` | `usage_ledger.begin_recovery` on `fleet_config:00000000-0000-0000-0000-000000000001` (metadata `usage_ledger_id = 00000000-0000-0000-0000-000000000130`, `recovery_id`, D-051) | Rotates `ledger_epoch`, signs the recovery record with `envelope.PurposeLedgerEpoch` via `Config.LedgerEpochSigner`, recomputes watermarks from committed rows, and marks affected rollups `reconciliation_in_progress = true`. Run from `normal` mode without a freeze first, it sets the [worker hold](#worker-hold) the same way, with `set_by = usage_ledger.begin_recovery`; from `frozen` it leaves the hold as the operator left it. |
| `recovery-status` | `svc.RecoveryReadiness` | Read-only | Prints the [recovery readiness](#recovery-readiness) report: complete-recovery's own checks, and for every serving node whether it has reported since the restore, whether central holds every usage event it reported and whether it applied the newest desired state. Exits 3 while anything waits. |
| `complete-recovery --actor <uuid> [--wait <duration>] [--skip-catch-up <reason>] [--accept-waiting-node <node-uuid> ... --accept-waiting-reason <reason>]` | `svc.CompleteRecoveryWithReport` | `usage_ledger.complete_recovery` on `fleet_config:00000000-0000-0000-0000-000000000001` (metadata `usage_ledger_id = 00000000-0000-0000-0000-000000000130`, `recovery_id`, `catch_up`, `accepted_waiting_nodes`, `dead_lettered_since_recovery`, `catch_up_skipped_reason` when skipped, and `accepted_waiting_reason` when a waiting node was accepted, D-051) | Clears `reconciliation_in_progress` and returns the ledger to `normal` mode. Refuses with `STATE_CONFLICT`, changing nothing, unless the ledger is `reconciling`, every current stream has replayed or reported its gaps `replay_unavailable` (details `waiting_for = replay`), the worker's recovery catch-up has finished (details `waiting_for = catch_up`): a full `billing.reconcile` run and then a `members.reconcile` sweep queued after it, both tagged with the recovery id, and every serving node has caught up as [recovery readiness](#recovery-readiness) reports it (details `waiting_for = nodes`, with each waiting node and what it waits for). `--wait` retries every 5 seconds while only replay, catch-up or nodes are pending and prints each new reason on stderr. `--skip-catch-up` completes without the catch-up and audits the reason; it never skips the replay check. `--accept-waiting-node`, repeated for each node and given with `--accept-waiting-reason`, completes while those nodes still wait and audits them, what each waits for and the reason; any other waiting node still refuses, and it skips neither replay nor catch-up. A named node that no longer waits, or an ID that names no serving node, is ignored: the result and the audit list only the nodes that were accepted while waiting, and the reason is recorded only with them. The JSON result lists each catch-up step, the accepted nodes and the outbox dead letters since `begin-recovery`, by event type. |
| `hold-worker --actor <uuid> --reason <text>` | `svc.HoldWorker` | `worker.hold` on `fleet_config:00000000-0000-0000-0000-000000000001` (metadata `worker_hold_id = 00000000-0000-0000-0000-000000000197`, `held`, `reason`, `actor`) | Sets the `worker_hold` row; while it is set no worker claims outbox work in any ledger mode, and workers export `fvpn_worker_held 1` ([worker hold](#worker-hold)). Holding again replaces the reason. |
| `release-worker --actor <uuid> [--reason <text>]` | `svc.ReleaseWorker` | `worker.release` on `fleet_config:00000000-0000-0000-0000-000000000001` (same metadata) | Clears the hold; workers claim again on their next poll. On a worker that is not held it changes nothing and writes no audit event. |
| `adjust --member-id <uuid> --period YYYY-MM --upload-bytes N --download-bytes N --actor <uuid> --reason <text>` | `svc.CreateAdjustment` | `usage.adjustment.create` on `member:<member_id>` | Rejects either byte delta outside −9007199254740991 to 9007199254740991 before any write. Historical adjustments stay unchanged. Appends an immutable row in `usage_adjustments`, updates rollups, and (when net bytes `< 0`) enqueues `fup.evaluate` with `allow_relaxation = true`. |
| `drill-down --member-id <uuid> --period YYYY-MM` | `svc.GetMemberDrillDown` | Read-only | Outputs JSON breakdown by node, device, `(node, device)`, and adjustments. |
| `rebuild-projection --actor <uuid> --reason <text> [--wait <duration>]` | `svc.QueueProjectionRebuild` | `usage_ledger.queue_projection_rebuild` on `fleet_config:00000000-0000-0000-0000-000000000001` (metadata `usage_ledger_id = 00000000-0000-0000-0000-000000000130`, `outbox_event_id`, `active_generation`, `ledger_mode`, `reason`, `actor`) | Queues one `usage.projection_rebuild` outbox event for the worker, which rebuilds `member_usage` rollups into `active_projection_generation + 1`. While a rebuild is still pending it returns that event with `already_queued = true` and writes nothing. `--wait` reads the event every 2 seconds, prints why it waits on stderr (worker hold, ledger mode, attempts or not yet claimed), and exits 3 if it is still pending when the time runs out; a dead letter exits 1. |
| `projection-rebuild-status --event-id <uuid>` | `svc.ProjectionRebuildStatus` | Read-only | Prints the rebuild's state (`pending`, `delivered` or `dead_lettered`), attempts, receipt, last error, ledger mode, worker hold and active generation. Exits 3 while pending and 1 on a dead letter. |

`fvpn-usage-admin -h`, or `fvpn-usage-admin help`, prints every subcommand with its flags and exits 0; like the mistakes below, it goes to stderr, so stdout carries only JSON results. The command reads its whole command line before it loads the configuration or connects to the database. No subcommand or an unknown one, a flag the subcommand does not take, a stray argument, a member, node, epoch or event ID that is not a UUID, a time that is not RFC 3339, a duration it cannot read or a negative `--wait`, and a refused flag combination each print `fvpn-usage-admin: <mistake>` and the usage on stderr and exit 2, with nothing read or written. A missing or blank actor or reason is checked by the service and exits 1 like any other refusal. Exit 3 is `recovery-status` while something waits, and `rebuild-projection --wait` or `projection-rebuild-status` while the rebuild is pending. A configuration, usage configuration or database URL file it cannot use exits 1 with the flag or setting that names the file and why, never the path: `fvpn-usage-admin: cannot open the usage configuration file named by -usage-config: there is no file there`, or `named in usage_config_file` when `-usage-config` is not given.

A database error exits 1 with a redacted explanation and the SQLSTATE when available. If a write may have committed, check its result before retrying.

- For `freeze`, `begin-recovery` or `complete-recovery`, run `recovery-status`. For `adjust`, check `drill-down` for the member and month.

- After a `freeze` or before retrying `hold-worker` or `release-worker`, even after a lock refusal, check `held`, `reason`, `changed_by` and `updated_at` in `worker_hold`. Have an authorized operator using `fvpn_worker` compare the owner and time with `worker.hold` and `worker.release` in `audit_events`. The recovery role `fvpn_recovery` can only insert audit events. Leave newer holds in place and confirm ownership before any release.

- For `rebuild-projection`, use the reported event ID or match `usage_ledger.queue_projection_rebuild` by actor, `reason` and time and read `outbox_event_id` from `after_diff`. Run `projection-rebuild-status --event-id` with that ID. A rebuild requires normal ledger mode. A failed status read does not undo a confirmed `freeze` or queued rebuild. If the match is unclear, contact the operator before retrying. A repeated request can queue a completed rebuild again.

資料庫發生錯誤時，指令會以狀態碼 1 結束，說明原因並隱去連線資訊，若有 SQLSTATE 也會一併顯示。若寫入可能已提交，請您先確認結果再重試。

- 執行 `freeze`、`begin-recovery` 或 `complete-recovery` 後，請用 `recovery-status` 查詢。若執行的是 `adjust`，請用 `drill-down` 核對該會員當月的調整紀錄。

- 凍結帳本後，或準備重試 `hold-worker` 或 `release-worker` 時，即使資料庫因鎖定衝突拒絕操作，也請先查閱 `worker_hold` 的 `held`、`reason`、`changed_by` 和 `updated_at`。請有權限的操作人員以 `fvpn_worker` 角色查閱 `audit_events` 中的 `worker.hold` 和 `worker.release`，核對設定者與異動時間。`fvpn_recovery` 只能新增稽核事件。請保留後來設定的暫停狀態，解除前務必向設定者確認。

- 若執行的是 `rebuild-projection`，請使用指令回報的事件 ID，或依操作人員、原因與時間找出 `usage_ledger.queue_projection_rebuild` 事件，從 `after_diff` 讀取 `outbox_event_id`，再以該 ID 執行 `projection-rebuild-status --event-id`。帳本恢復正常模式後才能重建。後續查詢失敗不會撤銷已確認的凍結或已排入佇列的重建。若無法確認對應的事件，請先聯絡操作人員。重送請求可能讓已完成的重建再次排入佇列。

A missing privilege names `fvpn_recovery` and points to `fvpn-migrate grants` from this release. If the server accepts no changes, check that `database_url_file` points to the primary. A duplicate adjustment counts twice. While a rebuild waits, the command reports a ledger mode other than `normal` first. If the worker is also held, it asks you to confirm the owner and time before release.

### Worker hold

Before retrying either command, follow the [audit and recovery checks](#4-operator-cli--admin-operations-internalusagecmdfvpn-usage-admin) above.

`hold-worker` and `release-worker` set and clear the one row in `worker_hold` (migration `00197_worker_hold.sql`, §17.4 step 5). While it is set, both claim queries in `internal/db/outbox.go` skip every outbox row in any ledger mode, so no new event is leased or charged an attempt. Work already claimed can still finish. The hold lives in the database, so it survives restarts and reboots: a worker that systemd starts at boot stays idle until release. Control keeps serving requests, and the worker's schedules keep queuing their coalesced rows, which run after release. The commands connect to the database directly, so they work before control or the worker runs, for example right after a restore.

`freeze` sets the hold by itself when it moves the ledger out of `normal` (#598). A restored database is frozen before either service starts, so the first worker that starts on it stays idle without a separate step, and a forgotten `hold-worker` can no longer let a restored worker run ahead of the withdrawal checks. A `begin-recovery` run straight from `normal` does the same. An existing hold keeps its reason and gains no audit event, a frozen ledger that is frozen again writes nothing, and `begin-recovery` from `frozen` does not set a hold the operator already released. Before `release-worker`, re-apply the recorded withdrawals and confirm `changed_by` and `updated_at` with the hold owner. Leave a newer hold in place. `hold-worker` still sets or replaces the hold in any mode:

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-usage-admin -config /etc/fvpn/control.json \
  hold-worker --actor <admin-uuid> --reason "restored database, checking NetBird"
runuser -u fvpn -- /usr/local/bin/fvpn-usage-admin -config /etc/fvpn/control.json \
  release-worker --actor <admin-uuid> --reason "checks passed"
```

Each prints `{"worker_hold":{"held":...,"reason":...,"changed_by":...,"updated_at":...}}`, and `freeze` adds the same `worker_hold` object to its output. A running worker sees a change on its next poll. When it finds no work it reads the hold, exports `fvpn_worker_held` (1 while held, 0 otherwise) and logs `worker held: claiming no outbox work until release-worker` once, with the reason. After release, its first claim or idle poll logs `worker hold released` (`apps/worker/worker.go`). To read the hold from the database host:

```sh
runuser -u postgres -- psql -d fvpn -Atc "select held, reason, changed_by, updated_at from worker_hold"
```

Apply migration 00197 and then `fvpn-migrate grants` ([runtime grants](../../db/grants/README.md)) before the new worker starts. A worker that cannot read `worker_hold` claims nothing and logs `outbox dispatch failed` on each poll; an older worker ignores the hold.

### Recovery readiness

`complete-recovery` waits for the replay gaps central can see, for the recovery catch-up, and for every serving node to report since the restore, return the usage events the restore lost and apply its newest desired state (§17.4 step 5). A node whose events central lost and that has nothing new to send uploads nothing, so central sees its gap only through the node's own report. `recovery-status` reads the same checks in one read-only snapshot, so the operator can see what still waits before running `complete-recovery`:

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-usage-admin -config /etc/fvpn/control.json recovery-status
```

It runs only while the ledger is `reconciling` under an open recovery record and refuses with `STATE_CONFLICT` otherwise. The JSON has `ready`, `complete_recovery_ok` (the same value as `ready`, since `complete-recovery` makes every check the report does), `waiting_for`, the open replay streams, the catch-up steps, and one entry for each `enrolling` or `registered` node with a current, unrevoked incarnation. Each node entry has three states, each measured from the node's restore cutoff: its restore-observation operation from `freeze`, the same cutoff the desired-state compiler uses, or the recovery record when the node has none.

| Field | Values | Meaning |
|---|---|---|
| `observation` | `fresh`, `pending` | Whether central received an observation from the node's current incarnation after the cutoff. |
| `usage` | `caught_up`, `behind`, `gap`, `blocked`, `unreadable`, `no_report` | From the usage outbox in that incarnation's last observation after the cutoff, measuring what the restore lost and not the live upload backlog. `behind`: central's contiguous watermark in the current epoch is below the node's `central_acked_through`, so the restore dropped events the node had already handed over, or the node holds an unacknowledged event made at or before the cutoff, which is where the lost events return once the node adopts the new epoch's checkpoint. The agent replays them once it adopts that checkpoint: on its next upload, or, when it has nothing to upload, at its idle checkpoint check, which runs after five minutes with no upload and no checkpoint request (`DefaultCheckpointRefresh` in `node/internal/usageupload`). An exit with no members connected therefore leaves `behind` within about six minutes of control starting, without traffic. Unacknowledged events made after the cutoff are ordinary backlog and do not count. `caught_up`: none of that. `gap`: central has seen a later sequence than its watermark, as `complete-recovery` reports. `blocked`: the node reports a blocked sequence. `unreadable`: the node sent the zero outbox its agent sends when the usage store cannot be read, while central holds events for the stream; with nothing on either side the zero outbox counts as `caught_up`. `no_report`: no usage outbox since the cutoff. The node entry also shows the node's `node_last_durable_event_seq`, `node_central_acked_through`, `node_unacked_event_count` and `node_oldest_unacked_at` next to central's watermark. |
| `policy` | `applied`, `behind`, `ahead`, `generation_hold`, `unknown` | The applied generation in the node's last observation against the newest desired state stored for the incarnation. `ahead` means the node runs a generation this database lost and waits for a newer compile; `generation_hold` means an open generation hold incident; `unknown` means no fresh observation. |

Each node lists the reasons it waits for (`observation`, `usage`, `policy`), and the report's `waiting_for` adds `replay` and `catch_up` for the whole fleet. Exit status 0 means nothing waits; 3 means something does, and stderr names it, for example `recovery is not ready: waiting for usage (1 node waiting)`; 1 means the report could not be read. The report changes nothing. `complete-recovery` refuses while any node waits, so a node that will not report again, such as one being replaced, is the operator's call: revoke it, or name it with `--accept-waiting-node` and give `--accept-waiting-reason`, which completes with that node still waiting and records it in the audit row. `--wait` covers the idle checkpoint check, so a running node that can reach control catches up while it waits; accept only a node that is down or being replaced.

---

## 5. Configuration (`internal/config/usage.go`, Decision D-045)

Production composition in `fvpn-control`, `fvpn-worker`, and `fvpn-usage-admin` loads the usage configuration file referenced by `Dependencies.Config.UsageConfigFile` (`"usage_config_file"` in central `config.json`) via `config.LoadUsage(path)` and validates central bounds via `config.ValidateUsageCentralBounds(d.Config)`. `signing_config_file` inside the usage configuration file is required and opened with `signing.OpenFileProvider`; there are no compiled-in signing keys or fallback signers (`UsageDefaults`, `UsageFromConfig`, `defaultTestRecoverySigner`, and `defaultTestLedgerEpochSigner` have been removed). A missing or unreadable `usage_config_file` or `signing_config_file` fails startup with `&config.SettingError{Name: "usage_config_file"}` or `&config.SettingError{Name: "signing_config_file"}`. Composition tests use `internal/usage/usagetest.New(t)` under `t.TempDir()`.

| JSON Field / Setting Name | Type | Requirement | Description |
|---|---|---|---|
| `signing_config_file` | `string` (non-empty path) | Required | Path to the PKI signing vault directory opened with `internal/signing.OpenFileProvider` for `signing.Recovery` (`"recovery"`) and `signing.LedgerEpoch` (`"ledger-epoch"`). |
| `raw_usage_retention_days` | `int` (`1..3650`) | Required | Retention window in days for raw `usage_event_payloads` (§15.4). |
| `rollup_retention_months` | `int` (`1..120`) | Required | Retention window in months for `usage_rollups` and `usage_rollup_details` (§15.4). |
| `audit_retention_days` | `int` (`1..3650`) | Required | Retention window in days for `audit_events` (§15.4). |
| `closed_member_retention_days` | `int` (`30..3650`) | Optional; omitted defaults to 30 | Days after a member's `closed_at` before `fvpn-retention-purge` clears that member's personal fields (§16.4). Must be at least the database's `retention_config.closed_member_days`, 30 by default. Explicit null fails loading. |
| `projection_batch_size` | `int` (`1..10000`) | Required | Batch size for usage projection rebuild/processing. |
| `sampling_interval_bound_seconds` | Positive integer fitting a Go duration | Optional; omitted defaults to 10 | D-112/D-115 central retired-stream hand-off bound. Explicit zero, negative or null fails loading. `NewUsageHandler` passes seconds as `usage.Config.SamplingIntervalBound`; node sampling must be <= this bound. |

A complete [usage configuration example](usage-config.example.json) includes the
D-112 bound. Its other settings are TEST ONLY deployment placeholders. Increasing
node sampling beyond 10 seconds requires increasing this central bound before
hand-off. The bound is a central parameter; no per-stream historical sampling
configuration is inferred or stored. See the
[D-105/D-112/D-115 hand-off note](2026-10-31-d105-retired-stream-handoff.md).
