import { describe, expect, it } from "vitest";
import {
  buildAssistantHandoffPayload,
  buildAssistantHandoffUrl,
  formatUserAnswerForAi,
  MAX_ASSISTANT_HANDOFF_URL_LENGTH,
  parseRetryAfterSeconds,
  quickPromptsForQuestion,
  resolveAssistantBaseUrl,
  type PracticeAskAiQuestionContext,
} from "./ask-ai";

describe("practice ask-ai helpers", () => {
  it("formats single, multi, judge, and blank user answers cleanly", () => {
    expect(
      formatUserAnswerForAi(
        { type: "single", content: "stem", options: ["2x", "x"] },
        0
      )
    ).toBe("A. 2x");
    expect(
      formatUserAnswerForAi(
        { type: "multi", content: "stem", options: ["甲", "乙", "丙"] },
        [2, 0]
      )
    ).toBe("A. 甲；C. 丙");
    expect(
      formatUserAnswerForAi({ type: "judge", content: "stem" }, false)
    ).toBe("错误");
    expect(
      formatUserAnswerForAi(
        { type: "blank", content: "___ 和 ___", blank_count: 2 },
        ["队列", "栈"]
      )
    ).toBe("第 1 空：队列；第 2 空：栈");
  });

  it("offers spoiler-safe prompts before submit and wrong-answer diagnostics after submit", () => {
    const before = quickPromptsForQuestion({
      question_type: "single",
      submitted: false,
      correct: null,
    });
    expect(before.map((item) => item.label)).toContain("梳理思路（不剧透）");
    expect(before.find((item) => item.id === "direct-answer")?.mode).toBe("direct_answer");
    expect(before.find((item) => item.id === "hint-approach")?.mode).toBe("hint");

    const wrong = quickPromptsForQuestion({
      question_type: "single",
      submitted: true,
      correct: false,
    });
    expect(wrong.map((item) => item.label)).toEqual([
      "为什么我选的错",
      "通俗讲一遍",
      "考前速记口诀",
    ]);
    expect(wrong.every((item) => item.mode === "explain")).toBe(true);
  });

  it("validates assistant base URL safely and defaults to /assistant/", () => {
    expect(resolveAssistantBaseUrl("")).toBe("/assistant/");
    expect(resolveAssistantBaseUrl("/assistant/")).toBe("/assistant/");
    expect(resolveAssistantBaseUrl("https://assistant.henukit.cn/chat")).toBe(
      "https://assistant.henukit.cn/chat"
    );
    expect(resolveAssistantBaseUrl("javascript:alert(1)")).toBe("/assistant/");
    expect(resolveAssistantBaseUrl("//evil.example/assistant")).toBe("/assistant/");
  });

  it("builds bounded, spoiler-safe handoff URL and payload without leaking answers before submit", () => {
    const unsubmitted: PracticeAskAiQuestionContext = {
      bank_id: "33333333-3333-4333-8333-333333333333",
      question_id: "55555555-5555-4555-8555-555555555555",
      bank_name: "高等数学（上）",
      chapter: "第二章 导数与微分",
      question_type: "single",
      stem: "设 $f(x) = x^2$，求 $f'(x)$。" + "这是一段很长的背景材料。".repeat(80),
      options: ["2x", "x", "x^2", "2"],
      user_answer: "B. x",
      submitted: false,
      correct: false,
      expected_answer: "A. 2x",
      analysis: "幂函数求导标准解析",
    };

    const payload = buildAssistantHandoffPayload(unsubmitted, "先回顾幂函数求导法则。");
    expect(payload.submitted).toBe(false);
    expect(payload.expected_answer).toBeUndefined();
    expect(payload.analysis).toBeUndefined();
    expect(payload.correct).toBeUndefined();
    expect(payload.prompt).not.toContain("幂函数求导标准解析");
    expect(payload.prompt).not.toContain("参考答案");

    const url = buildAssistantHandoffUrl(unsubmitted, "先回顾幂函数求导法则。");
    expect(url.startsWith("/assistant/?")).toBe(true);
    expect(url.length).toBeLessThanOrEqual(MAX_ASSISTANT_HANDOFF_URL_LENGTH);

    const parsed = new URL(url, "https://henukit.cn");
    expect(parsed.searchParams.get("source")).toBe("practice");
    expect(parsed.searchParams.get("bank")).toBe("高等数学（上）");
    expect(parsed.searchParams.get("question")).toBe("55555555-5555-4555-8555-555555555555");
    expect(parsed.searchParams.get("submitted")).toBe("0");
    expect(parsed.searchParams.get("prompt")).toContain("高等数学（上）");
  });

  it("includes expected answer in handoff after submission and parses Retry-After", () => {
    const submitted: PracticeAskAiQuestionContext = {
      bank_name: "数据结构",
      chapter: "排序",
      question_type: "single",
      stem: "快速排序最坏时间复杂度是多少？",
      options: ["O(n)", "O(n log n)", "O(n^2)", "O(1)"],
      user_answer: "B. O(n log n)",
      submitted: true,
      correct: false,
      expected_answer: "C. O(n^2)",
      analysis: "枢轴极不平衡时退化。",
    };
    const url = buildAssistantHandoffUrl(submitted, "已定位到最坏情况退化原因。");
    const parsed = new URL(url, "https://henukit.cn");
    expect(parsed.searchParams.get("submitted")).toBe("1");
    expect(parsed.searchParams.get("prompt")).toContain("参考答案：C. O(n^2)");
    expect(url.length).toBeLessThanOrEqual(MAX_ASSISTANT_HANDOFF_URL_LENGTH);

    expect(parseRetryAfterSeconds("18")).toBe(18);
    expect(parseRetryAfterSeconds("0")).toBeNull();
    expect(parseRetryAfterSeconds("abc")).toBeNull();
  });
});
