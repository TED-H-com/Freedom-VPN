# NetBird adapter contract

`internal/netbird` implements §7.2 for NetBird CE 0.82.0. It uses standard
`net/http` and adds no Go dependencies. The central worker owns the adapter and
its deployment-scoped token. Nodes and browsers never receive that token.

## Operations and API calls

All paths below are relative to a configured URL ending in `/api` (NetBird's
prefix, distinct from Freedom VPN's `/api/v1`). Every collection create first
reads the binding's external ID, if present, and searches the collection by its
stable managed name. Duplicate matches or a renamed bound resource fail with
`Conflict`. Successful writes are followed by a separate GET.

| Operation | Semantics and exact calls |
|---|---|
| `EnsureNodePeer(NodePeer)` | `GET /peers/{id}`; validate a non-ephemeral machine peer without a user ID, record node/incarnation mapping. The ID may come from a bound observation or D-055 discovery; the native agent may report null. REST cannot create a WireGuard peer; setup-key enrollment creates it. No name/email/IP matching. |
| `DiscoverNodePeer(enrollmentID, NodePeer)` | Under the deployment lock, read the one-off key and its dedicated correlation group; require exactly one peer and `used_times=1`, then GET that peer and require a non-ephemeral machine identity (`user_id=""`). Reject policy, route and DNS nameserver references to the group, including policy `authorized_groups` map keys. Re-read key/group after the peer GET and during cleanup. Record the node/incarnation binding, detach the temporary auto-group from the key with PUT/GET, empty the group with PUT/GET, delete it and confirm GET 404. A repeated call resumes cleanup and returns the same binding. |
| `EnsureMemberDevice(MemberDevice)` | `GET /peers/{id}`, `GET /users`; require the expected external user, non-service/non-blocked user, no user auto-groups and non-ephemeral peer. Record verified member/user and device/peer bindings. Does not grant access. |
| `EnsurePaidGroup(groupID)` | `GET /groups`, `GET /groups/{id}`, then `POST /groups` if absent or `PUT /groups/{id}` for drift, then GET. First creation is empty. Existing peer memberships are preserved. |
| `PublishExit(Exit)` | Verify node and paid groups. Reconcile a one-node destination group and minimal ICMP policy with `/groups` and `/policies`; then `GET /routes`, `POST /routes` or `PUT /routes/{id}`, and `GET /routes/{id}`. Fixed single-peer IPv4 default route, enabled, metric 9999, no masquerade, no automatic application. |
| `ReadRoutes()` | One `GET /routes` per observation. The worker uses this read before withdrawal for a revoked node and again to confirm absence. Neither read requires the peer, nameserver or policy list. |
| `WithdrawRevokedRoute(exitID, routeID, peerID)` | Under the deployment lock, check the binding, stable name, route ID and owning peer again. Refuse conflicts and a route that appeared after an observed absence. For the matching route, `DELETE /routes/{id}` and confirm GET 404. A route already absent needs no deletion. |
| `WithdrawExit(exitID)` | For unpublish or disable, locate and `DELETE /routes/{id}`, confirm GET 404; then delete/read back the exit-specific policy. Keep the empty/reusable destination group. Retry is safe, including a previously lost DELETE response. |
| `ApplyDeviceAuthorization(device, paidGroupIDs)` | Reverify member identity for grants; revocation of a known immutable device binding remains possible even if its upstream user was blocked/deleted. Read all groups; replace only this peer's memberships in the reserved `fvpn-paid-*` namespace, using `PUT /groups/{id}` and GET. Remove obsolete memberships before adding new ones. Preserve all other peers. Empty desired set revokes paid exit and DNS distribution. |
| `WithdrawPaidGroups(peerID)` | Post-restore withdrawal. Under the deployment lock, `GET /groups`; record the `fvpn-paid-*` groups that hold the peer, then remove it from each with the same `PUT /groups/{id}` and GET as a revocation, refreshing the group's binding when it has one. Never adds a membership, touches no other group and keeps the peer. A peer in no paid group writes nothing. |
| `DisableRoute(routeID)` | Post-restore withdrawal. Under the deployment lock, `GET /routes/{id}`; if enabled, `PUT /routes/{id}` with every request field unchanged except `enabled=false` (an empty `peer`, `network`, `peer_groups` or `domains` is left out), then GET and compare. Never deletes the route and keeps its binding, so `PublishExit` turns a republished exit back on. An already disabled route writes nothing. |
| `DeletePeer(bindingKey)` | Read binding, `GET /routes` to reject deleting a published routing peer (direct or via peer groups); `DELETE /peers/{id}`, then GET 404. Remove mapping only after confirmed absence. Withdraw before delete. |
| `ReadObservedState()` | Fresh `GET /peers`, `/groups`, `/routes`, `/policies`, `/dns/nameservers`; return those observations plus UTC observation time. Never substitute desired state or the binding cache. This is a sequential snapshot, not an upstream transaction. |
| `CreateNodeSetupKey(enrollmentID)` | Reconcile the shared `fvpn-unpublished-nodes` and the initially empty `stableName("enroll-peer", enrollmentID)` correlation group; `GET /setup-keys` and known ID; `POST /setup-keys` only if absent, then GET. `type=one-off`, `usage_limit=1`, `expires_in=86400`, `ephemeral=false`, no extra DNS labels, exactly those two auto-groups. The correlation group grants no access and must never be referenced by a policy or route. |
| `RevokeNodeSetupKey(enrollmentID)` | Locate key; `PUT /setup-keys/{id}` with `revoked=true` and its existing auto-groups; GET verifies revoked; detach and remove the correlation group using the same confirmed cleanup as discovery, only after deciding the correlated peer withdrawal. Exactly one machine peer plus one key use is deleted and GET 404 confirmed even without a node binding; a retained withdrawal receipt supports cleanup after discovery. Zero peers is a no-op; ambiguity conflicts and retains the group. Never un-revoke. |
| `RemoveDefaultPolicy()` | `GET /groups`, `/policies`; remove the initial `Default` policy referencing `All` and confirm GET 404. Reject any unexpected policy referencing `All`, even if disabled. Call before enrolling members. |
| `BootstrapAccess(AccessConfig)` | Verify resolver peer addresses using `GET /peers/{id}`. Reconcile resolver/admin/ops groups, unidirectional TCP/UDP 53 rules from paid groups to resolver peers, and an admin-to-ops TCP rule with explicit ports. `POST/PUT /dns/nameservers` plus GET publishes a primary resolver group only to paid groups. No domains, search domains or public fallback. |

DNS addresses must be exact overlay IPv4 addresses, and match their enrolled
resolver peers (§12.2). Two resolvers are the default in the lab/configuration
example; deployments can explicitly supply another nonempty list. Resolver
selection/failover and filtering belong to the DNS task. Admin peer IDs and ops
ports are explicit inputs; there is no broad default management rule. The
exit policy uses bidirectional ICMP because the pinned NetBird policy API
requires that for ICMP. It grants no TCP/UDP services on the exit host. This is
not a substitute for the G2 forwarding boundary (§8.2).

Operators run `RemoveDefaultPolicy` and `BootstrapAccess` with
`fvpn-netbird-bootstrap` (`internal/netbird/cmd/fvpn-netbird-bootstrap`). It
reads Control's configuration for the NetBird token and the central database,
and prints one JSON status line. When a NetBird call fails, `netbird.Words`
makes its last line say what NetBird answered and which setting to look at,
then the category and HTTP status in brackets, for example
`fvpn-netbird-bootstrap: NetBird did not accept the token in netbird_token_file; it may have expired or been deleted, so create a new access token for the service user and write it to that file (unauthorized, HTTP 401)`.
`fvpn-netbird-inventory` does the same, and so does
`fvpn-worker -check-connections`, which reads the group list once with the
adapter's `CheckAccess` and changes nothing. The `access` step takes each
resolver as
`PEER_ID=OVERLAY_IP` and the ops ports explicitly, and fills the paid groups
from `KnownPaidGroups`: the `paid:` group bindings this deployment has already
confirmed by read-back. It refuses to run before the worker has created any
paid group, so the DNS rules never start out empty. The walkthrough runs it in
Steps 12 and 16 (`docs/handover/first-deployment.md`).

When a database statement fails, `fvpn-netbird-bootstrap` says why in words in
the same way as `fvpn-netbird-inventory` below, without the database's address,
role or database name; it runs as `fvpn_control`. `remove-default-policy` takes
the adapter lock before any change, and the lock is its only statement, so a
lost connection or a lock that another session held past `lock_timeout` adds
that nothing was changed and the command can be run again. Reading the paid
groups for `access` changes nothing either. Once `access` is making changes, a
failed statement adds that any change made before it stays in NetBird and that
the command makes only the changes still missing, so it can be run again with
the same arguments. A run whose time ran out, or that was stopped, before
NetBird or the database answered says so and is never taken for a database
statement; it adds that the command makes only the changes still missing, so
it can be run again with the same arguments, and for `access` that any change
made before it stays in NetBird. Each change looks for its object by its
stable name before it creates one, so a second run never makes it twice.

After a database restore, `fvpn-netbird-inventory`
(`internal/netbird/cmd/fvpn-netbird-inventory`) lists every NetBird peer and
route and says which ones the restored records do not explain. The worker's
sweeps only reconcile peers the database knows, so a device enrolled or
authorized after the restore point would otherwise keep what NetBird gave it.
The command reads the peers and routes with two GETs (`ReadInventory`, which
takes no adapter lock) and reads `member_devices`, `device_authorization_fences`,
`node_incarnations` and `nodes` for the configured deployment in one read-only,
repeatable-read transaction. It changes nothing in NetBird or the database. It
prints one JSON line per peer and per route, then a summary line, and marks
each one:

- `expected`: an authorized device, a pending device without a paid group, or
  the current, unrevoked incarnation of an enrolling or registered node, with
  any route it serves.
- `review`: the records do not explain the peer, but it holds no paid group and
  serves no route, for example a peer absent from the restored records that
  device discovery may still adopt, or a revoked device whose peer remains.
- `withdraw`: the peer holds a paid group (`fvpn-paid-` and the 24-character
  suffix) or serves an enabled route that the records do not grant. That covers
  a peer absent from the records, a pending, revoked or closed device, a fenced
  authorization, a member device serving a route, a node peer in a paid group,
  and a revoked or superseded node incarnation. An enabled route whose peer is
  not a current node incarnation, or that is served through peer groups, is
  also `withdraw`.

`-restore-point RFC3339` adds `created_after_restore_point` to each peer whose
NetBird creation time is known. Exit status 3 means at least one `withdraw`
line, 2 a usage error and 1 any other failure; `-h` prints the usage on
stderr and exits 0. Without the flags below the command only reports.

The operator withdraws what a fresh run marks `withdraw` by naming it:
`-withdraw-peer PEER_ID` removes that peer from every paid group
(`WithdrawPaidGroups`), and `-disable-route ROUTE_ID` turns that route off
(`DisableRoute`). Both repeat, and both need `-actor`, an administrator
identity that `fvpn-fup-admin admins` lists, and a non-blank `-reason` of at
most 500 bytes. The command first reads everything and refuses the whole run,
changing nothing, unless each named peer is marked `withdraw` and holds a paid
group and each named route is marked `withdraw`. A peer marked `withdraw` only
for the routes it serves holds nothing to remove; its routes are named instead.
It then withdraws the peers and disables the routes in ID order, and writes one
`audit_events` row per change after NetBird confirms or refuses it: action
`netbird_peer.withdraw_paid_groups` or `netbird_route.disable`, the
administrator as actor, the device or node the database records for the peer
(or the `fleet_config` singleton for a peer it has no record of), and the
groups or the enabled flag before and after, with the reason. Each change
prints a `{"withdrawn":…}` or `{"disabled":…}` line. The first failure, or a
failed audit write, stops the run; changes printed before it are done. Last, it
reads NetBird and the database again and prints the report as they now stand.
A withdrawal run uses two database connections: the adapter lock holds one
while the bindings use the other. It never deletes a peer or a route; deleting
one stays an operator decision taken in NetBird or through the admin API.

When a database statement fails, the command's last line says why in words in
place of the driver's text, without the database's address, role or database
name: for example a lock that another session held past `lock_timeout`, a role
that lacks the privilege (the command runs as `fvpn_control`), or a server that
takes no changes. A NetBird call that ran out of the command's time, or was
stopped, says so and is never taken for a database statement; for a change,
which also waits on the database for the adapter lock and the bindings, it
names both. Before the first change the line adds that nothing was changed, so
the command can be run again. Once a change is made, it says that the changes
printed above it are done and audited, and to run the command without
`-withdraw-peer` and `-disable-route` to see where each peer and route now
stands. A change whose audit write failed is done in NetBird; the line says its
audit event was not written, or may or may not have been when the connection
was lost, the server ended the session or the command's time ran out while the
database answered. A run with the same flags is refused
whole once any peer it names has left every paid group or any route it names is
off, so it never repeats a finished change.

## Identity and persistence boundaries

The caller supplies `MemberDevice` only after verifying a `netbird_user_bindings`
row: deployment + external user ID → member ID, identity binding reference,
mapping proof/revision and verified timestamp (§2, §15.2). The adapter checks
actual peer ownership. It deliberately has no email argument and refuses to
map setup-key peers as members. Proof verification, OIDC issuer/audience and
client/sector subject matching are the identity service's responsibility.

The central DB must atomically enforce device quota and commit entitlement,
resource version, operation and outbox before calling this adapter (§9.4,
§14.5). The adapter's lock preserves shared group updates; it is **not** a
member device-limit transaction. Do not claim AT02's final-slot race is solved
by the two-device group-concurrency test here.

`BindingStore` models the relevant `external_bindings` fields (§15.3):

| Go field / binding kind | Central mapping |
|---|---|
| `DeploymentID` | provider=`netbird`, deployment ID; every key is deployment scoped |
| `Kind`, `InternalID` | internal resource type and immutable domain ID |
| `ExternalID` | opaque upstream ID; never parsed as an integer |
| `DesiredHash` | SHA-256 of the canonical normalized desired request; only confirmed state gets a nonempty value |
| `LastObservedAt` | UTC time of successful independent read-back; zero means write known, unconfirmed |
| `routes` / exit ID | `exits` → route |
| `groups` / `paid:<group ID>`, `exit:<exit ID>`, `unpublished-nodes`, `enroll-peer:<enrollment attempt ID>`, resolver/admin/ops keys | controlled group resources |
| `policies` / `exit:<exit ID>`, `dns:tcp`, `dns:udp`, `ops` | controlled policy resources |
| `dns/nameservers` / `resolvers` | resolver distribution resource |
| `peers` / `node:<node ID>:<incarnation ID>` | `node_incarnations.NetBird peer ref` |
| `peers` / `device:<device ID>` | `member_devices` external peer ref; bidirectional uniqueness prevents rebinding |
| `users` / member ID | adapter check of the verified `netbird_user_bindings` mapping |
| `setup-keys` / enrollment attempt ID | provisioning job's external key ID; no secret |
| `groups` / `enroll-peer:<enrollment attempt ID>` cleanup | temporary management-plane correlation; removed only after binding or revocation and confirmed group deletion |

The memory implementation is for tests/dev, with both internal and external
uniqueness. `nodes.NetBirdBindings` persists production mappings in `external_bindings`. All workers sharing a
deployment must share a lock implementation. `Lock` covers the read/modify/write
sequence for **all** objects in a deployment, so adding two different devices
to one paid group cannot overwrite one another. Implement a durable worker
lease/advisory lock without holding a request transaction across external I/O.

Names use `fvpn-<kind>-` plus 24 hex characters of SHA-256 of the internal ID.
They remain stable across retries and display-name changes. NetBird network IDs
are stable machine labels; the route description carries the friendly name.
Native app display of that friendly name remains a manual acceptance item.
Until it passes, the portal shows each exit's network ID beside its display
name on the member exits page and the admin node page.
`apps/portal/src/lib/appExitName.ts` computes it with the same rule, and the
`TestEXIT02_` tests in `internal/netbird` and in the portal pin one example.
A stable-name match is a recovery mechanism, never member identity proof.

## Retry, hashes and completion

The public API's `Idempotency-Key`, ETag, resource version and generation checks
belong to Control API/outbox. NetBird does not provide those guarantees for
these endpoints. The adapter uses immutable domain keys, serialized writers,
stable-name discovery, canonical desired/observed comparison and read-back.
It never claims exactly-once external delivery.

Only GET calls have bounded exponential retries with jitter (0–5 configured
retries, default zero). Retryable cases are transport failure, 429 and 5xx;
other HTTP failures are immediate. `Retry-After` accepts seconds or HTTP date;
when it exceeds the request-timeout budget, return it to the worker instead of
retrying early. The default per-request timeout is 10 seconds. Cancellation
also interrupts retry waits and lock acquisition. A worker should set an
operation deadline as well. Redirects are refused to avoid forwarding tokens.

POST/PUT/DELETE are **never** automatically resent. A lost response returns
`Unavailable`; the worker repeats the domain operation, which reads upstream
before deciding to write. A lost create response is adopted by stable name,
not followed by another create. Unknown duplicates, conflicting identity
mappings and drifted names require operator reconciliation. Absence of an old
bound ID releases that binding only after a confirmed 404 and empty name lookup.
Unexpected HTTP response shapes and read-back mismatches are `Unconfirmed`.

Comparisons project request fields, normalize peer/group objects into sorted
ID sets and omit response counters/timestamps/IDs. Canonical hashing uses the shared `pkg/canonjson`; it is not a signing API.
Bindings are evidence hints, not a substitute for GET. Paid memberships are
re-read directly; successful membership changes refresh the known group binding
hash. A cached hash must never be treated as authorization. A paid target must
have a known group binding; reconcile it with `EnsurePaidGroup` after restoring
the binding store. Revocation also scans reserved paid groups whose bindings
are absent, so lost bindings do not silently preserve access.

Never mark a central operation complete until both this external read-back
and the required node ACK/enforcement evidence exist (§14.5). A route appearing
in the management API alone does not prove a member's data path. The integration
test additionally observes client route distribution and selection. Node
forwarding, leases and existing-flow revocation remain G2/Agent work.

## Secrets and least privilege

`Config.Token` accepts a `SecretSource`; `TokenFile` checks regular-file mode
(no group/other permissions), caps size and rereads on each call for rotation.
`TokenFile.Problem` applies the same rules in the same order and says which one
a file fails, without its path or contents. Control's and the worker's start
checks use it for both `netbird_token_file` settings, so a file the adapter
would refuse on every call stops the start, for example
`netbird_token_file: cannot read NetBird token: its group or other users have access (mode 0644); give it mode 0600, so only its owner can read it`.
Production URLs require HTTPS. `AllowInsecureHTTP` is an explicit dev-only
opt-in. The package has no logger, and error strings contain only a category
and HTTP status, never URLs, bodies, headers, token-source errors or certificates.
The HTTP client/transport supplied by a caller must also avoid payload logging.

The complete operation set requires peer read/delete, setup-key read/create/
update, group/policy/route/nameserver CRUD and user read. The pinned CE
`network_admin` role cannot write setup keys or delete peers. Consequently a
service user with built-in `admin` is the narrowest available built-in role
covering this adapter. It has no auto-groups and a 30-day dev token. Owner is
used only for bootstrap. Protect this central credential; scoped/custom roles
would be a future improvement, not an assumed CE feature. See the
[pinned role definitions](https://github.com/netbirdio/netbird/blob/v0.82.0/management/server/permissions/roles/network_admin.go).

`SetupSecret.Reveal()` exposes a setup key once to the enrollment caller; normal
formatting and JSON serialization redact it. It never enters `BindingStore`.
Retry returns the same external key ID with `SecretAvailable=false`; masked
GET values are never returned as a key. On lost plaintext, revoke the old key
and authorize a new enrollment attempt ID. Its 24-hour NetBird lifetime is
separate from the product's short-lived enrollment code (§6.4). A caller serving
this secret over HTTP must set `Cache-Control: no-store` (§16.2).

## Open questions and restoration

Production shared OIDC issuer, cross-client subject proof and admin MFA remain
to be selected and exercised. The local embedded provider is dev-only and is
not asserted to be a reusable Portal issuer. The node worker uses the DB-backed binding store, outbox claims and incarnation fences. These central proofs do not replace live data-path evidence. After restore, run observations,
reconcile mappings and revoke uncertain access; never republish solely because
an older backup says it was enabled (§17.4). Operators must reserve the managed
namespace: upstream has no CAS, so concurrent dashboard edits to these objects
cannot be made safe by a process-local lock.

Routes-to-Networks migration is pending an exit-node replacement upstream.
Automatic app-name display, native app behavior, direct/relay/MTU behavior,
resolver failover and G2 isolation are 待實測. See the G1 evidence and checklist.

## Enrollment correlation and cleanup (D-055)

Discovery never correlates a node by its hostname, address or observation timing.
Zero peers/unused key returns `NotFound` for bounded worker retry. Multiple peers,
more than one key use, user ownership, ephemeral peers, conflicting bindings or
policy/route/nameserver references return `Conflict` with a fixed safe reason. Central
records terminal operation/audit evidence without inventing a peer binding.
The per-attempt group is `fvpn-enroll-peer-` plus the stable hash; the shared
`fvpn-unpublished-nodes` group and its peer membership survive discovery cleanup.

[Node revocation](../nodes/WIRING.md#worker-jobs-and-read-back) withdraws the
revoked installation’s route and preserves a replacement’s route. It revokes
the setup key and deletes the enrolled peer when the enrollment attempt proves
its identity. Management removes a deleted peer from shared memberships too.
The exit’s access policy and group remain. They grant nothing without the
peer and publication reuses them. If the temporary enrollment group still
exists, identity cleanup checks policies, routes and nameservers for
references to that group before removing it.

Binding and a separate durable withdrawal receipt
precede group cleanup so a crash cannot lose the deletion target; revoked keys always reject
discovery. A consumed one-off key may be `overused` or expired with exactly one
use. Neither discovery nor cleanup publishes a node or admits a member.
See [the adapter lifecycle and tests](../../internal/netbird/DISCOVERY.md) and
[worker fencing](../nodes/WIRING.md). Local HTTP fakes are TEST ONLY; native-client
and network behavior still requires lab evidence.

Withdrawal proof uses adapter-store kinds `enrollment-withdrawal` (attempt →
confirmed peer) and `enrollment-cleanup` (attempt → confirmed revoked-group
cleanup decision). These are recovery records, never node/member authorization.
They survive group deletion and are revalidated on retry. A node binding written
by discovery is removed if cleanup conflicts; no worker acknowledgement can
leave that rejected mapping as a successful identity. Optional response counts
must match the arrays; incomplete reads retry. Legacy one-group keys produce
`correlation_unavailable_revoke_and_re_enroll` instead of an endless discovery
poll. Unknown/unsafe members are not guessed or deleted.
