# Changelog / 版本紀錄

## [v1.0.1](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.1) · 2026-12-27

- **First exit** — The Linux server kit includes an optional [DNS policy relay](docs/dns/relay.md) for one exit and its central resolver. Administrators can refresh node checks before publication. Members can check access, device limits, exit names and account usage on the setup page.
- **第一個出口** — Linux 套件隨附可選用的 [DNS 政策中繼](docs/dns/relay.md)，連接單一出口與中央解析器。管理員可在上架前重新讀取節點回報。會員可在設定頁面檢查資格、裝置額度、出口名稱與帳號用量。

- **Node startup** — Use the updated [node installer](docs/node/install.md#units). NetBird requires a verified forwarding baseline and checks live enforcement again before each daemon start. If verification fails, NetBird stays down. The boot checker survives release rollback. For incompatible boot units, see [boot-only repair](docs/node/install.md#repair-boot-protection-only).
- **PostgreSQL** — Preflight rejects malformed bracketed hosts, checks the files selected by the driver, including system CA overrides, and detects persistent file replacements during parsing. Selected files must be regular and at most 1 MiB. To disable password-file lookup, use `passfile=''` in a keyword DSN or `passfile=` in a URI query. Keep paths stable through TLS use.
- **Re-enrollment** — Before starting or resuming an identity move, the installer verifies that the active agent checks for an interrupted move before opening SQLite. Failure leaves services and the token untouched. A confirmed usage mismatch stops activation before the setup-key wait. Check both records in control. [Recovery](docs/node/install-troubleshooting.md#re-enrollment-stopped) may require operator intervention on older releases. A pending request blocks normal upgrades. An accepted original identity can resume activation without another move.
- **Preview recovery** — [Review unmarked network objects](docs/node/install.md#recover-preview-network-objects) with `adopt-preview-network`. Verify exclusive ownership and idleness independently before passing the review ID to `--confirm-ownership`. Keep both review files until cleanup finishes. A recreated object must match its recorded boot and exact binding. Upgrade or remove separately.
- **First start** — [Guided activation](docs/handover/first-deployment.md#guided-first-start-test-only) in the Linux server archive checks the two central services and can resume after interruption. Use only in isolated staging. Verify NetBird policy removal manually. Exit publication remains an explicit administrator action.
- **Portal** — Wide tables keep Chinese headings together on small screens. Focus the table region and use the arrow keys to scroll sideways.

[Verify](packaging/distribution/VERIFY.md) the six unsigned archives with `SHA256SUMS` and GitHub build provenance. Test node updates use dedicated TEST ONLY signing keys. No hosted VPN service or production deployment. Member IPv6 remains blocked. See [verification limits](docs/DELIVERY.en.md#verification-scope-and-known-limits).

- **節點啟動** — 請用新版[節點安裝程式](docs/node/install.md#units)部署防護。NetBird 須先通過基準檢查，每次啟動前還會重新核對核心防護。驗證失敗就不啟動。開機檢查程式不受版本回復影響。若開機單元不相容，請參閱[單獨修復開機防護](docs/node/install.md#repair-boot-protection-only)。
- **PostgreSQL** — 預檢會拒絕方括號格式錯誤的主機位址，依驅動程式選用的設定檢查檔案（含另行指定的系統 CA），並偵測解析前後仍可見的替換。檔案須為不超過 1 MiB 的一般檔案。要停用密碼檔查詢，請在關鍵字格式的 DSN 設定 `passfile=''`，或在 URI 查詢參數中加入 `passfile=`。使用 TLS 期間請保持路徑不變。
- **重新註冊** — 移動身分或接續移動前，安裝程式須確認目前的代理程式會在開啟 SQLite 前檢查移動是否中斷。若無法確認，就不會停止服務或耗用權杖。若確認用量歸屬衝突，會在等待設定金鑰前停止啟用。請在控制端核對兩筆紀錄。舊版可能須由維運人員[協助復原](docs/node/install-troubleshooting.md#排除安裝問題)。請求未完成時一般升級會遭拒。若原節點已獲接受，可直接接續啟用。
- **預覽版復原** — 用 `adopt-preview-network` [檢視未標記的網路物件](docs/node/install.md#recover-preview-network-objects)。另行核實專屬擁有權並確認物件閒置後，才能透過 `--confirm-ownership` 傳入檢視 ID。請保留兩份檢視紀錄直到清理完成。重建的物件仍須符合所記錄的開機及物件識別資料。升級或移除需另行執行。
- **首次啟動** — Linux 伺服器套件的[啟動引導](docs/handover/first-deployment.md#guided-first-start-test-only)會檢查兩個中央服務，中斷後可接續執行，僅供隔離測試。請自行核對 NetBird 預設政策已移除。出口仍須由管理員另行上架。
- **入口網站** — 在小螢幕上，寬表格的中文欄名不再逐字換行。將焦點移至表格區域，即可用方向鍵左右捲動。

六個壓縮檔未經營運者簽署，請用 `SHA256SUMS` 與 GitHub 建置來源證明[驗證](packaging/distribution/VERIFY.md)。測試節點更新另用專用的 TEST ONLY 簽章金鑰。專案未提供代管服務，也未部署正式環境。會員端 IPv6 仍受阻。詳見[驗證界線](docs/DELIVERY.md#驗證範圍與已知限制)。

## [v1.0.0](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.0) · 2026-12-23

First formal release for self-hosting, marked Latest on GitHub. The project
publishes software and a site. It operates no hosted VPN service.

- **Administration** — Filter devices by observed connection or metered traffic,
  find the reporting exit, search audit history and retry a failed node update.
  Load more groups, nodes and releases. Check domains against the rules and
  feeds selected by the active DNS profile. Discovery records new or changed
  denials. Every administrator authorization attempt is audited.
- **Members** — Follow setup steps for your system, copy an exit’s NetBird name
  and review daily usage and subscription renewal. The portal reads later
  pages, sorts exits by region, name and ID, and flags partial lists.
  Refresh after an upgrade if paging fails. Member and administrator
  sign-ins stay separate.
- **Operations** — Build the central tools and systemd units together. Check
  versions, settings and connections before startup. Both checks refuse to
  connect to remote databases without verified TLS. The installer identifies
  the failed step and reports rollback problems. Enrollment errors omit
  reply details. Lab settings print a TEST ONLY notice. Check who set a
  worker hold before retrying a hold or release, even after a lock refusal.
- **Node updates** — Each issued probe allows one attempt. Only permitted
  sockets and established replies count. Member counters must stay unchanged.
  A reinstall keeps the node’s settings and history and clears the previous
  installation’s health and release reports. Only reports from the original
  installation can confirm its route changes. The installer verifies files
  and ownership before changes. First boot can resume after enrollment. Interrupted updates
  can restart verification or roll back while member traffic stays blocked.
- **Node recovery** — After a refusal restores the old identity, retry
  `reenroll` with the corrected address. For an unfinished request, retry
  at the original address or purge and reinstall. The installer waits up
  to 120 seconds for NetBird startup and reports the available systemd
  result and last unit log line on failure. A matching `install` can finish
  the first baseline after an interruption. Revocation now withdraws the route
  without reading NetBird’s peer, nameserver or policy list.
- **Distribution** — Linux server archives and Windows and macOS ZIPs for
  amd64 and arm64 ship with checksums. GitHub Actions records a build provenance
  attestation for each archive in `SHA256SUMS`.
  There is no operator signature. See [verification](packaging/distribution/VERIFY.md)
  and [measurements still required](docs/DELIVERY.en.md).

**Release checks** — 1,701 portal tests passed in 157 test files. On the hosted runner, 32 of 33 end-to-end scenarios passed, 1 was blocked (`member-ipv6`) and 0 failed.

**Known limits**

- **Tunnel probe** — Synthetic probe attestation verifies local bidirectional forwarding through the permitted sockets, but production still lacks an authenticated, challenge-bound endpoint receipt confirming remote identity and the observed public egress address.
- **PostgreSQL files** — The PostgreSQL file pre-check skips `SSL_CERT_FILE` when `sslrootcert=system` and skips all files for a URI with a literal question mark, slash or comma inside a bracketed host, so these files can exceed 1 MiB and a named pipe can block checks or startup. A PostgreSQL file replaced between the pre-check and the driver’s own read is not detected. The driver reads the root CA file even with `sslmode=disable` on TCP connections, so the 1 MiB and regular-file rule applies to it in that mode too.
- **Re-enrollment** — Use a token for the same node record with `reenroll`. With another node’s token, the agent refuses the retained usage store and never writes `setup.key`. After 60 seconds `fvpn-node-netbird-up.service` times out waiting for it. `reenroll` reports the failed unit and both recovery options. Unfinished re-enrollment blocks `remove`, `install`, `upgrade` and `image-prepare`. Retry `reenroll` with the original token file path and enrollment address, or run `remove --purge` to discard the request, current and retired identities, usage data and update journal before reinstalling. For a different node record, purge first, then run `install`.
- **Installer compatibility** — Keep other workloads from reusing link or namespace names during installation, rollback or removal because a name can change between the final ownership check and marking or deletion. Older installers left dummy links and network namespaces unmarked, so removal can stop after deleting the service units if those objects are still present. Verify uncertain package ownership manually. The installer reads release history only from update journal schemas 1 and 2. When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active. The installer cannot repair a malformed enrollment reply from control.
- **Boot recovery** — At boot the watchdog and agent can start independently of NetBird, but an automatically restored tunnel may forward traffic before the kernel drop rules are installed. If the service manager refuses the agent’s request to start the updater, member forwarding remains blocked until an independent updater completes recovery.
- **Route withdrawal** — After an upgrade, a withdrawal stays `partially_succeeded` if the original installation cannot be verified. Check the exit’s current intent and the new operation for it. Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again.

首個正式版供自行部署，GitHub 標示為 Latest。專案只發布軟體與網站，未提供代管 VPN 服務。

- **管理後台**可分別篩選連線與流量紀錄、查詢回報出口、搜尋稽核紀錄及重試單一節點的更新。群組、節點與版本清單可繼續載入，網域檢查會依啟用中的 DNS 設定檔所引用的規則與威脅名單判斷。自動探索只在首次拒絕授權或判定變更時記錄拒絕原因，管理員每次主動嘗試授權都會留下稽核紀錄。
- **會員入口**依系統列出設定步驟，可複製 NetBird 的出口名稱、查看每日用量與續訂狀態。出口清單會接續讀取後面的頁面，依地區、名稱與 ID 排序，只顯示部分出口時會提醒會員。升級後若無法接續讀取，請重新整理頁面。會員與管理員各自登入。
- **維運工具**可一次建置中央程式與 systemd 單元，啟動前可核對版本、設定及連線。若遠端資料庫未使用可驗證伺服器身分的 TLS，兩項檢查都會拒絕連線。安裝程式會指出失敗步驟及回復時遇到的問題。註冊失敗時不會列出回應細節，啟用實驗環境設定時會顯示 TEST ONLY 提醒。即使資料庫因鎖定衝突拒絕操作，重試暫停或解除暫停前仍須核對設定者。
- **節點更新**時，每次核發的隧道探測只能嘗試一次。只有獲准端點的流量與已建立連線的回應才計入雙向探測，會員計數器必須維持不變。重裝會保留節點設定與歷程，並清除上次安裝的健康狀態與版本回報。路由驗證只採用原安裝身分的回報。安裝程式會先核對檔案與擁有權。首次開機可在註冊後接續啟用。更新中斷後，可在封鎖會員流量轉送的情況下重新驗證或回復版本。
- **節點復原** — 註冊遭拒且舊身分已還原時，可修正位址後重試 `reenroll`。若請求尚未完成，可沿用原位址重試，或清除資料後重新安裝。安裝程式最多等待 NetBird 啟動 120 秒，失敗時會列出可取得的 systemd 執行結果與服務單元的最後一行日誌。初次建立基準中斷後，可用相同版本執行 `install` 接續完成。撤銷節點時，系統無須讀取 NetBird 的對等端、名稱伺服器或政策清單，就能撤回路由。
- **發行檔**涵蓋 Linux 伺服器及 Windows、macOS 桌面端的 amd64、arm64 版本，附雜湊清單。GitHub Actions 為 `SHA256SUMS` 中每個壓縮檔記錄建置來源證明，未經營運者簽署。詳見[驗證指南](packaging/distribution/VERIFY.md)與[待實測項目](docs/DELIVERY.md)。

**發行測試** — 入口網站共 157 個測試檔，1,701 項測試通過。代管執行器上的端對端測試共 33 個情境，32 個通過、1 個受阻（`member-ipv6`）、0 個失敗。

**已知限制**

- **隧道探測** — 合成探測證明可驗證節點經由獲准端點進行雙向轉送，但正式環境仍缺少與本次挑戰綁定且經過身分驗證的端點回執，無法確認遠端身分及其實際觀測到的公用出口 IP 位址。
- **PostgreSQL 檔案** — 設定 `sslrootcert=system` 時，PostgreSQL 檔案預檢會略過 `SSL_CERT_FILE`，若 URI 主機名稱的方括號內有未編碼的問號、斜線或逗號，則會略過該連線的所有檔案，因此這些檔案可能超過 1 MiB，具名管道（FIFO）也可能使檢查或啟動停滯。預檢完成後到驅動程式實際讀取前，若 PostgreSQL 檔案遭到替換，系統無法偵測。使用 TCP 連線時，即使設定 `sslmode=disable`，驅動程式仍會讀取根 CA 憑證檔，因此仍須使用不超過 1 MiB 的一般檔案。
- **重新註冊** — 執行 `reenroll` 時，請使用同一筆節點紀錄的註冊權杖。若使用其他節點的權杖，代理程式會拒絕沿用保留的用量資料庫，也不會寫入 `setup.key`。`fvpn-node-netbird-up.service` 等待該檔案 60 秒後逾時，`reenroll` 會指出啟動失敗的服務單元及兩種處理方式。重新註冊尚未完成時，安裝程式會拒絕 `remove`、`install`、`upgrade` 和 `image-prepare`。請使用原本的權杖檔案路徑及註冊位址重試 `reenroll`，或執行 `remove --purge`，刪除待處理的請求、目前及已停用的身分、用量資料與更新日誌後，再重新安裝。若要改用另一筆節點紀錄，請先清除上述資料，再執行 `install`。
- **安裝程式相容性** — 安裝、復原或移除期間，請您避免讓其他工作負載重用網路介面或網路命名空間的名稱，因為最後一次確認擁有權後，在標記或刪除物件前，該名稱仍可能改指其他物件。舊版安裝程式建立的虛擬網路介面（dummy）和網路命名空間沒有擁有權標記，如果這些物件仍存在，移除程序可能在刪除服務單元後停止。若舊版紀錄無法證明套件的擁有權，請先人工核對。安裝程式只能從格式版本為 1 或 2 的更新日誌讀取版本歷程。復原預覽版本未完成的安裝時，由於當時的安裝程式只記錄停止要求，未記錄服務原本的執行狀態，因此可能會啟動原本已停止的服務。若控制端傳回的註冊回應格式錯誤，安裝程式無法修正。
- **開機復原** — 開機時，看門狗與代理程式可各自啟動，無須等待 NetBird，但若通道自動重新連線，在核心套用丟棄封包的規則前，仍可能轉送流量。若服務管理員拒絕代理程式提出的啟動要求，會員流量轉送會持續受封鎖，直到獨立的更新程式完成復原。
- **撤回出口路由** — 升級後，若無法確認原安裝身分，撤回作業會維持 `partially_succeeded`。請核對出口目前的設定，並查看對應的新作業。撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。

[preview-20261222-5ea308e6](https://github.com/TED-H-com/Freedom-VPN/releases/tag/preview-20261222-5ea308e6) — Superseded by v1.0.0, still downloadable. 預覽版已由正式版取代，仍可下載。
