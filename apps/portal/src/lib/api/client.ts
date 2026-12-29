/**
 * Portal Gateway / Portal API client.
 *
 * - When NEXT_PUBLIC_PORTAL_GATEWAY_URL is set, all calls go to the real backend.
 * - In production or when NEXT_PUBLIC_PORTAL_REQUIRE_GATEWAY=1, missing URL throws
 *   and fetch failures are never treated as success.
 * - Mock fallback is only for local dev when NEXT_PUBLIC_PORTAL_ALLOW_MOCK=1.
 */

import {
  allowMock,
  assertGatewayConfigured,
  gatewayUrlRaw,
  hasGatewayConfigured,
  requireGateway,
} from "./env";
import { gatewayUserMessage } from "./gateway-errors";
import type {
  AccountCreateTicketInput,
  AccountMembershipOrderResponse,
  AccountMembershipOrdersResponse,
  AccountMembershipResponse,
  AccountNotificationResponse,
  AccountNotificationsResponse,
  AccountPointsResponse,
  AccountSummaryResponse,
	AccountTicketDetailResponse,
	AccountTicketFollowUpInput,
	AccountTicketResponse,
	AccountTicketsResponse,
	CampusItemListResponse,
	CampusItemDetailResponse,
  CategoryListResponse,
  ErrorEnvelope,
  FavoritesOverviewResponse,
  FavoriteListResponse,
  FavoriteWriteResponse,
  PracticeReviewQuestionsResponse,
  PracticeReviewSource,
  FoodPostDetailResponse,
  FoodPostListResponse,
  LibraryCoursesResponse,
  LibraryMaterialCountsResponse,
  MaterialDetailResponse,
  MaterialListResponse,
  NoticeListResponse,
  PersonalPracticeStatsEnvelope,
  PortalLibrarySubmissionFinalizeInput,
  PortalLibrarySubmissionResponse,
  PortalLibrarySubmissionsResponse,
  PortalLibrarySubmissionUploadIntentInput,
  PortalLibrarySubmissionUploadIntentResponse,
  PortalLibrarySubmissionWithdrawInput,
  PortalSession,
  PublicLibraryLeaderboardResponse,
	PortalPracticeAnswerInput,
	PortalPracticeAnswerResponse,
	PortalPracticeFeedbackInput,
	PortalPracticeFeedbackResponse,
	PortalPracticeFeedbackStatusResponse,
	PracticeFeedbackBoardResponse,
	PortalPracticeSessionInput,
	PortalPracticeSessionResponse,
	PracticeBankDifficultyResponse,
	QuizCraftCatalogResponse,
  QuizCraftRankingPeriod,
  QuizCraftRankingResponse,
  SubjectiveDifficultyRating,
  CareerProfileInput,
  CareerProfileResponse,
  CareerResumeExtractionResponse,
  CareerResumeSuificationResponse,
  CareerSearchResponse,
  CareerSearchesResponse,
} from "./types";

// ---- Error types ----

export class PortalApiError extends Error {
  readonly status?: number;
  readonly code: string;
  readonly path?: string;
  readonly requestId?: string;

  constructor(
    message: string,
    opts: {
      code?: string;
      status?: number;
      path?: string;
      requestId?: string;
      cause?: unknown;
    } = {}
  ) {
    super(message, opts.cause !== undefined ? { cause: opts.cause } : undefined);
    this.name = "PortalApiError";
    this.code = opts.code ?? "PORTAL_API_ERROR";
    this.status = opts.status;
    this.path = opts.path;
    this.requestId = opts.requestId;
  }
}

export class PortalConfigError extends PortalApiError {
  constructor(message: string) {
    super(message, { code: "PORTAL_CONFIG_ERROR" });
    this.name = "PortalConfigError";
  }
}

export class PortalNetworkError extends PortalApiError {
  constructor(path: string, cause?: unknown, requestId?: string) {
    super(`Network error calling ${path}`, {
      code: "PORTAL_NETWORK_ERROR",
      path,
      requestId,
      cause,
    });
    this.name = "PortalNetworkError";
  }
}

export class PortalHttpError extends PortalApiError {
  readonly errorCode?: string;
  /** The error envelope's user-facing message; formatPortalError decides whether to show it. */
  readonly serverMessage?: string;
  /** Optional Retry-After header value (seconds or HTTP-date), e.g. on 429 rate limits. */
  readonly retryAfter?: string;
  /** Raw parsed JSON error body when available, for callers with closed-set structured schemas. */
  readonly body?: unknown;

  constructor(
    path: string,
    status: number,
    message: string,
    requestId?: string,
    errorCode?: string,
    serverMessage?: string,
    retryAfter?: string,
    body?: unknown
  ) {
    super(message, {
      code: "PORTAL_HTTP_ERROR",
      status,
      path,
      requestId,
    });
    this.name = "PortalHttpError";
    this.errorCode = errorCode;
    this.serverMessage = serverMessage;
    this.retryAfter = retryAfter;
    this.body = body;
  }
}

export class PortalUnauthorizedError extends PortalHttpError {
  constructor(path: string, requestId?: string) {
    super(path, 401, "Not authenticated", requestId);
    this.name = "PortalUnauthorizedError";
    (this as { code: string }).code = "PORTAL_UNAUTHORIZED";
  }
}

/**
 * 403 语义由 Gateway error envelope 的 error 码区分（如 career 的
 * lifetime_required），errorCode 保留该码供调用方分支。
 */
export class PortalForbiddenError extends PortalHttpError {
  readonly errorCode?: string;

  constructor(
    path: string,
    message: string,
    requestId?: string,
    errorCode?: string,
    serverMessage?: string,
    body?: unknown
  ) {
    super(path, 403, message, requestId, undefined, serverMessage, undefined, body);
    this.name = "PortalForbiddenError";
    this.errorCode = errorCode;
    (this as { code: string }).code = "PORTAL_FORBIDDEN";
  }
}

/** Whether the real gateway URL is configured (build-safe). */
export const hasGateway = hasGatewayConfigured();

/** Production / require-gateway: mock must not be used. */
export const mockAllowed = allowMock();

/** True when production data must come from the gateway. */
export const gatewayRequired = requireGateway();

function resolveBaseUrl(): string {
  try {
    return assertGatewayConfigured("portal-api");
  } catch (e) {
    throw new PortalConfigError(
      e instanceof Error ? e.message : "Gateway URL is not configured"
    );
  }
}

function baseUrlOrEmpty(): string {
  return gatewayUrlRaw();
}

async function parseErrorBody(
  res: Response
): Promise<{
  message: string;
  requestId?: string;
  errorCode?: string;
  serverMessage?: string;
  retryAfter?: string;
  body?: unknown;
}> {
  const headerRequestId = res.headers.get("X-Request-Id")?.trim() || undefined;
  const retryAfter = res.headers.get("Retry-After")?.trim() || undefined;
  try {
    const parsed = (await res.json()) as ErrorEnvelope & { req_id?: unknown; error_code?: unknown };
    // Gateway errors are a flat string; Career upstream errors are forwarded
    // verbatim as {code, message}. Both carry the stable code the caller
    // branches on (lifetime_required, AI_UNCONFIGURED, EXTRACT_RATE_LIMITED…).
    const raw = parsed.error;
    const errorCode =
      typeof raw === "string"
        ? raw
        : (raw?.code ?? (typeof parsed.error_code === "string" ? parsed.error_code : undefined));
    const message =
      typeof raw === "string" ? raw : (raw?.message ?? res.statusText) || `HTTP ${res.status}`;
    const bodyRequestId =
      typeof parsed.request_id === "string" && parsed.request_id.trim()
        ? parsed.request_id
        : typeof parsed.req_id === "string" && parsed.req_id.trim()
          ? parsed.req_id
          : undefined;
    return {
      message,
      requestId: bodyRequestId || headerRequestId,
      errorCode,
      // Only a flat envelope can carry a message written for users. The
      // Gateway writes its own errors flat and the allowlist names only its
      // codes, so portal-api's flat not_found stays withheld; a nested
      // {code, message} is an upstream body passed through.
      serverMessage: typeof raw === "string" ? parsed.message : undefined,
      retryAfter,
      body: parsed,
    };
  } catch {
    return { message: res.statusText || `HTTP ${res.status}`, requestId: headerRequestId, retryAfter };
  }
}

/**
 * Core fetch. Throws on network / HTTP failures when gateway is required
 * or when a URL is configured. Never returns "success" on failure.
 *
 * When no gateway and mock is allowed, returns null so callers can fall back.
 */
async function apiFetch<T>(
  path: string,
  init?: RequestInit
): Promise<T | null> {
  // Same-origin: empty base + path `/api/v1/...` (nginx proxies /api to gateway).
  // Absolute: base = https://host, path still starts with /api/v1.
  if (!hasGatewayConfigured()) {
    if (allowMock()) return null;
    throw new PortalConfigError(
      "服务未就绪，请联系维护者。"
    );
  }

  const base = baseUrlOrEmpty();
  const url = `${base}${path}`;
  const clientRequestId = new Headers(init?.headers).get("X-Request-Id")?.trim() || undefined;

  let res: Response;
  try {
    res = await fetch(url, {
      credentials: "include",
      ...init,
      headers: {
        Accept: "application/json",
        ...(init?.headers ?? {}),
      },
    });
  } catch (e) {
    throw new PortalNetworkError(path, e, clientRequestId);
  }

  if (res.status === 401) {
    const { requestId } = await parseErrorBody(res);
    // Session endpoints: 401 means logged out (not a hard failure).
    if (path === "/api/v1/session") return null;
    throw new PortalUnauthorizedError(path, requestId);
  }

  if (res.status === 403) {
    const { message, requestId, errorCode, serverMessage, body } = await parseErrorBody(res);
    throw new PortalForbiddenError(path, message, requestId, errorCode, serverMessage, body);
  }

  if (!res.ok) {
    const { message, requestId, errorCode, serverMessage, retryAfter, body } = await parseErrorBody(res);
    throw new PortalHttpError(path, res.status, message, requestId, errorCode, serverMessage, retryAfter, body);
  }

  try {
    return (await res.json()) as T;
  } catch (e) {
    throw new PortalApiError(`Invalid JSON from ${path}`, {
      code: "PORTAL_PARSE_ERROR",
      path,
      requestId: res.headers.get("X-Request-Id")?.trim() || clientRequestId,
      cause: e,
    });
  }
}

/** Strict fetch — always throws when data cannot be loaded (no null success). */
export async function apiFetchRequired<T>(path: string, init?: RequestInit): Promise<T> {
  // Ensure config assert runs even if URL empty under require mode
  if (requireGateway()) resolveBaseUrl();
  const data = await apiFetch<T>(path, init);
  if (data === null) {
    throw new PortalApiError(`No data from ${path}`, {
      code: "PORTAL_EMPTY_RESPONSE",
      path,
    });
  }
  return data;
}

// ---- Auth ----

export async function fetchSession(): Promise<PortalSession | null> {
  // Mock-only mode (no gateway URL and not require-gateway).
  if (!hasGatewayConfigured()) return null;
  // Absolute origin or same-origin (empty base + REQUIRE_GATEWAY=1).
	return apiFetch<PortalSession>("/api/v1/session", { cache: "no-store" });
}

export function redirectToLogin(returnTo = "/") {
  if (typeof window === "undefined") return;
  // Prefer same-origin absolute path so nginx can proxy /api → portal-gateway.
  // resolveBaseUrl() may be "" (same-origin) or an absolute origin.
  const base = (() => {
    try {
      return resolveBaseUrl();
    } catch {
      return "";
    }
  })();
  const target = `${base}/api/v1/auth/login?return_to=${encodeURIComponent(returnTo)}`;
  window.location.assign(target);
}

export async function logout(): Promise<void> {
  await apiFetchRequired<{ status: "signed_out" }>("/api/v1/session/logout", {
    method: "POST",
    cache: "no-store",
  });
  // Best-effort Platform Core session revocation (SSO logout): the Core
  // session cookie lives on the same origin (/account-auth, proxied to
  // Platform Core), and a failed revoke must never block the local logout —
  // it degrades to local-only sign-out and the next login simply requires the
  // email code again. Multi-origin gateway setups where /account-auth is not
  // served on the portal origin fail the same way and stay harmless. The
  // bounded timeout keeps a hung Core from stalling the sign-out redirect.
  try {
    const response = await fetch("/account-auth/api/v1/sessions/revoke", {
      method: "POST",
      cache: "no-store",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ all_sessions: false }),
      signal: AbortSignal.timeout(3000),
    });
    // 401/404 mean there was no Core session to revoke (already signed out,
    // or a multi-origin setup without /account-auth) — expected silence.
    // A 5xx is a real revocation failure worth knowing about.
    if (response.status >= 500) {
      console.warn(`Core session revocation failed with status ${response.status}`);
    }
  } catch (error) {
    console.warn("Core session revocation failed", error);
  }
}

const cachedSessionClearedListeners = new Set<() => void>();

/**
 * Registers a synchronous listener invoked whenever `clearCachedSession()` runs.
 * Keeps Account Console decoupled from the legacy auth store module while still
 * dropping any in-memory cached user immediately on sign-out or 401 expiry.
 */
export function onCachedSessionCleared(listener: () => void): () => void {
  cachedSessionClearedListeners.add(listener);
  return () => {
    cachedSessionClearedListeners.delete(listener);
  };
}

/**
 * Clears the legacy cached auth session (henukit.session) written by the old
 * mock-era auth store. In require-Gateway builds the real session lives in the
 * Gateway cookie, so this cache is only ever stale state left behind by older
 * portal versions; clearing it on logout and on session-expiry keeps the OAuth
 * login entry from bouncing straight back into the account console (#412).
 */
export function clearCachedSession(): void {
  try {
    localStorage.removeItem("henukit.session");
  } catch {
    /* private-mode / storage-unavailable contexts: nothing to clear */
  }
  for (const listener of cachedSessionClearedListeners) {
    listener();
  }
}

// ---- Account Portfolio ----

/**
 * Reads the authenticated user's persisted Account Portfolio summary.
 * This intentionally uses the strict boundary: an unavailable service is an
 * error state, never a local or session-backed successful account response.
 */
export async function fetchAccountSummary(): Promise<AccountSummaryResponse> {
  return apiFetchRequired<AccountSummaryResponse>("/api/v1/account/summary");
}

/** Reads one cursor page of the signed-in user's immutable point ledger. */
export async function fetchAccountPoints(cursor?: string): Promise<AccountPointsResponse> {
  if (cursor !== undefined && (cursor.length === 0 || cursor.length > 512 || cursor.trim() !== cursor)) {
    throw new PortalApiError("Invalid account point-ledger cursor", {
      code: "PORTAL_INVALID_POINTS_CURSOR",
      path: "/api/v1/account/points",
    });
  }
  const query = new URLSearchParams({ limit: "20" });
  if (cursor !== undefined) query.set("cursor", cursor);
  return apiFetchRequired<AccountPointsResponse>(
    `/api/v1/account/points?${query.toString()}`,
    { cache: "no-store" }
  );
}

/** Reads only the signed-in user's durable membership entitlement. */
export async function fetchAccountMembership(): Promise<AccountMembershipResponse> {
  return apiFetchRequired<AccountMembershipResponse>("/api/v1/account/membership", {
    cache: "no-store",
  });
}

/**
 * Starts the signed-in user's own lifetime membership purchase.
 *
 * The request carries no body fields: the plan, the amount, and the merchant
 * order number are all server-owned, so nothing here can influence what is
 * charged. Retrying with the same key returns the original order rather than
 * starting a second purchase, so the caller must retain it.
 */
export async function createAccountMembershipOrder(
  idempotencyKey: string
): Promise<AccountMembershipOrderResponse> {
  return apiFetchRequired<AccountMembershipOrderResponse>(
    "/api/v1/account/membership-orders",
    accountCommandInit(idempotencyKey, {})
  );
}

/** Reads only the signed-in user's own durable membership orders. */
export async function fetchAccountMembershipOrders(): Promise<AccountMembershipOrdersResponse> {
  return apiFetchRequired<AccountMembershipOrdersResponse>("/api/v1/account/membership-orders", {
    cache: "no-store",
  });
}

/** Reads only the signed-in user's durable notifications. */
export async function fetchAccountNotifications(): Promise<AccountNotificationsResponse> {
  return apiFetchRequired<AccountNotificationsResponse>("/api/v1/account/notifications", {
    cache: "no-store",
  });
}

/** Reads only the signed-in user's durable support-ticket list. */
export async function fetchAccountTickets(): Promise<AccountTicketsResponse> {
  return apiFetchRequired<AccountTicketsResponse>("/api/v1/account/tickets", {
    cache: "no-store",
  });
}

/** Reads one owner-scoped ticket and its durable history. */
export async function fetchAccountTicket(ticketID: string): Promise<AccountTicketDetailResponse> {
  return apiFetchRequired<AccountTicketDetailResponse>(
    `/api/v1/account/tickets/${encodeURIComponent(ticketID)}`,
    { cache: "no-store" }
  );
}

function accountCommandInit(idempotencyKey: string, body?: unknown): RequestInit {
  return {
    method: "POST",
    cache: "no-store",
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": idempotencyKey,
    },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  };
}

/** Creates one durable ticket. The caller must retain the key for a retry. */
export async function createAccountTicket(
  input: AccountCreateTicketInput,
  idempotencyKey: string
): Promise<AccountTicketResponse> {
  return apiFetchRequired<AccountTicketResponse>(
    "/api/v1/account/tickets",
    accountCommandInit(idempotencyKey, input)
  );
}

/** Adds one durable owner follow-up using the ticket revision currently shown. */
export async function createAccountTicketFollowUp(
  ticketID: string,
  input: AccountTicketFollowUpInput,
  idempotencyKey: string
): Promise<AccountTicketResponse> {
  return apiFetchRequired<AccountTicketResponse>(
    `/api/v1/account/tickets/${encodeURIComponent(ticketID)}/follow-ups`,
    accountCommandInit(idempotencyKey, input)
  );
}

/** Marks exactly one durable notification as read. */
export async function markAccountNotificationRead(
  notificationID: string,
  idempotencyKey: string
): Promise<AccountNotificationResponse> {
  return apiFetchRequired<AccountNotificationResponse>(
    `/api/v1/account/notifications/${encodeURIComponent(notificationID)}/read`,
    accountCommandInit(idempotencyKey)
  );
}

// ---- Library ----

export async function fetchLibraryCourses(): Promise<LibraryCoursesResponse | null> {
  return apiFetch<LibraryCoursesResponse>("/api/v1/library/courses");
}

export async function fetchLibraryMaterials(params?: {
  type?: string;
  subject?: string;
  q?: string;
}): Promise<MaterialListResponse> {
  const qs = new URLSearchParams();
  if (params?.type) qs.set("type", params.type);
  if (params?.subject) qs.set("subject", params.subject);
  if (params?.q) qs.set("q", params.q);
  const query = qs.toString();
  return apiFetchRequired<MaterialListResponse>(
    `/api/v1/library/materials${query ? `?${query}` : ""}`
  );
}

/** 各类型资料数量（#555）：首页资料库区块只需要这些数字，不下载完整目录。 */
export async function fetchLibraryMaterialCounts(): Promise<LibraryMaterialCountsResponse> {
  return apiFetchRequired<LibraryMaterialCountsResponse>("/api/v1/library/material-counts");
}

export async function fetchLibraryMaterialDetail(
  id: string
): Promise<MaterialDetailResponse | null> {
  return apiFetch<MaterialDetailResponse>(
    `/api/v1/library/materials/${encodeURIComponent(id)}`
  );
}

/** Returns only the same-origin owner entry; signed OSS URLs never enter state. */
export function libraryMaterialDownloadURL(id: string): string {
  assertGatewayConfigured();
  return `${gatewayUrlRaw()}/api/v1/library/materials/${encodeURIComponent(id)}/download`;
}

/** Returns only the same-origin PDF preview stream; signed OSS URLs never enter state. */
export function libraryMaterialPreviewURL(id: string): string {
  assertGatewayConfigured();
  return `${gatewayUrlRaw()}/api/v1/library/materials/${encodeURIComponent(id)}/preview`;
}

/** Public all-time contributor leaderboard and acknowledgements; forwards session cookie when present. */
export async function fetchLibraryLeaderboard(): Promise<PublicLibraryLeaderboardResponse> {
  return apiFetchRequired<PublicLibraryLeaderboardResponse>("/api/v1/library/leaderboard", {
    cache: "no-store",
  });
}

function librarySubmissionCommandInit(idempotencyKey: string, body: unknown): RequestInit {
  const key = idempotencyKey.trim();
  if (key.length < 8 || key.length > 200) {
    throw new PortalApiError("Invalid Library submission idempotency key", {
      code: "PORTAL_INVALID_LIBRARY_SUBMISSION_IDEMPOTENCY_KEY",
    });
  }
  return {
    method: "POST",
    cache: "no-store",
    credentials: "include",
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": key,
    },
    body: JSON.stringify(body),
  };
}

export async function createLibrarySubmissionUploadIntent(
  input: PortalLibrarySubmissionUploadIntentInput,
  idempotencyKey: string
): Promise<PortalLibrarySubmissionUploadIntentResponse> {
  return apiFetchRequired<PortalLibrarySubmissionUploadIntentResponse>(
    "/api/v1/library/submissions/upload-intents",
    librarySubmissionCommandInit(idempotencyKey, input)
  );
}

export async function finalizeLibrarySubmission(
  submissionID: string,
  input: PortalLibrarySubmissionFinalizeInput,
  idempotencyKey: string
): Promise<PortalLibrarySubmissionResponse> {
  return apiFetchRequired<PortalLibrarySubmissionResponse>(
    `/api/v1/library/submissions/${encodeURIComponent(submissionID)}/finalize`,
    librarySubmissionCommandInit(idempotencyKey, input)
  );
}

export async function fetchMyLibrarySubmissions(): Promise<PortalLibrarySubmissionsResponse> {
  return apiFetchRequired<PortalLibrarySubmissionsResponse>("/api/v1/library/submissions/mine", {
    cache: "no-store",
  });
}

export async function withdrawLibrarySubmission(
  submissionID: string,
  input: PortalLibrarySubmissionWithdrawInput,
  idempotencyKey: string
): Promise<PortalLibrarySubmissionResponse> {
  return apiFetchRequired<PortalLibrarySubmissionResponse>(
    `/api/v1/library/submissions/${encodeURIComponent(submissionID)}/withdraw`,
    librarySubmissionCommandInit(idempotencyKey, input)
  );
}

// ---- Food ----

export async function fetchFoodPosts(campus?: string): Promise<FoodPostListResponse> {
  const qs = campus ? `?campus=${encodeURIComponent(campus)}` : "";
  return apiFetchRequired<FoodPostListResponse>(`/api/v1/food/posts${qs}`);
}

export async function fetchFoodPost(id: string): Promise<FoodPostDetailResponse> {
  return apiFetchRequired<FoodPostDetailResponse>(
    `/api/v1/food/posts/${encodeURIComponent(id)}`
  );
}

// ---- Practice ----

/**
 * Reads the Gateway's cutover-only QuizCraft V2 catalog. It intentionally
 * uses the strict boundary: an unavailable or disabled route is an error,
 * never a legacy Portal API or client-side mock success response.
 */
export async function fetchQuizCraftCatalog(): Promise<QuizCraftCatalogResponse> {
  return apiFetchRequired<QuizCraftCatalogResponse>("/api/v1/practice/catalog");
}

/** 读取题库客观难度与同学体感评价聚合（已登录时一并返回个人评价资格与记录）。 */
export async function fetchPracticeBankDifficulty(
  bankID: string
): Promise<PracticeBankDifficultyResponse> {
  return apiFetchRequired<PracticeBankDifficultyResponse>(
    `/api/v1/practice/banks/${encodeURIComponent(bankID)}/difficulty`,
    { cache: "no-store" }
  );
}

/** 提交或修改当前登录用户在指定题库的体感难度评价（1=偏易，2=适中，3=偏难）。 */
export async function upsertPracticeBankDifficultyRating(
  bankID: string,
  rating: SubjectiveDifficultyRating,
  idempotencyKey: string
): Promise<PracticeBankDifficultyResponse> {
  const key = idempotencyKey.trim();
  if (key.length < 16 || key.length > 160) {
    throw new PortalApiError("Invalid Practice idempotency key", {
      code: "PORTAL_INVALID_PRACTICE_IDEMPOTENCY_KEY",
    });
  }
  return apiFetchRequired<PracticeBankDifficultyResponse>(
    `/api/v1/practice/banks/${encodeURIComponent(bankID)}/difficulty-rating`,
    {
      method: "PUT",
      cache: "no-store",
      credentials: "same-origin",
      headers: {
        "Content-Type": "application/json",
        "Idempotency-Key": key,
      },
      body: JSON.stringify({ rating }),
    }
  );
}

/** Read the public ranking as supplied, preserving missing accuracy on older gateways. */
export async function fetchQuizCraftOverallRanking(
  period: QuizCraftRankingPeriod
): Promise<QuizCraftRankingResponse> {
  return apiFetchRequired<QuizCraftRankingResponse>(
    `/api/v1/rankings/overall?period=${encodeURIComponent(period)}`
  );
}

/**
 * Fetches V2 fact-derived personal Practice stats. Callers must first check
 * quizCraftV2ReadsEnabled(); this strict path has no local/mock success mode.
 */
export async function fetchPersonalPracticeStats(): Promise<PersonalPracticeStatsEnvelope> {
  return apiFetchRequired<PersonalPracticeStatsEnvelope>("/api/v1/practice/stats");
}

function practiceCommandInit(idempotencyKey: string, body: unknown): RequestInit {
  const key = idempotencyKey.trim();
  if (key.length < 16 || key.length > 160) {
    throw new PortalApiError("Invalid Practice idempotency key", {
      code: "PORTAL_INVALID_PRACTICE_IDEMPOTENCY_KEY",
    });
  }
  return {
    method: "POST",
    cache: "no-store",
    // Practice commands are browser-to-Gateway calls only. Do not let this
    // narrow command boundary opt into cross-origin credential forwarding.
    credentials: "same-origin",
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": key,
    },
    body: JSON.stringify(body),
  };
}

/**
 * Starts a real QuizCraft session through Portal Gateway. Callers retain the
 * idempotency key for a retry; this client never falls back to QUIZ_SET or a
 * browser-side score.
 */
export async function createPracticeSession(
  input: PortalPracticeSessionInput,
  idempotencyKey: string
): Promise<PortalPracticeSessionResponse> {
  return apiFetchRequired<PortalPracticeSessionResponse>(
    "/api/v1/practice/sessions",
    practiceCommandInit(idempotencyKey, input)
  );
}

/** Submits one answer to QuizCraft; only the returned result establishes score. */
export async function submitPracticeAnswer(
  sessionID: string,
  input: PortalPracticeAnswerInput,
  idempotencyKey: string
): Promise<PortalPracticeAnswerResponse> {
  if (!sessionID.trim()) {
    throw new PortalApiError("Invalid Practice session id", {
      code: "PORTAL_INVALID_PRACTICE_SESSION",
    });
  }
  return apiFetchRequired<PortalPracticeAnswerResponse>(
    `/api/v1/practice/sessions/${encodeURIComponent(sessionID)}/answers`,
    practiceCommandInit(idempotencyKey, input)
  );
}

/**
 * Submits a signed-in correction for one stable question. Core owns question
 * reference validation and per-user idempotency; Gateway relays the accepted
 * write result. The returned resource_id is the feedback_id for status reads.
 */
export async function createPracticeFeedback(
  input: PortalPracticeFeedbackInput,
  idempotencyKey: string
): Promise<PortalPracticeFeedbackResponse> {
  return apiFetchRequired<PortalPracticeFeedbackResponse>(
    "/api/v1/practice/feedback",
    practiceCommandInit(idempotencyKey, input)
  );
}

/** Reads one signed-in user's correction processing status. */
export async function fetchPracticeFeedbackStatus(
  feedbackID: string
): Promise<PortalPracticeFeedbackStatusResponse> {
  return apiFetchRequired<PortalPracticeFeedbackStatusResponse>(
    `/api/v1/practice/feedback/${encodeURIComponent(feedbackID)}/status`
  );
}

// ---- Practice favorites ----

function favoriteCommandInit(
  idempotencyKey: string,
  method: "PUT" | "DELETE" | "POST"
): RequestInit {
  const key = idempotencyKey.trim();
  if (key.length < 16 || key.length > 160) {
    throw new PortalApiError("Invalid Practice idempotency key", {
      code: "PORTAL_INVALID_PRACTICE_IDEMPOTENCY_KEY",
    });
  }
  return {
    method,
    cache: "no-store",
    credentials: "same-origin",
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": key,
    },
    body: JSON.stringify({}),
  };
}

/** Lists the signed-in user's per-bank favorite folders. */
export async function fetchFavoritesOverview(): Promise<FavoritesOverviewResponse> {
  return apiFetchRequired<FavoritesOverviewResponse>("/api/v1/practice/favorites");
}

/** Lists one bank's favorite references for the signed-in user. */
export async function fetchBankFavorites(
  bankID: string
): Promise<FavoriteListResponse> {
  return apiFetchRequired<FavoriteListResponse>(
    `/api/v1/practice/banks/${encodeURIComponent(bankID)}/favorites`
  );
}

/** Favorites one stable question reference idempotently. */
export async function favoriteQuestion(
  bankID: string,
  questionID: string,
  idempotencyKey: string
): Promise<FavoriteWriteResponse> {
  return apiFetchRequired<FavoriteWriteResponse>(
    `/api/v1/practice/banks/${encodeURIComponent(bankID)}/favorites/${encodeURIComponent(questionID)}`,
    favoriteCommandInit(idempotencyKey, "PUT")
  );
}

/** Removes one stable favorite idempotently. */
export async function unfavoriteQuestion(
  bankID: string,
  questionID: string,
  idempotencyKey: string
): Promise<FavoriteWriteResponse> {
  return apiFetchRequired<FavoriteWriteResponse>(
    `/api/v1/practice/banks/${encodeURIComponent(bankID)}/favorites/${encodeURIComponent(questionID)}`,
    favoriteCommandInit(idempotencyKey, "DELETE")
  );
}

/** Starts a Practice Core session from one bank's available favorites. */
export async function createFavoritesSession(
  bankID: string,
  idempotencyKey: string
): Promise<PortalPracticeSessionResponse> {
  return apiFetchRequired<PortalPracticeSessionResponse>(
    `/api/v1/practice/banks/${encodeURIComponent(bankID)}/favorites/practice-sessions`,
    favoriteCommandInit(idempotencyKey, "POST")
  );
}

/** Reads the public, sanitized QuizCraft feedback and correction board. */
export async function fetchPracticeFeedbackBoard(params?: {
  bankID?: string;
  status?: "all" | "resolved" | "pending" | "in_progress" | "blocked";
  limit?: number;
  signal?: AbortSignal;
}): Promise<PracticeFeedbackBoardResponse> {
  const qs = new URLSearchParams();
  if (params?.bankID?.trim()) qs.set("bank_id", params.bankID.trim());
  if (params?.status && params.status !== "all") qs.set("status", params.status);
  if (params?.limit !== undefined) qs.set("limit", String(params.limit));
  const query = qs.toString();
  return apiFetchRequired<PracticeFeedbackBoardResponse>(
    `/api/v1/practice/feedback-board${query ? `?${query}` : ""}`,
    { signal: params?.signal }
  );
}

/** Reads one paginated page of the signed-in user's wrong or favorited questions. */
export async function fetchPracticeReviewQuestions(params: {
  source: PracticeReviewSource;
  bankID?: string;
  limit?: number;
  offset?: number;
  signal?: AbortSignal;
}): Promise<PracticeReviewQuestionsResponse> {
  const qs = new URLSearchParams({ source: params.source });
  if (params.bankID?.trim()) qs.set("bank_id", params.bankID.trim());
  if (params.limit !== undefined) qs.set("limit", String(params.limit));
  if (params.offset !== undefined) qs.set("offset", String(params.offset));
  return apiFetchRequired<PracticeReviewQuestionsResponse>(
    `/api/v1/practice/review-questions?${qs.toString()}`,
    { cache: "no-store", signal: params.signal }
  );
}

// ---- Campus ----

export async function fetchCampusItems(params?: {
  type?: string;
  category?: string;
  q?: string;
}): Promise<CampusItemListResponse> {
  const qs = new URLSearchParams();
  if (params?.type) qs.set("type", params.type);
  if (params?.category) qs.set("category", params.category);
  if (params?.q) qs.set("q", params.q);
  const query = qs.toString();
  return apiFetchRequired<CampusItemListResponse>(
    `/api/v1/campus/items${query ? `?${query}` : ""}`
  );
}

export async function fetchCampusItemDetail(
  id: string
): Promise<CampusItemDetailResponse> {
  return apiFetchRequired<CampusItemDetailResponse>(
    `/api/v1/campus/items/${encodeURIComponent(id)}`
  );
}

export async function fetchCampusCategories(): Promise<CategoryListResponse> {
  return apiFetchRequired<CategoryListResponse>("/api/v1/campus/categories");
}

// ---- Notices ----

export async function fetchNotices(): Promise<NoticeListResponse | null> {
  return apiFetch<NoticeListResponse>("/api/v1/notices");
}

// ---- Career (Work Radar) ----

/**
 * Career create 命令 init：POST + Idempotency-Key（网关契约要求头必填）。
 * key 校验区间对齐 food submit 的 8..200。
 */
function careerCommandInit(idempotencyKey: string, body: unknown): RequestInit {
  const key = idempotencyKey.trim();
  if (key.length < 8 || key.length > 200) {
    throw new PortalApiError("Invalid Career idempotency key", {
      code: "PORTAL_INVALID_CAREER_IDEMPOTENCY_KEY",
    });
  }
  return {
    method: "POST",
    cache: "no-store",
    credentials: "include",
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": key,
    },
    body: JSON.stringify(body),
  };
}

/**
 * 创建一次异步求职搜索。Gateway 从 Session 绑定 actor，浏览器侧不传
 * user_id。调用方必须保留 idempotencyKey 供双击/重试复用。非 Lifetime
 * 会员 → PortalForbiddenError（errorCode = "lifetime_required"）。
 */
export async function createCareerSearch(
  profile: CareerProfileInput,
  idempotencyKey: string
): Promise<CareerSearchResponse> {
  return apiFetchRequired<CareerSearchResponse>(
    "/api/v1/career/searches",
    careerCommandInit(idempotencyKey, { profile })
  );
}

/** 读取当前用户的历史搜索。 */
export async function listCareerSearches(): Promise<CareerSearchesResponse> {
  return apiFetchRequired<CareerSearchesResponse>("/api/v1/career/searches", {
    cache: "no-store",
  });
}

/** 读取单次搜索的当前状态（轮询用）。 */
export async function getCareerSearchStatus(
  searchID: string
): Promise<CareerSearchResponse> {
  if (!searchID.trim()) {
    throw new PortalApiError("Invalid Career search id", {
      code: "PORTAL_INVALID_CAREER_SEARCH_ID",
    });
  }
  return apiFetchRequired<CareerSearchResponse>(
    `/api/v1/career/searches/${encodeURIComponent(searchID)}`,
    { cache: "no-store" }
  );
}

/** 读取当前用户的求职画像；从未设置时返回仅含必填字段的空画像。 */
export async function getCareerProfile(): Promise<CareerProfileResponse> {
  return apiFetchRequired<CareerProfileResponse>("/api/v1/career/profile", {
    cache: "no-store",
  });
}

/** 全量替换当前用户的求职画像；浏览器侧不传 user_id。 */
export async function updateCareerProfile(
  profile: CareerProfileInput
): Promise<CareerProfileResponse> {
  return apiFetchRequired<CareerProfileResponse>("/api/v1/career/profile", {
    method: "PUT",
    cache: "no-store",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(profile),
  });
}

/**
 * 上传简历并创建后台 AI 提取任务（异步：任务入队后立即返回，轮询状态）。
 * FormData 由浏览器自动带 boundary，绝不手写 Content-Type。
 */
export async function createCareerResumeExtraction(
  file: File
): Promise<CareerResumeExtractionResponse> {
  const form = new FormData();
  form.append("file", file);
  const requestId = `req_career_upload_${crypto.randomUUID().replaceAll("-", "")}`;
  return apiFetchRequired<CareerResumeExtractionResponse>(
    "/api/v1/career/profile/extractions",
    {
      method: "POST",
      cache: "no-store",
      credentials: "include",
      headers: { "X-Request-Id": requestId },
      body: form,
    }
  );
}

/** 读取一次简历提取任务的状态与提取结果。 */
export async function getCareerResumeExtraction(
  extractionID: string
): Promise<CareerResumeExtractionResponse> {
  if (!extractionID.trim()) {
    throw new PortalApiError("Invalid Career extraction id", {
      code: "PORTAL_INVALID_CAREER_EXTRACTION_ID",
    });
  }
  return apiFetchRequired<CareerResumeExtractionResponse>(
    `/api/v1/career/profile/extractions/${encodeURIComponent(extractionID)}`,
    { cache: "no-store" }
  );
}

/** Create a transient entertainment rewrite without updating the stored profile. */
export async function createCareerResumeSuification(
  resumeText: string,
  idempotencyKey: string
): Promise<CareerResumeSuificationResponse> {
  return apiFetchRequired<CareerResumeSuificationResponse>(
    "/api/v1/career/profile/suifications",
    careerCommandInit(idempotencyKey, { resume_text: resumeText })
  );
}

/**
 * Human-readable error for UI banners: what happened and what the user can do.
 *
 * Error messages carry diagnostics (API paths, status text, internal names)
 * and never reach the screen. The one server text that may is the Gateway's
 * own envelope message for a code in the gateway-errors.ts allowlist (#554);
 * callers that need a specific outcome branch on status / errorCode first and
 * show their own copy.
 */
export function formatPortalError(err: unknown): string {
  if (err instanceof PortalUnauthorizedError) {
    return "需要先登录才能继续，请登录后再试。";
  }
  if (err instanceof PortalNetworkError) {
    return "网络连接失败，请检查网络后重试。";
  }
  if (err instanceof PortalHttpError) {
    const serverMessage = gatewayUserMessage(err.errorCode, err.serverMessage);
    if (serverMessage) return serverMessage;
    // Only an API error envelope says "forbidden" or "gone"; a proxy or WAF
    // HTML page with the same status is the service being unavailable.
    if (err.errorCode !== undefined && err.status === 403) {
      return "你没有权限进行这个操作。如有疑问，请到账户中心提交工单。";
    }
    if (err.errorCode !== undefined && err.status === 404) {
      return "内容不存在或已下架，请返回上一页重新选择。";
    }
  }
  // Config, HTTP, non-JSON and empty responses, and client-side guards alike.
  if (err instanceof PortalApiError) {
    return "服务暂时不可用，请稍后再试。";
  }
  return "加载失败，请稍后重试。";
}

/** Same shape the Gateway accepts and issues for X-Request-Id. */
const REQUEST_ID_PATTERN = /^req_[A-Za-z0-9_-]{1,116}$/;

/**
 * The request id to show as 错误编号 so the user can quote it in a ticket;
 * null when the failure carries none (or anything that is not a request id).
 */
export function portalErrorRequestId(err: unknown): string | null {
  if (!(err instanceof PortalApiError) || !err.requestId) return null;
  return REQUEST_ID_PATTERN.test(err.requestId) ? err.requestId : null;
}
