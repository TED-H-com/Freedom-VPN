# Usage Ledger Restore, Replay & Partition Runbook

This runbook documents the database snapshot restore and node replay protocol (`§17.3`, `AT30`) as well as the partitioning and retention procedures (`§15.4`, `§16.4`) for the central usage ledger.

---

## 1. Why Special Restore Handling Is Required (`§17.3`)

If PostgreSQL is restored from a backup or point-in-time snapshot taken at $T_{\text{snap}}$, the restored database may have a lower `highest_contiguous_seq` for a node stream than what the central service had ACKed to the node between $T_{\text{snap}}$ and the incident.
- **Within a single `ledger_epoch`**, a node's ACK watermark (`highest_contiguous_seq`) is strictly non-decreasing (`usage_checkpoints_monotonic` trigger in `00004_guards.sql`).
- **Across a snapshot restore**, nodes might hold ACK watermarks from the lost window $[T_{\text{snap}}, T_{\text{incident}}]$ or might already have pruned spool entries below their old ACK watermark.
- Rotating to a new **`ledger_epoch`** with an Ed25519-signed recovery record authorizes nodes to reset their upload cursor to the restored database's committed watermark, replay retained local spool entries through normal deduplication, and explicitly report any pruned ranges via `replay_unavailable`.
- **Signing Purposes (`§16.2`, `§17.3`)**:
  - The `ledger_epoch` recovery record (`BeginRecovery` / `usage_recovery_records`) is signed with `envelope.PurposeLedgerEpoch` (`"ledger-epoch"`) by a dedicated central-only signer (`NewLedgerEpochSigner`) whose key is never included in node trust bundles.
  - The signed stream checkpoint (`GetCheckpoint` / `UsageCheckpointEnvelope`) is signed with `envelope.PurposeRecovery` (`"recovery"`) by `NewRecoverySigner`.

---

## 2. Step-by-Step Restore & Replay Procedure (`§17.3`, `AT30`)

### Step 1: Freeze Ingest (`FreezeIngest`)
Keep control and worker services stopped while restoring PostgreSQL. Run **freeze-ingest on the restored database before starting either service** (the operator CLI subcommand is `freeze`). Verify that the command succeeds and that its output shows `worker_hold.held` as `true`: the freeze sets the worker hold in the same transaction unless one is already set (#598), so the worker stays idle when it starts later. Then proceed to Step 2 with both services still stopped. Control starts alone after `begin-recovery`, and the worker starts only after the recorded withdrawals are re-applied, as the [ordered post-restore protocol](../ops/backups.md#7-ordered-post-restore-reconciliation-protocol-173-174-at30) says (Steps 5 to 7.2). D-095 requires the freeze to come first: the restore marker must exist before any compiler can offer a generation based only on restored observations. Frozen usage ingestion returns `503 DEPENDENCY_UNAVAILABLE` (`retryable: true`), preventing nodes from advancing watermarks or pruning local spools. Ingest share-locks `usage_ledger_state` before the stream checkpoint (#549): a freeze that starts while an event is being written waits for that event to commit, nothing is accepted after the freeze commits, and a batch that waited on a freeze is refused with `503 DEPENDENCY_UNAVAILABLE`. A steady stream of ingests can keep the freeze waiting until `lock_timeout`; it can then be run again. With control stopped no ingest arrives, which is one more reason to freeze first:
```go
err := usageSvc.FreezeIngest(ctx, actorUUID, "planned snapshot restore")
```
- Sets `usage_ledger_state.mode = 'frozen'` and appends a `usage_ledger.freeze` audit event on `fleet_config:00000000-0000-0000-0000-000000000001` with `usage_ledger_id = "00000000-0000-0000-0000-000000000130"` in `changes.after` (Decision D-051).
- Atomically records per-node freeze cutoffs and pending `fresh_observation` steps in `node.update` operations with principal `system:restore-observation` (D-095). These operations retain the boundary after recovery completes; audit retention cannot release an unreported node. Repeating `freeze` while already frozen preserves the original cutoff.

**What operators see (D-095):** `GET /api/v1/admin/nodes/{node_id}` includes a `drift` entry with field `desired_state_restore_observation` and observed status **`pending fresh observation after restore`**; the corresponding operation's `fresh_observation` step has the same message. Compilation returns retryable `503 DEPENDENCY_UNAVAILABLE` with this status and node/incarnation IDs, leaving the last issued envelope and generation unchanged. The hold clears on the next successful compile after central receives an observation from the node's current incarnation strictly after the freeze time. `complete-recovery` alone does not clear it, including for a node never compiled during recovery. Receipt time, not the node's `observed_at`, determines freshness; replaying a deduplicated old report cannot release the hold. A completed `fresh_observation` step confirms receipt only, not policy application. While the ledger is `frozen` or `reconciling`, a worker job that fails only on this hold is retried without using up an attempt, after 30 seconds clamped to the worker's backoff range and jittered to between half and all of it (15 to 30 seconds with the default backoff), and is counted as `fvpn_worker_events_total{result="restore_hold"}` (#554); in `normal` mode it uses the ordinary attempt budget ([durable worker jobs](../control/WORKER.md)).

### Step 2: Enter Recovery Mode & Rotate `ledger_epoch` (`BeginRecovery`)
Invoke `BeginRecovery` with the operator reason and actor ID (the CLI is `begin-recovery`, below):
```go
rec, err := usageSvc.BeginRecovery(ctx, usage.RecoveryRequest{Reason: "Restored PostgreSQL from 02:00Z snapshot", Actor: "admin:ops-oncall"})
```
`BeginRecovery` executes a single atomic transaction (`fvpn.recovery_recompute = 'on'`) that:
1. Allocates `new_epoch = current_epoch + 1` in `usage_ledger_epochs`.
2. Scans every active `(node_id, incarnation_id)` stream and recomputes `highest_contiguous_seq`, `max_seen_seq`, and `missing_ranges` strictly from the committed `usage_events` rows present in the restored database.
3. Updates `usage_checkpoints` to `ledger_epoch = new_epoch` with the recomputed watermarks.
4. Marks all existing `usage_rollups` rows with `reconciliation_in_progress = TRUE` so member and admin queries clearly indicate that post-restore replay is underway (`§17.3`).
5. Signs the `RecoverySignedPayload` (`recovery_id`, `previous_ledger_epoch`, `new_ledger_epoch`, `restored_to`, `affected_since`, `reason`, `actor`, `stream_count`, `created_at`) with the `ledger-epoch` Ed25519 key (`envelope.PurposeLedgerEpoch`) and stores the signed envelope in `usage_recovery_records`.
6. Transitions `usage_ledger_state.mode` to `'reconciling'` (and subsequently allows nodes to fetch checkpoints and replay batches under `new_epoch`) and appends a `usage_ledger.begin_recovery` audit event on `fleet_config:00000000-0000-0000-0000-000000000001` with `usage_ledger_id = "00000000-0000-0000-0000-000000000130"` and `recovery_id` in `changes.after` (Decision D-051).

### Step 3: Node Checkpoint Synchronization (`GetCheckpoint`)
When a node attempts to upload a batch with the old `ledger_epoch`, `IngestBatch` rejects it with `409 LEDGER_EPOCH_MISMATCH`.
The node then calls `GET /api/v1/agent/usage-checkpoint` (`Service.GetCheckpoint`), which returns an `api.UsageCheckpointEnvelope` signed with `purpose = "recovery"`:
```json
{
  "signed": {
    "node_id": "...",
    "node_incarnation_id": "...",
    "ledger_epoch": "2",
    "highest_contiguous_seq": "50",
    "max_seen_seq": "50",
    "missing_ranges": [],
    "reconciliation_in_progress": true,
    "as_of": "2026-10-28T15:00:00Z"
  },
  "signatures": [
    {
      "key_id": "recovery-key-2026",
      "algorithm": "ed25519",
      "signature_b64": "..."
    }
  ]
}
```
The node verifies the `recovery` signature against its local trust store before accepting the lower `highest_contiguous_seq` (`50`) under the new `ledger_epoch` (`2`).

### Step 4: Replay Retained Events & Report `replay_unavailable` (`IngestBatch` / `RecordReplayUnavailable`)
1. **Retained spool events** (e.g., sequences `71..100` still in the node's SQLite retention buffer) are uploaded via `POST /api/v1/agent/usage-batches` with `ledger_epoch: "2"` and processed through normal idempotent deduplication (`accepted` if missing in the snapshot, `duplicate` if already present).
2. **Pruned spool ranges** (e.g., sequences `51..70` that the node had already deleted after receiving an ACK prior to the crash, and whose retention window expired) are reported in `batch.ReplayUnavailable`:
   ```json
   {
     "start_seq": "51",
     "end_seq": "70",
     "affected_months": ["2026-10"],
     "reason": "local spool pruned after prior epoch ACK"
   }
   ```
   For each `replay_unavailable` range, the central ledger:
   - Inserts an audit record into `usage_ledger_gaps` with `source = 'replay_unavailable'`, `start_seq`, `end_seq`, and `affected_months`.
   - Inserts explicit 0-byte tombstone rows (`record_count = 0`, deterministic tombstone hash) into `usage_events` for the unrecoverable sequence numbers `[51..70]` so `highest_contiguous_seq` can advance past the permanently lost range to `100` without inventing any bytes (`§17.3`).
   - Marks `gap = TRUE` on all `usage_rollups` for the node's members in `affected_months` (updating or creating 0-byte gap rollup markers if needed, and **never** overwriting the ledger with monthly summary totals).

### Step 5: Complete Recovery (`CompleteRecovery`)
Once all active nodes have synchronized to the new `ledger_epoch` and replayed their retained events (the CLI is `complete-recovery`, below):
```go
report, err := usageSvc.CompleteRecoveryWithReport(ctx, usage.CompleteRecoveryRequest{Actor: actorUUID})
```
`CompleteRecovery(ctx, actor)` is the same call without a skip reason or an accepted waiting node. Under the `usage_ledger_state` lock it refuses with `409 STATE_CONFLICT`, changing nothing, in these cases (#551, #553, #592):
- The ledger is not `reconciling` under an open recovery record: `usage ledger is <mode>, not reconciling: complete-recovery runs only after begin-recovery` (detail `mode`). Run `begin-recovery` first.
- A stream of an incarnation that is not revoked still has `highest_contiguous_seq` below `max_seen_seq` in the current epoch: `usage replay has not finished: ...` (details `waiting_for = replay`, `open_stream_count`, and up to 50 `open_streams`). Wait for the node to replay, or for it to report the range `replay_unavailable`. This check sees only gaps below the highest sequence central has received in the new epoch; a node that has not yet uploaded its retained events does not hold it back, which is why the node check below exists.
- The worker's recovery catch-up has not finished: `recovery catch-up has not finished: ...` (details `waiting_for = catch_up` and `catch_up`). While the ledger is `reconciling`, the worker's member schedule queues one full `billing.reconcile` run and, after every page of it is delivered, one full `members.reconcile` run, each tagged with the recovery id (#552, [durable worker jobs](../control/WORKER.md#usage-ledger-recovery-mode)). The message names each step that is not done: running with its pending rows, not queued yet (for billing, check that the worker is running), or every run ended in a dead letter (the worker queues a new run on its next member schedule tick). A non-blank skip reason (`--skip-catch-up <reason>`) completes without the catch-up, marks the unfinished steps `skipped` and audits the reason; it never skips the replay check.
- A serving node has not caught up as `recovery-status` reports it ([recovery readiness](WIRING.md#recovery-readiness)): it has not reported since the restore (`observation`), central does not yet hold every usage event the restore lost from it (`usage`), or it has not applied its newest desired state (`policy`). The message is `<n> serving node(s) has/have not caught up since the restore (node <id> waits for <reasons>; ...)` (details `waiting_for = nodes`, `waiting_node_count`, and up to 50 `waiting_nodes`). An idle agent reads its checkpoint after five minutes without upload, so a running node catches up without traffic. Revoke a node that will not return, or name each waiting node in `AcceptWaitingNodes` (CLI `--accept-waiting-node`, repeated) with a non-blank `AcceptWaitingReason` (`--accept-waiting-reason`): completion then proceeds with those nodes still waiting, and the audit row records them, what each waits for and the reason. A waiting node it does not name still refuses, and it skips neither replay nor catch-up.

When it succeeds, it:
- Marks the `usage_recovery_records` row `completed` with `completed_at` and `completed_by`. If that record is no longer open, it refuses with `recovery record <id> is not open; run begin-recovery again`.
- Clears `reconciliation_in_progress = FALSE` on the active projection generation's `usage_rollups` while preserving `gap = TRUE` on any periods affected by `replay_unavailable` or event gaps.
- Sets `usage_ledger_state.mode = 'normal'` with `mode_reason = 'recovery_completed'`, and appends a `usage_ledger.complete_recovery` audit event on `fleet_config:00000000-0000-0000-0000-000000000001` with `usage_ledger_id = "00000000-0000-0000-0000-000000000130"`, `mode`, `ledger_epoch`, `actor`, `recovery_id`, `catch_up`, `dead_lettered_since_recovery`, `accepted_waiting_nodes`, `catch_up_skipped_reason` when skipped and `accepted_waiting_reason` when a node was accepted in `changes.after` (Decision D-051).
- Returns `recovery_id`, `ledger_epoch`, `catch_up` (each step's `event_type`, `status`, and `run_id`, `finished_at` or `pending_rows` where they apply), `catch_up_skipped_reason` when skipped, `accepted_waiting_nodes` (each accepted node and what it still waited for) with `accepted_waiting_reason`, and `dead_lettered_since_recovery`: outbox dead letters since `begin-recovery`, counted by event type. Dead letters are reported, not waited for; review them before relying on the result.

Once the ledger is `normal`, the worker claims every due event type again, including `devices.discover`, `node.reconcile`, the fleet update events and publish operations held during recovery.

### Step 6: Review devices fenced during the restore (D-076 / D-077)

While `usage_ledger_state.mode` is `frozen` or `reconciling`, each device that `SyncDevice` newly fences is logged once as `device authorization unconfirmed during ledger restore`, with `device_id`, `member_id`, `peer_id`, and `ledger_mode`, and counted in `fvpn_device_restore_fence_decisions_total` on the worker registry. These devices require an explicit operator decision before the peer is granted again. Restored `member_devices.status=authorized` and `device_authorization_observations.observed_authorized=true` rows do not re-grant the peer, and restoring entitlement does not clear the fence. Never delete `device_authorization_fences` in the restore transaction.

After `complete-recovery`, review the affected devices using the revision 12 API in [`contracts/openapi.yaml`](../../contracts/openapi.yaml):

1. List fenced devices with `GET /api/v1/admin/devices?authorization_unconfirmed=true` (`listAdminDevices`), following pagination. `MemberDevice.authorization_unconfirmed` identifies the fence; `AdminDevice.authorization_unconfirmed_since` gives its creation time. For a specific device, inspect `GET /api/v1/admin/audit-events?resource_type=member_device&resource_id=<device_id>` (`listAuditEvents`) for `device.authorization.external_withdrawal` events.
2. Confirm the member is entitled and review any central revocation. A device central itself revoked (`status` is `revoked` or `closed`, or a newer `member.device_revoke` / `device.revoke` explains the withdrawal) is not re-authorized.
3. Where re-authorization is appropriate, submit `POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize` (`authorizeMemberDevice`) with an admin session, CSRF token and `Idempotency-Key`; no request body is required. It returns `202` with an operation of kind `member.device_authorize`. This is acceptance only: verify operation completion and device read-back before treating the peer as granted. A revoked device returns `409 STATE_CONFLICT`; reaching the member's device limit returns `409 DEVICE_LIMIT_REACHED` (D-081).

### Operator CLI (`fvpn-usage-admin`)
All seven operator recovery, worker-hold and drill-down workflows can be invoked from the CLI against the central configuration file:
```bash
go run ./internal/usage/cmd/fvpn-usage-admin -config /etc/fvpn/control.json freeze --actor <admin-uuid> --reason "planned snapshot restore"
go run ./internal/usage/cmd/fvpn-usage-admin -config /etc/fvpn/control.json begin-recovery --actor <admin-uuid> --reason "restored snapshot"
go run ./internal/usage/cmd/fvpn-usage-admin -config /etc/fvpn/control.json complete-recovery --actor <admin-uuid> --wait 30m
go run ./internal/usage/cmd/fvpn-usage-admin -config /etc/fvpn/control.json adjust --member-id <uuid> --period 2026-10 --upload-bytes -1024 --download-bytes -2048 --actor <admin-uuid> --reason "correction"
go run ./internal/usage/cmd/fvpn-usage-admin -config /etc/fvpn/control.json drill-down --member-id <uuid> --period 2026-10
go run ./internal/usage/cmd/fvpn-usage-admin -config /etc/fvpn/control.json hold-worker --actor <admin-uuid> --reason "restored snapshot, withdrawals not yet re-applied"
go run ./internal/usage/cmd/fvpn-usage-admin -config /etc/fvpn/control.json release-worker --actor <admin-uuid> --reason "withdrawals re-applied"
```

`fvpn-usage-admin -h` prints usage on stderr and exits 0. A command-line
mistake prints usage and exits 2 before reading configuration. A database
refusal explains its SQLSTATE without the database address. For `42501`
check `fvpn_recovery` and run `fvpn-migrate grants`. For `25006` use the
primary. After a lost connection, repeat reads. If the commit reply was
lost, [read back the change](WIRING.md#4-operator-cli--admin-operations-internalusagecmdfvpn-usage-admin).
Check `recovery-status` for a freeze or recovery change and the worker
hold after a freeze. Do not repeat `hold-worker`, `release-worker` or
`rebuild-projection`. Leave a newer hold in place and contact its owner.
Find the rebuild’s audit event and use its `outbox_event_id` with
`projection-rebuild-status --event-id`. Check `drill-down` for the member
and month before another `adjust`. A failed hold read can follow a
successful freeze. A failed wait after `rebuild-projection --wait` names
the queued event.

`hold-worker` keeps every worker from claiming outbox work, in any ledger mode, until `release-worker` (#581); both are audited, and the worker exports `fvpn_worker_held`. `freeze` already sets the hold when it moves the ledger out of `normal` (#598), so after a restore `hold-worker` only replaces the reason while that hold stands. See [worker hold](WIRING.md#worker-hold).
The worker also exports `fvpn_worker_usage_ledger_mode{mode}`, 1 for the ledger's current mode, and `fvpn_worker_usage_ledger_mode_seconds`, the seconds since `freeze`, `begin-recovery` or `complete-recovery` last set the ledger state (#660). The hold is released before `complete-recovery`, so these show a ledger still `reconciling` after the hold is gone; see the [worker guide](../control/WORKER.md).
`complete-recovery --wait <duration>` (default `0`, one attempt; negative is rejected) retries every 5 seconds while the refusal is only `waiting_for = replay`, `catch_up` or `nodes`, and prints `complete-recovery: waiting: <reason>` on stderr each time the reason changes. Any other refusal returns at once; when the time runs out it fails with `still refused after waiting <duration>: <refusal>`. `--skip-catch-up <reason>` needs a non-blank reason, and so does `--accept-waiting-reason`, which goes with `--accept-waiting-node`. On success the command prints JSON with `status` `normal`, `actor` and the fields listed in Step 5; on failure it prints `fvpn-usage-admin: <error>` on stderr and exits 1.

---

## 3. Partitioning & Retention Operations (`§15.4`, `§16.4`)

| Table | Retention Policy (`§16.4`) | Mutability & Purge Mechanism |
|---|---|---|
| `usage_events` | Permanent ledger header (`node_id`, `incarnation_id`, `event_seq`, `payload_hash`, `record_count`, `ingested_at`) | Append-only (`guard_append_only` trigger). Monthly range partitioning by `ingested_at` (`YYYY-MM`) in production deployments. |
| `usage_samples` | Permanent sample attribution (`member_id`, `device_id`, `binding_revision`, `[interval_start, interval_end)`, `upload_bytes`, `download_bytes`) | Append-only (`guard_append_only` trigger). Monthly range partitioning by `interval_start` (`YYYY-MM`) in production deployments. |
| `usage_event_payloads` | Raw canonical JCS JSON retained for `retention_config.raw_usage_days` (default `>= 35` days) | Append-only; purged **only** via `SELECT purge_retained('usage_event_payloads', cutoff, reason)`, which enforces that every sample in the event is fully covered by `projection_receipts` and `usage_rollups` (`00004_guards.sql`, `Test16_4_PayloadPurgeRequiresWholeProjection`). |
| `usage_rollups` / `usage_rollup_details` | Retained for `retention_config.rollup_months` (default `>= 13` months) | Upserted atomically with `projection_receipts`; purged after `rollup_months` via `SELECT purge_retained('usage_rollups', cutoff, reason)`. |
| `usage_adjustments` | Permanent audit trail of manual/automated corrections | Strictly append-only (`guard_append_only` trigger). |
