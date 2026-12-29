export type SubmissionSourceType =
  | "teacher_lecture"
  | "class_announcement"
  | "syllabus_slides"
  | "peer_cross_check";

export type ExamScopeSubmissionForm = {
  termLabel: string;
  collegeName: string;
  courseName: string;
  questionPattern: string;
  scopeDetail: string;
  sourceType: SubmissionSourceType;
  contributorHandle: string;
};

export type SubmissionFieldKey = keyof ExamScopeSubmissionForm;

export type SubmissionValidationResult = {
  valid: boolean;
  errors: Partial<Record<SubmissionFieldKey, string>>;
};

export const SUBMISSION_SOURCE_OPTIONS: ReadonlyArray<{
  readonly value: SubmissionSourceType;
  readonly label: string;
}> = [
  { value: "teacher_lecture", label: "任课教师课堂说明" },
  { value: "class_announcement", label: "课程通知或课件整理" },
  { value: "syllabus_slides", label: "教学大纲与复习提纲" },
  { value: "peer_cross_check", label: "同课同学交叉核对" },
] as const;

export const SUBMISSION_TERM_SUGGESTIONS = ["2026 冬", "2027 春"] as const;

export const SUBMISSION_COLLEGE_SUGGESTIONS = [
  "软件学院",
  "公共基础课",
  "计算机与信息工程学院",
  "人工智能学院",
  "数学与统计学院",
  "其他学院",
] as const;

const PHONE_PATTERN = /(?<!\d)1[3-9]\d{9}(?!\d)/;
const EMAIL_PATTERN = /[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}/i;
const QQ_GROUP_PATTERN = /(?:QQ\s*群?|扣扣\s*群?|群号)\s*[:：#]?\s*\d{5,12}/i;
const WECHAT_PATTERN = /(?:微信|wxid|wechat|v信|vx|wx)\s*(?:号|id)?\s*[:：#_ -]?\s*[a-zA-Z0-9][a-zA-Z0-9_-]{5,19}/i;
const ID_CARD_PATTERN = /(?<!\d)[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx](?![\dXx])/;
const STUDENT_ID_PATTERN = /(?<!\d)\d{10}(?!\d)/;

export function createInitialSubmissionForm(
  preset?: Partial<Pick<ExamScopeSubmissionForm, "termLabel" | "collegeName" | "courseName">>
): ExamScopeSubmissionForm {
  return {
    termLabel: preset?.termLabel || "2026 冬",
    collegeName: preset?.collegeName || "软件学院",
    courseName: preset?.courseName || "",
    questionPattern: "",
    scopeDetail: "",
    sourceType: "teacher_lecture",
    contributorHandle: "",
  };
}

/**
 * 识别常见隐私与敏感联系方式，防止学生误将老师手机、邮箱或私人 QQ 群号带入公开草稿。
 */
export function detectSensitiveInfo(text: string): string[] {
  const hits: string[] = [];
  if (PHONE_PATTERN.test(text)) hits.push("手机号");
  if (EMAIL_PATTERN.test(text)) hits.push("邮箱");
  if (QQ_GROUP_PATTERN.test(text)) hits.push("QQ 群号");
  if (WECHAT_PATTERN.test(text)) hits.push("微信号");
  if (ID_CARD_PATTERN.test(text)) hits.push("身份证号");
  if (STUDENT_ID_PATTERN.test(text)) hits.push("10 位学号");
  return hits;
}

function sensitiveErrorMessage(fieldLabel: string, hits: string[]): string {
  return `${fieldLabel}包含疑似${hits.join("、")}，请移除个人隐私、联系方式或学号后再提交。`;
}

export function validateSubmissionForm(
  form: ExamScopeSubmissionForm
): SubmissionValidationResult {
  const errors: Partial<Record<SubmissionFieldKey, string>> = {};

  const term = form.termLabel.trim();
  const college = form.collegeName.trim();
  const course = form.courseName.trim();
  const pattern = form.questionPattern.trim();
  const detail = form.scopeDetail.trim();
  const handle = form.contributorHandle.trim();

  if (!term) {
    errors.termLabel = "请选择或填写学期。";
  }

  if (!college) {
    errors.collegeName = "请选择或填写学院或课程归属。";
  } else {
    const hits = detectSensitiveInfo(college);
    if (hits.length > 0) errors.collegeName = sensitiveErrorMessage("学院名称", hits);
  }

  if (course.length < 2 || course.length > 40) {
    errors.courseName = "请填写 2–40 字的课程名称。";
  } else {
    const hits = detectSensitiveInfo(course);
    if (hits.length > 0) errors.courseName = sensitiveErrorMessage("课程名称", hits);
  }

  if (pattern.length > 0) {
    if (pattern.length > 300) {
      errors.questionPattern = "题型与分值说明请控制在 300 字以内。";
    } else {
      const hits = detectSensitiveInfo(pattern);
      if (hits.length > 0) {
        errors.questionPattern = sensitiveErrorMessage("题型与分值说明", hits);
      }
    }
  }

  if (detail.length < 10) {
    errors.scopeDetail = "请至少填写 10 字复习范围、重点章节或不考提示。";
  } else if (detail.length > 1200) {
    errors.scopeDetail = "复习范围正文请控制在 1200 字以内。";
  } else {
    const hits = detectSensitiveInfo(detail);
    if (hits.length > 0) errors.scopeDetail = sensitiveErrorMessage("复习范围正文", hits);
  }

  if (handle.length > 24) {
    errors.contributorHandle = "公开署名请控制在 24 字以内。";
  } else if (handle.length > 0) {
    const hits = detectSensitiveInfo(handle);
    if (hits.length > 0) errors.contributorHandle = sensitiveErrorMessage("公开署名", hits);
  }

  return {
    valid: Object.keys(errors).length === 0,
    errors,
  };
}

export function getSourceTypeLabel(sourceType: SubmissionSourceType): string {
  return (
    SUBMISSION_SOURCE_OPTIONS.find((item) => item.value === sourceType)?.label ??
    "课堂说明整理"
  );
}

export function termLabelToId(termLabel: string): string {
  const trimmed = termLabel.trim();
  if (trimmed === "2026 冬") return "2026-winter";
  if (trimmed === "2027 春") return "2027-spring";
  return trimmed;
}

export const EXAM_SCOPE_MCP_ENDPOINT = "https://henukit.cn/mcp/library";

export type ExamScopeAgentPromptInput = {
  term?: string;
  termLabel?: string;
  collegeName?: string;
  courseName?: string;
  targetSlug?: string;
};

/**
 * 生成给 AI Agent 的精准 MCP 代填提示词。
 * 严格指向真实可写端点 https://henukit.cn/mcp/library（/mcp/public 为只读），
 * 且不虚构任何不存在的文件上传工具。
 */
export function buildExamScopeAgentPrompt(
  input: ExamScopeAgentPromptInput = {}
): string {
  const term =
    input.term?.trim() || termLabelToId(input.termLabel?.trim() || "2026 冬");
  const college = input.collegeName?.trim() || "";
  const courseName = input.courseName?.trim() || "";
  const targetSlug = input.targetSlug?.trim() || "";

  const contextLines: string[] = [`- term：${term}`];
  if (college) contextLines.push(`- college：${college}`);
  if (courseName) contextLines.push(`- course_name：${courseName}`);
  if (targetSlug) contextLines.push(`- target_slug：${targetSlug}`);

  return [
    `请连接 HENU Kit 资料与范围 MCP 端点：${EXAM_SCOPE_MCP_ENDPOINT}`,
    "（不要使用仅只读的 /mcp/public，该端点不含提交工具。）",
    "",
    "当前预填上下文：",
    ...contextLines,
    "",
    "执行步骤：",
    "1. 先调用 exam_scope_list（及必要时 exam_scope_get）查重并核对已有课程 slug 与范围，避免重复提交。",
    "2. 向我确认本课的题型分值、重点章节、已确认不考项、教学班差异与信息来源后，调用 exam_scope_submit 提交至待人工审核队列（status 为 pending，不会直接公开）。",
    "",
    "exam_scope_submit 字段说明：",
    "- 必填：course_name、term",
    "- 选填：college、target_slug、summary、question_types_note、key_chapters、excluded_topics、study_tips、source_note、contributor_label",
    "",
    "隐私与边界提醒：",
    "- 严禁包含姓名、10 位学号、手机号、邮箱、QQ 号或群号、微信号、身份证号、考场座位号或教师个人联系方式。",
    "- 仅提交公开教学与期末范围信息；资料文件（PDF/DOCX 等）暂无 MCP 上传工具，需在网页端人工上传。",
  ].join("\n");
}

export function formatSubmissionDraft(form: ExamScopeSubmissionForm): string {
  const attribution = form.contributorHandle.trim() || "匿名同学";
  const patternLine = form.questionPattern.trim() || "暂未补充";

  return [
    "【期末范围投稿草稿】",
    `学期：${form.termLabel.trim()}`,
    `学院：${form.collegeName.trim()}`,
    `课程：${form.courseName.trim()}`,
    `来源类型：${getSourceTypeLabel(form.sourceType)}`,
    `题型与分值：${patternLine}`,
    `复习范围与提示：\n${form.scopeDetail.trim()}`,
    `公开署名：${attribution}`,
    "审核状态：待人工核实（核实后上墙公示）",
  ].join("\n");
}
