import { apiFetchRequired, PortalHttpError, PortalNetworkError } from "./client";

export type McpScope = "campus:read" | "campus:write";

export interface McpTool {
  name: string;
  description: string;
}

export interface McpCampusAccount {
  bound: boolean;
  degraded: boolean;
  warning: string;
}

export type McpElectricityMeterKind = "lighting" | "aircon" | "unknown";

export interface McpElectricityMeter {
  meter: McpElectricityMeterKind;
  label: string;
}

export interface McpElectricitySummary {
  provider_configured: boolean;
  account_bound: boolean;
  bound: boolean;
  campus?: string;
  building?: string;
  floor?: string;
  room?: string;
  dorm_label?: string;
  meters?: McpElectricityMeter[];
  bound_at?: string;
}

export type McpElectricityCatalogLevel = "campus" | "building" | "floor" | "room";

export interface McpElectricityCatalogItem {
  id: string;
  name: string;
}

export interface McpElectricityCatalogResponse {
  level: McpElectricityCatalogLevel;
  items: McpElectricityCatalogItem[];
  cached_at?: string;
}

export interface McpElectricityCandidate {
  campus: string;
  building: string;
  floor?: string;
  room: string;
}

export interface McpElectricityBindInput {
  area_id: string;
  build_id: string;
  level_id: string;
  room: string;
}

export interface McpElectricityFeedback {
  code: string;
  text: string;
  actionHint: string;
  retryable: boolean;
  requestId?: string;
  candidates?: McpElectricityCandidate[];
}

export interface McpToken {
  token_id: string;
  label: string;
  token_prefix: string;
  scopes: McpScope[];
  created_at: string;
  expires_at: string | null;
  last_used_at: string | null;
  revoked_at: string | null;
}

export interface McpCall {
  id: number;
  created_at: string;
  tool_name: string;
  token_prefix: string;
  required_scope: string;
  ok: boolean;
  latency_ms: number;
}

interface McpPublicLinks {
  library_mcp_url: string;
  kb_mcp_url: string;
}

export interface McpAccessSnapshot extends McpPublicLinks {
  configured: true;
  public_mcp_url: string;
  personal_mcp_url: string;
  public_tools: McpTool[] | null;
  personal_read_tools: McpTool[] | null;
  personal_write_tools: McpTool[] | null;
  user: { user_id: string; display_name: string };
  campus_account: McpCampusAccount;
  electricity?: McpElectricitySummary;
  tokens: McpToken[] | null;
  recent_calls: McpCall[] | null;
}

export type McpAccess = McpAccessSnapshot | (McpPublicLinks & { configured: false });

export interface CreateMcpTokenInput {
  label: string;
  scopes: McpScope[];
  ttl_days: number;
}

export type CampusBindStage =
  | "ids_form"
  | "ids_login"
  | "ids_submit"
  | "jw_login"
  | "jw_parameters"
  | "jw_redirect"
  | "jw_submit"
  | "jw_verify"
  | "request"
  | "store_read"
  | "store_verify"
  | "store_write"
  | "unknown";

export type CampusBindRedirectReason =
  | "host_not_allowed"
  | "invalid_url"
  | "method_replay"
  | "missing_location"
  | "port_not_allowed"
  | "redirect_loop"
  | "scheme_not_allowed"
  | "too_many_redirects"
  | "userinfo_not_allowed";

export type CampusBindHostLabel =
  | "external"
  | "henu_other"
  | "ids"
  | "unknown"
  | "xk"
  | "yzsfz"
  | "zwyy";

export interface CampusBindFeedback {
  code: string;
  text: string;
  actionHint: string;
  stage: CampusBindStage;
  reason: string;
  detailCode: string;
  retryable: boolean;
  httpStatus?: number;
  requestId?: string;
  redirectReason?: CampusBindRedirectReason;
  fromHost?: CampusBindHostLabel;
  toHost?: CampusBindHostLabel;
}

interface CampusBindCatalogEntry {
  defaultStage: CampusBindStage;
  defaultReason: string;
  retryable: boolean;
  text: string;
  actionHint: string;
}

const PATH = "/api/v1/account/mcp";
// Per WHATWG Fetch ("append a `Origin` header"), mode="same-origin" with
// referrerPolicy="no-referrer" causes WebKit/Safari and Firefox to send
// `Origin: null` on POST, which portal-gateway rejects as ORIGIN_REJECTED.
// `referrerPolicy: "same-origin"` preserves the real same-origin `Origin`
// while never leaking a Referer cross-origin.
const privateRequest = {
  credentials: "same-origin",
  mode: "same-origin",
  redirect: "error",
  cache: "no-store",
  referrerPolicy: "same-origin",
} as const satisfies RequestInit;

export function getMcpAccess(signal: AbortSignal) {
  return apiFetchRequired<McpAccess>(PATH, { ...privateRequest, signal });
}

function post<T>(suffix: string, body: object) {
  return apiFetchRequired<T>(`${PATH}${suffix}`, {
    ...privateRequest,
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
}

export const CAMPUS_BIND_STAGES = new Set<CampusBindStage>([
  "ids_form",
  "ids_login",
  "ids_submit",
  "jw_login",
  "jw_parameters",
  "jw_redirect",
  "jw_submit",
  "jw_verify",
  "request",
  "store_read",
  "store_verify",
  "store_write",
  "unknown",
]);

export const CAMPUS_BIND_DETAIL_REASONS = new Set<string>([
  "access_denied",
  "account_changed",
  "account_locked",
  "additional_verification_required",
  "auth_state_unknown",
  "captcha_required",
  "connection_error",
  "form_changed",
  "host_not_allowed",
  "invalid_credentials",
  "invalid_input",
  "invalid_url",
  "method_replay",
  "missing_location",
  "password_change_required",
  "port_not_allowed",
  "protocol_error",
  "rate_limited",
  "redirect_blocked",
  "redirect_loop",
  "scheme_not_allowed",
  "security_action_required",
  "session_invalid",
  "store_read_failed",
  "store_verify_failed",
  "store_write_failed",
  "timeout",
  "tls_error",
  "too_many_redirects",
  "unknown",
  "upstream_unavailable",
  "userinfo_not_allowed",
]);

export const CAMPUS_BIND_REDIRECT_REASONS = new Set<CampusBindRedirectReason>([
  "host_not_allowed",
  "invalid_url",
  "method_replay",
  "missing_location",
  "port_not_allowed",
  "redirect_loop",
  "scheme_not_allowed",
  "too_many_redirects",
  "userinfo_not_allowed",
]);

export const CAMPUS_BIND_HOST_LABELS = new Set<CampusBindHostLabel>([
  "external",
  "henu_other",
  "ids",
  "unknown",
  "xk",
  "yzsfz",
  "zwyy",
]);

// Keep bind copy and defaults local even if a proxy returns an unsafe message or code.
const CAMPUS_BIND_CATALOG = new Map<string, CampusBindCatalogEntry>([
  [
    "RATE_LIMITED",
    {
      defaultStage: "request",
      defaultReason: "rate_limited",
      retryable: true,
      text: "绑定尝试过于频繁，请稍后再试。",
      actionHint: "请等待片刻后再重新提交，避免短时间内连续尝试触发限流。",
    },
  ],
  [
    "BIND_INVALID_INPUT",
    {
      defaultStage: "request",
      defaultReason: "invalid_input",
      retryable: false,
      text: "请填写有效的学号和校园账号密码。",
      actionHint: "请检查学号和密码是否填写完整，并确认前后不含多余空格。",
    },
  ],
  [
    "STORE_READ_FAILED",
    {
      defaultStage: "store_read",
      defaultReason: "store_read_failed",
      retryable: true,
      text: "无法读取已有绑定记录，请稍后重试。",
      actionHint: "这是系统临时存储异常，请稍等片刻后重试；若反复出现请携带排查编号联系维护人员。",
    },
  ],
  [
    "IDS_REDIRECT_FAILED",
    {
      defaultStage: "ids_submit",
      defaultReason: "redirect_blocked",
      retryable: true,
      text: "统一认证阶段出现未预期的跳转，已出于安全原因中止绑定。",
      actionHint:
        "请先在浏览器打开河大统一认证（ids.henu.edu.cn）检查是否存在弹窗、改密或安全提示；若正常可登录，请将排查编号反馈给维护人员。",
    },
  ],
  [
    "IDS_LOGIN_FAILED",
    {
      defaultStage: "ids_login",
      defaultReason: "unknown",
      retryable: true,
      text: "统一认证未能完成登录，请稍后重试。",
      actionHint: "请先确认能在浏览器正常打开并登录 ids.henu.edu.cn；如持续失败请携带排查编号联系维护人员。",
    },
  ],
  [
    "IDS_PROTOCOL_ERROR",
    {
      defaultStage: "ids_form",
      defaultReason: "form_changed",
      retryable: false,
      text: "未能识别统一认证登录表单或加密参数，学校页面可能已调整。",
      actionHint: "请将排查编号反馈给维护人员，以便适配最新的学校统一认证页面。",
    },
  ],
  [
    "IDS_CAPTCHA_REQUIRED",
    {
      defaultStage: "ids_form",
      defaultReason: "captcha_required",
      retryable: false,
      text: "统一认证当前需要图形或滑动验证码，暂无法自动完成登录。",
      actionHint: "请先在浏览器打开河大统一认证（ids.henu.edu.cn）完成一次正常登录，再返回此处重新绑定。",
    },
  ],
  [
    "IDS_MFA_REQUIRED",
    {
      defaultStage: "ids_submit",
      defaultReason: "additional_verification_required",
      retryable: false,
      text: "统一认证需要额外身份验证（如二次认证、短信或扫码核验），暂无法自动完成。",
      actionHint: "请先在浏览器打开河大统一认证（ids.henu.edu.cn）完成安全验证，再返回此处重新绑定。",
    },
  ],
  [
    "IDS_PASSWORD_CHANGE_REQUIRED",
    {
      defaultStage: "ids_submit",
      defaultReason: "password_change_required",
      retryable: false,
      text: "统一认证要求先修改密码（如弱密码、初始密码或密码已过期），暂无法自动绑定。",
      actionHint: "请先在浏览器打开河大统一认证（ids.henu.edu.cn）按提示完成密码修改，再使用新密码返回此处绑定。",
    },
  ],
  [
    "IDS_SECURITY_ACTION_REQUIRED",
    {
      defaultStage: "ids_submit",
      defaultReason: "security_action_required",
      retryable: false,
      text: "统一认证跳转到了账号安全处理页面（如账号激活、安全中心或信息补全），暂无法自动完成。",
      actionHint: "请先在浏览器打开河大统一认证（ids.henu.edu.cn）按页面提示完成处理，再返回此处重新绑定。",
    },
  ],
  [
    "IDS_INVALID_CREDENTIALS",
    {
      defaultStage: "ids_submit",
      defaultReason: "invalid_credentials",
      retryable: false,
      text: "统一认证提示学号或密码错误，请核对后重试。",
      actionHint: "请确认输入的是河南大学统一身份认证（ids.henu.edu.cn）的学号与密码并注意大小写；若忘记密码请先在学校页面找回。",
    },
  ],
  [
    "IDS_ACCOUNT_LOCKED",
    {
      defaultStage: "ids_submit",
      defaultReason: "account_locked",
      retryable: false,
      text: "校园账号已被锁定、冻结或禁用，暂无法完成绑定。",
      actionHint: "请等待自动解锁或前往河南大学统一认证（ids.henu.edu.cn）/联系学校信息化部门解除限制后再试。",
    },
  ],
  [
    "IDS_RATE_LIMITED",
    {
      defaultStage: "ids_submit",
      defaultReason: "rate_limited",
      retryable: true,
      text: "学校统一认证提示操作过于频繁，请稍后再试。",
      actionHint: "请等待 1 至 3 分钟后再重试，避免短时间反复提交触发验证码或账号锁定。",
    },
  ],
  [
    "IDS_ACCESS_DENIED",
    {
      defaultStage: "ids_submit",
      defaultReason: "access_denied",
      retryable: true,
      text: "学校统一认证拒绝了本次访问请求。",
      actionHint: "请先确认能在浏览器正常登录 ids.henu.edu.cn 并核对学号密码；若持续出现请携带排查编号联系维护人员。",
    },
  ],
  [
    "IDS_UPSTREAM_TIMEOUT",
    {
      defaultStage: "ids_submit",
      defaultReason: "timeout",
      retryable: true,
      text: "连接学校统一认证响应超时，暂未拿到登录结果。",
      actionHint: "学校认证服务当前响应较慢，请稍等片刻后刷新绑定状态或重新尝试。",
    },
  ],
  [
    "IDS_UPSTREAM_UNAVAILABLE",
    {
      defaultStage: "ids_login",
      defaultReason: "upstream_unavailable",
      retryable: true,
      text: "学校统一认证服务暂时无法连接或正在维护。",
      actionHint: "请先确认 ids.henu.edu.cn 是否正在维护或网络拥堵，稍后再重新尝试绑定。",
    },
  ],
  [
    "IDS_TLS_ERROR",
    {
      defaultStage: "ids_login",
      defaultReason: "tls_error",
      retryable: true,
      text: "无法验证学校统一认证的安全连接证书，已中止登录。",
      actionHint: "请稍后重试；若持续出现请将排查编号反馈给维护人员检查学校证书状态。",
    },
  ],
  [
    "IDS_RESULT_UNKNOWN",
    {
      defaultStage: "ids_submit",
      defaultReason: "auth_state_unknown",
      retryable: true,
      text: "已提交统一认证请求，但无法确认本次登录结果。",
      actionHint: "请先刷新页面确认当前绑定状态；如未生效，请稍等片刻后重试一次。",
    },
  ],
  [
    "JW_LOGIN_FAILED",
    {
      defaultStage: "jw_login",
      defaultReason: "unknown",
      retryable: true,
      text: "教务系统登录未完成，请稍后重试。",
      actionHint: "请先确认能在浏览器正常访问教务系统（xk.henu.edu.cn），如仍失败请携带排查编号联系维护人员。",
    },
  ],
  [
    "JW_PROTOCOL_ERROR",
    {
      defaultStage: "jw_parameters",
      defaultReason: "protocol_error",
      retryable: false,
      text: "未能识别教务系统登录页面或动态加密参数。",
      actionHint: "教务系统页面可能已调整，请将排查编号反馈给维护人员。",
    },
  ],
  [
    "JW_CAPTCHA_REQUIRED",
    {
      defaultStage: "jw_submit",
      defaultReason: "captcha_required",
      retryable: false,
      text: "教务系统当前需要验证码，暂无法自动登录。",
      actionHint: "请先在浏览器打开教务系统（xk.henu.edu.cn）完成一次登录，再返回此处重试。",
    },
  ],
  [
    "JW_INVALID_CREDENTIALS",
    {
      defaultStage: "jw_submit",
      defaultReason: "invalid_credentials",
      retryable: false,
      text: "教务系统提示学号或密码错误，请核对后重试。",
      actionHint: "请核对学号与教务密码后重试，注意区分统一认证密码与教务独立密码。",
    },
  ],
  [
    "JW_ACCOUNT_LOCKED",
    {
      defaultStage: "jw_submit",
      defaultReason: "account_locked",
      retryable: false,
      text: "教务系统提示账号已锁定、冻结或禁用，暂无法完成绑定。",
      actionHint: "请先联系学校或教务处解除账号锁定，待可正常登录后再试。",
    },
  ],
  [
    "JW_RATE_LIMITED",
    {
      defaultStage: "jw_submit",
      defaultReason: "rate_limited",
      retryable: true,
      text: "教务系统提示操作过于频繁，请稍后再试。",
      actionHint: "请等待 1 至 3 分钟后再重新尝试绑定。",
    },
  ],
  [
    "JW_ACCESS_DENIED",
    {
      defaultStage: "jw_submit",
      defaultReason: "access_denied",
      retryable: true,
      text: "教务系统拒绝了本次访问请求。",
      actionHint: "请先确认能在浏览器正常进入 xk.henu.edu.cn，如持续失败请携带排查编号联系维护人员。",
    },
  ],
  [
    "JW_UPSTREAM_TIMEOUT",
    {
      defaultStage: "jw_verify",
      defaultReason: "timeout",
      retryable: true,
      text: "教务系统响应超时，暂未确认教务登录状态。",
      actionHint: "教务系统当前可能较拥堵，请稍后刷新查看绑定状态或重新尝试。",
    },
  ],
  [
    "JW_UPSTREAM_UNAVAILABLE",
    {
      defaultStage: "jw_verify",
      defaultReason: "upstream_unavailable",
      retryable: true,
      text: "教务系统（xk.henu.edu.cn）暂时不可用或正在维护。",
      actionHint: "请先确认教务系统是否正在维护或处于选课/查分高峰，稍后再重新尝试绑定。",
    },
  ],
  [
    "JW_TLS_ERROR",
    {
      defaultStage: "jw_verify",
      defaultReason: "tls_error",
      retryable: true,
      text: "无法验证教务系统的安全连接证书，已中止绑定。",
      actionHint: "请稍后重试；若持续出现请将排查编号反馈给维护人员。",
    },
  ],
  [
    "JW_REDIRECT_FAILED",
    {
      defaultStage: "jw_redirect",
      defaultReason: "redirect_blocked",
      retryable: true,
      text: "统一认证已通过，但跳转回教务系统（xk.henu.edu.cn）时未完成。",
      actionHint:
        "请稍后重试；若教务系统正值高峰或维护，可先在浏览器确认能否进入 xk.henu.edu.cn，必要时携带排查编号反馈给维护人员。",
    },
  ],
  [
    "JW_RESULT_UNKNOWN",
    {
      defaultStage: "jw_submit",
      defaultReason: "auth_state_unknown",
      retryable: true,
      text: "教务登录请求已提交，但暂时无法确认结果。",
      actionHint: "请稍后刷新页面查看绑定状态，如未生效再重试一次。",
    },
  ],
  [
    "JW_SESSION_INVALID",
    {
      defaultStage: "jw_verify",
      defaultReason: "session_invalid",
      retryable: true,
      text: "登录流程已返回，但未能核对本人的教务系统登录状态。",
      actionHint: "请先在浏览器通过河大统一认证进入教务系统（xk.henu.edu.cn）确认可正常访问，再返回此处重新绑定。",
    },
  ],
  [
    "STORE_CONFLICT",
    {
      defaultStage: "store_write",
      defaultReason: "account_changed",
      retryable: true,
      text: "绑定状态刚刚发生变化，本次保存未覆盖最新记录。",
      actionHint: "请刷新页面确认当前绑定状态后再试。",
    },
  ],
  [
    "STORE_WRITE_FAILED",
    {
      defaultStage: "store_write",
      defaultReason: "store_write_failed",
      retryable: true,
      text: "校园账号验证已通过，但保存绑定记录时失败。",
      actionHint: "请稍后重新点击绑定；若多次失败请携带排查编号联系维护人员。",
    },
  ],
  [
    "STORE_VERIFY_FAILED",
    {
      defaultStage: "store_verify",
      defaultReason: "store_verify_failed",
      retryable: true,
      text: "绑定记录已保存，但未能确认最新绑定状态。",
      actionHint: "请直接刷新页面确认是否已显示为“已绑定”，无需重复多次提交。",
    },
  ],
  [
    "BIND_FAILED",
    {
      defaultStage: "unknown",
      defaultReason: "unknown",
      retryable: true,
      text: "校园账号绑定未完成，请稍后重试。",
      actionHint: "请稍后再试；若反复出现，请携带排查编号联系维护人员排查。",
    },
  ],
  [
    "GATEWAY_UPSTREAM_UNAVAILABLE",
    {
      defaultStage: "unknown",
      defaultReason: "upstream_unavailable",
      retryable: true,
      text: "校园账号绑定服务暂时不可用，请稍后刷新页面查看绑定状态。",
      actionHint: "请稍等片刻后刷新页面或重新尝试；若持续不可用，请携带排查编号联系维护人员。",
    },
  ],
  [
    "INVALID_REQUEST",
    {
      defaultStage: "request",
      defaultReason: "invalid_input",
      retryable: false,
      text: "请检查学号和密码是否填写完整，再重新绑定。",
      actionHint: "请核对学号和密码是否已填写，确认无误后重新提交。",
    },
  ],
  [
    "ORIGIN_REJECTED",
    {
      defaultStage: "request",
      defaultReason: "access_denied",
      retryable: true,
      text: "绑定请求未通过验证，请刷新页面后重试。",
      actionHint: "请在 HENU Kit 当前页面刷新后重新提交绑定。",
    },
  ],
  [
    "PORTAL_NETWORK_ERROR",
    {
      defaultStage: "request",
      defaultReason: "connection_error",
      retryable: true,
      text: "网络连接失败，请检查网络后重试。",
      actionHint: "请确认当前网络畅通后重新点击绑定。",
    },
  ],
]);

const SAFE_REQUEST_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_-]{3,119}$/;

function isSafeRequestId(value: unknown): value is string {
  if (typeof value !== "string") return false;
  const trimmed = value.trim();
  return SAFE_REQUEST_ID_PATTERN.test(trimmed) && /[A-Za-z]/.test(trimmed);
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function pickString(sources: Array<Record<string, unknown> | null>, keys: string[]): string | undefined {
  for (const source of sources) {
    if (!source) continue;
    for (const key of keys) {
      const value = source[key];
      if (typeof value === "string" && value.trim()) return value.trim();
    }
  }
  return undefined;
}

function pickAllowed<T extends string>(
  allowlist: ReadonlySet<T>,
  sources: Array<Record<string, unknown> | null>,
  keys: string[]
): T | undefined {
  for (const source of sources) {
    if (!source) continue;
    for (const key of keys) {
      const value = source[key];
      if (typeof value === "string") {
        const trimmed = value.trim() as T;
        if (allowlist.has(trimmed)) return trimmed;
      }
    }
  }
  return undefined;
}

function pickBoolean(sources: Array<Record<string, unknown> | null>, key: string): boolean | undefined {
  for (const source of sources) {
    if (!source) continue;
    const value = source[key];
    if (typeof value === "boolean") return value;
  }
  return undefined;
}

function pickHttpStatus(sources: Array<Record<string, unknown> | null>, key: string): number | undefined {
  for (const source of sources) {
    if (!source) continue;
    const value = source[key];
    if (typeof value === "number" && Number.isInteger(value) && value >= 100 && value <= 599) {
      return value;
    }
  }
  return undefined;
}

export function campusBindFeedback(error: unknown): CampusBindFeedback {
  let code = "BIND_FAILED";
  let matchedCatalogFromServer = false;
  let topBody: Record<string, unknown> | null = null;
  let nestedBody: Record<string, unknown> | null = null;
  let httpStatus: number | undefined;
  let headerOrEnvelopeRequestId: string | undefined;

  if (error instanceof PortalNetworkError) {
    code = "PORTAL_NETWORK_ERROR";
    headerOrEnvelopeRequestId = error.requestId;
  } else if (error instanceof PortalHttpError) {
    httpStatus = error.status;
    headerOrEnvelopeRequestId = error.requestId;
    topBody = asRecord(error.body);
    nestedBody = asRecord(topBody?.error);
    const candidateCode =
      error.errorCode ?? pickString([nestedBody, topBody], ["code", "error_code"]);

    if (error.status === 429) {
      code = "RATE_LIMITED";
      matchedCatalogFromServer = !candidateCode || candidateCode === "RATE_LIMITED";
    } else if (candidateCode && CAMPUS_BIND_CATALOG.has(candidateCode)) {
      code = candidateCode;
      matchedCatalogFromServer = true;
    } else if (error.status && error.status >= 500) {
      code = "GATEWAY_UPSTREAM_UNAVAILABLE";
    }
  }

  const spec = CAMPUS_BIND_CATALOG.get(code)!;
  const sources = matchedCatalogFromServer ? [nestedBody, topBody] : [];

  const stage = pickAllowed(CAMPUS_BIND_STAGES, sources, ["stage"]) ?? spec.defaultStage;
  const reason = pickAllowed(CAMPUS_BIND_DETAIL_REASONS, sources, ["reason"]) ?? spec.defaultReason;
  const detailCode = pickAllowed(CAMPUS_BIND_DETAIL_REASONS, sources, ["detail_code"]) ?? reason;
  const retryable = pickBoolean(sources, "retryable") ?? spec.retryable;
  const resolvedHttpStatus = pickHttpStatus(sources, "http_status") ?? httpStatus;

  const rawRequestId =
    (matchedCatalogFromServer ? pickString(sources, ["request_id", "req_id"]) : undefined) ??
    headerOrEnvelopeRequestId;
  const requestId = isSafeRequestId(rawRequestId) ? rawRequestId.trim() : undefined;

  const redirectReason = pickAllowed(CAMPUS_BIND_REDIRECT_REASONS, sources, ["redirect_reason"]);
  const fromHost = pickAllowed(CAMPUS_BIND_HOST_LABELS, sources, ["from_host"]);
  const toHost = pickAllowed(CAMPUS_BIND_HOST_LABELS, sources, ["to_host"]);

  return {
    code,
    text: spec.text,
    actionHint: spec.actionHint,
    stage,
    reason,
    detailCode,
    retryable,
    ...(resolvedHttpStatus !== undefined ? { httpStatus: resolvedHttpStatus } : {}),
    ...(requestId ? { requestId } : {}),
    ...(redirectReason ? { redirectReason } : {}),
    ...(fromHost ? { fromHost } : {}),
    ...(toHost ? { toHost } : {}),
  };
}

const STAGE_LABELS: Readonly<Record<CampusBindStage, string>> = {
  request: "请求校验",
  store_read: "读取绑定状态",
  ids_form: "获取统一认证表单",
  ids_login: "统一认证登录",
  ids_submit: "提交统一认证",
  jw_login: "教务登录入口",
  jw_parameters: "解析教务参数",
  jw_redirect: "教务跳转",
  jw_submit: "提交教务登录",
  jw_verify: "核验教务状态",
  store_write: "保存绑定记录",
  store_verify: "确认绑定状态",
  unknown: "未分类阶段",
};

export function campusBindStageLabel(stage: CampusBindStage): string {
  return STAGE_LABELS[stage];
}

/**
 * Formats strictly closed-set, PII-free diagnostic fields for one-click copy.
 * Never includes student IDs, passwords, cookies, tickets, or raw URLs.
 */
export function formatCampusBindDiagnostics(feedback: CampusBindFeedback): string {
  const lines = [
    "HENU Kit 校园账号绑定排查信息",
    `error_code: ${feedback.code}`,
    `stage: ${feedback.stage}`,
    `reason: ${feedback.reason}`,
  ];
  if (feedback.detailCode && feedback.detailCode !== feedback.reason) {
    lines.push(`detail_code: ${feedback.detailCode}`);
  }
  if (feedback.redirectReason) {
    lines.push(`redirect_reason: ${feedback.redirectReason}`);
  }
  if (feedback.fromHost || feedback.toHost) {
    lines.push(`redirect_hosts: ${feedback.fromHost ?? "unknown"} -> ${feedback.toHost ?? "unknown"}`);
  }
  if (feedback.httpStatus !== undefined) {
    lines.push(`http_status: ${feedback.httpStatus}`);
  }
  lines.push(`retryable: ${feedback.retryable ? "true" : "false"}`);
  if (feedback.requestId) {
    lines.push(`request_id: ${feedback.requestId}`);
  }
  return lines.join("\n");
}

export function bindMcpCampusAccount(username: string, password: string) {
  return post<{ campus_account: McpCampusAccount }>("/campus-account/bind", { username, password });
}

export function unbindMcpCampusAccount() {
  return post<{ campus_account: McpCampusAccount }>("/campus-account/unbind", {});
}

export function createMcpToken(input: CreateMcpTokenInput) {
  return post<{ token: McpToken; plaintext_token: string }>("/tokens", input);
}

export function revokeMcpToken(tokenID: string) {
  return post<{ revoked: true; token: McpToken }>(`/tokens/${encodeURIComponent(tokenID)}/revoke`, {});
}

interface ElectricityCatalogEntry {
  retryable: boolean;
  text: string;
  actionHint: string;
}

const ELECTRICITY_ERROR_CATALOG: Record<string, ElectricityCatalogEntry> = {
  INVALID_REQUEST: {
    retryable: false,
    text: "请检查校区、楼栋、楼层和房号选择后重试。",
    actionHint: "请按顺序重新选择校区、楼栋、楼层和房间后再提交。",
  },
  ACCOUNT_UNBOUND: {
    retryable: false,
    text: "请先完成校园账号绑定，再绑定宿舍电表。",
    actionHint: "请先在上方“校园账号绑定”完成绑定，再回来选择宿舍。",
  },
  ELECTRICITY_ROOM_AMBIGUOUS: {
    retryable: false,
    text: "该房号对应多个楼层或表项，请补充楼层后重试。",
    actionHint: "请参考下列候选项核对楼层后重新选择。",
  },
  ELECTRICITY_ROOM_NOT_FOUND: {
    retryable: false,
    text: "房间目录中未找到对应宿舍，请重新选择。",
    actionHint: "请刷新楼层与房间列表后重新选择。",
  },
  ELECTRICITY_METER_TYPE_UNKNOWN: {
    retryable: false,
    text: "该楼栋暂无法区分空调表与照明表，本次绑定未完成。",
    actionHint: "请核对楼栋或去掉表型选项后按单表重新绑定。",
  },
  ELECTRICITY_VERIFY_FAILED: {
    retryable: true,
    text: "暂未能确认该宿舍电表可用，请核对房号或稍后重试。",
    actionHint: "请确认所选房间正确后重试一次；若仍失败请稍后再试。",
  },
  RATE_LIMITED: {
    retryable: true,
    text: "操作过于频繁，请等待片刻后再试。",
    actionHint: "请稍等一会儿再重新查询或绑定。",
  },
  ELECTRICITY_BUSY: {
    retryable: true,
    text: "电表查询通道正忙，请稍后重试。",
    actionHint: "当前查询较多，请等待几秒后重试。",
  },
  ELECTRICITY_NOT_CONFIGURED: {
    retryable: false,
    text: "宿舍电表查询暂未开通，不影响其他校园功能。",
    actionHint: "待电表查询开通后即可在此处绑定宿舍。",
  },
  ELECTRICITY_SESSION_EXPIRED: {
    retryable: true,
    text: "电表查询通道正在维护，无需重新绑定校园账号。",
    actionHint: "你的校园账号绑定不受影响，请稍后再回来重试。",
  },
  ELECTRICITY_ACCESS_DENIED: {
    retryable: true,
    text: "电表查询平台暂未开放选房或查询额度已受限，请稍后再试。",
    actionHint: "无需重新绑定校园账号，请稍等片刻后重试。",
  },
  GATEWAY_UPSTREAM_UNAVAILABLE: {
    retryable: true,
    text: "宿舍电表服务暂时不可用，请稍后重试。",
    actionHint: "请稍后刷新页面或重新尝试；校园账号和其他功能可正常使用。",
  },
};

function sanitizeElectricityCandidates(value: unknown): McpElectricityCandidate[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const out: McpElectricityCandidate[] = [];
  for (const item of value) {
    if (!item || typeof item !== "object") continue;
    const rec = item as Record<string, unknown>;
    const campus = typeof rec.campus === "string" ? rec.campus.trim() : "";
    const building = typeof rec.building === "string" ? rec.building.trim() : "";
    const room = typeof rec.room === "string" ? rec.room.trim() : "";
    const floor = typeof rec.floor === "string" ? rec.floor.trim() : "";
    if (!campus || !building || !room || campus.length > 64 || building.length > 96 || room.length > 64) {
      continue;
    }
    out.push({ campus, building, room, ...(floor && floor.length <= 32 ? { floor } : {}) });
    if (out.length === 6) break;
  }
  return out.length > 0 ? out : undefined;
}

export function electricityFeedback(error: unknown): McpElectricityFeedback {
  if (error instanceof PortalNetworkError) {
    return {
      code: "PORTAL_NETWORK_ERROR",
      text: "网络连接异常，请检查网络后重试。",
      actionHint: "请确认当前网络畅通后重新操作。",
      retryable: true,
    };
  }
  if (error instanceof PortalHttpError) {
    const topBody = asRecord(error.body);
    const nestedBody = asRecord(topBody?.error);
    const bodyCode = pickString([nestedBody, topBody], ["code", "error_code", "error"]);
    const rawCode =
      error.errorCode && Object.hasOwn(ELECTRICITY_ERROR_CATALOG, error.errorCode)
        ? error.errorCode
        : bodyCode ?? error.errorCode;
    const code = rawCode && Object.hasOwn(ELECTRICITY_ERROR_CATALOG, rawCode)
      ? rawCode
      : error.status === 429
        ? "RATE_LIMITED"
        : error.status === 404
          ? "ELECTRICITY_NOT_CONFIGURED"
          : "GATEWAY_UPSTREAM_UNAVAILABLE";
    const spec = ELECTRICITY_ERROR_CATALOG[code];
    const rawReqId = pickString([nestedBody, topBody], ["request_id", "req_id"]) ?? error.requestId;
    const requestId = isSafeRequestId(rawReqId) ? rawReqId.trim() : undefined;
    return {
      code,
      text: spec.text,
      actionHint: spec.actionHint,
      retryable: spec.retryable,
      ...(requestId ? { requestId } : {}),
      ...(code === "ELECTRICITY_ROOM_AMBIGUOUS"
        ? { candidates: sanitizeElectricityCandidates(nestedBody?.candidates ?? topBody?.candidates) }
        : {}),
    };
  }
  const fallback = ELECTRICITY_ERROR_CATALOG.GATEWAY_UPSTREAM_UNAVAILABLE;
  return {
    code: "GATEWAY_UPSTREAM_UNAVAILABLE",
    text: fallback.text,
    actionHint: fallback.actionHint,
    retryable: fallback.retryable,
  };
}

export function getMcpElectricity(signal?: AbortSignal) {
  return apiFetchRequired<McpElectricitySummary>(`${PATH}/electricity`, { ...privateRequest, signal });
}

export function getMcpElectricityCatalog(
  params: {
    level: McpElectricityCatalogLevel;
    area_id?: string;
    build_id?: string;
    level_id?: string;
  },
  signal?: AbortSignal,
) {
  const query = new URLSearchParams({ level: params.level });
  if (params.area_id) query.set("area_id", params.area_id);
  if (params.build_id) query.set("build_id", params.build_id);
  if (params.level_id) query.set("level_id", params.level_id);
  return apiFetchRequired<McpElectricityCatalogResponse>(
    `${PATH}/electricity/catalog?${query.toString()}`,
    { ...privateRequest, signal },
  );
}

export function bindMcpElectricity(input: McpElectricityBindInput) {
  return post<{ electricity: McpElectricitySummary; message: string }>("/electricity/bind", input);
}

export function unbindMcpElectricity() {
  return post<{ electricity: McpElectricitySummary }>("/electricity/unbind", {});
}
