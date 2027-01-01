import type { PortalPracticeBlankResult, PortalPracticeQuestion } from "@/lib/api/types";

const MAX_BLANK_COUNT = 50;
const BLANK_MARKER_REGEX = /[\[【]填空\s*(\d+)[\]】]/g;

// Legacy bank stems often append a manual-semicolon instruction that becomes
// misleading once independent per-blank inputs are active.
const LEGACY_SEPARATOR_HINT_LINE =
  /^\s*(?:注[：:]\s*)?(?:请)?(?:按空格(?:编号)?顺序作答[，,、]?\s*)?(?:各(?:空)?答案之间)?(?:请)?用(?:英文)?分号\s*[（(]\s*[;；]\s*[）)]\s*分隔[。.]?\s*$/;

const LEGACY_SEPARATOR_HINT_SUFFIX =
  /(?:\s*[\n\r]+\s*|\s+)(?:注[：:]\s*)?(?:请)?(?:按空格(?:编号)?顺序作答[，,、]?\s*)?(?:各(?:空)?答案之间)?(?:请)?用(?:英文)?分号\s*[（(]\s*[;；]\s*[）)]\s*分隔[。.]?\s*$/;

/** Resolves the number of input slots for a blank question. */
export function resolveBlankCount(
  question: Pick<PortalPracticeQuestion, "type" | "content" | "blank_count">
): number {
  if (question.type !== "blank") return 0;
  if (
    typeof question.blank_count === "number" &&
    Number.isInteger(question.blank_count) &&
    question.blank_count >= 1
  ) {
    return Math.min(question.blank_count, MAX_BLANK_COUNT);
  }
  let highest = 0;
  for (const match of question.content.matchAll(BLANK_MARKER_REGEX)) {
    const n = Number.parseInt(match[1], 10);
    if (Number.isInteger(n) && n >= 1 && n <= MAX_BLANK_COUNT && n > highest) {
      highest = n;
    }
  }
  return highest >= 1 ? highest : 1;
}

/**
 * Removes legacy "separate answers with English semicolons (;)" boilerplate
 * when the UI renders dedicated multi-blank inputs.
 */
export function stripLegacyBlankSeparatorHint(content: string, blankCount: number): string {
  if (blankCount < 2 || !content) return content;
  const lines = content.split(/\r?\n/);
  let inFence = false;
  const kept: string[] = [];
  for (const line of lines) {
    if (/^\s*```/.test(line)) {
      inFence = !inFence;
      kept.push(line);
      continue;
    }
    if (!inFence && LEGACY_SEPARATOR_HINT_LINE.test(line)) {
      continue;
    }
    kept.push(line);
  }
  let cleaned = kept.join("\n").replace(/\n{3,}/g, "\n\n").trimEnd();
  if (!cleaned.endsWith("```")) {
    cleaned = cleaned.replace(LEGACY_SEPARATOR_HINT_SUFFIX, "").trimEnd();
  }
  return cleaned;
}

/** Normalizes any draft value into a fixed-length string array for multi-blank inputs. */
export function normalizeBlankDraft(value: unknown, blankCount: number): string[] {
  const count = Math.max(1, blankCount);
  if (Array.isArray(value)) {
    return Array.from({ length: count }, (_, index) =>
      typeof value[index] === "string" ? value[index] : ""
    );
  }
  if (typeof value === "string") {
    if (count === 1) return [value];
    const next = Array.from({ length: count }, () => "");
    next[0] = value;
    return next;
  }
  return Array.from({ length: count }, () => "");
}

/** True when the learner has typed at least one non-empty blank slot. */
export function hasBlankAnswer(value: unknown, blankCount: number): boolean {
  if (blankCount <= 1) {
    if (typeof value === "string") return value.trim().length > 0;
    if (Array.isArray(value) && typeof value[0] === "string") return value[0].trim().length > 0;
    return false;
  }
  return normalizeBlankDraft(value, blankCount).some((item) => item.trim().length > 0);
}

/**
 * Parses pasted text into multiple blank segments when the clipboard contains
 * semicolons (`;` / `；`) or newlines. Returns null for single-segment pastes
 * so native input insertion continues uninterrupted.
 */
export function splitPastedBlankText(text: string): string[] | null {
  if (!text) return null;
  const normalized = text.replace(/\r\n?/g, "\n");
  if (/[;；]/.test(normalized)) {
    const parts = normalized.split(/[;；]/).map((part) => part.trim());
    if (parts.length >= 2 && parts[parts.length - 1] === "") {
      parts.pop();
    }
    return parts.length >= 2 ? parts : null;
  }
  if (normalized.includes("\n")) {
    const lines = normalized.split("\n").map((line) => line.trim());
    while (lines.length > 0 && lines[0] === "") lines.shift();
    while (lines.length > 0 && lines[lines.length - 1] === "") lines.pop();
    return lines.length >= 2 ? lines : null;
  }
  return null;
}

/** Applies multi-segment paste values sequentially starting at `startIndex`. */
export function applyPastedBlanks(
  current: string[],
  startIndex: number,
  segments: string[]
): { next: string[]; focusIndex: number } {
  const next = [...current];
  const clampedStart = Math.max(0, Math.min(startIndex, next.length - 1));
  let lastFilled = clampedStart;
  for (let offset = 0; offset < segments.length; offset += 1) {
    const target = clampedStart + offset;
    if (target >= next.length) break;
    next[target] = segments[offset];
    lastFilled = target;
  }
  const nextEmpty = next.findIndex((item, idx) => idx > lastFilled && item.trim() === "");
  return {
    next,
    focusIndex: nextEmpty !== -1 ? nextEmpty : lastFilled,
  };
}

/**
 * Returns the next blank index to focus when pressing Enter, or null when the
 * cursor is on the last blank (indicating the learner wants to submit).
 */
export function nextBlankFocusIndex(values: string[], currentIndex: number): number | null {
  if (currentIndex >= values.length - 1) return null;
  for (let i = currentIndex + 1; i < values.length; i += 1) {
    if ((values[i] ?? "").trim() === "") return i;
  }
  return currentIndex + 1;
}

/**
 * Formats expected answers cleanly when blank_results is absent (e.g. older
 * server payloads) or when showing alternative accepted forms in explanations.
 */
export function formatBlankExpectedSummary(expected: unknown): string {
  if (typeof expected === "string") return expected;
  if (Array.isArray(expected)) {
    const items = expected.filter((item): item is string => typeof item === "string" && item.trim().length > 0);
    if (items.length > 0) return items.join(" / ");
  }
  try {
    return JSON.stringify(expected);
  } catch {
    return "暂时无法显示";
  }
}

/**
 * Returns per-blank breakdown items if the server provided `blank_results`.
 * Never fabricates per-blank correctness client-side when the server omitted it.
 */
export function resolveBlankResults(
  blankResults: PortalPracticeBlankResult[] | undefined
): PortalPracticeBlankResult[] | null {
  if (!Array.isArray(blankResults) || blankResults.length === 0) return null;
  return blankResults;
}
