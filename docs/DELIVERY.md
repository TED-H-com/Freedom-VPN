# Freedom VPN 交付導覽

[English](DELIVERY.en.md) · **繁體中文** · [專案簡介](../README.zh-TW.md)

[v1.0.1](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.1) 供自行部署，發行狀態以 GitHub Releases 為準。
專案未提供代管或收費 VPN 服務，也未部署正式環境。請自備主機與服務帳號，自行部署 Freedom VPN 和 NetBird。

[驗證下載檔](../packaging/distribution/VERIFY.md)時，請核對六個壓縮檔共用的 `SHA256SUMS`、工作流程與各檔的 GitHub 建置來源證明。
壓縮檔未經營運者簽署。節點更新另走簽章流程，隔離測試須用專用的 TEST ONLY 金鑰。
開放會員使用前請查看[驗證範圍與已知限制](#驗證範圍與已知限制)。

首次試用可從[中央服務引導](handover/first-deployment.md#guided-first-start-test-only)接到[跨主機 DNS 政策中繼](dns/relay.md)。管理員上架前請重新讀取節點回報。會員在「開始使用」選好出口後，仍需在 NetBird 中手動切換。

## 現有功能與操作入口

| 使用情境 | 現有實作範圍 | 詳細入口 |
|---|---|---|
| 會員使用服務 | 登入、訂閱入口、裝置管理、出口選擇、用量與公平使用狀態 | [會員指南](handover/member-guide.md) |
| 管理會員與節點 | 會員資格、節點註冊與上架、撤權及非同步操作結果 | [營運指南](handover/operator-guide.md) |
| 管理 VPN 流量 | NetBird 連線協調、出口隔離、用量計量、限速與 DNS 政策 | [產品規格](spec/PROJECT_SPEC.zh-TW.md) |
| 維護服務 | 節點安裝、簽章更新、失敗回復、備份與還原 | [部署指南](handover/deploy.md)、[還原演練](handover/restore-drill.md) |
| 管理中央簽章金鑰與發行信任 | 初始化金鑰庫（`fvpn-vault-init`）、檢查與匯出公開信任（`fvpn-vault inspect`、`fvpn-vault export-trust`）、輪替與撤銷中央金鑰（`fvpn-vault-keys rotate`、`fvpn-vault-keys revoke`），以及建立與驗證發行信任更新（`fvpn-release trust-update`、`fvpn-release trust-verify`）；更新依 [輪替操作手冊](pki/rotation.md#release-verification-trust) 所述於中央以 `fvpn-vault-keys apply-release-update` 套用 | [金鑰庫初始化](pki/initialize.md)、[金鑰庫檢查與匯出](pki/inspect.md)、[中央金鑰指令](pki/keys.md)、[金鑰輪替與還原](pki/rotation.md)、[發行流程](updates/release-process.md) |

## 從哪裡開始

1. **了解整套流程：**依 [開發環境啟停程序](e2e/README.md#bring-up) 使用隔離實驗環境。
   測試身分、付款與政策設定僅供驗證，不能直接作為正式環境。
2. **準備部署：**依 [部署指南](handover/deploy.md) 和 [參數校準表](handover/calibration.md)
   確認身分服務、網域、付款、方案及節點設定。[首次部署逐步指南](handover/first-deployment.md)（英文）
   依序列出一台中央主機與一個出口的部署步驟，每一步附確認方式。
3. **日常操作：**管理員看 [營運指南](handover/operator-guide.md)，會員看
   [會員指南](handover/member-guide.md)；備份與故障回復依 [還原演練](handover/restore-drill.md)。
4. **維護程式：**先讀 [工程規範](../AGENTS.md)、[API 契約](contracts/README.md) 與相關元件文件。

## 發行紀錄

**2026-12-24 · v1.0.1** — NetBird 啟動前須核對核心防護。PostgreSQL 預檢依驅動程式的優先順序檢查檔案。
[節點安裝程式](node/install.md)會在確認用量歸屬衝突時提前停止，預覽版網路物件則須另行檢視並確認。
Linux 伺服器套件的 [`activate.py`](handover/first-deployment.md#guided-first-start-test-only)
可接續隔離測試環境的首次啟動。出口仍須由管理員另行上架。

**2026-12-23 · v1.0.0** — [#725](https://github.com/TED-H-com/Freedom-VPN/pull/725)
新增後台裝置活動篩選，減少讀取 NetBird 裝置清單與查詢資料庫的次數，並提供 Linux 伺服器套件與 NetBird 桌面端官方安裝程式。
[#726](https://github.com/TED-H-com/Freedom-VPN/pull/726) 讓管理員能搜尋稽核紀錄、繼續載入群組、節點與版本清單，以及重試單一節點的更新。
會員能複製 NetBird 顯示的出口名稱、查看每日用量與續訂狀態。若只顯示部分出口，入口網站會提醒會員。
節點與安裝程式會指出失敗的步驟。[中央服務建置指令碼](../deploy/central/build-dist.sh)
會一併產生執行檔、systemd 單元與 `central.sha256`。Control 與 Worker 可用 `-version`
顯示建置資訊、`-check-config` 檢查本機檔案、`-check-connections` 測試相依服務。
若遠端資料庫未使用可驗證伺服器身分的 TLS，兩項檢查都會在連線前拒絕該設定。
每次核發的隧道探測只能嘗試一次，必須量到雙向流量經由獲准端點通過節點，且會員計數器維持不變，探測才算通過。
已由正式版取代的[預覽版](https://github.com/TED-H-com/Freedom-VPN/releases/tag/preview-20261222-5ea308e6)仍可下載。

## 交接指南修訂

[Follow-up 112](handover/follow-up-112.md) 記錄 v1.0.0 合併版本（#726，`e2613805`）與後續 v1.0.1 的節點啟動、資料庫設定、重新註冊、預覽版復原、入口網站表格與測試環境啟動引導。收錄範圍請見該頁的原始碼版本清單。

[Follow-up 111](handover/follow-up-111.md) 記錄 `5ea308e6` 的 #714 至 #725。#715 發布 follow-up 110。管理介面以文字說明 DNS 設定、節點設定、稽核紀錄、存取權與更新結果。#725 分別顯示已確認的 NetBird 連線與計量流量，並封裝 Linux 伺服器與桌面端程式。#726 納入 v1.0.0 的指南修訂，涵蓋部署、註冊復原、出口清單、隧道探測及路由撤回。

[Follow-up 110](handover/follow-up-110.md) 記錄 `52b95b21` 的 #700 至 #713。#700 新增合約修訂 17 並發布 follow-up 109。#702 修正付款模擬測試在兩次呼叫跨越秒數邊界時失敗的問題。其餘十二項讓管理表單從 control 回報的內容開始，只送出營運者輸入的值：DNS 頁面移除虛構的解析器與範例網域，威脅情資、版本支援、DNS 設定檔、方案、公平使用與會員設定表單從最新修訂或空白開始，DNS 規則集發布與回復選用真實的修訂，新增節點頁面從空白開始並提供營運者的群組，且所有 control 會記錄原因的寫入都會等營運者填寫自己的原因。`GET /auth/session` 現在會為管理員回傳 `admin_id`，公平使用頁面以它作為新例外設定的 `actor_id`（#705）。這些變更都沒有新增遷移或變更合約。

[Follow-up 109](handover/follow-up-109.md) 記錄 `7f656dad` 的 #699（即發布 follow-up 108 的變更），並附上合約修訂 17 的指南更新；合約修訂 17 與本切點在同一個合併請求中提交。`GET /member/me` 現在會回傳 `connection`：會員在 NetBird 應用程式中輸入的 NetBird 管理伺服器網址（取自 `members.json` 中 `netbird_url` 的通訊協定與主機），以及新設定 `support_email` 提供的選填客服信箱。會員的開始使用頁面會顯示並可複製這個網址，網站防護說明頁面則在誤擋回報處列出這個信箱；先前兩個頁面顯示的都是固定的範例值。當時各指南改為 OpenAPI 版本 `1.13.0`、修訂 17，操作數仍為 50。會員指南以兩種語言請會員使用開始使用頁面上的網址，部署指南與首次部署逐步指南在 `members.json` 加入 `support_email`，逐步指南引用的 `members.go` 行號也隨程式碼更新。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 108](handover/follow-up-108.md) 記錄 `1d493033` 的 #696 至 #698。#696 發布 follow-up 107，部署指南與首次部署逐步說明加入方案價格檢查。#697 為會員的第二筆付費訂閱命名：會員在任一訂閱綁定前付了兩次結帳時，第一筆仍有效期間 worker 拒絕綁定第二筆，其 webhook 維持 `failed`，`last_error_code` 為 `MEMBER_ALREADY_SUBSCRIBED` 而非 `BILLING_SYNC_FAILED`，待第一筆不再有效後重試即可綁定；`fvpn-billing-inventory` 將它列為 `manual` 並指出有效的訂閱，而非 `replay`。#698 讓整合測試在忙碌的 CI 執行器上最多等候 30 秒連上測試資料庫。兩者都沒有新增遷移或變更合約。

[Follow-up 107](handover/follow-up-107.md) 記錄 `175709a7` 的 #694 與 #695。#694 發布 follow-up 106，帶來合約修訂 16 與會員付款頁的方案清單。#695 新增唯讀的價格檢查：`fvpn-billing-inventory -prices` 讀取會員付款頁提供的每個方案在 Stripe 的價格，價格一致時標示 `match`，不一致時標示 `mismatch` 並列出金額、幣別、計費週期或價格類型的每一項差異，也說明某個方案為何沒有列出；有任何 `mismatch` 或沒有可提供的方案時，結束狀態為 3。部署指南與首次部署逐步指南改為在啟用方案後執行這項檢查，取代先前請營運者自行保持兩邊價格一致的說明；逐步指南也把 Events 與 Prices 加入受限 Stripe 金鑰的權限，並更新所引用的帳單程式碼行號。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 106](handover/follow-up-106.md) 記錄 `f624cfb8` 的 #693（即發布 follow-up 105 的變更），並附上合約修訂 16 的指南更新；合約修訂 16 與本切點在同一個合併請求中提交。`GET /member/me` 現在會列出結帳可接受的內容：帳單設定允許其價格的營運者有效方案（含名稱、價格與裝置上限），以及完整的回跳網址清單。會員付款頁會顯示這些方案，有多個方案時讓會員選擇，並送出所選方案與本入口網站自己的付款頁作為回跳網址，因此在實際部署上結帳與支付供應商帳單頁都能使用；先前頁面送出的是合約範例的方案與網址，控制服務會拒絕。各指南改為 OpenAPI 1.12.0、修訂 16，操作數仍為 50。會員指南以兩種語言說明方案選擇，部署指南說明頁面使用哪一個 `return_urls` 項目，以及頁面顯示的價格來自方案本身、必須與支付供應商的價格一致。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 105](handover/follow-up-105.md) 記錄 `fe440181` 的 #683 至 #692。會員畫面以兩種語言的白話文字呈現：裝置與出口狀態、用量、付款、載入與登入文字、裝置變更後的處理進度，以及會員可能遇到的錯誤訊息，都不再出現規格章節、API 欄位、HTTP 狀態碼或內部狀態名稱（#683、#685）。管理畫面移除規格引用、所有標籤都以所選語言顯示，並說明各數值的意義而非 API 名稱（#687、#689、#690）。表單被拒時會以文字說明每個欄位及其問題，錯誤框保留追蹤編號，並把錯誤代碼與伺服器訊息移到技術細節區塊（#691）。會員在支付供應商那邊的訂閱仍未結束時，付款頁不再提供 API 會拒絕的新結帳；支付供應商帳單管理按鈕成為主要操作，若結帳因此被拒，頁面也會說明原因（#692）。入口網站 CI 會在模擬模式下擷取 README 截圖（#686），三項 worker 測試會等待節點排程的第一輪提交完成（#688）。會員指南以兩種語言使用新的按鈕名稱，並說明處理進度、提供給客服的編號與訂閱未結束時的規則。入口網站以外的產品行為沒有變動，有日期的紀錄也沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 104](handover/follow-up-104.md) 記錄 `4630ba3f` 的 #677 至 #682。主要訂閱仍有效的會員不能再開始結帳：`POST /api/v1/member/checkout-sessions` 會回傳 409 `STATE_CONFLICT`，且不寫入任何結帳工作階段、操作或稽核紀錄（#677）。先前這類會員可以再付一次結帳，但因為每位會員最多只有一個有效的主要訂閱，新訂閱永遠無法綁定，其 webhook 事件會進入死信，而供應商仍向兩個訂閱收費。訂閱生效後，帳務 worker 也會請供應商讓該會員仍可付款的較早結帳全部失效，讀取或重送這類結帳也會得到同樣的 409（#682）。會員帳務頁只在付款可以恢復服務時顯示結帳按鈕，只在已有訂閱時顯示帳單管理入口，並引導停權與已關閉的帳號聯絡客服（#679）。兩項測試為負載較高的執行環境保留更多時間（#680、#681）。帳務指南描述此拒絕與較早結帳的關閉，會員指南以兩種語言說明各帳務按鈕何時出現。在任一訂閱綁定前就付款的兩筆結帳仍可能都被收費。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 103](handover/follow-up-103.md) 記錄 `5ab03512` 的 #675 與 #676。對於帳務不處理其類型的 webhook 事件，帳務收件匣現在只保存識別該事件的成員：`id`、`object`、`type`、`api_version`、`livemode` 與 `created`，且只在其值是 Stripe 送出的種類時保存（#676）。帳務原本就不讀取這類事件的物件而直接確認收到，但先前會保存整份清除後的內容，而清除程序會保留部分這類事件類型所帶的卡片到期欄位，例如 `customer.source.updated` 的 `previous_attributes`。會處理的事件仍照舊保存，摘要仍涵蓋簽署過的原始位元組，因此重送仍視為重複，同一事件 ID 下內容不同時仍會被拒絕。帳務指南的付款流程與沙盒指南描述此變更。清除程序仍會先執行，因此帶有非 null `authorization` 成員的未處理事件仍會被拒絕，而不是只保存其識別成員。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 102](handover/follow-up-102.md) 記錄 `32e8ca3d` 的 #673 與 #674。六個模糊測試（fuzz）目標現在以產生的輸入測試讀取網路資料的程式碼：解析器回應、帳務 webhook 與其簽章、簽署信封、轉送的用戶端位址，以及節點憑證請求（#674）。`make go-fuzz-smoke` 對每個目標進行十秒模糊測試，CI 在 Go 工作流程的 `fuzz` 工作中執行它。模糊測試與一次審查找到五個缺陷，#674 已修正。解析器回應的授權區段中若有被截斷的紀錄，解析器會無限迴圈。帳務 webhook 的清除程序在四種情況下保留了卡片資料：重複成員名稱的較早一份或第二個 JSON 值中的資料、`object` 成員不是以小寫寫成的卡片物件、本身就是卡片物件的內容，以及與目標名稱不只大小寫不同、但 Go 的 JSON 解碼器仍視為相同的成員名稱，例如以長 s 寫成的 `laſt4`。清除程序現在拒絕不恰好是一個 JSON 值或重複成員名稱的內容，拒絕本身就是卡片物件的內容，並以 Go 解碼器的方式比對成員名稱。Stripe 不會送出這些內容。帳務指南的付款流程與 control 指南的檢查章節描述此變更。模糊測試只嘗試它在執行時間內由種子衍生的輸入，因此測試全數通過不代表其他輸入都不會失敗。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 101](handover/follow-up-101.md) 記錄 `88938591` 的 #671 與 #672。CI 現在以 Go 的競態偵測器（race detector）執行所有套件的測試，也執行連接 PostgreSQL 的 control 整合測試（#672）。偵測器找到一個資料競態，位於 NetBird 轉接器的測試替身中：它計算寫入次數時沒有持有鎖，#672 已修正。另有三個測試在偵測器下因其他原因失敗，現在會通過或略過：節點代理程式的兩個命令生命週期測試，其輔助程序在偵測器下結束前會暫停一秒，因而超過測試量測的安裝時限；以及一個配置次數上限，偵測器的插樁會改變配置次數，所以它在偵測器下略過，在一般測試中照常執行。產品行為沒有變動。control 指南的檢查章節與資料庫指南的執行章節列出 `make go-test-race` 與 `make -f mk/control.mk control-test-integration-race`，並說明它們需要 cgo 與 C 編譯器。測試全數通過只表示偵測器在這些測試觸及的程式碼中沒有發現競態；服務尚未在實際主機上以偵測器執行。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 100](handover/follow-up-100.md) 記錄 `4465b914` 的 #669 與 #670。control 現在同時開啟的命令交易最多比資料庫連線池大小少一（#670）。有些命令在交易開啟期間會再取用第二條連線：用量上傳要記錄被拒絕的批次，節點憑證與裝置撤銷命令要讀取資料，所以一陣這類命令可能佔滿所有連線，各自等待第二條直到請求放棄；本機以三條連線的連線池測試時，加上限制前十二個這類命令全部因此失敗，加上限制後全部完成。`fvpn_control_command_transactions`、`fvpn_control_command_transactions_limit` 與 `fvpn_control_command_transaction_waits_total` 顯示開啟中的命令交易、上限，以及等待名額的命令；請求結束時仍在等待的命令會回應 `DEPENDENCY_UNAVAILABLE`，且沒有寫入任何資料。control 指南、部署演練步驟 12、部署指南的 `control.json` 章節與維運指南的每日檢查都說明此上限與它的指標。此上限只在沒有請求同時持有超過兩條連線時，才能防止這種停滯，`fvpn_control_db_request_connections` 會顯示這點；此行為只在本機測試過，尚未在實際負載下驗證。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 99](handover/follow-up-99.md) 記錄 `19f3607a` 的 #667 與 #668。control 現在會為公開與 agent 監聽埠上的每個請求，記錄該請求同時持有或等待的資料庫連線池連線數最大值（#668）：`fvpn_control_db_request_connections` 是這些最大值的直方圖，`fvpn_control_db_multi_connection_requests_total` 依路由計算同時用到一條以上連線的請求。持有一條連線又在等第二條的請求需要同時有兩條空閒連線，所以連線池滿時，這類請求可能互相等待直到放棄；先前沒有任何指標顯示是否有路由這樣做，這也是 follow-up 98 說 `control_db_max_connections` 的範圍尚未量測的原因。control 指南說明這兩個指標，部署演練步驟 12 讀回它們並說明 control 連線池告警觸發時如何使用，部署指南的 `control.json` 章節與維運指南的每日檢查也指向它們。worker 的連線池不以此方式計算。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 98](handover/follow-up-98.md) 記錄 `75e890bc` 的 #665 與 #666。control 現在依 `control.json` 的 `control_db_max_connections` 設定資料庫連線池大小（#666）：未設定時為 10，也就是先前固定的大小，最多 60，與 worker 的連線池上限相同。control 與 worker 在啟動時都會拒絕 10 到 60 以外的值，並記錄指出此設定的 `invalid startup setting`；worker 自己的連線池不受它影響。先前維運人員看到 control 的請求在等資料庫連線時，只能尋找執行過久的查詢。部署指南的 `control.json` 範例設定了它並寫明範圍，交付測試檢查這個範圍以及 control 的連線池是否依範例設定，control 指南說明連線池大小來自此設定，部署演練步驟 4 的連線預算把它算進去，步驟 12 與維運指南的每日檢查也指出要調整 control 時應提高這個設定。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 97](handover/follow-up-97.md) 記錄 `b74f8356` 的 #663 與 #664。control 與每個 worker 現在會在各自的 metrics listener 匯出資料庫連線池的狀態（#664）：`fvpn_control_db_pool_max_connections` 與 `fvpn_worker_db_pool_max_connections` 是連線池大小，`fvpn_control_db_pool_connections{state}` 與 `fvpn_worker_db_pool_connections{state}` 依 `acquired`、`idle` 與 `constructing` 計算連線數，另有計數器記錄取得連線的次數、需要等待連線的次數與等待的秒數，以及在取得連線前就放棄的次數。先前監控系統讀不到任何數值可以分辨請求或工作是在等資料庫連線，還是資料庫本身變慢。control 與 worker 指南說明這些指標；部署演練步驟 12 為兩個服務讀回這些指標，並提供等待連線時間過長及放棄取得連線時的告警，步驟 4 的連線預算指向它們回報的連線池大小，維運指南的每日檢查也讀取它們，部署演練的產品尚未做到的事項列出它們。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 96](handover/follow-up-96.md) 記錄 `c76a8184` 的 #661 與 #662。每個 worker 現在以 `fvpn_worker_billing_inbox{status}` 依 `pending`、`processing` 與 `failed` 匯出尚未套用的金流供應商 webhook 事件數，並以 `fvpn_worker_billing_inbox_oldest_seconds{status}` 匯出各狀態中最早一筆事件收到至今的秒數（#662）。worker 無法套用的事件在派送進入 dead letter 後會一直停在 `failed`，先前監控系統讀不到任何數值可以看出這件事。worker 指南、部署演練步驟 12 與維運指南的每日檢查說明這些 gauge；步驟 12 提供事件超過一小時仍未套用及 gauge 消失時的告警，每日檢查列出尚未套用的事件，金流指南也為一直停在 failed 的事件指向這個 gauge。部署演練的產品尚未做到的事項列出這些 gauge，並補回切點 95 漏掉的逗號。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 95](handover/follow-up-95.md) 記錄 `64306b72` 的 #659 與 #660。每個 worker 現在以 `fvpn_worker_usage_ledger_mode{mode}` 匯出用量帳本目前的模式，並以 `fvpn_worker_usage_ledger_mode_seconds` 匯出自 freeze、`begin-recovery` 或 `complete-recovery` 最後一次設定帳本狀態以來的秒數（#660）。帳本處於 frozen 或 reconciling 時，worker 只處理復原允許的工作，公平使用掃描也不執行；先前監控系統讀不到任何數值，可以看出帳本在還原後一直沒有回到 `normal`。worker 指南、部署演練步驟 12，以及維運指南的每日檢查與帳本復原章節說明這些 gauge；步驟 12 提供帳本離開 `normal` 超過一天及 gauge 消失時的告警，並說明 outbox 積壓告警如何在復原期間保持安靜。還原指南說明 `complete-recovery` 成功後 gauge 的數值，部署演練的產品尚未做到的事項也列出它。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 94](handover/follow-up-94.md) 記錄 `26433456` 的 #657 與 #658。每個 worker 現在匯出每個已註冊節點，不論其出口是否已發布：`fvpn_worker_registered_nodes` 依控制狀態與安全狀態，`fvpn_worker_registered_nodes_data_health` 依資料健康狀態，`fvpn_worker_registered_node_checks` 依最新一次被接受回報中的每項檢查及其狀態（#658）。先前監控只看得到已發布出口的節點健康，所以出口尚未發布或已取消發布的節點，停止回報或安全檢查失敗時都無從察覺。維運指南的每日節點檢查讀取這些 gauge。worker 指南與部署演練步驟 15 說明它們，步驟 15 並提供節點不在線、安全狀態不是 `passed`、資料健康為 failed、檢查失敗，以及 gauge 消失時的告警，部署演練的產品尚未做到的事項也列出它們。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 93](handover/follow-up-93.md) 記錄 `c47ad255` 的 #655 與 #656。每個 worker 現在匯出 `fvpn_worker_update_targets{state}`，依是否需要處理、是否在等待節點上線或正在更新，區分仍在進行中的機群更新批次的有效目標數量，以及 `fvpn_worker_update_targets_oldest_phase_seconds{state}`，其中最早進入目前階段的目標已停留多久（#656）。計數依更新批次 API 的規則，所以被計為需要處理的目標，就是批次 API 標記的目標。維運指南原本逐批查看被標記更新目標的每日節點檢查，現在先讀這些 gauge。worker 指南、部署演練步驟 12 與其產品尚未做到的事項說明它們，步驟 12 並提供目標需要處理、更新在同一階段停留一小時、目標等待節點上線達一天，以及 gauge 消失時的告警。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 92](handover/follow-up-92.md) 記錄 `b9eebb60` 的 #653 與 #654。每個 worker 現在匯出 `fvpn_worker_dns_profiles{state}`，依文件查詢是否提供其解析器文件區分的啟用中 DNS 設定檔數量，以及 `fvpn_worker_threat_feed_valid_until_seconds{feed_code}`，每個啟用中威脅情資版本的核准結束時間（#654）。維運指南原本以 SQL 讀取發佈與情資表的每週 DNS 檢查，現在先讀這些 gauge。worker 指南、部署演練步驟 12 與其產品尚未做到的事項說明它們，步驟 12 並提供設定檔持續未被提供、情資核准將在兩週內結束，以及 gauge 消失時的告警。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 91](handover/follow-up-91.md) 記錄 `d0d53c54` 的 #651 與 #652。每個 worker 現在匯出 `fvpn_worker_operations{status}`、`fvpn_worker_operations_oldest_update_seconds{status}` 與 `fvpn_worker_operations_last_update_timestamp_seconds{status}`，涵蓋 pending、running、failed 與 partially_succeeded 的作業，沒有作業的狀態為 0，並透過遷移 `00199` 新增的部分索引讀取（#652）。維運指南原本以 SQL 查詢進行的每日失敗或停滯作業檢查，現在改為這些 gauge。worker 指南、資料庫指南的遷移表、部署演練步驟 12 與其產品尚未做到的事項說明它們，步驟 12 並提供一天內有作業失敗、作業停在 pending 或 running 一小時沒有變動，以及 gauge 消失時的告警。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 90](handover/follow-up-90.md) 記錄 `f930c6a6` 的 #649 與 #650。control 現在匯出 `fvpn_control_audit_rows_omitted_total`，依原因計算管理員讀取稽核紀錄時，因儲存值不符合 API 契約而略過資料列的次數；每個原因從啟動起即為 0（#650）。維運指南的每日稽核檢查原本要求的計數只出現在日誌中，現在改為這個計數器。部署演練步驟 12 與其產品尚未做到的事項說明它，步驟 12 並提供一天內任何增加即觸發的告警。control 營運指南說明這個計數器。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 89](handover/follow-up-89.md) 記錄 `0f4e22e6` 的 #647 與 #648。control 現在匯出 `fvpn_control_signing_key_not_after_seconds`，也就是 control 對 `release` 以外每個用途所使用的 vault 金鑰到期的時間；沒有該用途的可用金鑰或無法讀取 vault 時為 0，並每分鐘重新讀取 vault（#648）。提前兩週的告警會在 control 停止簽署、等待新租約或期望狀態的節點停止服務之前觸發。control 指南、部署演練步驟 6 與其產品尚未做到的事項，以及維運指南的每週金鑰檢查與簽署金鑰輪替步驟說明這個 gauge，步驟 6 並提供這個告警。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 88](handover/follow-up-88.md) 記錄 `e026249b` 的 #645 與 #646。每個 worker 現在匯出 `fvpn_worker_retention_purge_last_timestamp_seconds`，也就是 `purge_retained` 接受的每個目標最近一次成功保留清除的開始時間，從稽核紀錄讀取；紀錄中沒有時則為 0（#646）。這個值是時間點而不是經過的時間，因此依它距今多久設定的告警，會在每日清除停止或某個目標持續失敗時觸發，即使 worker 不再讀取也一樣。worker 指南、部署演練步驟 12 與其產品尚未做到的事項，以及維運指南的每週保留清除檢查說明這個 gauge，步驟 12 並提供目標 26 小時未成功清除時的告警。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 87](handover/follow-up-87.md) 記錄 `d71c0ca2` 的 #643 與 #644。每個 worker 現在匯出 `fvpn_worker_outbox_backlog_read_age_seconds`，也就是距離它上次成功讀取 outbox 待處理量的秒數；尚未有任何一次讀取成功時，則從啟動起算（#644）。這個時間在兩次讀取之間依 worker 自己的時鐘增加，因此讀取失敗，或所有 claim loop 都不再執行讀取時，即使待處理量的 gauge 仍停在上次的值，也看得出來。worker 指南、部署演練步驟 12 與其產品尚未做到的事項，以及維運指南的每日佇列檢查說明這個 gauge，步驟 12 並提供 worker 五分鐘未讀取待處理量時的告警。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 86](handover/follow-up-86.md) 記錄 `785a3008` 的 #641 與 #642。每日驗證單元現在執行 `verify.sh --metrics-file /var/lib/fvpn-backup-metrics/fvpn-backup-verify.prom`。每次驗證通過後，`verify.sh` 會取代這個供 node_exporter textfile collector 讀取的 Prometheus 文字檔，內容包括通過時間、本機還原時間、兩項封存延遲，以及已套用的 migration 數量（#642）。驗證失敗時檔案保持原樣，因此通過時間會逐漸變舊；檔案無法取代時只發出警告。備份指南的 §3.1 排程與 §5.2 告警、部署演練步驟 5 與其產品尚未做到的事項，以及維運指南的每週備份檢查說明這個檔案，部署演練中兩處指向 `verify.sh` 的行號也改為新的行號。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 85](handover/follow-up-85.md) 記錄 `71f23695` 的 #639 與 #640。新的 `fvpn-backup-metrics.timer` 每 15 分鐘以 `postgres` 身分執行 `backup.sh metrics`，讀取 `pgbackrest info` 並取代 `/var/lib/fvpn-backup-metrics/fvpn-backup.prom`。這個 Prometheus 文字檔供 node_exporter 的 textfile collector 讀取，內容包括儲存庫是否正常、其狀態碼、各類型的備份組數量、被 pgBackRest 標記錯誤的備份組、最新完整、差異與增量備份的結束時間，以及檔案的寫入時間（#640）。備份指南的安裝與啟用指令、§3.1 排程與 §5.2 告警、部署演練步驟 5 與其產品尚未做到的事項，以及維運指南的每週備份檢查說明這個 timer 與檔案，並有測試確認兩處安裝指令都列出每個備份腳本與 timer。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 84](handover/follow-up-84.md) 記錄 `175a5e3a` 的 #637 與 #638。每個 worker 在讀取 outbox 待處理量之後，以獨立的 5 秒逾時讀取資料庫伺服器的 WAL 歸檔器，並匯出是否啟用歸檔、伺服器距離上次歸檔 WAL 區段的秒數、最近一次推送是否失敗，以及統計重設後的推送失敗次數，分別為 `fvpn_worker_wal_archiving`、`fvpn_worker_wal_last_archived_age_seconds`、`fvpn_worker_wal_archive_failing` 與 `fvpn_worker_wal_archive_failures`。歸檔關閉、尚未歸檔任何區段或讀取失敗時不匯出秒數指標，而該指標在兩次讀取之間會持續增加（#638）。worker 指南、備份指南 §5.1、維運指南的每週備份檢查與部署演練步驟 12 說明這些指標，部署演練並建議依備份指南的門檻以及秒數指標缺失設定告警。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 83](handover/follow-up-83.md) 記錄 `90a3468a` 的 #635 與 #636。每個 worker 在兩次領取之間最多每 15 秒讀取一次，且同一時間只有一個讀取，讀取目前已到期但尚未送出的 outbox 事件數量，以及其中最舊一筆已到期多久，並匯出為 `fvpn_worker_outbox_due` 與 `fvpn_worker_outbox_oldest_due_seconds`；每個 worker 匯出相同的全車隊數值，讀取失敗時兩個指標都不匯出（#636）。worker 指南、維運指南的每日檢查與部署演練步驟 12 說明這些指標，部署演練並建議以最舊一筆的到期時間設定告警，且排除已設定的 worker 暫停。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 82](handover/follow-up-82.md) 記錄 `0904035e` 的 #633 與 #634。worker 依節點的 control 與 safety 狀態，以及觀測到的發布狀態，統計已發布的出口，並匯出 `fvpn_worker_published_exits{control_status,safety_status}` 與 `fvpn_worker_published_exits_observed{publication_observed}`，在每次節點排程循環後讀取；每個 worker 匯出相同的全車隊數量，讀取失敗時兩個指標都不匯出（#633）。worker 指南、維運指南的出口健康檢查與部署演練步驟 17 說明這些指標，部署演練並建議以各 worker 的最大值設定告警。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 81](handover/follow-up-81.md) 記錄 `46dd0cea` 的 #631 與 #632。設定 `public_origin_tls_check_seconds` 後，control 也會檢查會員登入時連線的身分提供者，也就是 `oidc_issuer` 主機所提供的憑證，並匯出 `fvpn_control_oidc_issuer_tls_not_after_seconds` 與 `fvpn_control_oidc_issuer_tls_check_success`；該主機與連接埠和 `public_origin` 或 `netbird_url` 相同時不會執行第三項檢查（#631）。部署演練步驟 7、control README、部署指南與維運指南的憑證讀回加入新的指標。有日期的紀錄沒有變動。其他既有缺口維持 follow-up 80 的紀錄。

[Follow-up 80](handover/follow-up-80.md) 記錄 `bdf6cfc4` 的 #627 至 #630。節點代理程式改為在憑證剩下三分之一效期時續期，且最晚在到期前五分鐘，取代固定五分鐘的 TEST ONLY 提前量；效期取自它持有的憑證（#628）。續期後，代理程式會依包含休眠時間的開機時鐘暫緩下一次續期，時間為新憑證效期扣除提前量後的一半，因此時鐘偏快的節點不會每次檢查都續期；註冊與續期也會拒絕序號與憑證不符的回應（#630）。worker 的節點逾時測試會說明掃描為何沒有送達（#629，僅測試）。金鑰輪替手冊的輪替步驟、部署流程的憑證表、部署指南的代理程式範例與校準表現在說明憑證提前量依憑證而定，而 `agent.json:renew_lead_seconds` 是服務租約的續期提前量。有日期的紀錄沒有變動。follow-up 79 記錄的代理程式續期提前量仍為 TEST ONLY 值的缺口已撤除，其他既有缺口維持 follow-up 79 的紀錄。

[Follow-up 79](handover/follow-up-79.md) 記錄 `4ef14d31` 的 #623 至 #626。控制服務與 worker 會讀取 `nodes.json:retired_ca_certificate_files` 中較早的節點 CA 憑證，因此由已退役節點 CA 簽發的節點憑證仍可通過驗證並完成續期，而所有續期與註冊都由目前的 CA 簽發（#624）。`fvpn-vault-keys rotate -purpose node-ca` 以與中央金鑰相同的條件輪替節點 CA 金鑰，`fvpn-vault-keys node-ca-certificate` 則為新金鑰寫出 CA 憑證，且不變更 vault（#625）。金鑰輪替手冊現在以一連串指令與設定變更說明節點 CA 輪替；金鑰指令參考、節點設定表、部署指南、部署流程的 Step 7 以及維運指南新增的 §8.4 都有說明或連結。有日期的紀錄沒有變動。follow-up 77 記錄的全機群節點 CA 輪替需要 Go API 程序的缺口已撤除，其他既有缺口維持 follow-up 78 的紀錄。

[Follow-up 78](handover/follow-up-78.md) 記錄 `edf14904` 的 #621 與 #622。`db/grants` 的整合測試以正式環境的角色，在完整的邏輯還原上執行還原點之後才關閉之帳號的還原順序：帳號還原後恢復為開啟狀態，先停權，帳務補登記錄其取消後再次關閉，裝置隨之關閉、綁定結束，並排入關閉狀態的權益變更（#622）。第二次關閉會記錄新的 `closed_at`，因此已關閉會員的清除作業會在第二次關閉後經過保留期間才清除該帳號的個人資料，而不是從原本的關閉時間起算；還原檢查清單與備份程序已加入這項說明。有日期的紀錄沒有變動。follow-up 74 記錄的關閉帳號還原順序尚未在完整還原中執行的缺口已撤除，其他既有缺口維持 follow-up 77 的紀錄。

[Follow-up 77](handover/follow-up-77.md) 記錄 `cd66066c` 的 #619 與 #620。control 每分鐘重新讀取 `agent_ca_file`，不必重新啟動即可在節點用戶端 CA 憑證組中加入新的 CA 或移除舊的 CA。無法讀取、內容被截斷或含有無法解碼的區塊、含有無法解析或不是 CA 的憑證，或其中沒有任何目前有效的 CA 時，control 會拒絕新檔案並繼續使用原本的憑證組，以固定的 `reason` 記錄 `control agent CA reload failed`，並在採用新憑證組時更新 `fvpn_control_tls_certificate_not_after_seconds` 的 `agent_ca` 數值。CA 已被移除的節點，在新的交握、恢復的工作階段與已開啟的連線上都會被拒絕；啟動時也會拒絕含有非 CA 憑證或無法解碼區塊的憑證組（#620）。部署演練步驟 7、control README、部署指南、維運指南與金鑰輪替手冊說明 control 會重新讀取憑證組，以及如何讀回重新載入的結果。有日期的紀錄沒有變動。follow-up 76 記錄 `agent_ca_file` 只在啟動時讀取的缺口已撤除，其他既有缺口維持 follow-up 76 的紀錄。

[Follow-up 76](handover/follow-up-76.md) 記錄 `8b0886bc` 的 #617 與 #618。control 每分鐘重新讀取 `tls_certificate_file` 與 `tls_key_file`，不必重新啟動即可讓兩個監聽埠以更新後的憑證回應新連線；無法讀取、憑證與金鑰不相符，或憑證目前無效時，control 會拒絕新檔案並繼續使用原本的憑證，以固定的 `reason` 記錄 `control TLS certificate reload failed`，並在採用新憑證時更新 `fvpn_control_tls_certificate_not_after_seconds` 的 `server` 數值（#618）。部署演練步驟 7、control README、部署指南與維運指南不再要求更新 control 憑證後重新啟動，並說明如何讀回重新載入的結果。有日期的紀錄沒有變動。follow-up 70 記錄 control 只在啟動時讀取自身憑證的缺口已撤除；`agent_ca_file` 仍只在啟動時讀取，其他既有缺口維持 follow-up 75 的紀錄。

[Follow-up 75](handover/follow-up-75.md) 記錄 `5641e775` 的 #615 與 #616。設定 `public_origin_tls_check_seconds` 後，control 也會檢查會員 NetBird App 連線的 `netbird_url` 主機所提供的憑證，並匯出 `fvpn_control_netbird_tls_not_after_seconds` 與 `fvpn_control_netbird_tls_check_success`；該主機與連接埠和 `public_origin` 相同時不會執行第二項檢查（#616）。部署演練步驟 7、control README、部署指南與維運指南的憑證讀回加入新的指標。有日期的紀錄沒有變動。follow-up 70 記錄只檢查 `public_origin` 的缺口縮小為前端憑證上的其他名稱；其他既有缺口維持 follow-up 74 的紀錄。

[Follow-up 74](handover/follow-up-74.md) 記錄 `7bd6dea8` 的 #612 至 #614。測試顯示關閉帳號會像停權一樣經由 worker 撤銷會員的 NetBird 存取，並保留 NetBird 使用者與節點（#613）；在還原點之後關閉的帳號可以先立即停權，待帳務補齊作業記錄取消後再次關閉（#614）。備份手冊步驟 7.1 與還原演練步驟 3.2 為還原點之後關閉的帳號加入這個順序，演練新增的步驟 6.2b 會關閉這些帳號，並執行保留清除作業，清除備份帶回的個人欄位。有日期的紀錄沒有變動。follow-up 72 列為未重新執行的關閉撤銷已撤回；其他既有缺口維持 follow-up 73 的紀錄。

[Follow-up 73](handover/follow-up-73.md) 記錄 `16bd323e` 的 #610 與 #611。資料庫 README 與還原演練不再描述對已遷移結構的僅資料還原：測試顯示它會因遷移預先寫入的資料列，以及會員與身分綁定之間的外鍵而停止，因此邏輯還原一律是還原到空資料庫的完整還原；若備份來自較早版本，接著執行 `fvpn-migrate up` 與 `fvpn-migrate grants`，新測試從遷移 `00196` 的備份還原並與原地升級的結果比對（#611）。還原演練步驟 2.2 在 `fvpn-migrate up` 之後重新套用執行期權限。會員指南說明如何關閉帳號、關閉會撤銷什麼、每日清除作業會清除哪些個人欄位，以及哪些資料會保留（#609）。有日期的紀錄沒有變動。follow-up 71 列為未測試的僅資料還原已撤回；其他既有缺口維持 follow-up 72 的紀錄。

[Follow-up 72](handover/follow-up-72.md) 記錄 `22f4b1d1` 的 #607 至 #609。首次部署逐步指南會建置、核對雜湊並安裝 `fvpn-member-admin`，部署指南的角色表將它列在 `fvpn_control` 之下，營運指南新增 §7.5，說明如何用它關閉會員帳號：`show` 讀取帳號狀態但不顯示姓名、電子郵件或備註，`close` 在仍可能被收費的訂閱存在時拒絕執行，否則在單一經稽核的交易中關閉帳號、裝置與權益（#609）。新的交接測試以實際的載入程式讀回文件中的設定範例（#608），指南文字未因此變動。有日期的紀錄沒有變動。既有缺口維持 follow-up 71 的紀錄。

[Follow-up 71](handover/follow-up-71.md) 記錄 `4a0642f4` 的 #603 至 #606。部署指南、首次部署逐步指南與備份指南改由叢集管理員一次性將 `pg_read_all_data` 授予 `fvpn_backup`，因為 `fvpn-migrate grants` 以 schema 擁有者身分執行，無法授予預先定義的角色；`fvpn-migrate grants` 現在會以 `fvpn_backup pg_read_all_data=true` 回讀該成員資格，結果為 false 時會發出警告（#604）。還原演練以新的邏輯還原測試所執行的程序取代原本未經驗證的邏輯還原範例：依 §3.2 準備空資料庫，以 `fvpn_migrator` 在單一交易中還原，再檢查 migration（#606）。資料庫 README 連結該測試。有日期的紀錄沒有變動。既有缺口維持 follow-up 70 的紀錄，但邏輯還原驗證已不再是缺口。

[Follow-up 70](handover/follow-up-70.md) 記錄 `bdc8c2cb` 的 #601 與 #602。部署指南、營運指南與 control README 說明 control 對 `public_origin` 上 HTTPS 前端所提供憑證的選用檢查：設定 `public_origin_tls_check_seconds`（300 至 86400 秒）後，control 在啟動時及之後每個間隔連線到該主機，以中央主機的系統信任庫驗證憑證鏈，並在 metrics 監聽埠以 `fvpn_control_public_origin_tls_not_after_seconds` 輸出最早到期時間、以 `fvpn_control_public_origin_tls_check_success` 輸出檢查結果。未設定時不檢查（#602）。有日期的紀錄沒有變動。既有缺口維持 follow-up 69 的紀錄。

[Follow-up 69](handover/follow-up-69.md) 記錄 `fd07b883` 的 #599 與 #600。資料庫保留契約、資料庫索引、部署指南、營運指南、備份指南與校準指南加入第四個保留目標：每日的 `fvpn-retention-purge` 會清除關閉超過 `closed_member_retention_days`（選填，預設 30，不得低於 `retention_config.closed_member_days`）的會員之電子郵件、顯示名稱、管理備註、停權原因與裝置名稱，刪除其瀏覽器工作階段並標記為已清除；會員的 id、狀態、關閉日期、身分與 NetBird 綁定以及帳務紀錄保留不變（#600）。有日期的紀錄沒有變動。既有缺口維持 follow-up 68 的紀錄。

[Follow-up 68](handover/follow-up-68.md) 記錄 `da0bde79` 的 #597 與 #598。備份指南、還原演練、用量還原手冊與 worker 指南說明：`fvpn-usage-admin freeze` 把帳本從 `normal` 切出時，現在會在同一個交易中設定 worker 暫停，除非暫停已經存在；因此 freeze 輸出的 `worker_hold.held` 為 `true`，在還原後資料庫上啟動的 worker 在 `release-worker` 之前不會領取任何工作。之後的 `hold-worker` 步驟在暫停仍存在時只會更換原因，解除暫停仍是明確的一步（#598）。有日期的紀錄沒有變動。Follow-up 68 縮小既有的受限復原啟動缺口；其餘既有缺口維持 follow-up 67 的紀錄。

[Follow-up 67](handover/follow-up-67.md) 記錄 `857e3563` 的 #594 至 #596。備份指南與還原演練說明：操作人員指名 `fvpn-netbird-inventory` 新一輪執行標示為 `withdraw` 的項目時，命令現在會撤回它們：`-withdraw-peer` 把節點從所有付費群組移除，`-disable-route` 停用路由，兩者都需要 `-actor` 與 `-reason`；只要有任何被指名的節點或路由不再標示為 `withdraw`，整次執行就會被拒絕，每項變更都寫入稽核紀錄，而命令仍然不會刪除任何節點或路由（#595）。兩份指南也說明 `fvpn-billing-inventory -events` 會列出從還原點前 72 小時起、還原後的收件匣缺少或尚未處理的 Stripe 事件，`-replay` 則為每個對應到已儲存訂閱的事件排入一筆 `recovered:` 對帳；還原演練原本從 Stripe Dashboard 手動重送的步驟改由這兩個命令取代（#596）。有日期的紀錄沒有變動。Follow-up 67 縮小兩項既有缺口：撤回還原點無法解釋的節點與路由，以及找回遺漏的供應商事件；其餘既有缺口維持 follow-up 66 的紀錄。

[Follow-up 66](handover/follow-up-66.md) 記錄 `adf729ee` 的 #591 至 #593。備份指南、還原演練、用量還原手冊與操作指南說明：服務中的節點若在還原後尚未回報、尚未交回還原遺失的用量事件，或尚未套用最新的期望狀態（`waiting_for = nodes`），`complete-recovery` 現在會拒絕完成；操作人員可用 `--accept-waiting-node` 逐一指名此類節點並以 `--accept-waiting-reason` 說明原因，兩者都寫入稽核紀錄；`--wait` 也會等待節點。節點說明與用量上傳指南新增代理程式在五分鐘沒有上傳後讀取檢查點的行為，因此沒有會員連線的出口也能在沒有流量時採用新的帳本紀元（#592）。工作程序指南移除工作程序已不再處理的 `usage.retention_purge`；`usage.projection_rebuild` 現在由 `fvpn-usage-admin rebuild-projection` 排入（#593）。有日期的紀錄沒有變動。Follow-up 66 關閉「`complete-recovery` 不檢查節點重送與政策套用」的既有缺口；其餘既有缺口維持 follow-up 65 的紀錄。

[Follow-up 65](handover/follow-up-65.md) 記錄 `d733c4a9` 的 #588 至 #590。工作程序指南新增排程的公平使用掃描：每隔 `fup_sweep_seconds`，為公平使用狀態已與現行版本、其模式或會員覆寫不符的有效會員排入重新評估，每次至多 `fup_batch_size` 位；用量帳本復原期間不排入任何評估。部署指南 §6.1 將工作程序的連線池列為 5 × `worker_concurrency` + 5，校準文件的公平使用掃描列說明 `fup_sweep_seconds` 與 `fup_batch_size` 現在控制的節奏。操作指南與該校準列移除方案啟用的已知缺口：每份權益都保留計算時的方案版本，因此啟用 `plan` 不會改變任何出口已簽署的期望狀態（#590）。有日期的紀錄沒有變動。其餘既有缺口維持 follow-up 64 的紀錄。

[Follow-up 64](handover/follow-up-64.md) 記錄 `048b5dff` 的 #584 至 #587。備份指南與還原演練在工作程序暫停期間，與節點清查一併執行 `fvpn-billing-inventory`，列出還原點之後才開始的訂閱，並將可綁定者排入佇列；並在 `complete-recovery` 之前執行 `fvpn-usage-admin recovery-status`，讓營運人員看出哪些節點尚未回報、尚未交回還原所遺失的用量事件，或尚未套用最新的期望狀態。營運指南新增 §7.3，以 `fvpn-fup-admin` 為單一會員設定有期限的公平使用覆寫。部署指南 §3.3 顯示 #586 之後的授權數量，§3.2 列出使用各角色的指令；用量還原手冊指向就緒報告。有日期的紀錄沒有變動。既有缺口維持 follow-up 63 的紀錄，唯還原點之後缺漏的金流訂閱清查，以及確認每個節點都已重送並完成政策同步的檢查，現已部分補上：訂閱清查只會綁定還原後仍保留結帳意圖的訂閱，而 `complete-recovery` 不參考就緒報告。

[Follow-up 63](handover/follow-up-63.md) 記錄 `2e4fd6df` 的 #582 與 #583。部署指南 §3.3 以 `fvpn-migrate grants` 取代範圍過大的 staging 授權區塊；這個指令在每次遷移之後套用 `db/grants/runtime.sql` 中經過測試的最小權限授權，§3.2 也說明六個角色現在依循該權限契約。資料庫 README 以授權檔取代原本的示意片段，資料庫指南的遷移 00197 列改為執行授權指令。有日期的紀錄沒有變動。既有缺口維持 follow-up 62 的紀錄，唯經過測試的授權集補上自 follow-up 51 以來記錄的正式環境最小權限授權缺口；這些授權由各服務程式可以執行到的程式碼推導，並以各角色逐一規劃每個服務陳述式來檢查，並未在真實主機上執行服務驗證。

[Follow-up 62](handover/follow-up-62.md) 記錄 `57ea66cd` 的 #579 至 #581。備份指南的還原後步驟 6、7 與還原演練步驟 3.2 在啟動 control 之前設定 worker 暫停，並在重新套用已記錄的撤銷之後才解除，因此開機時由 systemd 啟動的 worker 在這段期間不會領取任何工作。備份指南的步驟 7.3 與還原演練步驟 5.2 執行 `fvpn-netbird-inventory`，列出還原後紀錄無法說明的 NetBird peer 與路由。worker 指南與用量還原手冊說明暫停機制及其 `fvpn_worker_held` 指標，資料庫指南列出遷移 00197。有日期的紀錄沒有變動。既有缺口維持 follow-up 61 的紀錄，唯暫停機制部分補上受限的復原啟動，盤點部分補上還原時間點之後授權的 peer 盤點；control 仍會發出不含授權的租約，撤除列出的 peer 仍由營運人員執行。

[Follow-up 61](handover/follow-up-61.md) 記錄 `9ee27627` 的 #576 至 #578。部署指南把 `fvpn-retention-purge` 列為保留角色的呼叫者，加入它的 DSN 檔，並以設定規則取代兩處保留缺口。營運指南的每週保留工作、校準指南的保留列、備份指南與資料庫 README 說明 `fvpn-retention-purge.timer` 每天依 `usage.json` 的期間，對原始用量內容、彙總與稽核事件執行 `purge_retained`；短於資料庫下限的期間會在該目標回報，其他目標照常清除。營運指南與校準指南說明 journald 設定檔保留服務日誌 7 天，而非 30 天。用量還原手冊把彙總預設更正為 13 個月。有日期的紀錄沒有變動。既有缺口維持 follow-up 60 的紀錄，唯 #577 補上清除排程與 JSON 和資料庫保留設定的協調，#578 補上服務日誌保留。

[Follow-up 60](handover/follow-up-60.md) 記錄 `189b8890` 的 #573 至 #575。部署指南、營運指南與節點 README 說明 `fvpn-node-install install --dns-config <file>` 會在 agent 本身的載入器接受後寫入 agent 的 `dns` 物件，未帶此旗標的重跑則保留已安裝的物件。校準指南從 shadow 切換到 enforce 的步驟改為讀取 `fvpn_fup_mode_override`，確認每個執行中的引擎載入的公平使用模式；部署指南的政策說明指向該步驟。control README 與 worker 說明列出這個新指標。有日期的紀錄沒有變動。既有缺口維持 follow-up 59 的紀錄，唯 #574 補上安裝時的 DNS 輸入，#575 補上兩個執行中服務的有效公平使用模式讀取。

[Follow-up 59](handover/follow-up-59.md) 記錄 `bcef6837` 的 #568 至 #572。部署指南與備份指南改為以逐步部署指南說明第一台主機的備份佈建，並說明 systemd drop-in `deploy/backup/systemd/postgresql-archiver-env.conf` 為 PostgreSQL 歸檔提供備份庫環境變數。部署指南也指向逐步部署指南中資料庫位於獨立主機時的程序與啟動警告，說明 `fvpn-netbird-bootstrap` 移除 NetBird 的 `Default` 政策並建立 DNS 存取，並列出憑證到期指標；control README 也記載該指標。有日期的紀錄沒有變動。既有缺口維持 follow-up 58 的紀錄，唯 #569 補上將備份庫環境變數交給 PostgreSQL 歸檔，#572 為資料庫位於獨立主機時的 TLS 提供營運程序。

[Follow-up 58](handover/follow-up-58.md) 記錄 `486b4de4` 的 #562 至 #567。部署指南與營運指南改為說明安裝程式的 `--enroll-url`（在公開 listener 註冊，節點在 agent listener 執行）、重新執行時保留手寫的 `dns` 物件，以及安裝程式在最後一步開啟的 IPv4 轉送；節點 README 連結重新執行的規則。有日期的紀錄沒有變動。既有缺口維持 follow-up 57 的紀錄，唯 #565 與 #566 補上兩項：兩個 listener 與安裝程式單一 control 來源之間的端點路由，以及重新執行會移除 `dns`。

[Follow-up 57](handover/follow-up-57.md) 記錄 `73c42c80` 的 #555 至 #561。部署指南改為連結[首次部署逐步指南](handover/first-deployment.md)，並以 `fvpn-release evidence` 取代原本的發行證據缺口；發行指令參考列出此指令；兩份 README 連結逐步指南與入口網站畫面。有日期的紀錄沒有變動。既有缺口維持 follow-up 56 的紀錄，唯發行證據缺口已由 #561 補上。

[Follow-up 56](handover/follow-up-56.md) 修訂 `0cc63863` 的指南敘述：用量帳本還原的順序、租約防護、worker 在復原期間的領取篩選與補跑、`complete-recovery` 的拒絕條件與選項、NetBird 路由對帳、每個 resolver 各自的憑證檔、速率桶與時間長度的界限，以及發行建置輸入，並記錄勘誤。有日期的紀錄保持不變。此切點不新增程序或部署證據；既有缺口維持 follow-up 55 的紀錄，復原相關缺口依切點所述縮小。

[Follow-up 55](handover/follow-up-55.md) 修訂 `f57183f1` 的指南敘述，包括工程文件與發行指令參考，並記錄勘誤。有日期的紀錄保持不變。此切點不新增程序或部署證據；既有缺口維持 follow-up 54 的紀錄。

[Follow-up 54](handover/follow-up-54.md) 修訂 `2f5159f3` 的部署、營運、會員、資料庫、維運與契約指南，以及節點與網路實驗工程文件：記錄 worker 連線池大小與連線容量規劃，並修正名稱、連結、目前的安全防護與租約行為。四段有日期的紀錄保持不變，切點另列勘誤。此切點不新增程序或部署證據；既有缺口維持 follow-up 53 的紀錄。

[Follow-up 53](handover/follow-up-53.md) 修訂 `e055143e` 的部署、營運、參數校準、還原、會員、資料庫與備份敘述：中央收件時間的存活狀態與入口網站摘要、註冊驗證值的編碼、租約欄位與可設定的提前續租時間、重試限制與同世代修復、逐節點擷取的操作結果與遷移 00196、會員歷史驗收狀態的限定，以及隔離還原設定、加密輸入、識別名稱規則與演練／掃描器限制。五段有日期的紀錄保持不變，勘誤連至現行指南。此切點不新增程序或部署證據；既有缺口維持 follow-up 52 的紀錄。

[Follow-up 52](handover/follow-up-52.md) 修正 `6972be03` 的部署、參數校準、還原、營運與備份敘述：註冊與發行政策欄位、兩台 resolver 的韌性建議（程式接受一台，但沒有備援）、公平使用確認與目前存活狀態的區別、政策事件流程、HTTP 函式名稱、重複的復原缺口提示、節點檢查與權杖檔案選擇、執行層名稱與預留的 conntrack 批次、撤銷步驟的條件與公開回應／稽核診斷、更新程式空間與次數界限及回滾健康狀態、會員用量讀回路由、設定預設值與有界 LRU 掃描、目前的 incarnation／探索／探測／schema 名稱、暫候 grant 的健康前提與中央到期條件、符合條件的續租嘗試，以及會員指南中連至暫候狀態回報與續租間隔的連結、保護性 fence 稽核欄位與分別追蹤的 peer／identity 拒絕及資源回退、拒收／接受更新結果的投影與省略／null 錯誤碼的收據差異、撤銷位址篩選、過期世代觀測的寬限、公開金鑰摘要的編碼、部署與營運指南中 baseline 嘗試與隔離確認的區別、Apply／相依項目失敗的世代確認條件、符合條件的同世代修復、隔離的前提、圍堵確認與 wrapper／Apply 證據及獨立的計量路徑失敗，以及 linux/amd64 備份遷移工具。有日期的還原紀錄保持不變；切點另記 `UploadOnce` / `Uploader.Once` 勘誤。此切點不新增程序或部署證據；既有缺口維持 follow-up 51 的紀錄。

[Follow-up 51](handover/follow-up-51.md) 修正 `66de6a24` 的部署、參數校準、還原演練與備份說明，記錄測試部署的金鑰庫與授權、安裝程式／DNS 行為、實際設定及保留界限，以及有明確限制的復原／對帳。第二次審查補上先啟動 control、重建撤銷意圖後才啟動 worker 的順序與仍存在的授權風險、grant 撤回、明確的復原憑證、備份儲存庫環境缺口、更新程式空間計算及僅重新讀取憑證內容的 SIGHUP 行為。分類審查尋找憑證、重新載入、程序職責、名稱、自動清理及缺口提示的錯誤，並修正切點記錄的個案。第三次審查及腳本清單補上儲存庫環境與保留設定提示、節點回應欄位、conntrack 批次計數及 Go 名稱。這些是審查紀錄，不是已找出所有敘述或依賴的證明。儲存庫未提供的正式環境程序與產品支援仍列為後續工作；不宣稱新增部署或驗收證據。

[Follow-up 50](handover/follow-up-50.md) 保留先前對營運指南金鑰檢查（§1.2）、中央輪替與撤銷（§8.1）、發行信任更新（§8.2），以及會員觀測模式（§5.3，中英兩版）的修訂紀錄。

現行指南可以接受限定範圍的修正。各切點封存修訂前輸入並檢查其餘所有位元組；有日期的快照保留原有範圍。目前程序見 [金鑰庫初始化](pki/initialize.md)、[檢查與匯出](pki/inspect.md)、[中央金鑰指令](pki/keys.md)、[金鑰輪替與還原](pki/rotation.md)、[發行流程](updates/release-process.md)、[節點安裝](node/install.md)、[API 契約](../contracts/openapi.yaml) 與 [入口網站文件](portal/README.md)。

## 驗證範圍與已知限制

[合併紀錄](ROADMAP.md) 追蹤目前實作。[Follow-up 112](handover/follow-up-112.md)
分列已發行版本與 v1.0.1 的原始碼變更。
[Follow-up 111](handover/follow-up-111.md) 保留 `5ea308e6` 的 #714 至 #725。後續成果以各項驗收紀錄為準。
[裝置活動整合測試](../internal/members/httpadapter/activity_integration_test.go)檢查查閱權限與篩選結果。
[Portal CI](../.github/workflows/portal.yml)以瀏覽器搭配測試服務驗證入口網站。
[Release dry run](../.github/workflows/release.yml)檢查封裝與 systemd 單元。
從 `main`、`release/*` 分支或版本標籤手動執行時，還會排程[原生平台測試](../tests/release/native_smoke.py)，
檢查 Linux 指令說明、桌面端 CLI 版本及介面程式檔是否存在。請查閱發行版本的工作流程紀錄確認通過的項目。

[Installer 工作流程](../.github/workflows/installer.yml)會在相關檔案變更時執行程式碼檢查、程式庫測試及兩種架構的建置。手動啟動時，還會在代管的 `ubuntu-24.04` 執行器上執行需要特權的 systemd 測試。`lab` 作業執行 `make -f mk/installer.mk installer-test`，用實際的 systemd 測試安裝、重新註冊、移除、複製映像檔後首次開機及更新。開機復原測試涵蓋版本切換或回復中斷，以及計時器停止時由代理程式要求更新程式接手未完成的驗證。測試也會確認，重新安裝相同版本時若更新程式拒絕建立基準，已安裝的版本、更新程式記錄的基準與節點身分都維持不變，原安裝日誌以新檔名保留，重試後可成功建立基準。另一項測試會接續中斷的回復作業，並核對 systemd 的實際輸出，確認已取消停滯的 NetBird 啟動作業。

節點保留的驗證結果 `serving_read` 已完成節點回報、中央儲存與投影、管理介面顯示及
診斷匯出（[#492](https://github.com/TED-H-com/Freedom-VPN/pull/492)、
[#493](https://github.com/TED-H-com/Freedom-VPN/pull/493)、
[#494](https://github.com/TED-H-com/Freedom-VPN/pull/494)）。它保留原始讀取時間與結果，
不能單獨視為目前可轉送流量的許可；原有安全檢查與租約判定仍適用。

[v1.0.0 基準測試](https://github.com/TED-H-com/Freedom-VPN/actions/runs/51529448538)共 32 項通過、1 項受阻、0 項失敗。`member-ipv6` 仍受阻，工作流程保留此結果。這份紀錄只涵蓋 v1.0.0。

在隔離的 Linux 測試環境中，候選版本 `4159b311` 搭配 PostgreSQL 17、Keycloak、NetBird 與 systemd，通過首次啟動、部分啟動後接續、重複執行與重新啟動測試。隨附的入口網站透過 Keycloak 驗證管理員密碼與一次性驗證碼後建立工作階段。系統拒絕缺少 CSRF 權杖的登出請求，正常登出時撤銷工作階段，並拒絕非管理員取得管理員權限。

在 390、768、1440 CSS 像素寬的視窗中，繁體中文與英文節點頁面的表格欄名都符合測試的高度限制。表格區域可取得鍵盤焦點，按向右鍵即可捲動，整頁未出現水平溢位。這次演練早於 `742c1156` 的節點復原修正。

這次演練只涵蓋中央服務與管理員存取，未建立會員帳號，也未上架出口。Stripe 僅用測試替身。另在獨立資料庫還原邏輯備份，核對 92 張資料表的資料、擁有者與可見權限，範圍不含 pgBackRest 或時間點還原。原生 arm64 執行、營運者端探測與正式環境仍待實測。

| 事項 | 目前界線與驗收入口 |
|---|---|
| 官方 App | [NetBird 版本表](netbird/VERSIONS.md) 列出固定元件及候選 App。Windows、macOS、iOS、Android 的登入、選擇出口、流量轉送、睡眠喚醒、切換網路及 DNS 備援仍待真機實測（AT01、AT09、AT21）。 |
| 出口與會員隔離 | [D164 驗收](e2e/at/isolation/d164-acceptance.md) 記錄 2026-11-06 的完整實驗環境與組合驗證：27 項通過、2 項待驗，並關閉 F17-01 缺口。各平台會員端 IPv6 處理（AT11），以及當機、NetBird 異常、重新開機與更新期間的連續故障切換（AT13）仍待驗。[歷史隔離紀錄](e2e/at/isolation/summary.md) 保留原有失敗判定。 |
| 會員連線 | [會員驗收](e2e/at/members/README.md) 記錄上游連線與網路條件限制。請實測雙重 NAT、直連、中繼、MTU 及私人 DNS 或 DoH 繞過政策的情境。伺服器端隔離不提供裝置端斷線保護（kill switch），也不控制本機區域網路。路由中斷時流量可能改走原有連線。 |
| 更新與硬體 | [更新驗收](e2e/at/updates/summary.md) 和 [安全維運驗收](e2e/at/secops/summary.md) 記錄實體 arm64、候選硬體容量與獨立時鐘 guest 等實測缺口。請以 Ubuntu 24.04 LTS 在 amd64 和 arm64 實體主機上測試（AT05、AT09、AT23）。資料面容量須依 CPU、核心、路徑、上下行及連線數實測，交叉編譯無法替代。 |
| 隧道探測 | 合成探測證明可驗證節點經由獲准端點進行雙向轉送，但正式環境仍缺少與本次挑戰綁定且經過身分驗證的端點回執，無法確認遠端身分及其實際觀測到的公用出口 IP 位址。 |
| PostgreSQL 檔案 | 選用的 PostgreSQL 檔案（含密碼檔與另行指定的系統 CA 檔案）須為不超過 1 MiB 的一般檔案。要停用密碼檔查詢，請在關鍵字格式的 DSN 設定 `passfile=''`，或在 URI 查詢參數中加入 `passfile=`。啟動及使用 TLS 時請保護路徑。兩次檢查之間若短暫替換檔案，仍可能無法偵測。 |
| 重新註冊 | `reenroll` 移動身分前須確認目前的代理程式能保護資料庫。若無法確認，就不會停止服務或耗用權杖。若確認新身分與保留用量分屬不同節點，啟用會停止，此時權杖已耗用。請在控制端核對兩筆紀錄。請求未完成時無法一般升級。若舊版代理程式使移動無法繼續，請保留所有檔案並洽[維運人員處理](node/install-troubleshooting.md#排除安裝問題)。 |
| 安裝程式相容性 | 預覽版若留下未標記物件，請先執行 `fvpn-node-install adopt-preview-network`。另行核實擁有權並確認物件閒置後，才可用 `--confirm-ownership` 和傳回的檢視 ID 確認。移除完成前請避免名稱被重用。套件歸屬須另查。預覽版回復時可能啟動原先停用的服務。版本歷程僅支援更新日誌格式 1、2。註冊回應格式錯誤須由控制端修正。 |
| 開機復原 | 請用新版安裝程式部署開機防護。每次啟動 NetBird 前，基準服務都須成功，且須再次核對核心的即時防護。檢查失敗時 NetBird 不會啟動。開機檢查程式不受版本回復影響。若開機單元不相容，請參閱[單獨修復開機防護](node/install.md#repair-boot-protection-only)。若無法啟動復原作業，會員轉送會持續封鎖，直到獨立的更新程式完成復原。 |
| 撤回出口路由 | 升級後，若無法確認原安裝身分，撤回作業會維持 `partially_succeeded`。請核對出口目前的設定，並查看對應的新作業。撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。 |
| 正式營運 | 請先驗證金流沙盒（AT03、AT04）及取得商用授權的 DNS 威脅情資（AT22）。搭配自選身分提供者與 MFA、金流、網域與 TLS、威脅情資、DNS 清單及營運參數的正式環境仍待實測。[首次部署指南](handover/first-deployment.md#what-this-walkthrough-does-not-cover)採測試環境的金鑰保管方式，無法防止整個金鑰庫被回復至舊版。測試預設不代表正式政策。 |

較早的收尾紀錄中，[隔離驗收修正](e2e/at/isolation/followup27-2026-11-05.md)
保留失敗結果與證據；[網路實驗環境修正](poc/G2-followup37-2026-11-05.md)
提供封包歸屬與阻擋判定的局部本機驗證。後者不改寫原始排程失敗，兩者也不代表
整套系統已完成最終整合驗證。

## 保留的延伸空間

現有模組、API、資料與歷史證據持續保留。後續工作以具體需求或已證實的缺陷為依據，
不因已有設計提案就自動追加實作。

NetBird API 客戶端重用、其他架構調整及進階診斷留待後續評估，
必要的完成性修正另依實際問題處理。

[歷史交付與已知問題](handover/README.md) 保存完整脈絡，
[開發路線與合併紀錄](ROADMAP.md) 保存逐項交付。各驗收入口標明的結果與限制為準。
