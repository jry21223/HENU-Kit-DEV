import { describe, expect, it } from "vitest";
import { normalizeMaterialTags, toMaterial } from "./gateway";
import { matchesSearchText } from "@/lib/search-text";
import type { Material as ApiMaterial } from "@/lib/api/types";

function makeApiMaterial(overrides: Partial<ApiMaterial> = {}): ApiMaterial {
  return {
    id: "11111111-1111-4111-8111-111111111111",
    type: "note",
    subject: "离散数学",
    title: "离散数学_笔记_期末复习总结",
    author: "资料库收录",
    intro: "",
    toc: [],
    pages: [],
    price: 0,
    previewPages: 0,
    downloads: 12,
    downloadAvailable: true,
    fileSize: 4096,
    fileFormat: "pdf",
    ...overrides,
  };
}

describe("library gateway intro and tags normalization", () => {
  it("trims and deduplicates tags case-insensitively while preserving order", () => {
    expect(normalizeMaterialTags([" 布尔代数 ", "TCP", "tcp", "", "   ", "命题逻辑"])).toEqual([
      "布尔代数",
      "TCP",
      "命题逻辑",
    ]);
    expect(normalizeMaterialTags([])).toBeUndefined();
    expect(normalizeMaterialTags(["  "])).toBeUndefined();
    expect(normalizeMaterialTags(undefined)).toBeUndefined();
  });

  it("maps intro and tags cleanly and stays backward-compatible when omitted", () => {
    const enriched = toMaterial(
      makeApiMaterial({
        intro: "梳理命题逻辑、集合论与图论核心考点，适合期末复习。",
        tags: [" 命题逻辑 ", "集合论", "命题逻辑", "图论"],
      })
    );
    expect(enriched.intro).toBe("梳理命题逻辑、集合论与图论核心考点，适合期末复习。");
    expect(enriched.tags).toEqual(["命题逻辑", "集合论", "图论"]);
    expect(matchesSearchText("集合论", enriched.title, enriched.subject, enriched.intro, ...(enriched.tags ?? []))).toBe(true);

    const legacy = toMaterial(makeApiMaterial());
    expect(legacy.intro).toBe("");
    expect(legacy.tags).toBeUndefined();
  });
});
