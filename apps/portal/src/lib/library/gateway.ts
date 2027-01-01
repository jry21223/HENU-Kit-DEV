/**
 * Library gateway adapter.
 *
 * Gateway/API 可用时加载真实 materials；
 * mock 仅在 NEXT_PUBLIC_PORTAL_ALLOW_MOCK=1 且非 require-gateway 时可用。
 * 生产环境禁止静默回退 STATIC_MATERIALS。
 */

import { fetchLibraryMaterials, mockAllowed } from "@/lib/api/client";
import type { Material as ApiMaterial } from "@/lib/api/types";
import { STATIC_MATERIALS, type Material } from "./mock";

let cachedMaterials: Material[] | null = null;
let inflight: Promise<Material[]> | null = null;

export function normalizeMaterialTags(raw?: string[]): string[] | undefined {
  if (!Array.isArray(raw) || raw.length === 0) return undefined;
  const out: string[] = [];
  const seen = new Set<string>();
  for (const item of raw) {
    if (typeof item !== "string") continue;
    const trimmed = item.trim();
    if (!trimmed) continue;
    const key = trimmed.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(trimmed);
  }
  return out.length > 0 ? out : undefined;
}

export function toMaterial(m: ApiMaterial): Material {
  const authors = m.attribution?.authors?.filter((item) => item.trim().length > 0);
  const collectors = m.attribution?.collectors?.filter((item) => item.trim().length > 0);
  const attribution =
    (authors && authors.length > 0) || (collectors && collectors.length > 0)
      ? {
          ...(authors && authors.length > 0 ? { authors } : {}),
          ...(collectors && collectors.length > 0 ? { collectors } : {}),
        }
      : undefined;
  const tags = normalizeMaterialTags(m.tags);
  return {
    id: m.id,
    type: m.type,
    subject: m.subject,
    title: m.title,
    author: m.author,
    intro: m.intro ?? "",
    ...(tags ? { tags } : {}),
    toc: m.toc ?? [],
    pages: [],
    price: m.price,
    previewPages: 0,
    rating: m.rating,
    downloads: m.downloads,
    favs: m.favs,
    downloadAvailable: m.downloadAvailable,
    fileSize: m.fileSize,
    fileFormat: m.fileFormat,
    coverUrl: m.coverUrl,
    pageCount: m.pageCount,
    updatedAt: m.updatedAt,
    attribution,
    slides: [],
  };
}

/**
 * 全量资料目录的共享读取（资料详情的“相关资料”用；首页 01 区块只读分类计数，#555）。
 *
 * 进入对应页面时才请求，不在根布局预取（#546）；并发调用共用同一次请求，成功后在本次
 * 页面会话内缓存。失败不缓存、原样抛出，由调用方经 formatPortalError 映射，并自行决定
 * 能否回退 mock。
 */
export function loadLibraryMaterials(): Promise<Material[]> {
  if (cachedMaterials) return Promise.resolve(cachedMaterials);
  inflight ??= fetchLibraryMaterials()
    .then((response) => rememberLibraryMaterials(response.materials))
    .finally(() => {
      inflight = null;
    });
  return inflight;
}

/**
 * /library 列表每次进入都实时读取全量目录（统计必须是最新的）；读到后写入共享缓存，
 * 从列表点进详情时“相关资料”不必再下载一遍。
 */
export function rememberLibraryMaterials(materials: ApiMaterial[]): Material[] {
  cachedMaterials = materials.map(toMaterial);
  return cachedMaterials;
}

/**
 * 获取资料列表。
 * - gateway 已加载：API 数据
 * - mock 允许：STATIC_MATERIALS
 * - 否则空数组（页面应展示 error banner）
 */
export function getMaterials(): Material[] {
  if (cachedMaterials) return cachedMaterials;
  if (mockAllowed) return STATIC_MATERIALS;
  return [];
}
