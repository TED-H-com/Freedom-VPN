# Control and worker composition

The binaries own configuration loading, the shared PostgreSQL pool and process
signals. Domains are built once with those dependencies before listeners or jobs
start. Adding a domain requires exactly one constructor line in each applicable
list: `control.Domains()` in `apps/control/handlers.go` and `worker.Domains()` in
`apps/worker/jobs.go`. All domain-specific construction belongs in
`wire_<area>.go` or `jobs_<area>.go`. No per-domain calls belong in either `main`.

## Control API

```go
type Dependencies struct {
    Config config.Config
    Pool *pgxpool.Pool
    Browser *auth.Browser
    Metrics *prometheus.Registry
    Logger *slog.Logger
}
type Domain struct {
    Name string
    Build func(context.Context, Dependencies) (Built, error)
}
type Built struct {
    Handlers []any
    Agents auth.AgentAuthenticator
    Middleware func(http.Handler) http.Handler
    Runners []func(context.Context) error
}
func Domains() []Domain
func Servers(context.Context, Dependencies, ...Domain) (*Application, error)
func Run(context.Context, *Application) error
```

`Servers(ctx, dependencies)` builds the production list. Explicit variadic domains
replace that list for composition tests; they do not append to it. A build must
return only its own strict handler sets, not an already composed handler. The
shared composition layer calls `httpapi.Compose` once, rejecting overlapping
operation IDs, and creates the public and agent API handlers with `httpapi.New`.
Duplicate domain names, nil runners, and multiple non-nil `Agents` providers are
startup errors. Zero authenticators leaves agent authorization fail closed. A
single authenticator is used for both listeners; direct mTLS verification and
listener-specific route restrictions are unchanged.

An operation that no handler set implements answers `NOT_IMPLEMENTED`, which a
documented endpoint must never do in a release.
`TestAPI01_EveryContractOperationHasOneProductionHandler` in `apps/control`
checks that every operation in the generated contract has exactly one
production handler set with the generated signature. It reads the `Handlers`
lists in each domain's `Build` source, so a domain that adds or drops a handler
set also updates the type list in that test.

Request flow is `httpapi.Transport → route selection → domain middleware in
registration order → strict API authentication/validation/command handling`.
For registrations A then B, A runs before B on entry and after B on return.
Middleware receives the tracked response and request ID, applies on both API
listeners, and must preserve the request context and original body. It does not
wrap browser auth routes, health or readiness probes. The shared transport keeps
panic recovery, safe error responses and access logging outermost.

`Application.Public`, `Application.Agent` and `Application.Metrics` expose the constructed listeners for
host/testing integration. Domains must never replace their `Handler`. The
control-core domain supplies operations/audit handlers and a supervised periodic
authentication/idempotency cleanup runner. Its transient cleanup errors retain
the existing safe warning/retry behavior.

The control registry is shared with every domain build; a nil `Dependencies.Metrics`
creates a process-local registry before builds run. `GET /metrics` serves that
registry over plain HTTP on `Config.MetricsAddress` (default `127.0.0.1:9091`).
The address must use a loopback IP literal and port; port zero is supported for
tests. The listener is bound, logged with its actual address, supervised and shut
down with the public/agent listeners. A bind failure closes any sockets already
opened and stops control with the `listening address unusable` line described
under `-check-connections` below. Choose separate metrics ports when control and
worker run on the same host.
`fvpn_control_http_requests_total{route,status}` counts public/agent responses after
panic recovery, using normalized route templates, fixed auth/health routes and
`unmatched` for unknown routes. It contains no resource IDs or raw URLs; metrics
scrapes themselves are excluded.

## Worker API

```go
type Dependencies struct {
    Config config.Config
    Pool *pgxpool.Pool
    Metrics *prometheus.Registry
    Logger *slog.Logger
}
type Domain struct {
    Name string
    Build func(context.Context, Dependencies) (Built, error)
}
type Built struct {
    Jobs Registry
    Context func(context.Context) context.Context
    Runners []func(context.Context) error
}
func Domains() []Domain
func Open(context.Context, Dependencies, ...Domain) (*Application, error)
func (*Application) Run(context.Context) error
func (*Application) Once(context.Context) (bool, error)
```

`Open` builds the production list unless explicitly replaced for tests. It merges
registries and rejects duplicate event names before constructing the sole
fenced dispatcher. Context decorators add immutable values in registration order
and preserve cancellation/deadlines. All decorators run before any dispatcher or
runner starts, so one domain can publish a typed dependency consumed by another
without relying on build order. They must not start work, replace the parent
context, or acquire resources. `Once` uses the same decorators for deterministic
dispatch tests. A nil metrics registry gets a new process-local registry.

The application owns the dispatcher, runners and existing metrics/health
listener. There is no second outbox claimant hidden in a domain. Unknown events
still retry and dead-letter; successful work still requires a persisted receipt.
`/healthz` remains liveness and `/readyz` remains a bounded database ping.

## Lifecycle and responsibilities

Both processes log successfully built domain names and their sorted operation or
event names, never secrets or configuration values. A failed setting can return
`config.SettingError`; the binary logs only its setting name, not the wrapped
error or file contents. Members uses this for `members_config_file`.

The first record each process writes, `effective configuration`, also carries a
`build` field from `pkg/buildinfo`, for example
`fvpn-control v1.4.0 (commit 0123456789ab)`. A `modified` note there means the binary
was built from a checkout with uncommitted changes, so it is not a release build.
`TestMain_ControlLogsItsBuildAtStartup` and `TestMain_WorkerLogsItsBuildAtStartup`
keep the field on both binaries.

`fvpn-control -version` and `fvpn-worker -version` print the same line and exit 0
before reading configuration or secrets, so an operator can check an installed
binary before restarting the service. Both commands reject positional arguments
with exit status 2 before reading configuration.
`TestMain_ControlVersionPrintsTheBuildAndStops`
and `TestMain_WorkerVersionPrintsTheBuildAndStops` run both.

`fvpn-control -check-config` and `fvpn-worker -check-config` read the same
configuration and run the file checks a real start makes, without the database
or the network, then exit. Each setting gets one line: `ok`, `skip` with why, or
`FAIL` with the setting and a one-line reason. A count follows, then a line on
what the connection check can reach: the database, Stripe and the listening
addresses, and control's identity provider or the worker's NetBird, threat feeds
and release storage. The exit status is 0 when every check passes and 1
when any fails. A successful offline check writes the setting lines to
stderr and a single JSON record
to stdout with `msg` set to `local configuration checks passed` and the
checked `billing_live` boolean. Failed checks and `-check-connections` write
the setting lines to stdout without a startup log. Failure to write the
report also makes the check fail.
Run it after editing a configuration file and before restarting the service,
because a failed start logs only the setting name.

Both `-check-config` and `-check-connections` reject a remote database host without verified TLS and never connect to it. The packaged systemd units run `-check-config` before each start. A direct start without that check logs one warning and continues to open the database. The walkthrough’s journal step still counts lines containing “without verified TLS”.

若遠端資料庫主機未使用可驗證伺服器憑證與主機名稱的 TLS，`-check-config` 與 `-check-connections` 都會拒絕該設定，且不會連線至該主機。套件提供的 systemd 服務單元會在每次啟動前執行 `-check-config`。若您略過檢查直接啟動，服務會記錄一次警告，再繼續連線至資料庫。操作指南中統計系統日誌內含「without verified TLS」行數的步驟仍然適用。

The units run the check in `ExecStartPre` from `/etc/fvpn`. Each database
open uses the settings it validated, including any diagnostic retry.
Keep `pool_health_check_period` positive and `pool_min_conns` and
`pool_min_idle_conns` nonnegative.

Use regular files of at most 1 MiB each for the main, members, DNS, policies and usage JSON files, the control TLS certificate chain, key and agent CA bundle, each active or retired node CA certificate, and `database_url_file`. The nodes JSON limit is 65,537 bytes. Whitespace counts. Set `installer_seconds` and `preinstalled_seconds` to 60–2,592,000 and supply 1–16 `return_urls` beginning with lowercase `https://`, each at most 2,048 bytes.

請您使用一般檔案。主設定、會員、DNS、政策與用量的 JSON 檔、控制服務的 TLS 憑證鏈、私密金鑰與代理程式 CA 憑證組合、每張現用或已停用的節點 CA 憑證，以及 `database_url_file`，每個檔案上限為 1 MiB。節點 JSON 檔上限為 65,537 位元組，空白字元也計入大小。請您將 `installer_seconds` 與 `preinstalled_seconds` 設為 60 至 2,592,000 秒，並在 `return_urls` 填入 1 至 16 個以小寫 `https://` 開頭的網址，每個網址最多 2,048 位元組。

PostgreSQL uses the explicit DSN first, then the selected service section, environment settings and defaults. A DSN can override `PGSERVICE` and `PGSERVICEFILE`. If the effective password is empty, pgx consults the selected password file even on a Unix socket. To suppress the lookup, set `passfile=''` in a keyword DSN or add `passfile=` to the URI query. An empty environment variable does not suppress `~/.pgpass`. A selected `/dev/null` is a device and fails preflight.

Use regular files of at most 1 MiB each for the selected service and password files, CA, client certificate and key, including home defaults. Socket-only connections skip TLS files. For TCP, pgx v5.11.0 reads the root CA even with `sslmode=disable` but skips the client pair unless `sslrootcert=system` forces `verify-full`. When Go system roots apply, preflight also checks `SSL_CERT_FILE` and eligible files directly in each `SSL_CERT_DIR` directory. Go manages OS defaults and the trust cache.

Use brackets only for IPv6 literals in a PostgreSQL URI. Malformed bracketed hosts are refused before driver parsing. Preflight checks file identity, size, mode and modification time around parsing. Keep paths and parent directories protected and stable through startup and TLS use. The driver reopens files, so a temporary swap, a change preserving metadata or a FIFO substituted after a check can still escape detection or block startup.

PostgreSQL 設定依序採用連線字串（DSN）、選定的服務區段、環境變數與預設值。DSN 可覆寫 `PGSERVICE` 和 `PGSERVICEFILE`。若最後採用的密碼為空，即使走 Unix 通訊端，pgx 也會查詢密碼檔。要停用查詢，請在關鍵字格式的 DSN 設定 `passfile=''`，或在 URI 查詢參數中加入 `passfile=`。將環境變數留空仍可能選用 `~/.pgpass`。若選用 `/dev/null`，預檢會因它是裝置檔而拒絕。

選用的服務設定檔、密碼檔、根 CA、用戶端憑證與私密金鑰（含家目錄的預設檔案）都須為不超過 1 MiB 的一般檔案。只走 Unix 通訊端時略過 TLS 檔案。使用 TCP 時，即使設定 `sslmode=disable`，pgx v5.11.0 仍會讀取根 CA，並略過用戶端憑證與金鑰，但 `sslrootcert=system` 會強制使用 `verify-full`。使用 Go 系統信任根時，預檢也涵蓋 `SSL_CERT_FILE` 與 `SSL_CERT_DIR` 各目錄下符合條件的檔案。作業系統預設值與信任快取由 Go 管理。

PostgreSQL URI 的方括號只用於 IPv6 位址。格式有誤時會在驅動程式解析前拒絕。系統會在解析前後比對檔案身分、大小、模式與修改時間。請保護檔案與上層目錄，在啟動及使用 TLS 期間保持不變。驅動程式會自行重新開檔，短暫替換或保留中繼資料的更動仍可能未被察覺，檢查後若換成具名管道也可能阻塞。

Control checks its own settings, including MFA entries and
pool size, `database_url_file`, `oidc_secret_file` (skipped
when unset), the TLS pair and its chain dates, a current CA in `agent_ca_file`, `metrics_address` (a loopback IP
address and port, as its start requires), and the members, DNS, nodes, policies and
usage files. The worker checks `database_url_file`, `worker_concurrency` against
the pool, and the members, DNS, nodes, policies and usage files. Inside a domain
file the reason names the inner setting: the members file checks the payment key
and webhook secret files, the vault keys and the NetBird token; the nodes file
checks the NetBird token, the signing vault, the node CA against its key, retired
CAs and release origins; the usage file opens its signing vault. Both binaries
share these checks with startup through `CheckFiles` in
`internal/members/runtime` and `internal/nodes/httpwire`.
`TestAPI01_ControlCheckConfigPassesACompleteConfiguration`,
`TestAPI01_ControlCheckConfigNamesEachFailingSetting`,
`TestAPI01_WorkerCheckConfigNamesEachFailingSetting`,
`TestMain_ControlCheckConfigPrintsEachSettingAndFailsWithoutLogging` and
`TestMain_WorkerCheckConfigPrintsEachSettingAndFailsWithoutLogging` break one
file at a time and check that only its line fails and no secret is printed.

A retired CA failure identifies its index in `retired_ca_certificate_files`.
The server certificate and agent CA reloaders log an unchanged file failure
once. The front check and `public_origin` require an ASCII host. An empty explicit port, as in `https://vpn.example.com:`, uses port 443.

`-check-connections` runs the same checks, then tests dependencies and
listeners without changing data. For an accepted database configuration,
each binary opens and closes one test connection with the pool's session
settings. If `database_url_file` passed offline but fails revalidation,
the connection check fails instead of skipping it. The worker separately
rechecks the database URL before opening
the pool for the feed inventory. A failed test connection reports the cause (the
server's refusal with its SQLSTATE, a server that did not answer, an address
where nothing listens, a host name that did not resolve, missing TLS or a
certificate that did not verify) and never prints the database URL.
Control also reads the identity provider's discovery document and
reports an HTTP error, a document that is not JSON or a certificate
this host does not trust. On an issuer mismatch the check says `the discovery document issuer must match oidc_issuer exactly, trailing slash included` without repeating either value. The worker never
reaches the identity provider. Control makes no NetBird call.
The worker uses the NetBird credentials from `members_config_file` and `nodes_config_file`.

The worker reads the NetBird group list once per distinct combination of `netbird_url`, `netbird_deployment`, `netbird_token_file` and effective timeout. The timeout is the shorter of `worker_job_seconds` and the adapter timeout (10 seconds for members, `fetch_seconds` for nodes). Diagnostics omit unsafe listener addresses, storage origins and issuer values.

背景工作服務會依 `netbird_url`、`netbird_deployment`、`netbird_token_file` 與實際逾時時間分組，每組只讀取一次 NetBird 群組清單。實際逾時時間取 `worker_job_seconds` 與介接程式逾時時間兩者中較短者（會員為 10 秒，節點為 `fetch_seconds`）。 診斷訊息會省略可能洩漏資訊的監聽位址、儲存服務來源與簽發者值。

A NetBird failure says why in words (a token NetBird refused, a server with no group
list, no answer, a certificate this host does not trust) and never prints the
token. The worker's start does not call NetBird, so the count then says that
it starts and that its NetBird jobs fail until the check passes. Both binaries
also read each price in the members file's `price_ids` from Stripe once, with
the key in its `api_key_file`: control's member checkouts and billing portal
and the worker's billing jobs call Stripe with that key. The reads change
nothing at Stripe. A failure says why in words (a key Stripe refused or
restricted, a key of the other mode than `live_mode`, a rate limit, no answer
or a certificate this host does not trust) and never prints the key or what
Stripe sent. When Stripe accepts the key, a price a checkout cannot sell is
named by its place in `price_ids`, with why: Stripe has no such price for that
key, or it is archived, one-time or metered, since a checkout starts a
subscription for a quantity of 1. Neither start calls Stripe, so the count then
says that the binary starts and what does not work until the check passes:
members' checkouts and billing portal on control, the billing jobs that change
members' access on the worker, or only the checkout for a plan with a failed
price. When checks with different effects fail, the count names each effect,
separated by semicolons. A file or setting that failed its own check skips the
connection that needs it. The worker last fetches the source of each active
threat feed once, as its next refresh would, with `feed_max_removal_percent`
from `dns_config_file`, and stores nothing: no list, refresh state, audit row or
event, and it takes no refresh lease. It reads active feeds in pages of 32 ordered
by definition ID and closes each read-only transaction before fetching
over the network. It sorts the report by feed code and then revision ID.
A database that did not pass skips this check, and with no active feed there is
nothing to fetch. One line per feed, named by its feed code, says in words why a
refresh would refuse what the source sends (an approval period that has not
started or has ended, a source address a refresh does not fetch from, no answer,
an HTTP error, content over its size limit or other than the approved digest
while no good list is stored, or a list that is empty or changes more than the
removal and addition bounds allow) and never prints the source address or what
it sent. The worker's start fetches no feed, so the count then says that it
starts and that a failed feed's refreshes keep its last good list. Then the
worker reaches each origin in the nodes file's `release_origins` once, the way
its verification of a newly registered release downloads that release's files:
it resolves the host, refuses a host that resolves to an address that is not
public, completes the TLS handshake and sends one `HEAD` request for the
origin's root, waiting at most `fetch_seconds`. Any HTTP answer passes, since storage need not
serve its root, and it downloads nothing. One line per origin, named by its
host when safe, explains failures in words (a host name that did not resolve or resolves to an
address that is not public, a certificate this host does not trust, no answer
or nothing listening), and a nodes file that did not pass skips it. The
worker's start downloads no release file, so the count then says that it starts
and that releases registered meanwhile fail their verification, which is final:
such a release has to be signed again under a new release ID. An empty explicit port uses port 443. For an international host the worker displays the ASCII form and sends the request using the configured host. Last both
binaries open each listening address their start opens, in the same order, keep
them open until every one was tried and then close them all: control's
`public_address`, `agent_address` and `metrics_address`, and the worker's
`metrics_address`. One line per listener names the setting and, when safe,
the address. It explains failures in words (empty, not a host and port, a port that is not a number from 0
to 65535 or a service name this host knows, a host name that did not resolve, no
network interface with that IP address, no networking for that IP version, a
port below 1024, which needs a capability the shipped systemd unit does not
grant, the port of an earlier setting, or another program on the port, such as
the binary itself still running). Run it while the service is stopped, or each
address the running service holds fails. A control `metrics_address` that failed
its own check skips its line. Both starts open the same addresses before any
other work, the worker now before its dispatcher and runners, and a start that
cannot open one stops and logs `listening address unusable` with the setting,
the reason and, when safe, the address, never the operating system's error text,
before the stop line. Control's `-check-connections` then leaves only whether
members, nodes and monitoring reach the listening addresses over the network,
since it opens each one on this host only, and the worker's only whether NetBird
accepts the changes its jobs make, since its NetBird check only reads, and
whether release storage holds each release's files, since the storage check
downloads none. `db.Ping`, `auth.CheckIssuer`, the NetBird client's
`CheckAccess`, the Stripe client's `CheckPrices`, `dnsfeeds.Check`,
`releases.CheckStorage` and `startcheck.Listen` make the connections;
`TestSEC02_DatabaseCheckConnectsOnceAndNamesWhyNot`,
`TestAUTH01_CheckIssuerReadsTheDiscoveryDocumentAndSaysWhyNot`,
`TestAT28_CheckAccessOnlyReadsTheGroupList`,
`TestAT28_NetBirdCheckReadsTheGroupListAndSaysWhyNot`,
`TestBILL01_CheckPricesListsWhatKeepsACheckoutFromSellingEachPrice`,
`TestBILL01_StripeCheckReadsEachPriceAndSaysWhyNot`,
`TestD054_CheckWordsSayWhyARefreshRefusesTheSource`,
`TestUPD02_CheckStorageAcceptsAnyAnswerAndDownloadsNothing`,
`TestUPD02_CheckStorageSaysWhyItCannotReachTheOrigin`,
`TestAPI01_ListenSaysWhyAnAddressCannotBeOpened`,
`TestAPI01_ListenOpensEveryAddressTogetherAndClosesThem`,
`TestAPI01_WriteSaysWhetherAFailedCheckStopsTheStart`,
`TestAPI01_ControlCheckConnectionsReachesTheDatabaseTheIdentityProviderAndStripe`,
`TestAPI01_WorkerCheckConnectionsReachesTheDatabaseNetBirdAndStripe`,
`TestMain_ControlCheckConnectionsAddsTheDatabaseAndFailsWithoutLogging` and
`TestMain_WorkerCheckConnectionsAddsTheDatabaseAndFailsWithoutLogging` run them
against fake servers on loopback ports.
`TestAPI01_ControlNamesTheListeningAddressItCannotOpen`,
`TestAPI01_ControlCheckConnectionsOpensEachListeningAddressAndClosesIt`,
`TestAPI01_WorkerNamesTheMetricsAddressItCannotOpen`,
`TestAPI01_WorkerCheckConnectionsOpensMetricsAddressAndClosesIt`,
`TestMain_ControlLogsWhichListeningAddressStoppedIt` and
`TestMain_WorkerLogsWhichListeningAddressStoppedIt` check the lines for ports
that are in use, shared or on no interface of this host, that no work starts
when one cannot be opened, and that the log names the setting, the safe address and
the reason without the operating system's error text.
`TestD054_CheckFetchesEachActiveFeedAndStoresNothing` and
`TestAPI01_WorkerCheckConnectionsFetchesEachActiveThreatFeed` also use a test
database.

Both services ship as systemd units in `deploy/central/systemd/`:
`fvpn-control.service` and `fvpn-worker.service`. Each file is, byte for byte,
the unit printed in the deploy guide's section on starting the services under
systemd, so copying the file and pasting the guide install the same unit. Both
run as `fvpn` in `/etc/fvpn` with `-config /etc/fvpn/control.json` and read
their own database secret file. Each runs `-check-config` before startup.
The worker starts after control.
`TestHandover_ShippedCentralUnitsAreTheDeployGuideUnits` keeps the files and
the guide equal and checks those settings.

`deploy/central/build-dist.sh` builds the central host's binaries in one step:
every binary the first deployment guide installs in `/usr/local/bin`, for
`-arch amd64` (the default) or `-arch arm64`, into `-out DIR` (default `dist`),
with the units from `deploy/central/systemd/` beside them and a
`central.sha256` list over all of them. Check the copied folder on the central
host with `sha256sum -c central.sha256` before installing. The PKI tools, the
backup tools and the portal assets are built separately.
`TestHandover_CentralBundleScriptBuildsWhatTheGuideInstalls` keeps its program
list equal to the guide's install command, and
`TestHandover_CentralBundleScriptWritesACheckedBundle` runs it and checks every
listed digest.

The server release calls this builder with `-server` for each architecture.
That layout includes the vault tools in `bin/` and all units in `systemd/`.
Run `sha256sum -c central.sha256` from `server/` to verify both directories.
The signed distribution manifest `SHA256SUMS` covers the complete archives,
including the portal assets. The Go version stamp in each binary must match
the checkout revision recorded in `server/REVISION`.

| Central `Config` Setting | Domain | Required Inner Settings | Purpose |
|---|---|---|---|
| `members_config_file` | `members` | Provider/entitlement/device settings (`internal/config/members.go`) | Billing, entitlements, and member device provisioning. |
| `dns_config_file` | `dns` | `upstreams` (`internal/config/dns.go`) | Central DNS policy bundle publishing. |
| `nodes_config_file` | `nodes` | PKI, signing, enrollment, release, and NetBird settings (`internal/config/nodes.go`) | Node enrollment, desired state, leases, and update rollouts. |
| `policies_config_file` | `policies`, `usage` | `fup_sweep_seconds`, `fup_batch_size`, `dns_upstream_profile` (`internal/config/policies.go`) | Central policy catalog and Fair-Use evaluation/coalescing (D-045). |
| `usage_config_file` | `usage` | `signing_config_file`, `raw_usage_retention_days`, `rollup_retention_months`, `audit_retention_days`, `projection_batch_size` (`internal/config/usage.go`) | Usage ledger ingestion, checkpoint/epoch signing (`signing.OpenFileProvider`), and retention (D-045). |

Builds may validate explicit settings, read configured secret files and construct
clients/stores. They must not read flags or environment variables, open their own
pool, call `httpapi.New`, wrap `http.Server.Handler`, launch background goroutines,
or perform transactional external effects. Return background work as runners.
Builds should not acquire resources that need a separate shutdown lifecycle.

A listener, dispatcher or runner returning stops the application. A runner error
is returned as a process failure, cancels siblings and starts graceful shutdown.
SIGTERM/SIGINT also cancel the process context. HTTP drain and runner joins share
one `ShutdownSeconds` deadline; a timeout returns an error and closes listeners.
Runners must honor cancellation and wait for any children they start before
returning. There is no way to forcibly kill a Go goroutine; timed-out binaries
exit, leaving unfinished leased work recoverable. No success is fabricated.

## Members worked example

`members(),` is the only members registration line in each list. Control's build
loads the required `Dependencies.Config.MembersConfigFile`, constructs immutable
services using the supplied pool, returns `httpadapter.Handlers` with those
services, and returns `httpadapter.RequestContext` as middleware. The middleware
retains just the original bounded `Stripe-Signature` header; the framework still
provides original body bytes through `httpapi.RawBody`. There is no
`ConfigureMembers` or post-construction transport wrapper.

The worker build loads the same required settings and constructs the same domain
services. It returns `MemberJobs()`, a context decorator calling `WithMembers`,
and the `RunMemberSchedule` runner. This activates billing inbox dispatch,
reconciliation and device discovery in the actual worker binary. Checkout commits
its intent, completes provider work after that transaction, and returns synchronous
201 (D-031); it emits no `billing.session_requested` event. No business
value is inferred: missing, invalid or unreadable `members_config_file` fails
startup, as do unavailable required secret files. See
[member configuration](../members/README.md#configuration).

The node/policy domain can return a context decorator using
`membersruntime.WithCompiler(ctx, configuredCompiler)`. Member/device jobs read
that compiler when they run, after all decorators have applied. Until a
production compiler is supplied, policy-dependent jobs fail/retry without
claiming node enforcement. No TEST ONLY compiler, plan rate or signer is a
production fallback. The node team still owns persisted node acknowledgements.

## Migration for in-flight branches

To `w3-wire-nodes`, `w3-wire-policies-usage` and `w3-dns-publish`:

- Replace `wireNodeServers`, any second `httpapi.New`, path-switch wrapper and
  post-construction `server.Handler` assignment with a `Domain.Build` result.
  Return strict handler sets in `Built.Handlers`, the node/PKI authenticator in
  `Built.Agents`, and `httpwire.RequestContext` (or its equivalent) in
  `Built.Middleware`. Only one domain may provide `Agents`.
- Replace old `Handlers(pool, log)` or `Jobs()` registration edits with one
  `yourDomain(),` line in each `Domains()` list. Put all dependencies and settings
  in the domain files, using `Dependencies.Config` and the shared pool. Do not
  change `main`, add a second dispatcher, or wrap another domain's handler.
- Return worker registries, context decorators and runners through `Built`.
  Publish the production compiler through `membersruntime.WithCompiler`; member
  jobs consume it at execution time. Keep desired state and observed ACKs separate.
- Share the [NetBird binding and lock convention](../members/README.md#netbird-binding-and-lock-namespace-convention)
  for all writers. Do not independently invent a binding encoding or lock space.

Composition tests can substitute domain builds to supply fake external clients;
a separate subprocess integration test starts the real control/worker binaries
with explicit settings, exercises TLS login, member routes, signed Stripe
webhook replay and durable scheduled work, and verifies clean SIGTERM shutdown.
