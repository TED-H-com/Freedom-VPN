# Ubuntu node installer

`fvpn-node-install` is the host installer for one Freedom VPN exit node (§6.3, PKG01, §18.2). The supported baseline is Ubuntu 24.04 LTS on amd64 or arm64. Any other OS, version, or architecture is refused with exit 4 and `UNSUPPORTED_PLATFORM`.

The binary lives in the [signed node release](../updates/release-process.md) next to `fvpn-agent`, `fvpn-updater`, and `fvpn-watchdog`. `deploy/node/install.sh` is only a download bootstrap. It does not enroll a node, install packages, or keep a secret.

The six [public distribution archives](../../packaging/distribution/VERIFY.md) cover the central server and desktop clients. Use dedicated TEST ONLY signing keys for isolated staging node releases.

For a failed start, interrupted re-enrollment or ownership refusal, see [installer troubleshooting](install-troubleshooting.md).

## Verified download (§18.2, PKG01)

The release pipeline replaces `@@INSTALLER_SHA256@@` and `@@TRUST_ROOT@@` in `deploy/node/install.sh` before it publishes the script. A placeholder pin or a missing trust root is refused before any download.

```sh
install.sh \
  --manifest-url https://releases.example/r/<release_id>/manifest.json \
  --artifact-url https://releases.example/r/<release_id>/ubuntu-24.04-amd64.tar.zst \
  --out /var/tmp/fvpn-release \
  -- install --manifest /var/tmp/fvpn-release/manifest.json \
       --artifact /var/tmp/fvpn-release/artifact.tar.zst \
       --trust /var/tmp/fvpn-release/trust.json \
       --trust-bundle /var/tmp/fvpn-release/node-trust.json \
       --desired-trust /var/tmp/fvpn-release/node-trust.json \
       ...
```

Here `node-trust.json` is the central `fvpn-vault export-trust` output, delivered
through an already authenticated channel. Use an export containing the central
desired-state public key as well as the lease and recovery keys. Supply it to
`--trust-bundle`; omitting `--desired-trust` copies that bundle byte for byte.
The example supplies it explicitly to both flags. On every `install`, including
an `already_current` rerun, the selected desired trust must be readable, parse as
a node trust store, and contain a non-revoked `desired-state` key whose window
includes the installer clock (`not_before <= now < not_after`). Failure exits
64 before host identification, any host command or host change, and names
`--desired-trust` or, when omitted, `--trust-bundle`. The release verification
root passed to `--trust` need not contain those central keys.
See [Node trust files](#node-trust-files).

The script allows `https` URLs, and `http` only to `127.0.0.1` or `localhost` for a lab. It refuses a path segment of `latest`, a query string, a fragment, and a redirect (`curl` is not given `--location`). It downloads the named manifest envelope and the archive, extracts `fvpn-node-install`, compares that file to the pinned SHA-256, runs `fvpn-node-install verify-archive`, and execs the binary with the operator's arguments. Signature checks stay in `packaging/release`. The script does not invent install flags: repeat the `--out` paths on the `install` command.

`release_id` is a UUID. The installer refuses a `latest` tag in the path, the product version, or a component version (§13.4, §13.9).

## Token intake (§18.2, ENR03)

The enrollment token is never a command-line argument. `--token` and `--token=...` are refused with exit 64 before flag parsing, so the value does not need to be passed in a way that lands in shell history.

Pass `--token-file <path>` or omit it and type the token at the interactive prompt (the prompt reads `/dev/tty` and does not echo). The file must be a regular file, mode exactly `0600`, and not a symlink. After `fvpn-agent enroll` succeeds, the installer shreds the file (overwrite, sync, remove). A failed enrollment leaves the operator's file in place. `FVPN_ENROLLMENT_TOKEN` is stripped from child environments and is not read.

On a rerun, `install` ignores a missing token file only after `node.json` and `agent.db` agree on a committed enrollment. Keep the identity directory and the database together if the request may have reached control. Retry with the original token file. A token typed at the prompt is not retained.

After the WireGuard probe and before asking for a token, a fresh `install` without `node.json` opens a TLS connection to control's enrollment address, `--enroll-url` or else `--control-url`, the way `fvpn-agent enroll` will: directly, without a proxy, trusting only `--server-ca`, with TLS 1.2 or later and 5 seconds each to connect and to finish the handshake. It sends nothing on the connection and closes it. When the connection cannot be opened, `install` exits 5 with `DEPENDENCY_UNAVAILABLE`, names the address and the flag it came from, says why in words (the host name did not resolve, nothing accepts connections there, this host has no route to it, it did not answer in time, something answers there but does not speak TLS, its certificate is signed by an authority `--server-ca` does not name, does not name that host, is expired or not valid for a server or could not be verified, or the TLS handshake failed) and stops before installing files or services. Because the check sends no request, a `--control-url` that leads to the agent listener passes it, and enrollment then names that mistake. If `node.json` already exists, the installer skips the connection test. A pending local enrollment still goes back through the agent, which checks the key and certificate before completing the local transaction. The installer cannot repair a malformed response from control.

When enrollment fails, `fvpn-agent enroll` prints `fvpn-agent: enrollment failed:` and the reason in words, and the installer exits 1. For a refusal, `fvpn-agent enroll` uses only recognized error codes and otherwise reports the HTTP status. For a malformed enrollment reply it reports `control returned an invalid enrollment response` without decoder details. Redirects, malformed status lines or trailers and malformed certificates get the same fixed diagnostic. A malformed reply followed by extra bytes also produces that diagnostic. Enrollment closes the connection after each exchange so trailing bytes stay out of the process log.

控制服務拒絕註冊時，`fvpn-agent enroll` 只採用已知的錯誤碼，否則回報 HTTP 狀態。若註冊回應格式錯誤，只會顯示 `control returned an invalid enrollment response`，不會列出解碼細節。

A recognized refusal explains why enrollment stopped. Control may not know the code, or the code may have expired, been revoked or been used by another install. The node may have been revoked or retired after its code was used, or its current install may still be active. A failure to reach control is named by its kind: the host name in `control_url` did not resolve, nothing accepts connections at the address, the address cannot be reached, control did not answer in time, the address answers without TLS, control's certificate is not signed by an authority in `server_ca_file`, does not name the host or is expired, or `control_url` leads to the agent listener, which asks for a node certificate the machine does not have yet; enroll at the public listener with `--enroll-url`. The reason never includes the enrollment code (`node/agent/enrollfailure.go`).

Before anything reaches control, `fvpn-agent enroll`, `run`, `step` and `status` say in one line what stops them and name the file. An enrollment code that cannot be read names its file, or standard input, and says whether there is no file there, this user may not read it, it is empty or it holds more than one line; nothing was sent to control. A configuration the agent cannot use names `agent.json` and what is wrong: there is no file, it is not valid JSON (with the byte where it stops), a setting holds the wrong kind of value or is one the agent does not know, a required setting is not set, or a value is refused. A missing `host_reserve_bps` keeps its fixed line and exit `64`. A start failure names the boot id file, the node trust bundle, the agent database (including one written by a newer agent release), the server CA, `control_url`, or a running program that is not the release `current` and the updater's journal name as current; `fvpn-updater status -text` says which release the journal records. When enrollment succeeds but the enrollment code file cannot be overwritten and removed, `enroll` exits 1 and says to delete it. None of these lines includes the enrollment code or a library's error text (`node/agent/cmd/fvpn-agent/words.go`).

## What install changes (§6.3)

During the installation transaction, `install` records each reversible change in `/var/lib/vpn-node/install/journal.json` before it makes the change. The record stores the action and the previous value. On failure it restores only that scope.

Order:

1. Identify Ubuntu 24.04 and amd64 or arm64.
2. Require `nft`, `tc`, `conntrack`, `ip`, and `systemctl`. The WireGuard probe chooses a random interface name beginning with `fvw` and attempts deletion only after creation succeeds. If cleanup fails, verify ownership of the named interface and remove it before retrying. The kernel minimum is 待實測. The probe does not load a module.

   WireGuard 探測會隨機產生以 `fvw` 開頭的介面名稱，只有在成功建立介面後才會嘗試刪除。若清理失敗，請您確認訊息中所列介面的歸屬，移除該介面後再試。

3. Require systemd as PID 1 (`/run/systemd/system` or `/proc/1/comm`).
4. Verify the signed manifest, the per-artifact SHA-256, and `release_id` through `packaging/release`.
5. Take `/run/vpn-node/installer.lock` and then `/var/lib/vpn-node/update.lock` (`LOCK_EX|LOCK_NB`). A held lock exits 3 `busy`. Finish a pending first boot before installing. Both `install` and `upgrade` check for unfinished re-enrollment before rolling back an open installation journal.
6. Recover unfinished installation changes, then check the version of any existing `netbird`. A mismatch stops installation with `NETBIRD_VERSION`. Recheck the installed identity, ownership and release.
7. Open the installation journal, check for a forwarding drop-in conflict before changing any units, create the directories below and retain the signed manifest and a verified private copy of the archive. If `netbird` is absent, install `netbird=0.82.0` from `https://pkgs.netbird.io/debian` (`stable`, signed by that repository’s public key). Record the package installation intent after `apt-get update` and before `apt-get install`. Confirm ownership through `dpkg-query` before checking the executable’s version. The installer converts the repository key in a private directory and journals the replacement before publishing the keyring. The upstream `install.sh` is never run. Extract privately and verify the tree before publishing it at `/opt/vpn-node/releases/<release_id>` or reusing an exact match. Stop affected services before switching `current` to `releases/<release_id>`, installing the units and writing configuration. Require a definite `enabled` or `disabled` state before changing enablement and verify each newly enabled unit.

   安裝程式會先取得安裝作業鎖及共用更新鎖。`install` 與 `upgrade` 在回復前都會先確認是否有尚未完成的重新註冊。安裝程式會先復原尚未完成的安裝變更，再檢查 NetBird。若需安裝套件，會在 `apt-get update` 之後、`apt-get install` 之前記錄安裝意圖，並在檢查執行檔版本前，透過 `dpkg-query` 確認套件歸屬。

8. Create `inet fvpn_install` with exactly one empty regular chain `owner` (comment `managed-by=fvpn-node-install`, no hook). The agent and watchdog render `inet fvpn`, including its fail-closed baseline (AT13). Reserve the namespace `fvpn` and create dummy links only for missing names. No addresses or routes are added.
9. Write `install/activation.pending`. Before sending a token, check that the running forwarding value is readable and can be changed if off, that the drop-in directory is writable and that any existing `updater.json`, `installed.json` and forwarding drop-in are readable regular files. If local enrollment has not committed, protect the pending identity and database from rollback and run `fvpn-agent enroll`. Write the updater settings and installation record.
10. After writing the installation record, enable IPv4 forwarding (`/etc/sysctl.d/60-fvpn-node.conf` for later boots and `/proc/sys/net/ipv4/ip_forward` for this boot). Keep a matching `net.ipv4.ip_forward = 1` file. A changed file or a running value other than `0` or `1` stops installation. Journal changes before applying them. The agent’s `inet fvpn` forward rules still decide what crosses the node.
11. Seal the installation, release the update lock and start units that are not already active in this order — `fvpn-baseline.service`, `fvpn-updater-recover.service`, `fvpn-watchdog.service`, `fvpn-agent.service`, `fvpn-netbird.service`, `fvpn-node-netbird-up.service` and `fvpn-updater.timer`. Check activation before marking the installation journal complete. The installer lock spans startup and rollback.
12. Probe the installed release's `fvpn-updater seed --help` and record its exit code and stderr. When available, run `seed --config /etc/vpn-node/updater.json --manifest <retained envelope> --tree <current release tree>`. The updater re-verifies the baseline and records the verified current baseline itself. Seed alone does not advance last-good or prove health. Clear `activation.pending` only after the baseline step succeeds.

Before an update journal exists, `install` can replace an unseeded release with a higher-sequence release. A matching same-release `install` may resume unfinished activation or seeding. Once the updater journal manages the release, use `upgrade` to switch to a higher release sequence.

尚未建立更新日誌時，您可以使用 `install`，以序號較高的版本取代尚未建立基準的版本。重新安裝相同版本且資訊相符的發行套件時，安裝程式可能會繼續尚未完成的服務啟用或基準建立作業。發行版本由更新程式的日誌管理後，請使用 `upgrade` 切換至發行序號較高的版本。

The installer reads update journal schemas 1 and 2 directly before deciding which release is current. Use a matching installer for a newer schema. Preserve the journal if the active release, digest, symlink or transaction state cannot be confirmed. If the first seed failed before recording a current release, a matching `install` can resume with a valid journal that has no update history, even if an older installer already cleared `activation.pending`. An uninitialized journal (schema 0) must be empty, with `activation.pending` still present, no baseline receipt and `current` pointing at the recorded release.

Installation and upgrade check the size and SHA-256 of the archive stream they actually unpack. The release directory, its parents `/opt/vpn-node` and `/opt/vpn-node/releases` and all files and directories under the release must belong to the effective user and allow no group or other writes. Only regular files and directories are accepted in the tree. The installer also checks that unit files and the keyring are regular files before reading them. Restore a verified tree if the installed files differ. Before running installed programs, `check`, `upgrade`, `reenroll`, `firstboot` and rollback restarts check the selected tree against the current journal hash or the matching retained installation archive.

When `upgrade` or a rollback restart needs the retained manifest to verify the tree, it requires a regular file. The installation journal must also be a regular file for recovery and for both forms of `remove`. A named pipe at a required path is refused without waiting for a writer. Restore the original file before retrying.

`upgrade` 或回復作業重新啟動服務時，若需讀取保留的資訊清單來驗證檔案，該清單須是一般檔案。復原作業、`remove` 及 `remove --purge` 讀取的安裝日誌也須是一般檔案。若路徑指向具名管道，安裝程式會直接拒絕，不會等待寫入。請還原原始檔案後再試。

When steps 1 to 3 or the NetBird step stop the install, the last line says what this host is missing and how to get it: every host program that is not installed, with the Ubuntu packages that provide them (`nft` is in `nftables`, `tc` and `ip` are in `iproute2`); why the WireGuard probe failed; that systemd is not process 1; how this host differs from Ubuntu 24.04 on amd64 or arm64; or which NetBird step failed. `ip`, `curl`, `gpg` and `apt-get` print their own reason just above that line. A `netbird` that is already installed at another version is never replaced: put `netbird=0.82.0` in its place or use a host without it.

`host_reserve_bps` is required and has no default (待實測, §8). `--snat` is a non-loopback IPv4 address. Member and uplink names must match `^fv[a-z0-9_-]{1,13}$` and must differ. Defaults are `fvmb0` and `fvup0`.

`--desired-trust` is the node trust store for desired state. When it is omitted,
the installer copies `--trust-bundle` byte for byte to
`/etc/vpn-node/desired-trust.json`. Every `install` checks the selected input
before identifying the host or running any host command: it must be readable,
parse as a node trust store, and contain a non-revoked `desired-state` key valid
at the installer clock in `[not_before, not_after)`. A refusal exits 64 before
any host change and names the selected flag, including on reruns. Verification
remains restricted by key purpose; lease and recovery keys in the bundle cannot
authorize desired state.

The namespace `fvpn` reserves the name. Only its loopback carries the installer’s mark. `node/enforce` programs table `inet fvpn` in the host network namespace, so the data-plane interfaces stay there.

### Interface and namespace ownership

The following commands describe the installer’s checks. Leave creation and marking to the installer. It skips existing names. Each new object starts as an unconfirmed journal entry.

| Step | Dummy link (`NAME` defaults to `fvmb0` or `fvup0`) | Namespace |
|---|---|---|
| Check for an existing name | `ip -o link show` | `ip netns list` |
| Record intent, then create | `ip link add NAME type dummy` | `ip netns add fvpn`, then open and retain the namespace handle |
| Inspect before marking | `ip -j -d link show dev NAME` must show a positive index, dummy type and no alias. Repeat immediately before marking and require the same index, type and empty alias. | `ip -n fvpn -j -d link show dev lo` must show an unmarked loopback. Check that the name still refers to the open namespace. |
| Mark | `ip link set dev NAME alias managed-by=fvpn-node-install` | `ip -n fvpn link set dev lo alias managed-by=fvpn-node-install` |
| Confirm in the journal | Repeat `ip -j -d link show dev NAME` and verify the original index, dummy type and ownership alias. | Repeat `ip -n fvpn -j -d link show dev lo` and verify the alias and namespace binding again. |

A failed check leaves creation unconfirmed. Rollback leaves that object in place. On Ubuntu 24.04 an alias supplied at creation can be missing even when creation succeeds.

Keep other workloads from reusing link or namespace names during installation, rollback or removal because a name can change between the final ownership check and marking or deletion.

安裝、復原或移除期間，請您避免讓其他工作負載重用網路介面或網路命名空間的名稱，因為最後一次確認擁有權後，在標記或刪除物件前，該名稱仍可能改指其他物件。

### Recover preview network objects

Use the verified new installer on the original host only for unmarked dummy links or the `fvpn` namespace recorded by a committed preview installation. Keep `owned.json`, the install journal and its rotated history. Prevent reuse throughout review, marking and removal. A name or creation intent alone cannot prove ownership.

1. Run `fvpn-node-install adopt-preview-network --json`. The review takes the installer locks without changing ownership. Exit 0 with `status=review_required` means **review only**. Compare the listed names, interface indices, link addresses and namespace device/inode with independent host records. Verify exclusive, uninterrupted ownership and no use by another workload. The eligible dummy links must be idle and down. The namespace may have only an unused, down loopback. Stop if evidence is missing, ambiguous or inconsistent.
2. Only after that review, set the shell variable `review_id` to the exact value returned by the review. It binds the approval to this boot, release and observed objects. It cannot establish their history.

   ```sh
   fvpn-node-install adopt-preview-network --confirm-ownership "${review_id:?review required}" --json
   ```

3. Require `status=adopted`. Before the first mark the installer saves the review in `/var/lib/vpn-node/install/preview-network.json` and its ID in `preview-network.id` (both mode `0600`). It sets the ownership aliases, then reads back the entire set before recording success. Run the intended upgrade or removal separately. Adoption grants no package ownership and creates or deletes no links or namespaces.

**If marking stops partway**, keep both files and the installation history. Pending confirmation blocks installation, upgrade, removal and image preparation. Review again on the same boot and confirm only if the ID and bindings still match. After a reboot, a changed binding or a foreign mark, stop and investigate. Never fabricate an alias or delete the receipt to bypass refusal.

**After adoption**, a same-release repair can recreate an object lost on reboot. The installer checks absence, creates the object, marks it and verifies the live result. It saves the new boot and binding under `recreated` before confirming creation in the journal. The confirming journal entry includes the exact creation binding (`preview_creation`). The installer carries active repair bindings in `owned.json` under `preview_creations`. Rollback uses the journal entry even if the ownership file has yet to change or has already been restored. Surviving objects keep their original bindings. A matching name cannot refresh a binding. Keep both review files until cleanup retires the network claims. For missing or inconsistent records, follow [preview recovery](install-troubleshooting.md#a-preview-network-object-has-no-ownership-mark).

預覽版若留下未標記的虛擬介面或 `fvpn` 命名空間，請先執行上述檢視指令。`review_required` 僅代表可供核對。請另查主機紀錄，確定物件自建立以來都屬於這次安裝、未被重用且目前閒置，才可用該次 `review_id` 確認。確認中斷時請保留 `preview-network.json`、`preview-network.id` 與安裝日誌。若已重開機或物件有變更，請停止並查明原因。看到 `adopted` 後再另行升級或移除。接管完成後，若同版本修復重新建立了已消失的物件，安裝程式會驗證並在 `recreated` 記錄新物件與該次開機的識別資料。確認建立時會把同一份識別資料寫入日誌的 `preview_creation`，供回復時核對。`owned.json` 的 `preview_creations` 保留尚未清除的重建紀錄。其餘物件仍須符合原紀錄。

### Node trust files

These are the installer-generated paths. If configuration has been customized,
follow `trust_bundle` in `agent.json` and `release_trust` / `desired_trust` in
`updater.json` to the actual files. All three use the node trust store format
accepted by `envelope.ParseNodeTrustStoreJSON`. Keys have separate purposes;
loading a release-only store does not authorize a desired-state signature.

| Installed file | Installer input | Reader and when read | Required key purposes for that reader | Failed verification |
|---|---|---|---|---|
| `/etc/vpn-node/trust.json` | `--trust-bundle` | `fvpn-agent`, once when its engine starts (`trust_bundle`). The usage store receives the same in-memory trust. | `desired-state` for desired state/policy, `lease` for serving leases, `recovery` for usage checkpoints. | The agent rejects invalid desired state or leases; previously accepted authorization can remain in force until its validity checks fail. Without valid authorization, member forwarding stays off. An invalid recovery checkpoint is rejected without adopting it. |
| `/etc/vpn-node/release-trust.json` | `--trust` | `fvpn-updater`, when each invocation builds its engine (`release_trust`). | `release` for release manifests, including seed and rollback verification. | The release fails verification (`KeyUntrusted` or `SignatureInvalid` for key/signature failures) and cannot be accepted as a verified candidate or rollback target. |
| `/etc/vpn-node/desired-trust.json` | `--desired-trust`; if omitted, a byte-for-byte copy of `--trust-bundle`. Every `install` checks readability, node trust store parsing and a non-revoked `desired-state` key valid at its clock in `[not_before, not_after)`; failure exits 64 before any host command or change. | `fvpn-updater`, when each invocation builds its engine (`desired_trust`); the loaded store verifies each desired-state read. | `desired-state`, including the central key signing the desired-state envelope. | `WorkFromEnvelope` returns permanent `KeyUntrusted` or `SignatureInvalid`; `GuardSource` calls `Gate.Block` to block member forwarding. A verified state with no update job (`ErrNoWork`) does not trigger this block. |

Replacing a file is not proof that its reader adopted it. The agent does not
reload trust on SIGHUP: that signal reloads resolver credentials only. Restart
`fvpn-agent.service` after replacing its trust file. The regular updater is a oneshot
started by `fvpn-updater.timer`; its next invocation reads both configured trust
files. For prompt adoption, let an active invocation finish, then start
`fvpn-updater.service` again. Restarting the timer is unnecessary, and replacing
a file does not change the trust held by an already running updater.

After a central change, export fresh trust with `fvpn-vault export-trust`,
authenticate its delivery, and replace the following node files with that
export, preserving the old public records, capped validity windows and
revocations included in it:

| Central change | Node files to replace | Process action |
|---|---|---|
| Rotate or revoke `desired-state` | `trust.json` and `desired-trust.json` | Restart the agent; run a fresh updater invocation. Both readers need the change. |
| Rotate or revoke `lease` | `trust.json` | Restart the agent. |
| Rotate or revoke `recovery` | `trust.json` | Restart the agent, which also rebuilds its usage store. |
| Apply a release trust update (including release-root addition, retirement or revocation) | `release-trust.json` | Run a fresh updater invocation. Nodes consume the exported store, not the signed release trust update envelope. |
| Rotate or revoke `ledger-epoch` | None | No node process action; this purpose is central-only and excluded from node exports. |

Replace each complete file atomically. There is no required order between the
separate files, but a desired-state rollout is incomplete until both readers
have adopted the export. An updater still holding old desired trust can block
when the restarted agent writes desired state signed by the new key.
Central rotation selects the new signer immediately;
old-key overlap does not make a node trust the new key. Revocations likewise
take effect at a reader only after it adopts the changed store. Confirm actual
verification on the node before continuing the [central rotation runbook](../pki/rotation.md).
A successful signature check alone does not authorize forwarding or clear all
updater blocks. An installer `upgrade` does not refresh these trust files, and
an `already_current` install rerun is not a trust rollout mechanism.

Nodes installed by an earlier installer without `--desired-trust` still have a
copy of `--trust` in `desired-trust.json`. An `upgrade` or `already_current`
install rerun does not rewrite their trust files, even when the new input check
passes. To repair such
a node, authenticate a fresh central `fvpn-vault export-trust` export containing
the desired-state key, atomically replace `desired-trust.json` with it, and
start a fresh updater invocation after any active invocation finishes, as for
desired-state rotation above. If the agent's `trust.json` also needs the new
export, replace it and restart the agent too.

### Authenticated updater reporting (F10-02, §13.6, §13.10.3)

`--control-url` and `--server-ca` are required operator-provisioned inputs.
The URL must be an HTTPS origin, for example `https://control.example.com:443`
(an optional trailing `/` is normalized). Credentials, path prefixes, queries,
fragments, invalid ports, metadata and forbidden literal addresses are refused.
The CA must be a readable PEM certificate bundle. Enrollment authenticates that
server with this CA before the installer writes the node's updater config.
No production hostname or separate reporting host is invented.

`--enroll-url` is optional. Control serves enrollment on its public listener
and every later agent route on the agent mTLS listener, and each listener
refuses the other's routes. Give the agent listener as `--control-url` and the
public listener as `--enroll-url`, for example
`--enroll-url https://control.example.com:8443 --control-url https://control.example.com:9443`.
The enroll URL follows the same origin rules, and a refused value exits 64
before host changes. When it differs from the control URL, the installer runs
`fvpn-agent enroll` with a copy of `agent.json` whose `control_url` is the
enroll origin (`packaging/installer/enroll.go:30`). The copy holds no secret,
sits in a new private temporary directory and is removed when enrollment
returns. `agent.json` and `updater.json` keep the control URL. The server CA
must authenticate both listeners. Without `--enroll-url`, enrollment uses
`agent.json` as before.

The installer records the enroll origin as `enroll_url` in
`/etc/vpn-node/firstboot.json`, so `reenroll` and first boot enroll at the same
place. An `install` rerun records the `--enroll-url` it is given and clears the record
when the flag is absent, so pass the same value on every rerun. A damaged
`firstboot.json` stops a new `reenroll` before retirement and first boot
before enrollment. First boot can initialize the machine ID before reading
that file. After enrollment commits, pending activation can resume without
rereading the token settings.

The generated `/etc/vpn-node/updater.json` contains:

| Field | Authenticated/configured source |
|---|---|
| `result_url` | Validated control origin plus the contract route `/api/v1/agent/update-results` (`POST`). |
| `mtls_ca` | `/etc/vpn-node/ca.pem`, copied from `--server-ca`, the same server trust as the agent. |
| `mtls_cert`, `mtls_key` | Enrolled node files `/var/lib/vpn-node/identity/cert.pem` and `key.pem`; the key stays on the node. |
| `allowed_artifact_origins` | Exactly the supplied control origin, including its port. The updater uses this existing field for both result delivery and artifacts. It permits private/CGNAT addresses only at this origin; it is not a subnet wildcard. |
| `allow_loopback` | False by default. `install --allow-loopback` is **TEST ONLY** for an isolated HTTPS lab control. This flag, `--fault-after` and `FVPN_INSTALL_SERVICE_MANAGER=file` require the disposable installer image with `container=docker` and `FVPN_INSTALL_LAB=1`. Never mount production state or keys into this lab. |

The enrollment response's `identity/ca.pem` is the **node certificate issuer**;
it need not be the HTTPS server issuer and is not used as the result sink's
server trust. Re-enrollment changes the client identity while preserving the
reporting origin and server CA. Updater URL/dial checks and TLS hostname checks
remain in force, including DNS-resolved-address checks and URL checks on redirects.
Only the control origin is provisioned here: artifact mirrors needing other
private origins require explicit operator configuration of the existing updater
allowlist; the installer does not discover them from arbitrary URLs.

Missing/invalid origin or CA input exits 64 before host changes. The installer
never emits an empty result endpoint or chooses local-only reporting. A missing
CA file at runtime prevents updater engine construction; the wrong CA fails TLS
delivery and retains the durable result for retry. Local apply/seed success is
not central acceptance. `fvpn-updater flush --config /etc/vpn-node/updater.json`
sends pending results using the rendered configuration; only the received ACK
records central acceptance. No endpoint/CA editing step is required.

A same-release install rerun repairs pre-F10-02 reporting fields and server CA
under the install journal/shared lock, including the `already_current` path.
It restores the reporting allowlist to the supplied control origin and preserves
unrelated updater fields, node identity, boot-fallback absence, usage and updater
journal. Reapply any deliberately configured private artifact-mirror origins
when reprovisioning with `install`. A second identical rerun leaves these public
configuration files unchanged. [Follow-up 7](install-followup7-2026-10-31.md)
records the actual generated-config mTLS delivery test and external acceptance.

With `allow_loopback` enabled, `fvpn-updater` prints this line once on standard error when `run`, `recover`, `flush`, `apply` or `seed` loads the configuration. The `status` command prints no notice.

`TEST ONLY. allow_loopback requires a separate lab journal, release tree and trust directory.`

### Re-run (§6.3, AT07)

A second `install` of the same `release_id` and the same manifest digest, with a committed identity, completed activation, matching tree, units, directory modes and `agent.json`, and intact forwarding settings, prints `already_current` and exits 0 if the baseline step succeeds. It does not restart units or change identity or `usage.db`. It reconciles the hookless installer marker and removes the legacy empty `inet fvpn owner` chain, then repeats the baseline probe/seed; the updater must treat the same verified baseline as idempotent and refuse a journal with different content.

The same `release_id` with a different manifest digest is `IMMUTABLE` (exit 1). An equal or lower `release_sequence` with a different id is `DOWNGRADE` (exit 1). When a direct replacement is allowed before the first update journal, the installer changes the binaries, units and `current` and keeps a committed identity. A same-release run that finds a missing unit or a drifted directory mode prints `repaired`, restores those files and modes, and leaves identity bytes in place. A rerun can repair forwarding that reads `0` or recreate a missing `60-fvpn-node.conf`. It refuses a conflicting file before enrollment.

`--dns-config <file>` gives install the agent's `dns` object ([node DNS configuration](README.md#config-example)). The file must be a regular file of at most 64 KiB holding one JSON `dns` object, decoded strictly (`packaging/installer/agentdns.go:54`). Before any host change, install loads the rendered `agent.json` with the agent's own loader. A file the agent would refuse, such as an unknown field, a target that is not host-local, or a resolver without credentials, stops the run with exit 64 and leaves the host and `agent.json` as they were. A same-release rerun whose `--dns-config` changes the object prints `repaired`: it stops `fvpn-agent.service`, writes the new `agent.json` and starts the agent again. The same file again prints `already_current` and restarts nothing.

Without `--dns-config`, every rerun, including a newer release, carries the installed `dns` object into the `agent.json` it renders (`packaging/installer/agentdns.go:21`). A `dns` object added to `/etc/vpn-node/agent.json` by hand is kept the same way. The fast path compares the decoded configuration, so a hand edit that only adds `dns` or changes formatting still reports `already_current` and leaves the file untouched. A carried `dns` object the agent would refuse stops the rerun with exit 1 before any host change and leaves `agent.json` as it was. Fix or remove the object and run install again. A hand edit to `dns` needs an agent restart; a rerun that takes the fast path does not restart the agent.

### Ownership marker migration (D-116)

`inet fvpn` belongs to `node/enforce`; its exact chain set is `forward`, `input`, `output`, and `postrouting`. The installer adds no objects there. The separate `inet fvpn_install` table contains only the empty, hookless `owner` chain. A regular chain outside `inet fvpn` does not intercept packets and is tolerated by the strict foreign-chain verifier.

`install`, including `already_current`, and `upgrade` create the marker if absent and migrate follow-up 3 installations under the shared update lock. Migration deletes only the empty regular `inet fvpn owner` chain with the exact installer comment. An unexpected hook, comment, rule, or extra object in the marker table is refused with `NFT_MARKER`; the installer does not flush or repair unfamiliar objects. Subsequent runs keep the same single marker and leave all rendered rules intact. Migration is forward-only: rollback never recreates the incompatible fifth chain. Old journal records naming `inet fvpn` no longer authorize deleting that table.

The marker is runtime ownership evidence, not a forwarding gate. Reboot clears kernel nft state; `check` reports an absent marker without classifying that alone as drift, and the next install/rerun or upgrade recreates it. The agent/watchdog recreate their own baseline independently. See [follow-up 4 implementation evidence](install-followup4-2026-10-31.md).

**ENR-05 serving evidence is now available:** [devstack 18, run `09cb1198`](../e2e/runs/2026-10-31/followup18/README.md) proves installer-driven migration of the exact follow-up 3 marker, strict serving verification, native member traffic, held nonzero usage and service restoration on the D-116 installer node. Sequence 2 / ACK 1 retains one event with 1,376 upload / 1,001 download bytes across the wrapper; ledger hashes and raw CLI snapshots match. Services, fresh serving heartbeat and TCP/UDP traffic return; releasing the hold reaches sequence/ACK 3. The campaign is **13 pass / 0 blocked / 1 fail**, exit 1: its serving-node upgrade handshake failed on source `84b6a342`, before #307/#310. These scoped passes do not turn that upgrade into a success. [Follow-up 6](install-followup6-2026-10-31.md) records the evidence boundaries and devstack 19 hand-off.

## check

`check` is read-only. It does not take the lock. `--json` prints one JSON object; without it, the same fields are text. Exit 0 is `healthy`. Exit 2 is `drifted`, with a single line and no stack trace.

Without `--json`, each drift on the `drifts:` line is followed by an indented line that says in words what it means. For a missing directory, a changed directory mode, changed unit files, the IPv4 forwarding drift and an old ownership marker, that line suggests running the same install command again with the installed release and the same flags. Review and move aside a changed forwarding drop-in first. It says so only while the release `check` expects is the one install recorded; once the updater has moved the node to another release, it points to `fvpn-updater status` instead. A service that is not running points to its `journalctl -u` log, and a failed update or a recovery-required journal points to `fvpn-updater status`. An `updater_journal` drift says why `check` could not read which release the updater serves: the selected tree cannot be verified, the journal is missing after the updater took its baseline, `fvpn-updater status` stopped, did not print JSON or named a current release that is not a release ID, or the journal records no current release. The `not_installed`, `current` and `pending_release` reasons say whether the install record, the current release link or the upgrade hand-off is missing, could not be read and why, or is not JSON, and for the link, where it leads instead. A `units` reason names the unit files that are missing, changed or unreadable in `/etc/systemd/system`, and a copy in the release that `check` could not read. A `directory` reason says whether the directory is missing, something else is at its path, or a file stands above it; an `identity` reason says when `check` could not look for `node.json`; an `ip_forward` reason says whether the running value is off or could not be read and whether the drop-in in `/etc/sysctl.d` is missing, changed or unreadable; and a `netbird` reason says whether no `netbird` command was found or `netbird version` failed or printed nothing. `--json` keeps the drift codes alone (`packaging/installer/checkwords.go`).

It reports OS and arch, the current `release_id` and its manifest digest when available, unit states, directory modes, the lock holder when the recorded pid is alive, whether identity exists and which incarnation `node.json` carries, whether `usage.db` exists (never its contents), the NetBird client version and whether `netbird status` contains `Management: Connected`, the pending record (including `manifest_path` and `request_id`), the recorded baseline result and probe exit code/stderr, the marker table name/presence and legacy-owner presence (`installer_marker`), and the drift list. A legacy or malformed marker is drift. The baseline result records the last installer attempt, not a fresh journal health check.

`installed.json` is the install-time record, exposed as `install_record`. When a journal exists, `check` verifies the selected tree and invokes the installed updater's read-only `status --journal` snapshot and uses `current_release_id` to check the live symlink and unit templates (`release_source: updater_journal`). A successful updater switch does not rewrite installation history or cause a false `current` mismatch. `manifest_sha256` is omitted when status cannot supply the current digest; the old digest remains only in `install_record`. Missing or unreadable seeded journals, invalid current IDs, a recovery-required latch, and an actual pointer mismatch remain drift. A pre-seed legacy install falls back to `installed.json`. A check during an update may observe temporary drift; retry after the updater's terminal result.

A `units` drift can also indicate a missing, changed or unclaimed boot checker or baseline. Resolve [ownership](#units) before attempting repair.

`check` exposes the terminal `updater.state` and `recovery_required` in JSON and text. A sealed failed attempt can leave the current installation consistent, so layout `healthy` alone does not mean the update succeeded. Read `fvpn-updater status` for the terminal state/stage and health; `apply` stderr includes the failed outcome and error code. `fvpn-updater status -text` says the same snapshot in words.

IPv4 forwarding that reads `0`, or a missing or changed `/etc/sysctl.d/60-fvpn-node.conf`, is the drift `ip_forward`. A management disconnect is reported and is not, by itself, drift. The updater oneshot is normally `inactive` between timer fires. Both `failed` and `unknown` count as drift. Check `systemctl status fvpn-updater.service` before continuing. `fvpn-node-firstboot` is not required to be active after enrollment.

`check` does not open `agent.db`. To see what the agent itself has recorded, run `/opt/vpn-node/current/fvpn-agent status -config /etc/vpn-node/agent.json`. It prints one labeled line per subject, in words: whether the node has enrolled (its node and install IDs) or an enrollment request still waits for control, the certificate serial and expiry, whether control revoked the node or its clone check froze the identity, the desired-state generation the agent holds and the one it last applied, the serving lease, what the newest observation report found (member forwarding on or off, why it is off, and which checks failed or did not run), and how many reports wait for control or were refused as conflicting. A recorded time already behind the host clock is marked as passed; the agent itself judges deadlines by its time anchor. The command opens the database read-only and never writes, migrates or creates it. While the agent runs, it reads the agent's last commit through the WAL; after a clean stop it creates no `-wal` or `-shm` file, so it also works on a full disk (§17.1). It exits 0, with one `database:` line saying the node has not enrolled, when there is no `agent.db`; 2 for a usage error; 64 when `host_reserve_bps` is missing; and 1 when the database cannot be read (`node/agent/cmd/fvpn-agent/status.go`).

## upgrade

On nodes that predate the [boot checks](#units), use the new installer and a compatible signed node release before changing identity. Updater-only release switches cannot install systemd units. A normal upgrade installs the boot helper and both units, reloads systemd, verifies the loaded files and enables the baseline before handing off to the updater. Staging does not restart a running NetBird daemon.

The installer journals these changes. If it cannot verify and enable protection, it attempts to restore the previous files and makes no handoff. If writing the pending release fails after the first verified migration, the new protection stays in place. When replacing an already verified and enabled set, rollback can restore the previous set instead. Check the journal and updater status before retrying.

Ordinary `upgrade` verifies the signed release, checks for unfinished re-enrollment, reconciles an open install journal and compares the release sequence with the current release under both locks, before extraction or staging. A lower sequence, or an equal sequence with a different release ID, returns `DOWNGRADE` / exit 1 without changing the release trees, staging files, pending record or marker. The same release ID with a different manifest returns `IMMUTABLE`. After an updater switch, the active release sequence comes from its digest-checked journal envelope; `installed.json` remains install history. Unreadable current-release evidence is refused.

For an eligible release, `upgrade` verifies the current tree, stages a private archive copy, extracts from that copy and writes `/var/lib/vpn-node/update-staging/pending-release.json` (mode 0600). The existing fields remain: `release_id`, `manifest_sha256`, `artifact_path`, `tree_path`, `updater_command`. It adds `manifest_path`, pointing to the verified signed envelope retained as `<release_id>.manifest.json` beside the archive, and `request_id`, a fresh UUID for every invocation (D-080, D-089).

For a normal upgrade the installer leaves `current` unchanged. It releases the shared lock and starts `fvpn-updater.service`. The updater consumes the record on its next `run`, or explicitly with:

```sh
/opt/vpn-node/current/fvpn-updater apply --config /etc/vpn-node/updater.json \
  --pending /var/lib/vpn-node/update-staging/pending-release.json
/opt/vpn-node/current/fvpn-updater status --config /etc/vpn-node/updater.json
```

The updater re-verifies the envelope and its private snapshot of the archive, extracts the candidate itself, then uses its journaled verify/switch/restart/health/rollback path (§13.4–§13.7). `tree_path` and `updater_command` are informational, never authoritative inputs to installation. Replaying identical record bytes is idempotent. Running `upgrade` again writes a fresh `request_id`, but D-110 binds the updater job to the release, manifest digest and incarnation. Identical record replay keeps the same terminal job and sealed result; changed record bytes for that identity are refused. A different request ID alone does not create new work. A missing desired-state file is no work and exits 0; an installer job alone never authorizes member forwarding.

`staged` describes the installer hand-off, not completion. Inspect `fvpn-updater status` for the installer-sourced job and outcome; the automatic service run may already have consumed the pending file when `upgrade` returns. A held lock exits 3 `busy` before staging.

The updater supports `seed`. `install` and `reenroll` invoke the installed binary with the retained signed envelope and resolved current tree. `install/baseline.json` records the command exit and stderr; `fvpn-updater status` independently exposes `seeded_baseline`. Seeding authenticates the archive and compares the entire live tree; it does not claim dataplane health or authorize forwarding. The seed diagnostic skips blank lines and `TEST ONLY.` notices to show the first reason. A seed refusal returns `baseline_failed` after the installation has completed. It does not roll back the installed tree or rewrite existing updater evidence. `check` reports the failed baseline and any live/journal mismatch. Use journaled `upgrade` for an established baseline.

If seeding fails after activation, preserve `install/baseline.json` and the update journal. Correct the reported error and rerun `install` with the same signed release and archive. This also applies to a failed first seed. The installer checks the release ID, manifest digest and `current` link before resuming.

Initial and same-release installs retain the verified archive before seed; see the updater's [Offline installation paragraph](../updates/node-updater.md#installer-hand-off-d-080-d-089-d-110) for retention, offline seed scope and missing/invalid-cache recovery. Cost: the compressed size of each distinct retained archive, plus a temporary copy while staging or repairing it; the updater also needs scratch space for its own archive snapshot and reference extraction. Keep the archive while offline reseeding is required.

Installer-sourced results are supported centrally. Local `status` does not prove central acceptance. The real agent writes `state/meter.checkpoint` after verified withdrawal and durable finalization for the updater's exact latch UUID, echoed as `barrier_id` (D-125). The updater requires byte equality with its persisted block identity within the original boot/deadline before stopping services and switching releases; a legacy or unrelated checkpoint cannot authorize a switch. Final candidate health requires signed desired-state/lease responses, the candidate's challenge-bound attestation and reachable probe targets. A missing checkpoint or failed health check remains a failure; never manufacture either result.

[Follow-up 5](install-followup5-2026-10-31.md) passed the full privileged suite, including the real checkpoint, journaled switch and all five candidate health checks. Its isolated unpublished-node fixture uses signed fake control, a real TCP listener and TEST ONLY NetBird management/relay status. It does not establish native member traffic, central result acceptance or physical arm64 execution. Stopping the listener independently proves that real candidate health fails closed.

[Follow-up 6](install-followup6-2026-10-31.md) consumes #307/#310/#320/#323 with the real agent and FileMeter, verifies the successful receipt's post-block accounting, and exercises post-switch revoke/re-enrollment and seed across caller umasks. Both local follow-ups remain installer-side evidence. Devstack 19 must separately prove the upgrade starting from a genuinely serving node on the combined source.

<a id="temporary-updater-contract-retire-after-follow-up-15--agent-core-follow-up-24"></a>

### Repair boot protection only

If a pending re-enrollment prevents a normal upgrade and activation cannot continue with the old units, preserve `reenroll.pending`, the identity files, usage and installer history. Use the **new** verified installer. Set `manifest`, `artifact` and `trust` to the signed node manifest, matching archive and trusted release keys.

```sh
fvpn-node-install upgrade --repair-boot-only --manifest "$manifest" --artifact "$artifact" --trust "$trust" --json
```

Require `status=boot_repaired`. Repair checks the signature, current tree, release sequence and local records. It can retain the archive and extracted release, install the helper and units and enable the baseline. It does not write a pending release, change `current`, start the updater, consume a token or complete enrollment. For an accepted original identity, [resume activation](#reenroll-62-at07) at the recorded path and address with the consumed token absent. Boot repair cannot add the database guard to an older agent. If the pending operation requires an identity move and the active agent lacks that guard, [preserve state and involve the operator](install-troubleshooting.md#re-enrollment-stopped).

If `boot-ownership.json` records `fvpn-netbird.service`, repair can restore a missing unit. It refuses an existing replacement whose digest or ownership checks fail. It checks before rotating the journal and again before writing boot files. The verified archive and extracted release may already be cached. Preserve the conflicting unit and investigate who owns it before retrying.

If rollback stops during a write, preserve the install journal and its backups. Each file is restored by atomic rename. A power interruption can still leave the helper, units and ownership record from different revisions. Fix the storage problem and rerun the interrupted operation so the journal can finish recovery. Keep forwarding closed until the checks pass.

Finish an unrelated open install or pending [preview adoption](#recover-preview-network-objects) separately. Only explicit repair can recognize an older, unclaimed boot-unit pair. Both files must match the legacy form derived from the signed units. The helper and ownership record must be absent and a trusted committed installer journal must show writes of both units, including creation of a previously absent baseline. Preserve rotated journals. With missing evidence or custom files, stop and reconcile ownership. Do not replace a custom service or fabricate a claim.

若重新註冊尚未完成，舊版開機防護又使啟用無法繼續，請保留身分、用量與安裝日誌，用已驗證的新版安裝程式及相容的已簽署節點套件執行上方修復指令。`boot_repaired` 僅表示已修復開機防護，不會切換版本或耗用權杖。若原節點身分已獲接受，請確認已耗用的權杖檔案不在原路徑，沿用原路徑及位址接續啟用。修復無法替舊版代理程式加上資料庫防護。若還需移動身分但目前版本不相容，請保留現況並洽維運人員。修復可補回遺失的服務單元。若已記錄的 NetBird 單元遭替換，或無法證明擁有權，請保留檔案並核對紀錄。回復作業逐一替換檔案，若中斷請保留日誌與備份，排除儲存問題後重試原作業。

### Updater extraction and terminal results

Extraction modes are independent of the caller's umask (F9-02): the release root and nested directories are explicitly 0755; regular files retain the archive permission bits, with zero defaulting to 0644. Installer extraction and updater seed use the same extractor. Standalone seed no longer needs a matching umask. Seed still refuses permission drift. On a mismatch, preserve signed-reference and resolved-current file/mode inventories before any remediation; a successful seed must not be manufactured by repairing the tree during verification.

Devstack 18's candidate run `8a1124a1` passed the switch/health stage but failed subsequent reenrollment with `HASH_MISMATCH`. [Updater 17's diagnosis](../updates/node-updater.md#post-upgrade-seed-diagnosis--2026-10-31) reproduces the divergence only with the historical pre-#307 extractor. `baseline.go` resolves the current release and delegates the full tree check; the previous release, current symlink and state sidecars are outside the hashed subtree. No additional installer product fix is established. The old run remains failure evidence; the fresh follow-up 6 test consumes explicit-mode extraction without tree repair or a weaker hash check.

Initial `apply` and replay of an already sealed nondestructive final-sample failure exit 1 and print `outcome=failed` with the stored error code; `recover` of that blocked failure exits 2. Destructive recovery-required failures retain exit 2. Exit 2 is the forwarding-blocked sentinel (`ErrMembersBlocked`), not candidate success. Replay does not change the job or sealed receipt. A verified rollback has the distinct `rolled_back` outcome; it is not a successful candidate update.

Both packaged updater units accept exits 0 and 2 as systemd success (`SuccessExitStatus=0 2`); exit 1 fails the unit. The timer invokes the same updater service. Service-start acceptance therefore does not prove update success or permit forwarding. Inspect terminal journal state and health after the service finishes; `check` also treats a failed updater unit or recovery-required state as drift. The [merged updater contract](../updates/node-updater.md) defines these outcomes; [follow-up 4](install-followup4-2026-10-31.md) preserves the prior failures as history.

## remove

Both `remove` and `remove --purge` return success and report that nothing is installed on an empty host. After first-boot enrollment commits, ordinary removal clears the pending activation marker so `install` can restore the services without another enrollment.

在從未安裝節點的主機上，`remove` 與 `remove --purge` 都會成功結束，並指出尚未安裝任何項目。首次開機註冊完成後，一般移除作業會清除尚未完成的啟用標記，讓您可以透過 `install` 還原服務，無須再次註冊。

For an installed node, `remove` takes both locks. Both modes refuse an open or unreadable installation journal. Rerun the interrupted `install` to reconcile an open journal. For unfinished re-enrollment, follow the [re-enrollment recovery steps](#reenroll-62-at07). Cleanup of units and network objects requires complete ownership evidence. After requesting a stop, the installer accepts `inactive` or `failed` from a successful state query as proof that the unit has stopped. A failed query, an empty answer or any other state (including `unknown`) stops the cleanup. Once the stop is confirmed, the installer disables the unit and deletes its file before moving to the next unit. If a check or deletion fails, it names the unit and the work left. A failed disable leaves the file in place for retry. A failed `systemctl daemon-reload` after deletion is reported but cleanup continues.

If a unit file is missing and disable fails, removal needs systemd to confirm the unit is absent. If systemd still lists a unit as `failed` after `remove` deletes its file, you can run `install` again without `systemctl reset-failed`. An unknown updater state is drift, while `inactive` between timer runs is normal.

安裝程式要求停止服務後，只有在成功查詢到服務狀態為 `inactive` 或 `failed` 時，才視為服務已停止。若查詢失敗、未回傳狀態或回傳其他狀態（包括 `unknown`），清理作業就會停止。確認停止後，安裝程式才會停用該服務單元並刪除其檔案，再處理下一個單元。若服務單元檔案遺失且停用失敗，移除程序須由 systemd 確認該單元不存在。若 `remove` 刪除單元檔案後，systemd 仍將該單元列為 `failed`，您可以直接再次執行 `install`，無須執行 `systemctl reset-failed`。若無法確認更新程式的狀態，檢查結果會顯示狀態偏差。兩次排程執行之間顯示 `inactive` 屬正常情形。

Both removal modes verify ownership before touching the baseline and delete the owned helper and its ownership record after removing the units. A custom or unclaimed baseline or helper blocks removal, including purge. After the units, removal checks the exact hookless `inet fvpn_install` marker and refuses unexpected contents. It processes only recorded claims in `/var/lib/vpn-node/install/owned.json`, checking dummy type and alias, interface index or namespace binding and subsequent absence. It saves the remaining claims as cleanup proceeds. Neither removal nor purge deletes the agent’s `inet fvpn` table or chains, even with legacy `created_table` evidence.

Older installers left dummy links and network namespaces unmarked, so removal can stop after deleting the service units if those objects are still present.

舊版安裝程式建立的虛擬網路介面（dummy）和網路命名空間沒有擁有權標記，如果這些物件仍存在，移除程序可能在刪除服務單元後停止。

Preserve `owned.json` and the installation journal. For eligible unmarked objects, follow [preview recovery](#recover-preview-network-objects), then repeat the original removal command with the same purge choice. Leave uncertain objects untouched.

請保留 `owned.json` 和安裝日誌。未標記物件若符合條件，請依[預覽版復原步驟](#recover-preview-network-objects)核對，完成後再依原先的清除選項重試移除。擁有權不明時請勿變更。

`remove` deletes `/etc/sysctl.d/60-fvpn-node.conf` only when the installer created it and the file still holds the installer's text, and sets IPv4 forwarding back to `0` only when the installer was the one that turned it on (`created_sysctl_file` and `enabled_ip_forward` in `owned.json`). A host that already forwarded before install keeps forwarding.

Review and move aside a changed `60-fvpn-node.conf` before retrying installation. A missing file can be recreated. If cleanup was interrupted and forwarding is on again, check which workloads need it and restore 0 only when safe before retrying. Recover an open installation journal by rerunning `install`, and restore a lost or incomplete `owned.json` from this node's verified backup before removal.

如果 `60-fvpn-node.conf` 已變更，請您先檢查並移開該檔案，再重試安裝。安裝程式可以重建遺失的檔案。若清理中斷後又啟用了封包轉送，請先確認哪些工作負載需要轉送，確定安全後才將設定還原為 0 並重試。若安裝日誌顯示作業尚未完成，請重新執行 `install`。若 `owned.json` 遺失或不完整，請先從此節點經驗證的備份還原，再執行移除。

Without `--purge`, identity, `usage.db`, and `/var/lib/vpn-node/update-journal` stay. The message says they were kept. `--purge` deletes those trees and reports their removal. Retired identity under `identity.retired/` is removed only with `--purge`.

Ordinary removal clears `/var/lib/vpn-node/firstboot.pending` after network cleanup only if the local database confirms enrollment. If enrollment itself is unfinished, complete `firstboot` before ordinary removal.

一般移除作業會在清理網路設定後，確認本機資料庫已記錄註冊結果，才清除 `/var/lib/vpn-node/firstboot.pending`。若尚未完成註冊，請先完成 `firstboot` 再執行一般移除。

Keep a verified backup of `owned.json` until cleanup finishes. After network cleanup, `remove --purge` releases the shared update lock and deletes the identity, retired identities, state, update journal, staging files, programs, settings and `reenroll.pending` in that order. It removes `install/journal.json` and syncs the directory before deleting the installation records, including `owned.json`, then deletes the update lock and checks the final removal of `/var/lib/vpn-node/`. Purge stops at the first deletion error and names the path. If interrupted, fix the reported problem and repeat `remove --purge`, even if re-enrollment was unfinished. For an older interrupted purge with a committed installation journal but no ownership record, it can finish local cleanup once the preceding paths and required unit files are all gone.

`remove --purge` 完成網路清理後，會依序刪除身分、已停用的身分、狀態、更新日誌、暫存檔、程式、設定及 `reenroll.pending`。安裝程式會先刪除安裝日誌並同步目錄，再刪除含 `owned.json` 的安裝紀錄與更新鎖，最後確認已刪除 `/var/lib/vpn-node/`。若清理中斷，即使重新註冊尚未完成，也可以修正回報的問題後再次執行 `remove --purge`。

## reenroll (§6.2, AT07)

```sh
fvpn-node-install reenroll --json --token-file /run/fvpn-token
```

Use a token for the same node record with `reenroll`. Before moving an identity, the installer verifies that the active agent protects `agent.db` during retirement. If verification fails, services and the token stay untouched. A proven conflict between the committed identity and retained usage stops activation before the `setup.key` wait. That token is spent. Check both records in control. With a compatible agent and a recorded token path hash, retry with a fresh token for the original node at the same `--token-file` path and enrollment address. A pending request blocks ordinary `remove`, `install`, release upgrades and `image-prepare`. If an older agent blocks a pending move, preserve all files and seek [operator recovery](install-troubleshooting.md#re-enrollment-stopped).

請用同一筆節點紀錄的權杖執行 `reenroll`。移動身分前，安裝程式須確認目前的代理程式能在移動期間保護 `agent.db`。若無法確認，就不會停止服務或耗用權杖。若已寫入的身分與保留用量確屬不同節點，安裝程式會在等待 `setup.key` 前停止啟用。此時權杖已耗用，請在控制端核對兩筆紀錄。只有目前的代理程式相容且已記錄權杖路徑雜湊時，才能把原節點的新權杖放在原來的 `--token-file` 路徑，沿用原註冊位址重試。請求未完成時，系統會拒絕一般移除、`install`、版本升級與 `image-prepare`。若舊版代理程式使移動無法繼續，請保留所有檔案並洽[維運人員處理](install-troubleshooting.md#排除安裝問題)。

Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again.

撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。

Finish an interrupted installation before starting a new re-enrollment. An open installation journal or an incomplete local enrollment stops a new `reenroll` before it retires any files.

開始重新註冊前，請先完成中斷的安裝。若安裝日誌仍開啟，或本機尚未完成註冊，安裝程式會在移動身分檔案前拒絕新的 `reenroll`。

`--token-file` is required. A new `reenroll` uses `--enroll-url <https-origin>` when supplied. Otherwise it uses the recorded `enroll_url` or, if that is empty, `control_url` from `agent.json`. It checks the address before stopping any unit, trusting the installed `/etc/vpn-node/ca.pem`. If it cannot connect, it exits 5 with `DEPENDENCY_UNAVAILABLE`, names the address, its source and the cause, and leaves the current identity and services in place. If no usable address can be determined, restore the settings before retrying. The installer refuses to stop services without an enrollment address.

**Check the active release before starting.** If there is no pending request, use [ordinary upgrade](#upgrade) as needed and confirm the verified compatible release is active. Staging the archive or installing the boot helper is insufficient. Before a new retirement, a wrong-node replacement or a continuation of `retiring`, the installer probes the verified `/opt/vpn-node/current/fvpn-agent reenroll-protocol` under the update lock. It requires a successful exit and exactly `fvpn-reenroll-v1 guard-retiring` followed by a newline within five seconds. Exit 1 from the installer on a failed probe leaves services, identity, pending state and token untouched.

**If a request is already pending**, ordinary upgrade is blocked. An older agent cannot protect a split database. Boot repair does not change the agent. Stop and preserve both directories for operator recovery if a required probe fails. Do not force a release switch, clear the marker or purge. When control has already accepted the original node and no move remains, activation can resume on an older release without the probe or a new enrollment exchange. Keep the consumed token absent at the same path. All other identity, tree, boot and activation checks still apply.

**開始前先確認實際使用的版本。** 若尚無待處理請求，請視需要先升級並確認相容版本已生效。首次移動身分、替換錯誤身分及接續 `retiring` 時，安裝程式都會直接查驗 `current` 的代理程式。僅備妥套件或修復開機防護都無法取代這項檢查。若已有待處理請求且檢查失敗，一般升級也會遭拒。請保留兩邊的檔案並洽維運人員，切勿強制切換、刪除標記或清除資料。若原節點已獲接受且無須再移動身分，舊版也可接續啟用。請讓原權杖路徑保持空白，仍須通過其他檢查。

For both new and resumed `reenroll` requests, the installer verifies the current tree. Before the first stop, `reenroll` and `image-prepare` check required units, loaded boot units, ownership digests and helper compatibility. They repeat the check after stopping services. First boot checks compatibility before enrolling. If a pending re-enrollment cannot pass this check, see [repair boot protection only](#repair-boot-protection-only). After each stop request, a successful state query must show `inactive` or `failed`. For a new `reenroll` request the installer moves the identity files (including `setup.key` and `setup.meta`), the NetBird state and the agent store (`agent.db`, its WAL and SHM, and `desired-state.json`) to `/var/lib/vpn-node/identity.retired/<utc>/`. It sets that directory to mode 0700 and keeps it after success. If the timestamp is already in use, it adds a unique suffix. `fvpn-agent enroll` is a no-op while `agent.db` still records an identity, so those files have to move with the certificate. `usage.db` stays in place.

Before the first move, the installer rechecks the stopped identity against `agent.db` (SQLite `user_version` 1, 2 or 3). For a wrong-node replacement it also rechecks the usage mismatch. It saves the resolved enrollment origin, a hash of the absolute token path and a `retiring` record in `/var/lib/vpn-node/reenroll.pending` (mode `0600`). The record identifies the destination directory, incarnation and whether this is a replacement. The installer rechecks that the agent is stopped. On startup a compatible agent reads the marker before opening SQLite. While `retiring` is present, it leaves the database and its WAL untouched, even after a reboot. After an interruption, keep both sides of the move intact and retry the same command only with a compatible active agent. The installer finishes in that directory, refuses collisions, reunites the database with its sidecars and syncs the directories before clearing `retiring` and invoking the agent.

A pending retry skips the connection check. It uses the saved origin even if the default in `agent.json` changed. A different `--enroll-url` or a token path that does not match the recorded hash is refused. If an older marker lacks the origin, supply the original address with `--enroll-url` before retrying with a token. Once retirement is complete, only a proven wrong-node enrollment with a recorded token path hash permits retiring another identity. That replacement preserves both retired identities and starts a fresh certificate request. It cannot undo acceptance by control. See [recovery by last confirmed step](install-troubleshooting.md#re-enrollment-stopped).

`reenroll` 與 `image-prepare` 在停止服務前後都會核對開機防護、已載入的服務單元與擁有權。首次開機也會在註冊前檢查相容性。安裝程式確認服務停止後，會再次核對身分與 `agent.db`（SQLite 結構版本 1、2 或 3）。移動檔案前，先將實際註冊位址、權杖絕對路徑的雜湊與 `retiring` 紀錄寫入 `reenroll.pending`。寫入後會再次確認代理程式已停止。相容的代理程式會在開啟 SQLite 前讀取標記，即使重新開機，只要仍有 `retiring` 就不會開啟資料庫。若中斷，請保留原目錄與移入目錄的檔案，確認目前版本相容後再重試原指令。安裝程式會接續移動，遇到同名檔案就停止。

重試時沿用原位址，略過連線預檢。若舊紀錄未保存位址，用權杖重試時須透過 `--enroll-url` 指定原位址。只有證實節點不符且已記錄權杖路徑雜湊時，才可另存錯誤身分並重新申請憑證。控制端已接受的註冊不會因此撤銷。

When `reenroll` stops, its last line says why and what is left. A new request on a node with no `node.json` is refused before anything stops, and the line names that path. A held lock exits 3 `busy` and names the lock file. A damaged `firstboot.json` is named before identity retirement. When a unit is still running after its stop on a new request, `reenroll` stops there, names the unit and its state, and does not move the identity, so the node keeps its old identity. A failed move on a new request can put the previous identity back and leave services stopped. Check the last line and the pending record before retrying. Never start an agent over a partially moved database.

A new `reenroll` restores the old identity if the agent fails before creating `enrollment.json`, receives a definite refusal or detects an incompatible endpoint. Once the request exists, a final connection failure preserves the pending key and request because an earlier attempt may have succeeded. Restoration requires that neither a new `cert.pem` nor a new `node.json` has appeared and that the installer can discard the rejected state and clear the marker. Check the last line for any files it could not restore. The agent prints the reason for an enrollment failure. Services stay stopped after the failed attempt. Once the old identity is back, check the token and retry `reenroll` with a corrected `--enroll-url`.

新一輪 `reenroll` 若在代理程式建立 `enrollment.json` 前失敗、收到明確拒絕，或確認端點不相容，就會還原舊身分。請求建立後，即使最後一次連線失敗，也會保留待處理的金鑰與請求，因為先前的嘗試可能已成功。只有在尚未寫入新的 `cert.pem` 或 `node.json`，且能清除遭拒的註冊資料與待處理標記時，安裝程式才會還原舊身分。請查看最後一行，確認是否有檔案未能還原。服務仍會保持停止。舊身分還原後，請核對權杖，修正 `--enroll-url` 後重試 `reenroll`。

- A definite refusal includes an unknown, expired, revoked or already used code, a revoked or retired node or an active installation. A wrong route (HTTP 404 or 405) and generic HTTP 4xx refusals other than 408 also qualify. The agent listener, a certificate that fails TLS verification and an address that answers without TLS indicate an incompatible endpoint.
- Once the request exists, keep the pending key, request and database together after a timeout, DNS failure, refused or unreachable connection, HTTP 408, HTTP 429 with `RATE_LIMITED`, a server error (HTTP 5xx) or an unreadable reply. The rate-limit diagnostic is distinct from a generic HTTP 429 refusal. Retry with the original token file and origin.

明確拒絕包括啟用碼不明、過期、已撤銷或已使用，節點已撤銷或除役，或已有使用中的安裝。註冊路徑錯誤（HTTP 404 或 405）及一般 HTTP 4xx 拒絕回應（408 除外）也屬此類。若連到代理程式專用的監聽位址、TLS 憑證驗證失敗，或位址未使用 TLS 就回應，表示端點不相容。

請求建立後，若發生逾時、名稱解析失敗、連線遭拒、位址無法連線、HTTP 408、帶有 `RATE_LIMITED` 的 HTTP 429、HTTP 5xx 或無法讀取回應，請一併保留待處理的金鑰、請求與資料庫，使用原來的權杖檔案及註冊位址重試。一般的 HTTP 429 拒絕回應與上述流量限制訊息不同。

The installer judges a refusal by the last line the agent prints, and the agent may have sent the request more than once. If `reenroll` put the previous identity back but the admin portal shows a new installation for the node, an earlier attempt of that run was accepted and its answer was lost. Revoke the node, create a new enrollment code and run `reenroll` again.

安裝程式依代理程式輸出的最後一行判斷註冊是否遭拒，而代理程式可能已多次送出同一個要求。若 `reenroll` 已還原原有身分，但管理後台顯示該節點有新的安裝，表示同一次執行中較早送出的要求其實已被接受，只是回應遺失。請撤銷該節點、建立新的啟用碼，再重新執行 `reenroll`。

If enrollment committed but token cleanup failed, delete the consumed token file or move any replacement aside, then rerun `reenroll` with the original `--token-file` path even though the file is now absent. This cleanup retry requires an empty path and skips enrollment. A confirmed usage mismatch needs the separate fresh-token procedure above. It never overwrites a replacement token.

若註冊已完成，但權杖檔案清理失敗，請刪除已使用的權杖檔案，或將後來放入的替代檔案移至其他位置，再使用原本的 `--token-file` 路徑重新執行 `reenroll`，即使該檔案已不存在也一樣。清理重試會略過已完成的註冊，並確認原路徑已清空，不會覆寫替代權杖。若另有已確認的用量歸屬衝突，請依上方步驟使用新權杖。

After token cleanup, if there is no confirmed usage conflict, the installer saves the enrollment address, refreshes the identity in `updater.json`, releases the shared update lock and starts the units. It checks activation and clears `reenroll.pending` before seeding. After a central update, `reenroll` can recover a missing signed manifest for the current release from the updater journal. It checks the envelope against the journal digest and restores the file for the updater to verify. If seeding fails, `baseline_failed` leaves enrollment complete. Correct the reported problem and rerun `install` with the same signed release and archive.

服務啟用通過檢查後，安裝程式會先清除 `reenroll.pending`，再建立基準。中央更新完成後，重新註冊作業可從更新程式日誌取得目前版本的已簽署資訊清單。若後續建立基準失敗，註冊仍已完成，請修正所回報的問題，再使用相同的已簽署發行版本及封存檔重新執行 `install`。

After re-enrollment on the same node (§10.6), the agent retries `ErrIdentity` under the node lock with `RetirePreviousAt`. The new incarnation adopts `usage.db` and retires the previous stream inside that file. The [usage uploader](usage-upload.md#re-enrollment-hand-off-d-105) can send pending events with the current certificate, preserving their original bytes and `origin_incarnation_id`. Compare the retained events after startup, since the file itself changes.

If the installer cannot establish a conflict, for example because a store was unreadable, it cannot authorize replacement. If the agent runs with a different `node_id`, opening that ledger still returns `ErrIdentity` on retry. The agent logs `usage store`, cannot start the meter and returns from each step before requesting bootstrap. Forwarding stays off. The enrollment command saves the identity. Only the running agent can fetch the bootstrap credential and write `setup.key`.

Central rejects the old certificate (ENR-02, §6.2). Follow-up 6 tests that rejection against fake control; the real central path remains attributed to [devstack 18's reenrollment evidence](../e2e/runs/2026-10-31/followup18/09cb1198-435f-4609-9d0b-d53e6c1ed441/installer-reenroll.md).

## image-prepare (§6.3, ENR03)

Finish any [preview marking](#recover-preview-network-objects) on the original host first. Even `image-prepare --i-am-building-an-image` refuses incomplete marking. The installer checks before stopping services and again before erasing files.

預覽版網路物件若尚未標記完成，即使加上 `--i-am-building-an-image` 也無法準備映像檔。請先在原主機完成核對與標記。

`image-prepare` refuses while `node.json` or `key.pem` exists unless `--i-am-building-an-image` is set (`identity_present`, exit 1). The flag permits stripping only the current identity. Preparation deletes the agent key, certificate, CSR, CA, setup key and metadata, `node.json`, `enrollment.json` and `renew.csr`. It removes `desired-state.json`, `agent.db` and `usage.db` with their WAL and SHM files, NetBird state under `/var/lib/netbird` and `/etc/netbird`, and SSH host keys `ssh_host_*`. It truncates `/etc/machine-id` (and `/var/lib/dbus/machine-id` when that path is a regular file) so the id is regenerated on first boot. If a file cannot be deleted or emptied, `image-prepare` stops there instead of going on, so do not clone the disk until preparation succeeds. It does not delete binaries, unit files, retained signed artifacts or the updater seed evidence. The journal is preserved; image preparation does not reset updater transactions or claim a new baseline.

Restore missing required units before image preparation or reenrollment. Use an absolute `token_file` path and move staged tokens, retired identities and unfinished identity writes outside the image. A failed first-boot activation can resume from `firstboot.pending` without another token.

準備映像檔或重新註冊前，請您先還原缺少的必要服務單元。`image-prepare` 要求停止服務後，必須成功查詢到每個單元的狀態為 `inactive` 或 `failed`，並確認必要的服務單元檔案齊全，才會刪除檔案。請將 `token_file` 設為絕對路徑，並將預先放置的權杖、已停用的身分資料和未寫入完成的身分暫存檔移至映像檔之外。首次開機啟動服務失敗時，可依 `firstboot.pending` 接續執行，無須另備權杖。

`image-prepare` checks both the default and configured token paths, retired identities and temporary identity files before locking, under the lock and after stopping the units. After each stop request, a successful state query must show `inactive` or `failed`. All required unit files must be present before deletion. It disables the member units so a clone cannot start `fvpn-node-netbird-up.service` before enrollment. A failed disable stops preparation. It keeps `enroll_url`, resets the token path to `/var/lib/vpn-node/firstboot.token` and enables `fvpn-node-firstboot.service`. Supply the token separately on each clone.

First boot runs when `firstboot.token` or `firstboot.pending` exists. Provide a unique token file with mode `0600` for each node's initial enrollment. After enrollment commits, rerun `fvpn-node-install firstboot` to complete pending activation without a new token.

只要有 `firstboot.token` 或 `firstboot.pending`，系統就會執行首次開機程序。初次註冊時，請為每個節點提供專用的權杖檔，並將檔案權限設為 `0600`。註冊資料寫入資料庫後，您可以再次執行 `fvpn-node-install firstboot` 完成啟用，無須提供新權杖。

The unit checks for either file under `/var/lib/vpn-node/`. It verifies the selected tree and records `firstboot.pending` before enrolling at the recorded `enroll_url` (or the control URL in `agent.json`). After the local commit it refreshes the updater identity atomically, releases the shared update lock, enables and starts the member units, checks activation and clears the marker. No ordering dependency holds those units behind first boot. Each clone needs a distinct incarnation. The original verified release baseline stays in place.

When first boot stops, `journalctl -u fvpn-node-firstboot` shows the same kind of line. If enrollment is still pending, keep the original token file for the next boot or unit start. After the local commit no token is needed. A held lock exits 3 `busy` and names the lock file, and a damaged `firstboot.json` is named.

## version

`fvpn-node-install version`, `fvpn-agent version` and `fvpn-watchdog version` print one line naming the program and the build it was compiled from, read from the Go build information in the binary: the module version Go stamped from the source tree (a tag such as `v1.4.0`, a pseudo-version for an untagged commit, or `(devel)` when no version control information was available) and, when the build recorded it, the first twelve characters of the source commit, marked `modified` when the tree had uncommitted changes. For example `fvpn-agent v1.4.0 (commit 0123456789ab)`. The release a node runs is still `agent_release` in `agent.json`, which the node reports to control. `fvpn-node-install -h` prints its usage line.

## Directories

| Path | Mode | Role |
|---|---|---|
| `/etc/sysctl.d/60-fvpn-node.conf` | 0644 | IPv4 forwarding for later boots; deleted by `remove` when the installer created it |
| `/etc/vpn-node` | 0755 | `agent.json`, `updater.json`, CA, trust bundles, `installed.json`, `firstboot.json` (token path and `enroll_url`; no secret) |
| `/var/lib/vpn-node` | 0700 | durable node state |
| `/var/lib/vpn-node/identity` | 0700 | key, certificate, `node.json`, `setup.key` |
| `/var/lib/vpn-node/identity.retired/<utc>` | 0700 | previous identity after `reenroll` |
| `/var/lib/vpn-node/state` | 0700 | `agent.db`, `usage.db`, desired state |
| `/var/lib/vpn-node/update-journal` | 0700 | updater journal |
| `/var/lib/vpn-node/update-staging` | 0700 | staged archive, signed manifest envelopes and `pending-release.json` |
| `/var/lib/vpn-node/install` | 0700 | installer journal, `owned.json`, `baseline.json`, `boot-ownership.json` and any `preview-network.json` receipt and `preview-network.id` |
| `/var/lib/vpn-node/firstboot.token` | 0600 | first-boot token; not part of the image |
| `/opt/vpn-node/releases/<release_id>` | 0755 | one extracted release |
| `/opt/vpn-node/fvpn-boot-watchdog` | 0755 | installer-owned boot helper, independent of the selected release |
| `/opt/vpn-node/current` | link | relative link `releases/<release_id>` |
| `/run/vpn-node` | 0755 | shared heartbeat/runtime directory; preserved until reboot |
| `/run/fvpn-netbird` | 0700 | NetBird daemon-owned socket directory |
| `/var/lib/vpn-node/update.lock` | 0600 | exclusive flock (§13.5) |

## Units

Use the new verified installer to [upgrade](#upgrade) older nodes. A release switch alone does not install the new systemd dependencies. Check the installed units and the result of the boot protection checks before returning the node to service.

舊版節點請用已驗證的新版安裝程式[升級](#upgrade)。單獨切換版本不會安裝新的 systemd 相依關係。請先核對已安裝的服務單元與開機防護檢查結果，再恢復服務。

Both boot commands use `/opt/vpn-node/fvpn-boot-watchdog`, a verified copy of the signed release’s watchdog. They keep working independently of `current` when the updater rolls back or collects the candidate. The periodic watchdog and agent still use the selected release. `/var/lib/vpn-node/install/boot-ownership.json` records SHA-256 digests for the helper, `fvpn-baseline.service` and `fvpn-netbird.service`. Keep the files root-controlled. Investigate mismatches, alternate unit paths, masks, drop-ins or stale loaded units before proceeding. A successful compatibility probe alone proves no kernel state.

兩個開機檢查都使用安裝程式從已驗證套件複製的 `/opt/vpn-node/fvpn-boot-watchdog`，即使更新程式回復版本或清除候選版本，也不依賴 `current`。請保護 `boot-ownership.json`。若檔案摘要不符或有自訂單元，請先查明原因。若重新註冊期間遇到開機單元不相容，請參閱[單獨修復開機防護](#repair-boot-protection-only)。

`fvpn-baseline.service` runs before updater recovery, the watchdog and the agent. Its `boot-baseline` command takes the node lock. It accepts verified drop rules, or verifies existing serving rules against a fresh same-boot heartbeat and the matching stored model. If no serving or adoption state needs preserving, it can install the drop rules and read them back. Lock contention, unresolved adoption or failed verification stops this step. A table name alone is insufficient.

After local filesystems are ready, `fvpn-updater recover -boot` reconciles the journal and blocks member forwarding for any open transaction before sending `READY=1`, without starting NetBird or waiting for it.

本機檔案系統就緒後，`fvpn-updater recover -boot` 會核對更新日誌，若有尚未完成的交易，會先封鎖會員流量轉送，再送出 `READY=1`，過程中不會啟動或等候 NetBird。

The units in `deploy/node/systemd/` have no ordering cycle. None sets `BindsTo` or `PartOf`.

- The watchdog and agent wait for recovery readiness and the `network-online.target` job. The watchdog starts first. The agent has `After` without `Requires` on recovery, so it can still start if recovery fails. Its journal check and forwarding latch keep members blocked when required.
- NetBird and first boot each want and follow `network-online.target`. NetBird also sets `Requires` and `After` for the baseline. NetBird-up requires NetBird and follows both NetBird and the agent.
- `fvpn-updater.timer` activates the regular updater. It follows the network target, NetBird and recovery readiness. Its pre-start lock on `/run/vpn-node/boot-recovery.lock` keeps `run` waiting until recovery exits.

The updater’s blocking `systemctl start` waits for the queued startup jobs. With `Type=simple`, process creation completes startup. `Wants` allows startup even if the target job failed. Completion of that job does not guarantee connectivity. Verify health before forwarding. A failed start leads to rollback or blocked recovery.

The watchdog and agent can start independently of NetBird. NetBird requires `fvpn-baseline.service` and runs a read-only `verify-enforcement` check before every daemon start, including restarts. A failed check prevents startup even when the oneshot remains active. It neither waits for the recovery lock nor rewrites rules or extends a timeout. Passing this check does not authorize member forwarding.

看門狗與代理程式的啟動無須等待 NetBird。NetBird 須先通過 `fvpn-baseline.service`，每次啟動或重新啟動前還要用 `verify-enforcement` 唯讀檢查核心防護。即使基準服務仍顯示啟用，檢查失敗也不會啟動 NetBird。檢查不等候復原鎖、不改寫規則，也不延長逾時。通過檢查不代表取得會員流量轉送授權。

If the service manager refuses the agent's request, member forwarding remains blocked until an independent updater completes recovery.

若服務管理員拒絕代理程式的啟動要求，會員流量轉送會持續受封鎖，直到獨立的更新程式完成復原。

Long-running units use `Restart=on-failure`, `RestartSec=2s`, `RestartMaxDelaySec=30s`, `RestartSteps=5`, and start-limit `120s` / burst 5 in the `[Unit]` section. Hardening is `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `UMask=0077`.

The agent has `TimeoutStopSec=15s`: its cooperative shutdown budget is at most 10 s for the remaining Step plus 3 s for Close, with 2 s margin before systemd's forced-stop backstop. Binary replacement allows 20 s per installer `systemctl stop` call; it records and reports a failed or timed-out stop and aborts before changing binaries or units. In a joint stop, the watchdog stays up until the agent has stopped (`Before=fvpn-agent.service` gives reverse stop ordering); stopping the agent alone leaves the watchdog running. See the [dated stop-path audit and measurements](install-followup9-2026-11-01.md).

| Unit | Capabilities | Why |
|---|---|---|
| `fvpn-agent.service` | `CAP_NET_ADMIN`, `CAP_NET_RAW` (ambient too) | nftables, tc, ip, and raw sockets / conntrack. Follows the watchdog independently of NetBird. |
| `fvpn-baseline.service` | `CAP_NET_ADMIN` only | Verify or establish kernel protection before NetBird. `Type=oneshot`, `RemainAfterExit=yes`. |
| `fvpn-watchdog.service` | `CAP_NET_ADMIN` only | nftables and tc baseline. No `PartOf`, `BindsTo`, or `Requires` on the agent (§17.1, "Agent 卡住或退出"). |
| `fvpn-updater.service` | none | Writes files and calls `systemctl`. `Type=oneshot`, `SuccessExitStatus=0 2`. Reads the kernel boot id. |
| `fvpn-updater.timer` | none | `OnBootSec=2min`, `OnUnitActiveSec=5min`. The interval is 待實測 (§13.6). |
| `fvpn-updater-recover.service` | none | `Type=notify`. `fvpn-updater recover -boot` has `TimeoutStartSec=90s` to signal readiness. Exit 2 means members stay blocked and is success (§13.5). |
| `fvpn-netbird.service` | `CAP_NET_ADMIN`, `CAP_NET_RAW` | WireGuard device. `PrivateDevices=no` so `/dev/net/tun` stays visible. No setup key in the unit. |
| `fvpn-node-netbird-up.service` | `CAP_NET_ADMIN`, `CAP_NET_RAW` | `netbird up --setup-key-file` plus `--disable-firewall`. The key is a path, never an argument value. |
| `fvpn-node-firstboot.service` | none | Enroll on a prepared image or resume pending activation. |

The updater uses `/proc/sys/kernel/random/boot_id` first; optional `boot_id` in `updater.json` is only a fallback if the kernel value is unavailable or invalid. New installer configurations omit it. Neither updater unit rewrites configuration or grants write access to `/etc/vpn-node`. The obsolete `refresh-boot-id` subcommand was removed; `check` does not need it.

ENR-06: NetBird serves `unix:///run/fvpn-netbird/netbird.sock`, inside its own `RuntimeDirectory=fvpn-netbird` with mode 0700. The daemon working directory is its already writable `/var/lib/netbird`, so relative update-result cleanup does not target `/`. Only `fvpn-netbird.service` creates/removes that directory; a stop or restart removes the old socket and the next start creates it again. This grants write access to one daemon-owned directory instead of broadening `/run` access. Installer `netbird-up` and `check` pass `--daemon-addr`; the agent unit sets `NB_DAEMON_ADDR` for its live `netbird status --json` probe. Follow-up 4 confirmed that this #279 layout covers the exact F9-01 read-only socket failure in the privileged container suite; see the [dated confirmation](install-followup4-2026-10-31.md#f9-01-confirmation).

`fvpn-node-netbird-up.service` runs `fvpn-node-install netbird-up`. It waits up to 60 seconds for a regular `setup.key` file from the running agent, then allows `netbird up` another 60 seconds. Polling reads `node.json` only as a regular file. A named pipe cannot hold the poll open, even without a usage database. During the wait a confirmed usage conflict or, without a key, a matching committed incarnation marked revoked, frozen or bootstrap-lost ends the attempt early. The installer releases the shared update lock before starting services and retains its operation lock throughout activation.

`fvpn-node-netbird-up.service` 執行 `fvpn-node-install netbird-up`，最多等待代理程式寫入 `setup.key` 60 秒，接著最多等待 `netbird up` 執行 60 秒。等待期間只接受一般檔案形式的 `node.json` 與 `setup.key`。若確認用量歸屬衝突，或缺少金鑰且目前身分已有撤銷、凍結或引導金鑰遺失的紀錄，便會提前停止。安裝程式會在啟動服務前釋放共用更新鎖，並在啟用服務期間持續持有安裝作業鎖。

If `fvpn-node-netbird-up.service` fails to start or exceeds 120 seconds, the installer reads systemd’s result and the unit’s last log line before requesting a stop, allowing five seconds per query, then reports the available diagnostics, whether the stop was confirmed and what to do next. The 120-second limit applies to the synchronous `systemctl start` even with older unit files. The installer allows 20 seconds for the stop that replaces the start job, then 5 seconds for an independent state check. systemd can report `failed` for a cancelled oneshot or a service that crashed or reached its start limit. The installer confirms cancellation only if the stop command succeeds and the state query returns `inactive` or `failed`. If cancellation is confirmed, check the setup key and NetBird connection, then retry the same command. If the cancellation cannot be confirmed, run `systemctl stop fvpn-node-netbird-up.service` and check that `systemctl is-active fvpn-node-netbird-up.service` prints `inactive` or `failed` before retrying.

若 `fvpn-node-netbird-up.service` 啟動失敗或超過 120 秒仍未完成，安裝程式會先讀取 systemd 的執行結果及該服務的最後一行日誌，每次查詢最多等待 5 秒，再要求停止服務，並告知您取得的診斷資訊、是否已確認停止，以及下一步該怎麼做。即使沿用舊版服務單元檔案，同步執行的 `systemctl start` 仍有 120 秒的限制。取代啟動作業的停止要求最多等待 20 秒，接著獨立查詢服務狀態，最多等待 5 秒。一次性服務的啟動作業遭取消、服務異常終止或達到啟動次數上限時，systemd 都可能顯示 `failed`。只有在停止指令執行成功且查詢到的狀態為 `inactive` 或 `failed` 時，安裝程式才會確認已取消啟動作業。若已確認取消，請檢查設定金鑰與 NetBird 連線，再重試原指令。若無法確認已取消，請執行 `systemctl stop fvpn-node-netbird-up.service`，並確認 `systemctl is-active fvpn-node-netbird-up.service` 顯示 `inactive` 或 `failed` 後再重試。

The installer allows 5 seconds per `ip`, `nft`, `dpkg-query`, `journalctl` or `systemctl` query (`is-active`, `is-enabled`, `show`) and 20 seconds per `systemctl stop`, `disable`, `enable` or `daemon-reload`. A custom `ServiceManager` must implement `Enabled` so rollback can restore the previous enablement state.

To check the NetBird daemon manually, run

```sh
netbird status --daemon-addr unix:///run/fvpn-netbird/netbird.sock
```

Every consumer declaring `RuntimeDirectory=vpn-node` sets `RuntimeDirectoryPreserve=yes` and mode 0755. Each may create the shared directory if absent, but none removes it on stop/restart, including both updater units. This keeps the agent's writable mount and heartbeat path valid while the independent watchdog is running. Reboot clears `/run`; the first starting consumer recreates it. Do not run `systemctl clean` on these runtime directories while consumers are active. These lifecycle semantics come from [systemd.exec](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html#RuntimeDirectoryPreserve=); the socket flag and environment override are provided by the [pinned NetBird CLI](https://github.com/netbirdio/netbird/blob/v0.82.0/client/cmd/root.go).

The generated updater start command uses a fixed shell command for the two service names. The updater adapter's appended release directory is an unused positional argument, not an additional systemd unit name. The journal owns the current-link switch.

The watchdog is a separate service. Stopping or crashing the agent does not stop the watchdog.

`fvpn-watchdog check -config /etc/vpn-node/agent.json` says what the watchdog would decide now and changes nothing. It takes no lock and reads only the agent heartbeat, this machine's monotonic clock and whether `table inet fvpn` exists. It prints a `heartbeat:` line (how long ago the agent wrote it, its generation, whether it serves members, whether it confirmed the fail-closed baseline and its policy deadline) and a `decision:` line (leave the rules as they are, or install the fail-closed baseline and why). `fvpn-watchdog once` does one pass and says in a sentence what it did: left the rules as they are, skipped the pass because another program holds the node lock, or installed the fail-closed baseline and why. Both exit `0` when they did their job, `1` when they could not, and `2` on a usage error. A configuration or boot id the watchdog cannot use, a lock it cannot take and a baseline write that failed each get a message that names the file or the step and what is wrong, without the underlying error text. `fvpn-watchdog run` logs a failed pass once as `watchdog pass failed` with its `step` and `kind` (`missing`, `permission_denied` or `failed`), and logs `watchdog pass recovered` when passes succeed again; it keeps trying on every pass either way.

## Exit codes

| Exit | Name | When |
|---|---|---|
| 0 | ok | `installed`, `already_current`, `repaired`, `healthy`, `review_required` (review only), `adopted`, `boot_repaired`, `staged` when the updater service start was accepted, `removed`, `reenrolled`, `prepared`, `enrolled` |
| 1 | failed | rollback, enrollment failure, `DOWNGRADE`, `IMMUTABLE`, `identity_present`, `updater_failed`, `baseline_failed` |
| 2 | drifted | `check` found drift |
| 3 | busy | `/run/vpn-node/installer.lock` or `/var/lib/vpn-node/update.lock` is held |
| 4 | platform | `UNSUPPORTED_PLATFORM` |
| 5 | dependency | `DEPENDENCY_UNAVAILABLE` or `NETBIRD_VERSION` |
| 64 | usage | flags, a token on argv, a token file that is not mode 0600 |

`upgrade` can print status `staged` and still exit 1 when `fvpn-updater run` fails. The JSON status is the staging result. The exit status reflects service-start acceptance, including the unit’s accepted exit 2; inspect the journal for the sealed apply result.

### What a refusal says

A refusal is one line on stderr, `<code>: <words>`, and the exit status above. It names the flag and, for a file, the path behind it, so the operator can fix the command without reading code.

- `install` names every required flag that is missing in one line, for example `usage: --server-ca and --snat are not set`. `--host-reserve-bps` has no default and must be greater than zero.
- `install`, `upgrade` and `verify-archive` name each of `--manifest`, `--artifact` and `--trust` that is missing. `upgrade` and `verify-archive` exit `1` for it.
- A refused `--control-url` or `--enroll-url` says what is wrong: not https, a user name or password, a path, query or fragment, a port outside 1 to 65535, a cloud metadata host, a loopback address without TEST ONLY `--allow-loopback`, or a link-local, multicast or unspecified address. It never repeats the URL, which could carry a password.
- `--netbird-management-url` must be an `https://` address with a host. `--datapath-member` and `--datapath-uplink` refusals name the flag and the name given, and say when the two are the same. `--snat` refusals say whether the value is not IPv4, loopback or unspecified.
- `--server-ca`, the token file, `--manifest`, `--trust` and `--artifact` refusals give the path, the flag and why: no such file, permission denied, a directory, a symlink, not a regular file, no PEM certificate, or the token file's mode. A token file prepared for first boot is named `(first boot)`. The token is never read into a message.
- A manifest refusal says whether no key in `--trust` trusts its signer now, its signature does not verify, it is not a signed release manifest, its `release_id` is not a UUID or a component version is not a pin. An archive refusal says whether the manifest lists no Ubuntu 24.04 archive for the host's architecture or the archive's size or SHA-256 differs from the manifest.
- With no `--token-file` and no terminal, `install` says that `--token-file` is not set and there is no terminal to type the enrollment token into.
- An `upgrade` refused as `DOWNGRADE` names both releases and their sequences and says whether the new sequence is lower or the same. `IMMUTABLE` names the release and both manifest SHA-256 digests. `installed_state` says which record could not be read or which records disagree (`installed.json`, the `current` link or the update journal) and that nothing was staged. When `fvpn-updater status` fails, the line gives the command to run to see why.
- An `upgrade` that cannot stage says which directory or file it could not create or write and why, for example a full disk or a read-only file system. One that stages but cannot start the updater says that the release is staged and that `fvpn-updater status` says what the updater did with it.
- When the release is already installed, `install` still brings the updater's reporting settings up to date. If it cannot read the updater settings or `--server-ca`, it names the file and why and says that it changed nothing. If a write fails, it names the file, for example one that is a symbolic link, and says whether the install journal put back every file it had changed. When `reenroll` or first boot has enrolled the new identity but cannot write it into the updater settings, it says so and that the node's services were not started; an updater configuration that does not load points to `fvpn-updater status -config` for the setting that is wrong.
- When a fresh `install` or a new release stops part way, the line names the step and the path, for example `cannot write /etc/vpn-node/ca.pem: the disk is full`, a symbolic link where a file goes, or a file where a directory goes, which install never replaces. A unit that cannot be stopped, enabled or started is named with what systemd said, on one line. The line ends with what happened to the run's changes: install undid them, or undoing them also failed and the install journal lists each change. A failed undo names the change it could not put back and why, for example `cannot put back the earlier /etc/vpn-node/agent.json: its copy ... could not be read`, or a change that rollback left alone because it is outside the installer's paths. A unit that does not start leaves the release installed. The installer tries to stop the services it had started while keeping a watchdog for an agent already running. `journalctl -u <unit>` says why the unit did not start. A release archive that does not unpack says why, for example that the disk does not have room for the unpacked release or that the archive has no `fvpn-watchdog` program.
- When a run cannot read, undo or move aside the install journal of an earlier run that stopped part way, the line names the journal and why, and says whether that run's changes were undone first. When it cannot keep an enrollment token typed at the prompt in a private file, it names the folder, never the token. When a rerun of the installed release cannot record the enrollment address in the first-boot settings, or cannot put the updater's copy of the release archive or the release manifest in place, it names the file and why, for example that something else is already at that path. When `reenroll` cannot record the enrollment address, it also says that the agent has enrolled and that the node's services were not started.
- An `NFT_MARKER` refusal says what in the nftables ruleset is in the way, for example `chain owner in table inet fvpn_install has hook set`, a rule in that chain or another object in the marker table, and `check` gives the same reason under `installer_marker`. When an `nft` command itself stops, the line names the command. A forwarding refusal names `/proc/sys/net/ipv4/ip_forward` and says why it could not be read or what value it holds other than `0` or `1`, which the installer leaves alone. A `baseline_failed` refusal says whether the `seed --help` probe or `seed` itself stopped, with its exit status and the first diagnostic after any test notices, or that the current release link does not point into `/opt/vpn-node/releases`. It can also report a failed manifest recovery or an unwritable baseline receipt. The installed release stays in place.
- A unit step that fails says what systemd did: the `systemctl` command and how it ended, for example `systemctl start fvpn-agent.service stopped with exit status 1`, and for a unit that does not start, what systemd recorded and the last line the unit logged, for example `systemd says the unit's program exited with an error`. A unit that failed to start too many times in a row says that `systemctl reset-failed <unit>` lets it try again. A stop that does not finish in time says so, and `systemctl status <unit>` shows what systemd is still doing. When `reenroll` or first boot cannot start a unit, the line says that the node enrolled and names the units after it that were not started; when first boot cannot enable a unit, it says that first boot stopped before starting the services; when `image-prepare` cannot enable the first-boot unit, it says that a clone of the disk does not enroll at its first boot until that unit is enabled.
- When `image-prepare` cannot delete a generated file (an identity or state file, the usage store, NetBird state or an SSH host key), empty a machine ID file or write the first-boot settings, it names the file and why, and says the disk is not ready to clone until `image-prepare --i-am-building-an-image` runs again and finishes. When first boot cannot read or write the machine ID, it says that it stopped before enrolling and kept the token file, so it tries again at the next boot. When `remove` cannot delete the installer's marker table, it says that it did not undo the network namespace, dummy links or IPv4 forwarding the installer set up (or purge, with `--purge`) and to run the same command again; if a purge stops, fix the reported problem and repeat `remove --purge`. If a unit is still running after a stop during `remove`, a new `reenroll` or `image-prepare`, the line names the unit, its state and how the stop ended. A pending `reenroll` that cannot confirm a stop names the service to stop before retrying. If removal or image preparation cannot disable a unit, it reports how `systemctl disable` ended and what it kept.

## Host-safety checks (§6.3)

These sentences are what a test or an operator can check.

- The installer never runs `nft flush ruleset`.
- It creates only the hookless `inet fvpn_install` marker. Its sole mutation inside `inet fvpn` is deleting the exact empty legacy installer `owner` chain during migration; remove, purge and rollback preserve that table.
- It never deletes an nft table it did not create. A foreign table survives install, rollback, and remove.
- It never adds or replaces the host default route.
- It never writes `/etc/resolv.conf` and never restarts systemd-resolved.
- Before the seal, rollback removes confirmed creations and restores replaced files and the recorded unit state. It preserves pending enrollment evidence. `/var/lib/vpn-node` and `/var/lib/vpn-node/install/` stay so the journal remains. A directory the attempt created outside the installer's own paths, such as a missing `/usr/share/keyrings` or `/etc/apt/sources.list.d`, also stays.
- The WireGuard probe attempts deletion only after successful creation. A cleanup failure reports the random `fvw` name.
- Dummy links it creates have no addresses and no routes.
- The enrollment token is not accepted on the command line.
- `--token-file` must be mode 0600, and it is shredded only after enrollment succeeds.
- `remove` without `--purge` does not delete identity, `usage.db`, or the update journal.
- `reenroll` moves identity aside and does not delete it.
- `image-prepare` does not strip an enrolled identity unless `--i-am-building-an-image` is present.

Rollback restores the repository list and the previous keyring bytes and mode. It removes the NetBird package only with confirmed ownership and checks removal through `dpkg-query`. `apt-get update` metadata remains. An unconfirmed package record is cleared when dpkg confirms absence. If NetBird remains installed, check APT history and remove it only if the interrupted installation added it, then retry `install`.

若 dpkg 確認套件不存在，安裝程式會清除尚未確認的套件紀錄。若 NetBird 仍已安裝，請查閱 APT 紀錄，確認該套件確實由中斷的安裝作業新增後才移除，再重新執行 `install`。

Rollback processes unsealed changes in reverse order and continues with independent changes after a failure. It saves each confirmed disable before unlinking the unit file. On replay it recognizes an already removed unit file only when the journal shows that this attempt created it. It restores enablement, reloads the restored units and saves progress before restarting services. New stop records include the previous state, so rollback skips services recorded as `inactive` or `failed`. It releases the update lock for those restarts and retains the installer lock. It verifies the restored tree, settings and unit state before restarting. An incomplete rollback leaves the journal open. Keep its backups and rerun `install` after correcting the reported problem. After the seal, a startup failure attempts to undo recorded starts and keeps the installed release and enrollment. A watchdog protecting an agent that was already running stays up.

回復作業會先記錄已確認停用的服務，再刪除服務單元檔案。接續回復時，只有日誌能證明該檔案由本次安裝建立，才會視為已刪除。新版會記錄停止前的狀態，回復時會略過原本處於 `inactive` 或 `failed` 狀態的服務。

When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active.

復原預覽版本未完成的安裝時，由於當時的安裝程式只記錄停止要求，未記錄服務原本的執行狀態，因此可能會啟動原本已停止的服務。

## Lock (§13.5)

The lock file is `/var/lib/vpn-node/update.lock`. The installer, the agent, and the updater use `LOCK_EX|LOCK_NB` on that file. The holder record is JSON `{pid, boot_id, start_time}` written only after the flock succeeds. The file is not unlinked when the lock is busy. `start_time` is field 22 of `/proc/<pid>/stat`.

The separate `/run/vpn-node/installer.lock` serializes installer operations while the shared lock is released for service starts. After rollback restarts a unit, a continuing install or upgrade reacquires the shared lock and reads the release evidence again.

A busy lock is named. Retry after its holder finishes. For a lock file or directory error, the installer names the path and cause. Restore access to the runtime directory or write access to the update lock and its directory, then retry the same command.

若鎖已被占用，請等持有該鎖的作業結束後再試。若鎖定檔或目錄發生錯誤，安裝程式會指出路徑與原因。請恢復執行階段目錄的存取權，或更新鎖定檔及其目錄的寫入權限，再重試原指令。

`packaging/installer` uses the exported `node/nodelock` package. Lock holders use the kernel boot id first and configured `boot_id` only as fallback. The agent takes the lock inside `node/agent/engine.go` while it applies a serving dataplane, and releases it at the end of that apply. The updater takes it for `run`, `apply`, `recover`, `seed`, `flush` and retention. The watchdog tries it before each pass and skips that pass while another program holds it; `fvpn-watchdog check` does not take it. The installer holds it across filesystem and nft changes and releases it before starting `fvpn-updater`.

## Lab wrappers

On matching pushes and pull requests, the Installer workflow runs lint, library tests and builds for linux/amd64 and linux/arm64. Starting the workflow by hand also runs the `lab` job on a hosted `ubuntu-24.04` runner. It runs `make -f mk/installer.mk installer-test` with systemd as PID 1 in privileged containers.

The suite checks bootstrap, dependency and token refusals, install and repair, rollback, re-enrollment on the same node with retained usage, removal with and without purge, and first boot on two clones. It compares WireGuard probe interface names and indexes before and after installation attempts. Upgrade cases cover seed, downgrade refusal, journaled apply, result reporting and a stopped probe. When the updater refuses to seed the same release, the suite checks that the installed release, the updater’s recorded baseline and the node identity are unchanged, the previous install journal is kept under a new name and seeding succeeds on retry. It replays an interrupted rollback and checks real systemd output to confirm cancellation of a stalled NetBird start.

The [boot tests](../../tests/installer/boot_test.go) check that a failed baseline prevents NetBird startup and that restarts recheck live protection. They queue the packaged units under real systemd with delayed network and agent startup. They interrupt `switched` and `rolling_back`, then check the journal, running binaries, health evidence and forwarding block. With the timer stopped, a separate test interrupts `checking` and checks that the agent requests an independent updater run.

`RerunInstaller` is:

```sh
fvpn-node-install install --json \
  --manifest <manifest.json> --artifact <artifact.tar.zst> --trust <trust.json> \
  --control-url <https-url> --server-ca <ca.pem> --trust-bundle <node-trust.json> \
  --host-reserve-bps <positive-integer> --snat <ipv4> \
  --netbird-management-url <https-url> \
  --token-file <path-mode-0600>
```

Omit `--token-file` on a rerun after local enrollment commits. Hash, before and after, with the agent stopped if the hash must be byte-stable: `identity/key.pem`, `identity/cert.pem`, `identity/node.json`, `state/usage.db` (and `usage.db-wal` when present), `/etc/machine-id`, and `readlink /opt/vpn-node/current`. `already_current` keeps those hashes. Use `upgrade` for the journaled apply path to a newer release.

`ControlledReinstall` is:

```sh
fvpn-node-install reenroll --json --token-file <path-mode-0600>
```

Exit 0 and status `reenrolled` means the new `node.json` incarnation differs, `identity.retired/<utc>/` exists and is mode 0700, and `usage.db` was not deleted. The old certificate's rejection by central is still lab evidence (ENR-02).

## Evidence limits after follow-up 7

[Follow-up 7](install-followup7-2026-10-31.md) consumes devstack 19's successful
serving-node correlated upgrade and candidate revoke/re-enrollment seed, and
updates 10's installer → updater → production central receipt extension.
The privileged installer test separately proves delivery through the unchanged
rendered updater config to its mTLS test central. These are scoped observations,
not blanket AT or fleet-rollout acceptance.

Physical arm64 execution, cold boot, power-loss recovery, production signing /
distribution / rollout and real-device kernel/throughput bounds remain 待實測.
The 30 s checkpoint wait and 100 ms poll are engineering bounds, not measured
SLOs. This lane does not close D-105 retired-stream delivery, full
AT07/AT09/AT25/AT26, SECOPS-21, or the cross-lane network investigations.
