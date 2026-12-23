import type { PortalPracticeQuestion, PracticeFeedbackCategory } from "@/lib/api/types";

export type PracticeFeedbackPresetValue =
  | "wrong_answer"
  | "explanation_issue"
  | "question_issue"
  | "media_or_formula"
  | "other";

export const DEFAULT_FEEDBACK_CATEGORY: PracticeFeedbackPresetValue = "wrong_answer";

export const DEFAULT_MEDIA_OR_FORMULA_DETAIL = "题目缺图或公式显示异常";

const MAX_FEEDBACK_DETAIL_LENGTH = 4000;

const OPTION_LABEL = ["A", "B", "C", "D", "E", "F", "G", "H"];

export const FEEDBACK_PRESETS: ReadonlyArray<{
  value: PracticeFeedbackPresetValue;
  label: string;
}> = [
  { value: "wrong_answer", label: "答案有误" },
  { value: "explanation_issue", label: "修改 / 补充解析" },
  { value: "question_issue", label: "题干 / 选项有误" },
  { value: "media_or_formula", label: "缺图 / 公式异常" },
  { value: "other", label: "其他 / 内容过时" },
];

export const FEEDBACK_CATEGORY_LABELS: Readonly<Record<PracticeFeedbackCategory, string>> = {
  wrong_answer: "答案有误",
  explanation_issue: "修改 / 补充解析",
  question_issue: "题干 / 选项有误",
  media_or_formula: "缺图 / 公式异常",
  other: "其他 / 内容过时",
  ambiguous: "表述歧义",
  typo: "错别字",
  outdated: "内容过时",
};

export function feedbackCategoryLabel(category: PracticeFeedbackCategory): string {
  return FEEDBACK_CATEGORY_LABELS[category];
}

export interface QuickAnswerChoices {
  mode: "single" | "multi";
  choices: Array<{ key: string; label: string }>;
}

export function quickAnswerChoicesForQuestion(
  question: Pick<PortalPracticeQuestion, "type" | "options"> | undefined
): QuickAnswerChoices | null {
  if (!question) return null;
  if (question.type === "judge") {
    return {
      mode: "single",
      choices: [
        { key: "正确", label: "正确" },
        { key: "错误", label: "错误" },
      ],
    };
  }
  if (question.type === "single" || question.type === "multi") {
    const count = question.options?.length ?? 0;
    if (count === 0) return null;
    return {
      mode: question.type,
      choices: Array.from({ length: count }, (_, index) => {
        const label = OPTION_LABEL[index] ?? String(index + 1);
        return { key: label, label };
      }),
    };
  }
  return null;
}

export function toggleSuggestedAnswer(
  current: readonly string[],
  key: string,
  mode: "single" | "multi",
  orderedKeys: readonly string[]
): string[] {
  if (mode === "single") {
    return current.length === 1 && current[0] === key ? [] : [key];
  }
  const next = new Set(current);
  if (next.has(key)) next.delete(key);
  else next.add(key);
  return orderedKeys.filter((item) => next.has(item));
}

export function isFeedbackDetailOptional(
  category: PracticeFeedbackCategory,
  suggestedAnswers: readonly string[]
): boolean {
  if (category === "media_or_formula") return true;
  if (category === "wrong_answer" && suggestedAnswers.length > 0) return true;
  return false;
}

export function feedbackTextareaLabel(
  category: PracticeFeedbackCategory,
  suggestedAnswers: readonly string[]
): string {
  if (category === "wrong_answer" && suggestedAnswers.length > 0) {
    return "补充理由（选填）";
  }
  if (category === "explanation_issue") {
    return "建议解析或勘误说明";
  }
  if (category === "media_or_formula") {
    return "补充说明（选填）";
  }
  return "问题描述";
}

export function feedbackPlaceholder(
  category: PracticeFeedbackCategory,
  hasQuickChoices: boolean
): string {
  switch (category) {
    case "wrong_answer":
      return hasQuickChoices
        ? "补充理由（选填），例如：选该答案的依据或已知条件。"
        : "写出你认为正确的答案和理由。";
    case "explanation_issue":
      return "写出你建议的解析，或指出哪一步推导/公式有误（支持粘贴公式）";
    case "question_issue":
      return "指出题干或哪个选项的表述有误、存在错别字。";
    case "media_or_formula":
      return "可不填直接提交；如需补充，可说明缺少的图片或公式显示异常位置。";
    default:
      return "补充说明问题或需要更新的内容。";
  }
}

export type FeedbackSubmissionResolution =
  | { ok: true; detail: string }
  | { ok: false; error: string };

export function resolveFeedbackSubmission(input: {
  category: PracticeFeedbackCategory;
  detail: string;
  suggestedAnswers: readonly string[];
  hasQuickChoices: boolean;
}): FeedbackSubmissionResolution {
  const trimmed = input.detail.trim();

  if (input.category === "wrong_answer" && input.suggestedAnswers.length > 0) {
    const prefix = `建议答案：${input.suggestedAnswers.join("、")}`;
    const combined = trimmed ? `${prefix}\n说明：${trimmed}` : prefix;
    if ([...combined].length > MAX_FEEDBACK_DETAIL_LENGTH) {
      return { ok: false, error: "说明内容超过 4000 字上限，请适当精简。" };
    }
    return { ok: true, detail: combined };
  }

  if (input.category === "media_or_formula") {
    const combined = trimmed || DEFAULT_MEDIA_OR_FORMULA_DETAIL;
    if ([...combined].length > MAX_FEEDBACK_DETAIL_LENGTH) {
      return { ok: false, error: "说明内容超过 4000 字上限，请适当精简。" };
    }
    return { ok: true, detail: combined };
  }

  if (!trimmed) {
    if (input.category === "wrong_answer" && input.hasQuickChoices) {
      return { ok: false, error: "请先点选建议答案，或填写问题说明。" };
    }
    if (input.category === "explanation_issue") {
      return { ok: false, error: "请写出你建议的解析，或指出推导/公式有误之处。" };
    }
    return { ok: false, error: "请简单描述问题，方便题库维护者定位。" };
  }

  if ([...trimmed].length > MAX_FEEDBACK_DETAIL_LENGTH) {
    return { ok: false, error: "说明内容超过 4000 字上限，请适当精简。" };
  }

  return { ok: true, detail: trimmed };
}
