import { describe, expect, it } from "vitest";
import { EXAM_SCOPE_COURSES } from "./exam-scope";
import {
  EXAM_SCHEDULE_DISCLAIMER,
  EXAM_SCHEDULE_GROUPS,
  EXAM_SCHEDULE_ITEMS,
  EXAM_SCHEDULE_STATUS_META,
  filterExamScheduleItems,
  getExamScheduleForCourse,
  getExamScheduleSummary,
  groupExamScheduleByDate,
  type ExamScheduleStatus,
} from "./exam-schedule";

const ISO_DATE_2027_PATTERN = /^2027-\d{2}-\d{2}$/;
const TIME_RANGE_PATTERN = /^\d{2}:\d{2}–\d{2}:\d{2}$/;
const PHONE_PATTERN = /(?<!\d)1[3-9]\d{9}(?!\d)/;
const EMAIL_PATTERN = /[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}/i;
const STUDENT_ID_PATTERN = /(?<!\d)\d{10}(?!\d)/;
const QQ_GROUP_PATTERN = /(?:QQ群|群号|扣扣群)\s*[:：]?\s*\d{6,12}/i;
const ROOM_OR_SEAT_NUMBER_PATTERN = /(?:教室|考场|座位|座号)\s*[:：]?\s*[A-Za-z]?\d+/;
const RAW_FILE_MARKERS = [".rar", ".xlsx", ".xls", "座次表", "监考"] as const;
const ALLOWED_STATUSES = new Set<ExamScheduleStatus>([
  "dept_verified",
  "public_pending",
  "student_compiled",
]);

function collectAllScheduleTexts(): string[] {
  return [
    EXAM_SCHEDULE_DISCLAIMER,
    ...Object.values(EXAM_SCHEDULE_STATUS_META).flatMap((meta) => [
      meta.label,
      meta.description,
    ]),
    ...EXAM_SCHEDULE_GROUPS.flatMap((group) => [
      group.title,
      group.shortLabel,
      group.sourceNote,
    ]),
    ...EXAM_SCHEDULE_ITEMS.flatMap((item) => [
      item.id,
      item.date,
      item.weekday,
      item.timeRange,
      item.courseName,
      item.courseCode ?? "",
      item.department,
      item.audience ?? "",
      item.campus ?? "",
      item.cautionNote ?? "",
    ]),
  ];
}

describe("exam schedule seed data", () => {
  it("contains 17 public required courses and 5 Software College 2025 courses, all dated in 2027", () => {
    const summary = getExamScheduleSummary(EXAM_SCHEDULE_ITEMS);
    expect(summary).toEqual({
      total: 22,
      publicCount: 17,
      software2025Count: 5,
    });

    const ids = new Set<string>();
    for (const item of EXAM_SCHEDULE_ITEMS) {
      expect(ids.has(item.id), `重复 id: ${item.id}`).toBe(false);
      ids.add(item.id);
      expect(
        ISO_DATE_2027_PATTERN.test(item.date),
        `${item.courseName} 考期年份必须为 2027: ${item.date}`
      ).toBe(true);
      expect(
        TIME_RANGE_PATTERN.test(item.timeRange),
        `${item.courseName} 时段格式异常: ${item.timeRange}`
      ).toBe(true);
      expect(ALLOWED_STATUSES.has(item.status)).toBe(true);
      expect(item.courseName.trim().length).toBeGreaterThan(0);
      expect(item.department.trim().length).toBeGreaterThan(0);
    }

    const publicDates = groupExamScheduleByDate(
      filterExamScheduleItems(EXAM_SCHEDULE_ITEMS, "public")
    );
    expect(publicDates.map((g) => [g.date, g.items.length])).toEqual([
      ["2027-01-04", 5],
      ["2027-01-05", 4],
      ["2027-01-06", 4],
      ["2027-01-07", 4],
    ]);

    const softwareDates = groupExamScheduleByDate(
      filterExamScheduleItems(EXAM_SCHEDULE_ITEMS, "software_2025")
    );
    expect(softwareDates.map((g) => [g.date, g.items.length])).toEqual([
      ["2027-01-08", 1],
      ["2027-01-09", 1],
      ["2027-01-10", 1],
      ["2027-01-11", 1],
      ["2027-01-12", 1],
    ]);
  });

  it("includes required disclaimer, source attributions, and status labels", () => {
    expect(EXAM_SCHEDULE_DISCLAIMER).toBe(
      "仅供考期参考，考场座号与最终时间以教务系统为准"
    );
    expect(EXAM_SCHEDULE_STATUS_META.dept_verified.label).toBe("院系表核实");
    expect(EXAM_SCHEDULE_STATUS_META.public_pending.label).toBe("公开汇总·待核");
    expect(EXAM_SCHEDULE_STATUS_META.student_compiled.label).toBe("同学整理");

    const pub = EXAM_SCHEDULE_GROUPS.find((g) => g.id === "public");
    const sw = EXAM_SCHEDULE_GROUPS.find((g) => g.id === "software_2025");
    expect(pub?.sourceNote).toContain("河南大学小过儿");
    expect(pub?.status).toBe("public_pending");
    expect(sw?.sourceNote).toContain("2027 年");
    expect(sw?.status).toBe("dept_verified");
  });

  it("contains no personal privacy fields, raw archive names, room/seat numbers, or contacts", () => {
    const violations: string[] = [];
    for (const text of collectAllScheduleTexts()) {
      if (PHONE_PATTERN.test(text)) violations.push(`命中手机号: ${text}`);
      if (EMAIL_PATTERN.test(text)) violations.push(`命中邮箱: ${text}`);
      if (STUDENT_ID_PATTERN.test(text)) violations.push(`命中 10 位学号: ${text}`);
      if (QQ_GROUP_PATTERN.test(text)) violations.push(`命中 QQ 群号: ${text}`);
      if (ROOM_OR_SEAT_NUMBER_PATTERN.test(text)) {
        violations.push(`命中考场/座号数字: ${text}`);
      }
      for (const marker of RAW_FILE_MARKERS) {
        if (text.toLowerCase().includes(marker.toLowerCase())) {
          violations.push(`命中原始文件痕迹 "${marker}": ${text}`);
        }
      }
    }
    expect(violations).toEqual([]);
  });

  it("highlights the date difference between both Probability & Statistics exams", () => {
    const probItems = getExamScheduleForCourse("probability-statistics-a");
    expect(probItems).toHaveLength(2);
    expect(probItems[0].date).toBe("2027-01-10");
    expect(probItems[0].status).toBe("dept_verified");
    expect(probItems[0].cautionNote).toContain("1 月 5 日");

    expect(probItems[1].date).toBe("2027-01-05");
    expect(probItems[1].status).toBe("public_pending");
    expect(probItems[1].cautionNote).toContain("软件学院");
  });

  it("links valid scope-wall slugs across core winter courses", () => {
    const knownSlugs = new Set(EXAM_SCOPE_COURSES.map((course) => course.id));

    for (const item of EXAM_SCHEDULE_ITEMS) {
      if (item.scopeSlug) {
        expect(
          knownSlugs.has(item.scopeSlug),
          `未找到对应范围墙课程 slug: ${item.scopeSlug}`
        ).toBe(true);
      }
    }

    const coreWinterSlugs = [
      "data-structures",
      "digital-logic",
      "computer-networks",
      "probability-statistics-a",
      "marxism-principles",
      "python-development",
      "linear-algebra",
    ];
    for (const slug of coreWinterSlugs) {
      const matched = getExamScheduleForCourse(slug);
      expect(matched.length, `${slug} 缺少关联考期`).toBeGreaterThanOrEqual(1);
    }

    const softwareLinked = filterExamScheduleItems(
      EXAM_SCHEDULE_ITEMS,
      "software_2025"
    ).map((item) => item.scopeSlug);
    expect(softwareLinked).toEqual([
      "digital-logic",
      "data-structures",
      "probability-statistics-a",
      "computer-networks",
      "python-development",
    ]);
  });
});
