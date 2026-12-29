import type {
  PracticeFeedbackBoardRecentItem,
  PracticeFeedbackCategory,
} from "@/lib/api/types";
import { FEEDBACK_CATEGORY_LABELS } from "./feedback-presets";

export const FEEDBACK_BOARD_FALLBACK_SUMMARY = "已核验并处理";
export const FEEDBACK_BOARD_FALLBACK_CHAPTER = "综合章节";
const MAX_SUMMARY_CHARS = 72;
const MAX_CHAPTER_CHARS = 64;

const URL_PATTERN =
  /(https?:\/\/|ftp:\/\/|www\.|\b[a-z0-9-]+\.(com|cn|net|org|io|me|top|xyz|vip|cc|tv|gg|edu)\b|t\.me\/|b23\.tv\/)/i;
const EMAIL_PATTERN = /[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}/i;
const LONG_DIGITS_PATTERN = /\d{7,}/;
const SQLI_PATTERN =
  /('\s*or\s*'|"\s*or\s*"|\bor\s+1\s*=\s*1\b|\bunion\s+select\b|\bdrop\s+table\b|\bdelete\s+from\b|\binsert\s+into\b|\bselect\s+.+\s+from\b|information_schema|sleep\s*\(|benchmark\s*\(|--|\/\*|\*\/|;\s*drop\b)/i;
const JS_PROBE_PATTERN =
  /(javascript:|vbscript:|data:text|onerror\s*=|onload\s*=|onclick\s*=|eval\s*\(|alert\s*\(|document\.cookie|window\.location)/i;
const NOISE_PATTERN =
  /^(test|testing|demo|asdf|qwer|aaa+|111+|测试|测试一下|试试|路过|打卡|无|暂无|none|null|n\/a|ok|好的?)$/i;

const BLOCKED_KEYWORDS = [
  "qq",
  "微信",
  "wechat",
  "微信号",
  "手机号",
  "电话号",
  "联系我",
  "私聊",
  "加群",
  "群号",
  "q群",
  "v信",
  "wx",
  "vx",
  "代做",
  "代考",
  "代写",
  "刷课",
  "兼职",
  "扫码",
  "闲鱼",
  "淘宝",
  "拼多多",
  "telegram",
  "tg群",
  "公众号",
  "引流",
  "广告",
] as const;

function hasUnsafeControlChars(value: string): boolean {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code === 9 || code === 10 || code === 13) continue;
    if (code < 32 || code === 127) return true;
  }
  return false;
}

function hasTemplateOrMarkup(value: string): boolean {
  return (
    value.includes("<") ||
    value.includes(">") ||
    value.includes("{{") ||
    value.includes("}}") ||
    value.includes("${") ||
    value.includes("<%") ||
    value.includes("%>")
  );
}

function truncateChars(value: string, maxChars: number): string {
  const chars = [...value];
  if (chars.length <= maxChars) return value;
  return `${chars.slice(0, maxChars - 1).join("").trimEnd()}…`;
}

/**
 * Defense-in-depth client-side sanitizer for public feedback summaries.
 * Backend already sanitizes and React escapes all text, but this guarantees
 * any unsafe markup, SQL/template injection, URL, or contact string is never
 * displayed verbatim even under tampered/mocked payloads.
 */
export function sanitizePublicFeedbackSummary(raw: string | undefined | null): string {
  if (!raw || hasUnsafeControlChars(raw)) {
    return FEEDBACK_BOARD_FALLBACK_SUMMARY;
  }
  const normalized = raw.replace(/\s+/g, " ").trim();
  const chars = [...normalized];
  if (chars.length < 2) {
    return FEEDBACK_BOARD_FALLBACK_SUMMARY;
  }
  if (hasTemplateOrMarkup(normalized)) {
    return FEEDBACK_BOARD_FALLBACK_SUMMARY;
  }
  if (
    URL_PATTERN.test(normalized) ||
    EMAIL_PATTERN.test(normalized) ||
    LONG_DIGITS_PATTERN.test(normalized) ||
    SQLI_PATTERN.test(normalized) ||
    JS_PROBE_PATTERN.test(normalized) ||
    NOISE_PATTERN.test(normalized)
  ) {
    return FEEDBACK_BOARD_FALLBACK_SUMMARY;
  }
  const lower = normalized.toLowerCase();
  if (BLOCKED_KEYWORDS.some((keyword) => lower.includes(keyword))) {
    return FEEDBACK_BOARD_FALLBACK_SUMMARY;
  }
  if (!/[\p{L}\p{Script=Han}]/u.test(normalized)) {
    return FEEDBACK_BOARD_FALLBACK_SUMMARY;
  }
  return truncateChars(normalized, MAX_SUMMARY_CHARS);
}

export function sanitizePublicChapterName(raw: string | undefined | null): string {
  if (!raw || hasUnsafeControlChars(raw)) {
    return FEEDBACK_BOARD_FALLBACK_CHAPTER;
  }
  const normalized = raw.replace(/\s+/g, " ").trim();
  if (!normalized || hasTemplateOrMarkup(normalized)) {
    return FEEDBACK_BOARD_FALLBACK_CHAPTER;
  }
  return truncateChars(normalized, MAX_CHAPTER_CHARS);
}

export function filterSafeRecentResolved(
  items: readonly PracticeFeedbackBoardRecentItem[] | undefined | null
): PracticeFeedbackBoardRecentItem[] {
  if (!Array.isArray(items)) return [];
  return items
    .filter((item) => item && item.status === "resolved")
    .map((item) => ({
      ...item,
      chapter_name: sanitizePublicChapterName(item.chapter_name),
      category_label: resolveFeedbackCategoryLabel(item.category, item.category_label),
      summary: sanitizePublicFeedbackSummary(item.summary),
    }));
}

export function resolveFeedbackCategoryLabel(
  category: string,
  fallbackLabel?: string
): string {
  if (category in FEEDBACK_CATEGORY_LABELS) {
    return FEEDBACK_CATEGORY_LABELS[category as PracticeFeedbackCategory];
  }
  const trimmed = fallbackLabel?.trim();
  return trimmed && !hasTemplateOrMarkup(trimmed) ? trimmed : "其他 / 内容过时";
}

export function resolveProgressPercent(resolved: number, total: number): number {
  if (total <= 0) return 0;
  const pct = Math.round((resolved / total) * 100);
  return Math.max(0, Math.min(100, pct));
}

/** Deterministic UTC+8 wall-clock display for Chinese campus readers. */
export function formatFeedbackBoardTimestamp(iso: string | undefined | null): string {
  if (!iso) return "—";
  const parsed = new Date(iso);
  if (Number.isNaN(parsed.getTime())) return "—";
  // Shift to Asia/Shanghai (UTC+8) deterministically without locale variance.
  const shifted = new Date(parsed.getTime() + 8 * 60 * 60 * 1000);
  const month = String(shifted.getUTCMonth() + 1).padStart(2, "0");
  const day = String(shifted.getUTCDate()).padStart(2, "0");
  const hour = String(shifted.getUTCHours()).padStart(2, "0");
  const minute = String(shifted.getUTCMinutes()).padStart(2, "0");
  return `${month}-${day} ${hour}:${minute}`;
}

export function formatFeedbackBoardDate(iso: string | undefined | null): string {
  if (!iso) return "—";
  const parsed = new Date(iso);
  if (Number.isNaN(parsed.getTime())) return "—";
  const shifted = new Date(parsed.getTime() + 8 * 60 * 60 * 1000);
  const year = shifted.getUTCFullYear();
  const month = String(shifted.getUTCMonth() + 1).padStart(2, "0");
  const day = String(shifted.getUTCDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}
