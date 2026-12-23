import { describe, expect, it } from "vitest";
import {
  DEFAULT_MEDIA_OR_FORMULA_DETAIL,
  FEEDBACK_PRESETS,
  feedbackCategoryLabel,
  feedbackPlaceholder,
  feedbackTextareaLabel,
  isFeedbackDetailOptional,
  quickAnswerChoicesForQuestion,
  resolveFeedbackSubmission,
  toggleSuggestedAnswer,
} from "./feedback-presets";

describe("feedback-presets", () => {
  it("exposes the five intuitive Chinese presets in order", () => {
    expect(FEEDBACK_PRESETS).toEqual([
      { value: "wrong_answer", label: "答案有误" },
      { value: "explanation_issue", label: "修改 / 补充解析" },
      { value: "question_issue", label: "题干 / 选项有误" },
      { value: "media_or_formula", label: "缺图 / 公式异常" },
      { value: "other", label: "其他 / 内容过时" },
    ]);
  });

  it("maps both new and legacy/Android feedback categories to Chinese labels", () => {
    expect(feedbackCategoryLabel("wrong_answer")).toBe("答案有误");
    expect(feedbackCategoryLabel("explanation_issue")).toBe("修改 / 补充解析");
    expect(feedbackCategoryLabel("question_issue")).toBe("题干 / 选项有误");
    expect(feedbackCategoryLabel("media_or_formula")).toBe("缺图 / 公式异常");
    expect(feedbackCategoryLabel("other")).toBe("其他 / 内容过时");
    expect(feedbackCategoryLabel("ambiguous")).toBe("表述歧义");
    expect(feedbackCategoryLabel("typo")).toBe("错别字");
    expect(feedbackCategoryLabel("outdated")).toBe("内容过时");
  });

  it("derives quick answer choices for single, multi, judge, and blank questions", () => {
    expect(
      quickAnswerChoicesForQuestion({ type: "single", options: ["甲", "乙", "丙", "丁"] })
    ).toEqual({
      mode: "single",
      choices: [
        { key: "A", label: "A" },
        { key: "B", label: "B" },
        { key: "C", label: "C" },
        { key: "D", label: "D" },
      ],
    });
    expect(
      quickAnswerChoicesForQuestion({ type: "multi", options: ["甲", "乙", "丙"] })
    ).toEqual({
      mode: "multi",
      choices: [
        { key: "A", label: "A" },
        { key: "B", label: "B" },
        { key: "C", label: "C" },
      ],
    });
    expect(quickAnswerChoicesForQuestion({ type: "judge" })).toEqual({
      mode: "single",
      choices: [
        { key: "正确", label: "正确" },
        { key: "错误", label: "错误" },
      ],
    });
    expect(quickAnswerChoicesForQuestion({ type: "blank" })).toBeNull();
    expect(quickAnswerChoicesForQuestion({ type: "single", options: [] })).toBeNull();
  });

  it("toggles single and multi suggested answers cleanly in canonical option order", () => {
    const order = ["A", "B", "C", "D"];
    expect(toggleSuggestedAnswer([], "B", "single", order)).toEqual(["B"]);
    expect(toggleSuggestedAnswer(["B"], "C", "single", order)).toEqual(["C"]);
    expect(toggleSuggestedAnswer(["C"], "C", "single", order)).toEqual([]);

    expect(toggleSuggestedAnswer([], "C", "multi", order)).toEqual(["C"]);
    expect(toggleSuggestedAnswer(["C"], "A", "multi", order)).toEqual(["A", "C"]);
    expect(toggleSuggestedAnswer(["A", "C"], "C", "multi", order)).toEqual(["A"]);
  });

  it("submits wrong_answer with suggested options in one click and optional extra note", () => {
    expect(
      resolveFeedbackSubmission({
        category: "wrong_answer",
        detail: "   ",
        suggestedAnswers: ["B"],
        hasQuickChoices: true,
      })
    ).toEqual({ ok: true, detail: "建议答案：B" });

    expect(
      resolveFeedbackSubmission({
        category: "wrong_answer",
        detail: "教材第 3 章定义明确选 A 和 C",
        suggestedAnswers: ["A", "C"],
        hasQuickChoices: true,
      })
    ).toEqual({
      ok: true,
      detail: "建议答案：A、C\n说明：教材第 3 章定义明确选 A 和 C",
    });

    expect(
      resolveFeedbackSubmission({
        category: "wrong_answer",
        detail: "",
        suggestedAnswers: ["正确"],
        hasQuickChoices: true,
      })
    ).toEqual({ ok: true, detail: "建议答案：正确" });

    expect(
      resolveFeedbackSubmission({
        category: "wrong_answer",
        detail: "",
        suggestedAnswers: [],
        hasQuickChoices: true,
      })
    ).toEqual({ ok: false, error: "请先点选建议答案，或填写问题说明。" });
  });

  it("supports zero-typing submit for media_or_formula and preserves custom note", () => {
    expect(isFeedbackDetailOptional("media_or_formula", [])).toBe(true);
    expect(feedbackTextareaLabel("media_or_formula", [])).toBe("补充说明（选填）");
    expect(
      resolveFeedbackSubmission({
        category: "media_or_formula",
        detail: "  ",
        suggestedAnswers: [],
        hasQuickChoices: false,
      })
    ).toEqual({ ok: true, detail: DEFAULT_MEDIA_OR_FORMULA_DETAIL });

    expect(
      resolveFeedbackSubmission({
        category: "media_or_formula",
        detail: "题干第二行的积分公式没有渲染出来",
        suggestedAnswers: [],
        hasQuickChoices: false,
      })
    ).toEqual({ ok: true, detail: "题干第二行的积分公式没有渲染出来" });
  });

  it("uses dedicated explanation placeholder and requires explanation text", () => {
    expect(feedbackPlaceholder("explanation_issue", true)).toBe(
      "写出你建议的解析，或指出哪一步推导/公式有误（支持粘贴公式）"
    );
    expect(feedbackTextareaLabel("explanation_issue", [])).toBe("建议解析或勘误说明");
    expect(
      resolveFeedbackSubmission({
        category: "explanation_issue",
        detail: "",
        suggestedAnswers: [],
        hasQuickChoices: true,
      })
    ).toEqual({ ok: false, error: "请写出你建议的解析，或指出推导/公式有误之处。" });

    expect(
      resolveFeedbackSubmission({
        category: "explanation_issue",
        detail: "利用洛必达法则可得极限为 1/2",
        suggestedAnswers: [],
        hasQuickChoices: true,
      })
    ).toEqual({ ok: true, detail: "利用洛必达法则可得极限为 1/2" });
  });

  it("omits redundant question-number copy from all placeholders and enforces 4000-char limit", () => {
    for (const preset of FEEDBACK_PRESETS) {
      expect(feedbackPlaceholder(preset.value, true)).not.toContain("第 2 题");
      expect(feedbackPlaceholder(preset.value, false)).not.toContain("第 2 题");
    }
    expect(
      resolveFeedbackSubmission({
        category: "other",
        detail: "字".repeat(4001),
        suggestedAnswers: [],
        hasQuickChoices: false,
      })
    ).toEqual({ ok: false, error: "说明内容超过 4000 字上限，请适当精简。" });
  });
});
