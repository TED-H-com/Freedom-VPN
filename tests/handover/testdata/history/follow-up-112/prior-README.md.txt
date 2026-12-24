# Freedom VPN

**English** · [繁體中文](README.zh-TW.md)

[Project website](https://ted-h-com.github.io/Freedom-VPN/en/) · [專案網站](https://ted-h-com.github.io/Freedom-VPN/) · [Delivery guide](docs/DELIVERY.en.md)

**[Download v1.0.0](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.0)** · [Latest release](https://github.com/TED-H-com/Freedom-VPN/releases/latest) · [Verify a download](packaging/distribution/VERIFY.md) · [Changelog](CHANGELOG.md)

Freedom VPN is an open-source platform for running a membership-based VPN on
your own hosts. Self-hosted NetBird coordinates connections. Freedom VPN manages
subscriptions, devices, usage and Ubuntu exit nodes.

## Release status

**v1.0.0 is the first formal release**, marked Latest on GitHub. The project
published the software and the project site without deploying a production service,
registering a domain or opening provider accounts. **There is no hosted
Freedom VPN service.** Supply your own hosts, domain, identity provider and
payment account. The six archives have no operator signature.
The [superseded preview](https://github.com/TED-H-com/Freedom-VPN/releases/tag/preview-20261222-5ea308e6)
remains downloadable.

- **Members** can follow setup steps for their system, copy the exit name shown
  in NetBird, and check daily usage and renewal status.
- **Administrators** can distinguish a connection from recorded traffic, search
  audit history by request ID and retry an individual node's failed update.
- **Operators** get central systemd units, checks before startup and messages
  that name the step that failed during node installation or recovery.

### What the repository checks

The [device activity integration test](internal/members/httpadapter/activity_integration_test.go)
checks admin-only traffic and connection filters. The [D164 Linux isolation lab](docs/e2e/at/isolation/d164-acceptance.md)
recorded 27 passes and 2 blocked cases. On the v1.0.0 release tree,
1,701 portal tests passed across 157 test files.
On the hosted runner, 32 of 33 end-to-end scenarios passed, 1 was blocked (`member-ipv6`) and 0 failed.
[Portal CI](.github/workflows/portal.yml)
exercises the browser against test services. [Release dry run](.github/workflows/release.yml)
runs `make release-checks` and a node release rehearsal. Started manually from
`main`, a `release/*` branch or a version tag, it stages six unsigned release
archives, records GitHub build provenance for each archive in `SHA256SUMS`
and schedules native checks of the server binaries and desktop clients.
Check the run for the exact commit to see which jobs passed.

The [Installer workflow](.github/workflows/installer.yml) runs lint, library tests and both architecture builds on matching changes. A manual start also runs the privileged systemd suite on a hosted `ubuntu-24.04` runner. The `lab` job runs `make -f mk/installer.mk installer-test`. It tests installation, re-enrollment, removal, first boot on clones and upgrades under real systemd. Boot tests cover interrupted switches and rollbacks, and an agent requesting recovery of an abandoned health check with the timer stopped. When the updater refuses to seed the same release, the suite checks that the installed release, the updater’s recorded baseline and the node identity are unchanged, the previous install journal is kept under a new name and seeding succeeds on retry. It replays an interrupted rollback and checks real systemd output to confirm cancellation of a stalled NetBird start.

### What operators still need to measure

- **Not yet measured on real devices** — Windows, macOS, iOS and Android sign-in,
  exit selection, traffic, network changes and DNS failover (AT01, AT09, AT21).
  Member IPv6 (AT11) and the full set of crash, reboot, NetBird and updater
  transitions (AT13) still need testing.
- **Hardware and networks** — Test Ubuntu 24.04 LTS on physical amd64 and arm64
  hosts, including double NAT, direct and relay paths, MTU and capacity under
  load (AT05, AT09, AT23). Cross-compilation and emulation cannot establish
  throughput. Clock rollback (AT29) needs a guest with an independent clock.
- **Deployment** — Validate your IdP and MFA, domains and TLS, payment sandbox
  (AT03, AT04), commercially licensed DNS threat feed (AT22), DNS lists and operating
  parameters. A production deployment with your providers is not yet measured.

Exit isolation applies to forwarded traffic. It provides no device kill switch
or control over local Wi-Fi or LAN traffic. If the VPN route drops, the device
may use its ordinary connection. Private DNS or DNS over HTTPS can bypass
resolver policy. Freedom VPN does no TLS interception. See the
[delivery guide](docs/DELIVERY.en.md#verification-scope-and-known-limits)
and [member guide](docs/handover/member-guide.md) for limits and test steps.

### Known limits

- **Tunnel probe** — Synthetic probe attestation verifies local bidirectional forwarding through the permitted sockets, but production still lacks an authenticated, challenge-bound endpoint receipt confirming remote identity and the observed public egress address.
- **PostgreSQL files** — The PostgreSQL file pre-check skips `SSL_CERT_FILE` when `sslrootcert=system` and skips all files for a URI with a literal question mark, slash or comma inside a bracketed host, so these files can exceed 1 MiB and a named pipe can block checks or startup. A PostgreSQL file replaced between the pre-check and the driver’s own read is not detected. The driver reads the root CA file even with `sslmode=disable` on TCP connections, so the 1 MiB and regular-file rule applies to it in that mode too.
- **Re-enrollment** — Use a token for the same node record with `reenroll`. With another node’s token, the agent refuses the retained usage store and never writes `setup.key`. After 60 seconds `fvpn-node-netbird-up.service` times out waiting for it. `reenroll` reports the failed unit and both recovery options. Unfinished re-enrollment blocks `remove`, `install`, `upgrade` and `image-prepare`. Retry `reenroll` with the original token file path and enrollment address, or run `remove --purge` to discard the request, current and retired identities, usage data and update journal before reinstalling. For a different node record, purge first, then run `install`.
- **Installer compatibility** — Keep other workloads from reusing link or namespace names during installation, rollback or removal because a name can change between the final ownership check and marking or deletion. Older installers left dummy links and network namespaces unmarked, so removal can stop after deleting the service units if those objects are still present. Verify uncertain package ownership manually. The installer reads release history only from update journal schemas 1 and 2. When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active. The installer cannot repair a malformed enrollment reply from control.
- **Boot recovery** — At boot the watchdog and agent can start independently of NetBird, but an automatically restored tunnel may forward traffic before the kernel drop rules are installed. If the service manager refuses the agent’s request to start the updater, member forwarding remains blocked until an independent updater completes recovery.
- **Route withdrawal** — After an upgrade, a withdrawal stays `partially_succeeded` if the original installation cannot be verified. Check the exit’s current intent and the new operation for it. Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again.

## Download and verify

Choose an archive and `SHA256SUMS` from [v1.0.0](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.0).
Linux includes the API, worker, tools, units and portal. Each desktop ZIP
contains the official NetBird 0.82.0 installer and `START.txt`.

The server archive includes all six central settings files, the nginx site
and headers, and a pgBackRest example in `examples/`. Follow `server/START.txt`
through the checks and the one command that enables both services.

| System | amd64 | arm64 |
|---|---|---|
| Linux | `freedom-vpn-server-linux-amd64.tar.gz` | `freedom-vpn-server-linux-arm64.tar.gz` |
| Windows | `freedom-vpn-client-windows-amd64.zip` | `freedom-vpn-client-windows-arm64.zip` |
| macOS | `freedom-vpn-client-darwin-amd64.zip` | `freedom-vpn-client-darwin-arm64.zip` |

**There is no operator signing key for this release.**
Check the GitHub Actions build record against the release commit. In the
download directory, run the first command with GNU coreutils. Require `OK`
beside your exact filename. Replace `<file>` with that name and run the second
command to verify the attestation. It records which workflow and commit
built the archive. It carries no operator signature.

```sh
sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify <file> --repo TED-H-com/Freedom-VPN
```

Stop on a mismatch. A checksum alone cannot identify the publisher.
For your own distribution, follow the [verification guide](packaging/distribution/VERIFY.md)
to stage all six files and the list at the matching revision. Sign the list
offline with your own key, substituting your paths.

```sh
FVPN_DISTRIBUTION_SIGNERS=/etc/fvpn/release.allowed_signers FVPN_DISTRIBUTION_SIGNING_KEY=/etc/fvpn/offline/distribution make release-sign
```

Give recipients your OpenSSH allowed-signers file with the public key out of band.
They can then run `make release-verify`. Exit nodes have a
[separate signed update process](docs/updates/release-process.md).

## What it does

| Area | Capabilities |
|---|---|
| Membership and devices | Connect subscriptions to service access, manage device allowances, suspend members and revoke devices |
| Exits across locations | Enroll Ubuntu nodes, assign member groups, check readiness and choose when to publish or disable exits |
| Usage and fair use | View usage across a member's devices and exits, with configurable fair-use speed adjustments |
| Exit isolation | Apply Internet-only forwarding rules at the node to separate member traffic from the host, private networks and other members |
| DNS and domain policies | Manage domain block and allow lists and malicious-domain protection through the service's DNS resolvers |
| Updates and recovery | Assign target releases, track signed updates and health checks, and recover from update failures with rollback and restore guides |

## Screenshots

| Administrator overview | Member service |
|---|---|
| ![Administrator overview: serving exits, node health, update results and active members](apps/portal/docs/screenshots/admin-overview.png) | ![Member service page: service state, plan, service end and fair-use reset](apps/portal/docs/screenshots/member-service.png) |
| Nodes | Usage and fair use |
| ![Node list with control link, datapath, policy, isolation and update state for each exit](apps/portal/docs/screenshots/admin-nodes.png) | ![Member usage page with recorded usage and a fair-use speed adjustment in effect](apps/portal/docs/screenshots/member-usage-throttled.png) |

The portal ships in English and Traditional Chinese. These captures show the Traditional Chinese interface in the
portal's mock mode with test data. The identity switcher in the header exists only in that mode. More are in
[`apps/portal/docs/screenshots`](apps/portal/docs/screenshots).

## Connect with the official app

For a configured service, your operator supplies the member portal and NetBird
management URLs. The portal manages your account. The app handles the VPN connection.

1. **Sign in to the member portal.** Confirm active service access, your device
   allowance and the exits available to you.
2. **Set up NetBird.** Install the official app version listed in the
   [member guide](docs/handover/member-guide.md), set its **Management URL** to your
   operator's address from **Getting Started**, and sign in with the same identity used in the portal.
3. **Check device authorization.** Return to the portal's device list and wait for
   the device to show **Authorized**. Authorization is automatic when identity,
   membership and device allowance checks pass. Contact the operator if it stays **Pending**.
4. **Choose an exit.** Manually select an available exit in NetBird to send traffic
   through it. **Available Exits** lists the name to look for in the app.
   If the portal stops before the last page, it says “Only part of the exit list is shown.”

See the [member guide](docs/handover/member-guide.md) for platform-specific setup
and DNS settings, and the [version matrix](docs/netbird/VERSIONS.md) for app versions.

## How it fits together

```mermaid
flowchart LR
    Portal[Admin and member portal] --> Central[fvpn-control + fvpn-worker]
    Central --> DB[(PostgreSQL)]
    Central -. Policy and access .-> NetBird[Self-hosted NetBird]
    NetBird -. Verified peer observations .-> Central
    NetBird -. Connection coordination .-> App[Official NetBird app]
    NetBird -. Connection coordination .-> Exit[Ubuntu exit node]
    Central -. Signed policy and leases .-> Exit
    Exit -. Usage and observations .-> Central
    App == WireGuard tunnel: direct or relay ==> Exit
    Exit == Member traffic ==> Internet[Internet]
```

The control plane manages identity, configuration and accounting. Ordinary member
traffic travels through the selected exit. Each exit runs the node agent and
updater, with nftables and traffic control for enforcement. The
[product specification](docs/spec/PROJECT_SPEC.zh-TW.md) (Traditional Chinese)
describes the full architecture.

### Check who connected

Sign in as an administrator and open **Devices**. Each row identifies the member
and device. Two filters answer different questions.

| Filter | Evidence shown |
|---|---|
| Only devices observed connected | The worker last saw the authorized device connected to NetBird after verifying its owner. |
| Only devices with recorded traffic | The end of the latest retained interval with nonzero upload or download. Select the reporting exit to open its node page. |

Bookmark `/admin/devices?connections_only=true` or `/admin/devices?traffic_only=true`.
Selecting both requires both signals. A device can connect without using an
exit. A short connection between polls can go unseen. These times describe
past observations and cannot establish current presence.

With an administrator session, the equivalent [API](contracts/openapi.yaml) request is

```http
GET /api/v1/admin/devices?connections_only=true&traffic_only=true&limit=50
```

The response can include `member_display_name`, `last_peer_connected_at` and
`last_traffic` with `interval_end` and `node_id`. Times use UTC. Keep the
same filters when following a cursor. These fields are for administrators only.
The worker retains the latest positive observation time per device. It records
no browsing destinations. Discovery records a device authorization denial only when the decision changes, including when the denial reason changes. Every explicit authorization attempt by an administrator is audited.

### Local measurements

The member and admin device lists share pagination logic. Admin filters feed
both the API request and its cache key. If authorization fails because of
membership or device limits, the audit uses the peer from the original device
lookup, saving one database query per denial.

Both builds used the same Vite production settings. The browser loads only
the member entry script at first. It loads `AdminRoutes` after administrator
authorization. The larger admin
file includes the expanded screens and both language dictionaries. The v1.0.0 gzip
sizes use `gzip -9`.

| JavaScript | #725 bytes | v1.0.0 bytes | #725 gzip bytes | v1.0.0 gzip bytes |
|---|---:|---:|---:|---:|
| Initial member script | 452,323 | 429,530 | 139,664 | 132,625 |
| AdminRoutes | 195,361 | 467,992 | 40,562 | 110,229 |

The portal reuses a date formatter for each language and rebuilds it when
the local offset changes at either of two fixed dates in January and July.
On v1.0.0, formatting 100 timestamps took **0.102 ms** with reuse and
**2.583 ms** without (median of 21 local runs on Node.js v24.23.0).
These times exclude page rendering and network time. Accounting months stay in UTC.

In the [local fixture](internal/netbird/adapter_test.go), peer discovery took
one NetBird inventory request instead of five.
With 32 known peers for one member, a
[PostgreSQL 17 trace](internal/devices/discovery_budget_integration_test.go)
counted **12 pgx calls**, down from 136. One peer still took 12. Authorization continues to
read back group membership.

## Build from source

### Build the server and desktop release archives

Start in a clean Linux checkout with
Go 1.27.3, Node.js 24, npm, Python 3.11+, Git, Make, GNU tar and coreutils,
gzip, zip and curl. Run from the repository root.

```sh
make release-bundles
```

This runs [packaging/distribution/build.sh](packaging/distribution/build.sh).
It builds the portal, stages the server twice with `-server`, downloads the
official desktop installers and checks their pinned hashes. Find the archives
and `SHA256SUMS` under `dist/distribution/<revision>/`, where `<revision>` is the
full Git commit. Check all six there with `sha256sum --check SHA256SUMS`.

For **one central host**, build just the Linux binaries and systemd units.
Use `-arch arm64` for an arm64 host. The [central build script](deploy/central/build-dist.sh)
writes a flat directory for Step 2 of the walkthrough. In this mode build
the portal, PKI and backup tools separately.

```sh
bash deploy/central/build-dist.sh -arch amd64 -out dist
(cd dist && sha256sum -c central.sha256)
```

## First start and upgrades

1. Follow the [first deployment walkthrough](docs/handover/first-deployment.md)
   for a central host and one exit. From an archive, read `server/START.txt` and
   run `sha256sum -c central.sha256` inside `server/`. Use `bin/` and `systemd/`
   for the programs and units. Serve `portal/` at the HTTPS origin root.
2. Prepare the `fvpn` account, PostgreSQL 17, backups, vault, certificates,
   NetBird, identity and payment settings. The bundled units use a [staging vault](docs/handover/first-deployment.md#what-this-walkthrough-does-not-cover)
   with no protection against rollback of the whole vault.
   Before an upgrade, back up the database. As the migrator, run `fvpn-migrate up`
   then `fvpn-migrate grants`. Migrations `00200` and `00201` cover device activity.
   `00202` stores the portal return path for sign-in. Migration `00203`
   lets a reinstall clear the previous installation’s applied generation.
3. Adapt the [control](docs/control/config.example.json), [member](docs/members/config.example.json),
   [DNS](docs/dns/config.example.json) and [usage](docs/usage/usage-config.example.json)
   examples. Use [deployment §6](docs/handover/deploy.md#6-central-configuration-files-d-026-d-045)
   for all six files under `/etc/fvpn/`, including `nodes.json` and `policies.json`.
   Replace test settings and follow Step 10 for file ownership and permissions.

With both services stopped, run these commands as root. Each settings check
runs as `fvpn` with the environment from its [shipped unit](deploy/central/systemd).

```sh
cd /etc/fvpn
/usr/local/bin/fvpn-control -version
/usr/local/bin/fvpn-worker -version
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url /usr/local/bin/fvpn-control -config /etc/fvpn/control.json -check-config
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-worker.url FVPN_METRICS_ADDRESS=127.0.0.1:9092 /usr/local/bin/fvpn-worker -config /etc/fvpn/control.json -check-config
```

`-version` prints the build and commit. `-check-config` checks settings and local
files offline. Both units repeat it before startup. Repeat the last two commands
with `-check-connections` in place of `-check-config` to check the database, plan
prices and listening addresses. Control also checks identity discovery. The
worker checks NetBird groups, active threat feeds and release origins.
Both checks reject a remote database host without verified TLS before
connecting. A direct start without this check logs one warning and continues
to open the database. Neither mode applies migrations. Stop on any error.

After checks pass, follow [Step 12](docs/handover/first-deployment.md#step-12-enable-start-and-read-back-the-central-units)
to remove NetBird's default policy, run `systemctl daemon-reload`, start control
and check its `/readyz` response. With control running, enable both units and
start the worker on the central host.

```sh
systemctl enable --now fvpn-control.service fvpn-worker.service
```

Check worker readiness and both services' fair-use mode as in Step 12 before
publishing an exit.

### Test a local build

On Linux amd64 install the [release test tools](packaging/distribution/VERIFY.md),
Playwright Chromium and portal dependencies. Set `FVPN_TEST_DATABASE_URL` to a
test-only PostgreSQL 17 admin DSN. From the repository root run

```sh
make release-checks release-platforms release-sign-test release-e2e
```

The tests inspect desktop executables, exercise arm64 commands under QEMU and
run browser tests against the extracted Linux amd64 services and portal.
Signing tests use disposable keys. Check the installed NetBird client and
exit traffic separately as described in the [verification guide](packaging/distribution/VERIFY.md).

## Start here

| Task | Guide |
|---|---|
| Explore the service and its current scope | [Delivery guide](docs/DELIVERY.en.md) · [交付導覽](docs/DELIVERY.md) |
| Run the isolated development stack | [Dev-stack bring-up and teardown](docs/e2e/README.md#bring-up) |
| Prepare a deployment | [Deployment](docs/handover/deploy.md) and [configuration calibration](docs/handover/calibration.md) |
| Deploy one central host and one exit, step by step | [First deployment walkthrough](docs/handover/first-deployment.md) |
| Build, sign and publish a node release | [Release process](docs/updates/release-process.md) |
| Operate members and nodes | [Operator guide](docs/handover/operator-guide.md) |
| Connect a member device | [Member guide](docs/handover/member-guide.md) (Traditional Chinese and English) |
| Back up and recover | [Restore drill](docs/handover/restore-drill.md) |
| Develop against the API | [API contracts](docs/contracts/README.md) |

## Development lab

Review the [lab setup](docs/e2e/README.md) and [runtime prerequisites and assigned
port slots](docs/e2e/RUN.md) before starting. From the repository root, the documented
bring-up, acceptance and cleanup sequence is shown below.

```sh
make -f mk/e2e.mk e2e-up
make -f mk/e2e.mk e2e-test
make -f mk/e2e.mk e2e-down
```

The Docker lab uses test identities, payment fixtures and policy settings, and
includes privileged node containers. Run teardown even when validation fails.

## Repository map

The central API, worker and node services use Go. The portal uses TypeScript,
React and Vite. Central state is in PostgreSQL. Nodes keep durable local state
in SQLite. The node target is Ubuntu 24.04 LTS on amd64 and arm64.

| Location | Responsibility |
|---|---|
| `apps/control`, `apps/worker` | Central API and background work |
| `apps/portal` | Administrator and member interface |
| `internal`, `pkg` | Domain services and shared libraries |
| `node/agent`, `node/updater` | Node enforcement, accounting and updates |
| `contracts`, `db/migrations` | API definitions and persistent data |
| `deploy`, `packaging`, `tests` | Deployment, release tooling and verification |
| `docs` | Specifications, component guides, runbooks and evidence |

## Contributing

See [how to contribute](CONTRIBUTING.md) and [how to report vulnerabilities privately](SECURITY.md).
Read the [product specification](docs/spec/PROJECT_SPEC.zh-TW.md),
[engineering contract](AGENTS.md) and [API documentation](docs/contracts/README.md)
before changing behavior. Keep code, contracts and documentation aligned, run the
checks relevant to the change, and describe how the result was verified.

## Project history

The [delivery guide](docs/DELIVERY.en.md) and [roadmap](docs/ROADMAP.md) describe
current implementation and verification limits. [Findings and decisions](docs/handover/README.md)
and [acceptance records](docs/e2e/README.md) retain the engineering history.

<details>
<summary>Recorded engineering checkpoints</summary>

**Latest archived checkpoint** · [follow-up 111](docs/handover/follow-up-111.md), #714 through #725 at 5ea308e6.
**Previous archived checkpoint** · [follow-up 110](docs/handover/follow-up-110.md), #700 through #713 at 52b95b21.

</details>

## License

Apache License 2.0. See [LICENSE](LICENSE). Third-party components, including
NetBird, retain their own licenses, recorded in the [version matrix](docs/netbird/VERSIONS.md).
Each node release manifest points to an SPDX SBOM, the license notices of every Go module
the node binaries compile and the matching source archive, written by `fvpn-release evidence`
([release evidence](docs/handover/first-deployment.md#step-13-produce-release-evidence-then-build-and-register-the-first-release)).
