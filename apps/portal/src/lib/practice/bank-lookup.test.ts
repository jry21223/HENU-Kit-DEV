import { describe, expect, it } from "vitest";
import type { QuizCraftCatalogBank } from "@/lib/api/types";
import {
  buildPracticeQuizHref,
  fallbackLabelForBankParam,
  findMatchingPracticeBank,
  isPoliticalPracticeBank,
} from "./bank-lookup";

const SAMPLE_BANKS: QuizCraftCatalogBank[] = [
  {
    bank_id: "11111111-1111-4111-8111-111111111111",
    bank_version_id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
    name: "数据结构",
    question_count: 248,
    available: true,
    chapters: [],
  },
  {
    bank_id: "22222222-2222-4222-8222-222222222222",
    bank_version_id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
    name: "计算机网络",
    question_count: 180,
    available: true,
    chapters: [],
  },
  {
    bank_id: "33333333-3333-4333-8333-333333333333",
    bank_version_id: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
    name: "马克思主义基本原理",
    question_count: 420,
    available: true,
    chapters: [],
  },
  {
    bank_id: "44444444-4444-4444-8444-444444444444",
    bank_version_id: "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
    name: "Python 程序设计",
    question_count: 161,
    available: true,
    chapters: [],
  },
  {
    bank_id: "55555555-5555-4555-8555-555555555555",
    bank_version_id: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee",
    name: "概率论与数理统计",
    question_count: 120,
    available: true,
    chapters: [],
  },
  {
    bank_id: "66666666-6666-4666-8666-666666666666",
    bank_version_id: "ffffffff-ffff-4fff-8fff-ffffffffffff",
    name: "数字逻辑",
    question_count: 140,
    available: true,
    chapters: [],
  },
];

describe("findMatchingPracticeBank", () => {
  it("resolves all 6 exam scope bank keys accurately", () => {
    expect(findMatchingPracticeBank(SAMPLE_BANKS, "data_structures")?.name).toBe("数据结构");
    expect(findMatchingPracticeBank(SAMPLE_BANKS, "digital_logic")?.name).toBe("数字逻辑");
    expect(findMatchingPracticeBank(SAMPLE_BANKS, "computer_networks")?.name).toBe("计算机网络");
    expect(findMatchingPracticeBank(SAMPLE_BANKS, "probability_statistics_a")?.name).toBe(
      "概率论与数理统计"
    );
    expect(findMatchingPracticeBank(SAMPLE_BANKS, "mayuan")?.name).toBe("马克思主义基本原理");
    expect(findMatchingPracticeBank(SAMPLE_BANKS, "python_development")?.name).toBe(
      "Python 程序设计"
    );
  });

  it("supports exact Chinese name, UUID, and kebab-case keys", () => {
    expect(findMatchingPracticeBank(SAMPLE_BANKS, "数据结构")?.bank_id).toBe(
      SAMPLE_BANKS[0].bank_id
    );
    expect(findMatchingPracticeBank(SAMPLE_BANKS, SAMPLE_BANKS[1].bank_id)?.name).toBe(
      "计算机网络"
    );
    expect(findMatchingPracticeBank(SAMPLE_BANKS, "data-structures")?.name).toBe("数据结构");
    expect(findMatchingPracticeBank(SAMPLE_BANKS, "unknown_bank")).toBeNull();
  });

  it("builds direct quiz URL and readable fallback label", () => {
    expect(buildPracticeQuizHref(SAMPLE_BANKS[0])).toBe(
      `/practice/quiz?bank_id=${SAMPLE_BANKS[0].bank_id}&bank_version_id=${SAMPLE_BANKS[0].bank_version_id}`
    );
    expect(fallbackLabelForBankParam("data_structures")).toBe("数据结构");
    expect(fallbackLabelForBankParam("操作系统")).toBe("操作系统");
  });

  it("identifies political banks without broadening the notice to unrelated courses", () => {
    expect(isPoliticalPracticeBank("马克思主义基本原理")).toBe(true);
    expect(isPoliticalPracticeBank("毛概")).toBe(true);
    expect(isPoliticalPracticeBank("习近平新时代中国特色社会主义思想概论")).toBe(true);
    expect(isPoliticalPracticeBank("中国近现代史纲要")).toBe(true);
    expect(isPoliticalPracticeBank("思想道德与法治")).toBe(true);
    expect(isPoliticalPracticeBank("高等数学")).toBe(false);
    expect(isPoliticalPracticeBank("数据结构")).toBe(false);
  });
});
