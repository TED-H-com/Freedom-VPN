# Database and retention index

**Current cut:** [follow-up 111](follow-up-111.md).

**[Follow-up 18](follow-up-18.md) (2026-10-31 EDT):** Deploy migration 00192 before the new control binary; installer corrections require the new evidence key and bound.

The complete forward inventory is `db/migrations/*.sql`, embedded by the migrator. Follow [deployment §3](deploy.md) for migration status and role separation and the [restore drill](restore-drill.md) for read-only reconciliation queries. `TestHandover_MigrationInventory` derives the count and highest number from the files; examples intentionally abbreviate status output instead of pinning a count that becomes stale.

| Migration | Operator significance |
|---|---|
| `00187_identity_roaming_and_readiness_grace.sql` | Durable roaming candidate and stale-generation readiness grace (D-073 / D-075). |
| `00188_device_authorization_fences.sql` | Restored authorization fence; list and explicitly re-authorize devices after recovery (D-076). |
| `00189_node_incarnation_usage_outbox.sql` | `node_incarnations.usage_outbox` JSONB and `usage_outbox_observed_at` timestamp (`#243`, SECOPS-19 / D-075 / D-077 §2). Both are null on a new incarnation. An accepted usage observation updates them transactionally; an omitted usage block preserves the prior summary. `NodeDetail.usage_outbox` is projected from this domain row and participates in the strong ETag. |
| `00190_serving_leases_clamp.sql` | D-084 (#259): the immutable-row guard permits only strictly shortening `expires_at`, with every other column unchanged. The freeze transaction clamps matching stored leases at transaction time + 60 s; signed envelopes and replay stay unchanged. Run this forward migration before the new freeze code. |
| `00191_installer_update_results.sql` | D-089 / D-097 (#273): append-only installer receipts, exact ACK replay and current-incarnation installer summary. Includes Down; apply before the new control binary. |
| `00192_installer_outcome_corrections.sql` | D-127 (#322): payload-derived UUID result_id key plus unique outcome_sequence bounded to 1..2 per node/job. First receipt and stored ACKs remain immutable. Apply before control; Down refuses once corrections exist. |
| `00196_node_operation_targets.sql` | Apply before the new worker and control binaries, through [deployment §3.3](deploy.md#33-running-forward-migrations-fvpn-migrate). Adds operation captures, per-node targets and coalesced outstanding subject removals, with node/subject indexes. Removals have a UUID primary key and a unique node/subject key; both generation columns are positive uint64-bounded numerics. All three tables have spec comments. Eligible ACKs delete outstanding removals; revocation retains them, permanent retirement removes them in the sweep. Down drops all three tables; the wildcard embedded migration round-trip includes 00196 and `DownTo(188)`, without a run/pass claim here. Evidence history remains subject to retention guards. |
| `00197_worker_hold.sql` | §17.4 step 5 (#581): one `worker_hold` row with `held`, a reason that must be non-blank while held, `changed_by` and `updated_at`; a delete and truncate guard keeps the row. While it is held, both outbox claim queries skip every row in any ledger mode ([worker hold](../usage/WIRING.md#worker-hold)). Apply before the new worker, then run `fvpn-migrate grants` from [deployment §3.3](deploy.md#33-running-forward-migrations-fvpn-migrate) so the worker can read it; a worker that cannot read it claims nothing. Down drops the table. |
| `00198_closed_member_personal_data.sql` | §16.4 (#600): adds `retention_config.closed_member_days` (default 30) and `members.personal_data_cleared_at`, with a check constraint that keeps a cleared member closed with `email`, `display_name`, `notes` and `suspension_reason` empty and a trigger that keeps the mark, and replaces the `purge_retained` body with a fourth target, `closed_members`, keyed on `closed_at` ([retention contract](../db/README.md#roles-grants-and-retention)). The function keeps its owner, grants and SECURITY DEFINER settings, so the grant set is unchanged. Apply before the new `fvpn-retention-purge`; the earlier binary calls only the other three targets. Down restores the `00006` body and drops the trigger, constraint, column and setting. |
| `00199_operations_attention_index.sql` | §14.4, §17.1 (#652): a partial index on `operations(status, updated_at)` that holds only `pending`, `running`, `failed` and `partially_succeeded` operations, so the worker's read of the operations that need attention ([worker guide](../control/WORKER.md)) does not scan the succeeded and superseded history. The worker already reads `operations`, so the grant set is unchanged. The index is built without `CONCURRENTLY`, so writes to `operations` wait while it builds. Apply before the new worker; the read works without the index but scans the table. Down drops the index. |
| `00200_device_traffic_lookup.sql` | §15.4. Indexes nonzero usage samples by device and interval so the admin device list can find the latest retained traffic. |
| `00201_device_peer_observations.sql` | §15.2. Keeps the last positive NetBird connection observation per device independently of usage and authorization. Run `fvpn-migrate grants` so control can read `device_peer_observations` and the worker can read and update it. |
| `00202_oidc_login_flows_return_to.sql` | §16.1. Adds the nullable portal return path to one-use login flows. See [browser authentication](../control/AUTH.md). |
| `00203_reinstall_applied_generation.sql` | §5.1, AT07. Apply all migrations and run `fvpn-migrate grants` before starting this release. Replacing a revoked installation clears its operational and release evidence in the same transaction. Desired state and history stay. The upgrade leaves earlier reinstalls and historical usage adjustments unchanged. |

The outbox summary is informational and independent of audit retention; it does not alter readiness, leases, or publication. See [operator guide §2.3](operator-guide.md) and [database retention policy](../db/README.md). Historical usage remains attributed to its original node incarnation after reinstall; do not move its ledger to a replacement identity.

Db follow-up 2 (#280), invariant 16: every migration above 00188 must have a working Down. `db-lint` rejects missing/comment-only/empty Down sections; `Test15_5_MigrationsRoundTrip` proves Up → DownTo(188) → Up. This test-time reversibility requirement does not authorize production rollback of evidence tables.

## Compile and capture transaction constraints

The database-wide two-int advisory fence is named by `CompileFenceNamespace` and `CompileFencePurpose` in [compile_fence.go](../../internal/nodes/commandtx/compile_fence.go). Compilation takes the shared fence as its transaction’s first lock; capture takes it exclusively before selection and again at final capture, draining in-flight compiles. Under either fence, all reads and writes stay on the fenced transaction and acquire no extra pool connection, including the resolver publication lookup through `LatestPublishedTx`.

The per-member session lock uses nonblocking `pg_try_advisory_lock` on `hashtextextended(member ID, 165)`; contention returns `ErrLeaseLost` for retry. After the compile fence, row order is node → removal → target → operation. Capture and sweep lock nodes in UUID order; separate removal reads preserve acknowledgements that commit while capture waits. See [capture locking](../../internal/nodes/operation_targets.go) and [removal locking](../../internal/nodes/subject_removals.go).

## Operation captures and evidence

`node_operation_capture:<capture UUID>` is completion evidence even for zero targets. `node.operation_target_acknowledged` and `node.operation_target_unconfirmed` audit individual outcomes; `member.nodes_completed` records the capture and target outcomes, alongside `node.revoke_isolation_pending` and `node.revoke_isolation_resolved`. A succeeded step can include unconfirmed targets. Per-target detail is stored in the database/audit trail; no target-detail API/UI is implemented. Ordinary audit/evidence retention guards still apply; capture history authorizes neither an immutable-evidence purge nor a blanket retention/replay bypass. See [operation target evidence](../../internal/nodes/operation_targets.go) and [retention policy](../db/README.md).

## D-130 interval projection rollout — #331 / #333

Apply `00193_usage_events_interval_precision.sql` through the normal migration
runner before ingestion resumes, including after restoring a pre-00193 schema.
The stored checks on usage_events, usage_samples and usage_ledger_gaps use <=
at microsecond precision; strict order still applies to the canonical
nanosecond interval (`interval_order`). Constraints are never bypassed.
Unexpected constraint errors stay retryable 503 with no ACK; a valid sealed
1 ns event recovers on the next retry after deployment without spool edits,
event skipping or re-enrollment. Down refuses equal-endpoint rows atomically;
never delete evidence to downgrade. [Current operator evidence](follow-up-19.md).
