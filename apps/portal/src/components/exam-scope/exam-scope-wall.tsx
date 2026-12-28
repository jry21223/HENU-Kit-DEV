"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import BackLink from "@/components/back-link";
import { DisclosurePanel } from "@/components/disclosure-panel";
import { InviteCopyButton } from "@/components/invite-copy-button";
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
  EXAM_SCHEDULE_ITEMS,
  type ExamScheduleFilterCategory,
} from "@/data/exam-schedule";
import {
  buildFilterColleges,
  buildFilterTerms,
  fetchExamScopes,
} from "@/lib/exam-scope/api";
import { buildExamScopeInviteText } from "@/lib/share-invite";
import { cn } from "@/lib/cn";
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

function prefersReducedMotion(): boolean {
  if (typeof window === "undefined" || !window.matchMedia) return false;
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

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
  const [notesOpen, setNotesOpen] = useState(false);
  const [mobileFiltersOpen, setMobileFiltersOpen] = useState(false);
  const [coursesLoaded, setCoursesLoaded] = useState(false);
  const handledUrlParamsRef = useRef(false);
  const filterSectionRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const controller = new AbortController();
    void fetchExamScopes(controller.signal)
      .then(({ courses: liveCourses, source }) => {
        if (source === "live" && liveCourses.length > 0) {
          setCourses(liveCourses);
        }
      })
      .finally(() => {
        setCoursesLoaded(true);
      });
    return () => controller.abort();
  }, []);

  // 支持推广直达链接：?course=<slug> 展开并定位到课程，?submit=<slug> 自动打开投稿抽屉并预填
  useEffect(() => {
    if (handledUrlParamsRef.current || typeof window === "undefined") return;
    const params = new URLSearchParams(window.location.search);
    const submitParam = params.get("submit")?.trim();
    const courseParam = params.get("course")?.trim();
    if (!submitParam && !courseParam) {
      handledUrlParamsRef.current = true;
      return;
    }

    const findCourse = (slug: string) => courses.find((c) => c.id === slug);
    const targetSlug = submitParam || courseParam || "";
    const matched = targetSlug ? findCourse(targetSlug) : undefined;

    // 若未命中默认课程且在线课程尚未返回，先等一次加载完成再处理
    if (!matched && !coursesLoaded && !["1", "true", "new"].includes(targetSlug)) {
      return;
    }

    handledUrlParamsRef.current = true;

    const timer = window.setTimeout(() => {
      if (submitParam) {
        if (matched) {
          setDrawerPreset({
            targetSlug: matched.id,
            termLabel: matched.termLabel,
            collegeName: matched.collegeName,
            courseName: matched.courseName,
          });
          setDrawerHint(
            `你正在通过同学分享链接补充「${matched.courseName}」，核实后将同步至期末范围墙。`
          );
        } else {
          setDrawerPreset(null);
          setDrawerHint(undefined);
        }
        setDrawerOpen(true);
        params.delete("submit");
        const nextSearch = params.toString();
        window.history.replaceState(
          null,
          "",
          nextSearch ? `/exam-scope?${nextSearch}` : "/exam-scope"
        );
        return;
      }

      if (courseParam && matched) {
        setFilters(DEFAULT_FILTERS);
        setExpandedIds((prev) => {
          if (prev.has(matched.id)) return prev;
          const next = new Set(prev);
          next.add(matched.id);
          return next;
        });
        window.requestAnimationFrame(() => {
          const el = document.getElementById(`exam-scope-card-${matched.id}`);
          el?.scrollIntoView({
            behavior: prefersReducedMotion() ? "auto" : "smooth",
            block: "start",
          });
        });
      }
    }, 0);

    return () => window.clearTimeout(timer);
  }, [courses, coursesLoaded]);

  const termOptions = useMemo(() => buildFilterTerms(courses), [courses]);
  const collegeOptions = useMemo(() => buildFilterColleges(courses), [courses]);
  const collegeCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const course of courses) {
      counts.set(course.collegeId, (counts.get(course.collegeId) ?? 0) + 1);
    }
    return collegeOptions.map((college) => ({
      ...college,
      count: counts.get(college.id) ?? 0,
    }));
  }, [collegeOptions, courses]);
  const availableCourseSlugs = useMemo(
    () => new Set(courses.map((course) => course.id)),
    [courses]
  );
  const summary = useMemo(() => getExamScopeSummary(courses), [courses]);
  const filteredCourses = useMemo(
    () => filterExamScopeCourses(courses, filters),
    [courses, filters]
  );

  const activeFilterCount =
    (filters.termId !== "all" ? 1 : 0) +
    (filters.collegeId !== "all" ? 1 : 0) +
    (filters.courseId !== "all" ? 1 : 0) +
    (filters.status !== "all" ? 1 : 0);
  const hasActiveFilter = activeFilterCount > 0 || filters.query.trim().length > 0;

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
          el.scrollIntoView({
            behavior: prefersReducedMotion() ? "auto" : "smooth",
            block: "start",
          });
          window.history.replaceState(null, "", `#exam-scope-card-${slug}`);
        }
      });
    }
  };

  const handleCollegeCoverageClick = (collegeId: string, label: string, count: number) => {
    if (count === 0) {
      openSubmitDrawer(
        { termLabel: "2026 冬", collegeName: "其他学院" },
        `目前「${label}」暂无收录，欢迎提交本学院已核实的期末题型与复习章节，审核后将上墙共享。`
      );
      return;
    }
    setFilters((prev) => ({
      ...prev,
      collegeId: prev.collegeId === collegeId ? "all" : collegeId,
    }));
    if (typeof window !== "undefined") {
      window.requestAnimationFrame(() => {
        filterSectionRef.current?.scrollIntoView({
          behavior: prefersReducedMotion() ? "auto" : "smooth",
          block: "start",
        });
      });
    }
  };

  const getWallInviteText = () =>
    buildExamScopeInviteText({
      total: summary.total,
      verified: summary.verified,
      pendingReview: summary.pendingReview,
      collecting: summary.collecting,
      scheduleTotal: EXAM_SCHEDULE_ITEMS.length,
      origin: typeof window !== "undefined" ? window.location.origin : undefined,
    });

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
              className="inline-flex min-h-11 shrink-0 items-center gap-2 border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
            >
              <span aria-hidden="true" className="size-1.5 bg-accent" />
              <span>投稿范围</span>
            </button>
          </div>
        </header>
      }
    >
      <main className="mx-auto w-full max-w-site px-5 pt-5 pb-16 md:px-8 md:pt-12 md:pb-24">
        {/* 瑞士编辑报头区：手机首屏 3 秒看懂「现在有什么 · 缺什么 · 1 步参与」 */}
        <section
          aria-labelledby="exam-scope-title"
          className="border-b-2 border-ink pb-4 md:pb-7"
        >
          <div className="flex flex-col gap-4 lg:flex-row lg:items-end lg:justify-between lg:gap-6">
            <div className="max-w-3xl">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="font-mono text-xs tracking-[0.16em] text-accent-text">
                  HENU KIT // EXAM SCOPE
                </p>
                <span className="font-mono text-xs tabular-nums text-ink/60 md:hidden">
                  更新 {formatExamScopeDate(summary.latestUpdatedAt)}
                </span>
              </div>
              <h1
                id="exam-scope-title"
                className="mt-1.5 font-display text-3xl leading-tight font-bold tracking-tight text-ink md:mt-2 md:text-5xl"
              >
                期末范围墙
              </h1>
              <p className="mt-1.5 text-sm leading-6 text-ink/75 md:mt-2.5 md:text-base md:leading-7">
                按学院查阅题型分值、重点章节与不考项。
              </p>
            </div>

            <dl className="grid grid-cols-4 gap-px border border-ink bg-ink lg:shrink-0">
              {[
                { label: "收录课程", value: String(summary.total).padStart(2, "0"), accent: false },
                { label: "已核实", value: String(summary.verified).padStart(2, "0"), accent: false },
                { label: "待复核", value: String(summary.pendingReview).padStart(2, "0"), accent: false },
                { label: "待补充", value: String(summary.collecting).padStart(2, "0"), accent: true },
              ].map((metric) => (
                <div
                  key={metric.label}
                  className="bg-paper-raised px-2.5 py-2 md:px-4 md:py-3"
                >
                  <dt className="whitespace-nowrap font-mono text-xs text-ink/65">
                    {metric.label}
                  </dt>
                  <dd
                    className={cn(
                      "mt-0.5 font-mono text-lg font-bold tabular-nums md:mt-1 md:text-xl",
                      metric.accent ? "text-accent-text" : "text-ink"
                    )}
                  >
                    {metric.value}
                  </dd>
                </div>
              ))}
            </dl>
          </div>

          {/* 学院覆盖与缺口一览（点击已覆盖学院直达筛选，点击空白缺口直达投稿） */}
          <div
            aria-label="学院覆盖与缺口"
            className="mt-3.5 grid grid-cols-1 gap-2 sm:grid-cols-3 md:mt-4"
          >
            {collegeCounts.map((item) => {
              const isGap = item.count === 0;
              const isSelected = filters.collegeId === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() =>
                    handleCollegeCoverageClick(item.id, item.label, item.count)
                  }
                  className={cn(
                    "group flex min-h-11 items-center justify-between gap-2 border px-3 py-2 text-left transition-[transform,color,background-color,border-color] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100",
                    isGap
                      ? "border-dashed border-accent-text bg-accent/5 text-ink hover:border-ink hover:bg-ink hover:text-paper"
                      : isSelected
                        ? "border-ink bg-ink text-paper"
                        : "border-line bg-paper-raised text-ink hover:border-ink"
                  )}
                >
                  <span className="min-w-0 truncate text-xs font-medium">
                    {item.shortLabel}
                  </span>
                  <span
                    className={cn(
                      "shrink-0 whitespace-nowrap font-mono text-xs tabular-nums",
                      isGap
                        ? "font-medium text-accent-text group-hover:text-accent"
                        : isSelected
                          ? "text-accent"
                          : "text-ink/70"
                    )}
                  >
                    {isGap ? "待补充 →" : `${item.count} 门`}
                  </span>
                </button>
              );
            })}
          </div>

          {/* 主行动栏：1 步投稿 / 一键复制邀请 */}
          <div className="mt-3 flex flex-wrap items-center gap-2 md:mt-4">
            <button
              type="button"
              onClick={() => openSubmitDrawer(null)}
              className="inline-flex min-h-11 flex-1 items-center justify-center gap-2 border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 sm:flex-none"
            >
              <span aria-hidden="true" className="size-1.5 bg-accent" />
              <span>补充范围 / 纠错</span>
            </button>
            <InviteCopyButton
              getText={getWallInviteText}
              idleLabel="邀请同学共建"
              className="flex-1 sm:flex-none"
            />
            <a
              href="#exam-scope-filter"
              className="hidden min-h-11 items-center border border-line bg-paper-raised px-3.5 font-mono text-xs text-ink/80 transition-[transform,color,border-color] duration-150 ease-out hover:border-ink hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 sm:inline-flex"
            >
              跳至课程范围 ↓
            </a>
          </div>

          {/* 1 行核心提示 + 可展开说明与口径 */}
          <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-l-2 border-accent bg-paper-raised px-3 py-1.5 md:px-4">
            <p className="text-xs leading-5 text-ink/75">
              同学课堂整理汇总，非官方考试通知。
            </p>
            <button
              type="button"
              aria-expanded={notesOpen}
              aria-controls="exam-scope-notes-panel"
              onClick={() => setNotesOpen((prev) => !prev)}
              className="inline-flex min-h-11 shrink-0 items-center gap-1 px-1.5 font-mono text-xs text-accent-text transition-colors hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
            >
              <span>{notesOpen ? "收起说明" : "查看说明与口径"}</span>
              <span aria-hidden="true">{notesOpen ? "▴" : "▾"}</span>
            </button>
          </div>
          <DisclosurePanel id="exam-scope-notes-panel" open={notesOpen}>
            <div className="border-x border-b border-line bg-paper-raised px-4 py-3 text-xs leading-6 text-ink/75">
              <p>
                以下内容由同学根据课堂说明整理汇总，非河南大学及各学院官方考试通知；不同教学班进度可能不同，标有「待复核」的内容请勿作为删减复习范围的依据。
              </p>
              <p className="mt-1 font-mono text-xs tabular-nums text-ink/65">
                最近更新：{formatExamScopeDate(summary.latestUpdatedAt)}
              </p>
            </div>
          </DisclosurePanel>
        </section>

        {/* 2026-2027-1 期末考期速查 */}
        <ExamScheduleSection
          availableCourseSlugs={availableCourseSlugs}
          onJumpToCourse={handleJumpToCourse}
          onOpenScheduleSubmit={handleOpenScheduleSubmit}
        />

        {/* 多维筛选面板（桌面默认展开，手机端按需折叠展开并显示计数） */}
        <section
          id="exam-scope-filter"
          ref={filterSectionRef}
          role="search"
          aria-label="期末范围筛选"
          tabIndex={-1}
          className="mt-6 scroll-mt-20 border border-ink bg-paper-raised p-3.5 focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring md:mt-10 md:p-5"
        >
          <div className="grid grid-cols-1 gap-3 md:grid-cols-[1fr_240px] md:gap-4">
            <div>
              <label
                htmlFor="exam-scope-query"
                className="mb-1 block font-mono text-xs text-ink/75 md:mb-1.5"
              >
                关键词检索（课程 / 章节 / 考点 / 不考项）
              </label>
              <div className="flex items-stretch gap-2">
                <input
                  id="exam-scope-query"
                  type="search"
                  value={filters.query}
                  onChange={(e) =>
                    setFilters((prev) => ({ ...prev, query: e.target.value }))
                  }
                  placeholder="如：数据结构 / B+树 / 论述"
                  className="min-h-11 min-w-0 flex-1 border border-ink/30 bg-paper px-3 font-mono text-sm text-ink outline-none placeholder:text-ink/60 focus:border-focus-ring"
                />
                <button
                  type="button"
                  aria-expanded={mobileFiltersOpen}
                  aria-controls="exam-scope-filter-controls"
                  onClick={() => setMobileFiltersOpen((prev) => !prev)}
                  className={cn(
                    "inline-flex min-h-11 shrink-0 items-center gap-1.5 border px-3 font-mono text-xs font-medium transition-[transform,color,background-color,border-color] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:hidden",
                    mobileFiltersOpen || activeFilterCount > 0
                      ? "border-ink bg-ink text-paper"
                      : "border-ink/40 bg-paper text-ink"
                  )}
                >
                  <span>筛选</span>
                  {activeFilterCount > 0 ? (
                    <span className="tabular-nums text-accent">
                      {activeFilterCount}
                    </span>
                  ) : null}
                  <span aria-hidden="true">{mobileFiltersOpen ? "▴" : "▾"}</span>
                </button>
              </div>
            </div>

            <div className="hidden md:block">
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

          <div
            id="exam-scope-filter-controls"
            className={cn(
              "grid transition-[grid-template-rows,opacity] duration-200 ease-out motion-reduce:transition-none md:grid-rows-[1fr] md:opacity-100",
              mobileFiltersOpen
                ? "grid-rows-[1fr] opacity-100"
                : "grid-rows-[0fr] opacity-0"
            )}
          >
            <div
              className={cn(
                "overflow-hidden transition-[visibility] duration-200 motion-reduce:transition-none md:visible",
                mobileFiltersOpen ? "visible" : "invisible"
              )}
            >
              <div className="mt-4 space-y-3 border-t border-line pt-4">
                {/* 学院筛选（高频操作置顶，方便 P3 一键切换） */}
                <div className="flex flex-wrap items-center gap-2">
                  <span className="min-w-12 font-mono text-xs text-ink/70">学院</span>
                  <div
                    role="group"
                    aria-label="按学院筛选"
                    className="flex flex-wrap gap-2"
                  >
                    <button
                      type="button"
                      aria-pressed={filters.collegeId === "all"}
                      onClick={() =>
                        setFilters((prev) => ({ ...prev, collegeId: "all" }))
                      }
                      className={cn(
                        "min-h-11 min-w-11 border px-3 font-mono text-xs transition-[transform,color,background-color,border-color] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100",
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
                          "min-h-11 min-w-11 border px-3 font-mono text-xs transition-[transform,color,background-color,border-color] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100",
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
                  <span className="min-w-12 font-mono text-xs text-ink/70">状态</span>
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
                          "min-h-11 min-w-11 border px-3 font-mono text-xs transition-[transform,color,background-color,border-color] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100",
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

                {/* 学期筛选 */}
                <div className="flex flex-wrap items-center gap-2">
                  <span className="min-w-12 font-mono text-xs text-ink/70">学期</span>
                  <div
                    role="group"
                    aria-label="按学期筛选"
                    className="flex flex-wrap gap-2"
                  >
                    <button
                      type="button"
                      aria-pressed={filters.termId === "all"}
                      onClick={() =>
                        setFilters((prev) => ({ ...prev, termId: "all" }))
                      }
                      className={cn(
                        "min-h-11 min-w-11 border px-3 font-mono text-xs transition-[transform,color,background-color,border-color] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100",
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
                          "min-h-11 min-w-11 border px-3 font-mono text-xs transition-[transform,color,background-color,border-color] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100",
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
              </div>
            </div>
          </div>
        </section>

        {/* 筛选结果计数栏 */}
        <div className="mt-4 flex flex-wrap items-center justify-between gap-2 md:mt-5">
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
              className="inline-flex min-h-11 items-center border border-ink/40 bg-paper-raised px-3.5 font-mono text-xs text-ink transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-ink hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
            >
              清除筛选
            </button>
          ) : null}
        </div>

        {/* 课程范围墙网格 */}
        {filteredCourses.length === 0 ? (
          <section
            role="status"
            className="mt-4 border border-ink bg-paper-raised p-7 text-center md:p-12"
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
                  className="inline-flex min-h-11 items-center border border-ink bg-paper px-5 font-mono text-xs font-medium text-ink transition-[transform,color,background-color,border-color] duration-150 ease-out hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                >
                  清除筛选
                </button>
              ) : null}
              <button
                type="button"
                onClick={() => openSubmitDrawer(null)}
                className="inline-flex min-h-11 items-center border border-ink bg-ink px-5 font-mono text-xs font-medium text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
              >
                投稿补充课程范围
              </button>
            </div>
          </section>
        ) : (
          <section
            aria-label="课程考试范围列表"
            className="mt-3 grid grid-cols-1 items-start gap-4 md:mt-4 md:gap-5 lg:grid-cols-2"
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
          className="mt-10 border-t-2 border-ink pt-7 md:mt-16 md:pt-8"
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
              className="inline-flex min-h-11 items-center self-start border border-ink bg-paper-raised px-4 font-mono text-xs font-medium text-ink transition-[transform,color,background-color,border-color] duration-150 ease-out hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:self-auto"
            >
              提交新课程范围 →
            </button>
          </div>

          <ol className="mt-5 grid grid-cols-1 gap-px border border-ink bg-ink md:mt-6 md:grid-cols-3">
            {AUDIT_FLOW_STEPS.map((step) => (
              <li key={step.code} className="bg-paper-raised p-4 md:p-5">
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
