# Troubleshoot a node installation

Start with the installer’s last line and these read-only checks on the affected node. Keep the output private. Share only redacted error codes, the failing step and the release version. Never include a token, key, certificate or environment dump.

```sh
fvpn-node-install check --json
systemctl status fvpn-baseline.service fvpn-netbird.service fvpn-node-netbird-up.service
```

[Check](install.md#check) reports local drift (exit 2). A healthy result alone cannot show that control accepted an update or that members can use the exit.

## NetBird stays down

- Inspect the baseline and NetBird journals for this boot. A failed baseline, a busy node lock or an unsuccessful pre-start verification can prevent startup. Even an active baseline unit needs a fresh check of kernel protection on each NetBird start. Preserve the rules and lock. Never start the daemon outside the [packaged units](install.md#units).
- Check the selected release, unit files and update journal. Let recovery finish. Fix the reported drift before retrying the interrupted installer operation. If the installer cannot confirm cancellation of NetBird-up, follow the [stop and state checks](install.md#units) first.
- If only NetBird-up is waiting, check the agent’s enrollment and connection to control. Allow up to 60 seconds for the setup key and another 60 for connection. A confirmed identity conflict can end this wait early. Check file types without printing their contents. The poll accepts regular files for `node.json` and `setup.key`. A pipe at `node.json` cannot hold the wait open. Do not create a setup key by hand.
- An installer result of `baseline_failed` after activation concerns updater seeding. Keep the installed identity, archive, signed manifest and journal. Correct the cause and repeat `install` with that same signed release. Do not re-enroll to retry seeding.

## An older installation cannot pass the boot checks

Use the verified new installer and a compatible signed release. Before changing identity, use [ordinary upgrade](install.md#upgrade) if possible. If re-enrollment is already pending, use [`upgrade --repair-boot-only`](install.md#repair-boot-protection-only) for a missing or incompatible boot installation. Check for `boot_repaired`. The repair leaves the active agent and enrollment unchanged. Check [which step can resume](#re-enrollment-stopped) before retrying. Preserve any custom files and all installer journals. If the installer reports a conflict at `fvpn-netbird.service`, compare the unit with the installation’s `boot-ownership.json`. Repair can recreate a missing unit but refuses a replacement that fails those checks. A matching name alone cannot prove ownership.

If rollback failed during a write, keep the journal, backups and live files. A write failure can leave complete files from different revisions. Correct the disk or access problem and repeat the interrupted operation. Verify the helper, both units and the ownership record together before starting services.

## Re-enrollment stopped

Read the [re-enrollment procedure](install.md#reenroll-62-at07) before retrying. Keep `reenroll.pending`, the original enrollment address and the exact absolute token path. The resolved address is pinned even when it came from `agent.json`. Changing the default cannot redirect a retry. If an older record has no origin, specify the original address with `--enroll-url` when retrying with a token. Stop if you cannot establish that address.

**If the installer cannot confirm that the current agent protects the database during retirement**, it exits 1 before stopping services, consuming the supplied token or moving files. This check runs before a new retirement, a replacement and an interrupted move. A release label, a staged archive or a repaired boot helper cannot establish compatibility.

- **No pending request** — Activate a verified compatible release through [ordinary upgrade](install.md#upgrade) first. Check which release is actually active, including after rollback.
- **Pending request requiring a move** — Normal `install` and `upgrade` are blocked. Keep the marker, token, identity, usage and both directories intact. An older agent may open a split database and lose uncheckpointed data. Prevent it from starting, including on reboot. Ask the operator to restore a verified compatible active release before retrying. The installer cannot perform that recovery itself. If the operator cannot establish a safe recovery, stop. Never force the `current` link, delete the marker or purge to bypass the check.

| Last confirmed step | Next action |
|---|---|
| `retiring` still present in `reenroll.pending` | Keep services stopped. Preserve the live files and the recorded `identity.retired` directory. With a verified compatible active agent, fix the disk or access problem and retry the same command. The installer finishes moving the same incarnation before enrollment. Never merge directories or overwrite a collision. |
| Request sent, answer uncertain | Preserve the pending key, request and database together. Retry with the original token file. Check control for an earlier acceptance. |
| Original identity accepted, no `retiring`, activation unfinished | Remove only the consumed file or move a replacement aside. Use the original `--token-file` argument with the file absent. Even on an older release, activation can resume without the retirement probe or a new exchange. The usual identity, path, origin, release and boot checks apply. Success clears the marker after activation. |
| Committed identity belongs to a different node than retained usage | The token was spent. Review both node records in control. Only with a verified compatible active agent and the original token path hash in the pending record, obtain a fresh token for the **original** node and retry at the recorded path and address. This keeps the ledger. Resolve the unintended enrollment separately in control. |
| Ownership cannot be established | Stop and investigate the reported store or missing evidence. A timeout alone cannot establish a mismatch. |

A compatible agent checks `reenroll.pending` before opening SQLite. An unreadable or malformed marker blocks startup. While `retiring` is present, `fvpn-agent run` reports the interruption and exits 0 to avoid exhausting systemd’s restart limit. This exit does not mean the agent is ready. A manual `step` still fails. The installer refuses two copies of the main database before opening either. Preserve both sets. It cannot recover a WAL that an older agent has already lost.

If the installer cannot confirm the enrolled identity, check that the identity files, `agent.db` and any `agent.db-wal` and `agent.db-shm` belong together. A legacy move with no recorded destination may leave an enrolled database without the identity, or only its sidecars. Restore a matching set before retrying. Never open a fresh database over those files. The identity check accepts SQLite `user_version` 1, 2 or 3. For another version, stop and verify compatibility. Never edit the version to force a retry.

Never use `remove --purge` to retry. It destroys usage and identity history. Account for all pending usage before deliberately replacing a node.

## A preview network object has no ownership mark

Use the [review and confirmation procedure](install.md#recover-preview-network-objects). A successful review alone changes no ownership. Confirm only after independently verifying uninterrupted exclusive ownership and idleness. If marking stopped partway, preserve the receipt, repeat the review and stop if the boot, bindings or review ID changed. Run the intended upgrade or removal separately.

- Preserve `owned.json`, the current and rotated journals, `preview-network.json` and `preview-network.id`. If the ID survives without the receipt, or the two disagree, restore the matching records from this installation. Older receipts without a separate ID remain readable.
- If both files are missing and history shows only an unconfirmed creation, even a matching alias cannot authorize removal. Restore the original evidence. An ordinary installer creation confirmed in a committed journal or the active open journal can independently establish creation. A preview repair never supplies that ordinary confirmation.
- After completed adoption, the installer may repair an absent object. It saves the replacement’s boot and live binding in `recreated` only after creating, marking and reading it back. A still-present object keeps its binding. Stop on a mismatch, even if its name or alias looks familiar.
- For a repaired object, removal uses the binding in `owned.json` (`preview_creations`). Rollback uses `preview_creation` from the confirming journal entry. Even when both review files are lost, that evidence can authorize cleanup of **only that creation**. The boot, kind, name, index, link address or namespace device and inode, ownership mark and idle state must still match. A surviving receipt must agree. A copied alias or reused index is insufficient. Preserve the records for other objects. Successful cleanup retires each repaired claim separately.
- Pending marking also blocks `image-prepare --i-am-building-an-image`. Resolve the interruption on the original boot before preparing an image. Never clone a partially marked installation.

## 排除安裝問題

請先在節點查看最後一行訊息與上方檢查結果，勿公開機密。NetBird 未啟動時，請檢查基準服務與本次開機的日誌，切勿略過防護。若啟用後才出現 `baseline_failed`，請修正更新程式的基準建立問題，再用相同的已簽署版本執行 `install`。

若安裝程式無法確認目前的代理程式能在移動身分時保護資料庫，會在停止服務、耗用權杖或移動檔案前以代碼 1 結束。若尚無待處理的請求，請先升級並確認已驗證的相容版本正在使用。若已在重新註冊且還需移動身分，則一般安裝和升級都會遭拒。單獨修復開機防護不會更換代理程式。請保留標記、權杖、身分、用量與兩邊的檔案，防止舊版啟動或重開機後開啟分散在兩處的資料庫。請由維運人員評估能否安全恢復相容版本，無法確認時就停止。切勿強制切換版本、刪除標記或清除資料。

若尚未收到明確回覆，請保留原權杖與請求。若原節點已獲接受且沒有 `retiring`，請沿用原權杖路徑並確認檔案已移除。舊版也可在通過其他檢查後接續啟用，無須再查驗移動防護或交換權杖。若已確認新身分與保留用量分屬不同節點，請先核對兩筆紀錄。只有目前版本相容且已記錄原權杖路徑雜湊時，才可沿用原路徑與位址，以原節點的新權杖重試。若舊紀錄沒有註冊位址，用權杖重試時須以 `--enroll-url` 指定原位址。

若 `reenroll.pending` 仍有 `retiring`，請保持服務停止，保留兩邊檔案，確認目前版本相容並修正磁碟或權限問題後再重試。相容的代理程式會在開啟 SQLite 前檢查標記。移動尚未完成時，`fvpn-agent run` 會顯示原因並以代碼 0 結束，這不代表已可提供服務。若兩邊各有一份主資料庫，切勿自行合併或覆寫。若舊版未記錄移入目錄，請先還原相符的身分、`agent.db` 及其 WAL、SHM。身分核對只接受 SQLite 結構版本 1、2、3，請勿自行改寫版本。

預覽版網路物件缺少標記時，請另查擁有權。若 `preview-network.id` 仍在但缺少 `preview-network.json`，或兩者不符，請還原同一次安裝的紀錄與日誌。兩者都遺失而只剩建立意圖時，即使別名相符也不能據此刪除。若物件經過重建，移除時可依 `owned.json` 的 `preview_creations` 核對，回復則依日誌確認建立時寫入的 `preview_creation` 核對。即使兩份檢視紀錄都遺失，仍須逐一核對開機識別碼、種類、名稱、索引、介面位址或命名空間的裝置與 inode、標記和閒置狀態。尚存的收據也必須相符。標記未完成時請勿重開機或製作映像檔。
