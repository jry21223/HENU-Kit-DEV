import { consoleRequest, readConsoleJSON } from "./console-session";
import type { ExtensionReadResult } from "./console-extensions";

export type CoverTaskOperationalStatus =
  | "undispatched"
  | "running"
  | "lease_expired"
  | "quarantined"
  | "outcome_unknown"
  | "completed"
  | "skipped";

export type CoverTaskLeaseState = "none" | "active" | "expired";

export interface CoverTaskReceipt {
  event_type: string;
  attempt: number;
  reason_code: string;
  summary: string;
  actor_ref?: string;
  recorded_at: string;
}

export interface CoverTaskRetryEligibility {
  allowed: boolean;
  reason_code: string;
  reason: string;
  current_input_valid: boolean;
  has_active_lease: boolean;
  version_compatible: boolean;
  safe_to_recompute: boolean;
}

export interface CoverTaskLastRetry {
  actor_user_id: string;
  reason: string;
  requested_at: string;
}

export interface CoverTaskDetail {
  task_id: string;
  task_ref: string;
  material_id: string;
  material_ref: string;
  release_id: string;
  source_sha256: string;
  render_version: string;
  route_generation: number;
  version: number;
  delivery_generation: number;
  retry_count: number;
  status: string;
  operational_status: CoverTaskOperationalStatus;
  lease_state: CoverTaskLeaseState;
  lease_until?: string;
  leased_node_ref?: string;
  attempt: number;
  source_at: string;
  checked_at: string;
  wait_duration_seconds: number;
  outcome_reason?: string;
  actionable_reason_code: string;
  actionable_reason: string;
  last_receipt: CoverTaskReceipt;
  recent_events?: CoverTaskReceipt[];
  retry_eligibility: CoverTaskRetryEligibility;
  last_retry?: CoverTaskLastRetry;
  cover_sha256?: string;
  cover_bytes?: number;
  cover_width?: number;
  cover_height?: number;
  created_at: string;
  updated_at: string;
  completed_at?: string;
}

export interface CoverTaskListCounts {
  total: number;
  undispatched: number;
  running: number;
  lease_expired: number;
  quarantined: number;
  outcome_unknown: number;
  completed: number;
  skipped: number;
}

export interface CoverTaskListSnapshot {
  checked_at: string;
  source_at?: string;
  counts: CoverTaskListCounts;
  tasks: CoverTaskDetail[];
}

export interface CoverTaskRetryReceipt {
  operation: "cover_task_retry";
  status: "succeeded";
  idempotent_replay: boolean;
  idempotency_key: string;
  task_id: string;
  task_ref: string;
  actor_user_id: string;
  reason: string;
  previous_version: number;
  version: number;
  delivery_generation: number;
  retry_count: number;
  attempt: number;
  task_status: "queued";
  operational_status: "undispatched";
  recorded_at: string;
}

export type CoverTaskRetryResult =
  | { state: "succeeded"; receipt: CoverTaskRetryReceipt }
  | { state: "rejected"; code: string; message: string; status: number }
  | { state: "signed_out" | "denied" | "not_found" | "invalid" | "unknown" | "unavailable" };

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function isValidCoverTaskID(value: string): boolean {
  return UUID_PATTERN.test(value.trim());
}

export function coverTaskStatusMeta(status: string): { label: string; color: string } {
  const map: Record<string, { label: string; color: string }> = {
    undispatched: { label: "未发 / 排队中", color: "default" },
    running: { label: "执行中", color: "processing" },
    lease_expired: { label: "租约已过期", color: "warning" },
    quarantined: { label: "已隔离", color: "error" },
    outcome_unknown: { label: "结果未知", color: "magenta" },
    completed: { label: "已完成", color: "success" },
    skipped: { label: "已跳过（默认封面）", color: "gold" },
  };
  return map[status] ?? { label: "状态未知", color: "default" };
}

export function formatWaitDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return "0 秒";
  const total = Math.floor(seconds);
  if (total < 60) return `${total} 秒`;
  const mins = Math.floor(total / 60);
  const remSecs = total % 60;
  if (mins < 60) return remSecs > 0 ? `${mins} 分 ${remSecs} 秒` : `${mins} 分钟`;
  const hours = Math.floor(mins / 60);
  const remMins = mins % 60;
  return remMins > 0 ? `${hours} 小时 ${remMins} 分` : `${hours} 小时`;
}

export function canShowCoverTaskRetryAction(
  task: Pick<CoverTaskDetail, "retry_eligibility">,
  canManage: boolean,
): boolean {
  return canManage && Boolean(task.retry_eligibility?.allowed);
}

function isEnvelope(value: unknown): value is { data: unknown } {
  return Boolean(value && typeof value === "object" && "data" in value);
}

function parseErrorBody(value: unknown): { code: string; message: string } {
  if (value && typeof value === "object" && "error" in value) {
    const err = (value as { error?: { code?: unknown; message?: unknown } }).error;
    return {
      code: typeof err?.code === "string" ? err.code : "RETRY_REJECTED",
      message: typeof err?.message === "string" ? err.message : "当前任务状态不允许重试。",
    };
  }
  return { code: "RETRY_REJECTED", message: "当前任务状态不允许重试。" };
}

export async function fetchCoverTasks(params: {
  status?: CoverTaskOperationalStatus;
  limit?: number;
  signal?: AbortSignal;
} = {}): Promise<ExtensionReadResult<CoverTaskListSnapshot>> {
  try {
    const query = new URLSearchParams();
    if (params.status) query.set("status", params.status);
    if (params.limit && params.limit > 0) query.set("limit", String(params.limit));
    const url = query.size > 0 ? `/api/v1/library/cover-tasks?${query.toString()}` : "/api/v1/library/cover-tasks";
    const response = await consoleRequest(url, {
      credentials: "same-origin",
      signal: params.signal,
      headers: { Accept: "application/json" },
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const env = await readConsoleJSON(response);
    if (!isEnvelope(env) || !env.data || typeof env.data !== "object") return { state: "unavailable" };
    return { state: "authenticated", data: env.data as CoverTaskListSnapshot };
  } catch {
    return { state: "unavailable" };
  }
}

export async function fetchCoverTaskDetail(
  taskID: string,
  signal?: AbortSignal,
): Promise<ExtensionReadResult<CoverTaskDetail>> {
  const trimmed = taskID.trim();
  if (!isValidCoverTaskID(trimmed)) return { state: "not_found" };
  try {
    const response = await consoleRequest(`/api/v1/library/cover-tasks/${encodeURIComponent(trimmed)}`, {
      credentials: "same-origin",
      signal,
      headers: { Accept: "application/json" },
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const env = await readConsoleJSON(response);
    if (!isEnvelope(env) || !env.data || typeof env.data !== "object") return { state: "unavailable" };
    return { state: "authenticated", data: env.data as CoverTaskDetail };
  } catch {
    return { state: "unavailable" };
  }
}

export async function retryCoverTask(
  taskID: string,
  input: { expected_version: number; reason: string },
  idempotencyKey: string,
): Promise<CoverTaskRetryResult> {
  try {
    const response = await consoleRequest(
      `/api/v1/library/cover-tasks/${encodeURIComponent(taskID.trim())}/retry`,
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
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 400) return { state: "invalid" };
    if (response.status === 409 || response.status === 422) {
      const body = await readConsoleJSON(response).catch(() => null);
      const parsed = parseErrorBody(body);
      return { state: "rejected", code: parsed.code, message: parsed.message, status: response.status };
    }
    if (!response.ok) return { state: "unknown" };
    const env = await readConsoleJSON(response);
    if (!isEnvelope(env) || !env.data || typeof env.data !== "object") return { state: "unknown" };
    return { state: "succeeded", receipt: env.data as CoverTaskRetryReceipt };
  } catch {
    return { state: "unknown" };
  }
}

export async function resolveCoverTaskRetryOperation(
  idempotencyKey: string,
): Promise<CoverTaskRetryResult> {
  try {
    const response = await consoleRequest("/api/v1/library/cover-tasks/operations/retry", {
      credentials: "same-origin",
      headers: {
        Accept: "application/json",
        "Idempotency-Key": idempotencyKey,
      },
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const env = await readConsoleJSON(response);
    if (!isEnvelope(env) || !env.data || typeof env.data !== "object") return { state: "unavailable" };
    return { state: "succeeded", receipt: env.data as CoverTaskRetryReceipt };
  } catch {
    return { state: "unavailable" };
  }
}
