import { consoleRequest, readConsoleJSON } from "./console-session";
import type { ConsoleAccountMembership, ConsoleMembershipAccountSummary, ConsolePointLedgerEntry, PlatformOperationsInboxItem } from "./console-gateway";

export interface CatalogCourse {
  id: string;
  code: string;
  name: string;
  department: string;
  version: number;
  status: "active" | "archived";
}
export interface CatalogMaterial {
  id: string;
  course_id: string;
  course_name?: string;
  title: string;
  type: string;
  description?: string;
  access_level: string;
  source_note?: string;
  version: number;
  status: "draft" | "pending_review" | "published" | "archived";
}
export interface CatalogCorrection {
  id: string;
  material_title?: string;
  title?: string;
  reason: string;
  description: string;
  status: "open" | "in_progress" | "resolved" | "dismissed";
  resolution_note?: string;
  version: number;
}
export interface CatalogWorkspace {
  degraded: boolean;
  courses: CatalogCourse[];
  materials: CatalogMaterial[];
  submissions: CatalogMaterial[];
  corrections: CatalogCorrection[];
  releases?: { release_id: string; state: string; activated_at: string; snapshot_count: number }[];
  download_stats?: { total_starts: number; last_24h_starts: number };
}
export interface CatalogReadiness {
  management: "ready" | "not_ready";
  reason: string;
  checked_at: string;
  /** Optional Stage 4C gate until the Gateway readiness contract is regenerated. */
  change_requests_ready?: boolean;
  capabilities: {
    workspace: boolean;
    commands: boolean;
    operation_results: boolean;
    courses_write?: boolean;
    materials_write?: boolean;
    review?: boolean;
    publish?: boolean;
    releases_read?: boolean;
  };
}
export type CatalogCommand = {
  kind: "course_create" | "course_update" | "material_create" | "material_update" | "submission_approve" | "submission_reject" | "correction_resolve";
  resource_id?: string;
  expected_version?: string;
  payload: Record<string, string>;
};
export interface CareerWorkspace {
  job_source_enabled: boolean;
  ai_mode: string;
  generated_at: string;
  counts: Record<"profiles" | "searches_total" | "searches_queued" | "searches_running" | "searches_completed" | "searches_failed" | "extractions_total" | "digests_pending" | "digests_sent", number>;
  searches: { id: string; status: string; stage: string; source_count: number; job_count: number; matched_count: number; created_at: string }[];
  extractions: { id: string; status: string; created_at: string; completed_at: string | null }[];
  digest_deliveries: { search_id: string; status: string; attempted_at: string | null; updated_at: string }[];
}
export interface CampusModerationItem {
  id: string;
  type: "help" | "sell";
  category: string;
  title: string;
  desc: string;
  price: number;
  status: "open" | "ongoing" | "done" | "hidden";
  moderation_note: string;
  version: number;
  updated_at: string;
}
export interface CampusModerationMessage {
  id: string;
  item_id: string;
  item_title?: string;
  text: string;
  hidden: boolean;
  created_at: string;
}
export interface CampusWorkspace {
  counts: Record<"open" | "ongoing" | "done" | "hidden" | "messages_total" | "messages_hidden" | "exchanges_total" | "exchanges_accepted", number>;
  items: CampusModerationItem[];
  messages: CampusModerationMessage[];
}

async function readWorkspace<T>(path: string, signal?: AbortSignal): Promise<ExtensionReadResult<T>> {
  try {
    const response = await consoleRequest(path, { signal, credentials: "same-origin", cache: "no-store" });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const data = unwrapData<T>(await safeJson(response));
    return data ? { state: "authenticated", data } : { state: "unavailable" };
  } catch {
    return { state: "unavailable" };
  }
}

async function submitWorkspaceCommand<T>(path: string, body?: object, key?: string): Promise<ExtensionWriteResult<T>> {
  try {
    const headers = new Headers();
    if (body) headers.set("Content-Type", "application/json");
    if (key) headers.set("Idempotency-Key", key);
    const response = await consoleRequest(path, { method: "POST", credentials: "same-origin", headers, body: body && JSON.stringify(body) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 409) return { state: "conflict" };
    if (response.status === 400) return { state: "invalid" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const data = unwrapData<T>(await safeJson(response));
    return data ? { state: "succeeded", data } : { state: "unavailable" };
  } catch {
    return { state: "unavailable" };
  }
}

export const readCatalogWorkspace = (signal?: AbortSignal) => readWorkspace<CatalogWorkspace>("/api/v1/library", signal);
export async function readCatalogReadiness(signal?: AbortSignal): Promise<ExtensionReadResult<CatalogReadiness>> {
  const result = await readWorkspace<CatalogReadiness>("/api/v1/library/readiness", signal);
  if (result.state === "authenticated" && ((result.data.management !== "ready" && result.data.management !== "not_ready") || !result.data.capabilities)) {
    return { state: "unavailable" };
  }
  return result;
}
export const writeCatalog = (command: CatalogCommand, key: string) => submitWorkspaceCommand<{ state: "succeeded"; version: number }>("/api/v1/library/commands", command, key);
export const readCareerWorkspace = (signal?: AbortSignal) => readWorkspace<CareerWorkspace>("/api/v1/career/workspace", signal);
export const retryCareerDigest = (id: string, key: string) => submitWorkspaceCommand<{ status: "retry" }>(`/api/v1/career/searches/${encodeURIComponent(id)}/retry-digest`, undefined, key);
export const readCampusWorkspace = (signal?: AbortSignal) => readWorkspace<CampusWorkspace>("/api/v1/campus/workspace", signal);
export const moderateCampusItem = (id: string, input: { expected_version: number; action: "hide" | "restore" | "close"; note?: string }) => submitWorkspaceCommand<{ id: string; status: string; version: number }>(`/api/v1/campus/items/${encodeURIComponent(id)}/moderate`, input);
export const moderateCampusMessage = (id: string, input: { action: "hide" | "restore"; note?: string }) => submitWorkspaceCommand<{ id: string; hidden: boolean }>(`/api/v1/campus/messages/${encodeURIComponent(id)}/moderate`, input);

export const workspaceWriteFeedback = {
  signed_out: "登录已过期，请重新登录。",
  denied: "你的账号没有此操作权限。",
  conflict: "记录已变更，请刷新后再试。",
  invalid: "提交内容有误，请检查后重试。",
  not_found: "未找到该记录，请刷新列表。",
  unavailable: "暂时无法确认操作结果，请稍后重试。",
} as const;

/**
 * Phase 2 扩展管理客户端：
 * 对接 Notice 来源列表、Platform 角色目录与待办流转、Account 积分只读余额/流水、
 * 以及会员订单查询/关单/退款接口（保持自动生成的 console-gateway.ts 只读不被手改）。
 */

export interface ConsoleNoticeSourceDetail {
  id: string;
  code: string;
  name: string;
  canonical_url?: string;
  created_at?: string;
}

export interface ConsoleRoleCatalogEntry {
  code: string;
  display_name: string;
  permissions: string[];
}

export interface ConsolePointsAccountDetail {
  balance: number;
  entries: ConsolePointLedgerEntry[];
}

export interface ConsoleMembershipRefundSummary {
  id: string;
  status: string;
  amount_cents: number;
  created_at?: string;
}

export interface ConsoleMembershipOrderItem {
  id: string;
  user_id?: string;
  display_name?: string;
  email?: string;
  plan: string;
  amount_cents: number;
  status: "created" | "pending_payment" | "paid" | "closed" | "refunded" | string;
  version: number;
  created_at: string;
  updated_at: string;
  paid_at?: string | null;
  closed_at?: string | null;
  refunded_at?: string | null;
  latest_refund?: ConsoleMembershipRefundSummary | null;
}

export type ExtensionReadResult<T> =
  | { state: "authenticated"; data: T }
  | { state: "signed_out" | "denied" | "not_found" | "unavailable" };

export type ExtensionWriteResult<T = Record<string, unknown>> =
  | { state: "succeeded"; data: T }
  | {
      state: "signed_out" | "denied" | "conflict" | "invalid" | "not_found" | "unavailable";
      code?: string;
      message?: string;
    };

async function safeJson(response: Response): Promise<unknown> {
  try {
    return await readConsoleJSON(response);
  } catch {
    return undefined;
  }
}

function unwrapData<T>(payload: unknown): T | undefined {
  if (!payload || typeof payload !== "object") return undefined;
  if ("data" in payload) {
    return (payload as { data: T }).data;
  }
  return payload as T;
}

function extractMessage(payload: unknown): string | undefined {
  if (!payload || typeof payload !== "object") return undefined;
  const obj = payload as { error?: { message?: unknown }; message?: unknown };
  if (typeof obj.error?.message === "string" && obj.error.message.trim()) return obj.error.message.trim();
  if (typeof obj.message === "string" && obj.message.trim()) return obj.message.trim();
  return undefined;
}

function extractErrorCode(payload: unknown): string | undefined {
  if (!payload || typeof payload !== "object") return undefined;
  const obj = payload as { error?: { code?: unknown }; code?: unknown };
  if (typeof obj.error?.code === "string" && obj.error.code.trim()) return obj.error.code.trim();
  if (typeof obj.code === "string" && obj.code.trim()) return obj.code.trim();
  return undefined;
}

export async function fetchNoticeSources(
  options: { signal?: AbortSignal } = {},
): Promise<ExtensionReadResult<ConsoleNoticeSourceDetail[]>> {
  try {
    const response = await consoleRequest("/api/v1/notices/sources", {
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      signal: options.signal,
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const payload = await safeJson(response);
    const data = unwrapData<{ sources?: ConsoleNoticeSourceDetail[] }>(payload);
    if (!data || !Array.isArray(data.sources)) return { state: "unavailable" };
    return { state: "authenticated", data: data.sources };
  } catch {
    return { state: "unavailable" };
  }
}

export async function fetchPlatformRoles(
  options: { signal?: AbortSignal } = {},
): Promise<ExtensionReadResult<ConsoleRoleCatalogEntry[]>> {
  try {
    const response = await consoleRequest("/api/v1/operations/roles", {
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      signal: options.signal,
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const payload = await safeJson(response);
    const data = unwrapData<{ roles?: ConsoleRoleCatalogEntry[] }>(payload);
    if (!data || !Array.isArray(data.roles)) return { state: "unavailable" };
    return { state: "authenticated", data: data.roles };
  } catch {
    return { state: "unavailable" };
  }
}

export async function updatePlatformInboxItem(
  itemId: string,
  input: {
    expected_version: number;
    status?: "open" | "in_progress" | "blocked" | "resolved" | "cancelled" | "archived";
    priority?: "low" | "normal" | "high" | "urgent";
    source_product_code?: string;
    source_resource_type?: string;
    source_resource_id?: string;
  },
  idempotencyKey: string,
): Promise<ExtensionWriteResult<PlatformOperationsInboxItem>> {
  try {
    const response = await consoleRequest(
      `/api/v1/operations/inbox/${encodeURIComponent(itemId)}/updates`,
      {
        method: "POST",
        credentials: "same-origin",
        headers: {
          Accept: "application/json",
          "Content-Type": "application/json",
          "Idempotency-Key": idempotencyKey,
        },
        body: JSON.stringify(input),
      },
    );
    const payload = await safeJson(response);
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 409) return { state: "conflict", message: extractMessage(payload) };
    if (response.status === 400) return { state: "invalid", message: extractMessage(payload) };
    if (!response.ok) return { state: "unavailable", message: extractMessage(payload) };
    const data = unwrapData<{ item?: PlatformOperationsInboxItem } | PlatformOperationsInboxItem>(payload);
    const item = data && typeof data === "object" && "item" in data && data.item ? data.item : (data as PlatformOperationsInboxItem);
    return item ? { state: "succeeded", data: item } : { state: "unavailable" };
  } catch {
    return { state: "unavailable" };
  }
}

export async function fetchAccountPointsDetail(
  userId: string,
  limit = 20,
): Promise<ExtensionReadResult<ConsolePointsAccountDetail>> {
  try {
    const response = await consoleRequest(
      `/api/v1/account/points/${encodeURIComponent(userId)}?limit=${encodeURIComponent(String(limit))}`,
      {
        credentials: "same-origin",
        headers: { Accept: "application/json" },
      },
    );
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const payload = await safeJson(response);
    const data = unwrapData<ConsolePointsAccountDetail>(payload);
    if (!data || typeof data.balance !== "number" || !Array.isArray(data.entries)) {
      return { state: "unavailable" };
    }
    return { state: "authenticated", data };
  } catch {
    return { state: "unavailable" };
  }
}

export interface ConsoleMembershipSummary {
  lifetime_total: number;
  paid_lifetime_total: number;
  operator_granted_total: number;
  free_total: number;
}

export interface ConsoleMembershipDirectoryItem extends ConsoleAccountMembership {
  user_id: string;
  source: string;
  updated_at: string;
  display_name?: string;
  email?: string;
  status?: ConsoleMembershipAccountSummary["status"];
}

export interface ConsoleMembershipDirectory {
  summary: ConsoleMembershipSummary;
  items: ConsoleMembershipDirectoryItem[];
  total: number;
  limit: number;
  offset: number;
}

export type MembershipDirectoryParams = {
  plan?: ConsoleAccountMembership["plan"];
  limit?: number;
  offset?: number;
};

export async function fetchAccountMemberships(
  params: MembershipDirectoryParams = {},
  signal?: AbortSignal,
): Promise<ExtensionReadResult<ConsoleMembershipDirectory>> {
  try {
    const query = new URLSearchParams();
    if (params.plan !== undefined) query.set("plan", params.plan);
    if (params.limit !== undefined) query.set("limit", String(params.limit));
    if (params.offset !== undefined) query.set("offset", String(params.offset));
    const qs = query.toString();
    const response = await consoleRequest(`/api/v1/account/memberships${qs ? `?${qs}` : ""}`, {
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      signal,
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const data = unwrapData<ConsoleMembershipDirectory>(await safeJson(response));
    if (!data?.summary || !Array.isArray(data.items) || ![
      data.summary.lifetime_total, data.summary.paid_lifetime_total,
      data.summary.operator_granted_total, data.summary.free_total,
      data.total, data.limit, data.offset,
    ].every((value) => Number.isSafeInteger(value) && value >= 0) || data.limit < 1) {
      return { state: "unavailable" };
    }
    return { state: "authenticated", data };
  } catch {
    return { state: "unavailable" };
  }
}

export async function fetchAccountMembershipOrders(
  params: { status?: string; limit?: number } = {},
): Promise<ExtensionReadResult<ConsoleMembershipOrderItem[]>> {
  try {
    const query = new URLSearchParams();
    if (params.status && params.status !== "all") query.set("status", params.status);
    if (params.limit) query.set("limit", String(params.limit));
    const qs = query.toString();
    const response = await consoleRequest(
      `/api/v1/account/membership-orders${qs ? `?${qs}` : ""}`,
      {
        credentials: "same-origin",
        headers: { Accept: "application/json" },
      },
    );
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const payload = await safeJson(response);
    const data = unwrapData<{ orders?: ConsoleMembershipOrderItem[] }>(payload);
    if (!data || !Array.isArray(data.orders)) return { state: "unavailable" };
    return { state: "authenticated", data: data.orders };
  } catch {
    return { state: "unavailable" };
  }
}

export async function closeAccountMembershipOrder(
  orderId: string,
  input: { expected_version: number; reason: string },
  idempotencyKey: string,
): Promise<ExtensionWriteResult<{ order: ConsoleMembershipOrderItem }>> {
  try {
    const response = await consoleRequest(
      `/api/v1/account/membership-orders/${encodeURIComponent(orderId)}/closures`,
      {
        method: "POST",
        credentials: "same-origin",
        headers: {
          Accept: "application/json",
          "Content-Type": "application/json",
          "Idempotency-Key": idempotencyKey,
        },
        body: JSON.stringify(input),
      },
    );
    const payload = await safeJson(response);
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 409) return { state: "conflict", message: extractMessage(payload) };
    if (response.status === 400) return { state: "invalid", message: extractMessage(payload) };
    if (!response.ok) return { state: "unavailable", message: extractMessage(payload) };
    const data = unwrapData<{ order: ConsoleMembershipOrderItem }>(payload);
    return data?.order ? { state: "succeeded", data } : { state: "unavailable" };
  } catch {
    return { state: "unavailable" };
  }
}

export async function refundAccountMembershipOrder(
  orderId: string,
  input: { expected_version: number; reason: string },
  idempotencyKey: string,
): Promise<
  ExtensionWriteResult<{
    order: ConsoleMembershipOrderItem;
    refund: ConsoleMembershipRefundSummary;
  }>
> {
  try {
    const response = await consoleRequest(
      `/api/v1/account/membership-orders/${encodeURIComponent(orderId)}/refunds`,
      {
        method: "POST",
        credentials: "same-origin",
        headers: {
          Accept: "application/json",
          "Content-Type": "application/json",
          "Idempotency-Key": idempotencyKey,
        },
        body: JSON.stringify(input),
      },
    );
    const payload = await safeJson(response);
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 409) return { state: "conflict", message: extractMessage(payload) };
    if (response.status === 400) return { state: "invalid", message: extractMessage(payload) };
    if (!response.ok) return { state: "unavailable", message: extractMessage(payload) };
    const data = unwrapData<{
      order: ConsoleMembershipOrderItem;
      refund: ConsoleMembershipRefundSummary;
    }>(payload);
    return data?.order && data?.refund ? { state: "succeeded", data } : { state: "unavailable" };
  } catch {
    return { state: "unavailable" };
  }
}

export async function fetchAccountMembershipOrderRefund(
  orderId: string,
  refundId: string,
): Promise<
  ExtensionReadResult<{
    order: ConsoleMembershipOrderItem;
    refund: ConsoleMembershipRefundSummary;
  }>
> {
  try {
    const response = await consoleRequest(
      `/api/v1/account/membership-orders/${encodeURIComponent(orderId)}/refunds/${encodeURIComponent(refundId)}`,
      {
        credentials: "same-origin",
        headers: { Accept: "application/json" },
      },
    );
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const payload = await safeJson(response);
    const data = unwrapData<{
      order: ConsoleMembershipOrderItem;
      refund: ConsoleMembershipRefundSummary;
    }>(payload);
    return data?.order && data?.refund ? { state: "authenticated", data } : { state: "unavailable" };
  } catch {
    return { state: "unavailable" };
  }
}

export type LibrarySubmissionStatus =
  | "uploading"
  | "pending_review"
  | "pr_creating"
  | "pr_open"
  | "published"
  | "rejected"
  | "withdrawn"
  | "pr_failed";

export type LibraryMaterialType =
  | "handout"
  | "exam"
  | "slides"
  | "exercise"
  | "answer"
  | "note"
  | "textbook";

export type LibrarySubmissionSourceType =
  | "teacher-courseware"
  | "teacher-handout"
  | "course-group"
  | "student-recall"
  | "community-note"
  | "personal-note"
  | "doc-converted"
  | "other";

export type LibrarySubmissionLicenseStatus =
  | "learning-reference"
  | "public-review-only"
  | "authorized-redistribution";

export type LibrarySubmissionReviewStatus = "basic-reviewed" | "verified";

export interface ConsoleLibrarySubmission {
  id: string;
  submitter_user_id: string;
  status: LibrarySubmissionStatus;
  subject: string;
  material_type: LibraryMaterialType;
  title: string;
  proposed_filename: string;
  original_filename: string;
  content_type: string;
  year?: string;
  college?: string;
  byte_size: number;
  sha256: string;
  oss_object_key: string;
  attribution_mode: "named" | "anonymous";
  attribution_role: "collector" | "author";
  public_display_name: string;
  source_type: LibrarySubmissionSourceType;
  source_note: string;
  license_status: LibrarySubmissionLicenseStatus;
  review_status?: LibrarySubmissionReviewStatus | null;
  no_pii_confirmed: boolean;
  copyright_confirmed: boolean;
  reviewer_user_id?: string | null;
  review_note?: string | null;
  reviewed_at?: string | null;
  github_pr_number?: number | null;
  github_pr_url?: string | null;
  github_branch?: string | null;
  pr_error?: string | null;
  published_release_id?: string | null;
  published_material_id?: string | null;
  published_at?: string | null;
  season_id?: string | null;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface LibrarySubmissionDownloadGrant {
  method: string;
  location?: string;
  download_url?: string;
  expires_at: string;
}

export interface ApproveLibrarySubmissionInput {
  version: number;
  subject?: string;
  material_type?: LibraryMaterialType;
  title?: string;
  proposed_filename?: string;
  year?: string;
  college?: string;
  source_type?: LibrarySubmissionSourceType;
  source_note?: string;
  license_status?: LibrarySubmissionLicenseStatus;
  review_status?: LibrarySubmissionReviewStatus;
  review_note?: string;
}

export type LibraryContributionSeasonStatus = "draft" | "active" | "ended";

export interface LibraryContributionSeason {
  id: string;
  slug: string;
  name: string;
  starts_at: string;
  ends_at: string;
  prize_summary: string;
  claim_guidance: string;
  status: LibraryContributionSeasonStatus;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface CreateLibraryContributionSeasonInput {
  slug: string;
  name: string;
  starts_at: string;
  ends_at: string;
  prize_summary?: string;
  claim_guidance?: string;
  status: LibraryContributionSeasonStatus;
}

export interface UpdateLibraryContributionSeasonInput {
  version: number;
  name?: string;
  starts_at?: string;
  ends_at?: string;
  prize_summary?: string;
  claim_guidance?: string;
  status?: LibraryContributionSeasonStatus;
}

async function requestExtensionWrite<T>(
  path: string,
  options: {
    method: "POST" | "PATCH";
    body?: object;
    idempotencyKey?: string;
    validate?: (data: T | undefined) => boolean;
  },
): Promise<ExtensionWriteResult<T>> {
  try {
    const headers = new Headers({ Accept: "application/json" });
    if (options.body !== undefined) headers.set("Content-Type", "application/json");
    if (options.idempotencyKey) headers.set("Idempotency-Key", options.idempotencyKey);
    const response = await consoleRequest(path, {
      method: options.method,
      credentials: "same-origin",
      headers,
      body: options.body !== undefined ? JSON.stringify(options.body) : undefined,
    });
    const payload = await safeJson(response);
    const code = extractErrorCode(payload);
    const message = extractMessage(payload);
    if (response.status === 401) return { state: "signed_out", code, message };
    if (response.status === 403) return { state: "denied", code, message };
    if (response.status === 404) return { state: "not_found", code, message };
    if (response.status === 409) return { state: "conflict", code, message };
    if (response.status === 400) return { state: "invalid", code, message };
    if (!response.ok) return { state: "unavailable", code, message };
    const data = unwrapData<T>(payload);
    const valid = options.validate ? options.validate(data) : Boolean(data);
    return valid && data ? { state: "succeeded", data } : { state: "unavailable" };
  } catch {
    return { state: "unavailable" };
  }
}

export async function fetchLibrarySubmissions(
  params: { status?: LibrarySubmissionStatus | "all"; limit?: number; signal?: AbortSignal } = {},
): Promise<ExtensionReadResult<ConsoleLibrarySubmission[]>> {
  try {
    const query = new URLSearchParams();
    if (params.status && params.status !== "all") query.set("status", params.status);
    if (params.limit) query.set("limit", String(params.limit));
    const qs = query.toString();
    const response = await consoleRequest(`/api/v1/library/submissions${qs ? `?${qs}` : ""}`, {
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      cache: "no-store",
      signal: params.signal,
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const data = unwrapData<{ submissions?: ConsoleLibrarySubmission[] }>(await safeJson(response));
    if (!data || !Array.isArray(data.submissions)) return { state: "unavailable" };
    return { state: "authenticated", data: data.submissions };
  } catch {
    return { state: "unavailable" };
  }
}

export async function fetchLibrarySubmissionDetail(
  submissionId: string,
  signal?: AbortSignal,
): Promise<ExtensionReadResult<ConsoleLibrarySubmission>> {
  try {
    const response = await consoleRequest(
      `/api/v1/library/submissions/${encodeURIComponent(submissionId)}`,
      {
        credentials: "same-origin",
        headers: { Accept: "application/json" },
        cache: "no-store",
        signal,
      },
    );
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const data = unwrapData<ConsoleLibrarySubmission>(await safeJson(response));
    if (!data || typeof data.id !== "string") return { state: "unavailable" };
    return { state: "authenticated", data };
  } catch {
    return { state: "unavailable" };
  }
}

export function createLibrarySubmissionDownloadGrant(
  submissionId: string,
): Promise<ExtensionWriteResult<LibrarySubmissionDownloadGrant>> {
  return requestExtensionWrite<LibrarySubmissionDownloadGrant>(
    `/api/v1/library/submissions/${encodeURIComponent(submissionId)}/download-grant`,
    {
      method: "POST",
      validate: (data) =>
        Boolean(data && (typeof data.location === "string" || typeof data.download_url === "string")),
    },
  );
}

export function approveLibrarySubmission(
  submissionId: string,
  input: ApproveLibrarySubmissionInput,
  idempotencyKey: string,
): Promise<ExtensionWriteResult<ConsoleLibrarySubmission>> {
  return requestExtensionWrite<ConsoleLibrarySubmission>(
    `/api/v1/library/submissions/${encodeURIComponent(submissionId)}/approve`,
    {
      method: "POST",
      body: input,
      idempotencyKey,
      validate: (data) => Boolean(data && typeof data.id === "string"),
    },
  );
}

export function rejectLibrarySubmission(
  submissionId: string,
  input: { version: number; review_note: string },
  idempotencyKey: string,
): Promise<ExtensionWriteResult<ConsoleLibrarySubmission>> {
  return requestExtensionWrite<ConsoleLibrarySubmission>(
    `/api/v1/library/submissions/${encodeURIComponent(submissionId)}/reject`,
    {
      method: "POST",
      body: input,
      idempotencyKey,
      validate: (data) => Boolean(data && typeof data.id === "string"),
    },
  );
}

export function retryLibrarySubmissionPR(
  submissionId: string,
  input: { version: number },
  idempotencyKey: string,
): Promise<ExtensionWriteResult<ConsoleLibrarySubmission>> {
  return requestExtensionWrite<ConsoleLibrarySubmission>(
    `/api/v1/library/submissions/${encodeURIComponent(submissionId)}/retry-pr`,
    {
      method: "POST",
      body: input,
      idempotencyKey,
      validate: (data) => Boolean(data && typeof data.id === "string"),
    },
  );
}

export async function fetchLibraryContributionSeasons(
  signal?: AbortSignal,
): Promise<ExtensionReadResult<LibraryContributionSeason[]>> {
  try {
    const response = await consoleRequest("/api/v1/library/contribution-seasons", {
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      cache: "no-store",
      signal,
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const data = unwrapData<{ seasons?: LibraryContributionSeason[] }>(await safeJson(response));
    if (!data || !Array.isArray(data.seasons)) return { state: "unavailable" };
    return { state: "authenticated", data: data.seasons };
  } catch {
    return { state: "unavailable" };
  }
}

export function createLibraryContributionSeason(
  input: CreateLibraryContributionSeasonInput,
  idempotencyKey: string,
): Promise<ExtensionWriteResult<LibraryContributionSeason>> {
  return requestExtensionWrite<LibraryContributionSeason>("/api/v1/library/contribution-seasons", {
    method: "POST",
    body: input,
    idempotencyKey,
    validate: (data) => Boolean(data && typeof data.id === "string"),
  });
}

export function updateLibraryContributionSeason(
  seasonId: string,
  input: UpdateLibraryContributionSeasonInput,
  idempotencyKey: string,
): Promise<ExtensionWriteResult<LibraryContributionSeason>> {
  return requestExtensionWrite<LibraryContributionSeason>(
    `/api/v1/library/contribution-seasons/${encodeURIComponent(seasonId)}`,
    {
      method: "PATCH",
      body: input,
      idempotencyKey,
      validate: (data) => Boolean(data && typeof data.id === "string"),
    },
  );
}
