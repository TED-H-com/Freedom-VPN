/**
 * Traditional Chinese (zh-TW) locale dictionary — primary UI language.
 * Preserves exact wording from `docs/spec/PROJECT_SPEC.zh-TW.md` (§7.3, §9.2, §11.6, §12.6, §13.12, §18).
 */

export const zhTW = {
  // App Shell & Navigation
  'app.title': 'Freedom VPN 控制台與會員中心',
  'app.skipToMain': '跳至主要內容',
  'app.language.label': '介面語言',
  'app.language.zhTW': '繁體中文 (zh-TW)',
  'app.language.en': 'English (en)',
  'app.role.admin': '管理員 (Admin)',
  'app.role.member': '會員 (Member)',
  'app.mockSwitcher.label': '模擬身分切換 (TEST ONLY)：',
  'app.mockSwitcher.anonymous': '未登入訪客 (Anonymous)',
  'app.mockSwitcher.adminNoMfa': '管理員：未完成 MFA (Admin without MFA)',
  'app.mockSwitcher.admin': '管理員 (Admin)',
  'app.mockSwitcher.memberActive': '會員：有效 (Active / 正常速度)',
  'app.mockSwitcher.memberThrottled': '會員：有效 (FUP 調速中 / 含缺口)',
  'app.mockSwitcher.memberPending': '會員：待付款確認 (pending_payment)',
  'app.mockSwitcher.memberCancelEnd': '會員：期末取消 (cancel_at_period_end)',
  'app.mockSwitcher.memberGrace': '會員：寬限期 (past_due / grace)',
  'app.mockSwitcher.memberExpired': '會員：已到期 (expired)',
  'app.mockSwitcher.memberSuspended': '會員：人工停權 (suspended)',
  'app.mockSwitcher.trigger401': '模擬登入階段過期 (401)',
  'app.logout': '登出',
  'app.footer.securityNote': '本網站不保存信用卡號，也不保存營運 VPN 服務所用的金鑰。',

  // Navigation items
  'nav.admin.heading': '管理後台',
  'nav.admin.overview': '總覽',
  'nav.admin.nodes': '節點列表',
  'nav.admin.groups': '會員與出口群組',
  'nav.admin.addNode': '新增節點啟用碼',
  'nav.admin.updates': '發行與全部更新',
  'nav.admin.members': '會員列表與管理',
  'nav.admin.fup': '方案與公平使用 (FUP)',
  'nav.admin.dns': '網站與 DNS 政策',
  'nav.admin.audit': '操作與稽核紀錄',
  'nav.member.heading': '會員中心',
  'nav.member.service': '我的服務',
  'nav.member.gettingStarted': '開始使用',
  'nav.member.exits': '可用出口',
  'nav.member.devices': '我的裝置',
  'nav.member.usage': '用量與速度',
  'nav.member.billing': '付款與訂閱',
  'nav.member.dnsProtection': '網站防護說明',

  // Auth & Guards
  'auth.anonymous.title': '請先登入',
  'auth.anonymous.description': '請先登入您的帳號，才能進入會員中心或管理控制台。',
  'auth.anonymous.loginBtn': '登入',
  'auth.mfaRequired.title': '需要完成管理員多因素驗證 (MFA Required)',
  'auth.mfaRequired.description':
    '您的帳號具備管理員角色，但尚未完成本階段的多因素驗證 (mfa_verified: false)。所有管理後台操作均強制要求 MFA。',
  'auth.mfaRequired.verifyBtn': '前往完成 MFA 驗證',
  'auth.sessionExpired.title': '登入已過期',
  'auth.sessionExpired.description': '您的登入已過期，請重新登入後再繼續。',
  'auth.sessionExpired.reloginBtn': '重新登入',
  'auth.forbidden.title': '無法開啟此頁面',
  'auth.forbidden.description':
    '此頁面僅供管理員使用。您的帳號是會員帳號，因此無法開啟。',
  'auth.forbidden.backToMember': '返回會員中心',
  'auth.loadingSession': '正在確認登入狀態…',
  'common.retry': '重試',
  'errorBoundary.title': '這個畫面出了問題',
  'errorBoundary.reset': '再試一次',

  // Common Operation & Conflict UI (§14.8, §18.3)
  'op.savedPendingApply': '已儲存，等待套用',
  'op.acceptedPending': '已受理，等待背景與節點確認（202 Accepted 不代表已完成）',
  'op.completedApplied': '已套用（已取得實際觀測確認）',
  'op.partiallySucceeded': '部分完成（請檢視下方步驟與租約限制說明）',
  'op.failed': '套用失敗',
  'op.superseded': '已被較新操作取代 (Superseded)',
  'op.routeWithdrawnDeviceUnconfirmed': '中央已撤銷路由；設備撤權尚未確認／受租約限制',
  'api.error.title': '操作未完成',
  'api.error.codeLabel': '錯誤代碼：{code}',
  'api.error.requestIdLabel': '追蹤編號：{requestId}',
  'api.error.retryAfterNotice': '服務暫時忙碌，請於 {seconds} 秒後再試。',
  'common.nextPage': '載入下一頁 (Next Cursor)',
  'common.resetPage': '回到第一頁',
  'op.idLabel': '操作 ID (operation_id)',
  'op.requestIdLabel': '請求追蹤 ID (request_id)',
  'op.generationsLabel':
    'Desired Generation: {desired} ／ Observed Generation: {observed}',
  'op.step.agent_policy': '節點政策下發與 ACK (agent_policy)',
  'op.step.netbird_route_readback': 'NetBird 路由配置與讀回驗證 (netbird_route_readback)',
  'op.step.data_path_probe': '合成資料路徑與隔離探測 (data_path_probe)',
  'op.step.node_allowset_withdraw': '節點會員轉送集合移除 (node_allowset_withdraw)',
  'op.step.cert_and_peer_revoke': '機器憑證與 NetBird Peer 撤銷 (cert_and_peer_revoke)',
  'op.step.policy_outbox_sync': '會員權益與節點政策同步 (policy_outbox_sync)',
  'op.step.resolver_1_smoke_apply':
    '解析器 #1 語法檢查與原子切換 (resolver_1_smoke_apply)',
  'op.step.resolver_2_smoke_apply':
    '解析器 #2 語法檢查與原子切換 (resolver_2_smoke_apply)',
  'op.dismiss': '關閉進度面板',
  'op.stepsLabel': '操作步驟',
  'op.stepStatus.pending': '等待中',
  'op.stepStatus.running': '處理中',
  'op.stepStatus.succeeded': '已完成',
  'op.stepStatus.failed': '未完成',
  'op.stepStatus.not_required': '不需要',
  'op.stepStatus.cancelled': '已取消',
  'op.member.pending': '已收到您的要求，正在處理中。',
  'op.member.succeeded': '已完成，變更已生效。',
  'op.member.partiallySucceeded': '部分完成：有些步驟尚未完成。',
  'op.member.superseded': '這項要求已由較新的要求取代。',
  'op.member.failed':
    '無法完成這項變更。請再試一次；若仍無法完成，請附上下方參考編號聯繫客服。',
  'op.member.receipt': '這是您先前要求的紀錄，不代表變更已生效。',
  'op.member.routeWithdrawnDeviceUnconfirmed':
    '此裝置已從網路移除，但有一台出口伺服器尚未確認。該伺服器最遲會在目前授權到期時停止為此裝置提供服務。',
  'op.member.referenceLabel': '參考編號',
  'op.member.stepsLabel': '處理進度',
  'op.member.step.netbird': '網路存取設定',
  'op.member.step.nodes': '出口伺服器',
  'op.member.step.service': '服務設定',
  'op.member.step.other': '其他處理步驟',

  'conflict.dialog.title': '偵測到資源版本衝突 (HTTP 412 Precondition Failed)',
  'conflict.dialog.description':
    '此資源在您編輯期間已被其他管理員或背景同步更新。為防止靜默覆寫他人設定，系統已拒絕本次儲存。請重新載入最新狀態後再重新檢視修改。',
  'conflict.dialog.currentVersion':
    '伺服器目前資源版本 (current_resource_version)：{version}',
  'conflict.dialog.reloadBtn': '重新載入最新資源（不覆寫）',

  // Admin Overview (§18.1)
  'admin.overview.title': '系統營運總覽',
  'admin.overview.subtitle':
    '分別呈現出口可用性、控制連線、隔離安全、更新狀態與會員資格；不以單一綠點代表所有功能正常。',
  'admin.overview.asOf': '最近節點回報 (UTC)：{asOf}',
  'admin.overview.asOfNone': '尚無節點回報',
  'admin.overview.card.availableExits': '可提供服務出口數',
  'admin.overview.card.availableExitsDesc':
    '通過身分、上架意圖、配置、隔離安全與支援版本檢查',
  'admin.overview.card.controlStatus': '節點控制連線觀測',
  'admin.overview.card.controlBreakdown':
    '在線 {online} ／ 延遲 {stale} ／ 離線 {offline}',
  'admin.overview.card.safetyFailed': '隔離或安全基線異常節點',
  'admin.overview.card.safetyFailedDesc': '隔離檢查結果為失敗或已過期的節點',
  'admin.overview.card.enrollmentsPending': '待處理註冊或配置失敗',
  'admin.overview.card.enrollmentsPendingDesc': '尚在註冊或本機配置異常的設備',
  'admin.overview.card.updateAttention': '需留意的節點更新結果',
  'admin.overview.card.updateAttentionDesc':
    '更新失敗、已回復 (rolled_back) 或等待離線補更新',
  'admin.overview.card.members': '有效會員數',
  'admin.overview.card.membersBreakdown':
    '有效 {active}（調速中 {throttled}）／ 停權或到期 {inactive}',
  'admin.overview.link.goNodes': '前往節點列表',
  'admin.overview.link.goUpdates': '前往發行與更新',
  'admin.overview.link.goMembers': '前往會員管理',

  // Admin Nodes List (§5, §18.1)
  'admin.nodes.title': '節點列表 (Nodes)',
  'admin.nodes.subtitle':
    '所有來源（預裝盒子、雲端 VM、既有 Ubuntu 主機）皆使用相同資料模型與管理方式。',
  'admin.nodes.addBtn': '新增節點啟用碼',
  'admin.nodes.fleetUpdateBtn': '前往一次更新全部節點',
  'admin.nodes.filter.search': '搜尋名稱或地區',
  'admin.nodes.filter.publication': '發布意圖 (Desired)',
  'admin.nodes.filter.control': '控制連線狀態',
  'admin.nodes.filter.all': '全部',
  'admin.nodes.col.node': '節點名稱 ／ 地區 ／ 架構',
  'admin.nodes.col.publication': '發布意圖 vs 實際觀測',
  'admin.nodes.col.controlOnline': '1. 控制在線',
  'admin.nodes.col.dataAvailable': '2. 資料路徑可用',
  'admin.nodes.col.policyValid': '3. 政策與隔離有效',
  'admin.nodes.col.updateComplete': '4. 更新狀態與版本',
  'admin.nodes.col.summary': '服務狀態摘要',
  'admin.nodes.col.actions': '操作',
  'admin.nodes.viewDetail': '檢視與管理',

  'node.summary.online_serving': '在線，正常提供出口服務',
  'node.summary.online_safety_failed_not_serving': '在線，隔離檢查失敗，未提供服務',
  'node.summary.online_safety_expired_not_serviceable':
    '在線，隔離檢查已過期，服務條件未符合',
  'node.summary.online_disabled_not_serving': '在線，管理員已停用出口，未提供服務',
  'node.summary.ready_unpublished_not_serving': '已就緒，尚未上架，未提供服務',
  'node.summary.online_unpublished_not_ready_not_serving':
    '在線，本機配置未就緒，尚未上架，未提供服務',
  'node.summary.online_published_not_serviceable': '在線，已上架，服務條件未全部符合',
  'node.summary.offline_route_withdrawn_unconfirmed':
    '中央已撤銷路由；設備撤權尚未確認／受租約限制',
  'node.summary.offline_unconfirmed': '離線，目前服務狀態未能確認',
  'node.summary.stale_unconfirmed': '回報延遲，目前服務狀態未能確認',
  'node.summary.rolled_back_serving': '在線，上次更新已回復至最後良好版本 (last_good)',
  'node.summary.revoked_not_serving': '裝置身分已永久撤銷，停止服務',
  'node.summary.enrolling_not_serving': '註冊中，未提供服務',

  // Admin Node Detail (§18.1, §18.3)
  'admin.nodeDetail.back': '← 返回節點列表',
  'admin.nodeDetail.title': '節點詳細資訊：{name}',
  'admin.nodeDetail.meta':
    'Node ID: {nodeId} ｜ Incarnation: {incarnationId} ｜ ETag: {etag}',
  'admin.nodeDetail.desiredVsObserved.title':
    '期望狀態 (Desired) 與實際觀測狀態 (Observed) 對照',
  'admin.nodeDetail.field.setting': '設定項目',
  'admin.nodeDetail.field.desired': '中央期望狀態 (Desired)',
  'admin.nodeDetail.field.observed': '節點與路由實際觀測 (Observed)',
  'admin.nodeDetail.field.publication': '出口發布狀態',
  'admin.nodeDetail.field.configGen': '設定版本 (config_generation)',
  'admin.nodeDetail.field.release': '程式發行版本 (Release)',
  'admin.nodeDetail.field.memberGroups': '可用會員群組',
  'admin.nodeDetail.field.capacity': '節點總頻寬上限 (上／下行)',
  'admin.nodeDetail.field.safetyAndIp': 'Internet-only 隔離檢查 ／ 觀測出口 IP',
  'admin.nodeDetail.lastAckAt': '最後成功套用時間：{time}',
  'admin.nodeDetail.pubActions.title': '上架、停用與撤銷身分操作',
  'admin.nodeDetail.pubActions.publishBtn': '上架出口 (Publish)',
  'admin.nodeDetail.pubActions.disableBtn': '停用出口轉送 (Disable / Unpublish)',
  'admin.nodeDetail.pubActions.revokeSectionTitle':
    '永久撤銷機器身分 (Revoke Node Identity)',
  'admin.nodeDetail.pubActions.revokeDistinctNote':
    '注意：撤銷機器身分不同於暫停上架。撤銷會立即使 Agent mTLS 憑證、NetBird Peer 與路由全部失效；重新加入必須建立新的單次啟用碼。歷史用量帳本與稽核紀錄仍會保留。',
  'admin.nodeDetail.pubActions.revokeBtn': '永久撤銷機器身分',
  'admin.nodeDetail.editForm.title': '修改節點分類與容量設定 (需要 If-Match ETag)',
  'admin.nodeDetail.editForm.name': '顯示名稱',
  'admin.nodeDetail.editForm.region': '地區標示',
  'admin.nodeDetail.editForm.groups': '允許會員群組 (逗號分隔)',
  'admin.nodeDetail.editForm.upBps': '上行容量上限 (bps 十進位字串)',
  'admin.nodeDetail.editForm.downBps': '下行容量上限 (bps 十進位字串)',
  'admin.nodeDetail.editForm.notes': '來源與維運備註 (不影響權限)',
  'admin.nodeDetail.editForm.saveBtn': '儲存節點設定',
  'admin.nodeDetail.editForm.simulateConflictBtn': '模擬他人同時修改衝突 (觸發 412)',
  'admin.nodeDetail.errors.title': '最近錯誤與操作紀錄（點擊展開技術細節）',
  'admin.nodeDetail.errors.empty': '目前無異常紀錄',
  'admin.nodeDetail.history.title': '節點更新歷史 (Update History)',

  // Admin Add Node / Enrollment (§18.2)
  'admin.enrollment.title': '新增節點與單次啟用碼',
  'admin.enrollment.subtitle':
    '有效啟用碼代表加入已獲授權，設備自動完成配置與隔離檢查後即可由管理員上架，無需第二次人工入網核准。',
  'admin.enrollment.form.name': '預填節點名稱（可選）',
  'admin.enrollment.form.region': '預填地區（可選）',
  'admin.enrollment.form.groups': '預填會員群組（逗號分隔）',
  'admin.enrollment.form.expiresHours':
    '啟用碼有效時數（小時，建議預設：預裝出貨 168 小時 / 7 天）',
  'admin.enrollment.form.notes': '備註（例如：預裝盒子／OCI VM，不參與權限判斷）',
  'admin.enrollment.form.submitBtn': '產生單次節點啟用碼',
  'admin.enrollment.oneTime.bannerTitle':
    '單次啟用碼已建立（僅顯示這一次，離開本畫面後無法再次讀取明文）',
  'admin.enrollment.oneTime.securityNote':
    '中央資料庫僅保存雜湊值，且回應標示 Cache-Control: no-store。此啟用碼不會寫入瀏覽器儲存空間、網址參數或日誌。請立即安全複製並寫入單台設備設定，切勿直接貼入會留存於 shell history 的明文命令列。',
  'admin.enrollment.oneTime.copyBtn': '安全複製啟用碼',
  'admin.enrollment.oneTime.copied': '已複製至剪貼簿',
  'admin.enrollment.oneTime.viewStatusBtn':
    '模擬離開並重新進入啟用碼狀態頁（驗證明文不再顯示）',
  'admin.enrollment.detail.title': '啟用碼狀態查詢',
  'admin.enrollment.detail.secretGone':
    '原始啟用碼明文僅在建立當下顯示一次，目前無法讀回（secret_available: false）。若遺失請撤銷此啟用碼並重新建立。',
  'admin.enrollment.detail.stateLabel': '目前狀態：{state}',
  'admin.enrollment.detail.revokeBtn': '撤銷未使用的啟用碼',

  // Admin Fleet Update (§13.12)
  'admin.updates.title': '發行版本與全部節點更新',
  'admin.updates.subtitle':
    '選擇一個已核准且簽章完整的 Release，按一次「全部更新」即納入當下所有未撤銷／未退役節點。目標版本與最低允許服務版本 (minimum_serving_version) 分開管理。',
  'admin.updates.currentFleetDefault':
    '目前全域預設目標版本 (fleet_default_release_id)：{releaseId}',
  'admin.updates.minServingVersion':
    '最低允許服務版本 (minimum_serving_version)：{version}',
  'admin.updates.selectReleaseLabel': '選擇目標發行版本 (Target Release)',
  'admin.updates.restartRequiredYes':
    '需要重啟資料面服務 (requires_service_restart: true) — 切換期間會短暫暫停轉送',
  'admin.updates.restartRequiredNo':
    '不需重啟資料面服務 (requires_service_restart: false)',
  'admin.updates.runAllBtn': '一次更新全部節點 (scope=all_nodes)',
  'admin.updates.acceptedBanner':
    '已受理：批次工作已建立，正在追蹤各節點進度（HTTP 202 不代表更新已完成）',
  'admin.updates.batchTitle': '更新批次進度：{batchId}',
  'admin.updates.batchStateLabel': '批次整體狀態：{state}',
  'admin.updates.targetCountLabel': '不可變快照目標總數 (target_count)：{count}',
  'admin.updates.bucketSumCheck': '互斥狀態桶加總：{sum} / {targetCount}',
  'admin.updates.verifiedSuccessLabel':
    '已驗證成功數 (succeeded + already_current)：{count}（注意：rolled_back、superseded、cancelled 絕不計入成功）',
  'admin.updates.retryFailedBtn': '重試失敗目標 (Retry Failed)',
  'admin.updates.col.node': '節點 ／ 地區 ／ 架構',
  'admin.updates.col.pubIntent': '發布意圖 (更新不改變意圖)',
  'admin.updates.col.versions': '目前版本 → 目標版本 (Last Good)',
  'admin.updates.col.bucket': '互斥進度桶 (Bucket)',
  'admin.updates.col.policyEvidence': '套用政策證據 (policy_generation / policy_refs)',
  'admin.updates.col.error': '錯誤碼 ／ 最後回報時間',
  'admin.updates.col.actions': '詳情',
  'admin.updates.evidenceNotReported': '尚未回報 (not yet reported)',
  'admin.updates.inspectTargetBtn': '檢視目標詳情',
  'admin.updates.targetDetailTitle': '更新批次目標節點詳情與政策證據：{hostname}',
  'admin.updates.targetDetailPolicyGenLabel':
    '候選版本已確認政策世代 (policy_generation)',
  'admin.updates.targetDetailPolicyRefsLabel': '候選版本已確認政策參照 (policy_refs)',
  'admin.nodeDetail.updateEvidenceTitle': '節點更新批次目標與政策證據',

  // Admin Members (§9.2, §18.1)
  'admin.members.title': '會員列表與資格管理',
  'admin.members.subtitle':
    '顯示有效服務資格 (Entitlement)、已付期間、人工授權 (Grant)、裝置名額與跨節點月用量十進位彙總。',
  'admin.members.filter.state': '篩選資格狀態',
  'admin.members.col.member': '會員 ／ 信箱',
  'admin.members.col.entitlement': '資格狀態 (Entitlement)',
  'admin.members.col.planAndEnd': '方案 ／ 有效服務截止 (effective_service_end)',
  'admin.members.col.devices': '已授權裝置數',
  'admin.members.col.usage': '本月累計用量 (十進位 GB / GiB)',
  'admin.members.col.fupTier': '公平使用級距 (FUP)',
  'admin.members.col.payment': '付款與最後對帳狀態',
  'admin.members.col.actions': '操作',
  'admin.members.manageBtn': '管理會員',

  'admin.memberDetail.back': '← 返回會員列表',
  'admin.memberDetail.title': '會員詳細管理：{name}',
  'admin.memberDetail.entitlementBox': '資格與期限分解',
  'admin.memberDetail.paidThrough': '帳務已付截止 (paid_through)：{time}',
  'admin.memberDetail.effectiveEnd': '有效服務截止 (effective_service_end)：{time}',
  'admin.memberDetail.reconciledAt': '最後供應商對帳時間：{time}',
  'admin.memberDetail.suspendSection': '人工停權與恢復 (優先於付款成功)',
  'admin.memberDetail.suspendReasonLabel': '停權原因說明',
  'admin.memberDetail.suspendBtn': '立即人工停權 (Suspend Member)',
  'admin.memberDetail.resumeBtn': '解除人工停權 (Resume Member)',
  'admin.memberDetail.grantSection': '新增有限期人工授權',
  'admin.memberDetail.grantValidUntil': '授權截止時間 (UTC RFC 3339，必填且禁止無限期)',
  'admin.memberDetail.grantReason': '授權理由（必填，例如：移轉並行期或補償）',
  'admin.memberDetail.grantSubmitBtn': '建立有限期授權',
  'admin.memberDetail.devicesSection': '會員已登錄裝置與撤銷',
  'admin.memberDetail.revokeDeviceBtn': '撤銷此裝置',

  // Admin FUP & Plans (§11.1, §18.1)
  'admin.fup.title': '方案與公平使用政策草稿編輯器',
  'admin.fup.testOnlyBanner':
    'TEST ONLY（待決策）：以下所有流量門檻、速率上限與價格參照均為測試佔位值，非正式營運承諾。',
  'admin.fup.modeLabel': '政策執行模式 (mode)',
  'admin.fup.mode.shadow': 'Shadow Mode（僅計算預期級距與影響摘要，資料面維持原速）',
  'admin.fup.mode.enforce': 'Enforce Mode（實際下發節點 HTB + fq_codel 雙向限速）',
  'admin.fup.effectiveAtLabel': '生效時間 (effective_at, UTC RFC 3339)',
  'admin.fup.minRateLabel': '最低可用保證速率下限 (minimum_rate_bps，十進位字串)',
  'admin.fup.reasonLabel': '修訂理由',
  'admin.fup.tiersTitle': '級距定義（必須由 0 開始、門檻嚴格遞增、上下行齊備且非負）',
  'admin.fup.addTierBtn': '+ 新增級距',
  'admin.fup.removeTierBtn': '移除',
  'admin.fup.validateAndPublishBtn': '驗證並發布新政策 Revision',
  'admin.fup.validationPassed':
    '草稿驗證通過：門檻嚴格遞增、上下行速率有效且無級距空檔。',
  'fup.validation.emptyTiers': '至少必須定義一個級距（Tier 0）。',
  'fup.validation.missingZeroStart':
    'Tier 0 的起始門檻 (threshold_bytes) 必須為 "0"，不得留有未定義空檔。',
  'fup.validation.invalidThreshold': '門檻必須為合法的非負整數十進位字串。',
  'fup.validation.nonIncreasingThreshold':
    '各級距的 threshold_bytes 必須嚴格遞增（T_i > T_{i-1}）。',
  'fup.validation.missingDirectionRate':
    '每個級距都必須同時填寫下行 (down_bps) 與上行 (up_bps) 速率。',
  'fup.validation.invalidRateDecimal': '上／下行速率必須為合法的非負十進位整數字串。',
  'fup.validation.rateBelowMinimum':
    '上／下行速率不得低於最低可用速率 (minimum_rate_bps)。',
  'fup.validation.invalidMinimumRate': '最低可用速率必須為大於 0 的十進位整數字串。',
  'fup.validation.invalidPriority': '排程優先序 (priority) 必須為 1 至 10 的整數。',
  'fup.validation.emptyTierName': '每個級距都必須提供中英文顯示名稱。',
  'fup.validation.invalidEffectiveAt': '生效時間必須為 UTC RFC 3339 格式（以 Z 結尾）。',

  // Admin DNS Policy (§12.4, §12.5)
  'admin.dns.title': '網站與 DNS 防護政策',
  'admin.dns.subtitle':
    '管理網域級強制封鎖、允許清單與威脅情報來源。任何 DNS 允許規則均不得解除固定 Internet-only 內網隔離基線。',
  'admin.dns.resolversTitle': '受控 DNS 解析器套用狀態',
  'admin.dns.publishBtn': '編譯並發布政策 Bundle (202)',
  'admin.dns.rollbackBtn': '回復至上一良好版本 (last_good)',
  'admin.dns.addRuleTitle': '新增網域規則（自動 IDNA 正規化、轉小寫、移除尾端 dot）',
  'admin.dns.domainInput': '網域名稱（禁止輸入 http://、路徑 /path、埠號或萬用字元 *）',
  'admin.dns.actionInput': '動作',
  'admin.dns.action.block': '強制封鎖 (Priority 1: Admin Block)',
  'admin.dns.action.allow': '明確允許 (Priority 2: Admin Allow，解除分類名單誤擋)',
  'admin.dns.includeSubdomains':
    '涵蓋所有子網域 (include_subdomains，按完整 label 邊界匹配)',
  'admin.dns.reasonInput': '規則原因',
  'admin.dns.addRuleSubmit': '新增規則至草稿',
  'admin.dns.previewTitle': '規則匹配與優先序預覽工具',
  'admin.dns.previewInput':
    '輸入測試查詢網域（例如 sub.tracker.example.com 或 nottracker.example.com）',
  'admin.dns.previewOutcome.blocked_admin':
    '結果：阻擋 (NXDOMAIN) — 命中優先序 1：管理員強制封鎖',
  'admin.dns.previewOutcome.allowed_admin':
    '結果：放行解析 — 命中優先序 2：管理員明確允許',
  'admin.dns.previewOutcome.blocked_threat_feed':
    '結果：阻擋 (NXDOMAIN) — 命中優先序 3：安全與惡意網域名單',
  'admin.dns.previewOutcome.resolved_normal':
    '結果：一般解析 — 優先序 4：轉送安全上游解析器',
  'admin.dns.previewIsolationWarning':
    '最高優先序提醒：若解析結果指向 RFC1918、宿主內網或雲端 metadata 位址，仍會被節點 IP 層 Internet-only 防火牆強制阻擋。',
  'dns.error.EMPTY_DOMAIN': '請輸入網域名稱。',
  'dns.error.URL_OR_PATH_NOT_ALLOWED':
    '僅接受純網域名稱，不接受 URL scheme (https://)、埠號 (:443)、路徑 (/path) 或查詢參數。',
  'dns.error.WILDCARD_NOT_ALLOWED':
    '不接受萬用字元 (*)，請使用 include_subdomains 勾選框控制子網域匹配。',
  'dns.error.INVALID_LABEL':
    '網域 label 格式無效，必須為包含至少兩個有效 DNS label 的名稱。',

  // Admin Audit (§14.2, §18.1)
  'admin.audit.title': '操作與安全稽核紀錄',
  'admin.audit.subtitle':
    '唯讀、已去敏的設定與權限變更歷史（append-only）。不提供任何刪除歷史紀錄的按鈕。',
  'admin.audit.filter.resource': '資源類型篩選',
  'admin.audit.filter.search': '搜尋 Request ID / 操作者 / 動作',
  'admin.audit.col.time': '發生時間 (UTC)',
  'admin.audit.col.actor': '操作者 ／ 角色',
  'admin.audit.col.action': '動作 ／ 資源',
  'admin.audit.col.trace': 'Request ID ／ Operation ID',
  'admin.audit.col.result': '結果與去敏前後差異',

  // Member Portal (§18.4)
  'common.none': '無',
  'member.service.loading': '正在載入服務狀態…',
  'member.service.normalSpeed': '正常速度',
  'member.devices.authorizedCount': '已授權裝置：{used} 台',
  'member.service.state.pending_payment': '待付款',
  'member.service.state.confirming': '開通中',
  'member.service.state.active': '有效',
  'member.service.state.cancel_at_period_end': '有效（期末取消）',
  'member.service.state.grace': '寬限期',
  'member.service.state.past_due': '付款逾期',
  'member.service.state.expired': '到期',
  'member.service.state.suspended': '停權',
  'member.service.state.closed': '帳號已關閉',
  'member.service.state.unknown': '狀態待確認',
  'member.service.usable': '目前服務資格允許使用出口。',
  'member.service.unusable': '目前服務資格不允許使用出口。',
  'member.service.reason.pending_payment': '尚未確認付款，服務尚未開通。',
  'member.service.reason.active': '您的服務資格有效。',
  'member.service.reason.cancel_at_period_end':
    '已設定期末取消，服務可繼續使用至 {end}。',
  'member.service.reason.grace':
    '續費待確認，寬限期限為 {graceUntil}；有效服務期限至 {end}。',
  'member.service.reason.past_due': '付款已逾期，目前無法使用服務。',
  'member.service.reason.expiredWithoutDates': '目前無有效的服務資格，無法使用出口。',
  'member.service.reason.cancel_at_period_endWithoutDates':
    '已設定期末取消，目前服務資格仍有效。',
  'member.service.reason.graceWithoutDates': '續費待確認，目前仍可在寬限期內使用服務。',
  'member.service.reason.expired': '服務期間已於 {end} 結束，無法再使用出口。',
  'member.service.reason.suspended': '管理員已暫停您的服務；付款或續費不會解除停權。',
  'member.service.reason.closed': '您的帳號已關閉，無法使用服務。',
  'member.service.reason.unknown': '目前無法確認服務資格，請重新載入或聯絡客服。',
  'member.service.nextUnavailable': '目前無法顯示下一步，請重新載入頁面或聯絡客服。',
  'member.service.nextLabel': '下一步',
  'member.service.next.complete_payment': '前往付款與訂閱頁面完成付款。',
  'member.service.next.wait_for_payment_confirmation':
    '等待付款確認；確認前無法使用出口。',
  'member.service.next.install_app': '前往開始使用頁面安裝 App。',
  'member.service.next.register_device': '前往我的裝置頁面查看裝置授權。',
  'member.service.next.free_device_slot': '前往我的裝置頁面釋出裝置名額。',
  'member.service.next.renew_subscription': '前往付款與訂閱頁面續訂服務。',
  'member.service.next.contact_support': '請聯絡客服。',
  'member.service.title': '我的服務',
  'member.service.stateLabel': '目前服務狀態',
  'member.service.reasonLabel': '狀態說明與原因',
  'member.service.planLabel': '目前方案',
  'member.service.effectiveEndLabel': '服務到期日',
  'member.service.paidThroughLabel': '已付費至',
  'member.service.nextResetLabel': '下一次公平使用重置時間',
  'member.service.fupThrottledWithoutDate': '本期大量使用，速度已依公平使用政策調整。',
  'member.service.fupThrottledBanner':
    '本期大量使用，速度已依公平使用政策調整；下次重置為 {resetAt}',
  'member.service.fupOverrideBanner':
    '您的速度已由管理員暫時調整；將於 {resetAt} 重新計算。',
  'member.service.fupOverrideWithoutDate': '您的速度已由管理員暫時調整。',
  'member.service.fupAdjustedBanner': '您的速度目前已調整；將於 {resetAt} 重新計算。',
  'member.service.fupAdjustedWithoutDate': '您的速度目前已調整。',
  'member.service.fupApplying': '速度設定正在套用到出口節點，部分節點可能尚未生效。',
  'member.service.fupOverrideLabel': '管理員暫時調整',
  'member.service.fupAdjustedLabel': '速度已調整',

  'member.gettingStarted.title': '開始使用與安裝指引',
  'member.gettingStarted.subtitle':
    '本服務使用官方 NetBird 應用程式，搭配本服務的伺服器網址與您的帳號登入，無需手動複製任何金鑰。',
  'member.gettingStarted.mgmtUrlLabel': '伺服器網址 (Management URL)',
  'member.gettingStarted.copyUrlBtn': '複製伺服器網址',
  'member.gettingStarted.osSelectLabel': '選擇您的作業系統平台',
  'member.gettingStarted.step1': '1. 下載並安裝該平台的官方 NetBird 客戶端程式。',
  'member.gettingStarted.step2':
    '2. 打開應用程式設定，將「Management URL」改為上方的伺服器網址。',
  'member.gettingStarted.step3':
    '3. 點選 SSO 登入，使用與本入口網站相同的帳號完成驗證與裝置授權。',
  'member.gettingStarted.step4':
    '4. 在應用程式的出口選單中，手動選擇您要使用的地區出口節點。',
  'member.gettingStarted.killSwitchWarningTitle':
    '重要限制說明：無完整 Always-on／Kill Switch 保護',
  'member.gettingStarted.killSwitchWarningBody':
    '官方 NetBird 客戶端目前不提供完整的系統級 always-on／kill-switch 模式。本平台的伺服器端隔離僅保護經過 VPN 隧道的流量；若 VPN 隧道斷線或切換網路，您的裝置可能會直接使用原本的本地 ISP 或 Wi-Fi 網路連線。',
  'member.gettingStarted.androidPrivateDnsWarning':
    'Android 特別注意事項：Android 的「私人 DNS (Private DNS)」功能會略過 VPN 的 DNS 設定。請到 Android「設定 → 網路和網際網路 → 私人 DNS」將其設為「關閉」，網站防護才會生效。',
  'member.gettingStarted.loading': '正在載入安裝說明…',

  'member.exits.title': '可用出口節點',
  'member.exits.manualSelectionNotice':
    '重要提示：出口必須在您裝置上的 NetBird 應用程式內手動選擇。本頁面只顯示您的方案可使用的出口與目前狀態，無法從網頁替您的應用程式切換出口；清單順序也不代表速度快慢。',
  'member.exits.col.name': '出口名稱',
  'member.exits.col.region': '地區',
  'member.exits.col.status': '目前可用狀態',
  'member.exits.col.notes': '連線與使用說明',
  'member.exits.availability.available': '可使用',
  'member.exits.availability.temporarily_unavailable': '暫時無法使用',

  'member.devices.title': '我的裝置',
  'member.devices.quotaSummary': '已授權裝置名額使用量：{used} / {limit} 台',
  'member.devices.quotaHelp':
    '若已達方案裝置上限，您可在此撤銷不再使用或遺失的舊裝置，待撤銷完成後即可登錄新裝置。您只能管理及撤銷自己的裝置。',
  'member.devices.col.name': '裝置名稱 ／ 平台',
  'member.devices.col.overlayIp': '裝置識別碼 (Device ID)',
  'member.devices.col.status': '授權狀態',
  'member.devices.col.lastSeen': '最近活動 ／ 授權時間',
  'member.devices.col.action': '操作',
  'member.devices.revokeBtn': '撤銷此裝置',
  'member.devices.state.pending': '等待授權',
  'member.devices.state.authorized': '已授權',
  'member.devices.state.rejected_over_limit': '超過裝置上限',
  'member.devices.state.revoked': '已撤銷',
  'member.devices.lastSeenAt': '最近活動：{time}',
  'member.devices.authorizedAt': '授權時間：{time}',
  'member.devices.loading': '正在載入裝置…',

  'member.usage.title': '用量與速度',
  'member.usage.honestyBanner':
    '用量說明：此畫面顯示目前已記錄的 VPN 用量，並非即時的流量儀表。出口伺服器回報用量後才會更新，因此可能稍有延遲。',
  'member.usage.asOfLabel': '資料更新時間：{asOf}',
  'member.usage.periodLabel': '計量期間 (UTC 自然月)：{period}',
  'member.usage.totalLabel': '本期累計總用量 (上行 + 下行)',
  'member.usage.uploadLabel': '本期上行用量',
  'member.usage.downloadLabel': '本期下行用量',
  'member.usage.speedStatusLabel': '目前速度狀態與公平使用級距',
  'member.usage.rateCapsLabel': '目前同一出口合計速率上限：下行 {down} ／ 上行 {up}',
  'member.usage.nextResetLabel': '下次重置時間：{resetAt}',
  'member.usage.gapWarningTitle': '用量資料提醒（{quality}）',
  'member.usage.gapWarningBody':
    '本期間的紀錄不完整或含部分估算：{note} 系統只計入已確認的用量，不會以虛構數字填補缺口。',
  'member.usage.quality.gap': '不完整',
  'member.usage.quality.estimated': '含估算',
  'member.usage.quality.reconciling': '核對中',
  'member.usage.quality.ok': '完整',
  'member.usage.loading': '正在載入用量…',
  'member.usage.daily.title': '每日明細（UTC，共 {count} 天）',
  'member.usage.daily.date': '日期 (UTC)',
  'member.usage.daily.upload': '上行',
  'member.usage.daily.download': '下行',
  'member.usage.daily.total': '合計',
  'member.usage.daily.quality': '資料狀態',

  'member.billing.title': '付款與訂閱',
  'member.billing.noCardNotice':
    '安全承諾：本平台絕不在自家網頁收集信用卡號或付款資料。付款與訂閱管理都在支付供應商的安全頁面上進行。',
  'member.billing.checkoutBtn': '前往支付供應商頁面付款',
  'member.billing.portalBtn': '前往支付供應商管理帳單',
  'member.billing.redirectReady': '支付供應商頁面已就緒：',
  'member.billing.returnPendingBadge': '確認中',
  'member.billing.returnPendingBody':
    '您已從支付供應商頁面返回，付款目前「確認中」。服務會在支付供應商向我們確認付款後開通，而不是在瀏覽器返回本頁時開通，因此可能需要稍候片刻。',
  'member.billing.loading': '正在載入付款狀態…',

  'member.dns.title': '網站防護說明',
  'member.dns.scopeTitle': '防護範圍：只阻擋已知風險網域',
  'member.dns.scopeBody':
    '本服務透過受控 DNS 解析器比對惡意、釣魚與自訂封鎖網域名單，於名稱解析階段阻擋已知風險網域。本服務不進行 TLS 中間人解密 (MITM)，不會掃描 HTTPS 加密連線內的網頁內容、下載檔案或完整網址路徑 (/path)。',
  'member.dns.limitationsTitle': '防護不生效的情況：私人 DNS 與加密 DNS',
  'member.dns.limitationsBody':
    '若您的手機開啟 Android「私人 DNS (Private DNS)」，或瀏覽器／應用程式自行使用加密 DNS (DoH / DoT) 或直接連線 IP 位址，查詢就不會經過本服務的 DNS 伺服器，網站防護也不會生效。此外，規則更新後，作業系統與瀏覽器的既有快取或連線可能要等快取到期或重新啟動應用程式後才會套用新規則。',
  'member.dns.falsePositiveTitle': '誤擋回報與協助',
  'member.dns.falsePositiveBody':
    '若您發現正常網站遭誤擋，請記下完整網域名稱（不需提供完整瀏覽網址路徑）並聯繫管理團隊（support@example.com）進行允許清單審核。',

  // Wave 3 Live Control Plane Additions
  'member.service.closedBanner':
    '您的帳號已關閉。所有裝置授權都已撤銷，帳務紀錄依保存政策保留。',
  'admin.nodeDetail.pubActions.unpublishBtn': '設為未上架 (Unpublish)',
  'admin.nodeDetail.retireSectionTitle': '退役並移除節點服務 (Retire Node, DELETE)',
  'admin.nodeDetail.retireNote':
    '退役會撤銷憑證、移除路由並將節點標記為 retired；已在進行中的更新批次目標會轉為 cancelled。',
  'admin.nodeDetail.retireReasonLabel': '退役原因說明',
  'admin.nodeDetail.retireBtn': '執行節點退役 (Retire Node)',
  'admin.nodeDetail.editForm.clearCapacity': '清除節點容量上限 (clear_capacity)',
  'admin.enrollment.form.delivery': '交付模式 (delivery)',
  'admin.enrollment.form.deliveryInstaller':
    '一鍵安裝腳本 (installer — 預設 15 分鐘有效)',
  'admin.enrollment.form.deliveryPreinstalled':
    '預裝設備出貨 (preinstalled — 預設 7 天有效)',
  'admin.enrollment.form.reinstallNodeId':
    '重裝既有節點 ID（選填 node_id，保留邏輯節點並換發新 Incarnation）',
  'admin.updates.registerReleaseTitle': '登錄已簽章發行版本',
  'admin.updates.registerReleaseBtn': '登錄新發行版本',
  'admin.updates.needsAttentionBadge': '需人工留意 (needs_attention)',
  'admin.updates.unconfirmedBadge': '逾時未確認 (unconfirmed)',
  'admin.updates.noBatchSelected':
    '目前尚無進行中或已選取的更新批次。請於上方選擇目標版本並按「一次更新全部節點」建立批次。',
  'admin.memberDetail.patchSection':
    '修改會員裝置上限覆寫與備註 (PATCH /admin/members/{id}, If-Match)',
  'admin.memberDetail.deviceLimitOverrideLabel':
    '單一會員裝置上限覆寫 (device_limit_override，1–20)',
  'admin.memberDetail.clearDeviceLimitOverride': '清除裝置上限覆寫（回復方案預設值）',
  'admin.memberDetail.notesLabel': '管理員內部備註 (notes)',
  'admin.memberDetail.savePatchBtn': '儲存會員設定 (If-Match)',
  'admin.fup.overridesTitle': '單一會員臨時公平使用例外覆寫',
  'admin.fup.addOverrideBtn': '+ 新增臨時例外覆寫',
  'admin.fup.planSectionTitle': '建立方案修訂（僅供測試）',
  'admin.fup.createPlanBtn': '建立方案修訂',
  'admin.policies.listTitle': '已登錄政策修訂列表與啟用管理 (Policy Revisions)',
  'admin.policies.activateBtn': '預覽差異並啟用 (Activate with Diff)',
  'admin.policies.confirmDialogTitle':
    '確認啟用政策修訂與變更差異對照 (Confirm Policy Activation & Diff)',
  'admin.policies.confirmActivateBtn': '確認送出啟用 (Send If-Match & Activate)',
  'admin.policies.cancelActivateBtn': '取消',
  'admin.dns.otherSchemasTitle': '建立 DNS 設定檔、威脅情報名單或發行支援修訂',
  'common.pagination.prev': '← 上一頁',
  'common.pagination.next': '下一頁 →',
  'member.devices.addGuide':
    '如何新增裝置：請在新裝置安裝官方 NetBird 應用程式，並以本帳號登入。裝置授權完成後就會出現在這裡，可能需要稍候片刻。',
  'admin.nodeDetail.pubActions.retireBtn': '執行節點退役 (Retire Node)',
  'admin.memberDetail.deviceLimitLabel': '顯示名稱 (display_name)',
  'admin.memberDetail.clearDeviceLimit': '會員群組 (member_group_ids，逗號分隔)',
  'admin.fup.overrideMemberId': '會員 ID (member_id)',
  'admin.fup.overrideValidUntil': '有效截止時間 (valid_until, UTC)',
  'admin.policies.schemaSelectLabel': '選擇政策 Schema 類型',
  'admin.policies.createRevisionTitle': '建立政策修訂 (Create Policy Revision)',
  'admin.updates.manifestUrlLabel': 'Manifest URL (受信任儲存庫位址)',
  'admin.updates.manifestJsonLabel': 'Signed Manifest Envelope JSON',

  // Follow-up 7: Member Groups Admin (D-057), Node Checks & Threat Feed Status (D-058)
  'admin.groups.title': '會員與出口群組管理',
  'admin.groups.subtitle':
    '管理控制面邏輯會員／出口群組 (MemberGroup) 及其綁定出口數量。會員端介面絕不顯示內部群組 ID。',
  'admin.groups.col.code': '群組代碼 (code)',
  'admin.groups.col.name': '顯示名稱 (name)',
  'admin.groups.col.groupId': '群組 ID (group_id)',
  'admin.groups.col.exitCount': '已綁定出口數 (exit_count)',
  'admin.groups.empty': '目前尚無群組紀錄',
  'admin.groups.createTitle': '建立新群組 (POST /api/v1/admin/groups)',
  'admin.groups.codeLabel': '群組代碼 (code，小寫英數字與連字號 2–64 字元)',
  'admin.groups.nameLabel': '群組名稱 (name，1–120 字元)',
  'admin.groups.createBtn': '建立群組',
  'admin.groups.conflictError':
    '群組代碼或名稱已存在 (409 STATE_CONFLICT)：請使用不重複的 code 與 name。',
  'admin.groups.validationCodeError':
    '群組代碼格式不符 (422 /code)：必須為 2–64 字元的小寫英數字與連字號。',
  'admin.groups.validationNameError':
    '群組名稱格式不符 (422 /name)：必須為 1–120 字元且不可空白。',

  'admin.nodeDetail.attachedGroups.title': '出口綁定群組',
  'admin.nodeDetail.attachedGroups.none': '尚未綁定任何群組',
  'admin.nodeDetail.attachedGroups.selectLabel':
    '選擇發布時一併替換的綁定群組 (PUT /publication group_ids，需 If-Match ETag)',
  'admin.nodeDetail.attachedGroups.simulateConflictBtn':
    '模擬他人同時修改出口發布／群組衝突 (觸發 PUT /publication 412)',

  'admin.nodeDetail.checks.title': '節點本機安全與健康檢查明細',
  'admin.nodeDetail.checks.col.name': '檢查項目 (name)',
  'admin.nodeDetail.checks.col.status': '狀態 (status)',
  'admin.nodeDetail.checks.col.errorCode': '錯誤碼 (error_code)',
  'admin.nodeDetail.checks.col.detail': '檢查診斷細節 (detail, ≤500 字元)',
  'admin.nodeDetail.checks.col.observedAt': '觀測時間 (observed_at)',
  'admin.nodeDetail.checks.empty': '目前尚無節點檢查回報',
  'admin.nodeDetail.servingRead.title': '保留的驗證結果',
  'admin.nodeDetail.servingRead.note': '此結果記錄該次檢查，不代表節點目前可轉送流量。',
  'admin.nodeDetail.servingRead.absent': '此伺服器尚未提供保留的驗證結果。',
  'admin.nodeDetail.servingRead.null': '這份節點回報沒有可用的驗證結果。',
  'admin.nodeDetail.servingRead.readAt': '讀取時間',
  'admin.nodeDetail.servingRead.source': '檢查時機',
  'admin.nodeDetail.servingRead.apply': '套用設定時',
  'admin.nodeDetail.servingRead.live': '執行期間檢查',
  'admin.nodeDetail.servingRead.generation': '受檢設定世代',
  'admin.nodeDetail.servingRead.result': '讀取當時的結果',
  'admin.nodeDetail.servingRead.verified': '通過驗證',
  'admin.nodeDetail.servingRead.rejected': '未通過驗證',
  'admin.nodeDetail.servingRead.diagnostic': '診斷內容',

  'admin.dns.threatFeedStatus.title': '外部威脅情報名單同步與最後良好版本狀態',
  'admin.dns.threatFeedStatus.bootstrapEmpty':
    '初始空白狀態（尚未完成首次抓取，bootstrap-empty / last_result=never）',
  'admin.dns.threatFeedStatus.lastGood':
    '正常運作：使用最新驗證通過之最後良好版本 (last_good / last_result=success)',
  'admin.dns.threatFeedStatus.failingRetainingLastGood':
    '重新整理失敗：持續保留並使用上一版已驗證之最後良好版本 (failing — retaining last_good)',
  'admin.dns.threatFeedStatus.failingNoLastGood':
    '重新整理失敗且尚無已驗證之最後良好版本可用 (failing — no last_good available)',
  'admin.dns.threatFeedStatus.col.feedCode': '名單定義 (code / name)',
  'admin.dns.threatFeedStatus.col.state': '同步狀態說明',
  'admin.dns.threatFeedStatus.col.approvedSha256':
    '核准 SHA-256 (approved_content_sha256)',
  'admin.dns.threatFeedStatus.col.lastGoodSha256':
    '最後良好 SHA-256 ／ 規則數 ／ 經過秒數 (last_good)',
  'admin.dns.threatFeedStatus.col.failures':
    '連續失敗次數 ／ 最近錯誤 (consecutive_failures / last_error)',
  'admin.dns.threatFeedStatus.col.schedule':
    '最近嘗試時間 ／ 下次排程更新 (last_attempt_at / next_due_at)',

  'admin.dns.threatFeedForm.updateIntervalLabel':
    '名單自動更新間隔秒數 (update_interval_seconds，預設 21600，允許範圍 300–604800)',
  'admin.dns.threatFeedForm.intervalOutOfRange':
    '更新間隔秒數 (update_interval_seconds) 超出合約範圍：必須介於 300 至 604800 秒之間。',
  'admin.dns.threatFeedForm.bypassClientCheckLabel':
    '略過前端範圍攔截以測試後端 422 欄位驗證 (Send raw value to server)',

  // Follow-up 8: Typed DNS Policy Evidence (D-056) & Rolled-Back Candidate Health (D-062)
  'admin.nodeDetail.dnsEvidence.title': '節點回報之 DNS 政策套用證據',
  'admin.nodeDetail.dnsEvidence.disclaimer':
    '注意：此處數值由節點回報，僅供維運對照，絕非中央驗證已套用之證明。',
  'admin.nodeDetail.dnsEvidence.notReported': '尚未回報 (not yet reported)',
  'admin.nodeDetail.dnsEvidence.documentId': '解析器文件 ID (document_id)',
  'admin.nodeDetail.dnsEvidence.contentSha256': '文件內容 SHA-256 (content_sha256)',
  'admin.nodeDetail.dnsEvidence.generation': 'DNS 政策世代 (generation)',
  'admin.nodeDetail.dnsEvidence.outcome': '套用結果 (outcome)',
  'admin.nodeDetail.dnsEvidence.appliedAt': '套用時間 (applied_at)',
  'admin.nodeDetail.dnsEvidence.errorCode': '錯誤碼 (error_code)',
  'admin.nodeDetail.dnsEvidence.feedsTitle': '節點回報之威脅名單摘要 (feeds)',
  'admin.nodeDetail.dnsEvidence.feedsEmpty': '無附掛威脅名單 (0 feeds)',

  'admin.updates.rollbackHealth.sectionTitle': '自動退回目標之版本健康檢查對照',
  'admin.updates.rollbackHealth.restoredTitle':
    '已復原版本健康檢查 (Restored Release Checks — health)',
  'admin.updates.rollbackHealth.restoredReleaseLabel':
    '已復原運行版本 (current_release_id)：',
  'admin.updates.rollbackHealth.candidateTitle':
    '失敗候選版本健康檢查 (Failed Candidate Release Checks — candidate_health)',
  'admin.updates.rollbackHealth.candidateReleaseLabel':
    '失敗候選版本 (previous_release_id)：',
  'admin.updates.rollbackHealth.candidateNullNotice':
    '尚未回報候選版本健康檢查 (candidate_health: null — 例如於切換或驗證前即退回)',
  'admin.updates.rollbackHealth.restoredNullNotice':
    '尚未回報已復原版本健康檢查 (health: null)',
  'admin.updates.rollbackHealth.noReceiptEvidenceTitle':
    '目標節點更新回條與健康檢查證據 (Target Receipt & Health Evidence)',
  'admin.updates.rollbackHealth.noReceiptEvidenceNotice':
    '尚無當前批次更新回條證據 (No current update receipt evidence reported: previous_release_id / health / candidate_health = null)',

  // Follow-up 11: Operator Fleet Configuration Settings (D-065, §16.3)
  'nav.admin.settings': '系統設定 (Fleet Config)',
  'admin.settings.title': '全艦隊設定與離線服務租約上限',
  'admin.settings.subtitle':
    '管理中央簽發與續約節點服務租約 (ServingLease) 時所使用的離線寬限秒數上限 (max_offline_lease_seconds)。',
  'admin.settings.currentCardTitle':
    '目前生效之全艦隊設定 (GET /api/v1/admin/fleet-config)',
  'admin.settings.currentSecondsLabel':
    '目前離線服務租約上限 (max_offline_lease_seconds)',
  'admin.settings.defaultSecondsLabel':
    '預設值與硬性上限 (default_max_offline_lease_seconds)',
  'admin.settings.updatedAtLabel': '最後更新時間 (updated_at)',
  'admin.settings.resourceVersionLabel': '資源版本 ／ ETag (resource_version)',
  'admin.settings.semanticsTitle': '租約生效語意與上限說明',
  'admin.settings.semanticsNewLeasesOnly':
    '此設定值僅套用於變更儲存後新簽發或續約之服務租約 (applies only to leases issued or renewed after the change)。',
  'admin.settings.semanticsExistingLeases':
    '已簽發之既有租約在下次續約前仍維持其原簽發值，不會溯及既往縮短或延長，亦不影響單調遞增防重放規則。',
  'admin.settings.semanticsCeilingNote': '86400 秒（24 小時）為硬性上限，而非建議值。',
  'admin.settings.sub900Warning':
    '警告：低於 900 秒（15 分鐘）之設定會大幅縮短控制面短暫中斷時的離線續航寬限；60 秒下限僅供實驗室與自動化故障注入測試使用，惟介面不攔截任何 API 允許之數值。',
  'admin.settings.formTitle': '變更離線服務租約上限 (PUT /api/v1/admin/fleet-config)',
  'admin.settings.leaseSecondsInputLabel':
    '新離線服務租約上限秒數 (max_offline_lease_seconds，API 允許範圍 60–86400 秒)',
  'admin.settings.reasonInputLabel':
    '變更原因說明 (reason，必填 1–500 字元，寫入稽核紀錄)',
  'admin.settings.reasonPlaceholder': '例如：為實驗室測試縮短新租約。',
  'admin.settings.submitBtn': '儲存全艦隊設定 (Send If-Match & Idempotency-Key)',
  'admin.settings.savedBanner':
    '全艦隊設定已更新（HTTP 200 OK）：目前 max_offline_lease_seconds = {seconds} 秒（資源版本 {version}）。',
  'admin.settings.auditLinkText':
    '前往稽核事件檢視器查看 fleet_config.update 變更前後數值 (before / after) →',
  'admin.settings.conflictBanner':
    '此設定已被其他管理員變更，請重新載入最新狀態 (Someone else changed this; reload — current_resource_version: {version})。',
  'admin.settings.conflictReloadBtn': '重新載入最新設定 (Reload)',
  'admin.settings.fieldErrorSeconds':
    '欄位驗證失敗 (422 VALIDATION_FAILED — max_offline_lease_seconds)：離線租約秒數必須為 60 至 86400 之間的整數。',
  'admin.settings.fieldErrorReason':
    '欄位驗證失敗 (422 VALIDATION_FAILED — reason)：變更原因為必填且長度須介於 1 至 500 字元。',
  'admin.settings.fieldErrorGeneric':
    '欄位驗證失敗 (422 VALIDATION_FAILED)：請確認 max_offline_lease_seconds (60–86400) 與必填原因 (1–500 字元)。',

  // Follow-up 14: Provisional Lease Waiting Copy (D-067, D-071) & Identity Conflict (D-072)
  'admin.nodeDetail.provisionalLease.waitingCopy':
    '等待會員授權；節點會自動續租（最長 60 秒）',
  'admin.nodeDetail.provisionalLease.waitingStatus': '等待中 (waiting)',
  'admin.nodeDetail.leaseExpired.failureCopy':
    '節點服務租約 (serving lease) 已過期，已停止接受會員流量。',
  'admin.nodeDetail.identityConflict.none': '無身分映射衝突 (no identity conflict)',
  'admin.nodeDetail.identityConflict.frozenBadge': '身分映射已凍結',
  'admin.nodeDetail.identityConflict.countLabel': '衝突次數 (conflict_count)：{count}',
  'admin.nodeDetail.identityConflict.lastAtLabel':
    '最近衝突時間 (last_conflict_at)：{time}',
  'admin.nodeDetail.identityConflict.resolutionText':
    '請撤銷此節點並重新註冊；系統不會自動解除凍結',

  // Revision 12: D-076, D-077, D-081, SECOPS-19
  'member.devices.status.pendingWaiting': '等待授權中',
  'member.devices.status.authorizationUnconfirmedBadge': '待管理員重新授權',
  'member.devices.status.authorizationUnconfirmedNote':
    '服務還原後需由管理員重新確認此裝置授權。您無法自行解除此狀態，請聯繫客服支援。',
  'nav.admin.devices': '裝置授權管理',
  'admin.devices.title': '會員裝置',
  'admin.devices.subtitle': '檢視裝置狀態，並重新授權服務還原後待確認的裝置。',
  'admin.devices.filter.authorizationUnconfirmed': '還原後授權確認',
  'admin.devices.filter.unconfirmedAll': '全部',
  'admin.devices.filter.unconfirmedTrue': '待重新確認',
  'admin.devices.filter.unconfirmedFalse': '無待確認狀態',
  'admin.devices.filter.status': '裝置狀態',
  'admin.devices.filter.memberId': '會員 ID',
  'admin.devices.filter.apply': '套用會員篩選',
  'admin.devices.filter.clearFilters': '清除篩選條件',
  'admin.devices.col.member': '所屬會員',
  'admin.devices.col.device': '裝置名稱／ID／平台',
  'admin.devices.col.status': '授權狀態',
  'admin.devices.col.unconfirmedSince': '待確認起算時間',
  'admin.devices.col.actions': '操作',
  'admin.devices.reauthorizeBtn': '重新授權',
  'admin.devices.confirmDialog.title': '確認重新授權',
  'admin.devices.confirmDialog.description':
    '重新授權會員 {memberId} 的裝置 {deviceName}（{deviceId}）？系統將重新確認授權，裝置狀態更新前仍顯示等待中。',
  'admin.devices.confirmDialog.confirmBtn': '確認重新授權',
  'admin.devices.confirmDialog.cancelBtn': '取消',
  'admin.devices.operationReceiptLabel':
    '已受理重新授權；此操作紀錄不代表裝置已完成授權。',
  'admin.devices.readbackPending': '等待裝置授權確認中。',
  'admin.devices.readbackConfirmed': '已確認裝置授權，待確認狀態已解除。',
  'admin.devices.empty': '目前篩選條件下無符合的裝置。',
  'admin.devices.loading': '正在載入裝置…',
  'admin.devices.loadFailed': '無法載入裝置，請參閱上方錯誤訊息。',
  'admin.memberDetail.viewMemberDevicesLink': '管理此會員的裝置',
  'admin.memberDetail.viewUnconfirmedDevicesLink': '檢視所有待重新授權裝置',
  'admin.nodeDetail.usageOutbox.title': '用量匯出佇列',
  'admin.nodeDetail.usageOutbox.informationalNote':
    '節點最近回報的本機用量佇列資訊。此資料不影響節點安全狀態或服務資格。',
  'admin.nodeDetail.usageOutbox.absent': '此伺服器尚未提供此欄位',
  'admin.nodeDetail.usageOutbox.null': '尚無回報紀錄',
  'admin.nodeDetail.usageOutbox.unackedLabel': '未確認事件數／位元組',
  'admin.nodeDetail.usageOutbox.ackedThroughLabel': '中央已確認序號／本地最新序號',
  'admin.nodeDetail.usageOutbox.oldestUnackedAgeLabel': '最舊未確認事件距觀測時間',
  'admin.nodeDetail.usageOutbox.archiveBytesLabel': '已確認封存位元組',
  'admin.nodeDetail.usageOutbox.observedAtLabel': '觀測回報時間',
  'errorBoundary.body': '請再試一次。若持續發生，請重新整理頁面或聯絡客服。',
  'errorBoundary.details': '技術細節',
  'app.nav.primary': '主要導覽',
  'admin.overview.loading': '正在載入總覽…',
  'admin.nodeDetail.loading': '正在載入節點資料…',
  'admin.memberDetail.loading': '正在載入會員資料…',
  'admin.enrollment.detail.loading': '正在載入註冊資料…',
  'admin.updates.loading': '正在載入發行版本與更新批次…',
  'admin.fup.loading': '正在載入公平使用政策…',
  'admin.dns.loading': '正在載入 DNS 政策…',
  'admin.policies.activationReasonLabel': '啟用原因',
  'admin.policies.col.definition': '政策定義 / Schema',
  'admin.policies.col.active': '生效修訂 / 世代',
  'admin.policies.col.revisions': '修訂',
  'admin.policies.col.action': '操作',
  'admin.policies.reasonLabel': '原因',
  'admin.enrollment.form.reinstallNodeIdPlaceholder': '選填：要重新安裝的既有節點 ID',
  'admin.enrollment.detail.plannedName': '預定名稱',
  'admin.enrollment.detail.plannedRegion': '預定地區',
  'admin.enrollment.detail.expiresAt': '到期時間 (UTC)',
  'admin.enrollment.detail.secretAvailable': '密鑰仍可檢視',
  'admin.dns.rules.col.domain': '網域',
  'admin.dns.rules.col.action': '動作',
  'admin.dns.rules.col.includeSubdomains': '含子網域',
  'admin.dns.rules.col.reason': '原因',
  'admin.updates.expectedGenerationLabel': '預期的機群設定世代',
  'admin.updates.batchLookupLabel': '以 ID 查詢更新批次',
  'admin.updates.batchLookupPlaceholder': '更新批次 ID',
  'admin.updates.loadBatchBtn': '載入批次',
  'admin.updates.registeredRelease': '已登錄發行版本：',
  'admin.fup.col.tier': '級距',
  'admin.fup.col.name': '名稱（中文 / 英文）',
  'admin.fup.col.threshold': '門檻（位元組）',
  'admin.fup.col.down': '下行 (bps)',
  'admin.fup.col.up': '上行 (bps)',
  'admin.fup.col.priority': '優先順序',
  'admin.fup.col.action': '操作',
  'admin.fup.overrideMemberIdPlaceholder': '會員 ID',
  'admin.fup.overrideCol.member': '會員 ID',
  'admin.fup.overrideCol.rates': '下行 / 上行 (bps)',
  'admin.fup.overrideCol.validUntil': '有效至 (UTC)',
  'admin.fup.planCodeLabel': '方案代碼',
  'admin.fup.planDeviceLimitLabel': '裝置上限',
  'admin.fup.planPriceLabel': '價格，以最小貨幣單位計，例如分（僅供測試）',
  'admin.fup.planCurrencyLabel': '幣別',
  'admin.memberDetail.grants.col.id': '授權 ID',
  'admin.memberDetail.grants.col.source': '來源',
  'admin.memberDetail.grants.col.reason': '原因',
  'admin.memberDetail.grants.col.window': '有效期間',
  'admin.nodes.filter.searchPlaceholder': '名稱、地區或節點 ID',
  'common.pagination.position': '分頁位置：{cursor}',
  'common.pagination.firstPage': '第一頁',
  'common.unknown': '未知',
  'common.yes': '是',
  'common.no': '否',
  'admin.audit.requestRef': '請求 {id}',
  'admin.audit.operationRef': '作業 {id}',
  'admin.dns.resolverRevisions': '已套用修訂 {applied} · 最後正常修訂 {lastGood}',
  'admin.dns.feed.ruleCount': '規則數：{count}',
  'admin.dns.feed.age': '距今：{age}',
  'admin.dns.feed.failures': '連續失敗：{count}',
  'admin.dns.feed.lastAttempt': '上次嘗試：{at}',
  'admin.dns.feed.nextDue': '下次嘗試：{at}',
  'admin.dns.previewDetail': '正規化查詢：{query} · 比對來源：{source}',
  'admin.dns.rulesTitle': '生效與草稿規則（{count}）',
  'admin.updates.releaseOption': '{version}（序號 {sequence} · {arch}）',
  'admin.updates.resultPending': '等待中',
  'admin.updates.targetSummary': '節點 {node} · 世代 {generation} · 狀態',
  'admin.updates.healthLabel': '健康檢查：',
  'admin.updates.policyRefsNone': '無 (0)',
  'admin.fup.activeRevision': '生效修訂 {revision}（世代 {generation}）',
  'admin.groups.namePlaceholder': '亞洲進階出口',
  'admin.memberDetail.authorizedDevices': '已授權裝置：{count} / {limit}',
  'admin.members.fupAdjusted': '已調整',
  'admin.members.fupNormal': '正常',
  'admin.members.paidThrough': '付費至：{date}',
  'admin.members.suspendedFlag': '人工停權：{value}',
  'admin.nodeDetail.savedPendingGenerations': '目標世代 {desired} / 已套用世代 {applied}',
  'admin.nodeDetail.peerRef': '對等節點 {peer}',
  'admin.nodeDetail.releaseObserved': '目前 {current} / 最後正常 {lastGood}',
  'admin.nodeDetail.forwardingObserved': '轉送：{value}',
  'admin.nodeDetail.capacityValue': '上行 {up} / 下行 {down}',
  'admin.nodeDetail.safetyAndExit': '安全狀態 {safety} · 出口 IP {ip}',
  'admin.nodeDetail.updateSummary': '批次 {batch} · 世代 {generation} · 狀態 {state}',
  'admin.nodeDetail.feedEvidence': '{feed}（{rules} 條規則，sha256 {sha}…）',
  'admin.nodeDetail.checksLabel': '檢查：',
  'admin.nodes.publicationDesired': '目標：',
  'admin.nodes.publicationObserved': '實際：',
  'admin.policies.confirmSummary':
    '政策定義 {code}（{type}）· ETag "{etag}" · 生效修訂 {active} → 目標修訂 #{target}（{targetId}）',
  'admin.policies.currentRevisionTitle': '目前生效修訂（{revision}）',
  'admin.policies.targetRevisionTitle': '目標修訂（#{revision}）',
  'admin.policies.resourceVersion': '版本 {version}',
  'admin.policies.activeSummary': '生效 #{revision}（世代 {generation}）',
  'member.usage.exactBytes': '精確值 {bytes} 位元組',
} as const;

export type TranslationKey = keyof typeof zhTW;
