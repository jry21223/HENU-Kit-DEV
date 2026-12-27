"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import BackLink from "@/components/back-link";
import SiteShell from "@/components/site-shell";
import {
  EXAM_SCOPE_COURSES,
  EXAM_SCOPE_STATUS_META,
  filterExamScopeCourses,
  formatExamScopeDate,
  getExamScopeSummary,
  type ExamScopeCourse,
  type ExamScopeFilterState,
  type ExamScopeVerificationStatus,
} from "@/data/exam-scope";
import {
  buildFilterColleges,
  buildFilterTerms,
  fetchExamScopes,
} from "@/lib/exam-scope/api";
import { cn } from "@/lib/cn";
import type { ExamScheduleFilterCategory } from "@/data/exam-schedule";
import { CourseScopeCard } from "./course-scope-card";
import { ExamScheduleSection } from "./exam-schedule-section";
import {
  ExamScopeSubmissionDrawer,
  type SubmissionPreset,
} from "./submission-drawer";

const DEFAULT_FILTERS: ExamScopeFilterState = {
  termId: "all",
  collegeId: "all",
  courseId: "all",
  status: "all",
  query: "",
};

const STATUS_FILTER_OPTIONS: ReadonlyArray<{
  readonly value: ExamScopeVerificationStatus | "all";
  readonly label: string;
}> = [
  { value: "all", label: "全部状态" },
  { value: "verified", label: EXAM_SCOPE_STATUS_META.verified.label },
  { value: "pending_review", label: EXAM_SCOPE_STATUS_META.pending_review.label },
  { value: "collecting", label: EXAM_SCOPE_STATUS_META.collecting.label },
] as const;

const AUDIT_FLOW_STEPS = [
  {
    code: "01",
    title: "同学提交范围",
    detail: "按课程填写题型分值、重点章节与已确认不考提示，自动拦截个人隐私与联系方式。",
  },
  {
    code: "02",
    title: "人工交叉核实",
    detail: "维护者核对课堂说明与教学班差异，区分「已核实」与「待复核」口径，避免误删考点。",
  },
  {
    code: "03",
    title: "上墙公开查阅",
    detail: "通过核实后同步至期末范围墙并标注更新日期，同课同学可直达资料库与题库复习。",
  },
] as const;

export default function ExamScopeWall({
  initialCourses,
}: {
  initialCourses?: readonly ExamScopeCourse[];
} = {}) {
  const [courses, setCourses] = useState<readonly ExamScopeCourse[]>(
    () => (initialCourses && initialCourses.length > 0 ? initialCourses : EXAM_SCOPE_COURSES)
  );
  const [filters, setFilters] = useState<ExamScopeFilterState>(DEFAULT_FILTERS);
  const [expandedIds, setExpandedIds] = useState<ReadonlySet<string>>(
    () => new Set([(initialCourses?.[0] ?? EXAM_SCOPE_COURSES[0]).id])
  );
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerPreset, setDrawerPreset] = useState<SubmissionPreset | null>(null);
  const [drawerHint, setDrawerHint] = useState<string | undefined>(undefined);
  const filterSectionRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const controller = new AbortController();
    void fetchExamScopes(controller.signal).then(({ courses: liveCourses, source }) => {
      if (source === "live" && liveCourses.length > 0) {
        setCourses(liveCourses);
      }
    });
    return () => controller.abort();
  }, []);

  const termOptions = useMemo(() => buildFilterTerms(courses), [courses]);
  const collegeOptions = useMemo(() => buildFilterColleges(courses), [courses]);
  const availableCourseSlugs = useMemo(
    () => new Set(courses.map((course) => course.id)),
    [courses]
  );
  const summary = useMemo(() => getExamScopeSummary(courses), [courses]);
  const filteredCourses = useMemo(
    () => filterExamScopeCourses(courses, filters),
    [courses, filters]
  );

  const hasActiveFilter =
    filters.termId !== "all" ||
    filters.collegeId !== "all" ||
    filters.courseId !== "all" ||
    filters.status !== "all" ||
    filters.query.trim().length > 0;

  const toggleExpand = (courseId: string) => {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(courseId)) next.delete(courseId);
      else next.add(courseId);
      return next;
    });
  };

  const resetFilters = () => {
    setFilters(DEFAULT_FILTERS);
    filterSectionRef.current?.focus();
  };

  const openSubmitDrawer = (
    preset: SubmissionPreset | null = null,
    hint?: string
  ) => {
    setDrawerPreset(preset);
    setDrawerHint(hint);
    setDrawerOpen(true);
  };

  const handleSubmitForCourse = (course: ExamScopeCourse) => {
    openSubmitDrawer({
      targetSlug: course.id,
      termLabel: course.termLabel,
      collegeName: course.collegeName,
      courseName: course.courseName,
    });
  };

  const handleOpenScheduleSubmit = (category: ExamScheduleFilterCategory) => {
    const collegeName =
      category === "software_2025"
        ? "软件学院"
        : category === "public"
          ? "公共基础课"
          : "其他学院";
    openSubmitDrawer(
      {
        termLabel: "2026 冬",
        collegeName,
      },
      "可提交：其他院系考试时间、考期勘误、重点范围或往年真题线索；提交后进入待人工核实队列。"
    );
  };

  const handleJumpToCourse = (slug: string) => {
    setFilters(DEFAULT_FILTERS);
    setExpandedIds((prev) => {
      if (prev.has(slug)) return prev;
      const next = new Set(prev);
      next.add(slug);
      return next;
    });
    if (typeof window !== "undefined") {
      window.requestAnimationFrame(() => {
        const el = document.getElementById(`exam-scope-card-${slug}`);
        if (el) {
          el.scrollIntoView({ behavior: "smooth", block: "start" });
          window.history.replaceState(null, "", `#exam-scope-card-${slug}`);
        }
      });
    }
  };

  return (
    <SiteShell
      header={
        <header className="sticky top-0 z-40 border-b border-line bg-paper">
          <div className="mx-auto flex h-14 max-w-site items-center justify-between gap-4 px-5 md:px-8">
            <div className="flex min-w-0 items-center gap-4">
              <BackLink className="inline-flex min-h-11 shrink-0 items-center focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring" />
              <span className="truncate font-display text-base font-bold tracking-tight">
                EXAM SCOPE
              </span>
            </div>

            <button
              type="button"
              onClick={() => openSubmitDrawer(null)}
              className="inline-flex min-h-11 shrink-0 items-center gap-2 border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
            >
              <span aria-hidden="true" className="size-1.5 bg-accent" />
              <span>投稿范围</span>
            </button>
          </div>
        </header>
      }
    >
      <main className="mx-auto w-full max-w-site px-5 pt-8 pb-16 md:px-8 md:pt-14 md:pb-24">
        {/* 瑞士编辑报头区 */}
        <section
          aria-labelledby="exam-scope-title"
          className="border-b-2 border-ink pb-6 md:pb-8"
        >
          <div className="flex flex-col gap-6 lg:flex-row lg:items-end lg:justify-between">
            <div className="max-w-3xl">
              <p className="font-mono text-xs tracking-[0.16em] text-accent-text">
                HENU KIT // EXAM SCOPE
              </p>
              <h1
                id="exam-scope-title"
                className="mt-2 font-display text-4xl leading-tight font-bold tracking-tight text-ink md:text-5xl"
              >
                期末范围墙
              </h1>
              <p className="mt-3 text-base leading-7 text-ink/75">
                汇总同学核实后的各科题型分值、核心章节、减负不考项与复习提醒，按学期与学院快速查阅。
              </p>
            </div>

            <dl className="grid grid-cols-2 gap-px border border-ink bg-ink sm:grid-cols-4 lg:shrink-0">
              {[
                { label: "收录课程", value: String(summary.total).padStart(2, "0") },
                { label: "已核实", value: String(summary.verified).padStart(2, "0") },
                {
                  label: "待复核",
                  value: String(summary.pendingReview).padStart(2, "0"),
                },
                {
                  label: "最近更新",
                  value: formatExamScopeDate(summary.latestUpdatedAt),
                },
              ].map((metric) => (
                <div
                  key={metric.label}
                  className="bg-paper-raised px-4 py-3"
                >
                  <dt className="font-mono text-xs text-ink/65">{metric.label}</dt>
                  <dd className="mt-1 font-mono text-lg font-bold tabular-nums text-ink">
                    {metric.value}
                  </dd>
                </div>
              ))}
            </dl>
          </div>

          <p className="mt-5 border-l-2 border-accent bg-paper-raised px-4 py-3 text-xs leading-6 text-ink/75">
            以下内容由同学根据课堂说明整理汇总，非河南大学及各学院官方考试通知；不同教学班进度可能不同，标有「待复核」的内容请勿作为删减复习范围的依据。
          </p>
        </section>

        {/* 2026-2027-1 期末考期速查 */}
        <ExamScheduleSection
          availableCourseSlugs={availableCourseSlugs}
          onJumpToCourse={handleJumpToCourse}
          onOpenScheduleSubmit={handleOpenScheduleSubmit}
        />

        {/* 多维筛选面板 */}
        <section
          id="exam-scope-filter"
          ref={filterSectionRef}
          role="search"
          aria-label="期末范围筛选"
          tabIndex={-1}
          className="mt-8 scroll-mt-20 border border-ink bg-paper-raised p-4 focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring md:mt-10 md:p-5"
        >
          <div className="grid grid-cols-1 gap-4 md:grid-cols-[1fr_240px]">
            <div>
              <label
                htmlFor="exam-scope-query"
                className="mb-1.5 block font-mono text-xs text-ink/75"
              >
                关键词检索（课程 / 章节 / 考点 / 不考项）
              </label>
              <input
                id="exam-scope-query"
                type="search"
                value={filters.query}
                onChange={(e) =>
                  setFilters((prev) => ({ ...prev, query: e.target.value }))
                }
                placeholder="如：数据结构 / B+树 / 论述 / 第七章"
                className="min-h-11 w-full border border-ink/30 bg-paper px-3 font-mono text-sm text-ink outline-none placeholder:text-ink/60 focus:border-focus-ring"
              />
            </div>

            <div>
              <label
                htmlFor="exam-scope-course-select"
                className="mb-1.5 block font-mono text-xs text-ink/75"
              >
                按课程直达
              </label>
              <select
                id="exam-scope-course-select"
                value={filters.courseId}
                onChange={(e) =>
                  setFilters((prev) => ({ ...prev, courseId: e.target.value }))
                }
                className="min-h-11 w-full border border-ink/30 bg-paper px-3 font-mono text-sm text-ink outline-none focus:border-focus-ring"
              >
                <option value="all">全部课程（{courses.length}）</option>
                {courses.map((course) => (
                  <option key={course.id} value={course.id}>
                    {course.code} {course.courseName}
                  </option>
                ))}
              </select>
            </div>
          </div>

          <div className="mt-4 space-y-3 border-t border-line pt-4">
            {/* 学期筛选 */}
            <div className="flex flex-wrap items-center gap-2">
              <span className="min-w-14 font-mono text-xs text-ink/70">学期</span>
              <div role="group" aria-label="按学期筛选" className="flex flex-wrap gap-2">
                <button
                  type="button"
                  aria-pressed={filters.termId === "all"}
                  onClick={() => setFilters((prev) => ({ ...prev, termId: "all" }))}
                  className={cn(
                    "min-h-11 min-w-11 border px-3 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
                    filters.termId === "all"
                      ? "border-ink bg-ink text-paper"
                      : "border-line bg-paper text-ink/75 hover:border-ink/50 hover:text-ink"
                  )}
                >
                  全部学期
                </button>
                {termOptions.map((term) => (
                  <button
                    key={term.id}
                    type="button"
                    aria-pressed={filters.termId === term.id}
                    onClick={() =>
                      setFilters((prev) => ({ ...prev, termId: term.id }))
                    }
                    className={cn(
                      "min-h-11 min-w-11 border px-3 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
                      filters.termId === term.id
                        ? "border-ink bg-ink text-paper"
                        : "border-line bg-paper text-ink/75 hover:border-ink/50 hover:text-ink"
                    )}
                  >
                    {term.label}
                  </button>
                ))}
              </div>
            </div>

            {/* 学院筛选 */}
            <div className="flex flex-wrap items-center gap-2">
              <span className="min-w-14 font-mono text-xs text-ink/70">学院</span>
              <div role="group" aria-label="按学院筛选" className="flex flex-wrap gap-2">
                <button
                  type="button"
                  aria-pressed={filters.collegeId === "all"}
                  onClick={() =>
                    setFilters((prev) => ({ ...prev, collegeId: "all" }))
                  }
                  className={cn(
                    "min-h-11 min-w-11 border px-3 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
                    filters.collegeId === "all"
                      ? "border-ink bg-ink text-paper"
                      : "border-line bg-paper text-ink/75 hover:border-ink/50 hover:text-ink"
                  )}
                >
                  全部学院
                </button>
                {collegeOptions.map((college) => (
                  <button
                    key={college.id}
                    type="button"
                    aria-pressed={filters.collegeId === college.id}
                    onClick={() =>
                      setFilters((prev) => ({ ...prev, collegeId: college.id }))
                    }
                    className={cn(
                      "min-h-11 min-w-11 border px-3 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
                      filters.collegeId === college.id
                        ? "border-ink bg-ink text-paper"
                        : "border-line bg-paper text-ink/75 hover:border-ink/50 hover:text-ink"
                    )}
                  >
                    {college.label}
                  </button>
                ))}
              </div>
            </div>

            {/* 审核状态筛选 */}
            <div className="flex flex-wrap items-center gap-2">
              <span className="min-w-14 font-mono text-xs text-ink/70">状态</span>
              <div
                role="group"
                aria-label="按审核状态筛选"
                className="flex flex-wrap gap-2"
              >
                {STATUS_FILTER_OPTIONS.map((option) => (
                  <button
                    key={option.value}
                    type="button"
                    aria-pressed={filters.status === option.value}
                    onClick={() =>
                      setFilters((prev) => ({ ...prev, status: option.value }))
                    }
                    className={cn(
                      "min-h-11 min-w-11 border px-3 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
                      filters.status === option.value
                        ? "border-ink bg-ink text-paper"
                        : "border-line bg-paper text-ink/75 hover:border-ink/50 hover:text-ink"
                    )}
                  >
                    {option.label}
                  </button>
                ))}
              </div>
            </div>
          </div>
        </section>

        {/* 筛选结果计数栏 */}
        <div className="mt-5 flex flex-wrap items-center justify-between gap-3">
          <p
            role="status"
            className="font-mono text-xs tabular-nums text-ink/70"
          >
            当前显示 {filteredCourses.length} / {courses.length} 门课程
          </p>

          {hasActiveFilter ? (
            <button
              type="button"
              onClick={resetFilters}
              className="inline-flex min-h-11 items-center border border-ink/40 bg-paper-raised px-3.5 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
            >
              清除筛选
            </button>
          ) : null}
        </div>

        {/* 课程范围墙网格 */}
        {filteredCourses.length === 0 ? (
          <section
            role="status"
            className="mt-4 border border-ink bg-paper-raised p-8 text-center md:p-12"
          >
            <p className="font-display text-xl font-bold text-ink">
              暂未收录符合条件的课程范围
            </p>
            <p className="mx-auto mt-2 max-w-md text-sm leading-6 text-ink/70">
              如果任课教师已在课堂公布本课程题型或复习章节，欢迎提交范围草稿，审核后将第一时间上墙共享。
            </p>
            <div className="mt-6 flex flex-wrap items-center justify-center gap-3">
              {hasActiveFilter ? (
                <button
                  type="button"
                  onClick={resetFilters}
                  className="inline-flex min-h-11 items-center border border-ink bg-paper px-5 font-mono text-xs font-medium text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  清除筛选
                </button>
              ) : null}
              <button
                type="button"
                onClick={() => openSubmitDrawer(null)}
                className="inline-flex min-h-11 items-center border border-ink bg-ink px-5 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                投稿补充课程范围
              </button>
            </div>
          </section>
        ) : (
          <section
            aria-label="课程考试范围列表"
            className="mt-4 grid grid-cols-1 items-start gap-5 lg:grid-cols-2"
          >
            {filteredCourses.map((course) => (
              <CourseScopeCard
                key={course.id}
                course={course}
                expanded={expandedIds.has(course.id)}
                onToggleExpand={() => toggleExpand(course.id)}
                onOpenSubmitForCourse={handleSubmitForCourse}
              />
            ))}
          </section>
        )}

        {/* 同学共建与审核流转说明 */}
        <section
          aria-labelledby="exam-scope-workflow-title"
          className="mt-12 border-t-2 border-ink pt-8 md:mt-16"
        >
          <div className="flex flex-col gap-3 md:flex-row md:items-end md:justify-between">
            <div>
              <p className="font-mono text-xs tracking-[0.16em] text-accent-text">
                WORKFLOW // REVIEW PIPELINE
              </p>
              <h2
                id="exam-scope-workflow-title"
                className="mt-1.5 font-display text-2xl font-bold tracking-tight text-ink md:text-3xl"
              >
                共建与审核流转
              </h2>
            </div>

            <button
              type="button"
              onClick={() => openSubmitDrawer(null)}
              className="inline-flex min-h-11 items-center self-start border border-ink bg-paper-raised px-4 font-mono text-xs font-medium text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring md:self-auto"
            >
              提交新课程范围 →
            </button>
          </div>

          <ol className="mt-6 grid grid-cols-1 gap-px border border-ink bg-ink md:grid-cols-3">
            {AUDIT_FLOW_STEPS.map((step) => (
              <li key={step.code} className="bg-paper-raised p-5">
                <p className="font-mono text-xs tracking-widest text-accent-text">
                  STEP {step.code}
                </p>
                <h3 className="mt-2 font-display text-lg font-bold text-ink">
                  {step.title}
                </h3>
                <p className="mt-2 text-sm leading-6 text-ink/75">
                  {step.detail}
                </p>
              </li>
            ))}
          </ol>
        </section>
      </main>

      <ExamScopeSubmissionDrawer
        open={drawerOpen}
        onOpenChange={setDrawerOpen}
        preset={drawerPreset}
        hint={drawerHint}
      />
    </SiteShell>
  );
}
