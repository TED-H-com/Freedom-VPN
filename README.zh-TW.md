# Freedom VPN

[English](README.md) · **繁體中文**

[專案網站](https://ted-h-com.github.io/Freedom-VPN/) · [Project website](https://ted-h-com.github.io/Freedom-VPN/en/) · [交付導覽](docs/DELIVERY.md)

**以自己的節點，管理會員 VPN。**

Freedom VPN 是供團隊在自有基礎設施上建立會員制 VPN 的開源平台，集中管理訂閱、
裝置、用量與不同地點的 Ubuntu 出口節點，採用自架 NetBird 與官方 App 提供 VPN 連線。

- **會員**在入口網站查看訂閱、管理裝置與掌握用量，再透過 NetBird 官方 App 連線。
- **管理員**設定各群組可用的出口，查詢哪些會員連過線、哪些裝置有流量，以及最近由哪個出口回報。
- **維運者**依同一套部署、更新與復原流程，註冊及維護節點。

NetBird 提供覆疊網路與連線協調；Freedom VPN 在此基礎上加入會員、帳務、政策
與節點管理。

## 提供哪些功能

| 領域 | 功能 |
|---|---|
| 會員與裝置 | 將訂閱與服務資格串接，管理裝置額度、會員停權與裝置撤銷 |
| 各地出口 | 註冊 Ubuntu 節點、指定會員群組、檢查就緒狀態，並決定出口上架或停用 |
| 用量與公平使用 | 彙總同一會員跨裝置、跨出口的用量，搭配可設定的公平使用調速政策 |
| 出口隔離 | 在節點套用 Internet-only 轉送規則，將會員流量與宿主、內網及其他會員分開 |
| DNS 與網域政策 | 經由服務的 DNS 解析器，管理網域封鎖、允許清單與惡意網域防護 |
| 更新與復原 | 指定目標版本、追蹤簽章更新與健康檢查，並依版本回退及還原指南處理更新失敗 |

## 畫面

| 管理後台總覽 | 會員服務 |
|---|---|
| ![管理後台總覽：可服務出口、節點連線、更新結果與有效會員](apps/portal/docs/screenshots/admin-overview.png) | ![會員服務頁：服務資格、方案、服務到期日與公平使用重置時間](apps/portal/docs/screenshots/member-service.png) |
| 節點列表 | 用量與公平使用 |
| ![節點列表：各出口的控制連線、資料路徑、政策隔離與更新狀態](apps/portal/docs/screenshots/admin-nodes.png) | ![會員用量頁：已記錄的用量與生效中的公平使用調速](apps/portal/docs/screenshots/member-usage-throttled.png) |

入口網站提供繁體中文與英文介面。以上畫面取自入口網站的模擬模式與測試資料；頁首的身分切換只存在於該模式。
更多畫面見 [`apps/portal/docs/screenshots`](apps/portal/docs/screenshots)。

## 使用官方 App 連線

服務設定完成後，營運人員會提供會員入口與 NetBird 管理伺服器網址。
入口網站管理帳號，App 負責 VPN 連線。

1. **登入會員入口。** 確認有效的服務資格、裝置額度與可使用的出口。
2. **設定 NetBird。** 依[會員指南](docs/handover/member-guide.md)安裝指定版本的官方
   App，將 **Management URL（管理伺服器網址）** 設為營運人員提供的位址，並使用
   與會員入口相同的身分登入。
3. **確認裝置授權。** 回到入口網站的裝置清單，等待狀態顯示為 **authorized（已授權）**。
   身分、會員資格與裝置額度檢查通過後，系統會自動授權；若持續待處理，請聯絡營運人員。
4. **選擇出口。** 在 NetBird 手動選擇可使用的出口，讓流量經由該節點轉送。
   回到會員入口即可查看用量與公平使用狀態。

各平台安裝及 DNS 設定詳見[會員指南](docs/handover/member-guide.md)；
App 版本列於[版本表](docs/netbird/VERSIONS.md)（英文）。

## 架構如何運作

```mermaid
flowchart LR
    Portal[管理員與會員入口網站] --> Central[fvpn-control + fvpn-worker]
    Central --> DB[(PostgreSQL)]
    Central -. 政策與授權 .-> NetBird[自架 NetBird]
    NetBird -. 已核對身分的裝置連線觀測 .-> Central
    NetBird -. 連線協調 .-> App[NetBird 官方 App]
    NetBird -. 連線協調 .-> Exit[Ubuntu 出口節點]
    Central -. 簽章政策與租約 .-> Exit
    Exit -. 用量與觀測回報 .-> Central
    App == WireGuard 隧道：直連或 Relay ==> Exit
    Exit == 會員流量 ==> Internet[網際網路]
```

控制平台管理身分、設定與帳務；一般會員流量經由選定的出口轉送。每個出口執行
Node Agent 與 Updater，並透過 nftables 和流量控制執行政策。
[產品規格](docs/spec/PROJECT_SPEC.zh-TW.md) 說明完整架構。

### 查詢誰連過線

以管理員身分進入「裝置」，每列可核對會員與裝置。兩項篩選各自回答不同問題。

| 篩選 | 顯示的證據 |
|---|---|
| 只顯示觀測到連線的裝置 | Worker 核對會員身分後，最近一次觀測到已授權裝置連上 NetBird 的時間。 |
| 只顯示有流量紀錄的裝置 | 保留紀錄中最近一次有上傳或下載的計量區間結束時間。點選回報的出口可開啟節點頁。 |

可收藏 `/admin/devices?connections_only=true` 或 `/admin/devices?traffic_only=true`。
同時選取時，裝置必須符合兩項條件。裝置連上 NetBird 後可能還沒使用出口，
兩次輪詢之間的短連線也可能未被觀測到。這些時間無法證明裝置目前在線。

持有管理員工作階段時，可透過 [API](contracts/openapi.yaml) 查詢同時符合兩項條件的裝置。

```http
GET /api/v1/admin/devices?connections_only=true&traffic_only=true&limit=50
```

回應可包含 `member_display_name`、`last_peer_connected_at` 與 `last_traffic`，
後者含 `interval_end` 和 `node_id`。時間採 UTC。沿用游標時請維持相同篩選條件。
會員端回應維持原樣。Worker 每台裝置只保留最近一次連線觀測時間，沒有新增瀏覽目的地紀錄。

### 本機量測

會員與管理員的裝置清單共用分頁邏輯。後台以同一組篩選條件送出 API 請求並建立快取鍵。
若會員資格或裝置額度不符，拒絕授權的稽核紀錄會沿用第一次查到的裝置識別資料，
每次拒絕可省下一次資料庫查詢。

入口網站依語系重用日期格式化工具。處理 100 筆時間戳記的中位數從 **2.43 毫秒**
降至 **0.089 毫秒**。這是本機 Node.js 24.23.0 交替使用繁中與英文的 21 輪測量結果，
只計算格式化時間，未計入畫面繪製與網路延遲。

會員入口初始 JavaScript 從 645,503 降至 **452,323 位元組**，另有 195,361 位元組的
管理介面程式碼按需載入。在本機測試中，取得 NetBird 裝置清單的請求從 5 次降至 1 次。
同一會員有 32 台已知裝置時，PostgreSQL 17 實測的 pgx 呼叫從 136 次降至 **12 次**，
只有 1 台時維持 12 次。授權流程仍會重新核對群組。

## 建置中央服務與桌面端候選版

在乾淨的 Linux 工作目錄執行以下指令。建置需要 Go 1.27.3、Node.js 24、npm、
Python 3.11 以上、Git、Make、GNU tar、coreutils、gzip、zip 和 curl。建置程式會下載官方
安裝檔，並比對預先記錄的 SHA-256。

```sh
make release-bundles
cd "dist/distribution/$(git rev-parse HEAD)"
sha256sum --check SHA256SUMS
```

- **中央服務** — 解開 Linux `amd64` 或 `arm64` 封存檔。閱讀 `server/START.txt`，
  按[首次部署指南](docs/handover/first-deployment.md)設定 API、Worker 與入口網站。
  出口節點另走[簽章發行流程](docs/updates/release-process.md)。
- **桌面端** — 選擇符合 CPU（`amd64` 或 `arm64`）的 Windows 或 macOS（`darwin`）
  ZIP，依 `START.txt` 安裝內附的 NetBird 0.82.0 官方 App。從會員入口的「開始使用」
  複製管理伺服器網址，填入 Management URL，登入後手動選擇獲授權的出口。

### 升級與驗證

先備份資料庫，依[部署指南](docs/handover/deploy.md)以遷移帳號依序執行
`fvpn-migrate up` 與 `fvpn-migrate grants`。`00200` 和 `00201` 分別新增流量索引與裝置連線觀測表。
套件附的 systemd 服務會在啟動前檢查設定。備妥本機金鑰與憑證後，也可用各自的服務帳號執行下列指令。

```sh
fvpn-control -config /etc/fvpn/control.json -check-config
fvpn-worker -config /etc/fvpn/control.json -check-config
```

上述指令不會連線到外部服務或套用資料庫遷移。在 Linux amd64 測試機安裝
[發行驗證工具](packaging/distribution/VERIFY.md)、入口網站相依套件與 Playwright Chromium，
將 `FVPN_TEST_DATABASE_URL` 指向可拋棄的 PostgreSQL 17 測試庫管理連線，回到專案根目錄執行

```sh
make release-checks release-platforms release-sign-test release-e2e
```

瀏覽器測試直接使用解包後的 Linux amd64 服務與入口網站，QEMU 另測 arm64 設定檢查。
以同一批 325 MiB 候選包在本機進行三組配對測試，驗證耗時中位數從 2.58 降至 1.44 秒，
記憶體峰值中位數從 46,840 降至 20,364 KiB。

在 `main` 手動執行 **Release dry run** 會備妥六個候選包，並排程各平台的原生執行檢查。
演練使用一次性金鑰。公開發行前請依[離線簽章與驗證指南](packaging/distribution/VERIFY.md)
簽署與驗證。指南也說明如何在桌面端登入後檢查 NetBird CLI、背景服務版本與管理連線。
請另以獲授權的帳號選取出口並實測流量。

## 從哪裡開始

| 目的 | 文件入口 |
|---|---|
| 認識服務與目前範圍 | [交付導覽](docs/DELIVERY.md) · [Delivery guide](docs/DELIVERY.en.md) |
| 啟動隔離開發環境 | [開發環境啟停程序](docs/e2e/README.md#bring-up)（英文） |
| 準備部署 | [部署指南](docs/handover/deploy.md)與[參數校準表](docs/handover/calibration.md)（英文） |
| 逐步部署一台中央主機與一個出口 | [首次部署逐步指南](docs/handover/first-deployment.md)（英文） |
| 建置、簽章與發布節點版本 | [發行流程](docs/updates/release-process.md)（英文） |
| 管理會員與節點 | [營運指南](docs/handover/operator-guide.md)（英文） |
| 連線會員裝置 | [會員指南](docs/handover/member-guide.md)（繁體中文與英文） |
| 備份與故障復原 | [還原演練](docs/handover/restore-drill.md)（英文） |
| 串接或開發 API | [API 契約](docs/contracts/README.md)（英文） |

## 專案狀態與支援範圍

Freedom VPN 仍在開發與驗證中，**尚未達到正式營運條件**。
Windows、macOS、Android 與 iOS App 仍待真機驗收；Linux 實驗結果與 arm64
交叉編譯不能代表平台或硬體支援已驗證。正式身分服務／MFA、付款、網域／TLS、
DNS 清單與營運參數也需設定及驗證。待完成項目詳見[交付導覽](docs/DELIVERY.md)。

伺服器端隔離管理經出口轉送的流量，不提供會員裝置的 OS kill switch，也不控制
裝置本身的 Wi-Fi／LAN；VPN 路由中斷時，裝置可能改走原有的網際網路連線。
DNS 防護採用網域政策，不進行 TLS 中間人解密。連線與 DNS 限制詳見
[會員指南](docs/handover/member-guide.md)。

## 開發實驗環境

執行前先閱讀[實驗環境說明](docs/e2e/README.md)及[執行條件與連接埠分配](docs/e2e/RUN.md)
（英文）。在儲存庫根目錄，依文件執行啟動、驗收與清理：

```sh
make -f mk/e2e.mk e2e-up
make -f mk/e2e.mk e2e-test
make -f mk/e2e.mk e2e-down
```

Docker 實驗環境使用測試身分、付款替身與政策設定，並包含具有特權的節點容器。
即使驗證失敗，也應執行清理。

## 儲存庫導覽

中央 API、Worker 與節點服務使用 Go；入口網站使用 TypeScript、React 和 Vite。
中央狀態存於 PostgreSQL，節點以 SQLite 保存本機持久狀態。節點目標環境為
Ubuntu 24.04 LTS 的 amd64 與 arm64。

| 路徑 | 職責 |
|---|---|
| `apps/control`、`apps/worker` | 中央 API 與背景工作 |
| `apps/portal` | 管理員與會員介面 |
| `internal`、`pkg` | 領域服務與共用函式庫 |
| `node/agent`、`node/updater` | 節點政策執行、計量與更新 |
| `contracts`、`db/migrations` | API 定義與資料庫結構 |
| `deploy`、`packaging`、`tests` | 部署、發行工具與驗證 |
| `docs` | 規格、元件指南、維運文件與證據 |

## 參與開發

變更行為前，請先閱讀[產品規格](docs/spec/PROJECT_SPEC.zh-TW.md)、
[工程規範](AGENTS.md)與 [API 文件](docs/contracts/README.md)（後兩者為英文）。
程式、契約與文件應同步更新，執行與變更相關的檢查，並說明結果如何驗證。

## 專案歷史

[交付導覽](docs/DELIVERY.md)與[開發路線](docs/ROADMAP.md)說明目前實作及驗證界線。
[問題與決策紀錄](docs/handover/README.md)及[驗收紀錄](docs/e2e/README.md)
保留詳細工程歷史（英文）。

<details>
<summary>工程交付紀錄</summary>

**最近封存的交付切點：**[follow-up 110](docs/handover/follow-up-110.md)，#700 至 #713，版本 52b95b21。
**前次封存的交付切點：**[follow-up 109](docs/handover/follow-up-109.md)，#699，版本 7f656dad。

</details>

## 授權

本專案採用 Apache License 2.0，詳見 [LICENSE](LICENSE)。NetBird 等第三方元件
各自保留原有授權，主要元件資訊列於[版本表](docs/netbird/VERSIONS.md)（英文）。
每個節點版本的簽章清單都指向 SPDX SBOM、節點程式所編譯 Go 模組的授權聲明與對應原始碼封存，
由 `fvpn-release evidence` 產生（[發行證據](docs/handover/first-deployment.md#step-13-produce-release-evidence-then-build-and-register-the-first-release)，英文）。
