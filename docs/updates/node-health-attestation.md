# Node health attestation

This is the file contract between `fvpn-updater` and the candidate `fvpn-agent` for the §13.9 isolation, DNS and tunnel checks (D-053). The Go types, the atomic writers and `Validate` live in `node/internal/healthattest`. That package uses the standard library, `pkg/api` and `pkg/decstr`. The agent imports it. The updater owns issuance and acceptance. This document is the producer contract for the agent.

A passing attestation sets `last_good` and can reach `locally_succeeded`. It does not publish the node and it does not open member forwarding. Serving stays the latest publication intent and the serving policy (§13.9 服務狀態恢復). The updater half is in [`node-updater.md`](node-updater.md).

## Files

Both files live in the updater journal directory, the same directory the agent already reads for `forwarding.blocked` (`/var/lib/vpn-node/update-journal` by default).

| File | Writer | Constant |
|---|---|---|
| `health-challenge.json` | updater | `healthattest.ChallengeFile` |
| `health-attest.json` | candidate agent | `healthattest.AttestationFile` |

Write them with `healthattest.WriteChallenge` and `healthattest.WriteAttestation`. Those helpers create a temporary file in the same directory, set mode `0600`, `fsync`, rename over the destination, and `fsync` the directory. One challenge is live at a time. A new check overwrites it. After health is recorded the updater removes both files. If the remove fails, it rewrites the challenge with `"consumed": true`. `Validate` rejects a consumed challenge.

The journal directory must already exist, must not be a symlink, must have no group/other permission bits, and must belong to the effective user where the platform exposes ownership. Updater setup creates it as `0700` and rejects unsafe existing directories without changing their permissions.

A reader refuses a symlink, any file that is not a regular file, any mode other than `0600`, a file larger than 64KiB, unknown JSON fields, and trailing data after the JSON value. Readers verify the opened file is the same inode as the checked path and bound every read to 64KiB plus one byte. The consumer hashes and decodes the same bytes when checking freshness, so replacement between separate observation and decoding cannot bypass the check.

## Challenge

The updater fills this before the check-stage `Services.Start` that signals a live challenge. Times are UTC RFC 3339. Ids are lowercase canonical UUIDs (`8-4-4-4-12`). `nonce` is 64 lowercase hex characters, 256 random bits, new for every issuance.

```json
{
  "txn_id": "018f5b2a-6c3e-7a10-8d11-111111111111",
  "nonce": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "release_id": "018f5b2a-6c3e-7a10-8d11-222222222222",
  "node_id": "018f5b2a-6c3e-7a10-8d11-333333333333",
  "incarnation_id": "018f5b2a-6c3e-7a10-8d11-444444444444",
  "boot_id": "018f5b2a-6c3e-7a10-8d11-555555555555",
  "issued_at": "2026-10-28T15:00:00Z",
  "expires_at": "2026-10-28T15:00:45Z",
  "components": {
    "node_agent": "1.2.0",
    "netbird": "0.76.2",
    "node_updater": "1.2.0",
    "enforcement": "1.2.0"
  }
}
```

`components` are the versions the manifest of `release_id` declares. `node_agent` and `netbird` are what the attestation must echo as the running versions. `node_updater` and `enforcement` are there so the agent can see the declared versions. During `checking`, the process running the updater is still the previous release's binary, or the supervisor binary. The updater does not compare that process with `components.node_updater`. It checks the candidate tree hash instead. `enforcement` has no attested running version; the tree hash covers it too.

### Optional synthetic probe (D-063)

When updater `probe_peer` is configured, `Issue` copies it into the challenge's optional `probe` member. Without configuration, `probe` is omitted. The request is a dedicated NetBird test peer, not a member identity:

| Member | Issuer limit |
|---|---|
| `peer_id` | Required nonblank opaque NetBird peer ID, at most 128 bytes, no ASCII control characters. |
| `source_v4` | One usable IPv4 `/32`, the dedicated peer's overlay address. No bare address, IPv6, wider prefix, unspecified, loopback, link-local, multicast or reserved source. |
| `destinations` | Required array of 1–4 exact destination sockets, even when resolver DNS is requested. |
| `destinations[].addr_v4` | One public IPv4 `/32`, outside `enforce.SpecDeniedV4()`; no RFC1918, CGNAT/overlay (`100.64.0.0/10`), loopback, link-local/metadata (`169.254.169.254` included), documentation, benchmark, multicast, reserved or other specification-denied ranges. |
| `destinations[].proto`, `.port` | Exactly `tcp` or `udp`, with port 1–65535. |
| `resolver_dns` | Optional boolean, false by default. Requests TCP/UDP port 53 to the agent's configured resolvers; it supplies no arbitrary resolver address. |

If a configured probe fails issuance validation, the challenge instead carries optional `probe_omitted` with its bounded `peer_id` and fixed refusal `reason`. It cannot coexist with `probe`; absence of both means no probe was configured. `Issue` copies the omission and `Same` compares both fields. The updater commits it to the journal before publishing the challenge and includes it in local health diagnostics; see [recording and consumer compatibility](node-updater.md#synthetic-health-probe-configuration-d-063). The shared reader rejects unknown fields, so consumers must be rebuilt with this additive member. The agent carries its fixed reason into the tunnel check's observation `detail`; `UpdateHealth` has no detail field.

The updater sets `issued_at = now` and `expires_at = issued_at + HealthChallengeTTL` (45s). It never backdates issuance to bypass the consumer's strict `now.After(issued_at)` condition. The agent may install only after issuance and before expiry; it must reject a challenge span over 300s and cap exception expiry at both `expires_at` and `issued_at + 300s`, never installation time plus 300s. The shared issuer also refuses a probe-bearing input with TTL over 300s. Times, nonce, probe fields and destination order survive the file round trip. `Same` compares the entire probe as well as the challenge binding, and issuance copies the probe so later configuration mutation cannot change that binding. A `tunnel_probe: passed` answer still requires the exact nonce. Consumption rejects the challenge even when its probe is otherwise valid.

Ownership: the updater validates the static configuration and the current node, control and resolver address exclusions at load and each candidate/rollback issuance. If revalidation refuses the probe, the fresh challenge omits `probe` and logs a fixed refusal class once per updater process; see [issuer inputs and diagnostics](node-updater.md#synthetic-health-probe-configuration-d-063). The agent relies on the provisioned NetBird peer and source mapping, rejects member peer IDs and source/destination addresses matching member bindings, rejects node/host or additionally denied ranges, bounds the grant, and installs/removes the nftables exception (D-063, §13.9). The updater has no live member inventory and does not install networking rules or infer that issuance means installation. Member forwarding stays blocked during the check; publication intent is unchanged. The grant and probe counters are separate from member traffic and usage. A missing or refused grant cannot itself establish forwarding health.

Privacy: probe configuration values belong in protected configuration and the mode-0600 challenge. The omission audit additionally permits the dedicated test peer ID and a fixed reason in protected journal metadata and health diagnostics. Source/destination addresses and lists never enter that audit. Logs and wire check details contain only the fixed reason, never the peer ID. Issuer validation reports the fixed `updater: invalid probe_peer`; malformed configuration JSON reports `updater: invalid config JSON`. Neither includes a peer ID, source, destination list, protocol value or rejected JSON value. Existing attestation reason vocabulary still applies.

## Attestation

The agent writes one answer for the challenge it just read. Echo the challenge ids and the nonce. `node_id` is required so the updater can compare node ids. `published` is the agent's latest publication intent, one of `published`, `unpublished`, `disabled`. It is a report. The updater does not open the gate from it.

```json
{
  "txn_id": "018f5b2a-6c3e-7a10-8d11-111111111111",
  "nonce": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "release_id": "018f5b2a-6c3e-7a10-8d11-222222222222",
  "node_id": "018f5b2a-6c3e-7a10-8d11-333333333333",
  "agent_version": "1.2.0",
  "netbird_version": "0.76.2",
  "boot_id": "018f5b2a-6c3e-7a10-8d11-555555555555",
  "incarnation_id": "018f5b2a-6c3e-7a10-8d11-444444444444",
  "generated_at": "2026-10-28T15:00:01Z",
  "published": "unpublished",
  "checks": {
    "internet_only": {"status": "passed", "reason": "baseline held"},
    "dns_policy": {"status": "passed", "reason": "policy loaded"},
    "tunnel_probe": {"status": "passed", "reason": "overlay_up"}
  }
}
```

This example answers the challenge above, which has no `probe`. Its tunnel check reports overlay liveness only. For an issued probe, a successful answer instead sets the tunnel reason to `probe_bidirectional` and includes this top-level member alongside `checks`.

```json
{
  "traversal": {
    "upload_bytes": "77",
    "download_bytes": "77",
    "member_counters_unchanged": true
  }
}
```

Both byte counts are positive decimal strings (§10.4). The enclosing answer binds these deltas to the transaction, nonce, boot, node, incarnation and release. Omit `traversal` on failure and when no probe was issued.

Each status is `passed`, `failed` or `not_run`. Reasons use a fixed vocabulary and remain bounded to 160 bytes. Unknown strings are rejected as `bad_reason` before any attestation detail reaches the updater journal (SEC02). The accepted values are:

- Empty string, `baseline held`, `baseline missing`.
- `policy loaded`, `policy in force`, `policy not in force`.
- `not run`, `probe not run`, `probe skipped`, `probe refused`, `probe failed`.
- `overlay up`, `overlay_up`, `overlay_down`, `overlay_partial`.
- `probe reached the lab endpoint` (legacy vocabulary only).
- `overlay_liveness_only`, `probe_bidirectional`.
- `probe_install_refused`, `probe_authority_lost`, `probe_quarantined`, `probe_link_down`, `probe_overlay_failed`.
- `probe_unreadable`, `probe_no_traffic`, `probe_one_way`, `probe_counter_reset`, `probe_member_changed`, `probe_timeout`, `probe_clear_failed`.

The reader still accepts `overlay_liveness_only` in the vocabulary. The current agent uses `overlay_up` or `overlay_partial` for ordinary overlay success. A new producer reason requires an explicit consumer vocabulary update; an arbitrary lowercase token is not sufficient.

`generated_at` is strictly after `issued_at` and strictly before `expires_at`. The updater's clock at validation must also still be before `expires_at`. A timestamp more than `MaxClockSkew` (2s) ahead of the updater's clock is rejected as `generated_in_future`; this allowance never relaxes the issue/expiry bounds.

## Ordering

During boot recovery the updater waits for the selected agent to start before issuing a fresh challenge, then repeats the idempotent start to signal that the challenge is live.

開機復原時，更新程式會等到所選版本的代理程式啟動後，才發出新的健康驗證挑戰，接著再執行一次可安全重複的啟動命令，通知代理程式挑戰已生效。

1. The switch stage may call `Services.Start` before any challenge exists. If `health-challenge.json` is absent, the agent keeps running and polls. It does not write an attestation for a challenge it has not read, and it does not treat a missing challenge as a failed process start.
2. The check stage, after checking the 8-attempt cap and waiting for any queued boot start, writes `health-challenge.json` (overwrite). It snapshots `health-attest.json` first.
3. The check stage calls `Start` again. That call is the signal that the challenge is live. `Start` is idempotent.
4. The agent reads the challenge, runs the checks below, and writes `health-attest.json` with an atomic rename.
5. The updater polls until the wait window. It records health, appends a `txn_events` detail (`kind` `health_attest`, `phase` `candidate`), and removes both files.
6. On a destructive rollback the updater stops the candidate first. At boot it waits for the restored agent to start. It writes a fresh challenge for the restored `release_id` and calls `Start` to signal it. The restored agent answers that challenge, with that release's component versions. The updater appends a second detail with `phase` `rollback`. D-062 retains the candidate profile in `candidate_health_json`; the latest rollback profile becomes `health_json` and the rolled-back result's `health`. Contract 1.2.0 exposes the stored candidate profile as `candidate_health` on rolled-back results, or null when no candidate check ran. Other result states omit that member. `fvpn-updater status` shows both the stored diagnostic field and the rollback wire member. The result names the restored release as current and the candidate as previous, while preserving the candidate failure code. Revocation recovery also stops the revoked service before switching, then issues a fresh recovery transaction UUID and rollback challenge before starting the retained release. On health failure it stops that target, retains the selected tree as `current`, leaves `last_good` unchanged, and reports the revoked release as `previous_release_id`.

A resume of `checking` issues a new nonce. An answer that still carries the previous nonce fails `nonce_mismatch`.

## Timing

The defaults are code constants, pending measurement (待實測), not a verified SLO. The updater config cannot change them.

| Name | Default |
|---|---|
| `HealthAttestWait` | 30s per check attempt |
| `HealthAttestPoll` | 250ms |
| `HealthChallengeTTL` | 45s (`expires_at = issued_at + TTL`) |

The 8-attempt cap and the 3-rollback cap are unchanged. The attempt that crosses the cap does not issue a candidate challenge. Each attempt that does run uses a new nonce and its own wait window.

A missing file, a wrong nonce, a wrong release, a stale boot id, a version mismatch, or an expired `generated_at` does not end the wait by itself. The updater keeps the last reason and continues until the deadline, so one corrected atomic rewrite inside the window can still pass. Only a valid answer with all three checks `passed` ends the wait early. Valid `failed` and `not_run` answers can be replaced during warm-up. At the deadline the consumer returns the latest valid answer, even if a later read was missing or malformed; without a valid answer it returns the last rejection reason. The deadline uses the injected updater clock, with a context timeout to bound a stalled clock.

## What the agent checks before it answers

Run all three for an unpublished node and for a disabled node. Member forwarding stays closed while they run. An issued synthetic probe requires a dedicated peer outside member groups. The probe does not change `publication_intent` and does not put the exit into service (§13.9).

| Check | Before answering `passed` |
|---|---|
| `internet_only` | The outer Internet-only enforcement, source identification, member expiry and cross-member blocking hold. A failure keeps the block. |
| `dns_policy` | The configured DNS and the security policy are usable. |
| `tunnel_probe` | The ordinary NetBird and configured local checks must pass. A challenge with `probe` also requires the local traversal evidence below. |

### What traversal proves

For a fresh, matching `probe`, the agent requires the updater lock to be held by another process. The first durable write spends the attempt before installation. Even after a restart within the probe window, the agent refuses that challenge, including an older record without a spent flag. Only a newer challenge with a new nonce can be measured. The agent withdraws member forwarding and installs the exact, expiring exception on the drop baseline. It samples the live ruleset after installation and again during the same issuance, checking the grant, forward and reverse rules, SNAT rule, link state and absence of quarantine. The measurement uses the two-second probe budget within the original monotonic issuance deadline. It never extends the kernel lifetime. The agent compares the dedicated `probe_up` and `probe_down` byte counters against their initial readings, since named counters can survive earlier challenges. Both must increase. Resets and changes to member usage counters fail the check. These reads do not advance the meter or charge members.

If the read budget expires between samples, the agent rechecks the caller, issuance deadline, challenge, quarantine state and update lock. If all still permit the probe, it keeps the last completed comparison’s reason, `probe_no_traffic` for no byte increase or `probe_one_way` for an increase in only one direction. A read that runs over budget, caller cancellation, an expired issuance or challenge, or a budget that ends before the first comparison gives `probe_timeout`. The candidate fails in all these cases.

若在兩次取樣之間用盡讀取時間，代理程式會再次檢查呼叫端是否已取消、核發期限、挑戰、隔離狀態及更新鎖。若仍符合探測條件，就保留上次完成比對的原因碼 `probe_no_traffic`（雙向位元組計數都未增加）或 `probe_one_way`（只有單向增加）。若讀取本身逾時、呼叫端取消、核發期限已過、挑戰已到期，或首次比對前就用盡讀取時間，原因碼仍為 `probe_timeout`。上述情況下，候選版本都無法通過檢查。

Installation and measurement share a cutoff that reserves up to five seconds or half the remaining window, whichever is shorter, for removal. Removal runs even after a partial installation, failed read-back or timeout, before the next storage write. A failed clear prevents success for that issuance, including after a later cleanup retry. An ordinary overlay poll cannot replace missing evidence. A new attempt needs a fresh challenge. An expired or replaced challenge cannot receive the old result.

When a challenge includes a synthetic probe, `probe_bidirectional` means the node observed positive byte deltas in both directions between the dedicated peer’s configured IPv4 /32 and the permitted TCP or UDP destination sockets while the verified exception was live. Only established replies from those sockets contribute to the return counter. Resolver DNS and related ICMP traffic use no endpoint traversal counters. Member usage counters remained unchanged during measurement, and the exception was removed successfully.

The node matches the configured peer address. These measurements do not independently authenticate the peer or remote endpoint, confirm application-level delivery, or establish the public egress address seen by the endpoint. Those claims require authenticated evidence bound to the challenge, including a receipt from the controlled endpoint.

健康檢查挑戰包含合成探測時，`probe_bidirectional` 表示節點在已驗證的例外規則有效期間，觀測到專用測試對等端所設定的 IPv4 /32 位址與獲准的 TCP 或 UDP 目的位址及連接埠之間，雙向位元組計數皆有增加。回程計數器僅計入來自這些獲准端點且連線追蹤狀態為 established 的回應。指定解析器的 DNS 流量及相關 ICMP 流量均不計入端點探測計數器。量測期間會員用量計數器維持不變，且例外規則已成功移除。

節點依設定的對等端位址比對流量。這些量測無法獨立驗證對等端或遠端端點的身分，也無法確認應用層是否收到資料，或端點實際觀測到的公用出口 IP 位址。若要證實上述事項，仍須取得與本次挑戰綁定且經過身分驗證的證據，包括受控測試端點提供的回執。

The counters aggregate the permitted sockets. They cannot identify which one replied. The verifier checks both directions and rejects other uses of the endpoint counters while the exception is present. Without a probe, an ingress drop may still use `probe_up`. NetBird provisioning supplies the source mapping. Checking for member collisions cannot establish group membership, and verifying an SNAT rule cannot confirm the observed address. The isolated lab checks its own authenticated replies and origin observations separately.

When no synthetic probe is configured or issued, a healthy agent retains the existing `overlay_up` or `overlay_partial` reason and omits `traversal`. These reasons establish overlay liveness only. A configured probe explicitly refused at issuance retains its separate refusal behavior.

With an issued probe, an updater from before this change rejects the new traversal object as `unreadable`, and the current updater rejects an older agent’s overlay-only success as `probe_traversal_missing`. Both combinations fail closed. A restored release that cannot pass the required health check can leave the node in `recovery_required`.

未設定且未核發合成探測時，健康的代理程式沿用既有的 `overlay_up` 或 `overlay_partial` 原因碼，並省略 `traversal`。這些原因碼僅證明覆疊網路連線仍可用。已設定探測但核發時遭拒的情況，仍依原有的拒絕處理方式判定。

已核發合成探測時，此次變更前的更新程式會以 `unreadable` 拒絕新版的 `traversal` 物件；目前版本的更新程式則會以 `probe_traversal_missing` 拒絕舊版代理程式僅憑覆疊網路連線可用所回報的成功結果。兩種版本組合均會維持封鎖。若還原的版本無法通過必要的健康檢查，節點可能進入 `recovery_required` 狀態。

A refusal carries `probe_omitted` on the challenge and `probe refused` in the answer.

`agent_version` is the agent binary this process is running. `netbird_version` is the NetBird client version this process observes. Both must equal the challenge `components` for the release under test. On a rollback challenge those components belong to the restored release.

`not_run` is a real status and the updater maps it to `failed`. The tunnel check is mandatory, including when the node is unpublished or disabled. Send `not_run` only when the check truly did not run, and expect the attempt to fail. A later passing answer within the wait window can still complete the attempt; a final `not_run` fails closed.

## What the updater accepts

`healthattest.Validate` returns an empty reason when the binding holds. It returns `not_run` when the binding holds and any of the three statuses is `not_run`. Every other reason means the file is not evidence: the three checks fail, and `processes` fails because the versions were not attested. `identity_and_state` is decided from the identity directory and the immutable pointers record, independent of this file.

Acceptance requires all of the following:

- The on-disk challenge is the one the updater just wrote (`Same`), and it is not `consumed`.
- `txn_id`, `nonce`, `release_id`, `node_id`, `incarnation_id` and `boot_id` match that challenge. Ids compare case-insensitively and must be UUID-shaped. The nonce matches exactly, lowercase hex.
- `generated_at` is after `issued_at` and before `expires_at`, and the updater's clock is before `expires_at`; it is no more than 2s ahead of that clock.
- The attestation path was rewritten after the pre-challenge snapshot. A new inode, a later modification time, a different size, or a different SHA-256 counts. An equal modification time does not. On the development host two immediate writes can share one timestamp, so the agent must rename a new file into place (`WriteAttestation` does this). An in-place update that keeps the inode, the timestamp and the bytes is invisible.
- `agent_version` equals `components.node_agent` and `netbird_version` equals `components.netbird`. An empty manifest version fails closed.
- `published` is a known publication intent.
- Each status is a known `HealthCheckStatus`, and each reason is within 160 bytes and belongs to the fixed vocabulary above.
- With `probe`, a passing tunnel check must carry `probe_bidirectional`, positive upload and download deltas and `member_counters_unchanged` set to true. The updater verifies these conditions on read and at the final decision.

**Reading a rejection.** The updater keeps polling within the existing wait. For an apply transaction, a final overlay-only success for an issued probe leaves `reason` set to `probe_traversal_missing` in the `health_attest` entry in `txn_events`. For a valid failed answer, inspect `agent_tunnel_probe` and `tunnel_probe_reason` there, for example `failed` and `probe_no_traffic`. Use compatible updater, candidate and retained releases.

For rollback associated with an apply transaction, inspect the `health_attest` entry in `txn_events` for the bounded rejection reason. Standalone revocation recovery has no apply transaction and returns `ROLLBACK_FAILED` with `restored release` when restored-release health fails. It does not retain the individual health rejection reason in `txn_events`.

若回復作業與套用交易相關，請查看 `txn_events` 中的 `health_attest` 紀錄，確認拒絕原因碼。因撤銷版本而單獨執行的復原作業沒有套用交易。若還原版本未通過健康檢查，更新程式會傳回 `ROLLBACK_FAILED` 與 `restored release`，不會在 `txn_events` 保留該次健康檢查的個別拒絕原因。

A file that was already at `health-attest.json` when the challenge was written is `attestation_precedes_challenge`. The updater ignores the file until a rewrite and records the reason for an apply transaction. The refusal reasons are the `healthattest.Reason*` constants: `txn_mismatch`, `nonce_mismatch`, `release_mismatch`, `node_mismatch`, `incarnation_mismatch`, `boot_mismatch`, `generated_before_issue`, `generated_in_future`, `expired`, `agent_version_mismatch`, `netbird_version_mismatch`, `unknown_status`, `probe_traversal_missing`, `not_run`, `bad_publication`, `bad_reason`, `malformed`, `consumed`, `bad_mode`, `bad_owner`, `symlink`, `too_large`, `attestation_precedes_challenge`, `attestation_missing`, `challenge_replaced`, `manifest_unavailable`, `unreadable`.

## Negative cases

The agent must not bypass a failed or missing check.

- Do not add a config field, an environment variable, or a pre-written file that marks `internet_only`, `dns_policy` or `tunnel_probe` passed. The updater does not read `FVPN_HEALTH_CHECKS_PASSED`, and `LoadConfig` rejects unknown fields such as `health_checks`.
- Do not answer with `not_run` and expect a pass. Do not skip the probe because the node is unpublished or disabled.
- Do not open member forwarding because health passed, because `published` in the attestation is `published`, or because the job intent is `published` while the release is outside the serving set. The updater's gate stays in charge. While the probe runs, member forwarding stays closed.
- Do not publish an unpublished or disabled exit so the probe has a path. Use the probe identity only. Do not widen that exception to a whole source range, an arbitrary destination, or an admin port.
- Do not reuse a nonce. Do not report a previous boot id or a previous release id while answering the challenge that is on disk. A rollback challenge names the restored release; echoing the failed candidate's release id is `release_mismatch`.
- Do not leave the previous transaction's `health-attest.json` in place. A file present before the new challenge is ignored.
- Do not write the attestation in place when that preserves the inode, the modification time and the bytes. Rename a new `0600` file over `health-attest.json`.
- Do not report an agent or NetBird version other than the one this process is running. A mismatch fails the attempt, including `processes`.
