import type {
  ExtensionWriteResult,
  LibraryContributionSeasonStatus,
  LibraryMaterialType,
  LibrarySubmissionLicenseStatus,
  LibrarySubmissionReviewStatus,
  LibrarySubmissionSourceType,
  LibrarySubmissionStatus,
} from "@/lib/console-extensions";
import { workspaceWriteFeedback } from "@/lib/console-extensions";

export const SUBMISSION_STATUS_META: Record<
  LibrarySubmissionStatus,
  { label: string; color: string }
> = {
  uploading: { label: "上传中", color: "default" },
  pending_review: { label: "待审核", color: "gold" },
  pr_creating: { label: "PR 创建中", color: "processing" },
  pr_open: { label: "待合并 PR", color: "blue" },
  published: { label: "已上架", color: "success" },
  rejected: { label: "已驳回", color: "error" },
  withdrawn: { label: "已撤回", color: "default" },
  pr_failed: { label: "PR 失败", color: "error" },
};

export const SUBMISSION_STATUS_OPTIONS: Array<{
  label: string;
  value: "all" | LibrarySubmissionStatus;
}> = [
  { label: "全部", value: "all" },
  { label: "待审核 (pending_review)", value: "pending_review" },
  { label: "PR 创建中 (pr_creating)", value: "pr_creating" },
  { label: "待合并 PR (pr_open)", value: "pr_open" },
  { label: "已上架 (published)", value: "published" },
  { label: "已驳回 (rejected)", value: "rejected" },
  { label: "PR 失败 (pr_failed)", value: "pr_failed" },
  { label: "上传中 (uploading)", value: "uploading" },
  { label: "已撤回 (withdrawn)", value: "withdrawn" },
];

export const SUBMISSION_MATERIAL_TYPE_LABELS: Record<LibraryMaterialType, string> = {
  handout: "复习讲义",
  exam: "往年真题",
  slides: "课件",
  exercise: "题库练习",
  answer: "答案解析",
  note: "笔记总结",
  textbook: "电子版教材",
};

export const SUBMISSION_SOURCE_TYPE_LABELS: Record<LibrarySubmissionSourceType, string> = {
  "teacher-courseware": "教师公开课件 (teacher-courseware)",
  "teacher-handout": "教师讲义资料 (teacher-handout)",
  "course-group": "课程群共享资料 (course-group)",
  "student-recall": "学生回忆整理 (student-recall)",
  "community-note": "社区公开笔记 (community-note)",
  "personal-note": "个人整理笔记 (personal-note)",
  "doc-converted": "文档转换整理 (doc-converted)",
  other: "其他合法来源 (other)",
};

export const SUBMISSION_LICENSE_STATUS_LABELS: Record<LibrarySubmissionLicenseStatus, string> = {
  "learning-reference": "仅限学习参考 (learning-reference)",
  "public-review-only": "仅限公开复习浏览 (public-review-only)",
  "authorized-redistribution": "授权再分发 (authorized-redistribution)",
};

export const SUBMISSION_REVIEW_STATUS_LABELS: Record<LibrarySubmissionReviewStatus, string> = {
  "basic-reviewed": "基础复核 (basic-reviewed)",
  verified: "授权核验 (verified)",
};

export const SEASON_STATUS_META: Record<
  LibraryContributionSeasonStatus,
  { label: string; color: string }
> = {
  draft: { label: "草稿", color: "default" },
  active: { label: "进行中", color: "success" },
  ended: { label: "已结束", color: "blue" },
};

export const ALLOWED_SUBMISSION_EXTENSION_PATTERN =
  /\.([pP][dD][fF]|[pP][pP][tT][xX]?|[dD][oO][cC][xX]|[mM][dD]|[tT][xX][tT]|[zZ][iI][pP])$/;

export const SEASON_SLUG_PATTERN = /^[a-z0-9][a-z0-9-]{0,79}$/;

export function mapRecordOptions(labels: Record<string, string>) {
  return Object.entries(labels).map(([value, label]) => ({ value, label }));
}

export function normalizeSingleLineNote(value?: string | null): string {
  if (!value) return "";
  return value
    .replace(/[\r\n\t]+/g, " ")
    .replace(/[\x00-\x1f\x7f]/g, " ")
    .trim();
}

export function safeGithubPrUrl(raw?: string | null): string | null {
  if (!raw) return null;
  try {
    const parsed = new URL(raw);
    if (parsed.protocol === "https:" && parsed.hostname === "github.com") {
      return parsed.toString();
    }
  } catch {
    return null;
  }
  return null;
}

export function safeDownloadGrantUrl(raw?: string | null): string | null {
  if (!raw) return null;
  try {
    const parsed = new URL(raw);
    if (parsed.protocol === "https:" && parsed.hostname.length > 0) {
      return parsed.toString();
    }
  } catch {
    return null;
  }
  return null;
}

export function formatByteSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "—";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

export function toBeijingDateTimeInput(iso?: string | null): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "";
  const beijing = new Date(date.getTime() + 8 * 60 * 60 * 1000);
  return beijing.toISOString().slice(0, 16);
}

export function fromDateTimeInputToISO(raw?: string | null): string | undefined {
  const trimmed = (raw ?? "").trim();
  if (!trimmed) return undefined;
  const normalized =
    /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2})?$/.test(trimmed)
      ? `${trimmed.length === 16 ? `${trimmed}:00` : trimmed}+08:00`
      : trimmed;
  const date = new Date(normalized);
  if (Number.isNaN(date.getTime())) return undefined;
  return date.toISOString();
}

const KNOWN_ERROR_MESSAGES: Record<string, string> = {
  SUBMISSION_TEXTBOOK_EVIDENCE_REQUIRED:
    "电子版教材须将复核等级设为「授权核验 (verified)」、许可状态设为「授权再分发 (authorized-redistribution)」，并填写非空授权来源说明。",
  SUBMISSION_DUPLICATE_MATERIAL:
    "该文件哈希或目标资料已存在重复的有效投稿或已上架记录，无法通过。",
  SUBMISSION_VERSION_CONFLICT:
    "投稿记录版本已更新（乐观锁冲突），列表已自动刷新，请确认最新状态后再操作。",
  SUBMISSION_INVALID_STATE:
    "当前投稿状态不允许执行该操作，请刷新后核对最新状态。",
  SUBMISSION_PR_CREATION_IN_PROGRESS:
    "当前 PR 创建仍在进行中，请等待超时后再重试。",
  SUBMISSION_OBJECT_NOT_FOUND:
    "未找到暂存文件，请确认文件是否已上传完成或已被清理。",
  SUBMISSION_EXTENSION_NOT_ALLOWED:
    "目标文件名后缀不受支持，仅允许 pdf / pptx / ppt / docx / md / txt / zip。",
  CONTRIBUTION_SEASON_ACTIVE_CONFLICT:
    "同一时刻仅允许存在一个进行中的赛季，请先结束当前进行中的赛季。",
  CONTRIBUTION_SEASON_VERSION_CONFLICT:
    "赛季信息已被其他操作更新（版本冲突），列表已自动刷新，请核对后再保存。",
};

export function getLibraryExtensionErrorMessage<T>(
  result: Exclude<ExtensionWriteResult<T>, { state: "succeeded" }>,
): string {
  if (result.code && KNOWN_ERROR_MESSAGES[result.code]) {
    return KNOWN_ERROR_MESSAGES[result.code];
  }
  if (result.message) {
    return result.message;
  }
  return workspaceWriteFeedback[result.state];
}
