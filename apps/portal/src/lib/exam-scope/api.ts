import {
  EXAM_SCOPE_COLLEGES,
  EXAM_SCOPE_COURSES,
  EXAM_SCOPE_GRADE_MAP,
  EXAM_SCOPE_TERMS,
  isValidExamScopeGrade,
  type ExamScopeCollege,
  type ExamScopeConfidence,
  type ExamScopeCourse,
  type ExamScopeEvidencePaper,
  type ExamScopeGrade,
  type ExamScopeScoreItem,
  type ExamScopeSourceType,
  type ExamScopeTerm,
  type ExamScopeVerificationStatus,
} from "@/data/exam-scope";
import { gatewayUrlRaw } from "@/lib/api/env";

export type ApiExamScopeStatus =
  | "verified"
  | "needs_review"
  | "inferred"
  | "updating";

export type ApiExamScopeEvidencePaper = {
  material_id: string;
  title: string;
  term?: string;
  paper_type?: string;
  score_summary?: string;
};

export type ApiExamScopeItem = {
  slug: string;
  code?: string;
  course_name: string;
  term: string;
  term_label?: string;
  college: string;
  college_id?: string;
  grade?: string;
  grade_label?: string;
  recommended_semester?: string;
  status: ApiExamScopeStatus;
  source_type?: string;
  confidence?: string;
  inference_disclaimer?: string;
  evidence_papers?: ApiExamScopeEvidencePaper[];
  summary: string;
  score_note?: string;
  question_types?: ExamScopeScoreItem[];
  key_chapters?: string[];
  high_freq_points?: string[];
  excluded_topics?: string[];
  study_tips?: string[];
  discrepancy_notes?: string[];
  keywords?: string[];
  linked_library_subject?: string;
  linked_practice_bank?: string;
  library_url?: string;
  practice_url?: string;
  updated_at: string;
  url?: string;
  submit_url?: string;
};

export type ApiExamScopeListResponse = {
  data: {
    total: number;
    updated_at: string;
    wall_url: string;
    summary?: {
      total: number;
      verified: number;
      needs_review: number;
      inferred?: number;
      updating: number;
    };
    items: ApiExamScopeItem[];
  };
  request_id?: string;
};

export type SubmitExamScopePayload = {
  target_slug?: string;
  course_name: string;
  term: string;
  college?: string;
  summary?: string;
  question_types_note?: string;
  key_chapters?: string[];
  excluded_topics?: string[];
  study_tips?: string[];
  source_type?: string;
  source_note?: string;
  contributor_label?: string;
};

export type SubmitExamScopeReceipt = {
  submission_id: string;
  status: "pending";
  submitted_at: string;
  wall_url?: string;
  message: string;
};

export class ExamScopeApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(message: string, status: number, code: string) {
    super(message);
    this.name = "ExamScopeApiError";
    this.status = status;
    this.code = code;
  }
}

export function mapApiStatusToUi(status: ApiExamScopeStatus): ExamScopeVerificationStatus {
  if (status === "verified") return "verified";
  if (status === "inferred") return "inferred";
  if (status === "updating") return "collecting";
  return "pending_review";
}

function normalizeGrade(raw?: string): ExamScopeGrade {
  const trimmed = raw?.trim().toLowerCase() ?? "";
  return isValidExamScopeGrade(trimmed) ? trimmed : "general";
}

function normalizeSourceType(
  raw: string | undefined,
  status: ApiExamScopeStatus
): ExamScopeSourceType {
  const trimmed = raw?.trim().toLowerCase() ?? "";
  if (
    trimmed === "official_notice" ||
    trimmed === "community_verified" ||
    trimmed === "past_exam_inferred" ||
    trimmed === "mixed_inferred" ||
    trimmed === "collecting"
  ) {
    return trimmed;
  }
  if (status === "inferred") return "past_exam_inferred";
  if (status === "updating") return "collecting";
  return "community_verified";
}

function normalizeConfidence(raw?: string): ExamScopeConfidence | undefined {
  const trimmed = raw?.trim().toLowerCase() ?? "";
  if (trimmed === "high" || trimmed === "medium" || trimmed === "low") {
    return trimmed;
  }
  return undefined;
}

function mapEvidencePapers(
  raw?: ApiExamScopeEvidencePaper[]
): ExamScopeEvidencePaper[] {
  if (!Array.isArray(raw)) return [];
  return raw
    .filter((item) => item && typeof item.material_id === "string" && typeof item.title === "string")
    .map((item) => ({
      materialId: item.material_id.trim(),
      title: item.title.trim(),
      term: item.term?.trim() || undefined,
      paperType: item.paper_type?.trim() || undefined,
      scoreSummary: item.score_summary?.trim() || undefined,
    }))
    .filter((item) => item.materialId.length > 0 && item.title.length > 0);
}

function toIsoDate(raw: string): string {
  const trimmed = raw.trim();
  const match = trimmed.match(/^(\d{4}-\d{2}-\d{2})/);
  return match ? match[1] : trimmed;
}

function inferTermLabel(term: string, explicitLabel?: string): string {
  if (explicitLabel?.trim()) return explicitLabel.trim();
  if (term === "2026-winter") return "2026 冬";
  if (term === "2027-spring") return "2027 春";
  return term;
}

const SLUG_TO_PRACTICE_BANK_KEY: Readonly<Record<string, string>> = {
  "data-structures": "data_structures",
  "digital-logic": "digital_logic",
  "computer-networks": "computer_networks",
  "probability-statistics-a": "probability_statistics_a",
  "probability-statistics-software": "probability_statistics_a",
  "marxism-principles": "mayuan",
  "python-development": "python_development",
};

function inferCollegeId(college: string, explicitId?: string): string {
  if (explicitId?.trim()) return explicitId.trim();
  if (college === "软件学院") return "software-college";
  if (college === "公共基础课") return "public-general";
  if (college === "计算机与信息工程学院") return "computer-info";
  if (college === "人工智能学院") return "ai-college";
  if (college === "数学与统计学院") return "math-stats";
  if (college === "其他学院" || college === "其他学院（待补充）") return "other-colleges";
  return `college:${college}`;
}

function safeRelativePath(raw?: string): string | undefined {
  const trimmed = raw?.trim() ?? "";
  if (!trimmed.startsWith("/") || trimmed.startsWith("//") || /[\r\n\\]/.test(trimmed)) {
    return undefined;
  }
  return trimmed;
}

export function mapApiExamScopeToCourse(
  item: ApiExamScopeItem,
  index: number
): ExamScopeCourse {
  const termId = item.term || "2026-winter";
  const termLabel = inferTermLabel(termId, item.term_label);
  const collegeName = item.college || "其他学院";
  const collegeId = inferCollegeId(collegeName, item.college_id);
  const code = item.code?.trim() || String(index + 1).padStart(2, "0");
  const libraryQuery = item.linked_library_subject?.trim() || item.course_name;
  const practiceBankKey =
    SLUG_TO_PRACTICE_BANK_KEY[item.slug] ||
    item.linked_practice_bank?.trim() ||
    undefined;
  const libraryUrl = safeRelativePath(item.library_url);
  const practiceUrl = safeRelativePath(item.practice_url);
  const grade = normalizeGrade(item.grade);
  const gradeLabel = item.grade_label?.trim() || EXAM_SCOPE_GRADE_MAP[grade].label;
  const recommendedSemester = item.recommended_semester?.trim() || undefined;
  const sourceType = normalizeSourceType(item.source_type, item.status);
  const confidence = normalizeConfidence(item.confidence);
  const inferenceDisclaimer = item.inference_disclaimer?.trim() || undefined;
  const evidencePapers = mapEvidencePapers(item.evidence_papers);

  return {
    id: item.slug,
    code,
    termId,
    termLabel,
    collegeId,
    collegeName,
    grade,
    gradeLabel,
    recommendedSemester,
    courseName: item.course_name,
    verificationStatus: mapApiStatusToUi(item.status),
    sourceType,
    confidence,
    inferenceDisclaimer,
    evidencePapers,
    updatedAt: toIsoDate(item.updated_at),
    summary: item.summary,
    scoreBreakdown: Array.isArray(item.question_types) ? item.question_types : [],
    scoreNote: item.score_note?.trim() || undefined,
    coreChapters: Array.isArray(item.key_chapters) ? item.key_chapters : [],
    highFrequencyPoints: Array.isArray(item.high_freq_points) ? item.high_freq_points : [],
    confirmedExclusions: Array.isArray(item.excluded_topics) ? item.excluded_topics : [],
    pendingNotes: Array.isArray(item.discrepancy_notes) ? item.discrepancy_notes : [],
    studyTips: Array.isArray(item.study_tips) ? item.study_tips : [],
    keywords: Array.isArray(item.keywords) ? item.keywords : [],
    libraryQuery,
    libraryUrl,
    hasPracticeEntry: Boolean(practiceUrl || practiceBankKey),
    practiceBankKey,
    practiceUrl,
  };
}

export function buildFilterTerms(courses: readonly ExamScopeCourse[]): ExamScopeTerm[] {
  const byId = new Map<string, ExamScopeTerm>();
  for (const term of EXAM_SCOPE_TERMS) byId.set(term.id, term);
  for (const course of courses) {
    if (!byId.has(course.termId)) {
      byId.set(course.termId, {
        id: course.termId,
        label: course.termLabel,
        academicYear: course.termLabel,
      });
    }
  }
  return Array.from(byId.values());
}

export function buildFilterColleges(
  courses: readonly ExamScopeCourse[]
): ExamScopeCollege[] {
  const byId = new Map<string, ExamScopeCollege>();
  for (const college of EXAM_SCOPE_COLLEGES) byId.set(college.id, college);
  for (const course of courses) {
    if (!byId.has(course.collegeId)) {
      byId.set(course.collegeId, {
        id: course.collegeId,
        label: course.collegeName,
        shortLabel: course.collegeName,
      });
    }
  }
  return Array.from(byId.values());
}

function examScopeApiBase(): string {
  const raw = gatewayUrlRaw();
  return raw ? `${raw}/api/v1/exam-scopes` : "/api/v1/exam-scopes";
}

export async function fetchExamScopes(
  signal?: AbortSignal
): Promise<{ courses: ExamScopeCourse[]; source: "live" | "fallback" }> {
  try {
    const response = await fetch(`${examScopeApiBase()}?limit=100`, {
      cache: "no-store",
      signal,
    });
    if (!response.ok) {
      return { courses: [...EXAM_SCOPE_COURSES], source: "fallback" };
    }
    const body = (await response.json()) as ApiExamScopeListResponse;
    const items = body?.data?.items;
    if (!Array.isArray(items) || items.length === 0) {
      return { courses: [...EXAM_SCOPE_COURSES], source: "fallback" };
    }
    return {
      courses: items.map((item, idx) => mapApiExamScopeToCourse(item, idx)),
      source: "live",
    };
  } catch {
    return { courses: [...EXAM_SCOPE_COURSES], source: "fallback" };
  }
}

export async function submitExamScopeSubmission(
  payload: SubmitExamScopePayload
): Promise<SubmitExamScopeReceipt> {
  let response: Response;
  try {
    response = await fetch(`${examScopeApiBase()}/submissions`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
  } catch {
    throw new ExamScopeApiError(
      "暂时无法连接投稿服务，请稍后重试，或点击「生成备用草稿」复制到交流群。",
      0,
      "NETWORK_ERROR"
    );
  }

  let body: {
    data?: SubmitExamScopeReceipt;
    error?: { code?: string; message?: string };
  } | null = null;
  try {
    body = await response.json();
  } catch {
    body = null;
  }

  if (!response.ok) {
    const message =
      body?.error?.message?.trim() ||
      (response.status === 429
        ? "提交过于频繁，请稍后再试。"
        : "投稿暂时无法提交，请稍后重试，或点击「生成备用草稿」复制到交流群。");
    throw new ExamScopeApiError(
      message,
      response.status,
      body?.error?.code?.trim() || `HTTP_${response.status}`
    );
  }

  if (!body?.data?.submission_id) {
    throw new ExamScopeApiError(
      "投稿服务返回异常，请稍后重试或复制备用草稿。",
      502,
      "INVALID_RESPONSE"
    );
  }

  return body.data;
}
