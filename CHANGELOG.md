# Changelog / 版本紀錄

## [v1.0.0](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.0) · 2026-12-23

First formal release for self-hosting, marked Latest on GitHub. The project
publishes software and a site. It operates no hosted VPN service.

- **Administration** — Filter devices by observed connection or metered traffic,
  find the reporting exit, search audit history and retry a failed node update.
  Load more groups, nodes and releases. Check domains against the rules and
  feeds selected by the active DNS profile.
- **Members** — Follow setup steps for your system, copy an exit’s NetBird name
  and review daily usage and subscription renewal. The portal reads later
  pages of exits and keeps member and administrator sign-ins separate.
- **Operations** — Build the central tools and systemd units together. Check
  versions, settings and connections before startup. Both checks refuse to
  connect to remote databases without verified TLS. The installer identifies
  the failed step and reports rollback problems.
- **Node updates** — An issued tunnel probe passes only when traffic crosses
  the node both ways and member counters stay unchanged. A reinstall keeps
  the node’s settings and history and clears the previous installation’s
  health and release reports.
- **Distribution** — Linux server archives and Windows and macOS ZIPs for
  amd64 and arm64 ship with checksums. GitHub Actions records a build provenance
  attestation for each archive in `SHA256SUMS`.
  There is no operator signature. See [verification](packaging/distribution/VERIFY.md)
  and [measurements still required](docs/DELIVERY.en.md).

首個正式版供自行部署，GitHub 標示為 Latest。專案只發布軟體與網站，未提供代管 VPN 服務。

- **管理後台**可分別篩選連線與流量紀錄、查詢回報出口、搜尋稽核紀錄及重試單一節點的更新。群組、節點與版本清單可繼續載入，網域檢查會依啟用中的 DNS 設定檔所引用的規則與威脅名單判斷。
- **會員入口**依系統列出設定步驟，可複製 NetBird 的出口名稱、查看每日用量與續訂狀態。出口清單會接續讀取後面的頁面，會員與管理員各自登入。
- **維運工具**可一次建置中央程式與 systemd 單元，啟動前可核對版本、設定及連線。若遠端資料庫未使用可驗證伺服器身分的 TLS，兩項檢查都會拒絕連線。安裝程式會指出失敗步驟及回復時遇到的問題。
- **節點更新**時，若有核發隧道探測，必須量到雙向流量通過節點，且會員計數器維持不變，探測才算通過。重裝會保留節點設定與歷程，並清除上次安裝的健康狀態與版本回報。
- **發行檔**涵蓋 Linux 伺服器及 Windows、macOS 桌面端的 amd64、arm64 版本，附雜湊清單。GitHub Actions 為 `SHA256SUMS` 中每個壓縮檔記錄建置來源證明，未經營運者簽署。詳見[驗證指南](packaging/distribution/VERIFY.md)與[待實測項目](docs/DELIVERY.md)。

[preview-20261222-5ea308e6](https://github.com/TED-H-com/Freedom-VPN/releases/tag/preview-20261222-5ea308e6) — Superseded by v1.0.0, still downloadable. 預覽版已由正式版取代，仍可下載。
