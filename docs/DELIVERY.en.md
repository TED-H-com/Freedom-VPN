# Freedom VPN delivery guide

**English** · [繁體中文](DELIVERY.md) · [Project overview](../README.md)

Freedom VPN builds on self-hosted NetBird and its official apps to manage members,
exit nodes and day-to-day operations. This consolidation preserves the existing
membership, metering, shaping and update features while focusing on integration,
necessary corrections and documentation.

**This remains a development and validation version, not a production-ready
release.** Existing implementation, recorded verification and outstanding device
or deployment prerequisites are separated below. A feature's presence does not
mean every platform and failure scenario has passed acceptance.

## Existing features and operating guides

| Use case | Existing implementation scope | Detailed guide |
|---|---|---|
| Use the service as a member | Sign-in, subscription entry points, device management, exit selection, usage and fair-use status | [Member guide](handover/member-guide.md) (Traditional Chinese and English) |
| Manage members and nodes | Membership eligibility, node enrollment and publication, access withdrawal and asynchronous operation results | [Operator guide](handover/operator-guide.md) |
| Manage VPN traffic | NetBird connection coordination, exit isolation, usage accounting, shaping and DNS policy | [Product specification](spec/PROJECT_SPEC.zh-TW.md) (Traditional Chinese) |
| Maintain the service | Node installation, signed updates, failure recovery, backup and restore | [Deployment](handover/deploy.md), [restore drill](handover/restore-drill.md) |
| Manage central signing keys and release trust | Initialize a vault (`fvpn-vault-init`), inspect it and export public trust (`fvpn-vault inspect`, `fvpn-vault export-trust`), rotate and revoke central keys (`fvpn-vault-keys rotate`, `fvpn-vault-keys revoke`), and create and check release trust updates (`fvpn-release trust-update`, `fvpn-release trust-verify`); an update is applied at the centre with `fvpn-vault-keys apply-release-update` as the [rotation runbook](pki/rotation.md#release-verification-trust) describes | [Vault initialization](pki/initialize.md), [vault inspection and export](pki/inspect.md), [central key commands](pki/keys.md), [rotation and restore](pki/rotation.md), [release process](updates/release-process.md) |

## Where to start

1. **Understand the full workflow:** use the isolated lab through the
   [development bring-up and teardown procedure](e2e/README.md#bring-up). Test
   identity, payment and policy settings are for validation and cannot serve
   directly as production configuration.
2. **Prepare a deployment:** follow the [deployment guide](handover/deploy.md) and
   [parameter calibration guide](handover/calibration.md) to confirm identity
   services, domains, payment, plans and node settings. The
   [first deployment walkthrough](handover/first-deployment.md) orders the steps for
   one central host and one exit, with a read-back after each step.
3. **Run daily operations:** administrators use the
   [operator guide](handover/operator-guide.md); members use the
   [member guide](handover/member-guide.md). Follow the
   [restore drill](handover/restore-drill.md) for backups and failure recovery.
4. **Maintain the code:** read the [engineering contract](../AGENTS.md),
   [API contracts](contracts/README.md) and relevant component documentation first.

## Handover guide revisions

[Follow-up 76](handover/follow-up-76.md) records #617 and #618 at `8b0886bc`. Control rereads `tls_certificate_file` and `tls_key_file` every minute and serves a renewed pair to new connections on both listeners without a restart; it refuses an unreadable or mismatched pair or a certificate that is not valid now, keeps the working pair, logs `control TLS certificate reload failed` with a fixed `reason`, and sets the `server` series of `fvpn_control_tls_certificate_not_after_seconds` when it takes a new pair (#618). The walkthrough's Step 7, the control README, the deploy guide and the operator guide drop the restart after renewing control's pair and say how to read back the reload. No dated passage changes. Follow-up 70's gap that control reads its own pair only at startup is withdrawn; `agent_ca_file` is still read at startup, and other carried gaps remain as follow-up 75 recorded them.

[Follow-up 75](handover/follow-up-75.md) records #615 and #616 at `5641e775`. With `public_origin_tls_check_seconds` set, control also checks the certificate that members' NetBird apps are served at the host of `netbird_url` and exports `fvpn_control_netbird_tls_not_after_seconds` and `fvpn_control_netbird_tls_check_success`; no second check runs when that host and port are `public_origin`'s (#616). The walkthrough's Step 7, the control README, the deploy guide and the operator guide's certificate read-back add the new gauges. No dated passage changes. Follow-up 70's gap that only `public_origin` was checked is narrowed to the other names on the front's certificate; other carried gaps remain as follow-up 74 recorded them.

[Follow-up 74](handover/follow-up-74.md) records #612 to #614 at `7bd6dea8`. Tests show that closing an account withdraws the member's NetBird access through the worker as a suspension does, keeping the NetBird user and peers (#613), and that an account closed after a restore point can be suspended at once and closed again once the billing catch-up records its cancellation (#614). The backup runbook's Step 7.1 and the restore drill's step 3.2 add that order for accounts closed after the restore point, and the drill's new step 6.2b closes them and runs the retention purge that clears personal fields a backup brought back. No dated passage changes. The close withdrawal that follow-up 72 carried as not rerun is withdrawn; other carried gaps remain as follow-up 73 recorded them.

[Follow-up 73](handover/follow-up-73.md) records #610 and #611 at `16bd323e`. The database README and the restore drill no longer describe a data-only restore into a migrated schema: tests show it stops on the rows the migrations seed and on the keys between members and identity bindings, so a logical restore is the full restore into an empty database, followed by `fvpn-migrate up` and `fvpn-migrate grants` when the dump comes from an earlier release, which a new test restores from migration `00196` and compares with an in-place upgrade (#611). The restore drill's step 2.2 now reapplies the runtime grants after `fvpn-migrate up`. The member guide explains how an account is closed, what closing withdraws and which personal fields the daily purge clears, and what is kept (#609). No dated passage changes. The untested data-only restore that follow-up 71 carried is withdrawn; other carried gaps remain as follow-up 72 recorded them.

[Follow-up 72](handover/follow-up-72.md) records #607 to #609 at `22f4b1d1`. The first deployment walkthrough builds, checksums and installs `fvpn-member-admin`, the deployment runbook's role table lists it under `fvpn_control`, and the operator guide gains §7.5 on closing a member account with it: `show` reads the account without its name, email or notes, and `close` refuses while a subscription can still be charged, then closes the account, its devices and its entitlement in one audited transaction (#609). A new handover test reads the documented configuration examples back with the real loaders (#608); no guide text changes for it. No dated passage changes. Carried gaps remain as follow-up 71 recorded them.

[Follow-up 71](handover/follow-up-71.md) records #603 to #606 at `4a0642f4`. The deployment runbook, the first deployment walkthrough and the backup guide have the cluster administrator grant `pg_read_all_data` to `fvpn_backup` once, because `fvpn-migrate grants` runs as the schema owner, which cannot grant a predefined role; `fvpn-migrate grants` now reads the membership back as `fvpn_backup pg_read_all_data=true` and warns when it is false (#604). The restore drill replaces its unverified logical restore example with the sequence the new logical restore test runs: prepare an empty database as §3.2 does, restore it in one transaction as `fvpn_migrator`, then check migrations (#606). The database README links that test. No dated passage changes. Carried gaps remain as follow-up 70 recorded them, less the logical restore validation.

[Follow-up 70](handover/follow-up-70.md) records #601 and #602 at `bdc8c2cb`. The deployment runbook, the operator guide and the control README describe control's optional check of the certificate the HTTPS front serves at `public_origin`: with `public_origin_tls_check_seconds` set (300 to 86400 seconds), control connects to that host at startup and then on that interval, verifies the chain against the central host's system trust store, and exports its earliest expiry as `fvpn_control_public_origin_tls_not_after_seconds` and the result as `fvpn_control_public_origin_tls_check_success` on its metrics listener. Without the setting the check is off (#602). No dated passage changes. Carried gaps remain as follow-up 69 recorded them.

[Follow-up 69](handover/follow-up-69.md) records #599 and #600 at `fd07b883`. The database retention contract, the database index, the deployment runbook, the operator guide, the backup guide and the calibration guide add the fourth retention target: the daily `fvpn-retention-purge` run clears the email, display name, admin notes, suspension reason and device names of members closed longer ago than `closed_member_retention_days` (optional, default 30, never below `retention_config.closed_member_days`), deletes their browser sessions and marks them cleared, while the member's id, status, closure date, identity and NetBird bindings and billing records stay (#600). No dated passage changes. Carried gaps remain as follow-up 68 recorded them.

[Follow-up 68](handover/follow-up-68.md) records #597 and #598 at `da0bde79`. The backup guide, the restore drill, the usage restore runbook and the worker guide say that `fvpn-usage-admin freeze` now sets the worker hold in the same transaction when it moves the ledger out of `normal`, unless a hold is already set, so the freeze output's `worker_hold.held` reads `true` and a worker started on the restored database claims nothing until `release-worker`; the later `hold-worker` step only replaces the reason while that hold stands, and release stays an explicit step (#598). No dated passage changes. Follow-up 68 narrows the carried restricted recovery startup gap; other carried gaps remain as follow-up 67 recorded them.

[Follow-up 67](handover/follow-up-67.md) records #594 through #596 at `857e3563`. The backup guide and the restore drill say that `fvpn-netbird-inventory` now withdraws what a fresh run marks `withdraw` when the operator names it: `-withdraw-peer` removes a peer from every paid group and `-disable-route` turns a route off, with `-actor` and `-reason`; the run is refused as a whole unless every named peer and route is still marked `withdraw`, each change is audited, and the command still never deletes a peer or a route (#595). They also say that `fvpn-billing-inventory -events` lists the Stripe events from 72 hours before the restore point that the restored inbox lacks or has not processed, and that `-replay` queues a `recovered:` reconciliation for each event that routes to a stored subscription; the restore drill's manual resend from the Stripe Dashboard is replaced by these two commands (#596). No dated passage changes. Follow-up 67 narrows two carried gaps, the withdrawal of peers and routes the restore point does not explain and the recovery of missed provider events; other carried gaps remain as follow-up 66 recorded them.

[Follow-up 66](handover/follow-up-66.md) records #591 through #593 at `adf729ee`. The backup guide, the restore drill, the usage restore runbook and the operator guide say that `complete-recovery` now refuses while a serving node has not reported since the restore, returned the usage events the restore lost or applied its newest desired state (`waiting_for = nodes`), unless the operator names each such node with `--accept-waiting-node` and gives `--accept-waiting-reason`, both audited; `--wait` also waits for nodes. The node README and the usage upload guide add the agent's idle checkpoint read after five minutes without upload, so an exit with no members connected adopts the new ledger epoch without traffic (#592). The worker guide drops `usage.retention_purge`, which the worker no longer handles; `fvpn-usage-admin rebuild-projection` now queues `usage.projection_rebuild` (#593). No dated passage changes. Follow-up 66 closes the carried gap that `complete-recovery` did not check node replay or policy application; other carried gaps remain as follow-up 65 recorded them.

[Follow-up 65](handover/follow-up-65.md) records #588 through #590 at `d733c4a9`. The worker guide adds the scheduled fair-use sweep, which evaluates every active member whose fair-use state no longer matches the active revision, its mode or the member's overrides, at most `fup_batch_size` per `fup_sweep_seconds`, and says that it queues nothing during a ledger recovery. The deployment runbook's §6.1 gives the worker pool as 5 × `worker_concurrency` + 5, and calibration's fair-use sweep row says what `fup_sweep_seconds` and `fup_batch_size` now pace. The operator guide and that calibration row drop the plan-activation known gap: a `plan` activation changes no exit's signed desired state, because each entitlement keeps the plan revision it was computed from (#590). No dated passage changes. Other carried gaps remain as follow-up 64 recorded them.

[Follow-up 64](handover/follow-up-64.md) records #584 through #587 at `048b5dff`. The backup guide and the restore drill run `fvpn-billing-inventory` beside the peer inventory while the worker is held, so subscriptions that started after the restore point are listed and the bindable ones queued, and run `fvpn-usage-admin recovery-status` before `complete-recovery`, so the operator sees which nodes have not reported, have not handed back the usage events the restore lost, or have not applied the newest desired state. The operator guide's new §7.3 gives one member a time-limited fair-use override with `fvpn-fup-admin`. The deployment runbook's §3.3 shows the grant counts after #586 and §3.2 names the commands that use each role; the usage restore runbook points to the readiness report. No dated passage changes. Carried gaps remain as follow-up 63 recorded them, except that the inventory of provider subscriptions absent from the restore point and the check that every node has replayed and synchronized policy are now partly closed: the subscription inventory binds only subscriptions whose checkout intent the restore kept, and `complete-recovery` does not consult the readiness report.

[Follow-up 63](handover/follow-up-63.md) records #582 and #583 at `2e4fd6df`. The deployment runbook's §3.3 replaces the broad staging grant block with `fvpn-migrate grants`, which applies the tested least-privilege grant set in `db/grants/runtime.sql` after every migration run, and §3.2 says the six roles now follow that contract. The database README points to the grant file in place of its illustrative snippets, and the database guide's migration 00197 row runs the grants command. No dated passage changes. Carried gaps remain as follow-up 62 recorded them, except that the tested grant set closes the production least-privilege grant gap carried since follow-up 51; the grants come from the code each service binary can reach and are checked by planning every service statement under its role, not by running the services on real hosts.

[Follow-up 62](handover/follow-up-62.md) records #579 through #581 at `57ea66cd`. The backup guide's post-restore Steps 6 and 7 and restore drill step 3.2 set the worker hold before control starts and release it only after the recorded withdrawals are re-applied, so a worker that systemd starts at boot claims nothing in between. The backup guide's Step 7.3 and restore drill step 5.2 run `fvpn-netbird-inventory` to list the NetBird peers and routes that the restored records do not explain. The worker guide and the usage restore runbook describe the hold and its `fvpn_worker_held` metric, and the database guide lists migration 00197. No dated passage changes. Carried gaps remain as follow-up 61 recorded them, except that the hold partly closes restricted recovery startup and the inventory partly closes the inventory of peers authorized after the restore point; control still issues grant-less leases, and withdrawing a listed peer stays an operator action.

[Follow-up 61](handover/follow-up-61.md) records #576 through #578 at `9ee27627`. The deployment runbook names `fvpn-retention-purge` as the retention role's caller, adds its DSN file and replaces its two retention gaps with the settings rule. The operator guide's weekly retention task, the calibration guide's retention rows, the backup guide and the database README say that `fvpn-retention-purge.timer` runs `purge_retained` daily for raw usage payloads, rollups and audit events from the `usage.json` periods, and that a period shorter than the database minimum is reported for that target while the others are purged. The operator guide and the calibration guide say that the journald drop-in keeps service logs for 7 days, not 30. The usage restore runbook corrects the rollup default to 13 months. No dated passage changes. Carried gaps remain as follow-up 60 recorded them, except purge scheduling with JSON and database retention coordination, which #577 closes, and service log retention, which #578 closes.

[Follow-up 60](handover/follow-up-60.md) records #573 through #575 at `189b8890`. The deployment runbook, the operator guide and the node README say that `fvpn-node-install install --dns-config <file>` writes the agent's `dns` object after the agent's own loader accepts it, and that re-runs without the flag keep the installed object. The calibration guide's shadow-to-enforce step reads back the fair-use mode each running engine loaded from `fvpn_fup_mode_override`, and the deployment runbook's policies note points to it. The control README and the worker notes list the new gauge. No dated passage changes. Carried gaps remain as follow-up 59 recorded them, except installer DNS input, which #574 closes, and the read-back of the effective fair-use mode in both running services, which #575 closes.

[Follow-up 59](handover/follow-up-59.md) records #568 through #572 at `bcef6837`. The deployment runbook and the backup guide point to the walkthrough for first-host backup provisioning, and say that the systemd drop-in `deploy/backup/systemd/postgresql-archiver-env.conf` gives PostgreSQL archiving its repository environment. The runbook points to the walkthrough's procedure for a database on its own host and its startup warning, says that `fvpn-netbird-bootstrap` removes NetBird's `Default` policy and creates the DNS access, and names the certificate expiry metric, which the control README also documents. No dated passage changes. Carried gaps remain as follow-up 58 recorded them, except delivery of the repository environment to PostgreSQL archiving, which #569 closes, and database TLS for a database on its own host, which #572 gives an operator procedure for.

[Follow-up 58](handover/follow-up-58.md) records #562 through #567 at `486b4de4`. The deployment and operator guides now describe the installer's `--enroll-url`, which enrolls at the public listener while the node runs at the agent listener; installer re-runs that keep the hand-written `dns` object; and IPv4 forwarding, which the installer turns on as its last host change. The node README links the re-run rule. No dated passage changes. Carried gaps remain as follow-up 57 recorded them, except two that #565 and #566 close: endpoint routing between the two listeners and the installer's one control origin, and re-runs dropping `dns`.

[Follow-up 57](handover/follow-up-57.md) records #555 through #561 at `73c42c80`. The deployment guide now points to the [first deployment walkthrough](handover/first-deployment.md) and replaces its release-evidence gap with `fvpn-release evidence`; the release command reference lists the command; the READMEs link the walkthrough and the portal screenshots. No dated passage changes. Carried gaps remain as follow-up 56 recorded them, except the release-evidence gap, which #561 closes.

[Follow-up 56](handover/follow-up-56.md) revises the guide statements at `0cc63863`: the usage-ledger restore order, the lease fence, the worker's recovery claim filter and catch-up, the `complete-recovery` refusals and options, NetBird route reconciliation, per-resolver credentials files, rate-bucket and duration bounds, and the release build input. It records the errata. Dated passages stay unchanged. This cut adds no procedure or deployment evidence; carried gaps remain as follow-up 55 recorded them, with the recovery gaps narrowed as the cut states.

[Follow-up 55](handover/follow-up-55.md) revises the guide statements at `f57183f1`, including the engineering documents and the release command reference, and records the errata. Dated passages stay unchanged. This cut adds no procedure or deployment evidence; carried gaps remain as follow-up 54 recorded them.

[Follow-up 54](handover/follow-up-54.md) revises deployment, operator, member, database, operations and contracts guides, and the node and network-lab engineering documents at `2f5159f3`: it records worker pool sizing and connection capacity planning, and corrects names, links, and current safety and lease behavior. Four dated passages stay unchanged, with errata in the cut. This cut adds no procedure or deployment evidence; carried gaps remain as follow-up 53 recorded them.

[Follow-up 53](handover/follow-up-53.md) revises deployment, operator, calibration, restore, member, database and backup statements at `e055143e`: central receipt-age status and portal summaries; enrollment verifier encoding; lease fields, configured renewal lead, retry gates and same-generation repair; captured per-node operation outcomes and migration 00196; historical member acceptance qualifications; isolated restore configuration, cipher inputs, identifier grammar and drill/scanner limits. Five dated passages stay unchanged, with errata linked to living guidance. This cut adds no procedure or deployment evidence; carried gaps remain as follow-up 52 recorded them.

[Follow-up 52](handover/follow-up-52.md) corrects deployment, calibration, restore, operator and backup statements at `6972be03`: enrollment and release-policy fields, the two-resolver resilience recommendation (one is accepted without redundancy), fair-use acknowledgement versus current liveness, the policy event pipeline, HTTP helper names, a repeated recovery-gap notice, node checks and token-file selection, enforcement names and reserved conntrack batches, revoke-step eligibility and public/audit diagnostics, updater space and attempt bounds and rollback health, the member-usage read-back route, configuration defaults and bounded LRU scanning, current incarnation/discovery/probe/schema names, provisional health and central expiry conditions, eligible renewal attempts, and a member-guide link to provisional reports and renewal spacing, fence audit fields and separate peer/identity denial tracking with resource fallbacks, rejected/accepted update-result projections and omitted/null error-code receipt differences, revocation address filters, stale-observation grace, the public-key digest encoding and baseline attempts versus confirmed isolation in deployment and operator guidance, Apply/dependency acknowledgement gates, eligible same-generation repair, quarantine prerequisites, containment confirmation and wrapper/Apply evidence and separate meter-path failures, and the linux/amd64 backup migrator. The dated restore record stays unchanged; the cut records the `UploadOnce` / `Uploader.Once` erratum. This cut adds no procedure or deployment evidence; carried gaps remain as follow-up 51 recorded them.

[Follow-up 51](handover/follow-up-51.md) corrects deployment, calibration, restore-drill and backup statements at `66de6a24`. It records staging authority and grants, installer/DNS behavior, actual configuration and retention bounds, and bounded recovery/reconciliation. The second review adds control-before-worker recovery ordering with its remaining authorization exposure, grant withdrawal, explicit recovery credentials, repository-environment gaps, updater space accounting and credential-only SIGHUP reload. Class review passes looked for credential, reload, process, name, cleanup and gap-notice errors and corrected the cases recorded in the cut. A third review and scripted inventories add repository-environment and retention notices, the node response field, conntrack batch accounting and quoted Go names. These passes are review records, not proof that every statement or dependency has been found. Production procedures and product support absent from the repository remain carried work; no new deployment or acceptance evidence is claimed.

[Follow-up 50](handover/follow-up-50.md) retains the earlier revisions to operator key inspection (§1.2), central rotation/revocation (§8.1), release trust updates (§8.2), and member shadow mode (§5.3, both languages).

Living guides can receive scoped corrections. Each cut freezes its pre-revision inputs and checks every other byte; dated snapshots retain their scope. Current procedures are in [vault initialization](pki/initialize.md), [inspection and export](pki/inspect.md), [central key commands](pki/keys.md), [rotation and restore](pki/rotation.md), [release process](updates/release-process.md), [node installation](node/install.md), the [API contract](../contracts/openapi.yaml) and [portal documentation](portal/README.md).

## Verification scope and known limits

The [merge record](ROADMAP.md) tracks current implementation;
[follow-up 76](handover/follow-up-76.md) preserves #617 and #618
at `8b0886bc`. The earlier [follow-up 75](handover/follow-up-75.md)
retains #615 and #616 at `5641e775`. Later results have their own acceptance records.
Unit and integration tests, Linux lab
tests, actual app devices and production deployments each establish different
evidence. This guide does not announce a production release or replace unfinished
acceptance with documentation.

Retained node verification results (`serving_read`) now flow from node reports
through Central storage and projection to the admin interface and diagnostic
exports ([#492](https://github.com/TED-H-com/Freedom-VPN/pull/492),
[#493](https://github.com/TED-H-com/Freedom-VPN/pull/493),
[#494](https://github.com/TED-H-com/Freedom-VPN/pull/494)). They preserve the original
read time and result. A retained read alone does not authorize current forwarding;
the existing safety checks and lease decisions still apply.

| Area | Current boundary and acceptance reference |
|---|---|
| Official apps | The [NetBird version matrix](netbird/VERSIONS.md) lists pinned components and candidate apps. Windows, macOS, iOS and Android still need real-device acceptance. |
| Exit and member isolation | [D164 acceptance](e2e/at/isolation/d164-acceptance.md) records the complete lab and assembled verification on 2026-11-06: 27 rows passed, 2 remain blocked, and F17-01 is closed. The IPv6 platform and full fault-transition matrices remain unverified; [historical isolation records](e2e/at/isolation/summary.md) retain earlier failure verdicts. |
| Member connectivity | [Member acceptance](e2e/at/members/README.md) records upstream connection and network limitations. Server-side isolation does not provide an OS kill switch on member devices. |
| Updates and hardware | [Update acceptance](e2e/at/updates/summary.md) and [security operations acceptance](e2e/at/secops/summary.md) record gaps including physical arm64, candidate-hardware capacity and a guest with an independent clock. Cross-compilation cannot replace hardware measurements. |
| Production operations | Production IdP/MFA, payment provider, domains/TLS, DNS lists and operating parameters still need configuration and verification. Test defaults do not define production policy. |

Earlier consolidation records remain available:
[isolation acceptance corrections](e2e/at/isolation/followup27-2026-11-05.md)
preserve failed results and evidence; [network lab corrections](poc/G2-followup37-2026-11-05.md)
provide scoped local verification of packet attribution and blocking verdicts.
The latter does not rewrite the original scheduled failure, and neither record
establishes completed final integration verification for the entire system.

## Preserved extension points

Existing modules, APIs, data and historical evidence remain available. Later work
should follow concrete requirements or demonstrated defects; the existence of a
design proposal does not automatically add implementation scope.

NetBird API client reuse, other architecture changes and advanced
diagnostics remain for later evaluation. Necessary completion fixes are
handled according to actual issues.

The [delivery history and known issues](handover/README.md) preserve the full
context, and the [development roadmap and merge record](ROADMAP.md) track individual
deliveries. Results and limits stated at each acceptance entry point remain
authoritative.
