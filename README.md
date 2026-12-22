# Freedom VPN

**English** · [繁體中文](README.zh-TW.md)

[Project website](https://ted-h-com.github.io/Freedom-VPN/en/) · [專案網站](https://ted-h-com.github.io/Freedom-VPN/) · [Delivery guide](docs/DELIVERY.en.md)

**Your nodes. Your VPN service.**

Freedom VPN is an open-source platform for teams building a membership-based VPN
on their own infrastructure. It brings subscriptions, devices, usage and Ubuntu
exit nodes across locations into one place, using self-hosted NetBird and its
official apps for VPN connections.

- **Members** review subscriptions, manage devices and track usage in the portal,
  then connect through the official NetBird app.
- **Administrators** choose exits for each group and see which members connected,
  which devices transferred data and which exit reported the latest transfer.
- **Operators** enroll and maintain nodes through shared deployment, update and
  recovery workflows.

NetBird provides the overlay network and connection coordination. Freedom VPN adds
the membership, accounting, policy and node management around it.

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
portal's mock mode with test data; the identity switcher in the header exists only in that mode. More are in
[`apps/portal/docs/screenshots`](apps/portal/docs/screenshots).

## Connect with the official app

For a configured service, your operator supplies the member portal and NetBird
management URLs. The portal manages your account; the app handles the VPN connection.

1. **Sign in to the member portal.** Confirm active service access, your device
   allowance and the exits available to you.
2. **Set up NetBird.** Install the official app version listed in the
   [member guide](docs/handover/member-guide.md), set its **Management URL** to your
   operator's address, and sign in with the same identity used in the portal.
3. **Check device authorization.** Return to the portal's device list and wait for
   the device to show **authorized**. Authorization is automatic when identity,
   membership and device allowance checks pass; contact the operator if it stays pending.
4. **Choose an exit.** Manually select an available exit in NetBird to send traffic
   through it. Use the portal to review usage and fair-use status.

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

The control plane manages identity, configuration and accounting; ordinary member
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
same filters when following a cursor. Member responses remain unchanged.
The worker retains one latest positive timestamp per device. It records no
browsing destinations.

### Local measurements

The member and admin device lists share pagination logic. Admin filters feed
both the API request and its cache key. If authorization fails because of
membership or device limits, the audit uses the peer from the original device
lookup, saving one database query per denial.

The portal reuses a date formatter for each language. Formatting 100 timestamps
took **0.089 ms**, down from **2.43 ms** (median of 21 local runs alternating
English and Traditional Chinese on Node.js 24.23.0). This measures formatting
alone and excludes page rendering and network time.

The member entry script went from 645,503 to **452,323 bytes**. The browser
loads 195,361 bytes of admin code separately when needed. Discovering peers
took one NetBird inventory request instead of five in the local fixture.
With 32 known peers for one member, a PostgreSQL 17 trace counted **12 pgx
calls**, down from 136. One peer still took 12. Authorization continues to
read back group membership.

## Build server and desktop release candidates

Start in a clean Linux checkout with Go 1.27.3, Node.js 24, npm, Python 3.11+,
Git, Make, GNU tar and coreutils, gzip, zip and curl. The build downloads the
official installers and checks them against pinned SHA-256 digests.

```sh
make release-bundles
cd "dist/distribution/$(git rev-parse HEAD)"
sha256sum --check SHA256SUMS
```

- **Central server** — Extract the Linux `amd64` or `arm64` tarball. Read
  `server/START.txt` and follow the [first deployment guide](docs/handover/first-deployment.md)
  to configure the API, worker and portal. Exit nodes have a separate
  [signed release process](docs/updates/release-process.md).
- **Desktop** — Open the Windows or macOS (`darwin`) ZIP for your CPU
  (`amd64` or `arm64`). Follow `START.txt` to install the bundled official
  NetBird 0.82.0 app. Copy the Management URL from **Getting Started** in
  the portal, sign in and select an authorized exit.

### Upgrade and verify

Back up the database and follow the [deployment guide](docs/handover/deploy.md).
Use the migrator account to run `fvpn-migrate up` and then `fvpn-migrate grants`.
Migrations `00200` and `00201` add the traffic index and latest peer observation.
The packaged systemd units check configuration before startup. With the local
credentials and certificates staged, run each command as its service account.

```sh
fvpn-control -config /etc/fvpn/control.json -check-config
fvpn-worker -config /etc/fvpn/control.json -check-config
```

These checks do not open service connections or apply migrations. On a Linux
amd64 test host, install the [release test tools](packaging/distribution/VERIFY.md),
Chromium for Playwright and portal dependencies. Set `FVPN_TEST_DATABASE_URL`
to a disposable PostgreSQL 17 admin DSN. From the repository root run

```sh
make release-checks release-platforms release-sign-test release-e2e
```

The browser suite runs against the extracted Linux amd64 services and portal.
QEMU checks the arm64 configuration commands. Local archive verification for
the same 325 MiB set fell from 2.58 to 1.44 seconds and peak memory from
46,840 to 20,364 KiB (medians of three paired runs).

The manual **Release dry run** on `main` stages six candidates and schedules
native smoke checks. The test signatures are disposable. Follow the
[offline signing and verification guide](packaging/distribution/VERIFY.md)
before distribution. It also shows how to check the installed NetBird CLI,
daemon and management connection after desktop sign-in. Test exit traffic
separately with an authorized account.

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

## Project status and support

Freedom VPN is under development and validation; it is **not a production-ready
release**. Windows, macOS, Android and iOS apps still need real-device validation.
Linux lab results and arm64 cross-compilation do not establish platform or hardware
support. Production identity/MFA, payment, domains/TLS, DNS lists and operating
parameters also need configuration and verification. The
[delivery guide](docs/DELIVERY.en.md) records the remaining work.

Server-side isolation covers traffic passing through an exit; it does not provide
an OS kill switch or control a member device's local Wi-Fi/LAN. If the VPN route is
lost, the device may use its ordinary Internet connection. DNS protection applies
domain policies without TLS interception. See the
[member guide](docs/handover/member-guide.md) for connection and DNS limitations.

## Development lab

Review the [lab setup](docs/e2e/README.md) and [runtime prerequisites and assigned
port slots](docs/e2e/RUN.md) before starting. From the repository root, the documented
bring-up, acceptance and cleanup sequence is:

```sh
make -f mk/e2e.mk e2e-up
make -f mk/e2e.mk e2e-test
make -f mk/e2e.mk e2e-down
```

The Docker lab uses test identities, payment fixtures and policy settings, and
includes privileged node containers. Run teardown even when validation fails.

## Repository map

The central API, worker and node services use Go; the portal uses TypeScript,
React and Vite. Central state is in PostgreSQL; nodes keep durable local state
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

**Latest archived checkpoint:** [follow-up 110](docs/handover/follow-up-110.md), #700 through #713 at 52b95b21.
**Previous archived checkpoint:** [follow-up 109](docs/handover/follow-up-109.md), #699 at 7f656dad.

</details>

## License

Apache License 2.0; see [LICENSE](LICENSE). Third-party components, including
NetBird, retain their own licenses, recorded in the [version matrix](docs/netbird/VERSIONS.md).
Each node release manifest points to an SPDX SBOM, the license notices of every Go module
the node binaries compile and the matching source archive, written by `fvpn-release evidence`
([release evidence](docs/handover/first-deployment.md#step-13-produce-release-evidence-then-build-and-register-the-first-release)).
