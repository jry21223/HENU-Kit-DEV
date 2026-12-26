import { describe, expect, it } from "vitest";
import {
  buildFilterColleges,
  buildFilterTerms,
  mapApiExamScopeToCourse,
  mapApiStatusToUi,
} from "./api";

describe("exam scope API mapping", () => {
  it("maps API statuses to UI statuses accurately", () => {
    expect(mapApiStatusToUi("verified")).toBe("verified");
    expect(mapApiStatusToUi("needs_review")).toBe("pending_review");
    expect(mapApiStatusToUi("updating")).toBe("collecting");
  });

  it("maps full API exam scope item to ExamScopeCourse and preserves metadata", () => {
    const mapped = mapApiExamScopeToCourse(
      {
        slug: "operating-systems",
        course_name: "操作系统",
        term: "2027-spring",
        college: "计算机学院",
        status: "needs_review",
        summary: "重点涵盖进程调度与虚拟内存。",
        score_note: "百分制",
        question_types: [{ type: "单选", detail: "10×2", points: 20 }],
        key_chapters: ["第 3 章 进程调度"],
        high_freq_points: ["死锁四个必要条件"],
        excluded_topics: ["分布式文件系统"],
        study_tips: ["多画甘特图"],
        discrepancy_notes: ["以本班进度为准"],
        keywords: ["OS", "死锁"],
        linked_library_subject: "操作系统",
        linked_practice_bank: "操作系统",
        updated_at: "2026-12-26T08:00:00Z",
      },
      6
    );

    expect(mapped.id).toBe("operating-systems");
    expect(mapped.code).toBe("07");
    expect(mapped.termLabel).toBe("2027 春");
    expect(mapped.verificationStatus).toBe("pending_review");
    expect(mapped.updatedAt).toBe("2026-12-26");
    expect(mapped.libraryQuery).toBe("操作系统");

    const terms = buildFilterTerms([mapped]);
    expect(terms.some((t) => t.id === "2027-spring")).toBe(true);
    const colleges = buildFilterColleges([mapped]);
    expect(colleges.some((c) => c.label === "计算机学院")).toBe(true);
  });
});
