import { describe, expect, it } from "vitest";
import {
  EXAM_SCOPE_COLLEGES,
  EXAM_SCOPE_COURSES,
  EXAM_SCOPE_TERMS,
  buildExamScopeCollegeWalls,
  filterExamScopeCourses,
  formatExamScopeDate,
  getExamScopeSummary,
  type ExamScopeFilterState,
  type ExamScopeVerificationStatus,
} from "./exam-scope";

const FORBIDDEN_TECHNICAL_TERMS = [
  "QuizCraft",
  "MCP",
  "Sub2API",
  "PG16",
  "PostgreSQL",
  "Docker",
  "Playwright",
  "Vitest",
  "Next.js",
  "Tailwind",
  "TypeScript",
  "Redis",
  "API",
  "SSR",
  "hydration",
  "localhost",
] as const;

const FORBIDDEN_PRIVACY_MARKERS = [
  "XRJprogram",
  "折木柯南",
  "孤云",
  "Jerry",
  "群文件",
  ".docx",
  ".pptx",
  ".txt",
] as const;

const PHONE_PATTERN = /(?<!\d)1[3-9]\d{9}(?!\d)/;
const EMAIL_PATTERN = /[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}/i;
const QQ_GROUP_PATTERN = /(?:QQ群|群号|扣扣群)\s*[:：]?\s*\d{6,12}/i;
const ISO_DATE_PATTERN = /^\d{4}-\d{2}-\d{2}$/;
const ALLOWED_STATUSES = new Set<ExamScopeVerificationStatus>([
  "verified",
  "pending_review",
  "collecting",
]);

function collectAllCourseText(): string[] {
  return EXAM_SCOPE_COURSES.flatMap((course) => [
    course.id,
    course.code,
    course.courseName,
    course.collegeName,
    course.termLabel,
    course.summary,
    course.scoreNote ?? "",
    ...course.scoreBreakdown.flatMap((item) => [item.type, item.detail, item.note ?? ""]),
    ...course.coreChapters,
    ...course.highFrequencyPoints,
    ...course.confirmedExclusions,
    ...course.pendingNotes,
    ...course.studyTips,
    ...course.keywords,
  ]);
}

describe("exam scope seed data", () => {
  it("contains all 6 structured courses with valid dates, statuses, and score consistency", () => {
    expect(EXAM_SCOPE_COURSES).toHaveLength(6);
    expect(EXAM_SCOPE_COURSES.map((c) => c.courseName)).toEqual([
      "数据结构",
      "数字逻辑",
      "计算机网络",
      "概率论与数理统计 A",
      "马克思主义基本原理概论",
      "Python 开发与应用",
    ]);

    const collegeIds = new Set(EXAM_SCOPE_COLLEGES.map((c) => c.id));
    const termIds = new Set(EXAM_SCOPE_TERMS.map((t) => t.id));

    for (const course of EXAM_SCOPE_COURSES) {
      expect(collegeIds.has(course.collegeId), `${course.courseName} 学院 ID 未注册`).toBe(true);
      expect(termIds.has(course.termId), `${course.courseName} 学期 ID 未注册`).toBe(true);
      expect(ALLOWED_STATUSES.has(course.verificationStatus)).toBe(true);
      expect(ISO_DATE_PATTERN.test(course.updatedAt), `${course.courseName} 日期格式无效`).toBe(true);
      expect(formatExamScopeDate(course.updatedAt)).toBe(course.updatedAt.replace(/-/g, "."));
      expect(course.summary.trim().length).toBeGreaterThan(0);

      if (course.scoreBreakdown.length > 0) {
        const total = course.scoreBreakdown.reduce((sum, item) => sum + item.points, 0);
        expect(total, `${course.courseName} 题型总分应为 100 分`).toBe(100);
        for (const item of course.scoreBreakdown) {
          expect(item.points).toBeGreaterThan(0);
          expect(item.type.trim().length).toBeGreaterThan(0);
        }
      }
    }
  });

  it("strips all personal names, nicknames, contacts, QQ group numbers, and internal jargon", () => {
    const texts = collectAllCourseText();
    const violations: string[] = [];

    for (const text of texts) {
      for (const term of FORBIDDEN_TECHNICAL_TERMS) {
        const pattern = /^[A-Za-z0-9]+$/.test(term)
          ? new RegExp(`\\b${term}\\b`, "i")
          : new RegExp(term.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "i");
        if (pattern.test(text)) {
          violations.push(`命中禁用技术词 "${term}": ${text}`);
        }
      }
      for (const marker of FORBIDDEN_PRIVACY_MARKERS) {
        if (text.toLowerCase().includes(marker.toLowerCase())) {
          violations.push(`命中隐私/群聊痕迹 "${marker}": ${text}`);
        }
      }
      if (PHONE_PATTERN.test(text)) {
        violations.push(`命中手机号格式: ${text}`);
      }
      if (EMAIL_PATTERN.test(text)) {
        violations.push(`命中邮箱格式: ${text}`);
      }
      if (QQ_GROUP_PATTERN.test(text)) {
        violations.push(`命中 QQ 群号格式: ${text}`);
      }
    }

    expect(violations).toEqual([]);
  });

  it("computes accurate summary counts across verification statuses", () => {
    const summary = getExamScopeSummary(EXAM_SCOPE_COURSES);
    expect(summary.total).toBe(6);
    expect(summary.verified).toBe(2);
    expect(summary.pendingReview).toBe(3);
    expect(summary.collecting).toBe(1);
    expect(summary.latestUpdatedAt).toBe("2026-12-24");
  });

  it("builds college wall bricks with filled colleges first and promotes blank colleges when populated", () => {
    const walls = buildExamScopeCollegeWalls(EXAM_SCOPE_COURSES);
    expect(walls.map((w) => [w.id, w.count, w.isBlank])).toEqual([
      ["software-college", 4, false],
      ["public-general", 2, false],
      ["computer-info", 0, true],
      ["ai-college", 0, true],
      ["math-stats", 0, true],
      ["other-colleges", 0, true],
    ]);

    expect(walls[0].verifiedCount).toBe(1);
    expect(walls[0].pendingCount).toBe(2);
    expect(walls[0].collectingCount).toBe(1);
    expect(walls[5].submissionLabel).toBe("其他学院");

    const promoted = buildExamScopeCollegeWalls([
      ...EXAM_SCOPE_COURSES,
      {
        ...EXAM_SCOPE_COURSES[0],
        id: "ai-intro",
        collegeId: "ai-college",
        collegeName: "人工智能学院",
        courseName: "人工智能导论",
      },
    ]);
    const aiBrick = promoted.find((w) => w.id === "ai-college")!;
    expect(aiBrick.isBlank).toBe(false);
    expect(aiBrick.count).toBe(1);
  });
});

describe("filterExamScopeCourses", () => {
  const base: ExamScopeFilterState = {
    termId: "all",
    collegeId: "all",
    courseId: "all",
    status: "all",
    query: "",
  };

  it("returns all courses when no filter is applied", () => {
    expect(filterExamScopeCourses(EXAM_SCOPE_COURSES, base)).toHaveLength(6);
  });

  it("filters by college including reserved empty colleges", () => {
    const software = filterExamScopeCourses(EXAM_SCOPE_COURSES, {
      ...base,
      collegeId: "software-college",
    });
    expect(software.map((c) => c.courseName)).toEqual([
      "数据结构",
      "数字逻辑",
      "计算机网络",
      "Python 开发与应用",
    ]);

    const general = filterExamScopeCourses(EXAM_SCOPE_COURSES, {
      ...base,
      collegeId: "public-general",
    });
    expect(general.map((c) => c.courseName)).toEqual([
      "概率论与数理统计 A",
      "马克思主义基本原理概论",
    ]);

    const other = filterExamScopeCourses(EXAM_SCOPE_COURSES, {
      ...base,
      collegeId: "other-colleges",
    });
    expect(other).toEqual([]);
  });

  it("filters by verification status and course selection", () => {
    const verified = filterExamScopeCourses(EXAM_SCOPE_COURSES, {
      ...base,
      status: "verified",
    });
    expect(verified.map((c) => c.courseName)).toEqual([
      "数据结构",
      "马克思主义基本原理概论",
    ]);

    const single = filterExamScopeCourses(EXAM_SCOPE_COURSES, {
      ...base,
      courseId: "digital-logic",
    });
    expect(single.map((c) => c.courseName)).toEqual(["数字逻辑"]);
  });

  it("matches keywords case-insensitively across titles, chapters, exclusions, and points", () => {
    expect(
      filterExamScopeCourses(EXAM_SCOPE_COURSES, { ...base, query: "floyd" }).map(
        (c) => c.courseName
      )
    ).toEqual(["数据结构"]);

    expect(
      filterExamScopeCourses(EXAM_SCOPE_COURSES, { ...base, query: "两个必然" }).map(
        (c) => c.courseName
      )
    ).toEqual(["马克思主义基本原理概论"]);

    expect(
      filterExamScopeCourses(EXAM_SCOPE_COURSES, { ...base, query: "python" }).map(
        (c) => c.courseName
      )
    ).toEqual(["Python 开发与应用"]);

    expect(
      filterExamScopeCourses(EXAM_SCOPE_COURSES, { ...base, query: "不存在的考点" })
    ).toEqual([]);
  });
});
