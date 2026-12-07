import { apiFetchRequired } from "./client";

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
