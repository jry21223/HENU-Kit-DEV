import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { EXAM_SCOPE_COURSES } from "@/data/exam-scope";
import { CourseScopeDetail, CourseScopeSummaryRow } from "./course-scope-card";
import ExamScopeWall from "./exam-scope-wall";

vi.mock("next/navigation", () => ({ usePathname: () => "/exam-scope" }));

const FORBIDDEN_NAG_WORDS = ["还空着", "就差", "等你填", "没人投"] as const;

describe("ExamScopeWall SSR rendering (college wall level 1)", () => {
  it("renders masthead, filled & blank college bricks, humble tone, and collapsed schedule disclosure", () => {
    const html = renderToStaticMarkup(<ExamScopeWall />);

    expect(html).toContain("期末范围墙");
    expect(html).toContain("投稿 / 补充");
    expect(html).toContain("邀请同学共建");
    expect(html).toContain("说明与口径");
    expect(html).toContain("考期速查（2026-2027-1）");
    expect(html).toContain("22 场");

    // 顶部单行年级筛选栏与统计摘要
    expect(html).toContain("exam-scope-grade-filter");
    expect(html).toContain("大一");
    expect(html).toContain("大二");
    expect(html).toContain("跨年级");
    expect(html).toContain("17 门课程");
    expect(html).toContain("11 往年推断");

    // 学院砖块（实体高亮 + 柔和留白）
    expect(html).toContain("software-college");
    expect(html).toContain("软件学院");
    expect(html).toContain("9 门课程");
    expect(html).toContain("public-general");
    expect(html).toContain("公共基础课");
    expect(html).toContain("8 门课程");
    expect(html).toContain("计算机与信息工程学院");
    expect(html).toContain("人工智能学院");
    expect(html).toContain("数学与统计学院");
    expect(html).toContain("其他学院");
    expect(html).toContain("待补充 · 欢迎来投");

    // 考期速查 22 场数据完整保留在折叠面板内
    expect(html).toContain("仅供考期参考，考场座号与最终时间以教务系统为准");
    expect(html).toContain("全部（22）");
    expect(html).toContain("公共必修课（17）");
    expect(html).toContain("软件学院 25 级（5）");
    expect(html).toContain("院系表核实");
    expect(html).toContain("公开汇总·待核");
    expect(html).toContain("同学整理");
    expect(html).toContain("投稿考期 / 纠错");
    expect(html).toContain("与软件学院 1 月 10 日统考日期不同，注意区分");
    expect(html).toContain("勿与 1 月 5 日数学学院公共课混淆");

    // 动效降级与审核说明
    expect(html).toContain("motion-reduce:transition-none");
    expect(html).toContain("wall-brick");
    expect(html).toContain("共建与审核流转");

    // 谦逊语气红线：禁止出现任何催促或道德绑架词
    for (const forbidden of FORBIDDEN_NAG_WORDS) {
      expect(html).not.toContain(forbidden);
    }
  });
});

describe("CourseScopeSummaryRow (level 2)", () => {
  it("renders concise course name, schedule date, status badge, and dual-date cue", () => {
    const probCourse = EXAM_SCOPE_COURSES.find(
      (c) => c.id === "probability-statistics-a"
    )!;
    const html = renderToStaticMarkup(
      <CourseScopeSummaryRow
        course={probCourse}
        index={0}
        onSelectCourse={() => {}}
      />
    );

    expect(probCourse.sourceType).toBe("mixed_inferred");
    expect(html).toContain("概率论与数理统计 A");
    expect(html).toContain("待复核");
    expect(html).toContain("题型据往年真题推断");
    expect(html).toContain("2027-01-10 14:30–16:30");
    expect(html).toContain("两院日期不同");
    expect(html).toContain("查看题型与范围");
    expect(html).not.toContain("题型与分值明细");
  });

  it("renders dashed inferred badge and low-confidence label on inferred courses", () => {
    const mathA1 = EXAM_SCOPE_COURSES.find((c) => c.id === "advanced-math-a1")!;
    const htmlA1 = renderToStaticMarkup(
      <CourseScopeSummaryRow course={mathA1} index={0} onSelectCourse={() => {}} />
    );
    expect(htmlA1).toContain("border-dashed");
    expect(htmlA1).toContain("往年推断");
    expect(htmlA1).toContain("大一上 · 依据 4 份真题");

    const cppCourse = EXAM_SCOPE_COURSES.find(
      (c) => c.id === "cpp-programming-basics"
    )!;
    const htmlCpp = renderToStaticMarkup(
      <CourseScopeSummaryRow course={cppCourse} index={1} onSelectCourse={() => {}} />
    );
    expect(htmlCpp).toContain("往年推断·低置信");
  });
});

describe("CourseScopeDetail (level 3)", () => {
  it("renders verified badge, full score table, exclusions, and internal links", () => {
    const dataStructures = EXAM_SCOPE_COURSES[0];
    const html = renderToStaticMarkup(
      <CourseScopeDetail
        course={dataStructures}
        onOpenSubmitForCourse={() => {}}
      />
    );

    expect(html).toContain("已核实");
    expect(html).toContain("2027-01-09");
    expect(html).toContain("10:20–12:20");
    expect(html).toContain("院系表核实");
    expect(html).toContain("题型与分值明细");
    expect(html).toContain("已确认不考 / 减负提示");
    expect(html).toContain("Floyd");
    expect(html).toContain("补充本课");
    expect(html).toContain("叫同学来补这科 →");
    expect(html).toContain(
      `/library?q=${encodeURIComponent(dataStructures.libraryQuery)}`
    );
    expect(html).toContain('href="/practice?bank=data_structures"');
    expect(html).toContain("仅供考期参考，考场座号与最终时间以教务系统为准");
  });

  it("renders collecting state honestly when score breakdown is not yet available", () => {
    const pythonCourse = EXAM_SCOPE_COURSES[5];
    const html = renderToStaticMarkup(
      <CourseScopeDetail
        course={pythonCourse}
        onOpenSubmitForCourse={() => {}}
      />
    );

    expect(html).toContain("持续补充中");
    expect(html).toContain("2027-01-12");
    expect(html).toContain("10:20–12:20");
    expect(html).toContain("待补充本学期题型分值");
    expect(html).not.toContain("题型与分值明细");
  });

  it("shows both dates with anti-confusion warning on Probability & Statistics A", () => {
    const probCourse = EXAM_SCOPE_COURSES.find(
      (c) => c.id === "probability-statistics-a"
    )!;
    const html = renderToStaticMarkup(
      <CourseScopeDetail
        course={probCourse}
        onOpenSubmitForCourse={() => {}}
      />
    );

    expect(html).toContain("2027-01-10");
    expect(html).toContain("14:30–16:30");
    expect(html).toContain("2027-01-05");
    expect(html).toContain("10:50–12:50");
    expect(html).toContain("数学与统计学院");
    expect(html).toContain("注意区分");
    expect(html).toContain("题型据往年真题推断");
    expect(html).toContain("推断依据（8 份往年真题）");
    expect(html).toContain("仅供考期参考，考场座号与最终时间以教务系统为准");
  });

  it("renders dashed disclaimer banner, confidence label, and evidence list on inferred course detail", () => {
    const mathA1 = EXAM_SCOPE_COURSES.find((c) => c.id === "advanced-math-a1")!;
    const html = renderToStaticMarkup(
      <CourseScopeDetail course={mathA1} onOpenSubmitForCourse={() => {}} />
    );

    expect(html).toContain("exam-scope-inferred-banner");
    expect(html).toContain("往年真题推断 · 仅供参考");
    expect(html).toContain("高置信度");
    expect(html).toContain("我有本学期老师范围 →");
    expect(html).toContain("大一上");
    expect(html).toContain("推断依据（4 份往年真题）");
    expect(html).toContain("高等数学A（一）_真题_2023-2024学年第1学期A卷");
  });

  it("renders C/C++ low-confidence detail honestly without fabricated score breakdown", () => {
    const cppCourse = EXAM_SCOPE_COURSES.find(
      (c) => c.id === "cpp-programming-basics"
    )!;
    const html = renderToStaticMarkup(
      <CourseScopeDetail course={cppCourse} onOpenSubmitForCourse={() => {}} />
    );

    expect(html).toContain("往年推断·低置信");
    expect(html).toContain("低置信度");
    expect(html).toContain("暂不虚构分值表");
    expect(html).not.toContain("题型与分值明细");
  });
});
