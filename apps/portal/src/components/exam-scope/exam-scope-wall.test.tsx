import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { EXAM_SCOPE_COURSES } from "@/data/exam-scope";
import { CourseScopeCard } from "./course-scope-card";
import ExamScopeWall from "./exam-scope-wall";

vi.mock("next/navigation", () => ({ usePathname: () => "/exam-scope" }));

describe("ExamScopeWall SSR rendering", () => {
  it("renders masthead, 6 courses, status counts, and 3-step review pipeline", () => {
    const html = renderToStaticMarkup(<ExamScopeWall />);

    expect(html).toContain("期末范围墙");
    expect(html).toContain("当前显示 6 / 6 门课程");
    expect(html).toContain("投稿范围");
    expect(html).toContain("共建与审核流转");
    expect(html).toContain("同学提交范围");
    expect(html).toContain("人工交叉核实");
    expect(html).toContain("上墙公开查阅");

    for (const course of EXAM_SCOPE_COURSES) {
      expect(html).toContain(course.courseName);
    }
  });
});

describe("CourseScopeCard rendering", () => {
  it("renders verified badge, score breakdown table when expanded, exclusions, and internal links", () => {
    const dataStructures = EXAM_SCOPE_COURSES[0];
    const html = renderToStaticMarkup(
      <CourseScopeCard
        course={dataStructures}
        expanded={true}
        onToggleExpand={() => {}}
        onOpenSubmitForCourse={() => {}}
      />
    );

    expect(html).toContain("已核实");
    expect(html).toContain("题型与分值明细");
    expect(html).toContain("已确认不考 / 减负提示");
    expect(html).toContain("Floyd");
    expect(html).toContain("收起详情");
    expect(html).toContain(`/library?q=${encodeURIComponent(dataStructures.libraryQuery)}`);
    expect(html).toContain('href="/practice?bank=data_structures"');
  });

  it("renders collecting state honestly when score breakdown is not yet available", () => {
    const pythonCourse = EXAM_SCOPE_COURSES[5];
    const html = renderToStaticMarkup(
      <CourseScopeCard
        course={pythonCourse}
        expanded={false}
        onToggleExpand={() => {}}
        onOpenSubmitForCourse={() => {}}
      />
    );

    expect(html).toContain("持续补充中");
    expect(html).toContain("展开完整范围");
    expect(html).toContain("待补充本学期题型分值");
    expect(html).not.toContain("题型与分值明细");
  });
});
