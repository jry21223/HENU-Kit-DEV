import { consoleRequest, readConsoleJSON } from "./console-session";

/**
 * Stage 4C is newer than the generated console-gateway client on this branch.
 * These are browser-facing Gateway paths. The Gateway proxy routes are a
 * follow-up dependency, and the UI keeps its change_requests_ready gate false
 * until those routes and the root runner are enabled.
 */

export type ReleaseChangeOperation = "replacement" | "restore";
export type ReleaseChangeStatus =
  | "pending"
  | "claimed"
  | "confirmed"
  | "conflict"
  | "expired"
  | "failed"
  | "unknown";
export type ReleaseChangeCompletionResult = "succeeded" | "failed" | "conflict" | "needs_reconcile";

export interface ReleaseChangeRequestInput {
  operation: ReleaseChangeOperation;
  expected_active_release_id: string;
  expected_active_receipt_sha256: string;
  expected_retained_release_id: string;
  expected_retained_receipt_sha256: string;
}

export interface ReleaseChangeDryRun extends ReleaseChangeRequestInput {
  ready: boolean;
  all_match: boolean;
  current_active_release_id?: string;
  current_active_receipt_sha256?: string;
  retained_release_present: boolean;
  confirmation_token?: string;
  confirmation_expires_at?: string;
}

export interface ReleaseChangeConfirmRequest extends ReleaseChangeRequestInput {
  confirmation_token: string;
}

export interface ReleaseChangeRequestStatus {
  request_id?: string;
  operation?: ReleaseChangeOperation;
  status: ReleaseChangeStatus;
  expected_active_release_id?: string;
  expected_active_receipt_sha256?: string;
  expected_retained_release_id?: string;
  expected_retained_receipt_sha256?: string;
  claimed_at?: string;
  completed_at?: string;
  completion_result?: ReleaseChangeCompletionResult;
  completion_reason?: string;
  expires_at?: string;
  created_at?: string;
}

export type ReleaseChangeReadResult<T> =
  | { state: "authenticated"; data: T }
  | { state: "signed_out" | "denied" | "invalid" | "conflict" | "unavailable"; code?: string; message?: string };

const RELEASE_ID_PATTERN = /^[a-f0-9]{40}-[a-f0-9]{16}$/;
const SHA256_PATTERN = /^[a-f0-9]{64}$/;
const UUID_PATTERN = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i;

export function isReleaseChangeRequestInput(value: ReleaseChangeRequestInput): boolean {
  return (
    (value.operation === "replacement" || value.operation === "restore") &&
    RELEASE_ID_PATTERN.test(value.expected_active_release_id) &&
    SHA256_PATTERN.test(value.expected_active_receipt_sha256) &&
    RELEASE_ID_PATTERN.test(value.expected_retained_release_id) &&
    SHA256_PATTERN.test(value.expected_retained_receipt_sha256) &&
    (value.expected_active_release_id !== value.expected_retained_release_id ||
      value.expected_active_receipt_sha256 !== value.expected_retained_receipt_sha256)
  );
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function isDateTime(value: unknown): value is string {
  return typeof value === "string" && !Number.isNaN(new Date(value).getTime());
}

function isDryRun(value: unknown): value is ReleaseChangeDryRun {
  if (!isRecord(value)) return false;
  const input = value as Partial<ReleaseChangeDryRun>;
  return (
    typeof input.ready === "boolean" &&
    typeof input.all_match === "boolean" &&
    (input.operation === "replacement" || input.operation === "restore") &&
    typeof input.expected_active_release_id === "string" &&
    RELEASE_ID_PATTERN.test(input.expected_active_release_id) &&
    typeof input.expected_active_receipt_sha256 === "string" &&
    SHA256_PATTERN.test(input.expected_active_receipt_sha256) &&
    typeof input.expected_retained_release_id === "string" &&
    RELEASE_ID_PATTERN.test(input.expected_retained_release_id) &&
    typeof input.expected_retained_receipt_sha256 === "string" &&
    SHA256_PATTERN.test(input.expected_retained_receipt_sha256) &&
    typeof input.retained_release_present === "boolean" &&
    (!input.current_active_release_id || RELEASE_ID_PATTERN.test(input.current_active_release_id)) &&
    (!input.current_active_receipt_sha256 || SHA256_PATTERN.test(input.current_active_receipt_sha256)) &&
    (!input.confirmation_token || input.confirmation_token.length >= 32) &&
    (!input.confirmation_expires_at || isDateTime(input.confirmation_expires_at))
  );
}

function isStatus(value: unknown): value is ReleaseChangeStatus {
  return typeof value === "string" && ["pending", "claimed", "confirmed", "conflict", "expired", "failed", "unknown"].includes(value);
}

function isCompletionResult(value: unknown): value is ReleaseChangeCompletionResult {
  return typeof value === "string" && ["succeeded", "failed", "conflict", "needs_reconcile"].includes(value);
}

function isRequestStatus(value: unknown): value is ReleaseChangeRequestStatus {
  if (!isRecord(value) || !isStatus(value.status)) return false;
  if (value.request_id !== undefined && (typeof value.request_id !== "string" || !UUID_PATTERN.test(value.request_id))) return false;
  if (value.operation !== undefined && value.operation !== "replacement" && value.operation !== "restore") return false;
  for (const key of ["expected_active_release_id", "expected_retained_release_id"] as const) {
    if (value[key] !== undefined && (typeof value[key] !== "string" || !RELEASE_ID_PATTERN.test(value[key]))) return false;
  }
  for (const key of ["expected_active_receipt_sha256", "expected_retained_receipt_sha256"] as const) {
    if (value[key] !== undefined && (typeof value[key] !== "string" || !SHA256_PATTERN.test(value[key]))) return false;
  }
  for (const key of ["claimed_at", "completed_at", "expires_at", "created_at"] as const) {
    if (value[key] !== undefined && !isDateTime(value[key])) return false;
  }
  if (value.completion_result !== undefined && !isCompletionResult(value.completion_result)) return false;
  return value.completion_reason === undefined || typeof value.completion_reason === "string";
}

function unwrapData(payload: unknown): unknown {
  return isRecord(payload) && "data" in payload ? payload.data : payload;
}

function readError(payload: unknown): { code?: string; message?: string } {
  if (!isRecord(payload)) return {};
  const source = isRecord(payload.error) ? payload.error : payload;
  return {
    code: typeof source.code === "string" ? source.code : undefined,
    message: typeof source.message === "string" ? source.message : undefined,
  };
}

async function sendJSON<T>(
  path: string,
  init: RequestInit,
  guard: (value: unknown) => value is T,
): Promise<ReleaseChangeReadResult<T>> {
  try {
    const response = await consoleRequest(path, init);
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    const payload = await readConsoleJSON(response);
    if (response.status === 400) {
      const error = readError(payload);
      return { state: "invalid", ...error };
    }
    if (response.status === 409) {
      const error = readError(payload);
      return { state: "conflict", ...error };
    }
    if (!response.ok) {
      const error = readError(payload);
      return { state: "unavailable", ...error };
    }
    const data = unwrapData(payload);
    return guard(data) ? { state: "authenticated", data } : { state: "unavailable" };
  } catch {
    return { state: "unavailable" };
  }
}

const requestHeaders = { Accept: "application/json", "Content-Type": "application/json" };

export function dryRunReleaseChangeRequest(
  input: ReleaseChangeRequestInput,
): Promise<ReleaseChangeReadResult<ReleaseChangeDryRun>> {
  if (!isReleaseChangeRequestInput(input)) return Promise.resolve({ state: "invalid", code: "INVALID_REQUEST" });
  return sendJSON<ReleaseChangeDryRun>("/api/v1/library/release-change-requests/dry-run", {
    method: "POST",
    credentials: "same-origin",
    headers: requestHeaders,
    body: JSON.stringify(input),
  }, isDryRun);
}

export function queueReleaseChangeRequest(
  input: ReleaseChangeConfirmRequest,
  idempotencyKey: string,
): Promise<ReleaseChangeReadResult<ReleaseChangeRequestStatus>> {
  if (!isReleaseChangeRequestInput(input) || input.confirmation_token.length < 32 || idempotencyKey.trim().length < 8) {
    return Promise.resolve({ state: "invalid", code: "INVALID_REQUEST" });
  }
  return sendJSON<ReleaseChangeRequestStatus>("/api/v1/library/release-change-requests", {
    method: "POST",
    credentials: "same-origin",
    headers: { ...requestHeaders, "Idempotency-Key": idempotencyKey },
    body: JSON.stringify(input),
  }, isRequestStatus);
}

export function fetchReleaseChangeRequestStatus(
  requestID: string,
): Promise<ReleaseChangeReadResult<ReleaseChangeRequestStatus>> {
  if (!UUID_PATTERN.test(requestID.trim())) return Promise.resolve({ state: "invalid", code: "INVALID_REQUEST" });
  return sendJSON<ReleaseChangeRequestStatus>(
    `/api/v1/library/release-change-requests/${encodeURIComponent(requestID.trim())}`,
    { credentials: "same-origin", headers: { Accept: "application/json" } },
    isRequestStatus,
  );
}
