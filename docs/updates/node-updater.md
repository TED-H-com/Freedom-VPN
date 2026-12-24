# Node updater

`fvpn-updater` (`node/updater/cmd/fvpn-updater`) applies one node's authorized update. It downloads a signed release, checks it, and switches through the update journal. A crash resumes from the last durable stage. Member forwarding stays off while a transaction is applying or checking, and stays off after `recovery_required` (§13.5, §13.9).

The updater never executes a file from a manifest. It never changes `publication_intent`. It never deletes identity or the usage outbox to make space (§13.7). A local result stays in the outbox until the center accepts it. Local success is not acceptance (§13.6 step 13).

The central fleet orchestration, the agent process and the installer are separate. The updater talks to them through the interfaces in `node/updater/interfaces.go`.

## Commands

```text
fvpn-updater run     -config updater.json
fvpn-updater recover -config updater.json
fvpn-updater recover -boot -config updater.json
fvpn-updater recover -agent -config updater.json
fvpn-updater flush   -config updater.json
fvpn-updater status  -config updater.json
fvpn-updater status  -journal /var/lib/vpn-node/update-journal/journal.db
fvpn-updater status  -text -journal /var/lib/vpn-node/update-journal/journal.db
fvpn-updater apply   -config updater.json -pending /var/lib/vpn-node/update-staging/pending-release.json
fvpn-updater seed --config updater.json --manifest retained.manifest.json --tree /opt/vpn-node/releases/<release_id>
fvpn-updater version
```

Use plain `recover` for independent recovery. The boot unit uses `recover -boot`
with systemd’s `NOTIFY_SOCKET`. It releases ordered startup with `READY=1`
after journal reconciliation and any required forwarding block. Its 20-minute
budget includes verification and rollback after that signal. The agent uses
`recover -agent` to check for an active transaction under the same update lock.
It leaves a switch or rollback to an independent updater. The two flags are
mutually exclusive.

If the updater cannot signal readiness before an ordered start, the open
transaction remains for the regular updater to recover. Each updater start
or stop command has a 90-second limit. The agent allows 5 seconds for its
nonblocking request to start the independent updater.

| Exit | Meaning |
|---|---|
| 0 | The command completed without an operation error; `apply` never uses 0 for a sealed failed job. This is not permission to forward member traffic. `help` and `version` also exit 0. `status` exits 0 when it reads successfully, including when the snapshot says recovery is required. `seed` exits 0 only after verifying and recording (or re-verifying) the baseline; it makes no serving or health claim. |
| 2 | Only `ErrMembersBlocked`. Members must stay blocked. |
| 3 | `ExitBusy` (D-155): an `OpError` with `Code == UPDATE_BUSY` and detail exactly `lock`, including a wrapped error. Recovery has not completed; defer and retry after the live holder releases `update.lock`. Exit 2 takes precedence if the error also matches `ErrMembersBlocked`. |
| 4 | `ExitAgentPending`. `recover -agent` acquired the lock and found an open transaction. Only this command returns 4. |
| 1 | Any other failure, including a config that does not load and `flush` without `result_url`. |
| 64 | Usage, an unknown command, a bad flag, or missing required flags. `seed -h` and `seed --help` print seed-specific flag help and exit 64. |

Exit 2 keeps members blocked. With `recover -agent`, exit 3 means the lock is busy and exit 4 means an open transaction needs an independent updater. In both cases the agent blocks forwarding, supplies meter and health evidence and retries. On exit 4 it also requests a nonblocking start of `fvpn-updater.service` at most once a minute. If an older parser rejects `-agent` with exit 64, the agent uses its built-in locked check.

結束碼 2 表示會員流量轉送仍受封鎖。執行 `recover -agent` 時，結束碼 3 表示更新鎖正在使用中，4 表示有尚未完成的交易，須由獨立的更新程式處理。這兩種情況下，代理程式都會繼續封鎖轉送、提供計量與健康驗證資料並重試。收到結束碼 4 時，代理程式還會要求啟動 `fvpn-updater.service`，每分鐘最多一次，送出要求後不會等待服務執行完畢。若舊版更新程式不支援 `-agent` 而傳回 64，代理程式會改用內建的檢查程序，取得更新鎖後再核對日誌。

If the service manager refuses the agent's request, member forwarding remains blocked until an independent updater completes recovery.

若服務管理員拒絕代理程式的啟動要求，會員流量轉送會持續受封鎖，直到獨立的更新程式完成復原。

Acquisition timing does not change these exit meanings. Revised D-158 gives
`run`, `seed`, `apply` and standalone `flush` a **10-second live-contention
budget**, polling every 20 ms. A live holder beyond that budget still produces
exit 3 and the exact error line below. `recover` and standalone library `Retain`
keep five attempts 20 ms apart (80 ms of retry delays). Stale-holder diagnostics
on the four budgeted commands exit 1 after five consecutive stale answers
20 ms apart, with the final stale detail. A live answer resets the stale count;
empty or unreadable metadata retains the conservative live-busy classification.
See [follow-up 26](node-followup26-2026-11-04.md) for the clarified D-158
diagnosis and proofs; [follow-up 25](node-followup25-2026-11-04.md) records the
original contention policy.

`run` holds the node lock, calls `recover`, applies an installer pending release when that file exists, then takes the current desired state. `apply` holds the same lock, calls `recover`, and applies the `-pending` file. It does not also read desired state. `flush` posts pending results and does not start an update. `flush` requires `result_url`. `Run`, `ApplyPending`, `Seed`, `Recover`, `Flush` and `Retain` take the node lock at entry, before they supersede an older job, claim, download or install.

D-155 orders lock acquisition before layout setup and opening or migrating `journal.db` in `Run`, `Recover`, `ApplyPending`, `Seed` and `Flush`. `Retain` checks the lock before pruning an attached journal or returning with no journal; it never opens one. The lock library may create the lock's parent directory and open the lock file before attempting `flock`. Argument/configuration validation and `ApplyPending`'s absolute-path resolution also precede the lock; none opens the journal. Nested calls on the same engine keep the existing holder (`Run`'s inner `Recover`, `Flush` during seal, and `Retain`). Read-only `status` takes no update lock and keeps reading the existing journal during contention; a missing journal remains an error and is not created.

D-158's `updateLockWaitBudget` is a bounded contention policy, not a promise
that a holder releases. The live budget uses monotonic elapsed time; context
cancellation ends the retry wait. Individual filesystem operations and
scheduling can add elapsed time. Five consecutive stale answers end the wait
with exit 1 after four 20 ms retry delays, even if live answers preceded them.
Every live answer resets that count and is governed by the 10 s budget from
the first attempt: it cannot end the command with exit 3 before that budget,
and the first live answer at or past the deadline returns exit 3. Stale answers
may extend the wait to nominally about 100 ms past the deadline. Nested calls
reuse the outer lock without waiting. The common lock library and its agent,
watchdog and installer consumers are unchanged.

For the four budgeted commands, a first acquisition that misses on `ErrBusy`
produces exactly one JSON slog record on the CLI's existing stderr stream when
acquisition ends:
`msg="update lock wait"`, `command`, `waited_ms`, `acquired`, and `budget_ms=10000`.
It measures acquisition only, before journal open or command work, including
when cancellation ends the wait. A successful first attempt, a non-busy first
error, or cancellation before any attempt emits no wait record; existing
uncontended logs and error lines are unchanged. `recover` and `Retain` gain no
wait record. Devstack must retain each `updater.out` before the next invocation
overwrites it.

| Command | Can return live-holder `UPDATE_BUSY: lock`? | Exit before D-155 | Exit after D-155 |
|---|---|---|---|
| `run` | Yes, through `Run` | 1 | 3 |
| `recover` | Yes, through `Recover`, `RecoverBoot` or `RecoverAgent` | 1 | 3 |
| `apply` | Yes, through `ApplyPending` with valid arguments | 1 | 3 |
| `seed` | Yes, through `Seed` with valid arguments | 1 | 3 |
| `flush` | Yes, through `Flush` with a configured result sink | 1 | 3 |
| `status` | No; uses a read-only snapshot without the update lock | 0 on a successful read, 1 on failure | Unchanged |

The stale-holder details `lock boot id`, `lock pid`, `lock process` and `lock start time` remain exit 1. Usage errors remain 64 (D-034g). Stderr formatting is unchanged: live contention prints `fvpn-updater: updater: UPDATE_BUSY: lock`. Both D-155 halves merged in #446 and #454. F30-01 stays open: devstack 34's `update-good` exited 3 before candidate start, so its passing `lease-expiry` row does not prove candidate recovery. Closure requires an acceptance run that reaches the candidate and passes. See [follow-up 24](node-followup24-2026-11-03.md) for the existing proofs and consumer audit, and [follow-up 25](node-followup25-2026-11-04.md) for the contention diagnosis.

The config file holds paths and ids. It does not hold the release private key. `allow_loopback` is TEST ONLY and must stay false on a node. `allowed_artifact_origins` is a list of `scheme://host[:port]` origins (D-046). An artifact, manifest or `result_url` whose origin matches an entry is exempt from the private and CGNAT address guard for that origin only, and the dial is pinned to the first address that host resolved to. Link-local, multicast, unspecified and metadata names stay refused. The default is empty, so the guard stands. `allow_loopback` does not allow private addresses. A compose dev stack sets the release and result origins explicitly. An entry has no user, path, query or fragment. An entry matches a URL when the scheme, host and effective port are equal. The effective port of a URL or entry without an explicit port is the scheme default: 443 for https and 80 for http. Stock health checks (`NodeChecks`) compare the release tree, the identity directory, and an immutable record of the pointers and the state-schema marker. They do not hash the mutable state directory. Isolation, DNS and the tunnel probe come from a challenge-bound attestation written by the candidate agent (D-053, §13.9). Without a valid attestation those three checks fail. A config field, an environment variable or a file that was already in the journal cannot mark them passed. The file contract is [`node-health-attestation.md`](node-health-attestation.md). An empty stop or start command fails closed. The updater does not guess systemd. `Config.Engine` installs a migrator that refuses a schema change, so a release that needs one fails before services stop when no real migrator was supplied.

With `allow_loopback` enabled, `fvpn-updater` prints this line once on standard error when `run`, `recover`, `flush`, `apply` or `seed` loads the configuration. The `status` command prints no notice.

`TEST ONLY. allow_loopback requires a separate lab journal, release tree and trust directory.`

The forwarding latch is `forwarding.blocked` in the journal directory. The agent must not enable member forwarding while that file exists or while `BlocksForwarding` is true. The nftables gate itself belongs to the agent.

## FileGate / FileMeter handshake — 2026-10-31 (follow-up 17, D-125)

Acceptance update: [follow-up 18, 2026-10-31](node-followup18-2026-10-31.md)
consumes devstack 19's serving rerun and updates 10's 23/23 installer extension.
It records the measured 0 success / 1 sealed-failure apply / 2 blocked-recovery
exits, the remaining live gaps, and the reporting fields installer 7 must render.
The follow-up 17 hand-off expectations below are retained as history.

The updater accepts a checkpoint only when its `barrier_id` is a valid UUID
and **byte-equal** to the persisted `meter-wait-<txn>.identity` for the current
block. UUID spelling is opaque: equivalent parsed UUIDs, case folding, UUID
ordering, mtime, inode replacement or larger watermarks cannot establish this
match. The [agent-core 26 hand-off](../node/followup26-updater-2026-10-31.md)
defines publication after verified member withdrawal and durable finalization
for that exact identity. It repeats that work for each new identity, even when
a quiet epoch and its watermarks are unchanged. The control channel stays up.

A legacy four-member checkpoint (`closed_meter_epoch_id`,
`last_durable_event_seq`, `central_acked_through`, empty `new_meter_epoch_id`)
is uncorrelated and cannot authorize an update, even when freshly published.
`barrier_id` is local evidence, not a new receipt or HTTP contract field. It
attests neither to candidate health nor to central acceptance or permission
to forward. Successful apply carries the genuine closed epoch and watermarks
into its existing usage receipt, with the updater's journaled new-epoch note.

History, 2026-10-31: follow-up 16 / PR #310 implemented the bounded wait and
fail-closed safeguards while the [agent-core 24 format](../node/followup24-updater-2026-10-31.md)
lacked correlation. Its full freshness handshake was **not complete**, and
fresh/late success was deferred. Agent-core 26 / PR #320 and this follow-up
complete that local protocol and its component success tests. Live acceptance
still requires the consuming runs below.

The updater's `meter_checkpoint_wait_ms` config knob defaults to **30000 ms**
when omitted or zero. Explicit values are integers from 1 through 300000 ms;
negative or larger values fail configuration load. The default is 待實測, not a
measured guarantee. For example, `"meter_checkpoint_wait_ms": 15000` selects
15 seconds. `Config.Engine` passes the value to `FileMeter.Wait`; the poll
interval is 100 ms. The earlier caller deadline, when present, also bounds the
wait. No service stop, start, switch or new epoch occurs on handshake failure.

Before publishing the latch, the updater atomically writes and fsyncs a private
`meter-wait-<txn>` note in its journal directory with its boot ID, start, deadline
and opaque latch identity. The agent echoes this identity only after its barrier
completes. `FileGate.Block` preserves an existing identity; `Unblock` removes
the latch and fsyncs the parent. A later block has another identity. Missing, replaced or unreadable
latches discard the pending sample, including an unblock/reblock between polls.
The updater checks the latch before and after each checkpoint read.

There is **one decision per checkpoint read**: the bytes from one bounded,
regular-file descriptor form one snapshot. The bounded freshness wait may
re-read the file; it never treats an earlier read as permission for a later
sample. Symlinks, FIFOs, devices, oversized files, malformed/unknown fields,
missing watermarks, a nil closed epoch, a nonempty new epoch and ACK above the
durable sequence are refused. Deadline checks surround each read as well.
The standalone `FileMeter.FinalSample` remains a legacy decoder without a
persisted identity and refuses the correlated format. Engine uses the same
single-read decoder with its validated wait identity; calling the standalone
method cannot substitute for the journaled handshake. The updater never writes
or deletes the agent's checkpoint, never fabricates sequence numbers and never repairs meter state.

| Failure | Sealed receipt and local diagnostic |
|---|---|
| No readable valid checkpoint by the original deadline | `failed`, `final_sample`, `CHECKPOINT_FAILED`; `meter_checkpoint_timeout` |
| Missing, malformed or foreign `barrier_id` on an otherwise valid snapshot | `failed`, `final_sample`, `CHECKPOINT_FAILED`; `meter_checkpoint_uncorrelated` |
| Latch withdrawn or replaced before sampling completes | `failed`, `final_sample`, `STATE_CONFLICT`; `meter_barrier_withdrawn` |
| Missing/corrupt wait note, changed boot or backward clock before the recorded start | `failed`, `final_sample`, `CHECKPOINT_FAILED`; `meter_wait_invalid` |

Diagnostics are fixed strings in the existing journal error/event fields. The
wire receipt uses only existing contract codes, has `usage_checkpoint: null`
and reports forwarding disabled; `STATE_CONFLICT` at `final_sample` identifies
the discarded withdrawal. Current/last-good and the baseline service are
retained without restart. The local transaction finishes as nondestructive
`rolled_back`, with job/result outcome `failed` and the durable gate blocked.
Both initial `apply` and replay of this sealed pre-stop failure exit 1 with
`outcome=failed` and the error code on stderr; `recover` of the blocked failure
exits 2. Destructive recovery-required failures retain exit 2. Neither recovery
nor a checkpoint arriving after the deadline reopens the sealed job or changes
its receipt bytes.

Recovery at `prepared`/`blocked` retains the original deadline and rereads the
current latch and checkpoint. It never republishes a missing handshake latch
to hide withdrawal. A crash after writing the note but before publishing the
latch conservatively fails. A missing legacy note or changed boot fails closed.
A recovered `final_sampled` transaction is checked again before stop; a legacy
checkpoint without handshake evidence is discarded from the failure receipt.
For the same identity, an agent restart repeats withdrawal/finalization and
republishes the original bytes; the updater rereads them under the original
boot/deadline and makes the same decision without duplicating accounting.
Another host boot fails even if the checkpoint identity matches. On withdrawal,
the agent invalidates checkpoint evidence before forwarding can resume; the
updater discards any checkpoint arriving after that withdrawal. Terminal cleanup
removes the local wait note, leaving the sealed journal and outbox intact.

The D-125 component tests use the real `usagestore.MeterCheckpoint`, real
meter/store finalization after the block, and file fsync/atomic rename/directory
fsync. Fresh and late-within-bound checkpoints reach successful apply receipts;
after-bound, foreign/malformed/legacy, withdrawal and changed-boot cases fail
closed. Restart at `blocked` and `final_sampled`, identical republication and
one-event accounting are covered. Kernel reads, service management and candidate
health remain test adapters; these tests do not close live upgrade acceptance.

### Serving-node rerun hand-off

Devstack 18's [serving run `09cb1198`](../e2e/runs/2026-10-31/followup18/09cb1198-435f-4609-9d0b-d53e6c1ed441/installer-journaled-upgrade.md)
used source `84b6a342`, which does not contain PR #307 (`4d9cf9b1`) or
PR #310 (`a25ace18`): both `git merge-base --is-ancestor <fix> 84b6a342`
checks exit 1. Its exit 0 with `failed/final_sample/rolled_back`, null health,
no checkpoint and no switch remains valid historical failure evidence.
`TestF903_Devstack18SealedServingFailureCLI` feeds a journal sealed in that
shape to apply/recover/status and proves exits 1/2/0, the failure diagnostic,
unchanged current, blocked gate and unchanged receipt bytes.

**Devstack 19 owns the serving-node rerun** on main containing #307, #310,
#320 and this follow-up. It must start from a genuinely serving node, prove
verified member withdrawal, obtain the matching durable correlated checkpoint
within the bound, then prove the candidate switch and all candidate health
checks before claiming success. Preserve failure attempts and genuine accounting
and status evidence. Installer 6 separately consumes this follow-up in its
journaled upgrade run, including post-upgrade seed/re-enrollment. Neither the
isolated quiescent candidate run nor these component tests replace those runs.

## Installer hand-off (D-080, D-089, D-110)

For a node predating v1.0.1, use the verified new installer for the [upgrade](../node/install.md#upgrade). Switching the current release alone cannot add the [boot protection units](../node/install.md#units). The installer keeps `/opt/vpn-node/fvpn-boot-watchdog` independent of `current` across rollback. If re-enrollment is pending and old boot files prevent activation, follow [`upgrade --repair-boot-only`](../node/install.md#repair-boot-protection-only). After `boot_repaired`, an accepted original identity can resume activation. Repair leaves the selected agent unchanged. If it cannot protect a pending identity move, preserve state and seek [operator recovery](../node/install-troubleshooting.md#re-enrollment-stopped). Resolve any [unmarked preview objects](../node/install.md#recover-preview-network-objects) separately.

Use a token for the same node record with `reenroll`. Before moving an identity, the installer verifies that the active agent protects `agent.db` during retirement. If verification fails, services and the token stay untouched. A proven conflict between the committed identity and retained usage stops activation before the `setup.key` wait. That token is spent. Check both records in control. With a compatible agent and a recorded token path hash, retry with a fresh token for the original node at the same `--token-file` path and enrollment address. A pending request blocks ordinary `remove`, `install`, release upgrades and `image-prepare`. If an older agent blocks a pending move, preserve all files and seek [operator recovery](../node/install-troubleshooting.md#re-enrollment-stopped).

請用同一筆節點紀錄的權杖執行 `reenroll`。移動身分前，安裝程式須確認目前的代理程式能在移動期間保護 `agent.db`。若無法確認，就不會停止服務或耗用權杖。若已寫入的身分與保留用量確屬不同節點，安裝程式會在等待 `setup.key` 前停止啟用。此時權杖已耗用，請在控制端核對兩筆紀錄。只有目前的代理程式相容且已記錄權杖路徑雜湊時，才能把原節點的新權杖放在原來的 `--token-file` 路徑，沿用原註冊位址重試。請求未完成時，系統會拒絕一般移除、`install`、版本升級與 `image-prepare`。若舊版代理程式使移動無法繼續，請保留所有檔案並洽[維運人員處理](../node/install-troubleshooting.md#排除安裝問題)。

Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again.

撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。

When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active.

復原預覽版本未完成的安裝時，由於當時的安裝程式只記錄停止要求，未記錄服務原本的執行狀態，因此可能會啟動原本已停止的服務。

Install and installer-staged upgrades retain the exact verified signed envelope (`Verified.Raw`) as mode 0600 under update-staging. After activation, `reenroll` clears its pending marker before seeding. If a central update left no retained manifest, the installer recovers the current signed envelope from the updater journal, checks its digest and restores the file. A seed failure returns `baseline_failed` with enrollment complete. Correct the problem and rerun `install` with the same signed release and archive.

中央更新完成後，重新註冊作業可從更新程式日誌取得目前版本的已簽署資訊清單。若後續建立基準失敗，註冊仍已完成，請修正所回報的問題，再使用相同的已簽署發行版本及封存檔重新執行 `install`。

After releasing `/var/lib/vpn-node/update.lock`, the installer probes `<current>/fvpn-updater seed --help`, then invokes:

```sh
/opt/vpn-node/current/fvpn-updater seed \
  --config /etc/vpn-node/updater.json \
  --manifest /var/lib/vpn-node/update-staging/<release_id>.manifest.json \
  --tree /opt/vpn-node/releases/<release_id>
```

`--tree` is the resolved current release directory. `seed` takes the shared `node/nodelock`, re-verifies the envelope with `packaging/release`, checks platform compatibility and revocations, and compares the entire installed tree with the signed artifact. The manifest authenticates an archive hash, not a per-file inventory (§13.3). Seed obtains `/var/lib/vpn-node/update-staging/<artifact-sha>.tar.zst` when present, or downloads the signed artifact URL using the existing URL guards and bounded retry policy. It verifies a private archive copy, uses the apply path's safe extractor, and compares hashes covering every file's bytes, paths, modes and directories. Missing files, extra entries, symlinks and changed content fail closed. Verification scratch is removed on normal return.

**Offline installation:** initial and same-release installs retain both the verified
envelope and `/var/lib/vpn-node/update-staging/<artifact-sha>.tar.zst` before
invoking seed. The installer copies the supplied archive through a private mode
0600 file, rechecks it against the signed manifest, then renames and syncs it
([install.go](../../packaging/installer/install.go),
[archive.go](../../packaging/installer/archive.go)). Upgrade also stages the
verified archive. With that cache present, seed verifies a private copy and the
whole installed tree without fetching the artifact; this describes seed's
offline capability, not offline enrollment.

**Missing or invalid retained archive:** [seed.go](../../node/updater/seed.go)
downloads the manifest's signed artifact URL only when the cache is absent,
using the URL guards, TLS trust, bounded retries and signed size/hash checks.
Updates 11's [uncached probe](../e2e/at/updates/artifact-origin.json) measured
this fallback with unchanged generated config; it added only a verified
`seeded_baseline`. If the origin is unreachable after retries, seed exits 1
with `updater: STORE_UNAVAILABLE: download` (an exhausted attempt timeout is
`updater: DOWNLOAD_TIMEOUT: attempt`). An existing cache that fails verification
does **not** fall back to downloading: wrong hash is
`updater: HASH_MISMATCH: staged artifact`, wrong size is
`updater: SIZE_MISMATCH: staged artifact`, and an unreadable/non-regular cache is
`updater: ARTIFACT_INVALID: staged artifact is unreadable`. These failures leave
the current pointer and existing baseline evidence intact. Restore the original
signed package. A matching `install` can reverify and repair the archive
before seed. It can also resume a failed first seed when the journal has
no update history and the release matches the install record and `current`.
See [the installer’s journal checks](../node/install.md#what-install-changes-63).
For an absent cache restore access and trust to the signed URL and rerun seed. Never substitute the live tree
or a locally computed hash for the signed artifact. No unverified download is
accepted, and a corrupt retained archive is never silently replaced by seed.
See the [follow-up 19 acceptance record](node-followup19-2026-10-31.md) for F11-02.

The verified release, current pointer, state-schema marker and baseline evidence commit in one SQLite transaction, with no schema migration. `status` exposes `seeded_baseline` for the current release: `release_id`, `manifest_sha256`, `tree_hash`, `boot_id`, `seeded_at`. A baseline is installation evidence; it does not assert health, create an update job/result, promote `last_good`, or change publication/forwarding authorization. Seed performs no switch, service restart or rollback.

Seed exit 0 means verified and recorded. The same canonical envelope and tree are re-verified on replay, preserving the original seed timestamp and boot id, with no second release or baseline row. An established journal with a different current release, manifest, tree or state schema is refused; open work is refused too. Exit 1 reports the reason and leaves existing journal evidence and the current pointer intact. Usage/unknown commands exit 64; `seed -h`/`--help` print `-manifest` and `-tree` help with exit 64. The installer recognizes an older unsupported updater only from exit 64 with `unknown command "seed"`; other probe/seed failures become installer exit 1 and check drift. Probe and seed exits/stderr are retained in `install/baseline.json` and `check --json`.

### Post-upgrade seed diagnosis — 2026-10-31

Devstack 18's [read-only diagnostic](../e2e/runs/2026-10-31/followup18/8a1124a1-8653-4f8c-bd1b-2eb3ae5c3179/post-upgrade-reenroll-diagnostic.md)
uses the resolved candidate tree and its matching retained manifest. Installer
`baseline.go` delegates verification to updater `seed`; it has no separate tree
hash algorithm. Seed and apply use `ExtractArchive` and `fsutil.TreeHash`: a
sorted relative-path inventory of regular-file bytes and permission bits plus
directory modes. The release-root entry itself is excluded. The `current`
symlink is resolved/validated but not hashed; the retained previous release and
state sidecars are outside this subtree. Directory enumeration order therefore
cannot explain the mismatch.

The source `a0089b8` predates #307. Its extractor used umask-filtered creation
modes without explicit chmod. Installer `main` sets umask 077, inherited by its
seed subprocess; the campaign calls updater `apply` directly. With apply 022
and seed 077, a 0644 file / 0755 subdirectory in the candidate becomes 0600 /
0700 in the privately extracted reference. The reverse caller masks also differ.
This is the concrete updater-side divergence reproduced by
`TestF902_SeedUpgradedTreeAcrossCallerUmasks`: it fails with the exact diagnostic
using `a0089b8`'s extractor and passes both directions with #307's explicit modes,
after a successful candidate switch with the previous release retained.

The captured run contains no per-entry mode inventory or direct apply umask,
so attribution of its individual mismatching entry remains an inference, not a
measurement. No additional installer `baseline.go` fix is established. The
existing F9-02 fix is retained; seed still rejects drift and never repairs a
live tree. Installer 6/devstack 19 must consume the fixed code in a fresh run
and retain an inventory if a mismatch persists.

Next, `fvpn-node-install upgrade` verifies a signed release, extracts it under releases, copies its archive into update-staging, retains `Verified.Raw` as mode 0600, and writes `pending-release.json` with a fresh per-invocation request UUID. It releases the shared lock and starts `fvpn-updater.service`. The updater's `run` consumes that record before desired state. The foreground equivalent is:

```sh
fvpn-updater apply --config /etc/vpn-node/updater.json \
  --pending /var/lib/vpn-node/update-staging/pending-release.json
```

`apply` reports a sealed `failed` job as nonzero with `outcome=failed` and its error code on stderr, including a failure sealed during recovery or replay. A new final-sample failure exits 1; recovery that still blocks forwarding retains exit 2. A healthy rollback remains the distinct `rolled_back` outcome. The meter checkpoint producer is an agent-core dependency; this exit correction does not manufacture a checkpoint.

Both apply paths take the lock, recover existing work, and use the journaled verify, switch, restart, health-check, rollback and result-outbox state machine (§13.5–§13.9). A live lock holder at the end of the wait gives `UPDATE_BUSY: lock` and exit 3. Stale-holder details give exit 1. The installer exits 3 on a busy lock. A missing default pending file is no work. An explicit missing `--pending` is an error, except when recovery just consumed it.

| Pending field | Treatment |
|---|---|
| `release_id` | Required nonzero UUID. |
| `manifest_sha256` | Required SHA-256 of the canonical signed manifest envelope. |
| `artifact_path` | Required regular archive file; symlinks are refused. |
| `tree_path` | Informational extracted tree; apply extracts again from a verified private archive copy. |
| `updater_command` | Informational; never executed. |
| `manifest_path` | Merged writer's retained signed envelope; a bounded regular file, mode 0600. |
| `request_id` | Merged writer's per-invocation UUID; included in the local integrity digest only. |
| `manifest` | Optional inline signed envelope supported by the consumer; takes precedence over `manifest_path`. |

The live current pointer must match journal evidence. An unseeded installer-created pointer still fails with `CHECKPOINT_FAILED`; it is never interpreted as an empty node. Missing verification material seals an identified request as `failed/verify/ARTIFACT_INVALID`; malformed or unidentifiable records remain in place.

The journal claim, status and wire result carry `source: "installer"` (contract revision 13). D-110 uses `internal/installerjob.ID(release_id, manifest_sha256, incarnation_id)`; attempt is 1. This UUIDv5 identity binds only the release, canonical manifest digest and authenticated incarnation. Paths and request IDs do not create additional jobs. The full canonical pending-record digest (including `manifest_path`, `request_id` and unknown fields) remains the local integrity and cleanup check. Identical replay does not reapply or reseal; changing a record for an existing identity is refused. Legacy local claims and acknowledged receipt history retain their original identities. Local jobs use the accepted update generation, or 1 when absent, without advancing the central fence. Policy generation is the already-applied generation, or 0 before policy. Publication intent is preserved (disabled when absent). Verified current/last-good releases may be rollback candidates, but installer outcomes keep member forwarding blocked until a valid desired state authorizes serving.

The `upgrade` staging command is owned by `packaging/installer/upgrade.go`, dispatched by `packaging/installer/cmd/fvpn-node-install/main.go`. Before writing staging files it checks the requested sequence against the current release. A lower sequence or the same sequence with a different release ID returns `DOWNGRADE` / exit 1. The updater CLI has no `upgrade` subcommand.

The terminal job and pending-file cleanup obligation commit together. Then the matching record is renamed to `pending-release.<state>.json` and its parent directory is fsynced. Recovery retries cleanup without another apply/result. The canonical record hash prevents an old completion from consuming a newly staged request.

Local success remains distinct from central acceptance. Central accepts eligible installer evidence under D-110/D-111. Against an older deployment or before release registration, HTTP 404 `RESOURCE_NOT_FOUND` for a result with `source: installer` stays pending, preserving the exact payload/hash and journal. Each flush sends at most one attempt for that result and durably defers the next attempt with the existing exponential/jitter schedule (200 ms initial, 30 s cap by default). Retryable failure holds later results behind it; no payload is manufactured or rewritten. The log says `central not yet accepting installer evidence`. A 409 `ACK_CONFLICT` is terminal, logged and retained. Source-less/central 404s remain permanent rejections. Central-issued results keep the default central source. D-114 handles legacy unaccepted identities as described below.

The lock holder, seed and job claim use the kernel boot id. Configured `boot_id` is only a logged fallback when the kernel value is unavailable; the installer now omits it. A missing desired-state file remains `ErrNoWork`; malformed or unreadable input still fails closed through `GuardSource`.

## Synthetic health probe configuration (D-063)

The optional `probe_peer` config block requests the dedicated synthetic peer's temporary exception while member forwarding stays blocked (§13.9). Omission (or null) keeps the previous behavior: the challenge has no `probe` member. Configuration does not mark any check passed. Both candidate checks and restored-release rollback checks carry the configured request, each with a fresh nonce.

Template fragment only; `PUBLIC_TEST_ENDPOINT_IPV4` must be replaced with the team's controlled public test endpoint before loading. The placeholder is deliberately not a deployable address:

```json
{
  "agent_config": "/etc/vpn-node/agent.json",
  "probe_peer": {
    "peer_id": "dedicated-probe-peer",
    "source_v4": "100.64.8.1/32",
    "destinations": [
      {"addr_v4": "PUBLIC_TEST_ENDPOINT_IPV4/32", "proto": "tcp", "port": 443}
    ],
    "resolver_dns": false
  }
}
```

Use the dedicated test peer's actual NetBird ID and `/32` overlay source; do not use a member peer. Specify 1–4 public `/32` destination sockets, each with lowercase `tcp` or `udp` and port 1–65535. `resolver_dns` optionally requests the agent's configured resolvers on TCP/UDP 53 in addition to those destinations. The issuer uses the enforcement package's specification deny list: RFC1918, CGNAT/overlay, loopback, link-local and metadata, documentation, benchmark, multicast, reserved and other specification-denied destinations fail configuration load. Artifact-origin/loopback test options do not relax this check. Peer IDs must be nonblank, at most 128 bytes and free of ASCII controls. Unknown JSON members, malformed values and trailing JSON are rejected with fixed, bounded errors that do not echo configuration values.

The updater also collects address exclusions at configuration load, engine construction, and every challenge issuance:

- Every global unicast IPv4 address returned by the host's interface inventory, including private and CGNAT interface addresses. An empty filtered list is refused as `node_addresses_unavailable`, including during interface bring-up and on loopback/link-local/IPv6-only hosts. A source or destination equal to any of these is refused. Other private/CGNAT `/32` sources remain valid overlay peer addresses; the destination deny list does not apply to sources.
- The literal address or all DNS answers for `control_url` in the agent configuration, and for updater `result_url` when set. Destinations equal to any of these addresses are refused.
- Each `dns.resolvers[].dns_addr` listener host and `dns.resolvers[].admin_url` host in the agent configuration. Destinations equal to a resolver endpoint are refused regardless of `resolver_dns` and regardless of the requested port.

`agent_config` selects the running agent's configuration file; omission or an empty value selects `/etc/vpn-node/agent.json`. Set it explicitly when the agent uses a different file. The updater reads only its address-bearing fields, accepts unrelated agent configuration fields, and never opens the resolver credentials file. The file must be regular, valid JSON and at most 1 MiB. `Lstat` refuses symlinks, FIFOs, devices and directories before open; `O_NOFOLLOW|O_NONBLOCK` and an `os.SameFile` comparison with the opened file also refuse replacements without blocking on a FIFO. These refusals use `agent_config_unavailable`. Interface enumeration, configuration reads and DNS resolution run afresh for each validation; all DNS lookups share a two-second deadline. A missing/malformed configuration, missing control URL, unavailable address source, failed/empty DNS lookup, or refused probe fails load with exactly `updater: invalid probe_peer`.

If an input becomes unavailable or an address becomes forbidden after load, issuance still writes a fresh challenge with `probe` omitted. The configured probe remains available for later revalidation. The CLI logs `health challenge probe omitted` once per refusal class per updater process, using only a fixed `reason`: `malformed`, `denied_destination`, `node_source`, `node_destination`, `control_destination`, `resolver_destination`, `agent_config_unavailable`, `node_addresses_unavailable`, `control_addresses_unavailable` or `resolver_addresses_unavailable`. No peer, address, hostname, URL, path or raw lookup error appears in this diagnostic. With `probe_peer` absent, none of these address inputs is required or read.

When no synthetic probe is configured or issued, a healthy agent retains the existing `overlay_up` or `overlay_partial` reason and omits `traversal`. These reasons establish overlay liveness only. A configured probe explicitly refused at issuance retains its separate refusal behavior.

With an issued probe, an updater from before this change rejects the new traversal object as `unreadable`, and the current updater rejects an older agent’s overlay-only success as `probe_traversal_missing`. Both combinations fail closed. A restored release that cannot pass the required health check can leave the node in `recovery_required`.

未設定且未核發合成探測時，健康的代理程式沿用既有的 `overlay_up` 或 `overlay_partial` 原因碼，並省略 `traversal`。這些原因碼僅證明覆疊網路連線仍可用。已設定探測但核發時遭拒的情況，仍依原有的拒絕處理方式判定。

已核發合成探測時，此次變更前的更新程式會以 `unreadable` 拒絕新版的 `traversal` 物件；目前版本的更新程式則會以 `probe_traversal_missing` 拒絕舊版代理程式僅憑覆疊網路連線可用所回報的成功結果。兩種版本組合均會維持封鎖。若還原的版本無法通過必要的健康檢查，節點可能進入 `recovery_required` 狀態。

If the read budget expires between samples, the agent rechecks the caller, issuance deadline, challenge, quarantine state and update lock. If all still permit the probe, it keeps the last completed comparison’s reason, `probe_no_traffic` or `probe_one_way`. A read that runs over budget, caller cancellation, an expired issuance or challenge, or a budget that ends before the first comparison gives `probe_timeout`. The candidate fails in all these cases.

若在兩次取樣之間用盡讀取時間，代理程式會再次檢查呼叫端是否已取消、核發期限、挑戰、隔離狀態及更新鎖。若仍符合探測條件，就保留上次完成比對的原因碼 `probe_no_traffic` 或 `probe_one_way`。若讀取本身逾時、呼叫端取消、核發期限已過、挑戰已到期，或首次比對前就用盡讀取時間，原因碼仍為 `probe_timeout`。上述情況下，候選版本都無法通過檢查。

An omitted configured probe is also recorded outside logs:

- The protected challenge carries `"probe_omitted":{"peer_id":"dedicated-probe-peer","reason":"node_addresses_unavailable"}`. `probe` and `probe_omitted` cannot coexist. An unconfigured probe has neither field. The omission is copied and included in the challenge's `Same` comparison. A directly supplied malformed peer ID is represented as `invalid_peer_id`; loaded configurations already require a valid bounded ID.
- Before publishing the challenge, the updater commits its transaction ID, nonce, release, phase, issuance timestamp and omission to SQLite `meta` under `probe_omission/<txn_id>/<nonce>`. An apply transaction also receives the same JSON as a `txn_events.detail` row, atomically with the meta entry. `ProbeOmissions` reads the meta rows while that apply transaction is still open, including after the challenge sidecar is consumed. `cleanTxnNotes` deletes them when the transaction seals, and `Retain` deletes `probe_omission/<txn_id>/%` for every terminal row in `txns`. An open transaction therefore keeps at most six rows (three candidate attempts and three rollback attempts). The `txn_events` copy is not deleted. Standalone revocation recovery has no `txns` row, so its meta row is the only copy and `Retain` leaves it. Repeating an issuance does not duplicate it; conflicting evidence is refused. This records the issuance decision, not proof that the challenge was published or answered. A journal-write failure aborts publication; omission itself remains nonfatal.
- Local `health_attest` result diagnostics carry `probe_omitted` beside the observed checks. The HTTP `UpdateHealth` contract contains only status enums, with no diagnostic member, so no unsupported wire field is added. The agent sets `ObservationReport.checks[name=tunnel_probe].detail` to `probe_omitted: <reason>` from the matching challenge and retains that diagnostic with its check timestamp. Peer IDs and network addresses must stay out of that detail. The issuer does not reinterpret a later agent health status as part of this recording change.

Consumer compatibility: the agent calls the shared `healthattest.ReadChallenge`, which uses `DisallowUnknownFields`; unknown fields are **not** ignored. Agents rebuilt with this shared `ProbeOmitted` member can decode the additive field. Older binaries reject an omission-bearing challenge and fail closed; candidate and retained rollback releases need the shared reader update. Unconfigured and successfully validated probes retain their existing shape.

The production challenge uses `issued_at = now` and `expires_at = issued_at + 45s`; no config field changes that TTL. This is below D-063's 300s maximum. The consumer installs only after issuance, caps lifetime relative to issuance and expiry, and independently rejects member collisions, host addresses and additional denied ranges. Issuance is a request, not proof of successful installation or traffic. The [challenge contract](node-health-attestation.md#optional-synthetic-probe-d-063) describes exact limits, nonce binding, privacy and updater/agent ownership. For an issued probe the updater requires the agent’s challenge-bound `probe_bidirectional` answer with positive byte deltas in both directions and unchanged member counters. Only permitted TCP or UDP sockets and their established replies count. Resolver DNS and related ICMP cannot satisfy the check. The agent spends the attempt before installation. After a restart it needs a newer challenge. See [the limits of local evidence](node-health-attestation.md#what-traversal-proves) for the remaining §13.9 endpoint and egress requirements.

## What the updater accepts

Work comes from a desired-state envelope (§14.7). `FileSource` verifies it on every read with a `desired-state` purpose key. The window is half-open `[issued_at, expires_at)`. The node id and incarnation must match. An unverifiable or expired envelope blocks forwarding. A valid envelope with `update: null` is not a job (`ErrNoWork`) and does not by itself change the latch. A missing desired-state file is the same `ErrNoWork`: one info line, exit 0, and the forwarding latch stays as it was. An unreadable or malformed file still blocks forwarding.

The desired-state document has `serving_release_ids`. A verified envelope may also carry signed `revoked_release_ids` (revision 3, D-034). An absent member means no additional revocations and does not change the persisted signed set. An empty array adds nothing and does not clear that set. `revoked_release_ids` in the updater config stays the unsigned release-support list copied by the agent. The effective set is the union of that list and the persisted signed set. The result's `policy_generation` is the desired-state `config_generation` actually applied when the result was produced (D-043, §13.10.3). It is not the update job generation and not a generation that was only downloaded. A result is not posted before that generation is known. `boot_id` on a result is the boot that claimed the job. That boot id is `/proc/sys/kernel/random/boot_id` when the file is a UUID. `boot_id` in `updater.json` is only the fallback, and only when the kernel file is unreadable.

A job is refused when the attempt is below 1, the node is revoked, the incarnation does not match, the release is revoked, the generation is older than the accepted one, or the authorization window has ended. Authorization is half-open: `now < authorization_valid_until`. Those refusals are recorded. A stale or revoked job is not claimed.

`already_current` is reported only when the current release matches the job and `last_good`, the journal is not holding forwarding, the last terminal outcome is not `failed`, `rolled_back` or `recovery_required`, the manifest still verifies, compatibility holds, and the release is in the serving set. Services are not restarted (§13.6). A manifest, compatibility or serving-list failure on that path blocks the gate before the function returns. A current release that is outside the serving set is `MINIMUM_VERSION_VIOLATION`, the gate is blocked, and services are not restarted. `recovery_required` is never reported as `already_current`.

The latest publication intent and the forwarding-blocked bit live in one journal record (`publication_intent`, `forwarding_blocked`, `terminal_outcome`), written in the same step that changes them. `BlocksForwarding` and `reapplyPublication` read that record. They do not replay a stale `LastTxn`. There is no `failed` stage. A failed job stores the terminal outcome `failed`, and that outcome blocks forwarding. A verified `rolled_back` does not, by itself, keep members off.

## State machine

Journal stages (§13.6 steps 6 to 12, plus the rollback stage):

| Stage | Meaning | Member forwarding |
|---|---|---|
| `prepared` | Journal row written. `last_good` and the state schema are recorded. | blocked by the journal |
| `blocked` | Outer forwarding block is active. | blocked |
| `final_sampled` | Final usage sample is durable. | blocked |
| `stopped` | Replaceable services are stopped. The stop is destructive. | blocked |
| `migrated` | State migration finished, or none was required. | blocked |
| `switched` | `current` points at the new release. | blocked |
| `checking` | New services are up. Health checks run. | blocked |
| `rolling_back` | §13.9 rollback is in progress. This stage is not in the §13.6 list. It is durable so a crash can finish the rollback. | blocked |
| `locally_succeeded` | Every check passed and `last_good` moved. | allowed only when publication is `published` and the release is in the serving set |
| `rolled_back` | A verified earlier release is current again, or the old process was still intact. | same publication rule, when `last_good` is safe |
| `recovery_required` | No safe release can serve. | stays blocked |

`checking` and `rolling_back` may repeat. Every non-terminal stage may move to `rolling_back` or `recovery_required`. The three terminal stages do not reopen.

A newer generation while the job is queued, downloading or verifying supersedes it and keeps a verified artifact (§13.8). A newer generation during applying or checking waits until the open transaction is terminal.

`publication_intent` is copied onto the result and never edited. `disabled` and `unpublished` do not unblock. An empty serving set does not unblock. A candidate that is not in the serving set does not unblock, even after local success.

### Rollback decision (§13.9)

Rollback chooses the newest retained release that passes the checks below. Newest is `release_sequence`, then `installed_at`, then release id. Retained means a release the journal still records and whose tree retention has not removed. A revoked release is never selected and is never installed. The checks, in this order, are: a tree is present and its hash matches, the manifest signature verifies, the release is not revoked, the release is in the serving set, and the state schema is readable by that release. When the failed candidate's `rollback.allowed_release_ids` is non-empty, the target must also be in that list. A release missing from the serving set or from a non-empty allow list is `MINIMUM_VERSION_VIOLATION`. An empty allow list adds no extra restriction (D-034e). `StateReadableByPrevious` does not mark a schema readable when the journal schema is not that release's schema. A health check past the 8-attempt cap starts a rollback. It does not jump straight to recovery.

A currently installed release named by the persisted signed set is unhealthy. The updater stops that service, switches to the newest non-revoked release, issues a fresh recovery transaction UUID and rollback challenge, starts the target, and verifies its bound answer. A failed check stops the target and keeps forwarding blocked. `current` still names the selected tree, `last_good` stays unchanged, and `previous_release_id` names the revoked release. When no such release exists, the outcome is `recovery_required`, member forwarding stays blocked, and the revoked release does not pass the gate. The unsigned agent list still refuses installation. It does not, by itself, roll the current release back, so a legacy envelope keeps today's behaviour. The persisted signed set is a monotonic union: an id is never removed, an older `config_generation` cannot shrink it, and an absent member does not update it.

When no safe retained release can be restored, the `current` symlink stays where it is (the failed candidate, or the revoked release). Forwarding stays off. The symlink is not moved to an unverified tree.

A failure before services are stopped is not destructive. FileMeter handshake failures follow the stricter retained-baseline, blocked-gate rule above. For other failures, The journal ends `rolled_back`, the result state is `failed`, and forwarding follows the publication rule because the old process is still the one that is running. A stop failure is reported as `START_FAILED` with stage `stop_services` (there is no `STOP_FAILED` code) and the rollback is destructive, so `last_good` is started again.

`Block` failing does not finish the transaction. The stage stays `prepared`, the error is `UPDATE_BUSY`, and the journal still reports forwarding blocked.

Health checks are capped at 8 attempts and rollbacks at 3. Those caps are local safety limits (待實測), stored beside the journal as `checks-<txn>` and `rollback-<txn>`.

### Health attestation (D-053, §13.9)

Before the `Services.Start` call that signals a live challenge, the updater writes `health-challenge.json` in the journal directory. The candidate agent answers with `health-attest.json` in that same directory. The updater accepts the answer only when the nonce and transaction match the live challenge, the release, node, incarnation and boot ids match, `generated_at` is after `issued_at` and before `expires_at`, the updater's clock is still before `expires_at`, the file was written after the challenge, `agent_version` equals the manifest's `node_agent`, `netbird_version` equals the manifest's `netbird`, and each status is a known `HealthCheckStatus`. Anything else fails closed. The typed reasons and the write rules are in [`node-health-attestation.md`](node-health-attestation.md).

During boot recovery the updater waits for the selected agent’s startup job before issuing the challenge, even when resuming `checking`. In ordinary operation `stepStart` may start the candidate before this file exists. The check stage calls `Start` again after the challenge is on disk. That second start is the signal that the challenge is live. A resume of `checking` writes a new nonce. An answer for the previous nonce does not match. The attempt past the 8-attempt cap starts rollback and does not issue a candidate challenge.

On a destructive rollback the updater stops the candidate and restores the previous release. At boot it waits for that agent to start before issuing the rollback challenge, just as it does for the candidate. In either mode it calls `Start` after writing the challenge. The restored agent answers that challenge. A non-destructive rollback does not run this check again.

`not_run` from the agent is `failed` for the updater. The tunnel check is mandatory for unpublished and disabled nodes (§13.9). Only a fully passing, valid answer ends polling early. A missing or mismatched file keeps being read until the wait window, so a corrected rewrite inside the window can still pass. If no valid answer arrived by the deadline, the last rejection reason is journaled and the three checks are `failed`. When the attestation itself does not validate, `processes` is `failed` as well, because the versions were not attested. `identity_and_state` stays the identity directory and the immutable pointers record (D-034c).

A passing check commits `last_good`, the state-schema marker, and `locally_succeeded` in one SQLite transaction. Verified rollback likewise commits `last_good` with `rolled_back`, so recovery cannot observe a promoted pointer with the earlier in-flight stage. Member forwarding is still the latest publication intent plus the serving policy (§13.9 服務狀態恢復). The attestation's `published` field does not open the gate. Health does not publish an unpublished or disabled exit, and a release outside the serving set stays blocked.

D-062 separates candidate evidence from the restored release's evidence. `txns.health_json` is the latest observed profile. `candidate_health_json` retains the latest candidate profile when rollback starts; subsequent rollback checks change only `health_json`. A resumed candidate challenge may replace the earlier candidate profile. For apply transactions, reasons remain in append-only `txn_events` rows (`kind: health_attest`, `phase: candidate` or `rollback`). A `rolled_back` result sends the restored release's checks in `health`, keeps the candidate failure in `error_code` (for example `HEALTH_CHECK_FAILED`), names the restored release in `current_release_id`, and names the candidate in `previous_release_id`. Contract 1.2.0 (revision 6) sends that candidate profile as `candidate_health` on `rolled_back` results. If rollback happened before candidate checks ran, the member is explicitly null, never an empty object. On every other state this updater omits the member; the contract also permits explicit null, as its null-candidate-health and preflight-failed vectors demonstrate. `health` remains the restored release's checks. When no retained release can be restored, the terminal code is `ROLLBACK_FAILED` and candidate evidence remains in the journal.

A terminal `failed` result before any health profile ran has `health: null`, an error code and `finished_at`; `current_release_id` names the release still current. For example, a tampered artifact reports `ARTIFACT_INVALID` with the unchanged current release. Once checks have run, a failed result carries the latest observed health. A passed health profile is never manufactured.

`seal` does not report `recovery_required` as stage `report`. `journalStageAPI` maps that journal stage to `report`, and `seal` replaces it with the `error_stage` `toRecovery` recorded (`rollback` or `migrate`, for example). D-062 requires health evidence for a terminal result whose stage is not before the health checks. `rollback` is after those stages. `beforeHealth` in central `SubmitResult` lists the stages through `start` and does not include `rollback` or `report`. When recovery is entered at `rollback` and no profile is stored, the result carries `blankHealth` for the release `current` still names: checks that did not run are `failed`, and a profile already stored for the attempt is kept. A pre-health recovery, such as `migrate` when the state is unsafe, keeps `health: null` together with that error stage. Central accepts the pre-health document only when health is null, and it rejects `stage` `report` with `health` null: `Terminal result at or after health checks requires health evidence` (HTTP 422 `VALIDATION_FAILED`).

Which component versions are verifiable at which stage:

| Component | During `checking` and during rollback health |
|---|---|
| `node_agent` | The attested `agent_version` must equal the manifest of the release under test, and the release tree hash must match. |
| `netbird` | The attested `netbird_version` must equal that manifest, and the tree hash must match. |
| `node_updater` | Tree hash only. The process running the check is the previous release's updater, or the supervisor binary. The challenge still carries the manifest version. The detail field is `updater_version_check=tree_hash_only`. |
| `enforcement` | Tree hash only. The attestation has no running enforcement version. The challenge still carries the manifest version. The detail field is `enforcement_version_check=tree_hash_only`. |

### Parameters

These windows are code constants. The updater config cannot set them. They are suggested defaults pending measurement (待實測), not a verified SLO. When a test or a later measurement sets `Engine.Attest` and the TTL is not greater than the wait, the updater uses wait plus one poll interval.

| Name | Default | Role |
|---|---|---|
| `HealthAttestWait` | 30s | How long one check attempt waits for a valid attestation. |
| `HealthAttestPoll` | 250ms | How often that attempt reads `health-attest.json`. |
| `HealthChallengeTTL` | 45s | `expires_at` is `issued_at` plus this. It is longer than the wait so an answer written at the end of the window is still inside the challenge. |
| check attempts | 8 | `checks-<txn>`. The next attempt starts rollback and does not issue a candidate challenge. |
| rollback attempts | 3 | `rollback-<txn>`. The next attempt is `recovery_required`. |

A crash consumes the reserved attempt, including a crash during a rollback pointer switch. If the updater cannot signal readiness to systemd before the challenge, it tries to return that attempt.

## Journal format

The journal is SQLite in WAL mode with `synchronous=FULL`, one connection, at `/var/lib/vpn-node/update-journal/journal.db` (mode 0600, directory 0700). `synchronous=FULL` is the journal fsync. The order of filesystem flushes around it is 待實測.

Tables: `meta`, `jobs`, `releases`, `txns`, `txn_events`, `artifacts`, `result_outbox`, `result_history`. Schema version is `PRAGMA user_version = 2`. A newer version is refused. The transactional v1 upgrade adds `candidate_health_json`, delivery diagnostics and retry deadlines, and result-history stage. It copies the old candidate profile into its separate column and reconstructs restored health only from a recorded rollback event; missing evidence stays null. Existing outbox payloads, result IDs and hashes are immutable through migration. A previously sealed result may therefore be permanently rejected under the corrected central rules; its evidence is retained and later results can still be delivered.

`txns.stage` is the stage above. `destructive` sticks once set. `txn_events` is the append-only history. Releases are immutable. `current` and `last_good` are meta pointers.

`probe_omission/<txn_id>/<nonce>` meta rows are bounded by the open apply transaction. `cleanTxnNotes` removes that transaction's rows when it seals, together with the `epoch-<txn>`, `checks-<txn>` and `rollback-<txn>` sidecars. `Retain` removes the same keys for every terminal transaction still stored in `txns`, so a crash between the audit write and `cleanTxnNotes` does not leave them behind. At most six rows remain for the open transaction. Standalone revocation-recovery ids are not in `txns` and are not removed. The schema version stays 2.

The result outbox stores the canonical JSON and `payload_hash` (`canonjson.HashHex` of the result without `payload_hash`). `result_id` is UUIDv5 over `fvpn-update-result|<job>|<attempt>|<state>` so a replay sends the same id. UUIDv7 is not replay-stable. The same id and hash is a no-op. A different hash is `ACK_CONFLICT` and is kept, not resent. A late duplicate ACK is a no-op.

Contract 1.2.0 also covers rolled-back results already pending in a v2 journal. Immediately before sending a row missing `candidate_health`, the updater copies the matching job/attempt/generation/release transaction's `candidate_health_json` (or null before checks), adds only that member, and recomputes `payload_hash`. Both bytes and hash commit in one SQLite transaction before the HTTP call. The result ID, generation, attempt, timestamps, restored health and every other existing field are preserved; the result is not rebuilt from today's node state or rechecked. Retries reuse the updated canonical bytes, including across restart. This is an additive outbox compatibility update, not a schema migration: `user_version` remains 2. Existing candidate_health (including explicit null), rejected/conflicted rows and acknowledged history stay unchanged. A previously sent result whose old hash was accepted centrally but whose ACK was lost can still receive ACK_CONFLICT; the updater retains that conflict rather than inventing another result ID.

`POST /agent/update-results` is answered with 202 in the contract. A 409 marks `conflict`. Other 4xx responses except 429 and installer 404 `RESOURCE_NOT_FOUND` mark `rejected`; both states retain the exact payload for diagnostics, stop resending it, and allow later pending results to flush in insertion order. HTTP status, a recognized API error code, attempt time and local error code are stored separately (`last_http_status`, `last_api_code`, `last_attempt_at`, `last_error`). Arbitrary response messages and unknown codes are not stored. Only transport failures and 5xx map to `STORE_UNAVAILABLE`. A 429 stays pending with `RATE_LIMITED` and a durable `retry_not_before`: `Retry-After` accepts delay seconds or an HTTP date. Missing/malformed headers defer one second. Flush returns without sleeping until that deadline, including after restart; later results wait behind a retryable failure. Other unexpected responses remain pending as protocol errors. A successful flush means its pending batch was processed; inspect rejection diagnostics to distinguish central acceptance from permanent rejection.

Sidecar files next to the database (not inside it): `identity.snap` (identity tree hash) and `immutable.snap` / `immutable.record` (pointers and the state-schema marker). Both are taken after migration and before services start, and again for the pointers before rollback health runs against the selected tree. They are health-check snapshots, not completion markers; the terminal SQLite transaction records verified `last_good`. The mutable state directory is not in that record. `epoch-<txn>` is the new meter epoch for that transaction. It lives in the journal directory, not under state, and it is removed when the transaction completes. `FileMeter.OpenEpoch` does not write a sidecar. The check and rollback counters and `forwarding.blocked` are the other durable sidecars. `health-challenge.json` and `health-attest.json` are short-lived. The updater removes both after it records health. If the remove fails, it rewrites the challenge with `consumed: true`, which a later validation rejects. The next check overwrites the challenge with a new nonce.

The single-updater lock is `/var/lib/vpn-node/update.lock`, a kernel `flock(LOCK_EX|LOCK_NB)` held by `node/nodelock`. `node/internal/nodelock` is a thin alias so existing `node/` callers keep compiling. `packaging/installer` uses the same `node/nodelock`. The descriptor stays open until `Release`. Holder metadata (`pid`, `boot_id`, `start_time`) is written only after the lock is held. `boot_id` in that record is `/proc/sys/kernel/random/boot_id`. `start_time` is field 22 of `/proc/<pid>/stat` (clock ticks since boot), counted after the last `)` of the command name. A stale pid, a different boot id, or the same pid with a different start time does not steal a lock the kernel still holds, and the file is not removed on contention. A live flock is `UPDATE_BUSY`. A held lock whose record is stale is also `UPDATE_BUSY`, and the error names the reason (`boot id`, `pid`, `process` or `start time`). The agent, the installer and the updater take that same lock.

## When a command cannot start (§13.4)

When `run`, `recover`, `apply`, `seed`, `flush` or `status -config` cannot use the configuration, the command prints one line that names the configuration file and says in words what is wrong, then exits 1. The line names settings, never a value from the file, so a peer ID, an address or a rejected JSON value does not reach a log (SEC02):

```text
fvpn-updater: cannot use the configuration at /etc/vpn-node/updater.json: release_trust and meter_checkpoint are not set.
fvpn-updater: cannot use the configuration at /etc/vpn-node/updater.json: it is not valid JSON (at byte 52).
fvpn-updater: cannot use the configuration at /etc/vpn-node/updater.json: meter_checkpoint_wait_ms must be a whole number from 0 to 300000.
fvpn-updater: cannot use the configuration at /etc/vpn-node/updater.json: result_url must start with https://.
```

Every empty required setting is named at once, in the order the configuration lists it. A setting the updater does not know is named only when its name is a plain setting name. A `probe_peer` refusal names the kind of refusal, such as a malformed probe or a destination that is the node itself, and never the probe's addresses.

When a setting names a file the updater cannot use, the line names that file and the setting together:

```text
fvpn-updater: cannot read the release trust bundle at /etc/vpn-node/release-trust.json (release_trust): there is no file there.
fvpn-updater: the file at /etc/vpn-node/desired-trust.json (desired_trust) is not a node trust bundle this updater can read.
fvpn-updater: the files at /etc/vpn-node/node.crt (mtls_cert) and /etc/vpn-node/node.key (mtls_key) are not a PEM certificate and its matching private key.
fvpn-updater: the file at /etc/vpn-node/ca.pem (mtls_ca) holds no PEM certificate.
```

A file that cannot be read says why: there is no file there, this user may not read it, part of its path is a file, or it is a directory. `flush` without `result_url` says that `flush` sends results to control and the configuration has none.

When `status` cannot read the journal, it says why in the same way, with or without `-text`: there is no file there, it is not a regular file, it has no journal schema, a newer updater release wrote it, or it is not an update journal this release can read. Nothing goes to stdout, so `check` still reads only a snapshot.

The library keeps its fixed error texts and adds types the command reads: `NotSetError`, `ConfigJSONError`, `SettingError` (setting and file), `ProbeRefusalReason`, and in `node/internal/updatejournal` `ErrSnapshotNotFile` and `SnapshotSchemaError`. The agent's own matching of the journal texts is unchanged. Engine and lock errors after start keep the `fvpn-updater: updater: CODE: detail` line (`node/updater/cmd/fvpn-updater/words.go`).

## Read-only status and agent observations (D-062e)

`fvpn-updater status` emits a JSON snapshot. For `rolled_back` it also shows `candidate_health` with the wire value (including null before candidate checks); `candidate_health_json` remains the local diagnostic field on all states. With no flags it reads the default journal database. `-journal` accepts an existing database **file**, not a directory; `-config` selects the journal path from an updater config. The flags are mutually exclusive. No engine, service command, migration, directory creation or updater lock is needed.

`-text` says the same snapshot in words, one line per topic: `release` names the current and last good release, `baseline` the release install handed to the updater (when there is one), `update` the newest job with its generation, where it came from, the release it asked for and its state and stage, `checks` the stored health checks, `recovery` that recovery is required, and `refused result` the newest result control refused with its HTTP status and codes. For `rolled_back`, `checks` holds the restored release's checks and `failed release checks` the candidate's, or says that none ran. A journal value that is not a plain identifier is quoted on one line. The JSON form stays the default and is unchanged, so `check` and scripts keep reading it (`node/updater/cmd/fvpn-updater/statuswords.go`).

The agent can import `node/internal/updatejournal` and call:

```go
snapshot, err := updatejournal.Snapshot(ctx, journalPath)
```

`journalPath` is the full path to `journal.db`. `Snapshot` uses SQLite `mode=ro`, `query_only`, and one read transaction for a consistent WAL view while the updater writes or holds its flock. The caller's deadline or a one-second bound (`SnapshotTimeout`), whichever is sooner, limits the read; lock waits are capped at 50ms. Missing, unreadable or unsupported databases return an error. The agent must treat that as unavailable evidence, not successful completion. Versions 1 and 2 can be observed without migration; v1 rolled-back health is null because its old column held candidate health.

| JSON field / Go field | Meaning |
|---|---|
| `generation` / `Generation` | Latest job/result generation as a decimal string; null for an empty journal. |
| `job_id` / `JobID` | Job associated with that generation. |
| `stage`, `state` / `Stage`, `State` | API vocabulary for local progress or terminal result; empty before any job. |
| `journal_stage` / `JournalStage` | Exact local transaction stage, when one exists. |
| `current_release_id`, `last_good_release_id` / `CurrentRelease`, `LastGoodRelease` | Durable journal pointers, not an assertion that the process is healthy. |
| `seeded_baseline` / `SeededBaseline` | Verified installer baseline for current, when seeded; release id, manifest/tree hashes, original boot id and seed timestamp. No health or central acceptance claim. |
| `recovery_required` / `RecoveryRequired` | Persisted recovery gate or latest transaction requiring recovery. |
| `last_result_state` / `LastResultState` | Latest local result state from pending, rejected or acknowledged evidence; not an acceptance flag. |
| `last_rejection` / `LastRejection` | Null or the latest permanent rejection/conflict: result ID, HTTP status, API code, local code and attempt time. |
| `health` / `Health` | Latest profile for the selected transaction, null before checks. |
| `candidate_health_json` / `CandidateHealth` | Separate candidate profile for diagnosis, null before candidate checks. |

Generations are compared as unsigned decimal integers without floating point or signed SQLite casts. A newer open job takes precedence over an older terminal result; the older result state and rejection remain separately visible. Acknowledged history retains its result stage. The snapshot describes local durable evidence and never claims central completion.


## Legacy installer outbox receipts (D-114)

Before upload, an unaccepted `source: installer` receipt is compared with the
D-110 derivation of its own release, manifest digest and incarnation. For the
locally reproducible JSON/hash seal, the updater atomically queues a replacement
with the derived job ID, corresponding deterministic result ID and new payload
hash. Every other JSON member, including timestamps, health, checkpoint and
null/absent distinctions, is preserved. The new result ID also avoids reusing an
HTTP idempotency key previously sent with different bytes.

The original outbox row remains byte-for-byte as retired diagnostic evidence
(`status: rejected`, `last_error: installer_job_id_rederived`); an existing-journal
metadata link records its replacement result ID. This is local retirement, not a
central rejection or acceptance. Local job/transaction claims stay unchanged.
Replacement insertion, retirement and the audit link commit together. Recovery
still finds the original seal and cannot recreate it. The new pending seal is
replayed identically across restart until ACK, then moves to history. Existing
D-110 seals and acknowledged legacy history are never re-derived.

An unknown JSON member may bind an external seal the updater cannot reproduce.
That receipt keeps its original bytes for submission. Likewise, a legacy receipt
cannot overwrite an already occupied D-110 identity. HTTP 409 `STATE_CONFLICT`
with `details.reason: job_id_mismatch` is terminal: the updater retains the seal,
HTTP/API/reason and attempt count as rejected evidence, removes it from the
pending queue, and never retries it, including after restart. Ordinary 409
`ACK_CONFLICT` remains terminal too. No server message or arbitrary detail is
stored. Pending-file consumption remains the terminal job's durable cleanup
obligation, separate from central acceptance. Corrupt local hashes fail closed.

## Download and verify (§13.4)

The manifest hash is the SHA-256 of the canonical JSON of the whole envelope. The artifact hash is the raw file. `.partial.meta` is written when the `200` or `206` headers arrive, before the body, so an interrupted download still resumes with `If-Range`. A partial download resumes only when the content hash is unchanged and the server's range agrees with the bytes already stored. A `206` whose `ETag` differs from the ETag stored in `.partial.meta` is not appended: the partial is deleted and the attempt fetches the object again from byte zero. A `200` response to a `Range` request is the full representation (RFC 9110 §13.1.5, or a server that ignores `Range`): that body replaces the partial, the download does not fail with `ARTIFACT_INVALID`, and a body that still does not match costs at most one content retry. When `Content-Length` is known, the bytes written must equal it (`200`) or the prior offset plus it (`206`). A changed body deletes the partial and downloads the whole file again. One content retry is allowed. A second hash or signature failure is permanent and is not retried. Network errors use bounded backoff with full jitter. The default budget (待實測) is 5 attempts, 200 ms initial, 30 s cap, 60 s per attempt. Manifest downloads are capped at `canonjson.MaxBytes` (1 MiB).

Verification checks the release trust store, both Ubuntu 24.04 architectures (`amd64` and `arm64`, `tar.zst`), this node's artifact, size, SHA-256, control API major, policy schema, usage schema, state schema, minimum updater version and the disk reserve (`artifact + installed size + required_free_bytes` on the releases filesystem, and the artifact size on the staging filesystem). A duplicate matching platform entry is `VALIDATION_FAILED`. `product_version` is display only. `minimum_updater_version` is SemVer 2.0.0: three numeric components, no leading zeros, build metadata ignored, and a pre-release is older than the same core without one. `1.10.0` is newer than `1.9.0`. `1.0.0-alpha.1` is older than `1.0.0`.

URLs must be `https`. Loopback, link-local, multicast, unspecified, private (RFC 1918 and IPv6 ULA), CGNAT (`100.64.0.0/10`) and the metadata host names are refused. `allow_loopback` is the test exception and permits loopback only. The same check runs on every address `DialContext` resolves, so a public name that answers with a private address is refused (D-034f). An entry in `allowed_artifact_origins` exempts a URL from the private and CGNAT checks only when the scheme, host and effective port are equal (D-046). The effective port of a URL or entry without an explicit port is the scheme default: 443 for https and 80 for http. The connection is pinned to the first resolved address of that host. Every other origin keeps the guard. The updater connects to that address directly for the manifest, the artifact and the `result_url`: it ignores `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`, and any proxy set on a supplied client, because a proxy would move the connection away from the checked address.

F9-02 fixes extraction modes independently of process umask: the extraction root and nested directories are explicitly 0755; regular files explicitly receive the archive permission bits (zero retains the existing 0644 default). This includes implicitly created parent directories. Installer extraction and seed verification share this extractor, so umasks 022 and 077 produce the same tree and hash. Seed still rejects mode drift. Trees previously installed with umask-filtered permissions must be restored from the verified archive by the installer before seeding; seed does not silently rewrite or ignore their permissions.

Extraction accepts regular files and directories only (D-047). It rejects absolute paths, `..`, NUL, backslash, device files, fifos, sockets, hard links, symlinks (including a relative symlink inside the tree), every other member type, setuid/setgid/sticky modes, more than 4096 members, and any path that overlaps identity, state or the journal. A directory entry that cleans to `.` (`./` from `tar -C dir -cf … .`) is the archive root. Any `.` or `..` segment other than that archive-root `./` is rejected, including a `..` that `path.Clean` would fold back inside the tree. `MaxBytes` caps the sum of extracted regular-file bytes (`installed_size_bytes`). The decompressed tar stream is capped separately at `MaxBytes + MaxEntries*8KiB + 2KiB + 1`: 8KiB per member covers a PAX header, the 512-byte ustar header and block padding, and 2KiB covers the two 512-byte end blocks, each with margin. `fvpn-release` rejects symlinks, hard links and devices at pack time, so that failure happens on the build machine. Overlap is symmetric and is checked before the release directory is removed. Nothing in the archive is executed. The updater's own `current` symlink stays outside the release tree.

`current` is a relative symlink, switched by rename in the same directory, then the parent directory is fsynced. A different filesystem fails closed.

Retention keeps `current`, `last_good`, the open transaction, open jobs and any release named by an unacknowledged result. It does not delete identity or the usage outbox.

## Crash recovery (AT25)

The hook used by tests fires after the stage is durable and before that stage's side effect. On the next start the journal is read before member services. A non-terminal stage keeps forwarding blocked and the transaction is finished or rolled back.

| Crash after this stage is durable | Restart ends in | Members |
|---|---|---|
| `prepared` | `locally_succeeded` | blocked until checks pass |
| `blocked` | `locally_succeeded` | blocked until checks pass |
| `final_sampled` | `locally_succeeded` | blocked until checks pass |
| `stopped` | `locally_succeeded` | blocked until checks pass |
| `migrated` | `locally_succeeded` | blocked until checks pass |
| `switched` | `locally_succeeded` | blocked until checks pass |
| `checking` | `locally_succeeded` | blocked until checks pass |
| `locally_succeeded` (before the result is enqueued) | result `succeeded` in the outbox | not blocked by the journal |
| `rolling_back` | `rolled_back` when a retained release is safe | blocked until the restored release checks pass |
| `rolled_back` (before the result is enqueued) | result `rolled_back` | not blocked when the restored release may serve |
| `recovery_required` (before the result is enqueued) | result with `recovery_required` | stay blocked, exit 2 |

Identity and the usage outbox are not rewritten by the update or the rollback (§13.7). The meter `FinalSample` is read from the checkpoint the meter wrote. `OpenEpoch` returns a new id and writes nothing into state. The updater stores that id in the journal note `epoch-<txn>` so a resume does not open a second epoch, and deletes the note when the transaction completes.

## Decisions

- `boot_id` is the boot that claimed the job. It is read from `/proc/sys/kernel/random/boot_id`. `updater.json` supplies it only when that file is unreadable, and that fallback is logged. The installer's `refresh-boot-id` pre-start can be removed by the installer lane.
- D-080. An installer-staged release is applied by `run` when `pending-release.json` is present, and by `apply -pending`. The updater verifies the signed envelope and the artifact again, then uses the existing state machine. The journal intent and wire result record `source: installer` (D-089). The pending cleanup obligation is committed with the terminal job, then renamed and retried by recovery if necessary. `tree_path` is ignored and `updater_command` is not executed. Installer outcomes keep member forwarding blocked. The installer job does not advance `accepted_generation`. A missing desired-state file is `ErrNoWork`.
- Hostile archive paths, devices and symlink escapes stay `VALIDATION_FAILED` on the local operation. The UpdateResult reports those failures, and artifact hash, signature and size failures, as `ARTIFACT_INVALID`. That code is report-only: its catalog HTTP status is zero and it is not an HTTP status. Hash and size stay permanent after the bounded re-download. Signature and archive validation stay permanent. The local `OpError` and its retry bit are unchanged.
- Refusing loopback, link-local and metadata names was the original bar, and pinning one resolved address was not required. D-034f supersedes the address check: private and CGNAT ranges are refused, and `DialContext` applies that check to every resolved address. D-046 exempts an origin listed in `allowed_artifact_origins` from the private and CGNAT checks and pins the dial to that host's first resolved address. Artifact fetches move behind the agent's mTLS client in Wave 3.
- Update results are accepted on HTTP 202 only. The contract wins over the handover text.
- Signed `revoked_release_ids` on a verified desired-state envelope (revision 3) are persisted as a monotonic union in the journal. An id is never removed (§17.2). The member is accepted only when `config_generation` is not older than the last applied generation; an older generation is `STALE_GENERATION` and does not shrink the set or return a revoked release to service (§13.4, §15.3). An absent member does not update the signed set. An empty member adds nothing and does not clear it. The updater never installs a revoked release, never selects one as a rollback target, and does not let one pass the forwarding gate. A signed-revoked current release stops member forwarding immediately (`recovery_required`). An update job whose intent release is not revoked still downloads, verifies, installs and health-checks that release; serving resumes only after those checks. When there is no such job, or the intent release is itself revoked, the node rolls back to the newest retained release that is not revoked, or stays in `recovery_required` with forwarding blocked. A later job for a non-revoked release can still rescue it.
- `policy_generation` is the desired-state `config_generation` actually applied when the result was produced (D-043, §13.10.3). It is not the update job generation and not a desired state that was only received. A result is not posted before that generation is known. A superseded job keeps the generation it applied, not a newer generation accepted for a later job.
- When no safe retained release can be restored, `current` stays on the failed candidate or the revoked release, the symlink is never moved to an unverified tree, and members stay blocked. Confirmed.
- FileMeter handshake failure before `stop_services` retains the baseline without restarting it, seals `rolled_back`/`failed`, and keeps forwarding blocked (follow-up 16, §13.6 step 8).
- Toolchain 1.27.3 arrives in a separate orchestrator task (decision D-014). Keep `GOTOOLCHAIN=local` and `go.mod` at 1.27.1.
- D-034a. Release archives contain regular files and directories only. `ExtractArchive` rejects symlinks, hard links and every other member type. `fsutil.TreeHash` returns an error on a symlink. The `current` pointer stays a symlink outside the tree.
- D-034b. Publication intent and the forwarding-blocked state are one journal record, written in the same step that changes them. `reapplyPublication` and `BlocksForwarding` read that record, not a stale `LastTxn`. `maybeAlreadyCurrent` does not short-circuit when `current` is not `last_good`, when forwarding is blocked, or when the last terminal outcome is `failed`, `rolled_back` or `recovery_required`. A manifest, compatibility or serving-list failure blocks the gate before it returns. Outcome `failed` is blocking. There is no `failed` stage.
- D-034c. Persistent data is the identity directory, the pointers record and the state-schema marker, snapshotted after migration and before start. The meter epoch hand-off is the journal note `epoch-<txn>`, removed when the transaction completes. `Config.Engine` supplies a migrator that fails a schema change before services stop.
- D-034d. `nodelock.Acquire` takes `flock(LOCK_EX|LOCK_NB)` before it writes pid, boot id and process start time, and keeps the descriptor until `Release`. Stale detection compares boot id, pid and `/proc/<pid>/stat` field 22, and does not steal a held lock. A held lock with a stale record returns `UPDATE_BUSY` and names the reason. `Run`, `Recover`, `Flush` and `Retain` acquire the lock at entry.
- D-034e. A non-empty `allowed_release_ids` is a fail-closed intersection with `serving_release_ids`. Rollback does not override `SchemaReadable=false`. The health-check cap goes through rollback. `versionAtLeast` is SemVer 2.0.0, including pre-release ordering.
- D-034f. `.partial.meta` is written when the success headers arrive. Manifest downloads are capped at `canonjson.MaxBytes`. A known `Content-Length` must match the bytes written. A `206` with a different ETag restarts from byte zero. A `200` to a `Range` request is kept as the full representation. Archives have an entry cap. `MaxBytes` caps extracted file bytes, and the decompressed stream cap is `MaxBytes + MaxEntries*8KiB + 2KiB + 1`. `pathsOverlap` is symmetric and is checked before `RemoveAll`. `checkURL` rejects private and CGNAT ranges, and `DialContext` checks resolved addresses. `ensureSpace` also checks staging.
- D-046. `allowed_artifact_origins` is empty by default. An entry matches a URL when the scheme, host and effective port are equal. The effective port of a URL or entry without an explicit port is the scheme default: 443 for https and 80 for http. A match exempts that origin from the private and CGNAT guard only, and the dial is pinned to the first resolved address of that host. `allow_loopback` does not imply private networks.
- D-047. Release trees contain only regular files and directories. `ExtractArchive` rejects symlinks, hard links and devices. `fvpn-release` rejects them at pack time. A `./` directory entry is the archive root. Any other `.` or `..` segment is rejected.
- D-034g. Usage and flag errors exit 64. Exit 2 means only `ErrMembersBlocked`.
- F-15. `SigningKey.TrustStore` uses `envelope.NewNodeTrustStore`. `fvpn-release verify` uses `envelope.ParseNodeTrustStoreJSON`. `CheckArtifact` rejects duplicate matching platform entries.
- D-053. Isolation, DNS and the tunnel probe come from the running candidate agent, bound to a per-transaction challenge in the journal directory. No config field, environment variable or pre-existing file can mark them passed. The attestation carries `node_id` so the node ids can be compared; the agent's `published` value is `published`, `unpublished` or `disabled`, and the updater never opens the gate from that field. Unknown JSON fields are rejected. The files are regular, mode 0600, not symlinks, and at most 64KiB. The journal directory is private (created as 0700), is not a symlink, and belongs to the effective user. Each check reason belongs to the fixed vocabulary documented in the file contract and is at most 160 bytes. `not_run` is a known status and is `failed` for the updater. `generated_at` must be strictly after `issued_at` and strictly before `expires_at`, and the updater's clock must still be before `expires_at`. A timestamp more than 2s ahead of the updater clock is rejected. Only an all-passed valid answer ends polling early; failed or not_run answers may converge during the wait window. A file present before the challenge is ignored. Equal modification times count as "not after"; a rewrite is a new inode, a later modification time, a different size, or a different SHA-256. `health_json` keeps the latest report and D-062 retains the candidate profile separately in `candidate_health_json`. Reasons go to `txn_events`. The rollback order is stop, then the restored release's challenge, then start. The wait, poll and TTL above are 待實測. The 8-attempt and 3-rollback caps stay.
