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
  tokens: McpToken[] | null;
  recent_calls: McpCall[] | null;
}

export type McpAccess = McpAccessSnapshot | (McpPublicLinks & { configured: false });

export interface CreateMcpTokenInput {
  label: string;
  scopes: McpScope[];
  ttl_days: number;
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

// Keep bind feedback local even if a proxy returns an unsafe message or code.
const bindMessages = new Map([
  ["RATE_LIMITED", "操作过于频繁，请稍后再试。"],
  ["BIND_INVALID_INPUT", "请填写有效的学号和校园账号密码。"],
  ["STORE_READ_FAILED", "无法读取已有绑定，请稍后重试。"],
  ["IDS_LOGIN_FAILED", "统一认证未完成，请稍后重试。"],
  ["IDS_PROTOCOL_ERROR", "无法识别统一认证登录页，请联系维护人员。"],
  ["IDS_REDIRECT_FAILED", "统一认证跳转异常，请联系维护人员。"],
  ["IDS_CAPTCHA_REQUIRED", "统一认证需要验证码，请先在学校登录页完成验证。"],
  ["IDS_MFA_REQUIRED", "统一认证需要二次验证，请先在学校登录页完成验证。"],
  ["IDS_INVALID_CREDENTIALS", "学号或密码不正确，请核对学校统一认证的账号和密码后重试。"],
  ["IDS_ACCOUNT_LOCKED", "校园账号已锁定，请先联系学校解锁。"],
  ["IDS_RATE_LIMITED", "统一认证尝试过于频繁，请稍后再试。"],
  ["IDS_ACCESS_DENIED", "统一认证拒绝访问，请联系学校确认访问限制。"],
  ["IDS_UPSTREAM_TIMEOUT", "统一认证响应超时，请稍后查看绑定状态。"],
  ["IDS_UPSTREAM_UNAVAILABLE", "统一认证暂时无法连接，请稍后再试。"],
  ["IDS_TLS_ERROR", "无法验证统一认证的安全连接，请联系维护人员。"],
  ["IDS_RESULT_UNKNOWN", "无法确认统一认证提交结果，请稍后查看绑定状态。"],
  ["JW_LOGIN_FAILED", "教务登录未完成，请稍后重试。"],
  ["JW_PROTOCOL_ERROR", "无法识别教务登录页面或参数，请联系维护人员。"],
  ["JW_CAPTCHA_REQUIRED", "教务登录需要验证码，请先在教务系统完成验证。"],
  ["JW_INVALID_CREDENTIALS", "教务系统提示账号或密码错误，请核对后重试。"],
  ["JW_UPSTREAM_TIMEOUT", "教务系统响应超时，请稍后查看绑定状态。"],
  ["JW_UPSTREAM_UNAVAILABLE", "教务系统暂时不可用，请稍后再试。"],
  ["JW_TLS_ERROR", "无法验证教务系统的安全连接，请联系维护人员。"],
  ["JW_REDIRECT_FAILED", "未能完成教务系统登录跳转，请稍后重试。"],
  ["JW_RESULT_UNKNOWN", "无法确认教务登录结果，请稍后查看绑定状态。"],
  ["JW_SESSION_INVALID", "未能确认本人的教务登录状态，请重新登录。"],
  ["STORE_CONFLICT", "绑定状态已变化，请刷新页面后重试。"],
  ["STORE_WRITE_FAILED", "校园账号绑定保存失败，请稍后重试。"],
  ["STORE_VERIFY_FAILED", "未能确认绑定是否已保存，请刷新页面查看绑定状态。"],
  ["BIND_FAILED", "校园账号绑定未完成，请稍后重试。若仍失败，请附上错误码反馈。"],
  ["GATEWAY_UPSTREAM_UNAVAILABLE", "校园账号绑定服务暂时不可用，请稍后刷新页面查看绑定状态。"],
  ["INVALID_REQUEST", "请检查学号和密码是否填写完整，再重新绑定。"],
  ["ORIGIN_REJECTED", "绑定请求未通过验证，请刷新页面后重试。"],
  ["PORTAL_NETWORK_ERROR", "网络连接失败，请检查网络后重试。"],
]);

export function campusBindFeedback(error: unknown) {
  let code = "BIND_FAILED";
  if (error instanceof PortalNetworkError) {
    code = "PORTAL_NETWORK_ERROR";
  } else if (error instanceof PortalHttpError) {
    if (error.status === 429) code = "RATE_LIMITED";
    else if (error.errorCode && bindMessages.has(error.errorCode)) code = error.errorCode;
    else if (error.status && error.status >= 500) code = "GATEWAY_UPSTREAM_UNAVAILABLE";
  }
  return { code, text: bindMessages.get(code)! };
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
