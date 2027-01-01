export const DEFAULT_SITE_ORIGIN = "https://henukit.cn";

export type ExamScopeInviteSummary = {
  total: number;
  verified: number;
  pendingReview: number;
  inferred?: number;
  collecting: number;
  scheduleTotal?: number;
  origin?: string;
};

export type CourseInviteParams = {
  courseName: string;
  collegeName: string;
  slug: string;
  status: "verified" | "pending_review" | "inferred" | "collecting";
  origin?: string;
};

export type LibraryInviteParams = {
  materialCount?: number | null;
  subjectCount?: number | null;
  origin?: string;
};

function normalizeOrigin(raw?: string): string {
  const candidate = (raw ?? "").trim().replace(/\/+$/, "");
  if (candidate.startsWith("https://") || candidate.startsWith("http://")) {
    return candidate;
  }
  return DEFAULT_SITE_ORIGIN;
}

export function buildExamScopeUrl(origin?: string): string {
  return `${normalizeOrigin(origin)}/exam-scope`;
}

export function buildCourseDirectUrl(
  slug: string,
  mode: "course" | "submit",
  origin?: string
): string {
  const base = buildExamScopeUrl(origin);
  return `${base}?${mode}=${encodeURIComponent(slug.trim())}`;
}

export function buildLibrarySubmitUrl(origin?: string): string {
  return `${normalizeOrigin(origin)}/library?submit=1`;
}

export function buildExamScopeInviteText(params: ExamScopeInviteSummary): string {
  const schedulePart =
    typeof params.scheduleTotal === "number" && params.scheduleTotal > 0
      ? `与 ${params.scheduleTotal} 场公共考期`
      : "";
  const inferredPart =
    typeof params.inferred === "number" && params.inferred > 0
      ? `、往年推断 ${params.inferred}`
      : "";
  const url = buildExamScopeUrl(params.origin);
  return [
    `HENU Kit 期末范围墙已收录 ${params.total} 门课程（已核实 ${params.verified}、待复核 ${params.pendingReview}${inferredPart}、待补充 ${params.collecting}）${schedulePart}。`,
    "如果你有本班已确认的题型分值、截止章节或不考项，欢迎花 1 分钟补充或纠错（请勿包含个人隐私与联系方式）：",
    url,
  ].join("\n");
}

export function buildCourseInviteText(params: CourseInviteParams): string {
  const actionLabel =
    params.status === "verified"
      ? "核对或补充题型、章节与教学班差异"
      : params.status === "inferred"
        ? "用本学期任课教师通知替代或校对往年真题推断"
        : "补充本学期题型分值、截止章节或不考项";
  const url = buildCourseDirectUrl(params.slug, "submit", params.origin);
  return [
    `【${params.collegeName} · ${params.courseName}】正在征集期末范围。`,
    `有课堂说明的同学欢迎点开直达表单${actionLabel}（审核后上墙，请勿留个人联系方式）：`,
    url,
  ].join("\n");
}

export function buildLibraryInviteText(params: LibraryInviteParams): string {
  const url = buildLibrarySubmitUrl(params.origin);
  const hasCounts =
    typeof params.materialCount === "number" && params.materialCount > 0;
  const subjectPart =
    typeof params.subjectCount === "number" && params.subjectCount > 0
      ? `，覆盖 ${params.subjectCount} 个科目`
      : "";
  const lead = hasCounts
    ? `HENU Kit 资料库已收录 ${params.materialCount} 份公开免费学习资料${subjectPart}。`
    : "HENU Kit 资料库汇总公开免费学习资料，真题、笔记与课件都能直接查阅下载。";
  return [
    lead,
    "如果你手头有往年题、复习讲义或整理好的课程笔记，欢迎投递共建（需校园邮箱登录，审核上架后署名致谢）：",
    url,
  ].join("\n");
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // 权限受限或非安全上下文时走 textarea 降级复制
    }
  }
  if (typeof document === "undefined") return false;
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.left = "-9999px";
  textarea.style.opacity = "0";
  document.body.appendChild(textarea);
  textarea.select();
  let ok = false;
  try {
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  } finally {
    document.body.removeChild(textarea);
  }
  return ok;
}
