# Changelog / 版本紀錄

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
  pages of exits, flags a partial list and keeps member and administrator
  sign-ins separate.
- **Operations** — Build the central tools and systemd units together. Check
  versions, settings and connections before startup. Both checks refuse to
  connect to remote databases without verified TLS. The installer identifies
  the failed step and reports rollback problems. Enrollment errors omit
  reply details. Lab settings print a TEST ONLY notice.
- **Node updates** — Each issued probe allows one attempt. Only permitted
  sockets and established replies count. Member counters must stay unchanged.
  A reinstall keeps the node’s settings and history and clears the previous
  installation’s health and release reports.
- **Distribution** — Linux server archives and Windows and macOS ZIPs for
  amd64 and arm64 ship with checksums. GitHub Actions records a build provenance
  attestation for each archive in `SHA256SUMS`.
  There is no operator signature. See [verification](packaging/distribution/VERIFY.md)
  and [measurements still required](docs/DELIVERY.en.md).

**Known limits**

- **Tunnel probe** — Synthetic probe attestation verifies local bidirectional forwarding through the permitted sockets, but production still lacks an authenticated, challenge-bound endpoint receipt confirming remote identity and the observed public egress address.
- **PostgreSQL files** — The PostgreSQL file pre-check skips `SSL_CERT_FILE` when `sslrootcert=system` and skips all files for a URI with a literal question mark, slash or comma inside a bracketed host, so these files can exceed 1 MiB and a named pipe can block checks or startup. A PostgreSQL file replaced between the pre-check and the driver’s own read is not detected. The driver reads the root CA file even with `sslmode=disable` on TCP connections, so the 1 MiB and regular-file rule applies to it in that mode too.
- **Re-enrollment** — Use a token for the same node record with `reenroll`. With a token for another node record, the agent refuses the retained usage store and never writes `setup.key`. After 60 seconds `fvpn-node-netbird-up.service` times out waiting for the file and `reenroll` fails, naming that unit. To move the host to another node record, use `remove --purge` and then `install`.

首個正式版供自行部署，GitHub 標示為 Latest。專案只發布軟體與網站，未提供代管 VPN 服務。

- **管理後台**可分別篩選連線與流量紀錄、查詢回報出口、搜尋稽核紀錄及重試單一節點的更新。群組、節點與版本清單可繼續載入，網域檢查會依啟用中的 DNS 設定檔所引用的規則與威脅名單判斷。自動探索只在首次拒絕授權或判定變更時記錄拒絕原因，管理員每次主動嘗試授權都會留下稽核紀錄。
- **會員入口**依系統列出設定步驟，可複製 NetBird 的出口名稱、查看每日用量與續訂狀態。出口清單會接續讀取後面的頁面，只顯示部分出口時會提醒會員。會員與管理員各自登入。
- **維運工具**可一次建置中央程式與 systemd 單元，啟動前可核對版本、設定及連線。若遠端資料庫未使用可驗證伺服器身分的 TLS，兩項檢查都會拒絕連線。安裝程式會指出失敗步驟及回復時遇到的問題。註冊失敗時不會列出回應細節，啟用實驗環境設定時會顯示 TEST ONLY 提醒。
- **節點更新**時，每次核發的隧道探測只能嘗試一次。只有獲准端點的流量與已建立連線的回應才計入雙向探測，會員計數器必須維持不變。重裝會保留節點設定與歷程，並清除上次安裝的健康狀態與版本回報。
- **發行檔**涵蓋 Linux 伺服器及 Windows、macOS 桌面端的 amd64、arm64 版本，附雜湊清單。GitHub Actions 為 `SHA256SUMS` 中每個壓縮檔記錄建置來源證明，未經營運者簽署。詳見[驗證指南](packaging/distribution/VERIFY.md)與[待實測項目](docs/DELIVERY.md)。

**已知限制**

- **隧道探測** — 合成探測證明可驗證節點經由獲准端點進行雙向轉送，但正式環境仍缺少與本次挑戰綁定且經過身分驗證的端點回執，無法確認遠端身分及其實際觀測到的公用出口 IP 位址。
- **PostgreSQL 檔案** — 設定 `sslrootcert=system` 時，PostgreSQL 檔案預檢會略過 `SSL_CERT_FILE`，若 URI 主機名稱的方括號內有未編碼的問號、斜線或逗號，則會略過該連線的所有檔案，因此這些檔案可能超過 1 MiB，具名管道（FIFO）也可能使檢查或啟動停滯。預檢完成後到驅動程式實際讀取前，若 PostgreSQL 檔案遭到替換，系統無法偵測。使用 TCP 連線時，即使設定 `sslmode=disable`，驅動程式仍會讀取根 CA 憑證檔，因此仍須使用不超過 1 MiB 的一般檔案。
- **重新註冊** — 執行 `reenroll` 時，請使用同一筆節點紀錄的註冊權杖。若使用其他節點紀錄的權杖，代理程式會拒絕沿用保留的用量資料庫，也不會寫入 `setup.key`。`fvpn-node-netbird-up.service` 等待 60 秒後逾時，`reenroll` 會失敗並指出該單元。若要將主機改用另一筆節點紀錄，請先執行 `remove --purge`，再執行 `install`。

[preview-20261222-5ea308e6](https://github.com/TED-H-com/Freedom-VPN/releases/tag/preview-20261222-5ea308e6) — Superseded by v1.0.0, still downloadable. 預覽版已由正式版取代，仍可下載。
