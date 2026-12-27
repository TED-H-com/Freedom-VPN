# Handover follow-up 112 — Node protection and guided first activation

[Follow-up 111](follow-up-111.md) recorded #726 while it was open. [#726](https://github.com/TED-H-com/Freedom-VPN/pull/726) subsequently merged the v1.0.0 release at `e26138059744fc61b9b5f6e3b5c5ae11ee534228`. Its first parent was `5ea308e6ef42780d9dc530e3640f0a2881b1e613` and its pre-merge head was `5932b86bf59f85b2a1da76b66856775126be0600`.

## Source through `742c1156`

These commits follow the released baseline. The list identifies the v1.0.1 source reviewed for these guides. Publication and verification of release assets require the release workflow.

| Commit | Change |
|---|---|
| `53f87cd41fd09428a2c0f2f8affcfe5884cc6dbb` | fix(db): validate PostgreSQL file inputs and detect replacements |
| `3ba2f7fef9ef386158546943edbfc945fc8fde9d` | feat(deploy): guide resumable staging activation of central services |
| `27a14e24e9629d624170f328b8263eec7d37389f` | fix(node): require verified forwarding protection before NetBird starts |
| `c6cff9f7a3a1fdebf5df04424f936435c66cba8c` | fix(deploy): isolate first-start checks and refresh readiness before enablement |
| `ca12f2b18b4c160c312eca54bfa2b0fe77c40843` | ci(at-secops): cover agentstore changes in pull requests |
| `6ef8d16e8f1c8ebd16042c3cd37e6d39b3ece399` | fix(installer): stop reenrollment promptly on retained ledger mismatch |
| `ee396e12fcda7bdbdd46589299429b4d489b4a29` | fix(installer): require explicit confirmation for preview network ownership |
| `a63aa6f1b9c86fd50b751432daca2d7d7ea96f15` | fix(deploy): verify service exec before checking the launch environment |
| `ff3d01037a73fd1c0eb3b7a9cc71c271a5fb0757` | fix(installer): preserve verified NetBird boot protection across rollback |
| `dea8092bda808a15507a2bfece98e361ff898a2b` | fix(installer): recover interrupted enrollment and preview ownership safely |
| `e8821f30970f24e8b1df2a5904a6f3cf361adcf2` | fix(installer): make boot rollback atomic and protect replaced NetBird units |
| `7ff44e50e241b3d80c2125c82f89bcd778a346ea` | fix(portal): keep wide Chinese table headings readable on small screens |
| `4159b311b4ef133bc49109b30ecbac1ca0404f3e` | chore(release): label distribution kits for v1.0.1 |
| `742c11568acd400c1e024f3e0a2703751ea98564` | fix(installer): guard interrupted retirement and retain preview creation bindings |

## What changes for operators

- Use the verified [node installer](../node/install.md#units) to deploy the baseline service and NetBird pre-start check. The installer keeps the boot helper separate from the selected release across rollback. Use [boot-only repair](../node/install.md#repair-boot-protection-only) for incompatible units. This leaves the selected agent unchanged. Keep member access closed if kernel protection cannot be verified.
- Check the [PostgreSQL file inputs](../db/README.md) selected by the driver. Use an explicit empty DSN passfile to suppress lookup. A selected file must be regular and at most 1 MiB.
- Before retiring or replacing an identity, verify that the active agent checks `reenroll.pending` before opening SQLite. The installer refuses an incompatible agent before stopping services or consuming the token. A pending request blocks ordinary upgrades. If an older agent blocks a required move, preserve both directories and seek [operator recovery](../node/install-troubleshooting.md#re-enrollment-stopped). An accepted original identity can resume activation without another move.
- A proven conflict with retained usage stops activation before the setup-key wait. Review both records in control. With a verified compatible active agent and a recorded token path hash, retry with a fresh token for the original node at the same path and address. Preserve the ledger and resolve the unintended enrollment in control.
- [Review preview network objects](../node/install.md#recover-preview-network-objects) on the original host. Independently confirm ownership and idleness before marking them. Keep the receipt, review ID, ownership record and journals together. A repaired object must still match the exact creation recorded by the installer, even if both review files are lost. Finish marking before image preparation. Upgrade or remove separately.
- The Linux server kit supports [guided first activation](first-deployment.md#guided-first-start-test-only) in isolated staging. Check NetBird policy removal yourself. Verifying control and worker leaves exit publication to the administrator.

## Verification boundary

The [v1.0.0 baseline run](https://github.com/TED-H-com/Freedom-VPN/actions/runs/51529448538) at `e26138059744fc61b9b5f6e3b5c5ae11ee534228` recorded run `d9316b76-abda-4264-8c71-553ec0e9a74a` with 32 passed, 1 blocked (`member-ipv6`) and 0 failed. These results and the v1.0.0 performance measurements belong to the earlier release. Member IPv6 remains blocked.

In isolated Linux staging, `4159b311b4ef133bc49109b30ecbac1ca0404f3e` passed guided cold start, partial-start recovery, repeat activation and restart with PostgreSQL 17, Keycloak, NetBird and systemd. The bundled portal passed administrator sign-in with password and one-time code, session and logout checks, CSRF enforcement and refusal of administrator access to a non-administrator. On the English and Traditional Chinese Nodes pages at 390, 768 and 1440 CSS pixels, the table headings met the height limit, the focused table scrolled with the Right Arrow key and there was no page overflow. Stripe was a test fixture. These checks cover that central candidate only. They predate the node recovery change at `742c1156`.

[Verify the six unsigned archives](../../packaging/distribution/VERIFY.md) against `SHA256SUMS` and GitHub build provenance. Staging node updates use separate TEST ONLY signing keys. There is no hosted or paid VPN service and no production deployment. Native arm64 node execution, real device and operator probes, live payments and production provider integrations remain unverified (待實測). See the [English](../DELIVERY.en.md#verification-scope-and-known-limits) and [繁體中文](../DELIVERY.md#驗證範圍與已知限制) delivery guides.

No dated passage changes, so this cut records no errata.
