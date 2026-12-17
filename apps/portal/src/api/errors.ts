/**
 * Standard API error envelope parsing, redaction, and localized user messaging (§13.11, §14.6, AGENTS.md §4).
 *
 * `ApiErrorCode` is derived directly from `components['schemas']['ErrorCode']` in the generated contract.
 * Never exposes stack traces, SQL fragments, certificates, or tokens in user-visible messages.
 */

import type { ApiErrorCode, ApiErrorEnvelope, FieldError } from './types';

export type { ApiErrorCode, ApiErrorEnvelope, FieldError };

export interface NormalizedApiError {
  status: number;
  code: ApiErrorCode | (string & {});
  userMessage: Record<'zh-TW' | 'en', string>;
  serverMessage: string;
  requestId: string;
  retryable: boolean;
  retryAfterSeconds: number | null;
  details: Record<string, unknown>;
}

const SENSITIVE_PATTERNS: readonly RegExp[] = [
  /BEGIN\s+(?:RSA\s+|EC\s+|OPENSSH\s+)?PRIVATE\s+KEY/i,
  /\bsk_(?:live|test)_[A-Za-z0-9]+/i,
  /\bgh[po]_[A-Za-z0-9]+/i,
  /\bBearer\s+[A-Za-z0-9._~+/-]+=*/i,
  /\bSELECT\s+.+\s+FROM\s+/i,
  /\bINSERT\s+INTO\s+/i,
  /\bUPDATE\s+\S+\s+SET\s+/i,
  /\bgoroutine\s+\d+\s+\[/i,
  /\bat\s+\S+\s+\([^)]+:\d+:\d+\)/i,
  /\bfvpn_enr_[A-Za-z0-9_-]+/i,
];

const ERROR_CODE_MESSAGES: Record<ApiErrorCode, Record<'zh-TW' | 'en', string>> = {
  MALFORMED_REQUEST: {
    'zh-TW': '無法處理這個要求，請重新整理頁面後再試。',
    en: "We couldn't process this request. Refresh the page and try again.",
  },
  UNAUTHENTICATED: {
    'zh-TW': '尚未登入或登入階段已失效，請重新登入。',
    en: 'You are not signed in or your session has expired. Please sign in again.',
  },
  FORBIDDEN: {
    'zh-TW': '權限不足，您無權執行此操作或存取此頁面。',
    en: 'Access denied. You do not have permission to perform this action.',
  },
  CSRF_TOKEN_INVALID: {
    'zh-TW': '安全驗證已過期，請重新整理頁面後再試。',
    en: 'Your security check expired. Refresh the page and try again.',
  },
  RESOURCE_NOT_FOUND: {
    'zh-TW': '找不到您要的項目。',
    en: "We couldn't find what you asked for.",
  },
  NOT_FOUND: {
    'zh-TW': '找不到您要的項目。',
    en: "We couldn't find what you asked for.",
  },
  METHOD_NOT_ALLOWED: {
    'zh-TW': '無法在這裡執行此操作。',
    en: "This action isn't available here.",
  },
  IDEMPOTENCY_CONFLICT: {
    'zh-TW': '相同的要求正在處理中，或已用不同內容送出。請重新整理頁面後再試。',
    en: 'A matching request is already in progress or was sent with different details. Refresh the page and try again.',
  },
  STATE_CONFLICT: {
    'zh-TW': '目前的狀態不允許這項操作，請重新整理頁面查看最新狀態。',
    en: "This action isn't possible right now. Refresh the page to see the latest status.",
  },
  RESOURCE_VERSION_CONFLICT: {
    'zh-TW': '這個項目剛被其他操作更新，請重新整理頁面查看最新內容後，再決定是否重試。',
    en: 'This item was just changed by someone else. Refresh to see the latest version before you try again.',
  },
  PAYLOAD_TOO_LARGE: {
    'zh-TW': '送出的內容超過大小上限。',
    en: 'What you sent is larger than allowed.',
  },
  UNSUPPORTED_MEDIA_TYPE: {
    'zh-TW': '無法處理這個要求，請重新整理頁面後再試。',
    en: "We couldn't process this request. Refresh the page and try again.",
  },
  VALIDATION_FAILED: {
    'zh-TW': '部分欄位內容不正確，請檢查後再試。',
    en: 'Some fields are not valid. Check them and try again.',
  },
  NODE_NOT_SERVICEABLE: {
    'zh-TW': '節點目前未通過服務可用性或安全檢查，無法提供轉送服務。',
    en: 'Node is currently not serviceable and cannot forward member traffic.',
  },
  PRECONDITION_REQUIRED: {
    'zh-TW': '請重新整理頁面取得最新內容後再試。',
    en: 'Refresh the page to load the latest version, then try again.',
  },
  RATE_LIMITED: {
    'zh-TW': '操作太頻繁，請稍候再試。',
    en: 'Too many requests. Please wait a moment and try again.',
  },
  INTERNAL_ERROR: {
    'zh-TW': '系統發生錯誤，請稍後再試；若仍無法完成，請在尋求協助時附上參考編號。',
    en: 'Something went wrong on our side. Try again later, and if it keeps happening, ask for help and give the reference number.',
  },
  NOT_IMPLEMENTED: {
    'zh-TW': '此功能目前無法使用。',
    en: "This feature isn't available.",
  },
  DEPENDENCY_UNAVAILABLE: {
    'zh-TW': '相關服務暫時無法連線，請稍後再試。',
    en: 'A service we rely on is temporarily unavailable. Please try again shortly.',
  },
  RELEASE_NOT_APPROVED: {
    'zh-TW': '此發行版本尚未核准或已被撤銷，禁止部署。',
    en: 'This release is not approved or has been revoked and cannot be deployed.',
  },
  UNSUPPORTED_PLATFORM: {
    'zh-TW': '不支援的作業系統或硬體架構。',
    en: 'Unsupported operating system or CPU architecture.',
  },
  CONTROL_API_INCOMPATIBLE: {
    'zh-TW': '節點程式與控制面 API 版本不相容。',
    en: 'Node software is incompatible with the control API major version.',
  },
  SCHEMA_INCOMPATIBLE: {
    'zh-TW': '政策或狀態 Schema 版本不相容。',
    en: 'Policy or local state schema version is incompatible.',
  },
  SIGNATURE_INVALID: {
    'zh-TW': 'Ed25519 簽章驗證失敗，已拒絕套用。',
    en: 'Ed25519 signature verification failed.',
  },
  KEY_UNTRUSTED: {
    'zh-TW': '簽章金鑰不受信任、不在有效期間或用途不符。',
    en: 'Signing key is untrusted, outside its validity window, or has the wrong purpose.',
  },
  HASH_MISMATCH: {
    'zh-TW': 'SHA-256 雜湊驗證不符，已中止操作。',
    en: 'SHA-256 digest mismatch detected; operation aborted.',
  },
  SIZE_MISMATCH: {
    'zh-TW': '套件檔案大小與 Manifest 宣告不符。',
    en: 'Artifact byte size does not match the manifest declaration.',
  },
  ARTIFACT_INVALID: {
    'zh-TW': '更新套件格式或內容不安全，已拒絕安裝。',
    en: 'The release archive is malformed or unsafe; installation was refused.',
  },
  DISK_SPACE_LOW: {
    'zh-TW': '節點磁碟空間不足，無法在保留最後正常版本的同時下載新版本。',
    en: 'The node does not have enough disk space to download the release and still keep the last good release.',
  },
  DOWNLOAD_TIMEOUT: {
    'zh-TW': '下載發行版套件逾時。',
    en: 'Artifact download timed out.',
  },
  STORE_UNAVAILABLE: {
    'zh-TW': '發行版儲存庫或本地儲存無法存取。',
    en: 'Release store or local state store is unavailable.',
  },
  UPDATE_BUSY: {
    'zh-TW': '節點正在執行另一項更新工作。',
    en: 'Node updater is currently busy with another update job.',
  },
  AUTHORIZATION_EXPIRED: {
    'zh-TW': '授權或期望狀態已過期，節點已依 Fail-Closed 停止轉送。',
    en: 'Authorization or desired-state envelope has expired (fail-closed).',
  },
  STALE_GENERATION: {
    'zh-TW': '設定世代已過舊，已被拒絕。',
    en: 'This configuration generation is out of date and was rejected.',
  },
  IDENTITY_REVOKED: {
    'zh-TW': '此節點機器身分已被永久撤銷，必須使用新啟用碼重新註冊。',
    en: 'This node identity has been permanently revoked and must re-enroll.',
  },
  INCARNATION_MISMATCH: {
    'zh-TW': '節點的安裝識別碼不一致，請重新同步節點狀態。',
    en: 'The node installation ID does not match. Please re-sync the node state.',
  },
  CHECKPOINT_FAILED: {
    'zh-TW': '更新前最終計量取樣或存檔失敗。',
    en: 'Pre-update final usage sample or checkpoint failed.',
  },
  MIGRATION_FAILED: {
    'zh-TW': '本地狀態資料遷移失敗。',
    en: 'Local state schema migration failed.',
  },
  START_FAILED: {
    'zh-TW': '節點服務啟動失敗。',
    en: 'Node service failed to start during update switch.',
  },
  HEALTH_CHECK_FAILED: {
    'zh-TW': '更新後本地健康檢查未通過。',
    en: 'Post-update local health check failed.',
  },
  MINIMUM_VERSION_VIOLATION: {
    'zh-TW': '節點版本低於最低允許服務版本。',
    en: 'The node release is below the minimum serving version.',
  },
  ROLLBACK_FAILED: {
    'zh-TW': '自動回復至最後正常版本失敗，節點已停止轉送並等待人工修復。',
    en: 'Automatic rollback to the last good release failed; the node stopped forwarding and waits for a manual fix.',
  },
  ACK_CONFLICT: {
    'zh-TW': '這份回報與先前收到的紀錄互相衝突。',
    en: 'This report conflicts with one already received.',
  },
  USAGE_EVENT_CONFLICT: {
    'zh-TW': '用量事件序列或雜湊與帳本紀錄衝突。',
    en: 'Usage event sequence or payload hash conflicts with the ledger.',
  },
  LEDGER_EPOCH_MISMATCH: {
    'zh-TW': '節點用量帳本的世代不一致，需要管理員執行復原。',
    en: 'The node usage ledger epoch does not match; an admin must run recovery.',
  },
  REPLAY_UNAVAILABLE: {
    'zh-TW': '節點本地重送緩衝區已無此區間事件。',
    en: 'Requested usage sequence range is no longer available for replay.',
  },
  METER_PATH_INVALID: {
    'zh-TW': '節點計量鏈路異常，已依 Fail-Closed 停止會員轉送。',
    en: 'Node metering path is invalid; member forwarding disabled (fail-closed).',
  },
  ISOLATION_BASELINE_MISSING: {
    'zh-TW': '節點缺少隔離基線，已停止會員轉送。',
    en: 'The isolation baseline is missing; member forwarding is disabled.',
  },
  METER_EPOCH_CHANGE: {
    'zh-TW': '節點計量世代已變更，用量事件序號持續遞增。',
    en: 'The meter epoch changed; usage event sequencing continues.',
  },
  ISOLATION_POLICY_INVALID: {
    'zh-TW': '節點隔離允許或拒絕規則與期望政策不符。',
    en: 'The node allow/deny isolation policy does not match the expected ruleset.',
  },
  GENERATION_MISMATCH: {
    'zh-TW': '核心規則集世代與期望世代不一致。',
    en: 'The kernel ruleset does not match the requested generation.',
  },
  HOOK_PRIORITY_MISMATCH: {
    'zh-TW': '防火牆基礎鏈的掛載點或優先順序與預期不符。',
    en: 'A firewall base chain hook or priority no longer matches the expected setup.',
  },
  COUNTER_ORDER_INVALID: {
    'zh-TW': '規則順序允許流量在租約檢查或裝置計數器前被放行。',
    en: 'An accept rule can bypass the lease check or per-device counters.',
  },
  FLOWTABLE_BYPASS: {
    'zh-TW': 'Flowtable 或硬體卸載可能繞過流量計數器。',
    en: 'A flowtable or offload rule could bypass the accounting counters.',
  },
  DEVICE_CLASS_MISSING: {
    'zh-TW': '裝置綁定缺少對應的流量計數器或分類規則。',
    en: 'A device binding is missing its accounting counter or traffic class.',
  },
  QOS_CLASS_MISSING: {
    'zh-TW': 'HTB 父類別或會員流量控制類別缺失或設定不符。',
    en: 'The HTB parent class or a member QoS class is missing or misconfigured.',
  },
  MARK_SEMANTICS_VIOLATED: {
    'zh-TW': '規則違反封包標記規範，改寫了保留的 skb 或 conntrack mark。',
    en: 'A rule writes to reserved skb mark or conntrack mark ranges.',
  },
  PROBE_UNBOUNDED: {
    'zh-TW': '探測例外集合元素缺少核心逾時設定，可能超過健康檢查期間。',
    en: 'A synthetic-probe set element has no kernel timeout and would outlive the health check.',
  },
  TC_FOREIGN_FILTER: {
    'zh-TW': '服務驗證發現會員流量路徑上有 tc 篩選器；節點已停止服務並套用基線。',
    en: 'Serving verification found a tc filter on the member path; the node withdrew serving and installed the baseline.',
  },
  DEVICE_LIMIT_REACHED: {
    'zh-TW': '已達方案允許的裝置上限，請先撤銷不再使用的裝置後再試。',
    en: "You've reached your plan's device limit. Revoke a device you no longer use, then try again.",
  },
  ENROLLMENT_TOKEN_INVALID: {
    'zh-TW': '節點啟用碼無效或已被使用。',
    en: 'The node enrollment token is invalid or has already been consumed.',
  },
  ENROLLMENT_TOKEN_EXPIRED: {
    'zh-TW': '節點啟用碼已過期，請建立新的單次啟用碼。',
    en: 'The node enrollment token has expired. Create a new one-time token.',
  },
  ENROLLMENT_TOKEN_REVOKED: {
    'zh-TW': '此節點啟用碼已被管理員撤銷。',
    en: 'This enrollment token has been revoked by an administrator.',
  },
  ENROLLMENT_KEY_MISMATCH: {
    'zh-TW': '節點啟用重試的公鑰與首次綁定不一致。',
    en: 'Enrollment retry public key does not match the bound key.',
  },
  LEASE_EXPIRED: {
    'zh-TW': '節點的服務租約已過期，已停止轉送會員流量。',
    en: 'Node serving lease has expired; member forwarding has stopped.',
  },
  AWAITING_MEMBER_GRANTS: {
    'zh-TW': '正在等待會員授權。這不是會員可以自行處理的錯誤。',
    en: 'Waiting for member grants. This is not an error the member can act on.',
  },
  BOOTSTRAP_CONSUMED: {
    'zh-TW': '節點啟動憑證已領取，無法再次領取。',
    en: 'The node bootstrap credential has already been consumed.',
  },
  BOOTSTRAP_NOT_READY: {
    'zh-TW': '節點啟動憑證尚未準備完成，請稍後再試。',
    en: 'The node bootstrap credential is not ready. Please retry shortly.',
  },
  BOOTSTRAP_EXPIRED: {
    'zh-TW': '節點啟動憑證的領取期限已過。',
    en: 'The node bootstrap credential delivery deadline has expired.',
  },
  NODE_INCARNATION_ACTIVE: {
    'zh-TW': '此節點目前的安裝仍受信任。請先在節點頁面撤銷節點，再重新安裝。',
    en: "This node's current installation is still trusted. Revoke the node on its node page before you reinstall it.",
  },
  NODE_RETIRED: {
    'zh-TW': '此節點已退役，無法重新安裝。請改為新增節點。',
    en: 'This node is retired and cannot be reinstalled. Add it as a new node instead.',
  },
  WEBHOOK_SIGNATURE_INVALID: {
    'zh-TW': '支付供應商 Webhook 簽章驗證失敗。',
    en: 'Payment provider webhook signature verification failed.',
  },
};

const GENERIC_MESSAGES: Record<'zh-TW' | 'en', string> = {
  'zh-TW': '操作無法完成，請稍後再試；若仍無法完成，請在尋求協助時附上參考編號。',
  en: 'This could not be completed. Try again later, and if it keeps happening, ask for help and give the reference number.',
};

export function containsSensitiveLeak(text: string): boolean {
  return SENSITIVE_PATTERNS.some((pattern) => pattern.test(text));
}

export function sanitizeText(text: string): string {
  if (!text || containsSensitiveLeak(text)) {
    return '[REDACTED]';
  }
  return text;
}

export function sanitizeDetails(
  details: Record<string, unknown> | undefined | null,
): Record<string, unknown> {
  if (!details || typeof details !== 'object') {
    return {};
  }
  const result: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(details)) {
    if (/secret|token|password|private_key|authorization|cookie/i.test(key)) {
      result[key] = '[REDACTED]';
    } else if (typeof value === 'string') {
      result[key] = sanitizeText(value);
    } else if (
      typeof value === 'number' ||
      typeof value === 'boolean' ||
      value === null
    ) {
      result[key] = value;
    } else if (Array.isArray(value)) {
      result[key] = value.map((item) =>
        typeof item === 'string' ? sanitizeText(item) : item,
      );
    }
  }
  return result;
}

export const KNOWN_API_ERROR_CODES = Object.keys(ERROR_CODE_MESSAGES) as ApiErrorCode[];

export function isKnownErrorCode(code: string): code is ApiErrorCode {
  return Object.prototype.hasOwnProperty.call(ERROR_CODE_MESSAGES, code);
}

/**
 * Whether the message for this code tells the reader to ask for help: a
 * failure on the server's side, or a code this portal does not know. The
 * other codes say what to change or when to try again.
 */
export function errorAsksForHelp(code: string): boolean {
  return code === 'INTERNAL_ERROR' || !isKnownErrorCode(code);
}

export function getUserErrorMessage(
  code: string,
  locale: 'zh-TW' | 'en' = 'zh-TW',
): string {
  if (isKnownErrorCode(code)) {
    return ERROR_CODE_MESSAGES[code][locale];
  }
  return GENERIC_MESSAGES[locale];
}

export class ApiError extends Error implements NormalizedApiError {
  readonly status: number;
  readonly code: ApiErrorCode | (string & {});
  readonly userMessage: Record<'zh-TW' | 'en', string>;
  readonly serverMessage: string;
  readonly requestId: string;
  readonly retryable: boolean;
  readonly retryAfterSeconds: number | null;
  readonly details: Record<string, unknown>;

  constructor(init: NormalizedApiError) {
    super(init.userMessage['zh-TW']);
    this.name = 'ApiError';
    this.status = init.status;
    this.code = init.code;
    this.userMessage = init.userMessage;
    this.serverMessage = init.serverMessage;
    this.requestId = init.requestId;
    this.retryable = init.retryable;
    this.retryAfterSeconds = init.retryAfterSeconds;
    this.details = init.details;
  }

  get request_id(): string {
    return this.requestId;
  }

  get currentResourceVersion(): string | null {
    const val = this.details.current_resource_version;
    return typeof val === 'string' ? val : null;
  }

  get fieldErrors(): FieldError[] {
    const raw = this.details.fields;
    if (!Array.isArray(raw)) {
      return [];
    }
    const items: FieldError[] = [];
    for (const item of raw) {
      if (
        item &&
        typeof item === 'object' &&
        typeof (item as { field?: unknown }).field === 'string' &&
        typeof (item as { reason?: unknown }).reason === 'string'
      ) {
        items.push({
          field: sanitizeText((item as { field: string }).field),
          reason: sanitizeText((item as { reason: string }).reason),
        });
      }
    }
    return items;
  }

  messageForLocale(locale: 'zh-TW' | 'en'): string {
    return this.userMessage[locale];
  }
}

/**
 * The request got no answer from the server: the network failed, the server
 * was down or a proxy dropped the connection. The browser's own message is
 * kept for support, never shown as the user-facing text.
 */
export class NetworkError extends Error {
  constructor(cause: unknown) {
    super(cause instanceof Error ? cause.message : String(cause), { cause });
    this.name = 'NetworkError';
  }
}

export function parseRetryAfterSeconds(headerValue: string | null): number | null {
  if (!headerValue) {
    return null;
  }
  const trimmed = headerValue.trim();
  if (/^\d+$/.test(trimmed)) {
    const seconds = Number.parseInt(trimmed, 10);
    return Number.isFinite(seconds) && seconds >= 0 ? seconds : null;
  }
  const dateMs = Date.parse(trimmed);
  if (!Number.isNaN(dateMs)) {
    const diffSec = Math.ceil((dateMs - Date.now()) / 1000);
    return Math.max(0, diffSec);
  }
  return null;
}

export function parseApiError(
  status: number,
  body: unknown,
  retryAfterHeader: string | null = null,
): ApiError {
  const retryAfterSeconds = parseRetryAfterSeconds(retryAfterHeader);

  if (
    body &&
    typeof body === 'object' &&
    'error' in body &&
    body.error &&
    typeof body.error === 'object'
  ) {
    const errObj = body.error as Record<string, unknown>;
    const rawCode = typeof errObj.code === 'string' ? errObj.code : 'INTERNAL_ERROR';
    const rawMsg = typeof errObj.message === 'string' ? errObj.message : '';
    const requestId =
      typeof errObj.request_id === 'string' && errObj.request_id.trim().length > 0
        ? sanitizeText(errObj.request_id)
        : 'unknown';
    const retryable = typeof errObj.retryable === 'boolean' ? errObj.retryable : false;
    const rawDetails =
      errObj.details && typeof errObj.details === 'object'
        ? (errObj.details as Record<string, unknown>)
        : {};

    const userMessage = isKnownErrorCode(rawCode)
      ? ERROR_CODE_MESSAGES[rawCode]
      : GENERIC_MESSAGES;

    return new ApiError({
      status,
      code: rawCode,
      userMessage,
      serverMessage: sanitizeText(rawMsg),
      requestId,
      retryable,
      retryAfterSeconds,
      details: sanitizeDetails(rawDetails),
    });
  }

  let fallbackCode: ApiErrorCode = 'INTERNAL_ERROR';
  if (status === 401) fallbackCode = 'UNAUTHENTICATED';
  else if (status === 403) fallbackCode = 'FORBIDDEN';
  else if (status === 404) fallbackCode = 'RESOURCE_NOT_FOUND';
  else if (status === 409) fallbackCode = 'STATE_CONFLICT';
  else if (status === 412) fallbackCode = 'RESOURCE_VERSION_CONFLICT';
  else if (status === 422) fallbackCode = 'VALIDATION_FAILED';
  else if (status === 428) fallbackCode = 'PRECONDITION_REQUIRED';
  else if (status === 429) fallbackCode = 'RATE_LIMITED';
  else if (status === 503) fallbackCode = 'DEPENDENCY_UNAVAILABLE';

  return new ApiError({
    status,
    code: fallbackCode,
    userMessage: ERROR_CODE_MESSAGES[fallbackCode],
    serverMessage: '',
    requestId: 'unknown',
    retryable: status === 429 || status === 503,
    retryAfterSeconds,
    details: {},
  });
}
