import {
  formatPortalError,
  PortalHttpError,
  PortalNetworkError,
  PortalUnauthorizedError,
} from "@/lib/api/client";
import type {
  LibrarySubmissionLicenseStatus,
  LibrarySubmissionSourceType,
  LibrarySubmissionStatus,
  MaterialAttribution,
} from "@/lib/api/types";
import { sameOriginPath } from "@/lib/navigation/same-origin-path";

/** Decimal 100 MB hard cap matching ADR-0061 & services/library. */
export const MAX_SUBMISSION_BYTES = 100_000_000;

export const ALLOWED_SUBMISSION_EXTENSIONS = [
  "pdf",
  "pptx",
  "ppt",
  "docx",
  "md",
  "txt",
  "zip",
] as const;

export const SUBMISSION_ACCEPT_ATTR = ".pdf,.pptx,.ppt,.docx,.md,.txt,.zip";

export const SUBMISSION_SOURCE_TYPE_OPTIONS: ReadonlyArray<{
  value: LibrarySubmissionSourceType;
  label: string;
}> = [
  { value: "personal-note", label: "个人整理笔记" },
  { value: "student-recall", label: "同学回忆整理" },
  { value: "community-note", label: "社区 / 学习小组整理" },
  { value: "course-group", label: "课程群公开资料" },
  { value: "teacher-courseware", label: "任课教师公开课件" },
  { value: "teacher-handout", label: "任课教师公开讲义" },
  { value: "doc-converted", label: "文档整理转换" },
  { value: "other", label: "其他合规公开来源" },
];

export const SUBMISSION_LICENSE_STATUS_OPTIONS: ReadonlyArray<{
  value: LibrarySubmissionLicenseStatus;
  label: string;
  hint: string;
}> = [
  {
    value: "learning-reference",
    label: "个人学习参考",
    hint: "适用于同学整理的笔记、讲义、题库、答案解析等学习资料。",
  },
  {
    value: "public-review-only",
    label: "仅限公开复习分享",
    hint: "适用于往年真题、课程复习资料等仅限同学学习交流的公开内容。",
  },
  {
    value: "authorized-redistribution",
    label: "已获公开再分发授权",
    hint: "电子版教材必须选择此项，并在来源说明中写明公开发布授权依据。",
  },
];

export const SUBMISSION_STATUS_META: Readonly<
  Record<LibrarySubmissionStatus, { label: string; tone: "neutral" | "accent" | "ink" }>
> = {
  uploading: { label: "上传中", tone: "neutral" },
  pending_review: { label: "待审核", tone: "accent" },
  pr_creating: { label: "正在生成收录请求", tone: "neutral" },
  pr_open: { label: "待合并上架", tone: "neutral" },
  published: { label: "已上架", tone: "ink" },
  rejected: { label: "已驳回", tone: "accent" },
  withdrawn: { label: "已撤回", tone: "neutral" },
  pr_failed: { label: "处理中需重试", tone: "accent" },
};

const RESERVED_SUBJECTS = new Set([
  ".git",
  ".github",
  "docs",
  "scripts",
  "skills",
  "tests",
  ".public-materials-export",
]);

const UNSAFE_PATH_CHARS = /[,:?*<>|"\\/]/;
const CONTROL_CHARS = /[\u0000-\u001f\u007f-\u009f]/;
const EXTENSION_PATTERN = /\.([pP][dD][fF]|[pP][pP][tT][xX]?|[dD][oO][cC][xX]|[mM][dD]|[tT][xX][tT]|[zZ][iI][pP])$/;

const CONTACT_PATTERNS = [
  /[A-Z0-9._%+-]+\s*@\s*[A-Z0-9.-]+\.[A-Z]{2,}/i,
  /(?:^|[^0-9])1[3-9][0-9]{9}(?:$|[^0-9])/,
  /qq\s*[:：]?\s*[1-9][0-9]{4,11}/i,
  /微信\s*[:：]?/,
  /(?:^|[^0-9])[0-9]{10,12}(?:$|[^0-9])/,
  /联系方式|联系邮箱|联系电话|手机号|二维码|学号/,
];

const textEncoder = new TextEncoder();

export function utf8ByteLength(value: string): number {
  return textEncoder.encode(value).length;
}

export function hasAllowedSubmissionExtension(filename: string): boolean {
  return EXTENSION_PATTERN.test(filename.trim());
}

export function isWithinSubmissionSizeLimit(size: number): boolean {
  return Number.isFinite(size) && size >= 1 && size <= MAX_SUBMISSION_BYTES;
}

export function suggestTitleFromFilename(filename: string): string {
  const trimmed = filename.trim();
  if (!trimmed) return "";
  const dotIndex = trimmed.lastIndexOf(".");
  if (dotIndex <= 0) return trimmed;
  return trimmed.slice(0, dotIndex).trim();
}

export function sanitizeSingleLineNote(value: string): string {
  return value.replace(/\r?\n+/g, " ").trim();
}

export function containsContactInfo(value: string): boolean {
  return CONTACT_PATTERNS.some((pattern) => pattern.test(value));
}

export function validateSubmissionSubject(raw: string): string | null {
  const value = raw.trim();
  if (!value) return "请填写或选择课程名称。";
  if (CONTROL_CHARS.test(value) || UNSAFE_PATH_CHARS.test(value) || value.startsWith(".") || value.includes("..")) {
    return "课程名称不能包含 / \\ : ? * < > | \" , .. 或换行字符，也不能以点号开头。";
  }
  if (RESERVED_SUBJECTS.has(value.toLowerCase())) {
    return "该课程名称为系统保留名称，请修改后再提交。";
  }
  if (utf8ByteLength(value) > 160) {
    return "课程名称过长（最多约 53 个汉字 / 160 字节），请精简后再提交。";
  }
  return null;
}

export function validateSubmissionTitle(raw: string): string | null {
  const value = raw.trim();
  if (!value) return "请填写资料标题。";
  if (CONTROL_CHARS.test(value)) {
    return "资料标题不能包含换行或特殊空白字符。";
  }
  if (utf8ByteLength(value) > 255) {
    return "资料标题过长，请精简后再提交。";
  }
  const stripped = suggestTitleFromFilename(value) || value;
  if (utf8ByteLength(stripped) > 200) {
    return "资料标题过长（最多约 66 个汉字 / 200 字节），请精简后再提交。";
  }
  return null;
}

export function hasNonEmptyAttribution(attribution?: MaterialAttribution | null): boolean {
  if (!attribution) return false;
  const hasAuthors = Array.isArray(attribution.authors) && attribution.authors.some((v) => v.trim().length > 0);
  const hasCollectors = Array.isArray(attribution.collectors) && attribution.collectors.some((v) => v.trim().length > 0);
  return hasAuthors || hasCollectors;
}

/** Validates a notification action_href as a safe same-origin relative path. */
export function safeNotificationActionHref(href?: string | null): string | null {
  if (!href) return null;
  if (CONTROL_CHARS.test(href)) return null;
  if (!/^\/(?!\/)/.test(href)) return null;
  return sameOriginPath(href, "https://henukit.cn");
}

export function formatFileSize(bytes: number): string {
  if (bytes >= 1_000_000) return `${(bytes / 1_000_000).toFixed(2)} MB`;
  if (bytes >= 1_000) return `${(bytes / 1_000).toFixed(1)} KB`;
  return `${bytes} B`;
}

/**
 * Formats Library submission & leaderboard errors into clear, actionable Chinese
 * copy while honoring canonical SUBMISSION_* codes and Retry-After headers.
 */
export function formatSubmissionError(err: unknown): string {
  if (err instanceof PortalUnauthorizedError) {
    return "需要先使用 @henu.edu.cn 校园邮箱登录，才能继续投稿。";
  }
  if (err instanceof PortalNetworkError) {
    return "网络连接异常，请检查网络后重试。";
  }
  if (err instanceof PortalHttpError) {
    const code = err.errorCode;
    const msg = err.serverMessage?.trim();
    if (code === "SUBMISSION_RATE_LIMITED" || err.status === 429) {
      const retrySeconds = err.retryAfter ? Number.parseInt(err.retryAfter, 10) : Number.NaN;
      if (Number.isFinite(retrySeconds) && retrySeconds > 0) {
        return `提交过于频繁，请约 ${retrySeconds} 秒后再试。`;
      }
      return msg && /[\u4e00-\u9fff]/.test(msg) ? msg : "提交过于频繁，请稍后再试。";
    }
    const fallbackByCode: Record<string, string> = {
      SUBMISSION_FILE_TOO_LARGE: "单个投稿文件大小须在 1 字节至 100 MB（100,000,000 字节）之间，请压缩或拆分后重试。",
      SUBMISSION_EXTENSION_NOT_ALLOWED: "仅支持 pdf、pptx、ppt、docx、md、txt、zip 格式文件。",
      SUBMISSION_ATTRIBUTION_INVALID: "署名方式或公开署名无效，实名署名须为 1–64 字且不得包含邮箱、手机号、QQ、微信号或学号。",
      SUBMISSION_DUPLICATE_MATERIAL: "资料库或审核队列中已存在相同文件，无需重复投稿。",
      SUBMISSION_DIGEST_MISMATCH: "上传文件校验不一致，请重新选择文件并上传。",
      SUBMISSION_OBJECT_NOT_FOUND: "未检测到已上传的文件，请重新上传后再提交审核。",
      SUBMISSION_VERSION_CONFLICT: "投稿状态已更新，请刷新「我的投稿」后重试。",
      SUBMISSION_INVALID_STATE: "当前投稿状态不支持该操作，请刷新后查看最新状态。",
      SUBMISSION_NOT_FOUND: "未找到对应的投稿记录，请刷新后重试。",
      REQUEST_TOO_LARGE: "表单内容过大，请精简文字说明后重试。",
    };
    if (code && code in fallbackByCode) {
      if (msg && /[\u4e00-\u9fff]/.test(msg)) return msg;
      return fallbackByCode[code];
    }
    if (code === "INVALID_REQUEST" && msg && /[\u4e00-\u9fff]/.test(msg)) {
      return msg;
    }
  }
  if (err instanceof Error && /[\u4e00-\u9fff]/.test(err.message)) {
    return err.message;
  }
  return formatPortalError(err);
}

/** Computes lowercase hex SHA-256 of a Blob/File using Web Crypto. */
export async function computeFileSha256Hex(file: Blob): Promise<string> {
  if (typeof crypto === "undefined" || !crypto.subtle) {
    throw new Error("当前浏览器环境不支持本地文件校验，请更换现代浏览器或在 HTTPS 页面重试。");
  }
  const buffer = await file.arrayBuffer();
  const digest = await crypto.subtle.digest("SHA-256", buffer);
  const bytes = new Uint8Array(digest);
  let hex = "";
  for (let i = 0; i < bytes.length; i += 1) {
    hex += bytes[i].toString(16).padStart(2, "0");
  }
  return hex;
}

export interface DirectUploadParams {
  url: string;
  method?: "PUT";
  headers?: Record<string, string>;
  file: Blob;
  onProgress?: (percent: number) => void;
  signal?: AbortSignal;
}

/**
 * Direct browser-to-OSS PUT upload using XMLHttpRequest for live upload progress.
 * Never logs or persists the short-lived presigned upload URL.
 */
function normalizeUploadHeaders(headers: Record<string, string>): Array<[string, string]> {
  const deduped = new Map<string, [string, string]>();
  for (const [rawKey, rawValue] of Object.entries(headers)) {
    const key = rawKey.trim();
    if (!key || rawValue === undefined) continue;
    const value = String(rawValue);
    if (value.trim() === "") continue;
    const lowerKey = key.toLowerCase();
    const existing = deduped.get(lowerKey);
    deduped.set(lowerKey, [existing ? existing[0] : key, value]);
  }
  return Array.from(deduped.values());
}

export function uploadFileToPresignedUrl({
  url,
  method = "PUT",
  headers,
  file,
  onProgress,
  signal,
}: DirectUploadParams): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open(method, url, true);
    if (headers) {
      for (const [key, value] of normalizeUploadHeaders(headers)) {
        xhr.setRequestHeader(key, value);
      }
    }
    const handleAbort = () => {
      xhr.abort();
      reject(new Error("上传已取消。"));
    };
    if (signal) {
      if (signal.aborted) {
        reject(new Error("上传已取消。"));
        return;
      }
      signal.addEventListener("abort", handleAbort, { once: true });
    }
    const cleanup = () => {
      if (signal) signal.removeEventListener("abort", handleAbort);
    };
    xhr.upload.onprogress = (event) => {
      if (!onProgress) return;
      if (event.lengthComputable && event.total > 0) {
        const pct = Math.min(100, Math.max(0, Math.round((event.loaded / event.total) * 100)));
        onProgress(pct);
      }
    };
    xhr.onload = () => {
      cleanup();
      if (xhr.status >= 200 && xhr.status < 300) {
        onProgress?.(100);
        resolve();
        return;
      }
      reject(new Error("文件直传失败，请检查网络或重新申请上传。"));
    };
    xhr.onerror = () => {
      cleanup();
      reject(new Error("文件直传中断，请检查网络连接后重试。"));
    };
    xhr.ontimeout = () => {
      cleanup();
      reject(new Error("文件直传超时，请检查网络环境后重试。"));
    };
    xhr.send(file);
  });
}
