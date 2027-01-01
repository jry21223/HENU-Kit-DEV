import type { ConsoleMaterialProjection } from "./console-gateway";

export interface MaterialBadgeMeta {
  label: string;
  color: string;
}

export const MATERIAL_PAGE_SIZE_OPTIONS = [10, 20, 50] as const;
export type MaterialPageSize = (typeof MATERIAL_PAGE_SIZE_OPTIONS)[number];

const CANONICAL_UUID_PATTERN =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function isCanonicalMaterialUUID(value: string): boolean {
  return CANONICAL_UUID_PATTERN.test(value.trim());
}

export function shortMaterialDigest(value?: string | null, head = 10, tail = 8): string {
  if (!value) return "—";
  if (value.length <= head + tail + 1) return value;
  return `${value.slice(0, head)}…${value.slice(-tail)}`;
}

export function materialStatusMeta(status: ConsoleMaterialProjection["status"] | string): MaterialBadgeMeta {
  switch (status) {
    case "published":
      return { label: "已发布", color: "success" };
    case "withdrawn":
      return { label: "已撤回", color: "default" };
    default:
      return { label: "未知状态", color: "default" };
  }
}

export function materialAccessLevelMeta(
  accessLevel: ConsoleMaterialProjection["access_level"] | string,
): MaterialBadgeMeta {
  switch (accessLevel) {
    case "public_free":
      return { label: "公开免费", color: "blue" };
    case "authenticated":
      return { label: "登录可见", color: "gold" };
    case "restricted":
      return { label: "受限访问", color: "volcano" };
    default:
      return { label: "未知级别", color: "default" };
  }
}

export function materialCapabilityMeta(
  kind: "preview" | "download",
  enabled: boolean,
): MaterialBadgeMeta {
  if (kind === "preview") {
    return enabled
      ? { label: "可预览", color: "success" }
      : { label: "不可预览", color: "default" };
  }
  return enabled
    ? { label: "可下载", color: "success" }
    : { label: "不可下载", color: "default" };
}
