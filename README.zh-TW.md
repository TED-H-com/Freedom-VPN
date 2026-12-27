# Freedom VPN

[English](README.md) · **繁體中文**

[專案網站](https://ted-h-com.github.io/Freedom-VPN/) · [Project website](https://ted-h-com.github.io/Freedom-VPN/en/) · [交付導覽](docs/DELIVERY.md)

**[下載 v1.0.1](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.1)** · [最新版本](https://github.com/TED-H-com/Freedom-VPN/releases/latest) · [驗證下載檔](packaging/distribution/VERIFY.md) · [版本紀錄](CHANGELOG.md)

Freedom VPN 是自架會員制 VPN 的開源平台。您可以在自己的主機上管理訂閱、
裝置、用量與各地的 Ubuntu 出口節點，透過自架的 NetBird 協調連線。

## 發行狀態

**v1.0.1** 改善節點開機防護、PostgreSQL 檔案預檢與重新註冊復原。
預覽版留下的網路物件須經[人工核對](docs/node/install.md#recover-preview-network-objects)才能接管。Linux 伺服器套件新增可接續的
[首次啟動引導](docs/handover/first-deployment.md#guided-first-start-test-only)，僅供隔離測試。出口仍須由管理員上架。

**專案沒有提供代管或收費 VPN 服務**，也沒有部署正式環境。請自備主機、網域與服務帳號。
發行狀態及下載檔以 GitHub Releases 為準。[舊版預覽檔](https://github.com/TED-H-com/Freedom-VPN/releases/tag/preview-20261222-5ea308e6)另列於歷史紀錄。

- **會員**可依自己的作業系統查看設定步驟、複製 NetBird 顯示的出口名稱，並查詢每日用量與續訂狀態。
- **管理員**可分開查詢連線與流量紀錄、依請求 ID 搜尋稽核紀錄，並針對更新失敗的單一節點重試。
- **維運者**可直接使用隨附的中央服務 systemd 單元，啟動前先檢查設定與連線。節點安裝或回復失敗時，訊息會指出出錯的步驟。

### 專案已檢查的範圍

[裝置活動整合測試](internal/members/httpadapter/activity_integration_test.go)檢查後台專用的流量與連線篩選。
[D164 Linux 隔離實驗](docs/e2e/at/isolation/d164-acceptance.md)記錄 27 項通過、2 項待驗。
v1.0.0 的入口網站測試共 157 個測試檔，1,701 項測試通過。
[v1.0.0 基準版本的端對端測試](https://github.com/TED-H-com/Freedom-VPN/actions/runs/51529448538)共 33 個情境，32 個通過、1 個受阻（`member-ipv6`）、0 個失敗。
[Portal CI](.github/workflows/portal.yml)以瀏覽器搭配測試服務驗證入口網站。
[Release dry run](.github/workflows/release.yml)執行 `make release-checks` 及節點發行演練。
從 `main`、`release/*` 分支或版本標籤手動執行時，會備妥六個未經營運者簽署的發行套件，
為 `SHA256SUMS` 中的每個壓縮檔記錄 GitHub 建置來源證明，並排程各平台的原生執行檢查。
各項結果以該次提交的工作流程紀錄為準。

[Installer 工作流程](.github/workflows/installer.yml)會在相關檔案變更時執行程式碼檢查、程式庫測試及兩種架構的建置。手動啟動時，還會在代管的 `ubuntu-24.04` 執行器上執行需要特權的 systemd 測試。`lab` 作業執行 `make -f mk/installer.mk installer-test`，用實際的 systemd 測試安裝、重新註冊、移除、複製映像檔後首次開機及更新。開機復原測試涵蓋版本切換或回復中斷，以及計時器停止時由代理程式要求更新程式接手未完成的驗證。測試也會確認，重新安裝相同版本時若更新程式拒絕建立基準，已安裝的版本、更新程式記錄的基準與節點身分都維持不變，原安裝日誌以新檔名保留，重試後可成功建立基準。另一項測試會接續中斷的回復作業，並核對 systemd 的實際輸出，確認已取消停滯的 NetBird 啟動作業。

### 營運者仍須實測的項目

- **會員裝置** — Windows、macOS、iOS 與 Android 的登入、選擇出口、流量轉送、切換網路與 DNS 備援仍待真機實測（AT01、AT09、AT21）。會員端 IPv6（AT11）仍受阻。當機、重新開機、NetBird 異常與更新期間的完整故障切換情境（AT13）也尚未驗完。
- **硬體與網路** — 請在 amd64 與 arm64 實體主機上以 Ubuntu 24.04 LTS 測試雙重 NAT、直連、中繼、MTU 與負載下的容量（AT05、AT09、AT23）。交叉編譯與模擬執行無法證明實際吞吐量。時鐘回撥測試（AT29）需要時鐘獨立的虛擬機。
- **部署環境** — 請驗證自己的身分提供者與多因素驗證、網域與 TLS、金流沙盒（AT03、AT04）、取得授權的 DNS 威脅情資（AT22）、DNS 清單與營運參數。使用自選供應商的正式環境仍待實測。

出口隔離僅處理經節點轉送的流量，不提供裝置端的斷線保護（kill switch），也不控制本機 Wi-Fi 或區域網路。
VPN 路由中斷時，裝置可能改走原有的網際網路連線。私人 DNS 或 DNS over HTTPS 可能繞過網域政策。
Freedom VPN 不攔截解密 TLS 流量。限制與驗證步驟詳見[交付導覽](docs/DELIVERY.md#驗證範圍與已知限制)及[會員指南](docs/handover/member-guide.md)。

### 已知限制

- **隧道探測** — 合成探測證明可驗證節點經由獲准端點進行雙向轉送，但正式環境仍缺少與本次挑戰綁定且經過身分驗證的端點回執，無法確認遠端身分及其實際觀測到的公用出口 IP 位址。
- **PostgreSQL 檔案** — 選用的 PostgreSQL 檔案（含密碼檔與另行指定的系統 CA 檔案）須為不超過 1 MiB 的一般檔案。要停用密碼檔查詢，請在關鍵字格式的 DSN 設定 `passfile=''`，或在 URI 查詢參數中加入 `passfile=`。啟動及使用 TLS 時請保護路徑。兩次檢查之間若短暫替換檔案，仍可能無法偵測。
- **重新註冊** — `reenroll` 移動身分前須確認目前的代理程式能保護資料庫。若無法確認，就不會停止服務或耗用權杖。若確認新身分與保留用量分屬不同節點，啟用會停止，此時權杖已耗用。請在控制端核對兩筆紀錄。請求未完成時無法一般升級。若舊版代理程式使移動無法繼續，請保留所有檔案並洽[維運人員處理](docs/node/install-troubleshooting.md#排除安裝問題)。
- **安裝程式相容性** — 預覽版若留下未標記物件，請先執行 `fvpn-node-install adopt-preview-network`。另行核實擁有權並確認物件閒置後，才可用 `--confirm-ownership` 和傳回的檢視 ID 確認。移除完成前請避免名稱被重用。套件歸屬須另查。預覽版回復時可能啟動原先停用的服務。版本歷程僅支援更新日誌格式 1、2。註冊回應格式錯誤須由控制端修正。
- **開機復原** — 請用新版安裝程式部署開機防護。每次啟動 NetBird 前，基準服務都須成功，且須再次核對核心的即時防護。檢查失敗時 NetBird 不會啟動。開機檢查程式不受版本回復影響。若開機單元不相容，請參閱[單獨修復開機防護](docs/node/install.md#repair-boot-protection-only)。若無法啟動復原作業，會員轉送會持續封鎖，直到獨立的更新程式完成復原。
- **撤回出口路由** — 升級後，若無法確認原安裝身分，撤回作業會維持 `partially_succeeded`。請核對出口目前的設定，並查看對應的新作業。撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。

### 驗證第一個出口

1. 驗證 Linux 套件後，依[首次部署指南](docs/handover/first-deployment.md)準備主機。隔離啟動指令見 `server/examples/.env.example`，密鑰請另行掛載。
2. 若 AdGuard Home 位於另一台主機，請以專用 CA 設定隨附的 [DNS 政策中繼](docs/dns/relay.md)。管理員核對節點回報與會員群組後，才能手動上架。
3. 在「開始使用」確認資格與裝置額度，依顯示名稱在 NetBird 選擇出口。傳輸後重新讀取帳號用量。管理員可在「裝置」核對該裝置最近一次流量的時間與回報出口。登入成功或歷史流量都無法證明當前路由。

## 下載與驗證

請至 [v1.0.1 發行頁](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.1)下載對應的壓縮檔與
`SHA256SUMS`。Linux 套件包含 API、Worker、維運工具、服務單元與入口網站。
桌面端 ZIP 內附 NetBird 0.82.0 官方安裝程式及 `START.txt`。

中央服務套件的 `examples/` 收錄六份中央設定範例、nginx 網站與標頭設定，以及 pgBackRest 範例。
請依 `server/START.txt` 準備環境。隔離測試可用 `activate.py` 引導首次啟動。

| 系統 | amd64 | arm64 |
|---|---|---|
| Linux | `freedom-vpn-server-linux-amd64.tar.gz` | `freedom-vpn-server-linux-arm64.tar.gz` |
| Windows | `freedom-vpn-client-windows-amd64.zip` | `freedom-vpn-client-windows-arm64.zip` |
| macOS | `freedom-vpn-client-darwin-amd64.zip` | `freedom-vpn-client-darwin-arm64.zip` |

**本次發行沒有營運者簽章金鑰。** 請先核對 GitHub Actions 建置紀錄
與發行標籤對應的提交版本。在下載目錄用 GNU coreutils 執行第一行，確認下載的檔名旁顯示 `OK`。
請將 `<file>` 換成下載的檔名後執行第二行，驗證建置來源證明。這份建置紀錄列出工作流程與提交版本，未經營運者簽署。

```sh
sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify <file> --repo TED-H-com/Freedom-VPN
```

核對失敗請停止安裝。單靠雜湊值無法確認發布者身分。若要自行分發，請依[驗證指南](packaging/distribution/VERIFY.md)
在同一版本的專案目錄備妥六個壓縮檔與清單。將下列路徑換成自己的檔案位置，在離線環境用專用私鑰簽署清單。

```sh
FVPN_DISTRIBUTION_SIGNERS=/etc/fvpn/release.allowed_signers FVPN_DISTRIBUTION_SIGNING_KEY=/etc/fvpn/offline/distribution make release-sign
```

請另透過可信管道交付含有營運者公鑰的 OpenSSH allowed-signers 檔，讓接收者執行
`make release-verify`。出口節點另走[簽章更新流程](docs/updates/release-process.md)。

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

入口網站提供繁體中文與英文介面。以上畫面取自入口網站的模擬模式與測試資料。頁首的身分切換只存在於該模式。
更多畫面見 [`apps/portal/docs/screenshots`](apps/portal/docs/screenshots)。

## 使用官方 App 連線

服務設定完成後，營運人員會提供會員入口與 NetBird 管理伺服器網址。
入口網站管理帳號，App 負責 VPN 連線。

1. **登入會員入口。** 確認有效的服務資格、裝置額度與可使用的出口。
2. **設定 NetBird。** 依[會員指南](docs/handover/member-guide.md)安裝指定版本的官方
   App，將 **Management URL（管理伺服器網址）** 設為「開始使用」頁面提供的位址，並使用
   與會員入口相同的身分登入。
3. **確認裝置授權。** 回到入口網站的裝置清單，等待狀態顯示為 **已授權**。
   身分、會員資格與裝置額度檢查通過後，系統會自動授權。若持續顯示 **等待授權**，請聯絡營運人員。
4. **選擇出口。** 在 NetBird 手動選擇可使用的出口，讓流量經由該節點轉送。
   「可用出口」頁面會列出出口在 App 內的名稱。若清單尚未讀完，表格上方會顯示「目前只顯示部分出口。」

各平台安裝及 DNS 設定詳見[會員指南](docs/handover/member-guide.md)。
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

控制平台管理身分、設定與帳務。一般會員流量經由選定的出口轉送。每個出口執行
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
這些欄位僅供管理員查閱。Worker 每台裝置只保留最近一次連線觀測時間，沒有新增瀏覽目的地紀錄。
系統自動探索裝置時，只有在授權判定結果變更（包括拒絕原因變更）時，才會寫入拒絕授權的稽核紀錄。管理員每次主動嘗試授權，都會留下稽核紀錄。

### 本機量測

以下保留 v1.0.0 與 #725 的量測結果。v1.0.1 未重新量測。

會員與管理員的裝置清單共用分頁邏輯。後台以同一組篩選條件送出 API 請求並建立快取鍵。
若會員資格或裝置額度不符，拒絕授權的稽核紀錄會沿用第一次查到的裝置識別資料，
每次拒絕可省下一次資料庫查詢。

兩次建置採用相同的 Vite 正式環境設定。網頁一開始只載入會員入口程式。管理員通過授權後才會載入 `AdminRoutes`。
後台程式包含擴充的管理畫面與中英文兩套介面文字，因此檔案變大。v1.0.0 的壓縮後大小以 `gzip -9` 量測。

| JavaScript | #725 位元組 | v1.0.0 位元組 | #725 gzip 位元組 | v1.0.0 gzip 位元組 |
|---|---:|---:|---:|---:|
| 會員入口初始程式 | 452,323 | 429,530 | 139,664 | 132,625 |
| AdminRoutes | 195,361 | 467,992 | 40,562 | 110,229 |

入口網站依語系重用日期格式化工具，並檢查一月與七月各一個固定日期的本機時差。任一時差改變就會重建工具。
v1.0.0 在本機以 Node.js v24.23.0 測量 21 輪，處理 100 筆時間戳記的中位數為重用時 **0.102 毫秒**、
未重用時 **2.583 毫秒**，未計入畫面繪製與網路延遲。用量結算月份仍以 UTC 為準。

在[本機測試](internal/netbird/adapter_test.go)中，取得 NetBird 裝置清單的請求從 5 次降至 1 次。
同一會員有 32 台已知裝置時，[PostgreSQL 17 實測](internal/devices/discovery_budget_integration_test.go)的 pgx 呼叫從 136 次降至 **12 次**，
只有 1 台時維持 12 次。授權流程仍會重新核對群組。

## 從原始碼建置

### 建置中央服務與桌面端發行套件

請在乾淨的 Linux 工作目錄準備 Go 1.27.3、Node.js 24、
npm、Python 3.11 以上、Git、Make、GNU tar、coreutils、gzip、zip 和 curl，並在專案根目錄執行下列指令。

```sh
make release-bundles
```

這會執行 [packaging/distribution/build.sh](packaging/distribution/build.sh)，建置入口網站、
以 `-server` 分別準備兩種架構的伺服器套件，並下載官方桌面端安裝程式、比對預先記錄的雜湊值。
六個壓縮檔及 `SHA256SUMS` 會放在 `dist/distribution/<revision>/`，其中 `<revision>` 是完整的 Git 提交雜湊值。
在該目錄執行 `sha256sum --check SHA256SUMS` 即可核對全部檔案。

若只要**準備一台中央主機**，可單獨建置 Linux 執行檔與 systemd 單元。arm64 主機請改用 `-arch arm64`。
[中央服務建置指令碼](deploy/central/build-dist.sh)會將檔案放在同一層目錄，供首次部署指南步驟 2 使用。
此模式需另行建置入口網站、PKI 與備份工具。

```sh
bash deploy/central/build-dist.sh -arch amd64 -out dist
(cd dist && sha256sum -c central.sha256)
```

## 首次啟動與升級

1. 依[首次部署指南](docs/handover/first-deployment.md)準備一台中央主機及一個出口。若使用發行檔，
   請先閱讀 `server/START.txt`，在 `server/` 執行 `sha256sum -c central.sha256`。
   從 `bin/` 和 `systemd/` 安裝程式與服務單元，將 `portal/` 部署至 HTTPS 網站根目錄。
2. 備妥 `fvpn` 帳號、PostgreSQL 17、備份、金鑰庫、憑證、NetBird、身分驗證與金流設定。
   隨附的服務單元採用[測試環境的金鑰庫配置](docs/handover/first-deployment.md#what-this-walkthrough-does-not-cover)，無法防止整個金鑰庫回復至舊版。升級前請先備份資料庫。
   使用遷移帳號依序執行 `fvpn-migrate up` 與 `fvpn-migrate grants`。
   `00200` 與 `00201` 涵蓋裝置活動紀錄，`00202` 保存登入後要返回的入口網站路徑。
   遷移 `00203` 讓節點重裝時能清除上次安裝回報的已套用設定世代。
3. 參考[中央服務](docs/control/config.example.json)、[會員](docs/members/config.example.json)、
   [DNS](docs/dns/config.example.json) 與[用量](docs/usage/usage-config.example.json)設定範例，
   依[部署指南 §6](docs/handover/deploy.md#6-central-configuration-files-d-026-d-045)備齊
   `/etc/fvpn/` 下的六個檔案，包含 `nodes.json` 和 `policies.json`。請換掉測試值，並依步驟 10 設定檔案擁有者與權限。

**隔離測試環境（TEST ONLY）** 可從已驗證的 `server/` 目錄依[啟動引導](docs/handover/first-deployment.md#guided-first-start-test-only)
執行 `python3 -I activate.py dry-run`、`preflight`。請先自行移除 NetBird 預設政策並核對結果，再確認執行 `apply`。
中斷後先以 `status` 檢查，修正問題後再接續。請完成步驟 12 的其餘檢查，略過下方手動啟動流程。
測試節點更新請使用獨立的 TEST ONLY 簽章金鑰。

**手動啟動** 前，請先確認兩個服務都已停止。請以 root 身分執行下列指令。設定檢查以 `fvpn` 身分執行，
環境變數與各自的[服務單元](deploy/central/systemd)一致。

```sh
cd /etc/fvpn
/usr/local/bin/fvpn-control -version
/usr/local/bin/fvpn-worker -version
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url /usr/local/bin/fvpn-control -config /etc/fvpn/control.json -check-config
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-worker.url FVPN_METRICS_ADDRESS=127.0.0.1:9092 /usr/local/bin/fvpn-worker -config /etc/fvpn/control.json -check-config
```

`-version` 顯示建置資訊與提交版本。`-check-config` 離線核對設定與本機檔案，套件提供的兩個 systemd 服務單元啟動前都會重做這項檢查。
將最後兩道指令中的 `-check-config` 換成 `-check-connections` 再執行一次，檢查資料庫、方案價格及監聽位址。
Control 另查身分提供者的探索文件，Worker 另查 NetBird 群組、啟用中的威脅情資與發行檔來源。
若遠端資料庫未使用可驗證伺服器憑證與主機名稱的 TLS，兩種檢查都會拒絕該設定，且不會連線至該主機。略過檢查直接啟動時，服務會記錄一次警告，再繼續連線。
兩種檢查都不會執行資料庫遷移。任一項失敗請先停止。

檢查通過後，依[步驟 12](docs/handover/first-deployment.md#step-12-enable-start-and-read-back-the-central-units)
移除 NetBird 預設政策、執行 `systemctl daemon-reload`，先啟動 Control 並確認 `/readyz` 回應正常。
保持 Control 運作，在中央主機執行下列指令啟用兩個服務並啟動 Worker。

```sh
systemctl enable --now fvpn-control.service fvpn-worker.service
```

開放出口前，請依步驟 12 確認 Worker 已就緒，並核對兩個服務實際採用的公平使用模式。

### 測試本機建置結果

在 Linux amd64 安裝[發行驗證工具](packaging/distribution/VERIFY.md)、Playwright Chromium
及入口網站相依套件。將 `FVPN_TEST_DATABASE_URL` 設為測試專用 PostgreSQL 17 管理連線字串，在專案根目錄執行下列指令。

```sh
make release-checks release-platforms release-sign-test release-e2e
```

測試會檢查桌面端執行檔、透過 QEMU 執行 arm64 指令，並以瀏覽器測試解壓縮後的 Linux amd64 服務與入口網站。
簽章演練使用一次性金鑰。請另依[驗證指南](packaging/distribution/VERIFY.md)檢查已安裝的 NetBird 與出口流量。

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

## 開發實驗環境

執行前先閱讀[實驗環境說明](docs/e2e/README.md)及[執行條件與連接埠分配](docs/e2e/RUN.md)
（英文）。在儲存庫根目錄，依序啟動、驗收與清理。

```sh
make -f mk/e2e.mk e2e-up
make -f mk/e2e.mk e2e-test
make -f mk/e2e.mk e2e-down
```

Docker 實驗環境使用測試身分、付款替身與政策設定，並包含具有特權的節點容器。
即使驗證失敗，也應執行清理。

## 儲存庫導覽

中央 API、Worker 與節點服務使用 Go。入口網站使用 TypeScript、React 和 Vite。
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

請參閱[參與開發指南](CONTRIBUTING.md)與[私密通報資安漏洞的方式](SECURITY.md)。
變更行為前，請先閱讀[產品規格](docs/spec/PROJECT_SPEC.zh-TW.md)、
[工程規範](AGENTS.md)與 [API 文件](docs/contracts/README.md)（後兩者為英文）。
程式、契約與文件應同步更新，執行與變更相關的檢查，並說明結果如何驗證。

## 專案歷史

[交付導覽](docs/DELIVERY.md)與[開發路線](docs/ROADMAP.md)說明目前實作及驗證界線。
[問題與決策紀錄](docs/handover/README.md)及[驗收紀錄](docs/e2e/README.md)
保留詳細工程歷史（英文）。

<details>
<summary>工程交付紀錄</summary>

**最近封存的交付切點** · [follow-up 112](docs/handover/follow-up-112.md)，#726（e2613805）及 v1.0.1 原始碼變更。
**前次封存的交付切點** · [follow-up 111](docs/handover/follow-up-111.md)，#714 至 #725，版本 5ea308e6。

</details>

## 授權

本專案採用 Apache License 2.0，詳見 [LICENSE](LICENSE)。NetBird 等第三方元件
各自保留原有授權，主要元件資訊列於[版本表](docs/netbird/VERSIONS.md)（英文）。
每個節點版本的簽章清單都指向 SPDX SBOM、節點程式所編譯 Go 模組的授權聲明與對應原始碼封存，
由 `fvpn-release evidence` 產生（[發行證據](docs/handover/first-deployment.md#step-13-produce-release-evidence-then-build-and-register-the-first-release)，英文）。
