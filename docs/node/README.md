# Node agent and watchdog

`fvpn-agent` (`node/agent/cmd/fvpn-agent`) is the program on every exit node. It enrolls once, proves its identity with mTLS, fetches signed desired state, applies isolation and QoS through `node/enforce`, renews leases, and reports observations. `fvpn-watchdog` (`node/watchdog/cmd/fvpn-watchdog`) is a separate process. The lab driver is `fvpn-labcontrol` (`node/internal/fakecontrol/cmd/fvpn-labcontrol`), which has to live under `node/` so it can import the fake control server. If the agent stops refreshing its heartbeat, the watchdog installs the fail-closed baseline and does not open a control connection (§16.3).

The updater is a separate program. This process opens the usage ledger, samples forward-admission counters after forwarding is admitted, and uploads them. It does not apply a release.

The Ubuntu installer is [install.md](install.md).

## Commands

```text
fvpn-agent enroll -config /etc/vpn-node/agent.json -token-file path|-
fvpn-agent run    -config /etc/vpn-node/agent.json
fvpn-agent step   -config /etc/vpn-node/agent.json
fvpn-agent status -config /etc/vpn-node/agent.json
fvpn-agent usage snapshot -config /etc/vpn-node/agent.json [-json]
fvpn-agent version

fvpn-watchdog run|once|check -config /etc/vpn-node/agent.json
fvpn-watchdog version
```

`version` prints the build line, including the module version and the commit
when recorded. See [version](install.md#version). For local diagnosis:

- `fvpn-node-install check` explains each drift unless given `--json`.
  Repeat the same install for directory, mode, unit file, forwarding or
  marker repairs only while its release is current. After a switch inspect
  `fvpn-updater status -config /etc/vpn-node/updater.json`. Add `-text` for
  a description of the journal instead of JSON. A failed start names bad
  settings together with the configuration or referenced file. A failed
  status read names a missing, invalid or newer journal.
- `fvpn-agent status` reads `agent.db` even on a full disk. It reports
  enrollment, the certificate, revocation or a frozen identity, held and
  applied generations, lease, newest report, why forwarding is off and
  reports waiting to be sent. Use `usage snapshot` for the separate ledger.

For example, if the settings file is missing, `fvpn-agent status -config missing.json`
and `fvpn-updater status -config missing.json` each exit 1 with a line on stderr.

```text
fvpn-agent: cannot use the configuration at missing.json: there is no file there.
fvpn-updater: cannot use the configuration at missing.json: there is no file there.
```

For a fresh enrollment, `install` checks TLS before prompting for a code. It uses `--enroll-url` or falls back to `--control-url`. Before stopping
a unit for a new request, `reenroll` tries the address selected from `--enroll-url`, recorded
`enroll_url` or `agent.json`’s `control_url` in that order. Both trust only
the server CA and send no enrollment data. Exit 5 `DEPENDENCY_UNAVAILABLE`
names the address, source and cause. The existing identity and services
are undisturbed on a failed connection check. A pending retry keeps that
original address even if the default changes. For a legacy record without
an address, pass the original `--enroll-url` when retrying with a token.
If the installer stopped while moving files, preserve `reenroll.pending`
and both directories. Follow the [recovery steps](install-troubleshooting.md#re-enrollment-stopped).

The enrollment token is read from the file, or from stdin when the path is `-`. It is never taken from argv or the environment, including `FVPN_ENROLLMENT_TOKEN`. After a successful enrollment the file is overwritten with zeros, synced, and removed. A failed enrollment leaves the file in place. `fvpn-agent: enrollment failed:` explains a refusal or why control could not be reached, without printing the code supplied by the operator. Before work begins, an unreadable token, invalid setting or unusable local file is identified by name and cause. If enrollment committed but token cleanup failed, delete the consumed token file or move any replacement aside. To finish that `reenroll`, retry with the original `--token-file` path even though the file is now absent. See [re-enrollment recovery](install.md#reenroll-62-at07). A second `enroll` does not mint another key or incarnation (AT06, AT07).

若註冊已完成，但權杖檔案清理失敗，請刪除已使用的權杖檔案，或將後來放入的替代檔案移至其他位置。確認原路徑已無檔案後，仍請使用原本的 `--token-file` 路徑重試 `reenroll`。

For a refusal, `fvpn-agent enroll` uses only recognized error codes and otherwise reports the HTTP status. For a malformed enrollment reply it reports `control returned an invalid enrollment response` without decoder details. Redirects, malformed status lines or trailers and malformed certificates get the same fixed diagnostic. A malformed reply followed by extra bytes also produces that diagnostic. Enrollment closes the connection after each exchange so trailing bytes stay out of the process log.

控制服務拒絕註冊時，`fvpn-agent enroll` 只採用已知的錯誤碼，否則回報 HTTP 狀態。若註冊回應格式錯誤，只會顯示 `control returned an invalid enrollment response`，不會列出解碼細節。

Use a token for the same node record with `reenroll`. Before moving an identity, the installer verifies that the active agent protects `agent.db` during retirement. If verification fails, services and the token stay untouched. A proven conflict between the committed identity and retained usage stops activation before the `setup.key` wait. That token is spent. Check both records in control. With a compatible agent and a recorded token path hash, retry with a fresh token for the original node at the same `--token-file` path and enrollment address. A pending request blocks ordinary `remove`, `install`, release upgrades and `image-prepare`. If an older agent blocks a pending move, preserve all files and seek [operator recovery](install-troubleshooting.md#re-enrollment-stopped).

請用同一筆節點紀錄的權杖執行 `reenroll`。移動身分前，安裝程式須確認目前的代理程式能在移動期間保護 `agent.db`。若無法確認，就不會停止服務或耗用權杖。若已寫入的身分與保留用量確屬不同節點，安裝程式會在等待 `setup.key` 前停止啟用。此時權杖已耗用，請在控制端核對兩筆紀錄。只有目前的代理程式相容且已記錄權杖路徑雜湊時，才能把原節點的新權杖放在原來的 `--token-file` 路徑，沿用原註冊位址重試。請求未完成時，系統會拒絕一般移除、`install`、版本升級與 `image-prepare`。若舊版代理程式使移動無法繼續，請保留所有檔案並洽[維運人員處理](install-troubleshooting.md#排除安裝問題)。

Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again.

撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。

When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active.

復原預覽版本未完成的安裝時，由於當時的安裝程式只記錄停止要求，未記錄服務原本的執行狀態，因此可能會啟動原本已停止的服務。

`agent.json` holds paths and ids. It never holds a token, a private key, a setup key, or a resolver password. The password lives in `dns.resolver_credentials_file` or in a resolver's own `credentials_file`. The agent rejects unknown fields, so an agent built before `credentials_file` was added (#547) refuses an `agent.json` whose resolver sets it: upgrade the agent before adding the field. The watchdog ignores unknown fields so both programs can share one file.

## Boot order (§8.2, §13.5, §16.3)

Use the packaged units in `deploy/node/systemd/` together. Use the [new installer](install.md#upgrade) to install the independent `fvpn-boot-watchdog` before changing identity. A [boot-only repair](install.md#repair-boot-protection-only) leaves the active agent unchanged. Before retiring an identity, [verify agent compatibility](install-troubleshooting.md#re-enrollment-stopped). The templates in `node/agent/systemd/` are historical and can stall recovery.

請整套使用 `deploy/node/systemd/` 隨附的服務單元。單獨修復開機防護不會更換代理程式。移動身分前須確認目前的代理程式相容。`node/agent/systemd/` 中的範本僅供查閱歷史紀錄，使用這些範本可能導致復原作業停滯。

Once recovery signals `READY=1` and the `network-online.target` job finishes, systemd starts the watchdog before the agent independently of NetBird. Recovery keeps the update lock through verification and any rollback, and the regular updater waits for recovery to exit.

復原程式送出 `READY=1` 且 `network-online.target` 的啟動作業結束後，systemd 會先啟動看門狗，再啟動代理程式，兩者都無須等待 NetBird。復原程式會持續持有更新鎖，直到驗證及必要的版本回復完成，一般更新程式會等復原程式結束後才執行。

The watchdog and agent can start independently of NetBird. NetBird requires `fvpn-baseline.service` and runs a read-only `verify-enforcement` check before every daemon start, including restarts. A failed check prevents startup even when the oneshot remains active. It neither waits for the recovery lock nor rewrites rules or extends a timeout. Passing this check does not authorize member forwarding.

看門狗與代理程式的啟動無須等待 NetBird。NetBird 須先通過 `fvpn-baseline.service`，每次啟動或重新啟動前還要用 `verify-enforcement` 唯讀檢查核心防護。即使基準服務仍顯示啟用，檢查失敗也不會啟動 NetBird。檢查不等候復原鎖、不改寫規則，也不延長逾時。通過檢查不代表取得會員流量轉送授權。

1. `fvpn-updater recover -boot` runs after `local-fs.target`. Both updater units accept `SuccessExitStatus=0 2`. Exit 0 clears the journal check. Exit 2 keeps members blocked.
2. The agent checks `nft`, `tc`, `ip` and `conntrack` through its executor and loads durable identity, desired state, lease and enforcement evidence before deciding whether the live rules can be retained. The host requires nftables, iproute2 and conntrack. A missing executable keeps forwarding off and reports `DEPENDENCY_UNAVAILABLE` with `safety_check_failed` in the first observation; its log identifies only the executable name.
3. On the same boot, a still-valid signed lease can qualify without a new control response when desired generation equals applied generation. Adoption also requires the original lease anchor, a fresh serving heartbeat, current release eligibility, fresh DNS/probe results, full live kernel and topology verification, healthy meter ownership, and clear updater/recovery and identity barriers. The shared node lock serializes adoption with Apply and watchdog checks.
4. Successful adoption retains the existing rules and absolute deadline without Apply or an intermediate baseline. Otherwise boot installs the fail-closed baseline and requires a qualifying lease response before serving. Reboot or loss of the original clock anchor cannot adopt the old lease.
5. Member forwarding is enabled only when every gate in `Decide` passes. See the [ISO-F6-03 hand-off](followup28-iso-f6-03-2026-10-31.md) for the restart checks and measured limits.

`run` repeats `step` on the shorter of the heartbeat and poll intervals. `step` is one pass.

## Paths

| Path | Mode | Who writes it |
|---|---|---|
| `/var/lib/vpn-node/identity/` | 0700 | agent: key, CSR, certificate, CA, `node.json`, `setup.key` |
| `/var/lib/vpn-node/state/agent.db` | 0600 | agent SQLite store (WAL, `synchronous=FULL`) |
| `/var/lib/vpn-node/state/usage.db` | 0600 | usage ledger (WAL, `synchronous=FULL`); path is `state_dir/usage.db` |
| `/var/lib/vpn-node/state/desired-state.json` | 0644 | agent, only after the envelope verifies |
| `/var/lib/vpn-node/update-journal/journal.db` | 0600 | updater journal; the agent only reads it (`updater_journal`) |
| `/var/lib/vpn-node/update-journal/forwarding.blocked` | — | updater latch; the agent only reads it |
| `/var/lib/vpn-node/update.lock` | — | flock shared by the agent's serving apply, quarantine and restart adoption, the watchdog, the installer and the updater (`node/internal/nodelock`); the probe exception only checks that another process holds it and never keeps it (amended D-064) |
| `/run/vpn-node/heartbeat` | 0644 | agent; the watchdog only reads it |
| `/etc/vpn-node/agent.json` | — | installer; no secrets |

The updater journal database is not created here. `updater_journal` is that database file, default `/var/lib/vpn-node/update-journal/journal.db`, the same directory the updater uses. `journal_dir` is the directory, not the file: `forwarding.blocked`, `health-challenge.json`, and `health-attest.json` stay there. `usage.db` is created by the agent the first time an enrolled process boots. Every path above is configurable in `agent.json` except the usage file name, which is always `usage.db` inside `state_dir`. Tests use a temp directory.

The desired-state file is replaced by a temp file and `rename` in the same directory, after `AcceptDesired` has stored the verified envelope. An unverified document is never written there. The store is the anti-rollback authority: a generation older than the accepted one is rejected and the file is left as it was. On boot the agent rewrites the file from the stored envelope.

## Local store

`node/internal/agentstore` keeps identity references, the accepted desired-state generation, the last valid envelope, the lease and its monotonic send time, the time anchor, QoS class minors, the last counter snapshot, admitted addresses keyed by `(addr, device_id, member_id)`, observation outbox rows, and enrollment request state. Schema version is `PRAGMA user_version` (3). A newer schema refuses to open. An older `applied_address` that stored only the address is rebuilt in place; those rows keep the nil UUID for device and member. The metadata table also retains the incarnation freeze latch, the last applied enforcement model and class assignments for containment audits, and hashes of the working member-link topology. Baseline installation does not clear these records. Retained enforcement state alone cannot authorize serving after restart. Signed documents and their original same-boot anchor supply authorization; the retained installation time and class assignments support fresh kernel verification before adoption. Safety writes use `synchronous=FULL` and finish before the agent acknowledges the corresponding control result.

## Enrollment (§6)

The node generates an ECDSA P-256 key (mode 0600) and a CSR with an empty subject. `enrollment_request_id` and the incarnation id are stored before the request is sent, and the same CSR is reused, so a crash and a retry present one identity. The certificate and CA chain are stored before enrollment is marked complete. Bounded backoff is 5 attempts, 200 ms doubling, capped at 5 s.

## Control client (§14.6, D-015)

`node/internal/controlclient` is an mTLS client with a pinned CA, TLS 1.2 minimum, no redirects, and a 1 MiB body cap. Lease renewal, usage upload, and every other call have separate connection pools and concurrency budgets (lease 2, usage 1, other 2). A usage upload cannot take the last lease slot.

`POST /api/v1/agent/bootstrap` is called once over mTLS with no body. The setup key is written to `setup.key` (mode 0600) before any caller is told it exists, and it is never logged. A lost HTTP 200 cannot be fetched again (`BOOTSTRAP_CONSUMED`). `BOOTSTRAP_NOT_READY` (409) is retried later and does not by itself disable forwarding. `BOOTSTRAP_EXPIRED` (410) without a stored key ends bootstrap for this incarnation.

## Desired state and leases (§14.7, §16.3)

Envelopes are verified with `pkg/envelope` and the node trust bundle (`envelope.ParseNodeTrustStoreJSON`). The node id, incarnation, generation, and half-open validity window `[issued_at, expires_at)` must match. A bad signature, the wrong node, or an older generation does not replace the accepted state. A 304 does not move the lease, the ETag, or any deadline; the same step may still renew a lease that is actually due.

On a verification or render failure the agent reports the actual reason. A live `GENERATION_MISMATCH` under a valid verified same-generation lease attempts immediate repair as described below; other rejected serving reads and failed repairs withdraw forwarding. `ISOLATION_BASELINE_MISSING` is a report-only `ErrorCode` (revision 3, HTTP status none). The observation uses that code, stage `isolation`, and the message `ISOLATION_BASELINE_MISSING`. It is never written as an HTTP response. `HEALTH_CHECK_FAILED` stays for a health check that is not one of the specific codes. `METER_PATH_INVALID` is a real error code. `netbird_backend` must be `kernel`; `userspace` and `unknown` keep forwarding off.

The agent translates the accepted document into an `enforce.Model`, then calls `enforce.Apply`. QoS class minors (`QoS.Assignments`) are stored so a restart does not renumber classes. The node lock is tried three times, 50 ms apart, around a serving apply. If it is busy the apply is skipped and `UPDATE_BUSY` is reported. A busy lock does not install the baseline when members are already being served. When the decision is already not to serve, the baseline is installed even if the lock is busy.

An ordinary apply failure attempts the baseline and becomes an input to the forwarding decision; a failed baseline installation or read-back leaves isolation unconfirmed. The verified conntrack deletion exception and successful same-generation repair described below retain their separate behavior. It reports `safety_check_failed`, `member_forwarding_enabled=false`, and failed `source_binding`, `qos` and `lease` checks carrying the apply error code. Heartbeat does not say `serving`, and the failed apply cannot acknowledge a generation or trigger a generation-driven lease renewal. The failure remains evidence until a successful serving apply verifies the ruleset.

D-085 live serving verification also runs on every serving step: before reconciliation against the retained applied model and class assignments, after Apply returns before acknowledging its generation, and immediately before the deferred heartbeat. `Plane.VerifyServing` / `SystemPlane.VerifyServing` call `enforce.VerifyServing` to read live nft and tc; a 304, unchanged generation, or busy apply lock cannot reuse cached verification. Each read has an independent timeout of `min(1 second, min(heartbeat_seconds, poll_seconds) / 2)`, so process cancellation alone cannot manufacture kernel drift. Expiry of that read deadline still fails closed. The run loop subtracts step work from the shorter heartbeat/poll interval instead of sleeping another full interval; grant-less renewal slots can wake it earlier. Control HTTP work shares a per-step budget of `min(5 seconds, watchdog_stale_seconds / 3)`; local persistence retains its own caller context. A budget exhausted with unchanged documents and valid verified rules retains them without redundant Apply. CPU stalls can still overrun the scheduled cadence, and the watchdog remains the independent stale-heartbeat backstop.

A live `GENERATION_MISMATCH` with an unexpired same-boot lease, matching desired/applied generation and healthy safety gates queues the truthful failed verifier report, then immediately re-applies that same generation and lease. Successful repair adds no intermediate Engine baseline and preserves the original deadline. Failed repair, other rejected reads and read timeouts clear serving and policy expiry while retaining control access; those failures require a later clean full Apply. D-126 verifier precedence and the wire result remain unchanged. Contract revision 13 is consumed: `TC_FOREIGN_FILTER` is the actual `errors[].code` and failed serving-check `checks[].error_code`, with no `HEALTH_CHECK_FAILED` fallback for that reason. A plain timeout reports `serving verification timed out`.

D-090 quarantine runs at `rejectServing` before the usage hand-off and ordinary baseline withdrawal. `SystemPlane.Quarantine` calls `enforce.Quarantine` through the same executor as Apply and holds the same node lock (reusing a lock already held by Apply). It uses the retained applied model and `ApplyResult.Plan.Assignments`, never the new desired state or a cleared baseline model. Quarantine independently attempts to lower the member link and install and verify a no-probe baseline, and attempts to record the recovery marker; it leaves foreign tc state and the uplink untouched. Partial failures or a busy lock keep the agent non-serving and report `quarantine_incomplete` or `lock_unavailable`. Containment evidence is separate from procedure errors: a marker failure can return an error even when link-down and the baseline are verified. If no model has ever been applied, the agent reports `retained_model_unavailable` together with Apply's own quarantine outcome; it does not invent a previous model.

Every deferred step return audits the retained model while blocked, including cancellation, revocation and freeze. Foreign state re-arms quarantine even if forwarding was already off. Pending containment runs every step, so a daemon-raised link is lowered again; baseline installs never erase the model or the failure evidence. Only a clean fully verified Apply may raise a marked link. The heartbeat's optional compact JSON `evidence` field retains the original error code, sanitized tc attachment/action metadata, initial and latest quarantine outcomes, marker status, per-link before/after `admin_up` and `operstate`, baseline `installed`/`verified`, and partial error statuses. Observations carry these as bounded `NodeError.message` summaries at stages `tc_evidence`, `initial_quarantine`, `quarantine` and `apply_quarantine`. The latter retains `ApplyResult.Quarantine`. No raw command output, packet matches, action parameters or traffic destinations are reported. The watchdog continues to gate on the existing heartbeat fields.

D-096 adds a read-only member-path check before a verified Apply can acknowledge a generation or advertise serving. It requires the applied member interface to be administratively up, a usable IPv4 address, and a routing decision through that interface for each applied peer. Because the enforcement model has no local transit-address or next-hop configuration, the agent captures the existing member-link addresses and routes before its first Apply (which can itself quarantine a foreign attachment) and persists only their hashes; subsequent checks require that topology to remain present. This expectation survives baseline installs and restart. D-100 authorizes an intentional topology replacement only through a newer published generation: capture a candidate before Apply, verify the full Apply and the candidate member path afterward, then durably replace the hashes and their decimal-string generation before acknowledging or serving. An Apply error (including a pending conntrack deletion), failed live verification, or failed path check leaves the old expectation intact. A same-generation re-Apply never refreshes it, including after restart; legacy records without a generation use the retained applied generation as the comparison floor. There is no out-of-band override. Configure the intended topology, publish a newer generation, and wait for its verified Apply. The intermediate non-serving hold is expected and observable as `member_path_unconfigured`. IPv6 addresses/routes present in that topology are checked even though member IPv6 forwarding remains blocked.

A clean Apply can raise the link while routes/addresses are still missing. The agent then attempts the baseline, reports `member_path_unconfigured` in the heartbeat and observation error, leaves the clean link up for its topology owner to repair, and retries on the next step. It never adds addresses or routes. The next clean Apply plus a passing topology check restores serving and clears containment evidence. When quarantine prevents a valid pre-Apply candidate capture, Apply may still raise the link for repair, but that attempt must satisfy the old expectation.

Containment has measured production limits: NetBird or another privileged daemon may raise the member link between steps; uplink filters are outside this member-link containment. The owner of production route/address reconciliation still needs netlab follow-up 14 evidence. Sequential nft/tc/netlink reads and the interval from the final read to heartbeat publication remain non-atomic. This is not an assurance against a hostile root or hypervisor (§16.3).

Run `make -f mk/node.mk node-test-live-netlab` for the foreground container regression and per-step measurement. It uses real nft/tc, an in-process engine and TLS fake control, creates only `fvpn-w2-agent-core-live-*` Docker objects, uses worktree disk scratch, and cleans up on exit. It proves ingress `matchall`/`mirred` bypass before quarantine (one uplink packet, zero nft delta), containment afterward (zero packets, zero nft delta, successful uplink control), repeated containment after a daemon-like link raise, and recovery only after the harness restores its two routes and one IPv6 address. The 2026-10-31 run measured 2.8 ms added topology verification per steady step alongside 58.1 ms for the three live reads (follow-up 21 reference: 52.6 ms). This does not establish §11.7 throughput or real-device/arm64 performance.

Revocation is enforced by the ruleset first: removed bindings are dropped before established-flow acceptance. Each tracked address is `(addr, device_id, member_id)`, in memory and in `applied_address`. Moving the same IPv4 to another device or member queues that IPv4 for `conntrack -D` before the new device is served, including when the previous generation was unpublished and the tracked set was left in place. The same triple admitted again is not deleted. A migrated row with a nil device and member is not that triple. When the address is bound to a device, the agent queues `conntrack -D` for it and keeps that identity until the delete succeeds, on the same twelve-attempt bound as any other revoke.

If serving and QoS verification passed (`ApplyResult.Verified`) and only the conntrack flush failed (`IsConntrackDeleteFailure`), the agent retains and acknowledges the applied generation and keeps forwarding while the reserved count stays under `maxConntrackDeleteAttempts` (12). `reserveConntrack` persists that next count before Apply runs the delete batch. The count is reserved batches, not wall time: a crash or an earlier failure consumes a reservation, and a long quiet gap does not spend the window. One transient `conntrack` error does not by itself reach the bound. The pending set is the identities whose `conntrack -D` failed. A re-admitted `(addr, device, member)` is dropped after that attempt, so the next tick does not run `conntrack -D` against the active device. Only the addresses whose delete failed stay pending and are retried; every other address in that revoke set is retired. While the count is under twelve the observation is one `ISOLATION_POLICY_INVALID` error at stage `apply`, message `conntrack delete pending; serving ruleset verified`, with `member_forwarding_enabled=true`, `safety_status=passed`, and every check passed. The `serving` heartbeat stays.

At twelve durably reserved serving-Apply delete batches, or immediately when `LookPath("conntrack")` fails after preflight, the agent stops serving and attempts the baseline. A crash or earlier failure can consume a reservation before a delete completes. `member_forwarding_enabled` is false, `safety_status` is `failed`, and `forwarding_block_reasons` contains `safety_check_failed`. With a verified baseline, `internet_only` is `failed` with `ISOLATION_POLICY_INVALID` and the detail `Conntrack delete exceeded the retry bound.` or `Conntrack is not installed.`; otherwise it reports `ISOLATION_BASELINE_MISSING`. The reservation count is stored, so a restart does not open a new window. Successful cleanup of the pending set clears the block. Other verification failures still attempt the baseline; the valid-lease generation repair above retains its explicit reporting and safety checks. Startup preflight uses `enforce.RequireConntrack` so a missing binary fails closed before serving begins.

`node/internal/timeanchor` anchors trusted time at the moment the lease request is sent: signed `issued_at` plus `CLOCK_MONOTONIC`. Wall-clock jumps never extend a deadline. Replaying the same `lease_id` does not move `mono_sent`, so the kernel element timeout is the remaining time, not a new full TTL. After reboot (`boot_id` mismatch) the same lease does not enable forwarding; a strictly newer `issued_at` is required. A short same-boot process restart can adopt the stored lease and live rules after all boot checks above, without waiting for a lease response or resetting the monotonic deadline. A failed adoption keeps forwarding off until a qualifying response arrives; replay of the same lease never moves its deadline.

Renewal starts one lead time before expiry. The default lead is 120 seconds, capped at half the node lease window, and jittered by ±10 percent. A lease that carries member grants still waits for that lead.

A lease for this desired generation whose member grant set is empty, while device bindings are still desired, is provisional (D-067). The node lease is still inside its monotonic deadline, and the lease generation matches the desired generation. The agent does not forge a grant, force the node ready, or shorten a production timeout.

Every accepted grant-less lease gets a monotonic renewal schedule, including an empty lease received before desired bindings arrive. The first wait is one heartbeat capped at 60 seconds; later waits double up to 60 seconds. Each slot is measured from the request send time, and the lease's renewal lead can bring it forward. Thus the central 60-second lease issued while a published node is still `applying`, with `renew_lead_seconds=120` capped to half its window, is scheduled at or before the 30-second lead slot instead of backing off to expiry. Grant-less slots have no jitter. A lease with grants clears this schedule and retains the ordinary renewal lead and jitter.

The run loop shortens its sleep to the next slot and handles a due grant-less renewal before observation retries and desired-state HTTP work. Time already spent in a control pass adds no extra full poll interval after the slot. HTTP `Retry-After` remains an independent lower bound. An integer delta-seconds `Retry-After` that is negative or larger than `(1<<63-1)/int64(time.Second)` seconds, so that it does not fit in a `time.Duration`, is parsed as 0 before the multiplication; an HTTP-date value is unchanged. Failures or replayed leases past their lead retry without a busy loop. A restart starts a fresh backoff streak, but replay never extends the original lease deadline (§16.3). The 60-second schedule bounds local waiting, not central availability or member eligibility; ongoing work, request latency, and server backoff can delay completion.

The [devstack follow-up 14 record](../e2e/runs/2026-10-31/followup14/member-traffic.md) measured 80.622 seconds from the first `ready` observation to the first populated lease. That query spans setup: the [publication record](../e2e/runs/2026-10-31/followup14/publish.md) still shows the node unpublished, generation 1, at 70.304 seconds after that first readiness. A ready node can have no eligible members. For renewal latency, compare successive lease requests, or readiness after a published node has eligible desired bindings, rather than the first-ever `ready` to first-ever non-empty lease.

With published, verified, unexpired desired state, nonempty bindings and otherwise healthy safety checks, while that deadline holds member forwarding stays off and `safety_status` is `passed`. Safety is computed independently; independent failures retain their own status. `forwarding_block_reasons` contains `awaiting_member_grants` and does not contain `lease_expired`. Contract revision 11 is adopted. The `lease` check is `failed`, with `error_code` `AWAITING_MEMBER_GRANTS` and detail `Serving lease has no member grants yet.` The `qos` and `source_binding` checks in that state are `failed` with `error_code` `AWAITING_MEMBER_GRANTS` and the details `Rate policy could not be applied.` and `No member binding was admitted.` `errors` contains one entry: code `AWAITING_MEMBER_GRANTS`, stage `lease`, message `Serving lease has no member grants yet.` A deadline that has passed is a different report. `forwarding_block_reasons` then contains `lease_expired`, and the `lease` check is `failed` with `LEASE_EXPIRED` and the detail `Serving lease is not in force.` An empty desired binding list is not provisional. It reports neither `awaiting_member_grants` nor `AWAITING_MEMBER_GRANTS`. A lease for another generation is not provisional either. It reports `policy_missing`, and the `lease` check is `STALE_GENERATION`. Apply or dependency errors override the `lease`, `qos` and `source_binding` check codes while retaining the independent lease-stage awaiting-grant error. A nonempty grant set can still admit no desired binding.

For isolation sampling, the `AWAITING_MEMBER_GRANTS` window spans empty-lease issuance through the first renewal returning grants (the node reports it once that lease is accepted), for a published generation with desired bindings while the matching lease stays in force: D-087 schedules one heartbeat, then doubling, never more than 60 seconds of local waiting between requests, plus central publication/eligibility time and the I/O/backoff qualifications above. Start capturing before empty-lease issuance, configure test `heartbeat_seconds=1`, `poll_seconds=1`, `observation_seconds=1`, and archive every `POST /api/v1/agent/observations` body at the harness control receiver (drain that complete capture every 100 ms, not just the latest snapshot every 2 s): retain all reports, including `report_id`, `observed_at`, `lease.lease_id`, forwarding status, block reasons, checks and errors. The healthy provisional shape described above is conditional; independent failures can change it.

The step that applies a desired generation attempts renewal when the stored lease is behind the applied generation and renewal is eligible; attempt and retry gates still apply. Verified closed-recovery catch-up can reset the attempt gate while honoring Retry-After as parsed above. A generation-driven request does not wait for the ordinary lead. The lease the agent serves against carries the applied generation. A lease from an older generation is never a basis for `serving=1`, and it does not by itself produce `lease_expired`. `lease_expired` can mean the anchored deadline of the lease for the applied generation has passed, or that a nonempty grant set admits no desired binding. Until a lease for the applied generation is accepted, heartbeat and observation use `policy_missing`. The forwarding-block vocabulary has no `lease_pending` or `lease_renewing`, and `policy_missing` is the existing token for a serving document that is not in hand. A failed renewal leaves forwarding off with that reason. The lead, its jitter, the rest of the bounded reason set, and the §13.9 forwarding latch are unchanged.

Except for the first identity-freeze notification below, a step makes at most one lease renewal request. A `Retry-After` response (an unrepresentable delta-seconds value counts as 0) retains a monotonic retry deadline across steps without invalidating a fresh lease for the applied generation. While that lease remains in force, forwarding and the `serving` heartbeat continue; the `lease` check passes with a detail that renewal is waiting for `Retry-After`. Its original monotonic deadline still withdraws forwarding with `lease_expired`, and a generation mismatch withdraws it with `policy_missing`. The agent uses the client's single-attempt method so heartbeats and observations continue during backoff; the ordinary `RenewLease` method waits for the deadline or context cancellation without making an automatic second request.

An authenticated observation response with `identity_frozen: true` latches the current incarnation closed (D-088 ii). The agent immediately withdraws all member forwarding to the baseline, persists `identity_frozen` in the local store, and writes `Serving=false` / `identity_frozen` to the heartbeat before control I/O. The corrected observation carries `identity_invalid` and an `identity_frozen` identity-stage error; applied generation, binding revision and policy references are null. Frozen renewal requests also omit the generation ACK, and no new generation is marked applied.

The first freeze notification immediately requests a lease outside the D-087 slot, including after an earlier request in the same step or an existing Retry-After deadline. Central frozen-incarnation renewals are grant-less; the at-most-60-second backstop applies when the node is registered and published; subsequent requests follow the normal grant-less heartbeat/doubling/lead schedule. The forwarding latch remains closed even if renewal fails or a populated older envelope is replayed. Absent or false flags make no change, including after restart. Resolution is operator revoke and re-enroll into a new incarnation; there is no automatic unfreeze. TLS fake-control tests drive this behavior independently of the parallel server-emission work.

## Forwarding gates

Member forwarding stays off unless all of these hold:

- enrolled, not revoked, and not identity-frozen (both conditions persist across restart)
- bootstrap was not lost after a 200
- the time anchor checks out
- the store is usable and the observation outbox is under 32 pending rows
- `forwarding.blocked` is absent and the configured recovery check has completed successfully
- `netbird_backend` is `kernel` and the meter path is readable (`Barrier.Health`; only reason `meter_path_invalid` is `METER_PATH_INVALID`)
- the usage store can persist a sample, the usage outbox is inside its age and byte budgets, and the disk floor is clear
- the isolation baseline is present
- desired state is verified, in force, and `published`
- `serving_release_ids` is empty, or it contains this `release_id` (an empty list passes, the same rule as `CheckPublishable`; a non-empty list that omits this release blocks forwarding)
- this process holds a fresh lease for the applied generation, and its monotonic send time is set
- capacity is non-null and QoS renders
- if any device binding is present, at least one is admitted for at least one second
- the data-path probe has finished and its check is `passed`
- live enforcement verification and the member-link topology check pass

`safety_status` is the isolation and policy baseline (§5). It does not follow `d.Serve`. The baseline checks are `internet_only`, `dns_policy`, `policy_signature`, `meter_path`, `storage`, `release_supported`, and `tunnel_probe`. They are evaluated while publication is `unpublished` or `disabled`. `safety_status` is `passed` when every baseline check passes, `failed` when one fails, and `expired` only when a policy or lease deadline has passed while publication is `published`. A deadline on an unpublished document is `failed`, not `expired`.

`lease`, `qos`, and `source_binding` are serving checks. Except when an enforcement apply or executable preflight has failed, they are `not_run` while publication is `unpublished` or `disabled`, and while the desired state has no device bindings. They are `passed` or `failed` only when serving is desired (publication `published` and at least one binding). They do not turn baseline safety to `failed` in the unpublished state. A relay-only overlay (`data_health` `degraded` with `tunnel_probe` still `passed`) does not block forwarding by itself. A failed tunnel check does.

An unpublished desired generation is still applied. The agent installs the fail-closed baseline (member forwarding dropped, isolation baseline, kill switch), persists that generation, and reports `applied_config_generation` equal to the desired generation and `provisioning_state` `ready`. The serving model is not installed, so member traffic stays off. `d.Serve` stays fail-closed: false until publication is `published`, the lease is valid, and every gate above passes. An empty binding list can still serve, as it did before; a non-empty list with nobody admitted does not.

IPv6 is always blocked. A null capacity blocks forwarding. `test_exempt_v4` is applied only when `test_mode` is true; a non-empty exempt list with `test_mode` false is a startup error. `host_reserve_bps` is required. Missing or zero is a configuration error: the process prints the setting name and exits 64 before it opens a store, touches nftables, or dials the control plane (D-034). The production value is 待實測 and must be set by the operator. There is no built-in stand-in.

With `test_mode` enabled, `fvpn-agent` prints this line once on standard error when `enroll`, `run` or `step` loads the configuration.

`TEST ONLY. test_mode requires isolated state_dir, identity_dir, journal_dir and test_timing_path.`

## Observations

Heartbeats default to 10 seconds. Observation reports default to 30 seconds (§16.5). Reports carry the applied generation, the baseline and serving checks, `safety_status`, `data_health`, the running release, and failure reasons. `data_health` is the probe result: `unknown` only before the first run, then `healthy`, `degraded`, or `failed`. `netbird.peer_id` stays null. NetBird `status --json` has no management peer id, and the agent does not invent one from the public key. Reports are queued in the local outbox and resent until the center accepts them. HTTP 202 means accepted, not verified. 409 and 422 are conflicts and are not retried. 429 and 5xx stay pending.

The agent emits two stable structured log records in its existing slog format
(text in the CLI; fields are also available to JSON handlers):

| `msg` | When | Fields |
| --- | --- | --- |
| `observation enqueued` | Once after a report is durably queued | `report_id`, `observed_at` (UTC RFC 3339 with fractional seconds when present), `due_reason` |
| `observation submission` | Once when each individual submission call finishes | `report_ids`, matching `attempt_numbers`, `attempt_scope`, `process_id`, `boot_id`, `started_at`, `duration_ms`, `outcome`, `accepted_report_ids`, `http_status`, `error_code`, `transport_error_class`, `next_retry_at`, `retry_after_ms` |

`due_reason` is `closed_recovery_binding`, `first_report`, `serving_changed`,
`state_changed`, or `interval_elapsed`, in that precedence. `first_report` means
the first queued state in this process. `state_changed` also covers an explicit
scheduler reset after an enforcement transition. A recovery reason means that
this new report satisfies the existing binding rules; it does not mean that
Central accepted it or that forwarding opened.

Each submission currently sends one report, so the ID and attempt arrays each
have one element. Attempt numbers start at 1 **per report per process**, increment
once for each submission call, and reset on process restart. Correlate them with
`boot_id` and `process_id`; correlate queueing and Central acceptance by report
ID across restarts. `attempt_scope=process` makes that scope explicit. The outbox's
existing durable uncertainty counter is not a submission count (a retryable
failure writes it twice) and is unchanged. At each flush, the in-memory diagnostic counts are pruned
against pending IDs.

`started_at` and non-null `next_retry_at` are UTC RFC 3339 timestamps. Duration
uses elapsed monotonic time and is truncated to milliseconds. `next_retry_at`
is the wall-clock projection of the existing monotonic backoff deadline at the
end of the call, not a promise that transport will run at exactly that time.
It is `null` in JSON or `<nil>` in CLI text when this response schedules no retry.
`retry_after_ms` is the parsed Retry-After duration in milliseconds (0 when absent, and 0 for a delta-seconds
value that is negative or does not fit in a `time.Duration`); existing jitter/backoff
and Retry-After precedence are unchanged.

`outcome` is `accepted`, `rejected` for an HTTP failure, `transport_error`, or
`timeout`. A decoded 202 with `accepted=false` is logged as `unconfirmed_response`;
the existing response handling is unchanged. `accepted_report_ids` contains the
ID the response actually accepted. `http_status` is 202 for a decoded acceptance
response, the rejection status for a status error, or 0 when unavailable.
`error_code` is Central's recognized API error code, an empty string if absent,
or `unknown` for an unrecognized value. Transport classes are finite tokens:
`deadline_exceeded`, `network_timeout`, `canceled`, `connection_refused`,
`connection_reset`, `connection_closed`, `dns`, `network`, or `other`.

These receipts contain no report body, URL, response error message, credential,
token or key. A deduplicated enqueue, idle Step, or waiting retry slot emits
neither record. A process killed during a submission may have no completion
record; the durable outbox retains its existing uncertainty/retry semantics.
An enqueue receipt distinguishes scheduling from transport. Compare its observed
time with the submission start, outcome and next retry time to explain a late
observation. An accepted submission is still not proof of applied verification.

Each report calls `updatejournal.Snapshot` on `updater_journal` at report time. The call is read-only, does not create or migrate the database, and stops at the caller's deadline or one second. The `update` object is always present. Its members are `generation`, `job_id`, `stage`, and `state`. A null `generation` means no update state: the file is missing, the schema cannot be read, the snapshot missed its deadline, or the database has no job. That is not generation 0, and the next report does not reuse the previous snapshot. A recorded job fills those members from that snapshot. `locally_succeeded` is stage `report` and state `succeeded`. A destructive rollback is stage `report` and state `rolled_back`, and the restored release is the top-level `current_release_id`. Journal stage `recovery_required` is reported as stage `rollback` and state `failed`, which is the API vocabulary the snapshot already uses; `recovery_required` is not an observation state. `current_release_id` and `last_good_release_id` stay top-level fields. `current_release_id` defaults to the running binary's configured release, including when the journal pointer is empty or invalid. A journal pointer overrides it only when the job ID is a valid nonzero UUID and the transaction reached `locally_succeeded` or `rolled_back`. Claimed, in-progress, and recovery-required jobs cannot override it. With a recorded generation, `last_good_release_id` still comes from the journal pointer (null if invalid); otherwise it is the configured release only after a generation has been applied. A snapshot error is logged once each time its reason class changes (`missing`, `deadline`, `canceled`, `unsupported_schema`, `not_a_file`, `unreadable`). The line does not include the path or the journal contents. The observation is still queued.

The `usage` object is live outbox status, read from the open usage store when the report is built (§10.5, §10.6, §10.8). The read is bounded to about 2 seconds. Before the store is open, and when the read fails, the report keeps the zero shape: null `ledger_epoch`, `meter_epoch_id`, `blocked_seq` and `oldest_unacked_at`, and `"0"` or 0 for the other fields. A read that reaches the time limit sends the last successful status from this process. Neither outcome adds an `errors[]` entry, and neither changes `safety_status`, `provisioning_state`, or member forwarding. The agent logs `usage status unavailable: <reason>` or `usage status available` once when that state changes.

- `ledger_epoch` is the central ledger epoch adopted from a verified checkpoint, or null when none has been accepted.
- `meter_epoch_id` is the open meter epoch, or null when none is open.
- `last_durable_event_seq` is the highest durable event sequence, `"0"` when no event exists.
- `central_acked_through` is the contiguous ACK watermark, `"0"` when none has been acknowledged.
- `blocked_seq` is the lowest sequence that cannot be acknowledged, or null when nothing is blocked.
- `unacked_event_count` is the number of events still in the outbox.
- `unacked_payload_bytes` is the sum of the canonical payload bytes of those unacknowledged events.
- `oldest_unacked_at` is the time the oldest outbox row was stored, or null when the outbox is empty.
- `acked_archive_bytes` is the sum of archived payload bytes still retained for replay.

Central stores the whole report, including `usage`, in `node_observations.report_payload`. The same acceptance updates the `nodes` row's control status, last-seen and last-observed times, applied generation, provisioning state, data health, safety status, observed member forwarding, current and last-good release ids, latest checks, and recent errors. The usage fields remain inside that observation payload.

## Data-path probe (§5, §13.9)

Each step computes a preliminary `Decide` before probing, then recomputes it with the probe result. Losing a serving gate first withdraws members to the baseline. The probe does not change `publication_intent`, does not install a member allow, and does not open member traffic. A control-plane HTTP failure is not this probe. `control_url` is not a probe target.

Unpublished, the probe reads NetBird overlay reachability: `netbird status --json` (argv, no shell, 2 second limit). Management connected, and either at least one relay available or `relays.total` of 0, is a success (`tunnel_probe` `passed`, `data_health` `healthy`). Management connected with relays configured but none available is `degraded` and the check still `passed`. A status that cannot be read, or management disconnected, is `failed` for both the check and `data_health`. When `egress_probe_target` is set (`host:port`), the probe dials that TCP address only after management is connected. A miss is `degraded` and the check `failed`. A non-null signed `egress_probe` replaces that local target: the probe dials exactly those TCP endpoints, an omitted `timeout_ms` is 2000 ms, and `egress_probe_target` is ignored. Absent or null keeps the local target, or skips the leg when the local target is empty. The `tunnel_probe` check `detail` normally records the operator `ProbeSource` sentence: `Egress probe used the signed targets.`, `Egress probe used the local target.`, `Egress probe used no extra target.`, or `Signed egress probe was rejected.` Without an issued probe, `overlay_up` or `overlay_partial` confirms overlay liveness only.

A live matching challenge may instead carry `probe_omitted`: a dedicated synthetic peer was configured, but the issuer refused it under D-063. The observation then reports exactly `probe_omitted: <reason>` as `tunnel_probe.detail`, taking precedence over the operator source sentence. The reason comes only from the shared reader's fixed omission vocabulary; the detail is bounded to 500 characters and never includes the peer ID or an address. The agent retains the reason and the check's `ObservedAt` after sidecar removal or consumption, until a later challenge with a probe or a later omission replaces that evidence. Ordinary overlay checks do not replace it. An omission does not count as a run synthetic probe: `ProbeRan=false` keeps the existing `not_run` status and unknown data health, without adding an error code; a missing baseline still fails the check. Overlay reachability and an observed NetBird version cannot turn the omission into a passing synthetic probe.

Compatibility boundary: `healthattest.ReadChallenge` still uses `DisallowUnknownFields`; agents rebuilt with updater follow-up 11 (#168) decode `probe_omitted`, while older candidate or retained rollback binaries reject omission-bearing challenges and fail closed. Unrelated unknown members, invalid omissions, and challenges containing both `probe` and `probe_omitted` remain rejected.

Once publication is `published`, the same overlay and egress legs run, and both datapath interfaces (`member_ingress` and `uplink`) must exist. Missing interfaces are `degraded` and the check `failed`, so forwarding stays off. When the health challenge names a synthetic probe (§13.9), this process installs that exception for the dedicated test peer in the challenge and removes it when the probe returns. `node/enforce` still owns the rules. The lab has no NetBird daemon. It sets `netbird_status_file` to a fixture. `test_mode` does not skip the probe. The registered profile (retries and the stable window) is still 待實測. The agent runs the probe once per step.

## Health attestation (D-053)

The updater writes `health-challenge.json` in `journal_dir`, the same directory as `forwarding.blocked`. On start, and again on every step while that file is present, the agent answers with `health-attest.json` when the challenge names this node, this incarnation, and this boot id, and when this process's `release_id` is the challenge's candidate release. Any other challenge is ignored. The write is `healthattest.WriteAttestation`: a temporary file, mode 0600, fsync, rename over `health-attest.json`, then a directory fsync. The answer echoes the challenge transaction, nonce, and ids. `agent_version` is this process's `agent_release`. `netbird_version` is `daemonVersion` from the NetBird status document the probe just read. It is not copied from the challenge's `components.netbird`. A missing field, a URL, a space, a control character, or a token longer than 64 bytes is reported as an empty version. `published` is the latest publication intent (`published`, `unpublished`, or `disabled`). The file does not change that intent and does not open member forwarding.

The three statuses are this step's own `internet_only`, `dns_policy`, and `tunnel_probe` results, including when publication is `unpublished` or `disabled`. An issued synthetic probe also requires both links up, a verified live baseline exception, positive `probe_up` and `probe_down` byte deltas and unchanged member counters. The agent checks the same challenge throughout measurement and clears the exception before answering. For `probe_bidirectional`, only the permitted TCP or UDP sockets count, and only established replies count on return. Resolver DNS has separate counters. Related ICMP cannot satisfy the check. Without an issued probe, ordinary success retains `overlay_up` or `overlay_partial` and omits `traversal`. The [attestation contract](../updates/node-health-attestation.md#what-traversal-proves) describes the remaining remote endpoint and egress evidence. An omitted synthetic probe uses the existing accepted token `probe refused`, including for `not_run`; the observation's `probe_omitted: <reason>` detail is never copied into the attestation reason. Reasons do not carry DNS names, URLs, or peer lists.

The agent answers only when the probe's trusted time is strictly after `issued_at` and a verified desired document is in force. A document loaded from the store counts only when its signature, node, incarnation, and validity window all succeed; the stored ETag is kept only in that case. A sync counts when the control plane returns a response and the body verifies. `If-None-Match` is omitted while no verified document is held, so an envelope that expired while the process was stopped cannot come back as `304`. A transport error with no document in hand writes nothing. The updater keeps polling until its deadline, and that deadline is the fail-closed bound. A verified document that later fails a check, including one that has left its validity window, is written as that result. `generated_at` uses the same signed-time anchor as probe installation; without trusted time neither installation nor an answer is allowed and the decision reports `clock_untrusted`. It must fall strictly inside `(issued_at, expires_at)`. An expired challenge, a challenge that is not yet valid, or a consumed challenge is not answered. The same nonce and the same results are not rewritten. A new nonce, a changed result, or a missing file is a new rename, including after a process restart, so an attestation that was already on disk when the challenge appeared is replaced. A write error is logged and does not fail the step. A missing challenge does not fail the start.

Timing follows the updater constants. They are code defaults, the updater config cannot change them, and they are 待實測, not a verified SLO. `HealthAttestWait` is 30s per check attempt. `HealthAttestPoll` is 250ms. `HealthChallengeTTL` is 45s, so `expires_at` is `issued_at` plus 45s. The answer has to land inside both the 45s lifetime and the 30s wait. `Run` answers on boot when a stored desired document is already in force, then runs the first step, and both of those happen before the poll sleep. After that the step interval is the minimum of `heartbeat_seconds` and `poll_seconds`. Both default to 10s, which is inside the 30s wait. The lab sets both to 1s. The 8-attempt cap and the 3-rollback cap are unchanged. The attempt that crosses the cap does not issue a candidate challenge.

Failure semantics. A wrong release, boot, incarnation, or node leaves any existing answer untouched. An empty observed NetBird version is still written when the other binding fields are ready; `healthattest.Validate` then returns `netbird_version_mismatch`, which is not evidence, and the updater keeps reading until the deadline. A real `failed` status, and a `not_run` that means the check truly did not run, are written as themselves. Only a fully passing answer ends the wait early. A final `not_run` maps to `failed`. The agent does not send `not_run` while a result is still in flight. A passing attestation does not publish the node and does not install a member allow.

A fresh packaged installation does not configure `probe_peer` by default. Ordinary overlay and egress checks do not issue a synthetic probe. For an issued probe, installation and measurement reserve bounded time for removal within the original deadline. The agent durably spends the attempt before installing the exception, so a restart can recover cleanup but cannot repeat that measurement. A fresh challenge is required.

全新安裝的套件預設不會設定 `probe_peer`。一般覆疊網路及出口連線檢查不會核發合成探測。已核發探測時，安裝與量測作業會在原定期限內預留有限的移除時間。代理程式會在安裝例外規則前將本次嘗試已使用的狀態寫入持久儲存，因此重新啟動後可繼續清除例外規則，但無法重複執行同一次量測。再次量測必須取得新的挑戰。

If the read budget expires between samples, the agent rechecks the caller, issuance deadline, challenge, quarantine state and update lock. If all still permit the probe, it keeps the last completed comparison’s reason, `probe_no_traffic` or `probe_one_way`. A read that runs over budget, caller cancellation, an expired issuance or challenge, or a budget that ends before the first comparison gives `probe_timeout`. The candidate fails in all these cases.

若在兩次取樣之間用盡讀取時間，代理程式會再次檢查呼叫端是否已取消、核發期限、挑戰、隔離狀態及更新鎖。若仍符合探測條件，就保留上次完成比對的原因碼 `probe_no_traffic` 或 `probe_one_way`。若讀取本身逾時、呼叫端取消、核發期限已過、挑戰已到期，或首次比對前就用盡讀取時間，原因碼仍為 `probe_timeout`。上述情況下，候選版本都無法通過檢查。

A challenge `probe` object names the test peer, its /32 source, the destination sockets, and whether resolver DNS is included. The updater now issues it when its validated `probe_peer` configuration names a dedicated peer and team-controlled public sockets; otherwise it omits the object. D-064 is amended: the §13.9 exception is installed only while the node update lock is held by another process (`nodelock.TryAcquire` on `lock_path` returns busy) and a live challenge names this process and is `Same` as the challenge being answered. With a free lock, a requested installation is refused and the candidate tunnel check fails. Ordinary overlay monitoring continues independently. Lock errors other than contention do not authorize installation. Installation and the answer both use `trustedNow()`, require `issued_at < now < expires_at`, and refuse a missing anchor or clock anomaly. Installation additionally requires at least one second remaining and an issuance window no longer than `ProbeMaxSeconds` (300). `updatejournal.Snapshot` currently has no active transaction ID; when that API exposes one, the challenge `TxnID` must match it as well.

The initial `probe_issuance` write records the nonce, canonical JSON challenge digest (no destination list), issue time, original boot-relative monotonic deadline and `spent` flag together. Even a record from an older build without that flag prevents reuse. The next probe needs a different nonce and a later `issued_at`. Installation and measurement share a cutoff that reserves the shorter of five seconds and half the available window for removal. Sequential egress dials stop at the cutoff. After a failed installation or read-back, the agent restores the bare baseline before writing cleanup state. Later steps in the same process never reinstall it, even if writing the answer fails. `TimeoutCeilSeconds` is the remaining whole seconds at installation. Removal runs immediately when the probe returns, before the attestation; kernel elements expire by the original `ExpiresAt` if the process stalls or crashes.

A probe has at most `ProbeMaxDestinations` (4) destinations, none of which may overlap a member `AllowedV4`. `ProbeException.TimeoutCeilSeconds`, capped by the remaining kernel timeout already in `State`, stops a re-render from extending `@probe_v4` or `@probe_dst_v4` past the original `ExpiresAt` and past `ProbeMaxSeconds` (300).

Under a held update lock, both installation and removal use `ApplyBaselineModel`: the exception model has no member bindings, and removal re-applies the bare baseline. A previously serving node withdraws member forwarding before installation. The serving apply in `enforce()` still takes the update lock and reports `UPDATE_BUSY` as before. If the bare baseline cannot be restored, `baselineOK` becomes false. If saving the cleared state fails, `storageOK` becomes false. Either failure leaves forwarding off and the probe result is `probe_clear_failed`. A later successful clear or overlay poll cannot rescue this issuance. Checks are recomputed after enforcement changes baseline, meter or apply health and before attestation; a missing baseline fails both `internet_only` and `tunnel_probe`.

A member peer, a source that is not a /32, and any source or destination colliding with a current member binding or node address are refused, including node admin ports. Overlay source ranges (private or CGNAT) are expected and are not destination-filtered. Destination sockets are checked against `enforce.SpecDeniedV4()` and must be exact /32 TCP or UDP sockets. If `resolver_dns` is set, the model includes the resolvers from the desired document; DNS rule ordering belongs to `node/enforce`. The watchdog still calls `ApplyBaseline`, which carries no probe. `probe_up` and `probe_down` stay outside member usage; member counter resets detected by the normal serving apply still open the meter epoch and record the discontinuity.

The heartbeat file is line-oriented, version `v1`:

```text
v1
boot_id <uuid>
mono_ns <CLOCK_MONOTONIC>
wall_unix_ns <unix nano>
policy_expires_mono_ns <monotonic deadline, or 0 when not serving>
baseline_ok 0|1
serving 0|1
generation <uint>
reason <token or ->
```

`mono_ns` is `CLOCK_MONOTONIC`, shared by the agent and the watchdog. `time.Since` is process-local and is not used for this comparison.

## Watchdog (§16.3)

`check` reads the heartbeat and explains the decision the watchdog would
make. It takes no lock and changes nothing. `once` performs one pass and
describes the result. A failed start or pass names the file or step and
reason. `run` logs `watchdog pass failed` once per step and failure kind
and `watchdog pass recovered` on recovery.

The watchdog reads the heartbeat, the monotonic clock, and whether table `inet fvpn` exists. It applies `enforce.ApplyBaseline` when the heartbeat is missing, older than `watchdog_stale_seconds` (default 30; a non-positive value selects 30, and a non-positive `watchdog_interval_seconds` selects a third of it, at least 1; after those defaults, a value above `(1<<63-1)/int64(time.Second)` fails load with `watchdog: watchdog_stale_seconds is out of range` or `watchdog: watchdog_interval_seconds is out of range`), from another boot, or when the baseline is gone or the policy deadline has passed. A healthy reading does not render serving rules and does not restart a kernel timeout. Its own restart therefore does not restart a deadline. If both processes die, nft element timeouts still expire members. The watchdog takes the shared node lock before reading the heartbeat and kernel baseline, skips a busy lock, and re-evaluates a baseline decision immediately before writing. It samples the clock after reading the heartbeat to avoid treating a concurrently refreshed heartbeat as time travel. Presence reads are bounded. Every baseline decision, canceled decision and write logs its cause and sampled heartbeat/deadline; the agent also records baseline and heartbeat events in its TEST ONLY producer trace. It does not read `health-challenge.json` and it does not answer one. During `checking` the updater starts the candidate agent, and that process answers from boot and from its step loop. The watchdog is not required for the answer.

## Usage ledger

The agent opens `node/internal/usagestore`, `node/internal/meter` and `node/internal/usageupload` after it knows the node id. The database is `state_dir/usage.db`. The uploader uses the control client's usage class, so it has the same client certificate and the same TLS settings (TLS 1.2 minimum). Its concurrency budget stays separate from the lease budget (§14.6, §14.7). No second TLS stack is constructed.

2026-10-31 — D-118 is active: after verified same-node re-enrollment, `Engine.ensureUsage` retains the previous incarnation's surviving ledger and uploads its unacknowledged stream first using the current certificate. Original events and hashes are preserved; ACKs belong to the original stream, and the new incarnation starts at sequence 1. Retained recovery gaps are reported with that hand-off, never re-fetched, with idempotent retries until ACK; ranges with no pending event remain local under revision 14. See [the activation evidence and retained-gap semantics](usage-upload.md#re-enrollment-hand-off-d-105). The meter remains pinned to 10 seconds; raise central `sampling_interval_bound_seconds` first before increasing the meter interval. Real ENR-05 reinstall and arm64 evidence remain with usage AT follow-up 5 and enrollment follow-up 8.

Sampling starts only after a successful serving Apply or fully verified restart adoption. `meter.New` may reconcile an open epoch when the ledger is opened; the 10 second sample loop waits for one of those serving paths. Counters are `u_<device>` and `d_<device>` on table `inet fvpn`. DNS counters are not usage.

`Barrier.Health` is the meter's health. Reason `meter_path_invalid` (and a `netbird_backend` other than `kernel`) is `METER_PATH_INVALID`. A full usage outbox (`outbox_age`, `outbox_bytes`, `archive_bytes`) blocks forwarding as `outbox_full`, the same reason as the observation outbox cap of 32, which remains its own gate. `persist_failed` stops forwarding as `meter_storage_failed` and is reported as `STORE_UNAVAILABLE` with message `persist_failed`. `disk_space` stops forwarding as `disk_low` and is reported as `DISK_SPACE_LOW` with message `disk_space`. The disk floor (`MinFreeBytes`) is still 待實測 and stays 0 until an operator sets it inside the store options; this configuration file does not carry it.

Stop and hand-off (§13.6 step 8) are `Barrier`, then the fail-closed baseline, then `FinalSample`. That sequence runs when forwarding is withdrawn (a failed gate, a failed apply, a revoked identity or an updater barrier). An ordinary process stop may instead verify the still-valid serving state under the node lock, checkpoint its last usage delta and retain the open meter epoch. Kernel counters then account for traffic across the process gap, and a qualifying successor resumes that epoch. Failure to qualify takes the full withdrawal sequence. A successful apply after that calls `ResumeSampling` (step 11). A clean close reason `final_sample` makes the next epoch `after_final_sample`, which checkpoints the counters as they are and does not recount them. `ErrNoEpoch` and a short wall-clock hold are not warnings.

After every serving apply, and on every sample, the agent holds the current nft `State` and calls `enforce.DetectMeterResets`. The meter package itself only compares counter values (`DetectResets`). A table, forward chain, or generation marker cleared outside the agent is reported as `METER_EPOCH_CHANGE` (report-only, not an HTTP status) when a usage counter was live. The agent then opens one epoch through the meter's existing sample switch, records a `counter_discontinuity` gap, and the serving apply installs the ruleset again. A counter that is zero in both snapshots is idle and does not open an epoch. The agent's own baseline, including the final sample, is not an external reset. A value drop the meter can already see is still `METER_EPOCH_CHANGE`, once per incident, and is not nudged a second time.

Current-incarnation ledger-epoch restore is `usageupload.Restore`: `GET /api/v1/agent/usage-checkpoint`, then `ApplyCheckpoint`, which verifies the `recovery` signature with the node trust store. The agent calls it at startup and whenever `NeedsRestore` is set, and the uploader reads the checkpoint again after five idle minutes with no upload and no checkpoint request, so a node with nothing to send still adopts a new ledger epoch after a restore. A lower watermark is accepted only for a verified new epoch. The agent does not check the signature itself. A failed restore does not by itself block forwarding. Upload continues while member forwarding is stopped.

## Interfaces for the updater

Updater:

- Lock: `node/internal/nodelock`, default `/var/lib/vpn-node/update.lock`. `Acquire` returns `ErrBusy` and does not wait forever.
- Latch: `forwarding.blocked` in the journal directory. `agent.ForwardingBlocked(journalDir)` is true while the file exists.
- Recovery uses `updater_recover recover -agent -config updater_config` (an empty command skips it). The agent defers the check while the update lock is held. It waits up to 250 ms on the first pass and polls the child on later steps. Exit 0 clears this block. Exits 1 and 2 keep members blocked. On exit 3 (busy) or 4 (open transaction), the agent keeps forwarding off, supplies meter and health evidence and retries. On 4 it also requests `systemctl --no-block start fvpn-updater.service` at most once a minute. If an older updater rejects `-agent` with exit 64, the agent runs its linked updater’s locked check. If systemd refuses the start request, the agent logs one warning. The updater timer can still trigger recovery, and forwarding stays blocked until an independent updater finishes it.
- Desired state: read the verified envelope at `desired_state_path` (default `/var/lib/vpn-node/state/desired-state.json`). The agent is the only writer, and only after verification.
- Health: the candidate agent writes `health-attest.json` for a live `health-challenge.json` in the journal directory (D-053). See Health attestation above. The file does not open the updater's gate. Stock updater checks still do not observe isolation or the tunnel on their own.

## Configuration

| Field | Required | Meaning |
|---|---|---|
| `control_url`, `server_ca_file`, `trust_bundle` | yes | Control origin, pinned CA, node trust bundle |
| `agent_release` | yes | Pinned version. `latest` is rejected |
| `datapath` | yes | `member_ingress` and `uplink` match `^fv[a-z0-9_-]{1,13}$` and differ. `snat` is IPv4 |
| `host_reserve_bps` | yes | Host rate reserve in bit/s. Missing or zero exits 64. Production value is 待實測 and is set by the operator |
| `netbird_backend` | yes for forwarding | `kernel`, `userspace` or `unknown`. Only `kernel` may forward |
| `netbird_status_file` | no | Lab seam. A NetBird `status --json` document read instead of the CLI. Empty runs `netbird status --json` |
| `egress_probe_target` | no | `host:port` for the data-path probe when desired state has no signed `egress_probe`. Empty skips that leg |
| `dns.resolvers[]` | no | Host-local AdGuard targets, at most 8. Each has `admin_url` (`http` or `https`, IP literal, explicit port, no user, query, or path) and `dns_addr` (`host:port` of the DNS listener). `dns.New` requires both. Loopback is allowed. A link-local or private address is allowed only when it is assigned on a host interface. Optional `id` is a short token. Optional `credentials_file` is the absolute path of this resolver's own admin pair, under the same file rules as `dns.resolver_credentials_file`; several resolvers may name one file. An agent built before #547 rejects this field as unknown |
| `dns.resolver_credentials_file` | when a resolver has no `credentials_file` | Absolute path of a root-owned mode `0600` JSON file `{"username","password"}`, the pair for every resolver that does not name its own `credentials_file`. Every credentials file the loaded configuration names is read at process start and again on `SIGHUP` during `run`; `SIGHUP` does not reload `agent.json`. A wrong mode or owner refuses the check with a fixed detail and does not log the secret or the URL |
| `state_dir`, `identity_dir`, `journal_dir`, `lock_path`, `heartbeat_path` | no | Defaults under `/var/lib/vpn-node` and `/run/vpn-node`. Usage ledger is `state_dir/usage.db`. `journal_dir` is the directory for the latch and the health files |
| `updater_journal` | no | Updater journal database file. Default `/var/lib/vpn-node/update-journal/journal.db`. A missing file is no update state. The agent does not create it |
| `release_id` | no | Local release UUID. Empty blocks forwarding as an unknown release |
| `test_mode`, `test_exempt_v4` | no | Exempt prefixes apply only when `test_mode` is true |
| `renew_lead_seconds`, `heartbeat_seconds`, `poll_seconds`, `observation_seconds`, `watchdog_stale_seconds` | no | Zero selects the defaults in §16.3 and §16.5 (a negative value too). `Start` rejects a value whose magnitude is above `(1<<63-1)/int64(time.Second)` with `agent: <field> is out of range` |

## Config example

```json
{
  "state_dir": "/var/lib/vpn-node/state",
  "identity_dir": "/var/lib/vpn-node/identity",
  "journal_dir": "/var/lib/vpn-node/update-journal",
  "updater_journal": "/var/lib/vpn-node/update-journal/journal.db",
  "lock_path": "/var/lib/vpn-node/update.lock",
  "control_url": "https://control.example.invalid",
  "server_ca_file": "/etc/vpn-node/ca.pem",
  "trust_bundle": "/etc/vpn-node/trust.json",
  "heartbeat_path": "/run/vpn-node/heartbeat",
  "datapath": {"member_ingress": "fv-fh", "uplink": "fv-ih", "snat": "192.0.2.37"},
  "agent_release": "0.0.0-test",
  "release_id": "019a0000-0000-7000-8000-0000000000c1",
  "netbird_backend": "kernel",
  "host_reserve_bps": 1000000,
  "updater_recover": "/opt/vpn-node/current/fvpn-updater",
  "updater_config": "/etc/vpn-node/updater.json",
  "dns": {
    "resolvers": [
      {"id": "local", "admin_url": "http://127.0.0.1:8080", "dns_addr": "127.0.0.1:53"}
    ],
    "resolver_credentials_file": "/etc/vpn-node/resolver-credentials.json"
  }
}
```

`agent_release` must be a pinned version. `latest` is rejected. Prices and fair-use thresholds are not in this file. `host_reserve_bps` is required and must be greater than zero. The number in the example is not a measured reserve. The production value is 待實測 and must be set by the operator. The only TEST ONLY value lives in the lab configuration.

`dns` is optional. Leave it out and a referenced resolver document still fails closed: outcome `not_run`, `DEPENDENCY_UNAVAILABLE`, detail "Resolver policy did not run.", and no AdGuard client. When `dns` is present, `resolvers` is required, and `resolver_credentials_file` is required when at least one resolver does not set its own `credentials_file`. A resolver with `credentials_file` uses that pair; the others use the shared file. An agent built before #547 rejects an `agent.json` whose resolver sets `credentials_file`, so upgrade the agent first. Credentials are never inline in `agent.json`. `fvpn-agent run` re-reads every credentials file the loaded configuration names on `SIGHUP` and does not stop; changing `dns.resolvers[]` or a path still needs a restart. A credential file must be regular mode `0600`, owned by uid/gid `0:0`, with exactly one hard link. The device and inode from `Lstat` and the opened file's `Stat` must match; a replacement or symlink is refused. The next referenced document then fails `dns_policy` with `FORBIDDEN` and the detail "Resolver credentials are not usable." A desired state that does not name a document does not fail `dns_policy` for that file. `fvpn-agent step` and `enroll` load the files once at start. `fvpn-node-install install --dns-config <file>` writes `dns` and restarts the agent when it changes (#574); installer re-runs without the flag keep it ([installer re-runs](install.md#re-run-63-at07)).

Resolver apply evidence is bound to the signed reference's digest and decimal generation. The hash is compared without case and with surrounding whitespace removed; generation is compared as a decimal string, never through a floating-point number. The applied record stores the verified applier digest.

| Resolver evidence | Outcome | `dns_policy` / error |
|---|---|---|
| Verified read-back, matching digest and generation | `applied` | `passed` |
| Applier digest differs from the signed reference | `failed` | `failed` / `VALIDATION_FAILED` |
| Applier generation differs from the signed reference | `failed` | `failed` / `VALIDATION_FAILED` |
| Applier unavailable or no verified read-back | `not_run` | `failed` / `DEPENDENCY_UNAVAILABLE` |
| Rollback did not restore every resolver | `partial` | `failed` / `ROLLBACK_FAILED` |
| Other apply error | `failed` | `failed` / `VALIDATION_FAILED` |

## Decisions

- Trusted time is `CLOCK_MONOTONIC` plus the signed server time captured when the lease request is sent. `CLOCK_BOOTTIME` is not used.
- A qualifying same-boot restart adopts verified live rules under the original stored lease without an intermediate baseline. Failed adoption closes forwarding until a qualifying lease response. The same `lease_id` does not reset `mono_sent`; after reboot, only a strictly newer `issued_at` can enable forwarding.
- A 304 skips desired-state acceptance only. The step still renews a due lease and still enforces.
- Capacity null and a non-kernel NetBird backend block forwarding. A non-empty `serving_release_ids` that omits this release blocks forwarding. An empty list passes.
- Baseline safety does not require the node to be serving. An unpublished generation is acknowledged after the fail-closed baseline is installed.
- `data_health` `unknown` means the probe has not run yet. Forwarding stays off until `tunnel_probe` is `passed`. `degraded` with a passed check does not, by itself, block forwarding.
- Lab exempt prefixes require `test_mode`. The probe still runs when `test_mode` is true.
- A bootstrap secret lost after HTTP 200 and before the 0600 write is unrecoverable.
- `ISOLATION_BASELINE_MISSING` and `METER_EPOCH_CHANGE` are report-only observation codes. `HEALTH_CHECK_FAILED` is not used as their stand-in.
- `host_reserve_bps` missing or zero exits 64 before the kernel or the network. A zero that still reaches `Decide` fails closed and is not replaced.
- Usage caps do not reuse `METER_PATH_INVALID`. A clean hand-off does not recount admission bytes.
- A health attestation reports the checks this process just ran. It does not open member forwarding, does not change publication intent, and is ignored when the challenge names another release, boot, incarnation, or node. The watchdog does not answer it. Nothing is written until a verified desired document is in force. A transport error before that document is not an answer. A challenge that names a §13.9 test peer installs that exception only for the probe, then removes it.
- `dns_policy` passes only after this process has applied the named resolver document (same id and digest). A revoked skip does not call Apply again and does not report that check passed.
- Resolver admin URLs and the DNS listen address are host-local. The credential file is root-owned mode `0600` and is loaded at start and on `SIGHUP`. The URL and the password are not written to logs, observations, or check detail.
- Contract revision 11 adopted. A provisional lease (D-067, D-071) reports `ErrorCode` `AWAITING_MEMBER_GRANTS`.
- SECOPS-19: observation usage block populated. The report reads the open usage store at build time; a missing store or a failed read keeps the zero shape and adds no error, and a timed-out read reuses the last good status.

## 待實測

- Suspend versus `CLOCK_MONOTONIC` versus nft timeout jiffies. The lab does not step the clock (`date -s` is not isolated in this container).
- Filesystem flush order beyond `synchronous=FULL` and a directory fsync.
- Real arm64 hardware. CI cross-compiles `GOARCH=arm64` only.
- The registered probe timeout, retry count, and stable window are still 待實測. The ordinary probe runs once per step with a 2 second limit. The §13.9 exception is single-use per issued challenge.
- The production host rate reserve (`host_reserve_bps`). It is 待實測 and must be set by the operator. The agent no longer substitutes a stand-in.

### Follow-up 23 timing evidence (2026-10-31)

The engine now wakes at its retained monotonic policy deadline and checks expiry both before and after a live serving read. A read that straddles expiry cannot refresh a serving heartbeat. A failed lease renewal before that deadline retains the valid lease; failure at or after expiry cannot reopen forwarding.

ISO-F6-03 remains open: both `node/agent/decide.go` and `node/enforce/deadline.go` floor remaining member allowances to whole seconds. A 1.9-second allowance renders a one-second kernel element; the agent omits a binding with 0.9 seconds remaining. Rounding up would weaken the independent kernel bound and is not a fix. The enforcement owner must supply a precise elapsed-time expiry contract, accounting for render/install latency, before the agent can remove its whole-second cap. `TestISOF603_WholeSecondRendererLimit` and the foreground live lab explicitly reproduce this gap; a passing diagnostic test is not an AT13 continuity pass.

The live lab also exercises D-100 by replacing a member-link IPv6 address out of band, observing two same-generation non-serving holds, then publishing generation 3 and verifying recapture and serving. Its expiry diagnostic sends a member UDP frame every 100 ms, recording ingress, egress, and the deadline with one `CLOCK_MONOTONIC` clock. It reports the last positive and first dropped send. These are mechanism measurements; the assembled-stack ISO-F6-03 acceptance result still belongs to isolation follow-up 7.

`TestD088_RealHTTPWireFreezeConsumer` uses `nodestest` dependencies, real enrollment and clone-conflict transactions, the production `httpwire` handlers, and mutually authenticated TLS. It proves that the real live acceptance flag drives withdrawal, durable latching, a non-serving heartbeat before immediate renewal without a generation ACK, and a corrected observation. Report-ID and idempotency-key replays retain the flag; a replacement incarnation does not inherit it.
