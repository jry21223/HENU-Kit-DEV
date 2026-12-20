import { consoleRequest, readConsoleJSON } from "./console-session";
import type { ExtensionReadResult } from "./console-extensions";

export type MaterialsReleaseProjectionStatus = "ok" | "missing" | "unreadable" | "stale";

export type MaterialsReleaseEvidenceState =
  | "waiting"
  | "missing_receipt"
  | "single_object_only"
  | "in_maintenance"
  | "unknown_commit"
  | "recovering"
  | "verified"
  | "superseded"
  | "failed_before_maintenance";

export type MaterialsReleaseRecommendedAction =
  | "wait"
  | "inspect"
  | "recover_by_runbook"
  | "none";

export type MaterialsReleaseStageStatus =
  | "confirmed"
  | "pending"
  | "missing"
  | "partial"
  | "maintenance"
  | "unknown"
  | "recovering"
  | "failed"
  | "superseded";

export interface MaterialsReleaseEvidenceVersions {
  app_version: string;
  materials_tool_version: string;
  active_materials_release_id: string;
  active_materials_receipt_sha256?: string;
}

export interface MaterialsReleaseStageEvidence {
  status: MaterialsReleaseStageStatus;
  observed_at?: string;
  summary: string;
  attempt_locator?: string;
  release_id?: string;
  receipt_sha256?: string;
  reviewed_assets?: number;
  single_object_receipt_count?: number;
  complete_commit?: boolean;
  asset_count?: number;
  release_commit_sha256?: string;
  maintenance_active?: boolean;
  journal_phase?: string;
  active_release_id?: string;
  verified_release_id?: string;
  download_starts_since_activation?: number;
}

export interface MaterialsReleaseStages {
  accepted: MaterialsReleaseStageEvidence;
  prepared: MaterialsReleaseStageEvidence;
  sealed: MaterialsReleaseStageEvidence;
  oss_commit: MaterialsReleaseStageEvidence;
  activation: MaterialsReleaseStageEvidence;
  download_readback: MaterialsReleaseStageEvidence;
}

export interface MaterialsReleaseDeliveryEvidence {
  delivery_id: string;
  correlation_kind: "webhook_delivery" | "admin_request";
  repository: string;
  ref: string;
  source_sha: string;
  release_id?: string;
  receipt_sha256?: string;
  release_commit_sha256?: string;
  state: MaterialsReleaseEvidenceState;
  recommended_action: MaterialsReleaseRecommendedAction;
  guidance: string;
  runbook_ref: string;
  webhook_succeeded_not_published: boolean;
  accepted_at?: string;
  updated_at?: string;
  stages: MaterialsReleaseStages;
}

export interface MaterialsReleaseEvidenceSnapshot {
  read_only: true;
  non_blocking: true;
  projection_status: MaterialsReleaseProjectionStatus;
  projection_note: string;
  projected_at?: string;
  source_at?: string;
  checked_at: string;
  versions: MaterialsReleaseEvidenceVersions;
  deliveries: MaterialsReleaseDeliveryEvidence[];
}

export interface MaterialsReleaseEvidenceDetail {
  read_only: true;
  non_blocking: true;
  projection_status: MaterialsReleaseProjectionStatus;
  projection_note: string;
  projected_at?: string;
  source_at?: string;
  checked_at: string;
  versions: MaterialsReleaseEvidenceVersions;
  delivery: MaterialsReleaseDeliveryEvidence;
}

const DELIVERY_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9-]{0,127}$/;

export function isValidReleaseDeliveryID(value: string): boolean {
  return DELIVERY_ID_PATTERN.test(value.trim());
}

export interface StatusMeta {
  label: string;
  color: string;
}

export function releaseEvidenceStateMeta(state: string): StatusMeta {
  const map: Record<string, StatusMeta> = {
    waiting: { label: "等待执行", color: "processing" },
    missing_receipt: { label: "缺回执", color: "warning" },
    single_object_only: { label: "仅单对象成功", color: "orange" },
    in_maintenance: { label: "维护中", color: "gold" },
    unknown_commit: { label: "未知提交", color: "error" },
    recovering: { label: "恢复中", color: "purple" },
    verified: { label: "已验证", color: "success" },
    superseded: { label: "已被替代", color: "default" },
    failed_before_maintenance: { label: "维护前失败", color: "red" },
  };
  return map[state] ?? { label: "未知状态", color: "default" };
}

export function releaseEvidenceActionMeta(action: string): StatusMeta {
  const map: Record<string, StatusMeta> = {
    wait: { label: "继续等待", color: "processing" },
    inspect: { label: "按说明核查", color: "warning" },
    recover_by_runbook: { label: "按手册恢复", color: "purple" },
    none: { label: "无需操作", color: "success" },
  };
  return map[action] ?? { label: "按说明核查", color: "warning" };
}

export function releaseEvidenceProjectionMeta(status: string): StatusMeta {
  const map: Record<string, StatusMeta> = {
    ok: { label: "只读投影正常", color: "success" },
    missing: { label: "投影缺失（不阻塞发布）", color: "warning" },
    unreadable: { label: "投影不可读（不阻塞发布）", color: "error" },
    stale: { label: "投影已过期（请核对来源时间）", color: "gold" },
  };
  return map[status] ?? { label: "投影状态未知", color: "default" };
}

export function releaseEvidenceStageStatusMeta(status: string): StatusMeta {
  const map: Record<string, StatusMeta> = {
    confirmed: { label: "已确认", color: "success" },
    pending: { label: "待产出", color: "processing" },
    missing: { label: "缺回执", color: "warning" },
    partial: { label: "仅部分回执", color: "orange" },
    maintenance: { label: "维护窗口", color: "gold" },
    unknown: { label: "结果未知", color: "error" },
    recovering: { label: "恢复收敛中", color: "purple" },
    failed: { label: "失败", color: "red" },
    superseded: { label: "已替代", color: "default" },
  };
  return map[status] ?? { label: "未知", color: "default" };
}

export const RELEASE_STAGE_ORDER: Array<{
  key: keyof MaterialsReleaseStages;
  label: string;
}> = [
  { key: "accepted", label: "接受" },
  { key: "prepared", label: "准备" },
  { key: "sealed", label: "封存" },
  { key: "oss_commit", label: "完整 OSS 提交" },
  { key: "activation", label: "激活" },
  { key: "download_readback", label: "下载回读" },
];

async function readEvidenceJSON<T>(
  path: string,
  signal?: AbortSignal,
): Promise<ExtensionReadResult<T>> {
  try {
    const response = await consoleRequest(path, {
      method: "GET",
      signal,
      credentials: "same-origin",
      cache: "no-store",
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const payload = await readConsoleJSON(response);
    if (payload && typeof payload === "object" && "data" in payload) {
      return { state: "authenticated", data: (payload as { data: T }).data };
    }
    return { state: "unavailable" };
  } catch {
    return { state: "unavailable" };
  }
}

export function fetchMaterialsReleaseEvidence(
  options: { limit?: number; signal?: AbortSignal } = {},
): Promise<ExtensionReadResult<MaterialsReleaseEvidenceSnapshot>> {
  const query = options.limit ? `?limit=${encodeURIComponent(String(options.limit))}` : "";
  return readEvidenceJSON<MaterialsReleaseEvidenceSnapshot>(
    `/api/v1/library/release-evidence${query}`,
    options.signal,
  );
}

export function fetchMaterialsReleaseEvidenceByDelivery(
  deliveryId: string,
  options: { signal?: AbortSignal } = {},
): Promise<ExtensionReadResult<MaterialsReleaseEvidenceDetail>> {
  const trimmed = deliveryId.trim();
  if (!isValidReleaseDeliveryID(trimmed)) {
    return Promise.resolve({ state: "not_found" });
  }
  return readEvidenceJSON<MaterialsReleaseEvidenceDetail>(
    `/api/v1/library/release-evidence/${encodeURIComponent(trimmed)}`,
    options.signal,
  );
}
