# Control framework

The public HTTPS listener serves browser sessions, Admin and Member commands,
enrollment and provider webhooks. A separate TLS 1.3 listener verifies client
certificates for ordinary Agent traffic. `internal/auth.AgentAuthenticator` then
checks the current database identity and revocation state (§16.1). The binary
fails closed until the PKI task supplies this verifier; it never trusts
`X-Node-ID`, `X-Client-Cert` or forwarding headers as identity. Rate-limit
connection principals on the public listener follow `trusted_proxies` below.
The agent listener does not read them.

`contracts/openapi.yaml` remains the source of all API operations. oapi-codegen
v2.8.1 generates the standard-library strict server and embedded specification.
Generated aliases reuse `pkg/api`, and a small local generator creates partial
handler composition. `make -f mk/control.mk control-drift` checks all three outputs.
See the [generator documentation](https://github.com/oapi-codegen/oapi-codegen/blob/main/README.md)
for its strict-server model. Runtime validation also uses the existing
kin-openapi dependency because generated binding alone does not enforce all
required fields, enums, limits or `additionalProperties: false`.

The core implements Admin/Member operations and Admin audit reads. Domains add
their handlers through composition. Unregistered operations return HTTP 501
NOT_IMPLEMENTED with retryable=false after security and input checks (revision 3).
This transitional response must be gone from documented endpoints in a release.
Domain handlers must not construct error response objects: return `*apierr.Error`
for safe errors, or an ordinary error for a generic 500.
Report-only codes (ARTIFACT_INVALID, ISOLATION_BASELINE_MISSING and
METER_EPOCH_CHANGE) returned as handler errors become 500 INTERNAL_ERROR. The
framework logs the known code and central request ID; it never logs the error
message or details.

## Request boundary

Order: central UUID v7 and isolated client trace context → buffered panic recovery
and security headers → contract route/listener classification. On the agent
listener a request without a verified client certificate is HTTP 401 and is
inserted into no limiter table. A verified chain then takes the class ingress
bucket, keyed by the leaf's `urn:fvpn:node` SAN when the PKI wrote one and by
the leaf's SHA-256 otherwise, and the class concurrency slot, both before
`AuthenticateAgent`. A failed authentication has spent that token. On the public listener the order is the connection principal, then the
class ingress bucket, then session authentication, then the subject or anonymous
bucket, then the class concurrency slot. Both listeners then apply role/MFA
checks, Origin/CSRF and recent admin authentication, required key/If-Match
headers, the class body cap (413 above it), JSON well-formedness (400), schema
validation (422), machine identity consistency, and, for an operation that has
an owner, generated strict binding, the command transaction, and the domain
handler. An operation with no owner returns HTTP 501 after those checks and
does not decode the body again.

Access logs contain only central request ID, normalized route template, status
and duration. They exclude every request/response header, URL/query, body, panic
value and internal error text. Client tracing is available separately through
`httpapi.ClientTrace`; domains must never log it as trusted metadata. Errors use
`pkg/apierr.Write`. The response buffer discards partial output on panic. Responses
are bounded to 32 MiB; APIs here have no streaming endpoints. All API and auth
responses use `Cache-Control: no-store`, except `GET /api/v1/agent/resolver-documents/{document_id}`
with HTTP 200 which sets `Cache-Control: private, max-age=0` so agents can
revalidate cached resolver documents with `ETag` / `If-None-Match` (D-056); 304
and error responses on that route still use `Cache-Control: no-store`. HSTS,
nosniff, frame denial, restrictive CSP and no-referrer headers apply. Portal
static assets need their own web server.

Browser writes require exact configured Origin plus a session-bound CSRF token.
All administrator writes require recent authentication; this intentionally applies
the high-impact rule conservatively (§16.1). Unknown fields in allowlisted write
schemas fail before domain code. Semantic domain constraints listed in
`docs/contracts/README.md` remain each owning service's responsibility.

Pre-authentication ingress is one table per route class (`browser`, `read`, `agent`,
`heartbeat`, `lease`, `usage`, `anonymous`). Each table holds
`max_rate_principals` connection principals (default 10,000). IPv4 is one
principal per address and IPv6 is one principal per /64 (D-060). The anonymous
ingress table and the anonymous class table also keep a /48 group beside that
/64 key. One anonymous /48 holds at most `min(max_rate_principals / 2, 64)`
principal slots (`anonymousGroupCap`, not a config key): 64 at the default
cap of 10,000, and 5 when the table size is 10. Division rounds down, so a
table size of 1 admits no anonymous IPv6 principal. A new /64 past that cap is
refused with 429 when no idle slot in that same group can be reclaimed;
it does not evict another prefix to satisfy the group cap. Another
/48 or an IPv4 address can still enter. IPv4 is not grouped. The cap is only
on the anonymous class (`EnrollNode` and `ReceiveProviderWebhook`), so the
sweep inserts nothing into the browser, read, agent, heartbeat, lease, usage,
or subject tables. Login stays per IPv6 /64 on its own limiter. The agent
listener stays keyed by the node URN. Enrollment and webhooks take their
class slot in the separate anonymous table under the same /64 key and the
same cap. At the group cap, an idle-full or hour-old entry in the same group
may be replaced; both group and whole-table eviction release group counts.
The authenticated subject table is a further instance, keyed by node or
session, with the same cap and no /48 group. Browser and read keys use the
authenticated database session UUID, so sessions of the same administrator
have independent budgets. Account IDs still scope resource ownership. An
unparseable connection address, including an unparseable `X-Forwarded-For`
entry chosen from a trusted peer, is refused with 429 and occupies no slot
(see [authentication](AUTH.md)). An mTLS request without a verified client
certificate is HTTP 401 and occupies no slot in any table. A verified chain
keys the agent listener's ingress bucket by the node URN on the leaf, or by
the leaf fingerprint when that URN is absent, before `AuthenticateAgent`.
Still-usable renewal leaves of one node share that bucket. A failed
authentication has spent that token.

`trusted_proxies` (default empty) is the list of CIDRs whose TCP peers may
supply `X-Forwarded-For`. An empty list keeps every public-listener
pre-authentication bucket on the TCP peer, so a forwarding header cannot
choose a bucket. The agent listener's ingress key is the node URN, or the
leaf fingerprint when the leaf has no node URN, either way. Production
either terminates TLS on `fvpn-control` or sets `trusted_proxies` to the
proxy's source addresses. A proxy that connects from several addresses is
several CIDRs in that list: each source address as a /32, or one covering
prefix that is still at least /8 for IPv4 or /32 for IPv6. `0.0.0.0/0`,
`::/0`, and any shorter prefix are rejected, because trusting the world lets
any peer choose its bucket. Write an IPv4 proxy as an IPv4 CIDR. When the TCP
peer is inside a listed CIDR, the public listener walks `X-Forwarded-For`
from the right, skips trusted hops, and stops after 64 entries. The chosen
address is the connection principal for the per-class ingress tables, the
anonymous table, and the browser login and session token buckets (IPv4 per
address, IPv6 per /64). Parsing keeps a bracketed host whole, parses an
unbracketed multi-colon string before stripping a trailing port, and accepts
eight hextets written with a zero-width `::` as that address, so a trailing
hextet cannot move a /64 into a trusted prefix. An address that falls inside
a trusted CIDR is itself a hop, so the list is proxy addresses only. The
agent listener does not read the header. Its ingress key is the node URN on
the verified leaf, or the leaf fingerprint when that URN is absent, so a proxy
in front of it does not choose the bucket. Subject
buckets stay on the node or session scope. The login
concurrency gate remains one process-wide gate of `max_concurrent`. Access
logs record the request ID, route, status, and duration. Prometheus
labels are route, status, class, and limiter. The peer address is absent
from both.
`X-Real-IP` and RFC 7239 `Forwarded` are not read. Replicas do not share
limiter state, so each replica applies its own budget and the deployment
budget is the per-process budget times the replica count.

When a table is full, a new principal is admitted by walking from the tail
and evicting the first bucket that is idle with a full token count or has
been idle for more than one hour. The walk stops at that bucket and continues
through every depleted bucket in front of it, up to the size of the table.
A newcomer is refused with HTTP 429 and `Retry-After` of one second only when
no bucket on that walk is eligible. Together with the anonymous `/48` cap of
`min(max_rate_principals / 2, 64)`, that is the bound on a full table refusing
newcomers. Ingress tables and the anonymous class table each use one rate.
The subject table mixes class rates. The full walk is what lets a full
browser bucket leave ahead of a run of slower heartbeat tails.

Rate buckets and concurrency gates stay separate for browser, read, agent
control, heartbeat, lease, and usage traffic. The loaded operation ids
`EnrollNode` and `ReceiveProviderWebhook` use the anonymous class,
`SubmitObservation` uses heartbeat, `RenewServingLease` uses lease, and
`SubmitUsageBatch` uses usage. Class `read` is the admin list reads
`ListAuditEvents`, `ListNodes`, `ListNodeIncarnations`, `ListMembers`, and
`ListAdminDevices`. Its subject bucket `read_rate` defaults to 30/s burst 60
per session, so one operator screen can page three of those lists (five
pages each, `limit=100`) without a 429. The request past that burst of 60
without refill is 429, and `Retry-After` is unchanged. The separate read
ingress table still uses 20/s burst 60 per address, which can bind before
the session's 30/s allowance. `GET /admin/operations/{operation_id}`
(`getAdminOperation`) stays on `browser_rate`; the contract has no
`GET /admin/operations` collection. Class `browser` is every other non-agent
route, including node and member detail. Its subject bucket `browser_rate`
defaults to 10/s burst 30, half of `ingress_rate` (20/s burst 60), so two
operator sessions on one address can each spend a full subject budget before
the shared browser ingress table binds. The calibration arithmetic is in
[authentication](AUTH.md).

Body caps are separate from those rate buckets. Browser routes and admin
list reads use `browser_body_bytes` (default 1 MiB). Agent control, heartbeat, lease
renewal, and anonymous enrollment use `agent_body_bytes` (default 1 MiB).
Provider webhooks use `webhook_body_bytes` (default 1 MiB). Usage batches use
`usage_body_bytes` (default 8 MiB). A body larger than its class cap is HTTP
413 `PAYLOAD_TOO_LARGE` (`Request body exceeds the configured limit.`) and the
extra byte is not parsed. A body within the cap then passes a JSON
well-formedness check, except webhook bodies, which stay raw for provider
signature verification. Up to `canonjson.MaxBytes` (1 MiB, the signed
canonical-document bound) the check is `canonjson.Canonicalize`. Above that
bound, through the class cap, a streaming walk in `internal/httpapi` applies
the same rules: valid UTF-8, no byte order mark, no unescaped control
character (including NUL), no lone UTF-16 surrogate in a `\u` escape, no
duplicate key at any object level after unescaping, nesting at most
`canonjson.MaxDepth` (256), and integers within ±(2^53−1) with no fraction,
exponent, leading zero, or negative zero. Trailing data is rejected. The walk
retains the nesting depth and the keys of objects that are still open. On an
agent mTLS body it also reads every `node_id`, `node_incarnation_id`, and
`incarnation_id`, including nested usage events, so identity does not
`json.Unmarshal` the body into a second `any` tree. Failure is HTTP 400
`MALFORMED_REQUEST` (`Invalid JSON document.`). A body of at most 1 MiB, and
a larger body whose schema the streaming checker does not cover, then goes
through `openapi3filter.ValidateRequest`, which decodes an `any` tree. A body
above 1 MiB with a covered schema, including `SubmitUsageBatch`, is checked
during the walk and `ExcludeRequestBody` skips that tree. Schema failure is
HTTP 422 `VALIDATION_FAILED`. A node or incarnation field that differs from
the certificate is HTTP 403 `INCARNATION_MISMATCH`, after the schema check.
`fvpn_control_rate_limited_total` counts HTTP 429 responses only.

Auth routes are additionally bounded per connection principal (the TCP peer,
or the client derived from `X-Forwarded-For` when that peer is listed in
`trusted_proxies`). Limits are per process, with a bounded principal map;
deployment replicas multiply capacity. If horizontally scaling, budget limits
across replicas or add a shared limiter. A saturated limiter returns 429 with
`Retry-After`, never acknowledges work.

## Configuration and startup

`fvpn-control -config control.json [-migrate-on-start]` reads strict JSON and then
`FVPN_<UPPERCASE_JSON_FIELD>` overrides. Lists and rate buckets use JSON values in
the environment; durations are integer seconds. `trusted_proxies` defaults to
an empty list. `FVPN_TRUSTED_PROXIES` is a JSON array of CIDRs, for example
`["203.0.113.0/24","2001:db8:1::/48"]`. The defaults and complete typed
setting list are in `internal/config/config.go`. Every rate bucket's `per_second` must
lie in `0.00001`–`100000` inclusive and its `burst` in `1`–`100000`. `Config.Validate`
reports `invalid rate bucket: <json name>` for `ingress_rate`, `browser_rate`,
`agent_rate`, `heartbeat_rate`, `lease_rate`, `usage_rate`, `anonymous_rate`,
`read_rate` and `login_rate`, and `invalid rate bucket: login_subject_per_minute`
when that window is outside `1`–`100000`. The usage-domain check
`ValidateUsageCentralBounds` applies the same bounds to `usage_rate` and reports
`usage_rate: invalid usage_rate bucket`. A limiter's token wait is capped at 100000
seconds, the refill time of one token at the minimum rate; a non-positive or infinite
rate also waits that cap. `docs/control/config.example.json`
contains only deployment placeholders. Database DSN and optional OIDC client
secret are read from files; TLS key material is loaded from its file. Effective
configuration redacts file paths and OIDC settings and never includes contents.
`trusted_proxies` is not a secret and is left visible.
Do not put DSNs or secret contents directly in configuration/environment values.
The example includes all five domain files, in central config order:
`members_config_file`, `dns_config_file`, `nodes_config_file`,
`policies_config_file`, and `usage_config_file`. Supply the corresponding domain
settings as described in [composition](COMPOSITION.md#lifecycle-and-responsibilities).

Use a DDL-capable connection only for explicit migrations; use a least-privileged
runtime identity otherwise. Apply embedded migrations before either process starts.
The five-digit migration `00100_control.sql` adds session/login-flow tables,
operation metadata, delivery evidence and dead-letter state. Periodic control
cleanup deletes expired login/session/idempotency scratch only; it never removes
member, operation, billing or audit history. Audit retention remains the database
retention policy (recommended 180 days); service-log rotation should enforce the
recommended seven days (§16.4).

Public TLS and agent mTLS use the configured certificate/key. The agent CA is
separate configured trust. `/healthz` indicates the process can respond; `/readyz`
pings PostgreSQL. Agent health probes also need a valid client certificate. Signals
stop acceptance and drain requests under a bounded shutdown timeout. Read-header,
read, write and keepalive deadlines are startup settings. Startup logs intentionally
omit underlying provider/driver/TLS error strings, which can contain credentials.

The `effective configuration` record includes `build` from `pkg/buildinfo`.
`fvpn-control -version` prints that build line (module version and commit
when available) and exits 0 without reading configuration.

Run `fvpn-control -config control.json -check-config` as the service user
to check settings and files offline, including the loopback IP and port in
`metrics_address` and private permissions on `netbird_token_file`. With
control stopped, `-check-connections` repeats those checks, connects to the
database once, reads OIDC discovery and each configured Stripe price, then
opens `public_address`, `agent_address` and `metrics_address` together and
closes them. The check makes no NetBird request. Check access from members,
nodes and monitoring separately. Each mode reports one line per check and
exits 1 on any failure, 0 otherwise. A Stripe failure can leave control
running with checkouts or the billing portal unavailable.

Both `-check-config` and `-check-connections` reject a remote database host without verified TLS and never connect to it. The packaged systemd units run `-check-config` before each start. A direct start without that check logs one warning and continues to open the database. The walkthrough’s journal step still counts lines containing “without verified TLS”.

On an issuer mismatch the check says `the discovery document issuer must match oidc_issuer exactly, trailing slash included` without repeating either value. At startup `listening address unusable` names the setting and
reason and includes the address only when safe. Check the host and port, local interfaces, address family, ports
below 1024 and collisions with another listener or a running service.
See [connection checks](COMPOSITION.md#lifecycle-and-responsibilities).

The control metrics listener serves plain HTTP `GET /metrics` on `metrics_address`
(default `127.0.0.1:9091`, loopback IP literals only), using the registry shared
with domain builds. It exports `fvpn_control_http_requests_total{route,status}`
with bounded normalized route labels and `fvpn_control_rate_limited_total{class,limiter}`
(`limiter` in `{"address","subject","concurrency"}`) for HTTP 429 responses (D-060).
The per-class API concurrency gate uses `limiter="concurrency"`. Login and session
concurrency refusals on `/auth/*` use `limiter="address"`.
`fvpn_control_db_pool_max_connections` is the size of control's database connection
pool, `control_db_max_connections` in `control.json`: 10 unless it is set, and at
most 60 (#664, #666). Control refuses a value outside 10 to 60 at startup and logs
`invalid startup setting` naming it. `fvpn_control_db_pool_connections{state}`
counts its connections `acquired`, `idle` and `constructing`, and
`fvpn_control_db_pool_acquires_total`, `fvpn_control_db_pool_waited_acquires_total`,
`fvpn_control_db_pool_acquire_wait_seconds_total` and
`fvpn_control_db_pool_canceled_acquires_total` count the acquires, those that waited
for a connection to be released or opened, the seconds they waited, and those that
gave up before they got one. They are read from the pool at each scrape and describe
this process only; `docs/control/WORKER.md` describes the worker's.
`fvpn_control_db_request_connections` is a histogram, with buckets 0, 1, 2, 3, 5 and
10, of the most of those connections each request on either listener held or waited
for at once, observed when its handler returns, also when it panics, and
`fvpn_control_db_multi_connection_requests_total{route}` counts the requests that
reached more than one, by the route label of `fvpn_control_http_requests_total`
(#668). Only acquires made with the request's context count. A request that holds
one connection and waits for a second needs two free at once. Every admin or member
change, and every agent post sent with an `Idempotency-Key`, is a command that runs
in one transaction, and some commands take a second connection while it is open: a
usage upload records a rejected batch, and the node certificate and device
revocation commands read. Control therefore opens at most one command transaction
fewer than its pool size, so those commands cannot hold every connection and wait on
one another for a second (#670). `fvpn_control_command_transactions_limit` is that
limit, `fvpn_control_command_transactions` counts the command transactions open now,
and `fvpn_control_command_transaction_waits_total` counts the commands that found
every slot taken and waited for one. Waiting commands take slots in arrival order,
and one still waiting when its request ends answers `DEPENDENCY_UNAVAILABLE` without
having written anything. The limit prevents that stall only while no request holds
more than two connections at once, which `fvpn_control_db_request_connections`
shows.
`fvpn_control_tls_certificate_not_after_seconds{certificate}` is the earliest expiry,
in Unix seconds, of the server chain both listeners serve (`server`) and of
`agent_ca_file` (`agent_ca`) (#570). Control rereads `tls_certificate_file` and
`tls_key_file` every minute and serves a renewed pair to new connections on both
listeners without a restart. It refuses a pair it cannot read, a certificate and
key that do not match, or a certificate that is not valid now, keeps the working
pair, and logs `control TLS certificate reload failed` with a fixed `reason` once
per refusal; when it takes a new pair it logs `control TLS certificate reloaded`
and sets the `server` value (#618). Control rereads `agent_ca_file` on the same
interval, so a node CA can be added to the bundle before a rotation and dropped
after it without a restart. It refuses a bundle it cannot read, one that is cut
off or holds a block that does not decode, a certificate that cannot be parsed or
is not a CA, or a bundle with no CA valid now, keeps the working bundle, and logs
`control agent CA reload failed` with a fixed `reason` once per refusal; when it
takes a new bundle it logs `control agent CA reloaded` and sets the `agent_ca`
value. A node whose CA was dropped is refused on new handshakes and resumed
sessions, and a request on a connection already open gets 401 and closes it.
Startup refuses the same bundles except one with no CA valid now (#620).
Control also reads the vault's key ledger at startup and every minute and exports
`fvpn_control_signing_key_not_after_seconds{purpose}` for the six purposes
`fvpn-vault-keys rotate` manages: `desired-state`, `lease`, `recovery`,
`ledger-epoch`, `node-ca` and `bootstrap-secret` (#648). The value is the
`not_after`, in Unix seconds, of the key control would use now: the active key
inside its validity window, and for `node-ca` only the configured `ca_key_id`. It is
0 when control has no such key or cannot read the vault; a failed read waits at most
5 seconds for the vault's lock and logs `control signing key expiry read failed`
with a fixed `reason` once per failure, and a read cut short by shutdown changes
nothing. A rotation shows within a minute. Control never signs releases, so release
keys are not exported. With the optional
`public_origin_tls_check_seconds` set (300 to 86400; absent means off), control
connects to the `public_origin` host at startup and then on that interval and
verifies the chain the HTTPS front serves against the system trust store.
The front check and `public_origin` require an ASCII host. An empty explicit port, as in `https://vpn.example.com:`, uses port 443.
`fvpn_control_public_origin_tls_not_after_seconds{host}` is the earliest expiry of
the verified chain without its trust anchor, or of every certificate served when
verification fails, and keeps its value from the last check that received a chain.
`fvpn_control_public_origin_tls_check_success{host}` is 1 when the last handshake
verified and 0 otherwise. A failed check logs a fixed `reason`, never the TLS
error text (#602).
With the same setting, control checks the NetBird management host from
`netbird_url` in the members configuration the same way, on the same interval, and
exports `fvpn_control_netbird_tls_not_after_seconds{host}` and
`fvpn_control_netbird_tls_check_success{host}` with the same meaning; a failure logs
`NetBird management TLS check failed`. No second check runs when that host and port
are `public_origin`'s (#616).
With the same setting, control also checks the identity provider host from
`oidc_issuer`, where members sign in, and exports
`fvpn_control_oidc_issuer_tls_not_after_seconds{host}` and
`fvpn_control_oidc_issuer_tls_check_success{host}` with the same meaning; a failure
logs `identity provider TLS check failed`. No third check runs, and these two
gauges are not exported, when that host and port are `public_origin`'s or
`netbird_url`'s, as with an issuer NetBird embeds (#631).
`fvpn_fup_mode_override{engine,mode}` is 1 for the fair-use mode override
each engine (`policies`, `usage`) loaded from the policies file, and 0 for the
other values (#575). Startup
logs record the actual bound address, including an ephemeral port when configured
as zero. Metrics starts and drains with the other listeners; a listener failure
stops the application. Control and worker need distinct metrics ports when hosted
together.

No latency/SLA, fleet enforcement timing, real device or arm64 runtime claims are
made. Both architectures are cross-compiled; §16.5 targets require a separate
recorded load/device evaluation.

## Checks

```sh
make -f mk/control.mk control-verify
make -f mk/control.mk control-test-integration
make -f mk/control.mk control-test-integration-race
make go-fuzz-smoke
make go-lint
```

Integration tests use `internal/db/dbtest`, require `FVPN_TEST_DATABASE_URL`, and
create/drop only random isolated databases. Make recipes use disk scratch under
`.agent/tmp` and remove it on exit. Unit tests use local httptest providers and
need no external network, root or Docker. `control-test-integration-race` runs the
same integration tests under Go's race detector, which reports concurrent access
to memory without synchronization (#672). It needs cgo and a C compiler, so it
sets `CGO_ENABLED=1`, and it takes several times as long as the plain run. CI runs
it in the control workflow's `race` job, and the Go workflow's `race` job runs
`make go-test-race`, every package's tests under the detector.

`make go-fuzz-smoke` runs each fuzz target in the packages that read network
input, the billing webhooks, resolver answers, forwarded client addresses, node
certificate requests and signed envelopes, for ten seconds, and CI runs it in the
Go workflow's `fuzz` job (#674). A fuzz target feeds generated input to one parser
and fails when a property it states does not hold. Go saves an input that fails
under the package's `testdata/fuzz`; committed there, it runs with every
`go test`. A test in `tests/ci` fails when a fuzz target runs in no CI job.

## Toolchain security

Control CI uses Go 1.27.3. The supplied Go 1.27.1 baseline has reachable standard
library advisories; Go 1.27.3 fixes the reported issues. See the official
[Go release history](https://go.dev/doc/devel/release#go1.27.3). Deployment and the
repository-wide Go workflow should use at least this patched release; the shared
minimum directive remains unchanged for the orchestrator to coordinate.

Ingress and authenticated traffic use separate bounded limiter instances (§14.6).
Each class has its own ingress table, enrollment and webhooks have a separate
anonymous class table, and authenticated subjects have another. `max_rate_principals`
bounds each instance independently. One IPv6 /48 holds at most
`min(max_rate_principals / 2, 64)` anonymous principal slots (64 at the
default cap of 10,000) and cannot evict a browser, read, agent, heartbeat,
lease, usage, or subject bucket. A full table walks from the tail until it
finds an idle-full bucket or the table ends.
Existing heartbeat/lease/usage classes retain independent per-principal keys.
Every framework 429 includes `Retry-After`, including `/auth/*` rate and
concurrency rejections and the API concurrency gate. These remain process-local
limits.
