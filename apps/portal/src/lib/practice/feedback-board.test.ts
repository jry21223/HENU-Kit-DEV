import { describe, expect, it } from "vitest";
import {
  FEEDBACK_BOARD_FALLBACK_CHAPTER,
  FEEDBACK_BOARD_FALLBACK_SUMMARY,
  filterSafeRecentResolved,
  formatFeedbackBoardDate,
  formatFeedbackBoardTimestamp,
  resolveFeedbackCategoryLabel,
  resolveProgressPercent,
  sanitizePublicChapterName,
  sanitizePublicFeedbackSummary,
} from "./feedback-board";

describe("feedback-board sanitization and formatting", () => {
  it("preserves benign plain-text correction summaries and collapses whitespace", () => {
    expect(
      sanitizePublicFeedbackSummary("建议答案：B\n说明：教材第 3 章原话明确为线性无关")
    ).toBe("建议答案：B 说明：教材第 3 章原话明确为线性无关");
  });

  it("collapses XSS, SQLi, template injection, URLs, and contacts to safe fallback", () => {
    const unsafeCases = [
      "<script>alert(1)</script>",
      "<img src=x onerror=alert(1)>",
      "' or '1'='1",
      "{{7*7}} 探测",
      "看这里 https://spam.example.com/a",
      "请联系 student@henu.edu.cn",
      "加QQ 123456789 领答案",
      "加微信 henu_helper 代考",
      "手机号 13800138000",
      "test",
      "   ",
    ];
    for (const raw of unsafeCases) {
      expect(sanitizePublicFeedbackSummary(raw)).toBe(FEEDBACK_BOARD_FALLBACK_SUMMARY);
    }
  });

  it("drops non-resolved items and sanitizes resolved entries", () => {
    const result = filterSafeRecentResolved([
      {
        id: "FB-11111111",
        bank_id: "11111111-1111-4111-8111-111111111111",
        bank_key: "cn",
        bank_name: "计算机网络",
        chapter_name: "<script>bad</script>",
        category: "wrong_answer",
        category_label: "答案有误",
        status: "resolved",
        updated_at: "2026-12-29T08:30:00Z",
        summary: "' or '1'='1 <script>alert(1)</script>",
      },
      {
        id: "FB-22222222",
        bank_id: "11111111-1111-4111-8111-111111111111",
        bank_key: "cn",
        bank_name: "计算机网络",
        chapter_name: "第四章 网络层",
        category: "question_issue",
        category_label: "题干 / 选项有误",
        status: "pending",
        updated_at: "2026-12-29T09:00:00Z",
        summary: "未审核自由文本绝不能显示",
      },
    ]);

    expect(result).toHaveLength(1);
    expect(result[0].chapter_name).toBe(FEEDBACK_BOARD_FALLBACK_CHAPTER);
    expect(result[0].summary).toBe(FEEDBACK_BOARD_FALLBACK_SUMMARY);
  });

  it("sanitizes chapter names safely", () => {
    expect(sanitizePublicChapterName("第四章 网络层")).toBe("第四章 网络层");
    expect(sanitizePublicChapterName("<svg onload=alert(1)>")).toBe(FEEDBACK_BOARD_FALLBACK_CHAPTER);
  });

  it("maps category labels, clamps progress percentages, and formats UTC+8 timestamps", () => {
    expect(resolveFeedbackCategoryLabel("explanation_issue")).toBe("修改 / 补充解析");
    expect(resolveProgressPercent(190, 190)).toBe(100);
    expect(resolveProgressPercent(0, 0)).toBe(0);
    expect(formatFeedbackBoardTimestamp("2026-12-29T08:30:00Z")).toBe("12-29 16:30");
    expect(formatFeedbackBoardDate("2026-12-29T08:30:00Z")).toBe("2026-12-29");
    expect(formatFeedbackBoardTimestamp("invalid")).toBe("—");
  });
});
