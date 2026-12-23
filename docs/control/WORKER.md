# Durable worker jobs

Add one domain constructor line to `Domains()` in `apps/worker/jobs.go`.
The domain build returns its job registry, immutable context values and any
background runners through the [composition seam](COMPOSITION.md). The registry is copied at dispatcher construction and is
immutable during execution. Unknown event types retry and eventually dead-letter
while the usage ledger is `normal`; during a ledger recovery they are not claimed
(see below). They are never silently acknowledged.

```go
func handler(ctx context.Context, event db.ClaimedEvent) (string, error) {
    // Decode and validate the versioned domain payload.
    // Query by the persisted external ID before attempting another create.
    // Use event.ID as a stable external idempotency key where supported.
    // Apply the desired effect, read it back, and persist observed evidence plus
    // the operation step transition in a short database transaction.
    // Return the persisted reference, for example "observation:<uuid>".
    return service.ReconcileAndObserve(ctx, event)
}
```

Workers claim with `ClaimOutboxByLedgerMode` (SKIP LOCKED leases, a unique process
name and fencing token), which applies the usage-ledger recovery filter below. Only a current unexpired claim can finish, retry or dead-letter. Successful
completion atomically records its evidence receipt and delivery time. Handlers
must honor context cancellation and return before the configured job timeout,
which is shorter than the lease. A crashed worker's expired lease makes the same
event available for recovery. Two current dispatchers never own the same event.
An expired/zombie external call still requires domain idempotency and read-back:
fencing the database cannot undo an uncertain external side effect. Delivery is
at least once, not exactly once.

Failures use exponential jittered backoff capped by configuration. After the
configured attempt budget, a fenced transaction sets `dead_lettered_at`, a safe
error code and `available_at=infinity`, releases the lease and appends an audit
row. `delivered_at` stays null. Death after the final attempt is recovered by the
next claimant without invoking the handler again. No provider error bodies or
secrets are persisted/logged. There is deliberately no automatic reset/replay of
dead letters: investigate and repair the domain condition before an operator
creates a new explicitly audited retry intent.

A restore hold is the exception (2b-3). After a database restore, the
desired-state compiler holds each node's first compile until that node sends a
fresh observation (D-095), and a job that reaches a held node fails with
`DEPENDENCY_UNAVAILABLE` / `pending fresh observation after restore`. While the
usage ledger is `frozen` or `reconciling`, the dispatcher retries such a job
without using up an attempt: it gives back the attempt the claim counted and
tries again after about 30 seconds (clamped to the configured backoff range,
jittered), counted as `fvpn_worker_events_total{result="restore_hold"}`. A
joined error that also carries a real failure still uses up its attempt. During
recovery a batch that touches a held node compiles none of its nodes, so the
nodes that already reported do not get a new generation on every retry; they
still pick up the current state through their own desired-state requests. In
`normal` mode a held job uses the ordinary attempt budget.

## Fair-use sweep

The policies domain registers the `policies.schedule` runner (#589). It sweeps at
worker start and on each `fup_sweep_seconds` tick, and each run queues at most
`fup_batch_size` `fup.evaluate` events, paging through active members by ID, for
members whose current-period fair-use state no longer matches the active
`fair_use` revision, its mode or the loaded `fup_mode`, or their overrides; the
[policies wiring guide](../policies/WIRING.md#scheduled-fair-use-sweep) lists the
rules. A member with an evaluation already waiting is skipped. Event IDs follow
the stored state, so a rerun queues nothing new. When a scheduled evaluation
dead-letters, a later run queues a fresh one, three runs in all for one unchanged
state; the dead-lettered row stays as it is. The runner holds at most one
connection, so the worker pool is 5 × `worker_concurrency` + 5. A failed sweep
ends the worker like any runner error.

## Usage-ledger recovery mode

While no `usage_ledger_state` row has mode `normal` (the ledger is `frozen` or
`reconciling`, or the row is missing), the dispatcher claims a due event only when
its type is on the recovery list in `apps/worker/recovery_mode.go`, or when it is a
`node.publication_changed` event whose operation is a withdrawal (`node.unpublish`,
`node.disable`, `node.revoke` or `node.retire`). Every other due event stays
unleased, keeps its attempts and runs once the ledger is `normal` again (#546).

- Claimed during recovery: `member.entitlement_changed`, `member.grant_revoked`,
  `member.suspended`, `device.authorized`, `device.revoked`, `netbird.device_sync`,
  `members.reconcile`, `billing.reconcile`, `billing.inbox_received`,
  `node.staleness.sweep`, `node.generation_hold.check`, `node.peer.observe`,
  `node.resolver_documents.reconcile`, `node.netbird_routes.reconcile`,
  `dns.publish` and `dns.feed.refresh`.
- Waiting until `normal`: `devices.discover`, `node.reconcile`,
  `fleet.update_created`, `fleet.first_sync_created`, `fleet.update_retry`,
  `fleet.release_support_changed`, `node.updated`, `node.provision.requested`,
  `node.peer.discover`, `release.verify`, `policy.activated`, `fup.evaluate`,
  `fup.member_generation_changed`, `usage.projection_rebuild` (queued by
  `fvpn-usage-admin rebuild-projection`, #593), publish operations, and any type
  on neither list.

The member schedule does not enqueue a waiting type (`devices.discover`) until the
ledger is `normal`, and the policies schedule queues no `fup.evaluate` until then. The node schedule still seeds `node.reconcile`, coalesced to one
undelivered row, and that row waits unleased.

While the ledger is `reconciling` under an open recovery record, the member
schedule also queues the recovery catch-up (#552): one full `billing.reconcile`
run, then, after every page of that run is delivered, one full `members.reconcile`
run. Each page carries `recovery_id` and `run_id`. The schedule checks at its start
and on each `device_sync_seconds` tick; a step with a page still waiting is left
alone, and a step whose runs all ended in a dead letter gets a fresh run.
`fvpn-usage-admin complete-recovery` waits for both steps (#553); see the
[usage restore runbook](../usage/restore-runbook.md#step-5-complete-recovery-completerecovery).

## Worker hold

`fvpn-usage-admin hold-worker` sets the one row in `worker_hold` (migration
`00197_worker_hold.sql`, #581). While it is set, both claim queries skip every
outbox row in any ledger mode. No new event is leased or charged an attempt
until `release-worker` clears the hold. Work already claimed can finish. The hold lives in the database, so a
worker that starts or restarts while it is set stays idle; control keeps serving
requests and the schedules keep queuing their coalesced rows. On an idle poll, and
on its first claim after it saw the hold, the dispatcher reads the row, exports
`fvpn_worker_held` (1 while held) and logs each hold and release once. Setting or
clearing a hold writes `worker.hold` or `worker.release`. Releasing an already
cleared hold writes no event. Even after a lock refusal, verify the owner
and time against the audit history before retrying either command. `fvpn-usage-admin
freeze`, and a `begin-recovery` run straight from `normal`, set the hold in the
same transaction unless it is already set (#598), so a worker started on a
restored database stays idle without a separate step. The restore procedures
require ownership confirmation and reapplication of recorded withdrawals before release. The [usage wiring guide](../usage/WIRING.md#worker-hold)
gives the commands and read-backs.

`fvpn-worker -config control.json` uses the same secret-file/configuration loader.
The `effective configuration` log includes `build` from `pkg/buildinfo`.
`fvpn-worker -version` prints that line and exits 0 without reading
configuration. Run `fvpn-worker -config control.json -check-config` as the
service user to check settings and files offline. In both the nodes and members files,
`netbird_token_file` must point to a file with no group or other permissions.

With the worker stopped, use `-check-connections` to repeat those checks,
test the database connection and run the following checks without changing data.
Both `-check-config` and `-check-connections` reject a remote database host without verified TLS and never connect to it. The packaged systemd units run `-check-config` before each start. A direct start without that check logs one warning and continues to open the database. The walkthrough’s journal step still counts lines containing “without verified TLS”.
The worker revalidates the database URL before opening the feed inventory
pool. A failed revalidation fails the check.
Each mode prints one line per check and exits 1 on any failure, 0 otherwise.
The count explains which jobs can fail even when the worker starts.

- Read NetBird groups with the credentials from `members_config_file` and
  `nodes_config_file`. The worker reads the NetBird group list once per distinct combination of `netbird_url`, `netbird_deployment`, `netbird_token_file` and effective timeout. The timeout is the shorter of `worker_job_seconds` and the adapter timeout (10 seconds for members, `fetch_seconds` for nodes). Failed reads can delay devices, access and publication.
- Read each Stripe price in `price_ids` using `api_key_file`. A bad key or
  mode affects billing jobs. Check individual prices for checkout eligibility.
- Fetch each active threat feed once using `feed_max_removal_percent` from
  `dns_config_file`. Read pages in definition ID order and report by feed
  code, then revision ID. The line names the feed code and result, never the source
  URL. Nothing is stored. Failed refreshes keep the last good list. Without
  one, profiles using that feed cannot be published.
- Send one `HEAD` to the root of each distinct origin in `release_origins`
  within `fetch_seconds`. Only public addresses qualify. An empty explicit port uses port 443. For an international host the worker displays the ASCII form and sends the request using the configured host. Check name resolution,
  certificate trust and reachability before registering a release. A failed
  verification requires signing again under a new release ID.
- Open and close `metrics_address`. At startup the worker opens it before
  dispatch or jobs. `listening address unusable` names the setting and
  reason, including a port already in use. Unsafe addresses are omitted.

NetBird writes and the presence of each release’s files remain unchecked.
See [connection checks](COMPOSITION.md#lifecycle-and-responsibilities).

Its separate metrics/health listener defaults to loopback; keep it private.
Prometheus exports `fvpn_worker_events_total{result}`, `fvpn_worker_active`,
`fvpn_worker_job_seconds`, the persisted `fvpn_worker_dead_letters` count and
`fvpn_worker_held` (#581).
`fvpn_worker_published_exits{control_status,safety_status}` counts published
exits by their node's control and safety status, with a series for each of the
twelve pairs, and `fvpn_worker_published_exits_observed{publication_observed}`
counts them by observed publication state, with a series for each of the five
(#633). The node schedule runner reads both after each cycle, at startup and
then every `min(reconcile_seconds, 60)` seconds, on the one connection it
already holds. They are fleet-wide counts, the same on every worker, so alert on
the largest value across workers with `max()`. While the read fails neither
gauge is exported, and the worker logs `PUBLISHED_EXITS_READ_FAILED` once until a
read succeeds. While the worker hold is set the staleness sweep waits, so a
published exit's node does not turn stale or offline in these counts.
`fvpn_worker_registered_nodes{control_status,safety_status}` counts every
registered node, with or without a published exit, by control and safety status,
with a series for each of the twelve pairs (#658). Enrolling, revoked and
retired nodes are not counted, and a node that has enrolled but not yet reported
counts as `offline` with safety status `unknown`.
`fvpn_worker_registered_nodes_data_health{data_health}` counts the same nodes by
data health as the node detail shows it, with a series for each of the four
values. Control sets it from the latest accepted report and can lower it from
what the node reported, for example when its tunnel probe failed; it is
`unknown` for a node that has not reported.
`fvpn_worker_registered_node_checks{check,status}` counts them by each check in
their latest accepted report and its status, with a series for each of the ten
checks and three statuses. A node keeps its last report's checks while it is
stale or offline, and a check it did not report is not counted. The node
schedule runner reads all three after the published exits, one statement at a
time on the same connection. They are fleet-wide counts, the same on every
worker. While the read fails none of them is exported, and the worker logs
`REGISTERED_NODES_READ_FAILED` once until a read succeeds. While the worker hold
is set the staleness sweep waits, so a node does not turn stale or offline in
these counts either.
`fvpn_worker_outbox_due` counts undelivered outbox events that are due now,
claimed or not, leaving out dead letters, and
`fvpn_worker_outbox_oldest_due_seconds` is how long the oldest of them has been
due, 0 when none is (#636). A claim loop reads both before it claims, at
most every 15 seconds, or every `worker_poll_seconds` when that is longer, one
read at a time across the worker's claim loops and under a 15 second timeout, on
the claim loop's own connection. While every claim loop is busy the values can be
up to about `worker_job_seconds` old. They are fleet-wide values, the same on
every worker, so alert on the largest value across workers with `max()`. While
the read fails neither gauge is exported, and the worker logs
`OUTBOX_BACKLOG_READ_FAILED` once until a read succeeds. While the worker hold is
set, or a recovery mode limits what the worker claims, due events wait and the
oldest due age grows, so an alert on it leaves those times out.
`fvpn_worker_outbox_backlog_read_age_seconds` is this worker's own value, not a
fleet-wide one: the seconds since it last read the backlog successfully, or
since it started when no read has succeeded yet (#644). It is 0 at each
successful read and grows by the worker's own clock between reads, so it keeps
growing while the read fails, and while no claim loop reaches the read because
every one is stuck in a job, when the backlog gauges keep their last values. The
read runs while the hold is set and in the recovery modes, so the age needs no
exception for them. On a healthy worker it stays below the read interval plus
about `worker_job_seconds`.
`fvpn_worker_wal_archiving` is 1 when the database server's `archive_mode` is
`on` or `always` and 0 when it is `off`.
`fvpn_worker_wal_last_archived_age_seconds`, `fvpn_worker_wal_archive_failing`
and `fvpn_worker_wal_archive_failures` give the seconds since the server last
archived a WAL segment, whether its last failed push is newer than its last
success, and its failed pushes since its statistics were reset (#638). The
claim loop that reads the backlog reads `pg_stat_archiver` right after it, under
its own 5 second timeout and with the server's own clock. The age is the value
at the last read plus the worker's own time since then, so it keeps growing if
reads stop. With archiving off only `fvpn_worker_wal_archiving` is exported, and
the age is also missing before the first archived segment after a statistics
reset. While the read fails none of the four is exported, and the worker logs
`WAL_ARCHIVER_READ_FAILED` once until a read succeeds. The gauges describe the
server's archiver, not the backup repository.
`fvpn_worker_retention_purge_last_timestamp_seconds{target}` has one series for
each target that `purge_retained` accepts: `usage_event_payloads`,
`usage_rollups`, `audit_events` and `closed_members` (#646). The value is the
Unix time, by the database server's clock, at which the newest successful purge
of that target started, from the `retention.purge` audit rows, or 0 when the
audit history holds none for it: the target was never purged, or its last
success is older than the audit retention. The claim loop that reads the backlog
reads it after the WAL archiver, under its own 5 second timeout. It is a
fleet-wide value, the same on every worker. Because it is a time and not an age,
`time()` minus it keeps growing between purges, and also when the worker stops
reading. A target whose purge fails keeps the time of its last success. After a
restore it is the newest purge that the restored history holds. While the read
fails no series is exported, and the worker logs `RETENTION_PURGE_READ_FAILED`
once until a read succeeds.
`fvpn_worker_operations{status}` counts the operations in each status that may
need an operator: `pending`, `running`, `failed` and `partially_succeeded`
(#652). `fvpn_worker_operations_oldest_update_seconds{status}` is the seconds
since the operation in that status that changed least recently last changed, and
`fvpn_worker_operations_last_update_timestamp_seconds{status}` is the Unix time
at which the one that changed most recently last changed, both by the database
server's clock and 0 when no operation is in the status. Succeeded and
superseded operations are not read. A failed or partially succeeded operation
stays in its status until it is retried, so its count does not return to 0 by
itself: alert on a new failure with the last update time, and on an operation
that stops moving with the oldest update age. The claim loop that reads the
backlog reads them after the retention purges, under its own 5 second timeout,
through the partial index that migration `00199` adds. They are fleet-wide
values, the same on every worker. While the read fails none of the three is
exported, and the worker logs `OPERATIONS_READ_FAILED` once until a read
succeeds.
`fvpn_worker_dns_profiles{state}` counts the active DNS profiles by whether the
document lookup would serve their resolver document now: `served` or `unserved`,
each 0 when no profile is in it (#654). A profile is served when its publication
head is active and at its active revision and every threat feed revision it pins
is active and inside its validity window, the same conditions as
`LatestPublished` in `internal/dnspublish/store`. It is unserved from an
activation until the worker publishes it, after its head is withdrawn, and once
a feed approval it pins ends or is replaced.
`fvpn_worker_threat_feed_valid_until_seconds{feed_code}` is the Unix time at
which the validity window of each active threat feed revision ends, its
payload's `valid_until`, the earliest when definitions share a feed code; a code
with no active revision has no series. From that time the worker does not fetch
the feed and the profiles that pin it are unserved, so alert on it weeks ahead.
The claim loop that reads the backlog reads both after the operations, under its
own 5 second timeout. They are fleet-wide values, the same on every worker.
While the read fails neither is exported, and the worker logs
`DNS_PUBLICATION_READ_FAILED` once until a read succeeds.
`fvpn_worker_update_targets{state}` counts the active targets of fleet update
batches whose stored progress is still waiting or running, by what each needs
(#656). A target is `needs_attention` when the update batch API marks it as
needing attention: its update failed, rolled back or was blocked, the watchdog
found it applying or checking for longer than the stuck window, or it reported
already current on another release. Otherwise it is `waiting_online` while it
waits for its node, or `in_progress` while it is queued, downloading, verifying,
applying or checking. Each state is 0 when no target is in it. A target that
finished without needing attention, or whose node was revoked or retired, is not
counted, and once a batch finishes its operation's status carries any failure,
so the gauge does not stay raised for an old batch.
`fvpn_worker_update_targets_oldest_phase_seconds{state}` is how long, by the
database server's clock, the target in each state that entered its current phase
earliest has been in it, counted from the batch's creation for a target with no
job yet. The read uses the update batch API's own state and attention rules from
`internal/fleetupdate`, so the counts agree with what the update batch API shows
for each batch. The claim loop that reads the backlog reads both after the DNS
profiles, under its own 5 second timeout. They are fleet-wide values, the same
on every worker. While the read fails neither is exported, and the worker logs
`UPDATE_TARGETS_READ_FAILED` once until a read succeeds.
`fvpn_worker_usage_ledger_mode{mode}` is 1 for the usage ledger's current mode
and 0 for the other two (#660). The ledger is `frozen` from the `freeze` command
of `fvpn-usage-admin`, `reconciling` from `begin-recovery` until
`complete-recovery`, and `normal` otherwise. While it is not `normal`, workers
claim only the outbox work that recovery allows, and fair-use sweeps and the
scheduled member work that waits for recovery do not run.
`fvpn_worker_usage_ledger_mode_seconds` is the seconds, by the database server's
clock, since a freeze, `begin-recovery` or `complete-recovery` last set the
ledger state, or since the migration that created the ledger when none has run.
A repeated freeze sets it again. It is the age at the last read plus the time
since that read, so it keeps growing if the reads stop. The claim loop that
reads the backlog reads both after the update targets, under its own 5 second
timeout. They are fleet-wide values, the same on every worker. While the read
fails, or the ledger row is missing, neither is exported, and the worker logs
`USAGE_LEDGER_READ_FAILED` once until a read succeeds.
`fvpn_worker_billing_inbox{status}` counts the billing provider webhook events
in the inbox that the worker has not applied yet, by `pending`, `processing` and
`failed` (#662). Control stores each signed webhook as `pending` and queues a
`billing.inbox_received` event for it. The worker's billing job claims the
webhook as `processing` and applies it to the member's subscription and
entitlement, or marks it `failed`. The dispatcher retries a failed event with
backoff, and once its dispatch is dead-lettered the webhook stays `failed`; the
billing guide calls one that stays failed an anomaly to look into. A failed
webhook's `last_error_code` says why: `MEMBER_ALREADY_SUBSCRIBED` when it would
bind a second paid subscription while the member's primary subscription is
active, for example after the member paid two checkouts before either
subscription bound, and `BILLING_SYNC_FAILED` for any other failure (#697). The
dispatcher retries the first kind like any other failure, so it binds on a
retry if the other subscription stops being active first, for example after it
is canceled and refunded. `fvpn-billing-inventory` lists such a subscription as
`manual` while the other one is active, and as `replay` once it is not, so
`-replay` can queue its binding after the dispatch was dead-lettered.
`fvpn_worker_billing_inbox_oldest_seconds{status}` is the seconds, by the
database server's clock, since the oldest event in each status was received. A
status with no event reads `0` on both. The claim loop that reads the backlog
reads both after the usage ledger mode, under its own 5 second timeout, through
the partial index on unapplied inbox events. They are fleet-wide values, the
same on every worker. While the read fails, neither is exported, and the worker
logs `BILLING_INBOX_READ_FAILED` once until a read succeeds.
`fvpn_worker_db_pool_max_connections` is the size of the worker's database
connection pool, 5 × `worker_concurrency` + 5 (#664).
`fvpn_worker_db_pool_connections{state}` counts its connections in use
(`acquired`), waiting in the pool (`idle`) and being opened (`constructing`).
`fvpn_worker_db_pool_acquires_total` counts the connections the pool handed out,
`fvpn_worker_db_pool_waited_acquires_total` those that found no idle connection
and waited for one to be released or opened,
`fvpn_worker_db_pool_acquire_wait_seconds_total` the seconds they waited, and
`fvpn_worker_db_pool_canceled_acquires_total` the acquires whose caller's
context ended before they got one, which never reached the database. Opening a
connection counts as waiting, so the waits also grow while the pool fills after
startup. They are read from the pool at each scrape, so each worker exports its
own pool, and its counters start from `0` when it starts. Control exports the
same metrics for its own pool as `fvpn_control_db_pool_*`.
`fvpn_fup_mode_override{engine="policies",mode}` is 1 for the fair-use mode
override the worker loaded from the policies file (#575).
Dead letters are also visible through the Admin audit endpoint and this read-only
operator query (run with an appropriate database identity):

```sql
SELECT id, event_type, attempt, dead_lettered_at, last_error_code
FROM outbox_events
WHERE dead_lettered_at IS NOT NULL
ORDER BY dead_lettered_at, id;
```

SIGTERM/SIGINT cancel handlers and drain work under the shutdown timeout. A job
that did not establish completion remains leased for recovery; shutdown never
manufactures delivery. `worker.Open` merges all registered domains before any claims; duplicate events
fail startup. The application supervises both dispatcher and domain runners.

Dead-letter audit references use contract resource types (D-029). Existing contract
names are kept; aliases map explicitly: `node-incarnation → node`,
`device → member_device`, `billing_session → checkout_session`,
`fleet → fleet_config`, `fleet_update → update_batch`. The aggregate UUID is
preserved. The actor is `system` with the dispatcher's process UUID.

Dead-lettering is always terminal (D-040). An unmapped aggregate type, including
`billing_inbox`, uses the seeded singleton audit resource
`fleet_config:00000000-0000-0000-0000-000000000001`. Its allowlisted diff contains
`dead_lettered`, `aggregate_type` and `aggregate_id`, subject to the audit helper's
normal redaction. No event payload or provider error is copied into the diff.
The fenced terminal update and audit append commit together, just as for known
resource types; an unknown mapping never causes an endless retry loop.

After a fallback commits, it emits a structured `AUDIT_RESOURCE_TYPE_UNKNOWN`
error with only the event UUID as identifying context and increments
`fvpn_worker_events_total{result="dead_letter_mapping_error"}` as well as the
normal dead-letter metrics. Aggregate values are not logged or used as metric
labels. A stale claim or repeated completion attempt cannot add another audit,
mapping signal or terminal count. The existing lease checks and transactional
rollback still apply if persistence fails.
