import type { PracticeReviewQuestion, PracticeReviewSource } from "@/lib/api/types";
import type { ReviewExportDocument, ReviewExportMode, ReviewExportOptions } from "./types";

/** Restrained brand watermark & attribution copy shared by PDF and Word exports. */
export const EXPORT_WATERMARK_PRIMARY = "HENU Kit · henukit.cn";
export const EXPORT_WATERMARK_SECONDARY = "免费开源复习资料 · 仅供个人学习";
export const EXPORT_WATERMARK_LINE = "HENU Kit · henukit.cn · 免费开源复习资料";
export const EXPORT_FOOTER_TEXT = "HENU Kit · henukit.cn · 免费开源复习资料 · 仅供个人学习复习使用";

export const QUESTION_TYPE_LABELS: Record<PracticeReviewQuestion["type"], string> = {
  single: "单选题",
  multi: "多选题",
  judge: "判断题",
  blank: "填空题",
};

export function questionTypeLabel(type: PracticeReviewQuestion["type"]): string {
  return QUESTION_TYPE_LABELS[type] ?? "题目";
}

export function optionLetter(index: number): string {
  if (index >= 0 && index < 26) {
    return String.fromCharCode(65 + index);
  }
  return String(index + 1);
}

function formatChoiceToken(token: unknown, options?: string[]): string {
  if (typeof token === "number" && Number.isInteger(token) && token >= 0) {
    return optionLetter(token);
  }
  if (typeof token === "string") {
    const trimmed = token.trim();
    if (options) {
      const idx = options.findIndex((opt) => opt === token || opt.trim() === trimmed);
      if (idx >= 0) return optionLetter(idx);
    }
    return trimmed;
  }
  return "";
}

function formatJudgeToken(answer: unknown): string {
  if (typeof answer === "boolean") {
    return answer ? "正确" : "错误";
  }
  if (typeof answer === "number") {
    return answer === 1 ? "正确" : "错误";
  }
  if (typeof answer === "string") {
    const normalized = answer.trim().toLowerCase();
    if (["true", "t", "1", "yes", "y", "right", "对", "正确", "是", "√"].includes(normalized)) {
      return "正确";
    }
    if (["false", "f", "0", "no", "n", "wrong", "错", "错误", "否", "×"].includes(normalized)) {
      return "错误";
    }
    return answer.trim();
  }
  return "";
}

/** Formats a question's reference answer cleanly for print and Word output. */
export function formatReferenceAnswer(question: PracticeReviewQuestion): string {
  const { type, answer, options } = question;
  if (type === "single") {
    return formatChoiceToken(answer, options);
  }
  if (type === "multi") {
    if (Array.isArray(answer)) {
      const letters = answer
        .map((token) => formatChoiceToken(token, options))
        .filter(Boolean);
      return Array.from(new Set(letters)).sort().join("、");
    }
    return formatChoiceToken(answer, options);
  }
  if (type === "judge") {
    return formatJudgeToken(answer);
  }
  if (Array.isArray(answer)) {
    return answer
      .map((item) => (typeof item === "string" ? item.trim() : String(item ?? "").trim()))
      .filter(Boolean)
      .join("；");
  }
  if (typeof answer === "string") {
    return answer.trim();
  }
  if (answer === null || answer === undefined) {
    return "";
  }
  return String(answer);
}

/** True only when the question carries non-empty analysis text. */
export function hasQuestionAnalysis(question: Pick<PracticeReviewQuestion, "analysis">): boolean {
  return typeof question.analysis === "string" && question.analysis.trim().length > 0;
}

export function reviewSourceLabel(source: PracticeReviewSource): string {
  return source === "wrong" ? "错题本" : "收藏题";
}

export function reviewExportModeLabel(mode: ReviewExportMode, includeAnswerSheet = false): string {
  if (mode === "with_answers") return "含答案与解析复习版";
  return includeAnswerSheet ? "仅题目自测卷版（文末附参考答案）" : "仅题目自测卷版";
}

export function formatExportDate(date: Date = new Date()): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

function sanitizeFilenameSegment(raw: string): string {
  const cleaned = raw
    .trim()
    .replace(/[\\/:*?"<>|]/g, "-")
    .replace(/\s+/g, "-")
    .replace(/-+/g, "-")
    .replace(/^-|-$/g, "");
  return cleaned.slice(0, 48) || "全部题库";
}

/**
 * Generates a student-friendly `.docx` filename, e.g.
 * `HENU-Kit-错题本-全部题库-2026-12-23.docx`.
 */
export function buildExportFilename(params: {
  source: PracticeReviewSource;
  bankName?: string;
  date?: Date;
  extension?: "docx" | "pdf";
}): string {
  const sourceLabel = reviewSourceLabel(params.source);
  const scopeLabel = sanitizeFilenameSegment(params.bankName?.trim() || "全部题库");
  const dateLabel = formatExportDate(params.date ?? new Date());
  const ext = params.extension ?? "docx";
  return `HENU-Kit-${sourceLabel}-${scopeLabel}-${dateLabel}.${ext}`;
}

export function buildExportDocument(
  items: PracticeReviewQuestion[],
  options: ReviewExportOptions
): ReviewExportDocument {
  const sourceLabel = reviewSourceLabel(options.source);
  const scopeLabel = options.bankName?.trim() || "全部题库";
  const includeAnswerSheet = options.mode === "questions_only" && Boolean(options.includeAnswerSheet);
  const totalAvailable = options.totalAvailable ?? items.length;
  return {
    source: options.source,
    title: `HENU Kit ${sourceLabel}导出`,
    sourceLabel,
    scopeLabel,
    mode: options.mode,
    modeLabel: reviewExportModeLabel(options.mode, includeAnswerSheet),
    includeAnswerSheet,
    exportedDate: formatExportDate(options.exportedAt ?? new Date()),
    totalCount: items.length,
    totalAvailable,
    truncated: totalAvailable > items.length,
    items,
  };
}
