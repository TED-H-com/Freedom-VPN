# Node control and worker wiring

References: Project Spec §5–7, §13.1–2/10, §14.4–5, §15.3, §16.1–3,
§17.1. The current OpenAPI contract takes precedence over older service docs.

## Composition and operation list

`nodes(),` is the single registration line in each process's `Domains()` list.
`apps/control/wire_nodes.go` builds `internal/nodes/httpwire` once using the
process-owned pool, configuration and logger. Its `Built` supplies the strict
handlers, PKI authenticator and enrollment credential middleware to the
[D-026 composition seam](../control/COMPOSITION.md). The framework owns both
listeners, routing, response tracking and request IDs. All command handlers reuse
`httpapi.Transaction`, set durable resource references, and implement replay.
Standalone service callers retain their existing transaction/idempotency APIs.

Node-domain tests compose only core operations/audit and node handlers (D-039).
Their unregistered member routes do not describe the production binary:
`apps/control/handlers.go` also registers `members()` and `usage()`.
`wire_members.go` installs `httpadapter.Handlers.GetMemberSelf` and
`ListMemberDevices` from `internal/members/httpadapter/reads.go` for
`GET /member/me` and `GET /member/devices`; `wire_usage.go` installs
`UsageHandler.GetMemberUsage` for `GET /member/usage`. The control binary
uses this production `Domains()` list through `control.Servers`.

The following transitional 501 handlers are removed:

| Operation | Behavior |
|---|---|
| `getFleetConfig`, `updateFleetConfig` | Admin fleet lease ceiling: GET with strong ETag; PUT with If-Match/idempotency returns 200 and commits one `fleet_config.update` audit, with no asynchronous operation. Existing leases retain their signed value. |
| `createEnrollment`, `getEnrollment`, `revokeEnrollment` | Issue a hash-only token, read its state, revoke unused tokens. Replayed creation never returns plaintext. |
| `enrollNode` | CSR proof, durable incarnation/certificate/provisioning operation; same proof returns the original certificate. |
| `consumeAgentBootstrap` | Authenticated single delivery: 409 not ready, one 200, then 410 consumed; expired undelivered material returns 410 expired. |
| `renewAgentCertificate` | New CSR and serial with bounded older-serial overlap; same renewal ID replays. |
| `listMemberExits` | `GET /api/v1/member/exits` pages visible exits by immutable exit ID. A rename or removal of the previous page’s last exit does not move the cursor. Cursors carry version 2. Version 1 returns `HTTP 400 MALFORMED_REQUEST`. The default limit is 50 and the allowed range is 1–100. Pass `next_cursor` as `cursor` for the same member until it is null. |
| `listNodes`, `getNode` | Registry views include the current fleet job summary. Node detail projects current exit `group_ids`, reported DNS document evidence, check diagnostics, `identity_conflict` (D-072), and per-incarnation `usage_outbox` (`node_incarnations.usage_outbox` + `usage_outbox_observed_at`, migration `00189`, SECOPS-19 / D-075 / D-077 §2). |
| `createAdminGroup`, `listAdminGroups` | Immutable groups, unique code/name, exact code filtering and cursor pages; creation has an idempotent 201 receipt and `group.create` audit. |
| `getResolverDocument` | mTLS node/current-incarnation issuance authorization, exact canonical bytes, digest ETag and a current/previous-generation window. Publisher and compiler integration status is described below. |
| `updateNode`, `revokeNode`, `retireNode` | Strong If-Match under transaction locks; metadata 200 or pending operation 202; retirement retains history. |
| `setNodePublication` | All three intents use `exits.Service.SetPublicationTx` inside the HTTP command transaction; 202 returns the pending publication operation. |
| `getDesiredState` | Signed state from DB policy and D-030 entitlement readers, explicit release allowlist, authorized `NodeUpdateIntent`, whole-envelope ETag and 304. Published state includes eligible member policies. |
| `renewServingLease` | Signed 24-hour default maximum (60 s D-067 cap for a published, registered node that is not provisioning-ready, whose mapping is frozen, or while the usage ledger is `frozen` or `reconciling`, and only when 60 seconds is shorter than the fleet maximum), bounded member grants only while the ledger is `normal`, natural renewal-ID replay without restarting deadlines (refused with `usage ledger recovery in progress` while the ledger is not `normal` and the stored envelope has member grants), and transactional `ObserveEndpointTx` cloned-identity check (D-072). |
| `submitObservation` | Immutable deduplicated receipt, transactional `ObserveEndpointTx` cloned-identity check (D-072), then `SubmitObservationTx` and `ObserveReportTx` in the same transaction, fleet lock before node lock. |
| `listReleases`, `registerRelease` | Immutable signed manifests; runtime registration requests artifact verification and returns 202. |
| `createUpdateBatch`, `getUpdateBatch`, `retryUpdateBatch` | Immutable all-nodes snapshot, original acceptance replay, cursor targets, new retry attempts. |
| `submitUpdateResult` | Durable 202 ACK; identical result replays, changed payload returns 409 ACK_CONFLICT with retained conflict evidence. |

Fleet configuration uses the same `nodes()` handler registration and generated
admin-session/CSRF boundary. Its command transaction locks the singleton before
checking `If-Match`, changes only the lease ceiling and resource metadata, then
commits the audit and idempotency reference together. The audit ID is the command
reservation ID; allowlisted `changes.after` also retains the original version and
timestamp so a replay never substitutes a later fleet value. Keep audit retention
at least as long as command retention (defaults: 180 days and 7 days); a missing
receipt fails closed. Both audit snapshots include the maximum even on an
accepted same-value write. No operation or outbox event is needed for this local
200 response. See [the admin resource semantics](README.md#admin-fleet-configuration-d-065-145-163).
If the singleton is absent, GET returns the issuer's 86400-second default with
version `0` and `updated_at` at the Unix epoch, without writing. A subsequent PUT
with `If-Match: "0"` creates it with the table's fail-closed release defaults and
returns version `1`; an existing row normally starts at version `1`.

Agent keys now join the same command transaction as their domain writes (§14.5).
The transactional entry points delegate to the existing implementations rather
than duplicating ingestion logic. Natural report/result/renewal IDs continue to
work without a key.

| Keyed operation | First acceptance | Replay source (no writes) |
|---|---|---|
| `submitObservation` | `SubmitObservationTx`, 202 receipt, node resource | `node_observations.received_at`, authenticated node/incarnation + report ID |
| `submitUpdateResult` | `SubmitResultTx`, 202 receipt, node resource | Stored `update_results.ack`, authenticated node/incarnation + result ID |
| `renewServingLease` | `RenewTx`, 200 envelope, node resource | `leases.ReadRenewal`, the original `serving_leases.envelope` |

Receipts have no synthetic operation. When a lease replay is returned, it preserves
the original lease ID, expiry and signature. While the usage ledger is `frozen` or
`reconciling`, a replay whose stored envelope has member grants is refused with
`DEPENDENCY_UNAVAILABLE` and `usage ledger recovery in progress`; an envelope with no
members is still returned as stored. `RenewTx` holds node/member/entitlement SHARE locks
until the HTTP command commits; any command failure rolls back the lease,
member grants, audit and HTTP key together. The contract renewal route is
`POST /api/v1/agent/lease-renewals`.

Every API response passes through `apierr`/response tracking. Secret responses use `no-store`; resolver documents use `private, max-age=0` as required by D-056.
Certificate authentication uses the verified TLS certificate, current incarnation,
certificate history, effective validity, and independent revocation journal.
`X-Node-ID` and proxy certificate headers cannot select identity. The internal
principal ID selects the authenticated public certificate serial for renewal and
bootstrap; no private key is retrieved or transmitted.

## Publication transaction and remaining boundaries

`SetNodePublication` passes the authenticated principal scope, central request ID,
raw `If-Match` and decoded request to `exits.Service.SetPublicationTx` for
`published`, `unpublished` and `disabled` (§5.2, §14.5). The existing command wrapper
acquires the fleet lock before the service locks nodes and exits. It advances node
and exit resource versions and desired configuration generation once per accepted
command, creates the operation, enqueues `node.publication_changed`, and writes
the `exit:<uuid>` audit event through the core builders. `httpapi.SetResult`
completes the HTTP idempotency record in that same transaction. Replay reads the
stored operation without changing publication or advancing versions again.

Publishing creates `node.publish` with required pending steps `agent_policy`,
`netbird_route_readback` and `data_path_probe`. Unpublishing and disabling create
`node.unpublish` and `node.disable`; their data-path probe is explicitly not
required. These are pending operations, not proof of applied forwarding or routes.
The Tx method uses only the caller's transaction and its clock, so its service
receives the runtime pool and no compiler or NetBird adapter. The request performs
no external calls. Compilation on the following agent desired-state request uses
the merged DB readers and `fup.BuildNodeMemberRatePolicy`; unpublished and disabled
states have no member policies.

Only the explicit DNS configuration and release-support policy fail-closed 503s
remain in `internal/nodes/httpwire`. Publication acceptance is covered by
`TestAT08_HTTPPublicationIntentsReplayAndPreconditions` and command atomicity by
`TestAT08_HTTPPublicationRollsBackWithCommand`.

The contract contains no batch cancel operation or enrollment collection GET.
None is invented. Existing batch cancellation on revocation/retirement remains.
`UpdateTarget` includes both required booleans; `NodeUpdateSummary` has no such
fields in the current contract. The production worker now handles
`node.publication_changed` through `exits.Service.ExecuteOperation`, using the
runtime compiler and real NetBird adapter bridge. It returns the operation ID as
its durable receipt. Successful or superseded operations replay without effects;
a completed central withdrawal with an offline node retains `partially_succeeded`
until the original installation confirms forwarding is off.

The `agent_policy` step binds the operation to an installation through
`incarnation_id`. First enrollment binds pending capacity and member-group
changes queued before enrollment. A pre-upgrade row or a write by an older
process during a rolling restart can lack this binding. Control restores it
when it can prove which installation the work belongs to. Otherwise it
supersedes outstanding publication work and queues the exit’s current intent
unless equivalent bound work is already pending or running. A withdrawal
already at `partially_succeeded` stays there if the installation cannot be
proven. A replacement installation cannot acknowledge the old operation.

On first use of an enrollment token, control takes the publication lock
before locking the fleet row. Re-enrollment waits for route work in progress.
It supersedes pending, running or failed publication and policy changes for
the old installation. If any superseded publication lacked a binding, control
queues the exit’s current intent. Partial withdrawals and identity cleanup
stay with the original installation.

Worker replay, publication checks and observation handling can restore a
missing binding. For `node.update` a single installation is sufficient.
Otherwise the operation and its matching outbox events must be no older
than both creation of the current installation and consumption of its
enrollment token. Every other installation must predate the operation and
have been revoked by then. See `internal/nodes/operation_binding.go`.

The spec has no §8.4; the applicable §8.1–3 were read. Its AT10 concerns network
isolation; lease-window evidence here corresponds to §16.3/AT29, not an AT10
packet-level pass.

## Worker jobs and read-back

`apps/worker/jobs_nodes.go` builds its registry and clients once from
`Dependencies.Pool`, `Dependencies.Config` and `Dependencies.Logger`. `NodeJobs`
also accepts explicit dependencies for integration tests. No domain opens a pool,
reads environment variables, or starts a listener/dispatcher/goroutine during
construction. `Built.Runners` supplies `RunNodeSchedule` to the process supervisor.

The nodes build creates one `Runtime.DesiredStateCompiler()` and shares it with
the publication executor and member jobs through `Built.Context` and
`membersruntime.WithCompiler`. All context decorators run before dispatch, so
this does not depend on domain build order or change the D-026/D-045 domain list.
The compiler uses the nodes signing provider, `desired_state_seconds`, and
`dns_resolver_ipv4` / `dns_resolver_ipv6`, with the DB entitlement and policy
readers. The members registry keeps ownership of `device.authorized`,
`device.revoked`, `member.entitlement_changed`, and `member.suspended`: after
NetBird authorization read-back, it recompiles affected node policies and records
an audit receipt before acknowledging the event. Compilation failure retries
without acknowledging success. A compiled generation is desired state; applied
generation and node operation steps still require agent observations (§14.5).

| Event | Durable evidence and external calls |
|---|---|
| `node.publication_changed` | Validates the operation/node and current claim, then runs the exits executor for publish/unpublish/disable/revoke/retire. After checking the binding, the executor supersedes a `node.publish`, `node.unpublish` or `node.disable` for another installation or one that contradicts the exit's current `publication_intent` in every ledger mode. A failed one moves to `running` and then `superseded`. While the usage ledger is not `normal`, the dispatcher claims this event only for a `node.unpublish`, `node.disable`, `node.revoke` or `node.retire` operation; a publish event waits unleased until the ledger is `normal` (#546). Publication requires agent policy ACK, route/group/policy read-back and stored data-path probe evidence before `active`/`succeeded`. Unpublish and disable remove the targeted route and access policy even offline. Revoke and retire withdraw only the revoked installation’s route. A missing ACK from the original installation stays unconfirmed. Revoke/retire additionally require confirmation that the setup key is revoked or absent and the peer is absent in `netbird_identity_cleanup` before finalization. |
| `node.provision.requested` | `CreateNodeSetupKey(operation_id)` locates the stable name and saved ID before creation. The adapter ensures the shared staging group plus an empty per-enrollment correlation group (D-055), creates a one-off/usage_limit=1/non-ephemeral key with 86400-second external expiry, and GETs it to verify settings. Only then is bounded AES-GCM ciphertext stored and `netbird_setup` advanced; the same transaction seeds/coalesces `node.peer.discover`. |
| `node.peer.observe` | Every deduplicated observation enqueues this job. A reported or previously bound ID goes through `EnsureNodePeer` read-back; an absent, unbound ID schedules/coalesces discovery. Baseline readiness and `node_policy` still depend on the latest report's safety and generation ACK. Frozen/revoked incarnations are acknowledged without external work. |
| `node.peer.discover` | D-055 management-only correlation via `DiscoverNodePeer(operation_id, node/incarnation)`, under the deployment lock and claim/identity fence. Confirmed binding and temporary-group cleanup precede the central `peer_id`, audit evidence and `peer_readback` commit. No hostname, address or timing inference. |
| `release.verify` | `VerifyRelease` with `HTTPSFetcher` streams both architecture artifacts with size/hash/origin checks. Fenced terminal verification persists success or failure evidence; failed verification never marks its step successful. |
| `node.reconcile` | `ReconcileGenerationHolds`, then `fleetupdate.Reconcile`, then expired-bootstrap erasure, then a successor after the full `reconcile_seconds`. |
| `node.resolver_documents.reconcile` | Reads the eligible document through the DNS publisher's reader, pages current signed states with differing references, and recompiles them under the claim/fleet/node locks. Issuance and the new signed state commit together. No external network calls. |
| `node.netbird_routes.reconcile` | Calls `exits.Service.ReconcileNetBird` (#543): pages of 200 exits, one NetBird read per deployment per page, then one transaction per non-empty page under the fleet lock and the page's node locks in id order. Writes the exit's `external_bindings` `sync_state` (`synced`, `drifted` or `error`), `observed_hash`, `last_verified_at` and `last_error`, and replaces only the `netbird_route`, `netbird_route_config` and `netbird_route_evidence` elements of `nodes.drift`. Never changes `publication_intent`. Schedules a delayed successor under the claim and fleet lock; errors return for retry. |
| `node.staleness.sweep` | Uses accepted central receipt age to sweep node status, with stale threshold `min(90s, online_seconds)` and offline threshold `online_seconds`. Its independent claimed chain schedules a delayed successor under the claim and fleet lock; errors return for retry, and scheduling can delay a transition. |
| `fleet.update_created`, `fleet.first_sync_created`, `fleet.update_retry`, `fleet.release_support_changed`, `node.updated` | Reconcile persisted fleet state and seed/coalesce the periodic chain. Desired state is compiled when the authenticated node polls. |

The supervised runner seeds all four chains immediately at startup
and checks for missing chains every `min(reconcile_seconds, 60)` seconds. Fleet
reconciliation retains its configured successor delay; resolver-document delivery,
NetBird route reconciliation and the independent staleness sweep each use the bounded cadence. Fleet locking coalesces seeds from
multiple processes and event-created successors. Runners only enqueue; the shared
dispatcher claims and completes work. Enqueue failures return to the supervisor;
cancellation stops the runner. Reconciliation never guesses success for
stuck/offline jobs.

Readiness describes the node's fail-closed baseline and acknowledgement of its
desired generation (§5.1, §6.1); it is separate from management peer discovery
and member admission. An unpublished or disabled node may report `ready`,
`safety_status=passed`, `data_health=healthy|degraded`, forwarding off and a null
`netbird.peer_id`; `lease`, `qos` and `source_binding` may remain `not_run`.
The store retains readiness when the baseline checks pass and a nonzero applied
generation acknowledges the current desired generation. The worker requires
this report to remain the latest observation before recording `node_policy`.
Failed safety or missing/behind generation stays `applying`. A reported peer ID
still requires management read-back; a later null report never clears an existing
binding. Null IDs schedule discovery without fabricating `peer_readback`
completion. Device/member admission still requires its verified peer bindings;
`CheckPublishable`, serving eligibility and publication execution/probe gates
are unchanged. D-055 now discovers the management peer even when the agent
cannot report that ID.

The adapter creates `fvpn-enroll-peer-<hash>` with the stable enrollment operation
ID and records its group binding as `enroll-peer:<operation_id>`. It is empty at
creation and is never a policy, route or DNS nameserver group. The setup key's `auto_groups` must
contain exactly that group and `fvpn-unpublished-nodes`. Discovery requires one
group peer, one setup-key use, and a non-ephemeral peer without a user owner.
The adapter records the normal `node:<node>:<incarnation>` binding, detaches the
correlation group from the consumed key, empties and deletes it with read-back;
the shared staging group and membership remain. An interrupted cleanup resumes
from the recorded binding. Revocation also removes the correlation group and
cleans adapter bindings even if the central incarnation projection was interrupted.

A single `node.peer.discover` event per incarnation is seeded by successful key
provisioning and by an unbound null-peer observation; the fleet lock coalesces
both sources. It uses `worker_attempts`, `worker_backoff_seconds` and
`worker_backoff_max_seconds` from the existing dispatcher. An unused key or zero
peers retries with bounded backoff. Exhaustion leaves a failed `peer_readback`
step/operation and a dead letter; later heartbeats cannot reset that budget.
Multiple peers, repeated key use, a user/ephemeral peer, or a policy/route/nameserver-linked
correlation group produces a permanent mapping freeze for this incarnation,
failed node provisioning/safety, a safe reason on the operation and an audit
row. That event is acknowledged as a persisted terminal classification, never a
successful peer binding. Heartbeats remain accepted but cannot erase the freeze
or diagnostic. Operator recovery requires revocation and an authorized new
incarnation; no automatic unfreeze occurs. Each discovery rechecks the current,
unrevoked enrollment under the claim before management calls and before recording
the adapter binding, then fences the central projection again after read-back.
A consumed key may have management state `overused` (the one-off limit has been
reached) or expire while the peer remains enrolled; exactly one use is accepted,
while a revoked key is rejected. See the [adapter protocol](../../internal/netbird/DISCOVERY.md).
Previously issued one-group keys cannot prove this correlation retroactively;
those attempts require explicit revocation and a new authorized enrollment.
The lab must consume the product-issued two-group key, not a manually supplied
setup key or a peer mapping inferred from a name/address.

`nodes.NetBirdBindings` aliases `devices.NetBirdBindings`, sharing the
[member/device binding convention](../members/README.md#netbird-binding-and-lock-namespace-convention):
provider `netbird`, reversible encoded keys, JCS SHA-256 resource UUIDs and
PostgreSQL deployment session-lock namespace 119. HTTP calls never hold a SQL
request transaction.
Transport loss after remote key creation may make the one-time secret unavailable:
the worker fails visibly and requires explicit enrollment recovery, never another
automatic key creation. No real NetBird deployment or device behavior is claimed.

Publication uses `httpwire.PublicationAdapter` because `netbird.Client` has a
different method set from `exits.NetBirdAdapter`. It resolves the current
incarnation and deployment, maps member-group UUIDs through `EnsurePaidGroup`,
and calls `Client.PublishExit`. The client preserves stable route bindings,
manual exit selection and source addresses, and reads back group/policy/route
writes. `ReadExitState` independently uses `ReadObservedState`, checks route
identity, peer, groups and forwarding options, and hashes actual read-back.
For unpublish and disable, `WithdrawExit` deletes the route and access policy and confirms their absence.
It does not revoke the node's identity. The bridge matches the client's reserved
stable route name after a binding is deleted, with an integration test against
that client's implementation. It has no raw HTTP bypass and sanitizes failures
before they can become public operation messages.

The executor returns failed outcomes as an operation with a nil Go error. The
job uses the dispatcher's configured `worker_attempts` budget: a failed execution
remains `running` only when `event.Attempt` is below that budget, with failed
step/error evidence retained for the next retry. At or above the budget it stays
`failed` and still returns a job error, so D-040 dead-lettering leaves no delivery
receipt or false claim of progress (§14.5). If the worker dies after that failure,
the dispatcher's exhausted redelivery dead-letters without executing again.
Recovery requires an operator's fresh publication command with a new idempotency
key and current `If-Match`; the failed operation and evidence remain unchanged.
The job never fabricates observation.
A partial offline withdrawal is a completed central action with an unconfirmed
agent step, so replay does not repeat its external effects. The fake-adapter
worker tests and the real-client/local-HTTP test prove these orchestration paths;
they do not prove real NetBird deployment behavior or packet forwarding.

Enrollment revoke/retire commands now enqueue one `node.publication_changed`
event bound to the revoked installation, with the operation's desired generation,
standard withdrawal steps and required `netbird_identity_cleanup`.
Under the node’s publication lock the adapter calls `ReadRoutes` to read
the route list in one request. This withdrawal needs no peer, nameserver
or policy list. The worker preserves a route known to belong to a replacement
and refuses uncertain ownership. If both peer IDs for the route and the
revoked installation are empty, the node must still point at that
installation, be revoked or retired and have a disabled exit.

For an absent route or one owned by the revoked installation,
`WithdrawRevokedRoute` checks the binding and stable name again under the
deployment lock. It removes only the observed route, and only if its ID
and owning peer still match. Conflicting bindings or names, a changed ID
or owner and a route that appeared after an observed absence all stop
withdrawal. An already absent route needs no deletion. The adapter uses
the same route-only read to confirm absence before identity cleanup.

Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again.

Cleanup for an earlier installation leaves the replacement’s route binding
and observed publication state alone. `httpwire.RevocationAdapter` limits `RevokeNodeSetupKey` (including stable-key
lookup), `EnsureNodePeer` and `DeletePeer` to that installation. It verifies
key revocation or absence and peer absence. If the temporary enrollment
group still exists, `RevokeNodeSetupKey` checks the policy, route and
nameserver lists for references to it before removing it. Failure here can
leave identity cleanup unfinished after route withdrawal. Nodes revoked
before peer read-back use the configured NetBird deployment. Cleanup records a system audit event and its reference on the
required step under the current claim. Failure records an unconfirmed failed
step, follows the same attempt budget, and cannot finalize the operation.
Offline withdrawals finish `partially_succeeded` only after route and identity
read-back, preserving the unconfirmed agent step. Terminal event replay does
not repeat external work. Real-client/local-HTTP tests cover key/peer read-back;
fake-route tests cover retry recovery, exhaustion, replay and lost claims.

The `node.routes.withdraw` / `node.peer.withdraw` producers and registrations
are removed. Before upgrading an existing deployment, drain their queued work
with the previous worker while old revocation producers are stopped; resolve
any dead letters before switching. This change does not rewrite historical
events or claim they ran through the new executor.

The dispatcher records final delivery under its fenced claim. Release,
bootstrap and identity cleanup mutations also check the claim again in their
local transactions. Publication checks its claim before execution and when
retaining a retryable failure. The exits executor owns its step transactions and
honors the job context; those transactions do not yet accept the outbox claim
token. This wiring does not claim per-step zombie-worker fencing for that executor.

## Configuration

The central configuration's required `nodes_config_file` points to a strict JSON
document consumed by both domains through `Dependencies.Config.NodesConfigFile`.
Only the binary's central loader interprets the corresponding
`FVPN_NODES_CONFIG_FILE` environment override. Missing, malformed or unreadable
configuration/credentials fails startup with `config.SettingError` naming
`nodes_config_file`; there is no request-time configuration fallback.
Do not put key material or bearer tokens in JSON. Provision the local
FileProvider vault and public CA certificate explicitly; this development provider
is not a production HSM or independent anti-rollback appliance.

| JSON key | Requirement |
|---|---|
| `provider_directory`, `ca_certificate_file`, `ca_key_id` | Existing vault, public CA PEM and provider-held key reference. Never initialize a new authority silently. `ca_certificate_file` holds exactly one certificate. |
| `retired_ca_certificate_files` | Optional, at most four earlier node CA certificate files, one PEM certificate each, with no file or certificate listed twice or repeating `ca_certificate_file`. Node certificates from a retired CA still authenticate and renew onto the active CA, which issues every renewal and enrollment; a retired CA never issues. Absent outside a [node CA rollover](../pki/rotation.md#node-ca-rollover) (#624). |
| `certificate_seconds`, `renewal_overlap_seconds` | Explicit certificate lifetime and nonnegative overlap less than lifetime. |
| `bootstrap_seconds` | Explicit local one-time delivery lifetime, independent of NetBird's external lifetime. |
| `installer_seconds`, `preinstalled_seconds` | Defaults 900 and 604800 seconds. Each must be between 60 and 2,592,000 seconds inclusive. |
| `authorization_seconds`, `online_seconds`, `stuck_seconds` | Explicit fleet authorization, online, and watchdog windows. `online_seconds` is the offline threshold of `node.staleness.sweep`; that sweep's stale threshold is `min(90s, online_seconds)`. |
| `reconcile_seconds`, `fetch_seconds`, `desired_state_seconds` | Explicit reconciliation, HTTP fetch, and desired-envelope durations. `reconcile_seconds` is the full `node.reconcile` successor delay, and `min(reconcile_seconds, 60)` is the bounded cadence shared by the staleness sweep and resolver reconciliation. |
| `release_origins` | Exact HTTPS origins for immutable manifests/artifacts. |
| `egress_probe` | Optional fleet-wide D-058 object: 1–4 unique literal-IP TCP targets (`address`, `port`, `protocol`), optional `timeout_ms` 100–10000 (contract default 2000). Absent by default. Signed with desired state before cache comparison. |
| `dns_resolver_ipv4`, `dns_resolver_ipv6` | Fleet-wide designated resolver address arrays, validated by family; at least one address across the two arrays is required. No production default. |
| `netbird_url`, `netbird_deployment`, `netbird_token_file` | Adapter `/api` HTTPS URL, deployment scope and bearer-token file. |

Use regular files of at most 1 MiB each for the active and retired node CA certificates. Diagnostics identify a retired certificate by its index in `retired_ca_certificate_files`.

Before registering a release, run `fvpn-worker -config /etc/fvpn/control.json -check-connections` with the worker stopped and its environment set. Each distinct `release_origins` entry gets a `release storage <host>` line when the host is safe to display. An empty explicit port uses port 443. For an international host the worker displays the ASCII form and sends the request using the configured host. The download dialer accepts only public addresses. One `HEAD` to the origin root within `fetch_seconds` checks DNS, TLS and reachability. Any HTTP response suffices. Check the release files separately. Storage failure permits startup but can cause final verification failure, requiring a new release ID and signature.

A complete **TEST ONLY** configuration shape follows. Provision the vault, CA
key and certificate first; replace the test key reference with that provider's
returned key ID. The non-default time windows below are test values, not approved
production settings.

```json
{
  "provider_directory": "/var/lib/fvpn-control/signing",
  "ca_certificate_file": "/etc/fvpn-control/node-ca.pem",
  "ca_key_id": "test-ca-key-reference",
  "certificate_seconds": 86400,
  "renewal_overlap_seconds": 300,
  "bootstrap_seconds": 300,
  "installer_seconds": 900,
  "preinstalled_seconds": 604800,
  "authorization_seconds": 300,
  "online_seconds": 180,
  "stuck_seconds": 600,
  "reconcile_seconds": 30,
  "fetch_seconds": 30,
  "desired_state_seconds": 600,
  "release_origins": ["https://releases.example.invalid"],
  "dns_resolver_ipv4": ["100.64.0.53"],
  "dns_resolver_ipv6": ["2001:db8::53"],
  "egress_probe": {"targets": [{"address": "192.0.2.80", "port": 443, "protocol": "tcp"}], "timeout_ms": 2000},
  "netbird_url": "https://netbird.example.invalid/api",
  "netbird_deployment": "test-deployment",
  "netbird_token_file": "/etc/fvpn-control/netbird-token"
}
```

Resolver addresses come only from this deployment configuration, never a policy
revision payload. The node compiler receives them through
`desiredstate.WithDNSResolvers(ipv4, ipv6)` (see [README §6](README.md#6-desired-state-and-lease-decisions-follow-up-2)).
Both families participate in desired-envelope cache validation; changing either
invalidates the stored ETag. These are fleet-wide settings, with no per-node
override. A single-family deployment may omit the other array.

The fleet's `max_offline_lease_seconds` remains authoritative, default 86400.
Release trust is independently pinned in the vault and reloaded at each manifest
authorization, so an already constructed service cannot retain revoked trust.
Node trust bundles exclude central-only ledger-epoch keys. No release private
key is loaded. Mutable configured files require controlled provisioning and
process restart except the provider's current key/revocation ledger.

## Evidence interpretation

`needs_attention` is the stored watchdog flag OR failed/rolled_back/blocked OR
already_current without the target observed release. `unconfirmed` requires a
matching executing incarnation/generation and a central observation receipt
strictly after issuance and no older than the latest result. Unbound jobs remain
unconfirmed. Batch mapping, `Evidence` and `NodeVersionView` share the SQL
predicates. `ObserveReportTx` retains the actual receipt time instead of substituting
a later processing timestamp. No new evidence migration is needed.

D-048 `UpdateTarget.policy_generation` and `policy_refs` come from the accepted
result selected by the latest job's `observed_evidence.result_id`. `GetBatch`
joins that result in its existing cursor-page query, sharing `Evidence`'s lookup
semantics without a query per target. Missing result/history is explicit JSON
null. Reported `"0"` and known empty references `[]` remain values. Neither a
newer desired state nor a late historical result replaces accepted evidence.

Integration coverage lives under `internal/nodes/httpwire` and uses the real
httpapi middleware, test CA, isolated PostgreSQL databases and local HTTP fakes.
It covers enrollment replay/conflict/reinstall, one-time bootstrap, certificate
revocation/overlap expiry, snapshot stability and first sync, update-result
conflicts, observation dedupe and confirmation, signed control state/ETags,
lease deadlines and replay, NetBird setup read-back/retry, peer readiness, external
key/peer withdrawal and worker fencing.
Full packet isolation, throughput, real arm64 execution and native client
compatibility still require their separate labs.

The composition tests also exercise missing settings (including ignoring ambient
environment in domain builds), immediate/coalesced reconciliation seeding and
cancellation. A subprocess test runs both actual binaries with the production
member and node domains registered, enrolls over TLS, consumes bootstrap over
mTLS once, observes durable scheduled work and verifies clean SIGTERM shutdown.

D-039 limits domain integration tests to core plus the domains under test; only
composition and binary tests use the production `Domains()` list. Shared helper
`internal/nodes/nodestest.New(t, nodestest.NetBird{})` writes a strict **TEST ONLY**
configuration, ephemeral CA/vault and synthetic token under the test's private
disk temporary directory. Its default NetBird URL points at a local TLS fake that
rejects unexpected calls. Tests that exercise adapter requests pass their own
local TLS fake URL, deployment and token file and configure trust for it. The
returned `Path` supplies `NodesConfigFile`; `Nodes.CACertificateFile` supplies the
agent listener CA. The helper has no dependency on either application, changes
no environment variables, and adds no production defaults.

The HTTP desired-state path reads `NewDBPolicyReader(tx)` and
`NewDBEntitlementReader(tx)` in the same fleet-before-node transaction. The
entitlement reader uses D-030 serving projections and persisted FUP evidence;
unpublished nodes contain no member policies. The policy reader supplies active
revision references and the active `dns_publication_heads` generation. The adapter
adds the authorized fleet update intent and filters serving releases through the
explicit fleet allowlist minus revocations. Missing resolver configuration or
release-support policy remains fail closed.

Cache validation compares concrete revision references and the fully compiled
document, including generations, DNS, member eligibility, FUP rates and bindings.
It ignores only the candidate's new generation and issue/expiry timestamps after
checking the stored generation, signature and refresh deadline. The compiler's
signing boundary occurs before persistence: an unchanged document returns the
existing envelope without another desired-state/audit write. A policy revision,
DNS publication, FUP update or member suspension therefore cannot remain hidden
behind an otherwise fresh ETag.

## Resolver documents, group membership and observations (follow-up 11)

D-057 group creation writes `member_groups`, the typed D-059 `group.create` audit
(`member_group:<id>`) and the HTTP idempotency receipt in one transaction. Groups
are immutable; both code and name are unique. Listing orders by code, binds the
cursor to its exact code filter, and counts every attached exit, including exits
that are unpublished or offline. Creation replay returns the original immutable
201 body, including its initial zero exit count.

`PublicationRequest.group_ids` is handled by `exits.SetPublicationTx` under its
existing node/exit locks and `If-Match`. Omission preserves membership, an empty
array clears it, and a nonempty array replaces it. Unknown IDs return 422 with
`/group_ids` detail. A group removed after validation produces the same field
error through the membership foreign-key check, rolling back the entire change.
Membership, publication, the single generation
and version advance, operation, outbox and audit commit together (§5.2, §15.3).
Node detail exposes the same sorted membership in `group_ids` and the legacy
`member_group_ids`.

Observation payloads retain `dns_policy_evidence` and `NodeCheck.detail` without
rewriting the immutable report. Node detail reads DNS evidence from the report
selected by current-incarnation observed state in the same repeatable-read
snapshot as the rest of the detail. A late old report does not replace evidence;
a newer report with null or absent evidence reports null, never a newer desired
policy or an inferred successful apply. Contracts revision 6's typed
`NodeDetail.dns_policy_evidence` member is projected directly through the generated
response, with no additive wrapper. Diagnostic producers remain responsible
for bounded, redacted text (§13.9, SEC02).

The resolver endpoint authorizes before consulting `nodes.ResolverDocumentSource`
and treats unknown and unauthorized document IDs identically (404 `NOT_FOUND`).
It validates the stored bytes against the issued reference (ID, profile revision,
policy generation, SHA-256 and size), requires canonical JSON of at most 1 MiB,
and writes those bytes without HTML escaping or a trailing newline. Responses
set `ETag: "sha256:<hex>"` and `Cache-Control: private, max-age=0` in the
strict response. The core Transport preserves that cache policy for this exact
GET 200 route; errors retain `no-store`.
`RecordIssuedResolverDocumentTx` records a typed, metadata-only issuance audit
after confirming the reference exists in the persisted signed envelope; a lookup
joins that record to immutable desired-state history and checks the current
incarnation and current/immediately previous configuration generation. No profile
list or document-existence inference is exposed to nodes.

`desiredstate.WithDocumentInputs` now calls `ResolveDocumentInputs` before
hashing, cache comparison and signing, then `RecordIssuedResolverDocumentTx`
after persistence in the same transaction. Both HTTP and worker compilers use
this seam. DNS document changes and `egress_probe` changes invalidate the cached
envelope. The runtime consumes the DNS owner's exported
`store.NewDocumentReader(pool)` (`LatestPublished`, `GetByID`, `Canonical`),
without re-marshalling compiler-normalized resolver bytes or duplicating DNS SQL.
It compares document revision/generation with the transaction's policy snapshot
and fails closed on a concurrent mismatch. Exactly one active fleet DNS profile
is supported; none produces null, and multiple active profiles fail closed.
There is no per-node profile assignment.

Desired state is compiled on authenticated agent reads, publication/withdrawal
execution (`node.publication_changed`, including revoke/retire), and the member
jobs `device.authorized`, `device.revoked`, `member.entitlement_changed` and
`member.suspended`. Metadata and fleet events (`node.updated`, `fleet.update_created`,
`fleet.first_sync_created`, `fleet.update_retry`, `fleet.release_support_changed`)
reconcile their intent; agent reads compile that current state. The separate
`node.resolver_documents.reconcile` chain closes the DNS eligibility gap after
`dns.publish`: every registered current incarnation with a signed state receives
the active fleet profile's newly eligible document, including unpublished baseline
nodes. It needs no new DNS producer event or migration.

The resolver sweep compares the entire reference (document/revision IDs,
generation, digest and size) in pages of 100 nodes and rechecks it under the
normal transaction locks. An equal reference skips compilation entirely: no
generation, signature, ETag or issuance-audit churn, even on event redelivery.
Changed references use `CompileControlState`, retaining update intent and the
existing eligibility/cache checks; issuance proof commits with the signed state.
An unavailable document leaves last-good untouched; an ambiguous profile or
invalid document fails closed. Individual node errors do not prevent attempts
on other nodes; failures still use the dispatcher's retries/dead-letter policy,
and the runner repairs an exhausted chain. The 60-second scheduling bound is
subject to dispatcher capacity and successful dependencies, not an apply SLA.
Publication's agent forwarding evidence remains required; document delivery
alone never changes `publication_observed` or claims resolver apply success.

Issuance metadata is an audit record with the configured `audit_days` retention
(recommended/default 180 days). Current and previous generation authorization
still requires retained proof; purged or absent historical proof returns 404.
The production integration test issues a desired state, verifies its signature,
fetches exactly the stored normalized canonical document and checks its digest
ETag, rejects another node, allows the previous generation, and rejects generation
minus two. The production test also verifies the core cache-header exception.

## D-055 adversarial read-back and withdrawal

The adapter re-GETs key use and correlation membership after reading the peer,
before recording a binding, and during cleanup. A torn 0→1 key use is retried or
confirmed rather than frozen; zero use with one peer is `Unconfirmed`. A second
use/member is a conflict. Optional peer/resource counts must match the arrays.
Policy `authorized_groups` object keys and DNS nameserver groups participate in
the isolation check. Cleanup conflicts remove the tentative identity binding
and retain correlation/withdrawal proof for operator recovery. The fixed reason
`correlation_unavailable_revoke_and_re_enroll` identifies legacy one-group keys
or lost correlation; revoke that attempt and re-enroll, never guess by names/IPs.

Revocation re-reads the key and group before cleanup. One key use and exactly one
non-user, non-ephemeral peer authorize DELETE with GET 404 even if discovery
never wrote `peer_id`. A durable attempt→peer withdrawal receipt covers a crash
between group cleanup and central commit. Zero peers is a no-op; ambiguous or
unsafe membership leaves the group intact and records failed-step/audit evidence.
A missing adapter binding alone is not a withdrawal receipt. Successful
`node.identity_withdrawn` audits use only `incarnation_id` and fixed `reason`;
failed withdrawal emits a fixed reason and stays subject to the dispatcher retry
budget. Inactive discovery receipts remain no-ops: the separately queued revoke
operation owns this confirmed external withdrawal.

## Publication serving evidence, pending gate waiting state, and failure causes (SECOPS-11, D-074)

The current immutable report must acknowledge the published generation, report
`member_forwarding_enabled=true`, healthy data and ready provisioning, pass the
tunnel and isolation/metering baseline, and contain no failed check; only when
that same current incarnation's signed generation explicitly has zero device
bindings may lease, QoS and source-binding checks be `not_run` without an armed
member lease, while any binding retains the #109 requirement for all three to
pass with a nonexpired lease (§5.2, §16.3, SECOPS-11).
Both observation progress and worker execution apply this rule, rejecting stale
reports or unknown binding counts for the exception and storing a fixed gate
cause in the existing step `reason` (`stale_generation`, `forwarding_disabled`,
`tunnel_not_passed`, `isolation_unconfirmed`, `readiness_unconfirmed`,
`check_failed`, `serving_checks_unconfirmed`, or `lease_unconfirmed`) alongside
`member_forwarding_unconfirmed`, with `CheckPublishable` and
member admission unchanged; this is agent-reported capability, not counted
traffic or a measurement of the watchdog/kernel.

**D-074 (gated `node.publish` waits in `pending`, does not fail while retries remain):**
A gate that is not yet satisfied (`agent_policy` for `stale_generation` or
`readiness_unconfirmed`; `data_path_probe` for `member_forwarding_unconfirmed`
with its reason vocabulary) is a waiting state, not a failure:

- While the worker retry budget remains (`event.Attempt < worker_attempts`),
  `exits.Service.failGatedPublish` calls `pendingPublishStepOutcome` to keep the
  gated step in `status = 'pending'` with `error_code = 'NODE_NOT_SERVICEABLE'`,
  bounded `message = 'member_forwarding_unconfirmed'`, and the gate `reason`
  (when `agent_policy` is gated on a newer generation, `data_path_probe` is also
  reset to clean `pending` so stale probe evidence from an older generation
  cannot linger). The operation remains `status = 'running'` (or `pending`
  before the first claim) with `error_code = NULL` and `error_message = NULL`,
  and a gate never sets `exits.publication_observed = 'error'` while retries
  remain (`publication_observed` stays unchanged, or becomes `'withdrawn'` when
  the r11 empty-exception route withdrawal is confirmed).
- **How it clears:** When a later `ObservationReport` from the bound installation acknowledges the target
  generation (`max(op.desired_generation, nodes.desired_config_generation)`) and
  satisfies the gate, `advanceNodeOperationsOnObservation` transitions
  `agent_policy` and `data_path_probe` to `succeeded` (clearing `error_code`,
  `error_message`, and `reason`). If `netbird_route_readback` is already
  `succeeded`, `advanceNodeOperationsOnObservation` completes the operation
  immediately (`status = 'succeeded'`, `exits.publication_observed = 'active'`);
  otherwise it wakes any delayed `node.publication_changed` outbox event
  (`available_at = clock_timestamp()`) so the next worker retry executes
  `netbird_route_readback` and completes the operation.
- **Retry and exhaustion budget:** `node.publication_changed` uses the worker
  dispatcher's configured `worker_attempts` (default `10`, configurable in
  `1..100`), `worker_backoff_seconds` (default `1s`), and
  `worker_backoff_max_seconds` (default `300s`), where backoff doubles per retry
  (`delay = min(1s * 2^(attempt-1), 300s)`) with uniform jitter in
  `[delay/2, delay]` (`apps/worker/worker.go`). Across the default 10 attempts
  (1 initial execution + 9 retries with unjittered caps `1, 2, 4, 8, 16, 32, 64,
  128, 256` = `511s`), the cumulative retry window before exhaustion is
  `~255.5s..511s` (~4.3 to 8.5 minutes) unless woken early by an acknowledging
  observation. When `event.Attempt >= worker_attempts` and the gate is still
  unsatisfied, `exits.Service.ExhaustGatedPublish` marks the gated step and the
  operation `status = 'failed'` (preserving `error_code = 'NODE_NOT_SERVICEABLE'`,
  `message = 'member_forwarding_unconfirmed'`, and the last gate `reason`) and
  sets `exits.publication_observed = 'error'` (unless confirmed `'withdrawn'`
  under the r11 empty-exception path). Non-gate failures (`DEPENDENCY_UNAVAILABLE`
  adapter errors, `STATE_CONFLICT`) still mark the step `failed` and set
  `exits.publication_observed = 'error'` immediately on the first failed attempt.

The r11 gate applies only to an attachment made under the empty-generation
exception (§5.2). The attachment basis is `empty_exception` when the most recent
succeeded `node.publish` operation (any principal, including system recovery)
acknowledged a signed generation with zero `device_bindings`, and
`populated_verified` otherwise. The lookup joins `operations.observed_generation`
to `desired_states` for the node's current incarnation, then
`desired_state_envelopes.desired_state_id` to read the signed binding list.
Because envelopes are a latest-per-incarnation cache, successful completion
retains the derived basis and desired-state ID in `operations.observed_refs`
before that operation freezes. Later lookups validate that reference against the
immutable generation history instead of inspecting the newest binding list.
A legacy success whose envelope is still retained uses that envelope; missing
historical evidence does not invent an empty attachment.

Only an `empty_exception` attachment followed by a populated desired generation
queues a system `node.publish` operation through `node.publication_changed`.
An old ACK (`stale_generation`) or unverified serving checks
(`serving_checks_unconfirmed`) withdraws that route and confirms its absence or
disabled state before setting `publication_observed=withdrawn`.
`publication_intent` stays `published`. Only this exception's populated envelope
is withheld with retryable `DEPENDENCY_UNAVAILABLE` until withdrawal is confirmed;
management failure remains `error` under the retry/dead-letter budget.

A current ACK with complete serving evidence queues a fresh recovery operation
for the withdrawn exception. Re-attachment is read back before recording
`publication_observed=active`; its populated successful generation establishes
`populated_verified`. Populated-basis generations never withdraw the route or
block desired-state delivery, including binding revocations while NetBird is
unavailable. Later failed checks retain ordinary publication execution semantics
(`publication_observed=error`, no route withdrawal); broader route reconciliation
for those failures is outside this gate. The node's generation-scoped enforcement
covers the interval between compilation and application.

The existing step `reason` records the fixed gate cause; confirmed withdrawal
evidence remains in `observed_refs`, and both route transitions append D-029
`node.publish` audits against the exit with only intent, observed state and fixed
reason fields. Terminal operations are never reset. Duplicate claims reuse
external IDs and avoid duplicate transitions/audits. Executors retain the per-node
session advisory lock, without an SQL transaction open across NetBird calls;
final completion locks the node briefly to retain evidence for the generation
actually acknowledged.

Route failures store bounded causes such as `route_missing`, `route_disabled`,
`publish_rejected:503`, `readback_failed:unconfirmed` and
`no_distribution_groups`; no upstream body, URL or untrusted error text is
persisted. A publication with no attached groups is accepted as intent, but the
real adapter refuses to issue a management route and records
`no_distribution_groups`. Attach intended `group_ids` and submit a new publication
command. The generic operations reader exposes allowlisted error messages; projecting
the additional stored publication gate `reason` requires a control-core reader
allowlist update.

Member entitlement recompilation includes `previous_exit_group_ids` when
provided and every current envelope still carrying that member's device binding
or rate policy. This removes access on nodes in removed groups even when an older
producer supplies only new groups (D-052 F-02).

## Revocation completion under pending isolation errors and lease readiness (Follow-up 18 & Follow-up 20, D-067, D-070)

When an accepted `ObservationReport` on `applied_config_generation >= desired_config_generation`
carries an `ISOLATION_POLICY_INVALID` apply error (`code == "ISOLATION_POLICY_INVALID"` and
`stage == "apply"`, D-070) while member forwarding remains active or `safety_status == "passed"`
(for example, a pending `conntrack -D` flow flush under the 12-attempt bound after the serving
ruleset is verified: `message = "conntrack delete pending; serving ruleset verified"`,
`member_forwarding_enabled = true`, `safety_status = "passed"`, and every check `passed`),
`SubmitObservation` degrades `data_health` to `degraded`, withholds publication serving evidence
(`PublicationDataPathFailure = "isolation_unconfirmed"`), and holds the `"nodes"` step of
matching member/entitlement/device operations in `pending` with
`error_code = "ISOLATION_POLICY_INVALID"`, `error_message = "member_forwarding_unconfirmed"`,
`reason = "conntrack_delete_pending"`, and a correlated `node.revoke_isolation_pending`
(`result = "failed"`) audit event. The `"nodes"` step is never completed while the node forwards
with a pending conntrack delete. The `"nodes"` step succeeds after the capture is finished and no captured target remains `pending`. One clean report cannot settle another fresh `pending` target. Success may include `unconfirmed` targets. A per-target `node.revoke_isolation_resolved` audit (`result = "succeeded"`) is written only when the reporting node's own target is acknowledged: after a previous isolation error on a clean report (`resolution = "conntrack_delete_succeeded"`), or on any report that is not clean (`resolution = "node_failed_closed"`); a clean report has central `safety_status = "passed"`, reported `provisioning_state = "ready"` and no isolation apply error. A report that is not clean acknowledges a target only when the report is closed (the fail-closed shape below, or a report that does not forward, has no isolation apply error and passes `internet_only`) and the subject is absent from that target's generation (`subject_present = false`). The fail-closed shape is `member_forwarding_enabled = false`, `safety_status = "failed"`, `forwarding_block_reasons` contains `"safety_check_failed"`, and the `ISOLATION_POLICY_INVALID` apply error still present in `errors`. With a verified baseline, `internet_only` is failed with `ISOLATION_POLICY_INVALID` and detail `"Conntrack delete exceeded the retry bound."` or `"Conntrack is not installed."`. Without a verified baseline the code is `ISOLATION_BASELINE_MISSING`, and `isFailClosedIsolationApplyError` rejects that report.

For serving leases (`POST /api/v1/agent/lease-renewals`, `leases.Service.RenewTx`), member
grants are included only when `usage_ledger_state.mode == 'normal'`, `lifecycle_state == 'registered'`,
`publication_intent == 'published'`, `provisioning_state == 'ready'`, `!mapping_frozen`, and `len(groupIDs) > 0`.
A published, registered node that is not provisioning-ready, whose mapping is frozen, or that renews while the
usage ledger is `frozen` or `reconciling` (even when it is ready and unfrozen), gets
`members: []` on `config_generation == desired_config_generation` and
`expires_at = issued_at + min(max_offline_seconds, 60s)`
(`leases.ProvisionalGrantlessLeaseSeconds = 60`, D-067 central backstop) when that cap is shorter
than the fleet maximum, while `max_offline_seconds` stays copied from `fleet_config.max_offline_lease_seconds`.
A ready unfrozen node keeps the configured `max_offline_lease_seconds` window while the ledger is `normal`, including when it has no groups (D-065).
In `frozen` or `reconciling` mode `RenewTx` reads no entitlements; a missing ledger row, a failed read or an unknown mode fails the renewal with `DEPENDENCY_UNAVAILABLE` and `usage ledger state unavailable`.
`includeMembers` can still yield an empty entitlement list. Once the node's first ready observation after
restart is ingested by `nodes.Service.SubmitObservation` (the acknowledgement gate is `internal/nodes/observations.go:283` and the node update starts at `observations.go:294`; the ordinary `(*agent.Engine).Step` path is `node/agent/engine.go:682`, with `Decide` at `node/agent/decide.go:114`, `provisioningOf` at `decide.go:521`, `safetyOf` at `decide.go:480`, `observe` at `node/agent/observe.go:24`, and `flush` at `observe.go:304`), a later `RenewTx` carries member grants on the same
`config_generation` only when the ledger mode is `normal` and publication, an unfrozen mapping, groups, and entitled members allow them. Once an incarnation has reached `provisioning_state = 'ready'`, at most
one in-flight observation for an already-applied generation with `safety_status = 'passed'`
preserves `provisioning_state = 'ready'` when central concurrently advances
`desired_config_generation` (recorded via `stale_generation_grace` on `node.observation_applied`,
r14 M-2); a second consecutive stale report below `desired_config_generation` downgrades
`provisioning_state` to `'applying'`.

## Node incarnation history, enrollment `token_sha256`, and `awaiting_member_grants` (Follow-up 19)

`GET /api/v1/admin/nodes/{node_id}/incarnations` (`listNodeIncarnations`, revision 10;
ENR-03) is wired on `httpwire.Handlers.ListNodeIncarnations` backed by
`nodes.Service.ListNodeIncarnations` (`internal/nodes/incarnations.go`). With this handler
registered on `httpapi.Composite`, all 47 OpenAPI operations are wired.

- **Single-query read model**: Queries `nodes` with a `LEFT JOIN LATERAL` over
  `node_incarnations`, `node_enrollments`, `usage_checkpoints`, `usage_events`, and
  `usage_samples` ordered by `created_at DESC, id DESC` with cursor pagination (`limit`
  default 50, max 100; cursor `<= 512` chars). Returns 404 `RESOURCE_NOT_FOUND` only when
  the `nodes` row is absent; a node with no incarnations returns `200` with `items: []`
  and `next_cursor: null`.
- **Lifecycle and retire reason**: `current` is `nodes.current_incarnation_id = i.id`.
  `state` is `active` when `i.revoked_at IS NULL` else `retired`. `retire_reason` is `null`
  while active; when retired, `reinstall` if a later `node_incarnations` row exists for the
  node, else `revocation` if `nodes.lifecycle_state` is `revoked` or `retired`, else
  `supersession`.
- **Retained per-incarnation usage**: Sums `usage_samples.upload_bytes` and
  `usage_samples.download_bytes` (`NUMERIC(20,0)`) per `(node_id, incarnation_id)` as
  `decstr.U64` (failing closed with 500 `INTERNAL_ERROR` if a sum exceeds $2^{64}-1$) and
  maps `usage_checkpoints.updated_at` to `usage.through` (`null` without a checkpoint row;
  `"0"` bytes with `through` set when a checkpoint row has no samples). Rejections,
  conflicts, and rollups are never read, and retained usage never moves between
  incarnations across reinstalls.
- **Enrollment `token_sha256` (ENR-02)**: `createEnrollment` (create and replay),
  `getEnrollment`, and `revokeEnrollment` pass through `api.Enrollment.TokenSha256` (64
  lowercase hex characters of `node_enrollments.token_hash`), and `enrollment.created`
  audit events expose `changes.after.token_sha256` unredacted.
- **`awaiting_member_grants` (`ForwardingBlockReason`, D-067)**: `SubmitObservation`
  validates `report.ForwardingBlockReasons` against `api.ForwardingBlockReason.Valid()` and
  accepts `awaiting_member_grants` ("valid node lease, no member grants yet while bindings
  are desired"). A healthy provisional report can project ready, passed safety,
  healthy data and forwarding off; the reason alone does not guarantee that shape.
  `evaluateObservationEvidence` also considers the backend, isolation and meter
  checks, tunnel probe and retained isolation errors. Apply or dependency failures
  override the three serving-check codes while the separate lease-stage awaiting
  error can remain. The stored report retains its block reasons. When the provisional
  serving checks fail, `publicationForwardingFailure` evaluates those failures
  before disabled forwarding and returns `"check_failed"`.

## Cloned-identity conflict detection, freeze, and `NodeDetail.identity_conflict` projection (D-072, Follow-ups 21 & 22)

- **Production ingress (`internal/httpapi/middleware.go`, `internal/nodes/httpwire/handlers.go`, `internal/nodes/httpwire/state.go`)**:
  On authenticated `agent-mtls` requests, `httpapi.New` records the verified leaf certificate and coarsened client compatibility domain (`requestRateKey` -> `enrollment.CompatibilityDomain`: IPv4 `/24`, IPv6 `/48`) in request-local context. `Handlers.RenewServingLease` (`POST /api/v1/agent/lease-renewals`) and `Handlers.SubmitObservation` (`POST /api/v1/agent/observations`) invoke `Enrollment.ObserveEndpointTx` inside the per-request transaction before any automatic identity-mapping mutation. `GET /api/v1/agent/desired-state` performs no endpoint write.
- **Roaming vs. interleaving (`internal/enrollment/revoke.go`, `DefaultIdentityActiveWindow = 120s`)**:
  A single switch `X -> Y` inside `activeWindow` keeps `X` mapped in `node_identity_endpoints` and records `Y` as a roaming candidate, promoting `Y` only after `X` has been quiet for a full `activeWindow`. Interleaving (`X -> Y -> X` inside `activeWindow`, `Y` and `X` both seen within one window twice, or a third domain `Z` while `X` and `Y` are active) inserts one `node_identity_conflicts` row, sets `node_identity_endpoints.mapping_frozen = true`, increments `nodes.resource_version`, and emits one `node.identity.conflict` audit event (`incarnation_id`, `conflict_count`, `observed_at` only). While frozen, automatic NetBird peer/route mapping mutations are suppressed and `SubmitObservationTx` projects the D-055 terminal state (`provisioning_state = 'failed'`, `safety_status = 'failed'`, `member_forwarding_observed = false`).
- **`NodeDetail.identity_conflict` read model and ETag (`internal/nodes/nodes.go`, `internal/nodes/httpwire/handlers.go`)**:
  `getNodeWithQuerier` joins `node_identity_endpoints` and a `LATERAL` aggregation over `node_identity_conflicts` for `nodes.current_incarnation_id` in the single `GetNode` query: `null` when `current_incarnation_id` is null or no `node_identity_endpoints` row exists yet for the current incarnation, and `{mapping_frozen, conflict_count, last_conflict_at}` otherwise. Endpoint hashes, IP addresses, and compatibility domains are never serialized. `Handlers.GetNode` honours `If-None-Match` (`304 Not Modified` when the `"<resource_version>"` ETag matches). Operator reconciliation is `revokeNode` followed by re-enrollment (`createEnrollment` + `enrollNode`).

  Use a token for the same node record with `reenroll`. Before moving an identity, the installer verifies that the active agent protects `agent.db` during retirement. If verification fails, services and the token stay untouched. A proven conflict between the committed identity and retained usage stops activation before the `setup.key` wait. That token is spent. Check both records in control. With a compatible agent and a recorded token path hash, retry with a fresh token for the original node at the same `--token-file` path and enrollment address. A pending request blocks ordinary `remove`, `install`, release upgrades and `image-prepare`. If an older agent blocks a pending move, preserve all files and seek [operator recovery](../node/install-troubleshooting.md#re-enrollment-stopped).

  When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active.


