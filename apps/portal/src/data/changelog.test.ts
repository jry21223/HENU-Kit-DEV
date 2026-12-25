import { describe, expect, it } from "vitest";
import {
  CHANGELOG_ENTRIES,
  formatChangelogDate,
  getLatestChangelogEntry,
} from "./changelog";

/**
 * 严禁在面向学生的更新日志中出现的内部实现词、工具名与工程术语。
 */
const FORBIDDEN_INTERNAL_TERMS = [
  "QuizCraft",
  "MCP",
  "PG16",
  "PostgreSQL",
  "Docker",
  "Playwright",
  "Vitest",
  "Next.js",
  "Tailwind",
  "TypeScript",
  "Redis",
  "API",
  "CI",
  "PR #",
  "PR#",
  "commit",
  "SSR",
  "hydration",
  "localhost",
] as const;

const ISO_DATE_PATTERN = /^\d{4}-\d{2}-\d{2}$/;
const ISSUE_PATTERN = /^NO\.(\d{2,})$/;
const ALLOWED_KINDS = new Set(["new", "improved", "fixed"]);

function isValidCalendarDate(isoDate: string): boolean {
  if (!ISO_DATE_PATTERN.test(isoDate)) return false;
  const [year, month, day] = isoDate.split("-").map(Number);
  const parsed = new Date(Date.UTC(year, month - 1, day));
  return (
    parsed.getUTCFullYear() === year &&
    parsed.getUTCMonth() + 1 === month &&
    parsed.getUTCDate() === day
  );
}

describe("changelog data", () => {
  it("exposes non-empty entries ordered by date descending with consistent issue numbers", () => {
    expect(CHANGELOG_ENTRIES.length).toBeGreaterThanOrEqual(4);
    expect(getLatestChangelogEntry()).toEqual(CHANGELOG_ENTRIES[0]);

    for (let i = 0; i < CHANGELOG_ENTRIES.length; i += 1) {
      const entry = CHANGELOG_ENTRIES[i];
      expect(isValidCalendarDate(entry.date), `${entry.issue} 日期格式无效: ${entry.date}`).toBe(
        true
      );
      const [, month, day] = entry.date.split("-");
      expect(entry.shortDate).toBe(`${month}.${day}`);
      expect(formatChangelogDate(entry.date)).toBe(entry.date.replace(/-/g, "."));

      const issueMatch = ISSUE_PATTERN.exec(entry.issue);
      expect(issueMatch, `期号格式应为 NO.XX: ${entry.issue}`).not.toBeNull();
      expect(Number(issueMatch![1])).toBe(CHANGELOG_ENTRIES.length - i);

      expect(entry.label.trim().length).toBeGreaterThan(0);
      expect(entry.title.trim().length).toBeGreaterThan(0);
      expect(entry.summary.trim().length).toBeGreaterThan(0);
      expect(entry.stats.length).toBeGreaterThanOrEqual(2);
      expect(entry.stats.length).toBeLessThanOrEqual(3);
      for (const stat of entry.stats) {
        expect(stat.trim().length).toBeGreaterThan(0);
      }

      expect(entry.items.length).toBeGreaterThan(0);
      for (const item of entry.items) {
        expect(ALLOWED_KINDS.has(item.kind), `未知变更类型: ${item.kind}`).toBe(true);
        expect(item.text.trim().length).toBeGreaterThan(0);
      }

      if (i > 0) {
        const previous = CHANGELOG_ENTRIES[i - 1];
        expect(
          previous.date >= entry.date,
          `条目须按日期倒序排列: ${previous.date} 应不早于 ${entry.date}`
        ).toBe(true);
      }
    }
  });

  it("contains only student-facing copy free of internal technical jargon", () => {
    const violations: string[] = [];

    for (const entry of CHANGELOG_ENTRIES) {
      const texts = [
        entry.issue,
        entry.label,
        entry.title,
        entry.summary,
        ...entry.stats,
        ...entry.items.map((item) => item.text),
      ];
      for (const text of texts) {
        for (const term of FORBIDDEN_INTERNAL_TERMS) {
          const pattern = /^[A-Za-z0-9]+$/.test(term)
            ? new RegExp(`\\b${term}\\b`, "i")
            : new RegExp(term.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "i");
          if (pattern.test(text)) {
            violations.push(`${entry.issue}: 命中禁用技术词 "${term}" -> ${text}`);
          }
        }
      }
    }

    expect(violations).toEqual([]);
  });
});
