"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import BackLink from "@/components/back-link";
import { DisclosurePanel } from "@/components/disclosure-panel";
import { InviteCopyButton } from "@/components/invite-copy-button";
import SiteShell from "@/components/site-shell";
import {
  EXAM_SCOPE_COURSES,
  buildExamScopeCollegeWalls,
  buildExamScopeGradeOptions,
  formatExamScopeDate,
  getExamScopeSummary,
  groupCoursesByGrade,
  isValidExamScopeGrade,
  type ExamScopeCollegeWallEntry,
  type ExamScopeCourse,
  type ExamScopeGrade,
} from "@/data/exam-scope";
import {
  EXAM_SCHEDULE_ITEMS,
  EXAM_SCHEDULE_TERM_LABEL,
  type ExamScheduleFilterCategory,
} from "@/data/exam-schedule";
import { fetchExamScopes } from "@/lib/exam-scope/api";
import { buildExamScopeInviteText } from "@/lib/share-invite";
import { CollegeWallGrid } from "./college-wall-grid";
import { CourseScopeDetail, CourseScopeSummaryRow } from "./course-scope-card";
import { ExamScheduleSection } from "./exam-schedule-section";
import { GradeFilterBar } from "./grade-filter-bar";
import {
  ExamScopeSubmissionDrawer,
  type SubmissionPreset,
} from "./submission-drawer";

type WallViewLevel = "wall" | "college" | "course";

type WallNavState = {
  level: WallViewLevel;
  collegeId: string | null;
  courseId: string | null;
  direction: "none" | "forward" | "back";
  transitionKey: number;
};

const AUDIT_FLOW_STEPS = [
  {
    code: "01",
    title: "同学提交范围",
    detail:
      "按课程填写题型分值、重点章节与不考提示，自动拦截个人隐私与联系方式。",
  },
  {
    code: "02",
    title: "人工交叉核实",
    detail:
      "核对课堂说明与教学班差异，区分「已核实」与「待复核」口径，避免误删考点。",
  },
  {
    code: "03",
    title: "上墙公开查阅",
    detail:
      "核实后同步至期末范围墙并标注更新日期，同课同学可直达资料库与题库复习。",
  },
] as const;

function prefersReducedMotion(): boolean {
  if (typeof window === "undefined" || !window.matchMedia) return false;
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function updateWallHistoryUrl(
  level: WallViewLevel,
  collegeId: string | null,
  courseId: string | null,
  grade: ExamScopeGrade | "all"
) {
  if (typeof window === "undefined") return;
  const params = new URLSearchParams(window.location.search);
  params.delete("course");
  params.delete("college");
  params.delete("grade");
  if (grade !== "all" && level !== "course") {
    params.set("grade", grade);
  }
  if (level === "course" && courseId) {
    params.set("course", courseId);
  } else if (level === "college" && collegeId) {
    params.set("college", collegeId);
  }
  const qs = params.toString();
  const nextUrl = qs ? `/exam-scope?${qs}` : "/exam-scope";
  window.history.replaceState(null, "", nextUrl);
}

export default function ExamScopeWall({
  initialCourses,
}: {
  initialCourses?: readonly ExamScopeCourse[];
} = {}) {
  const [courses, setCourses] = useState<readonly ExamScopeCourse[]>(() =>
    initialCourses && initialCourses.length > 0
      ? initialCourses
      : EXAM_SCOPE_COURSES
  );
  const [nav, setNav] = useState<WallNavState>({
    level: "wall",
    collegeId: null,
    courseId: null,
    direction: "none",
    transitionKey: 0,
  });
  const [selectedGrade, setSelectedGrade] = useState<ExamScopeGrade | "all">(
    "all"
  );
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerPreset, setDrawerPreset] = useState<SubmissionPreset | null>(
    null
  );
  const [drawerHint, setDrawerHint] = useState<string | undefined>(undefined);
  const [scheduleOpen, setScheduleOpen] = useState(false);
  const [notesOpen, setNotesOpen] = useState(false);
  const [coursesLoaded, setCoursesLoaded] = useState(false);
  const handledUrlParamsRef = useRef(false);
  const stageTopRef = useRef<HTMLDivElement>(null);
  const scheduleContainerRef = useRef<HTMLDivElement>(null);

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

  const gradeOptions = useMemo(
    () => buildExamScopeGradeOptions(courses),
    [courses]
  );

  const gradeFilteredCourses = useMemo(
    () =>
      selectedGrade === "all"
        ? courses
        : courses.filter((course) => course.grade === selectedGrade),
    [courses, selectedGrade]
  );

  const allCollegeWalls = useMemo(
    () => buildExamScopeCollegeWalls(courses),
    [courses]
  );
  const collegeWalls = useMemo(
    () => buildExamScopeCollegeWalls(gradeFilteredCourses),
    [gradeFilteredCourses]
  );
  const summary = useMemo(
    () => getExamScopeSummary(gradeFilteredCourses),
    [gradeFilteredCourses]
  );
  const fullSummary = useMemo(() => getExamScopeSummary(courses), [courses]);
  const availableCourseSlugs = useMemo(
    () => new Set(courses.map((course) => course.id)),
    [courses]
  );

  const activeCollegeFull = useMemo(
    () =>
      nav.collegeId
        ? allCollegeWalls.find((item) => item.id === nav.collegeId) ?? null
        : null,
    [allCollegeWalls, nav.collegeId]
  );

  const activeCollege = useMemo(
    () =>
      nav.collegeId
        ? collegeWalls.find((item) => item.id === nav.collegeId) ??
          activeCollegeFull
        : null,
    [activeCollegeFull, collegeWalls, nav.collegeId]
  );

  const activeCollegeGradeOptions = useMemo(
    () =>
      activeCollegeFull
        ? buildExamScopeGradeOptions(activeCollegeFull.courses)
        : [],
    [activeCollegeFull]
  );

  const activeCollegeGradeGroups = useMemo(
    () =>
      activeCollege ? groupCoursesByGrade(activeCollege.courses) : [],
    [activeCollege]
  );

  const activeCourse = useMemo(
    () =>
      nav.courseId
        ? courses.find((course) => course.id === nav.courseId) ?? null
        : null,
    [courses, nav.courseId]
  );

  const scrollToStageTop = useCallback(() => {
    if (typeof window === "undefined") return;
    window.requestAnimationFrame(() => {
      if (window.scrollY > 40) {
        window.scrollTo({
          top: 0,
          behavior: prefersReducedMotion() ? "auto" : "smooth",
        });
      }
      stageTopRef.current?.focus({ preventScroll: true });
    });
  }, []);

  const handleSelectGrade = useCallback(
    (grade: ExamScopeGrade | "all") => {
      setSelectedGrade(grade);
      updateWallHistoryUrl(nav.level, nav.collegeId, nav.courseId, grade);
    },
    [nav.collegeId, nav.courseId, nav.level]
  );

  const goToWall = useCallback(() => {
    setNav((prev) => ({
      level: "wall",
      collegeId: null,
      courseId: null,
      direction: prev.level === "wall" ? "none" : "back",
      transitionKey: prev.transitionKey + 1,
    }));
    updateWallHistoryUrl("wall", null, null, selectedGrade);
    scrollToStageTop();
  }, [scrollToStageTop, selectedGrade]);

  const goToCollege = useCallback(
    (collegeId: string, direction: "forward" | "back" = "forward") => {
      setNav((prev) => ({
        level: "college",
        collegeId,
        courseId: null,
        direction,
        transitionKey: prev.transitionKey + 1,
      }));
      updateWallHistoryUrl("college", collegeId, null, selectedGrade);
      scrollToStageTop();
    },
    [scrollToStageTop, selectedGrade]
  );

  const goToCourse = useCallback(
    (course: ExamScopeCourse) => {
      setNav((prev) => ({
        level: "course",
        collegeId: course.collegeId,
        courseId: course.id,
        direction: "forward",
        transitionKey: prev.transitionKey + 1,
      }));
      updateWallHistoryUrl("course", course.collegeId, course.id, selectedGrade);
      scrollToStageTop();
    },
    [scrollToStageTop, selectedGrade]
  );

  // 支持直达链接：?grade=<grade> / ?course=<slug> / ?college=<id> / ?submit=<slug|collegeId|1>
  useEffect(() => {
    if (handledUrlParamsRef.current || typeof window === "undefined") return;
    const params = new URLSearchParams(window.location.search);
    const submitParam = params.get("submit")?.trim();
    const courseParam = params.get("course")?.trim();
    const collegeParam = params.get("college")?.trim();
    const gradeParam = params.get("grade")?.trim().toLowerCase();

    if (!submitParam && !courseParam && !collegeParam && !gradeParam) {
      handledUrlParamsRef.current = true;
      return;
    }

    const matchedCourse = (slug: string) =>
      courses.find((c) => c.id === slug);
    const matchedCollege = (id: string) =>
      allCollegeWalls.find(
        (item) => item.id === id || item.label === id || item.shortLabel === id
      );

    const submitCourse = submitParam ? matchedCourse(submitParam) : undefined;
    const submitCollege = submitParam
      ? matchedCollege(submitParam)
      : undefined;
    const directCourse = courseParam ? matchedCourse(courseParam) : undefined;
    const directCollege = collegeParam
      ? matchedCollege(collegeParam)
      : undefined;

    const needsWait =
      !coursesLoaded &&
      ((submitParam &&
        !submitCourse &&
        !submitCollege &&
        !["1", "true", "new"].includes(submitParam)) ||
        (courseParam && !directCourse) ||
        (collegeParam && !directCollege));

    if (needsWait) return;

    const timer = window.setTimeout(() => {
      handledUrlParamsRef.current = true;
      if (gradeParam && isValidExamScopeGrade(gradeParam)) {
        setSelectedGrade(gradeParam);
      }
      if (submitParam) {
        if (submitCourse) {
          setNav((prev) => ({
            level: "course",
            collegeId: submitCourse.collegeId,
            courseId: submitCourse.id,
            direction: "none",
            transitionKey: prev.transitionKey + 1,
          }));
          setDrawerPreset({
            targetSlug: submitCourse.id,
            termLabel: submitCourse.termLabel,
            collegeName: submitCourse.collegeName,
            courseName: submitCourse.courseName,
          });
          setDrawerHint(
            `你正在通过同学分享链接补充「${submitCourse.courseName}」，核实后将同步至期末范围墙。`
          );
        } else if (submitCollege) {
          setDrawerPreset({
            termLabel: "2026 冬",
            collegeName: submitCollege.submissionLabel,
          });
          setDrawerHint(
            `如果你正在学「${submitCollege.shortLabel}」的课，欢迎一起补充题型、重点章节或不考项。`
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

      if (directCourse) {
        setNav((prev) => ({
          level: "course",
          collegeId: directCourse.collegeId,
          courseId: directCourse.id,
          direction: "forward",
          transitionKey: prev.transitionKey + 1,
        }));
        return;
      }

      if (directCollege) {
        setNav((prev) => ({
          level: "college",
          collegeId: directCollege.id,
          courseId: null,
          direction: "forward",
          transitionKey: prev.transitionKey + 1,
        }));
      }
    }, 0);

    return () => window.clearTimeout(timer);
  }, [allCollegeWalls, courses, coursesLoaded]);

  // 键盘 Escape 快速返回上一层级（抽屉关闭且焦点不在输入控件上）
  useEffect(() => {
    if (nav.level === "wall" || drawerOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      const target = event.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.tagName === "SELECT" ||
          target.isContentEditable)
      ) {
        return;
      }
      if (nav.level === "course" && nav.collegeId) {
        goToCollege(nav.collegeId, "back");
      } else {
        goToWall();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [drawerOpen, goToCollege, goToWall, nav.collegeId, nav.level]);

  const openSubmitDrawer = (
    preset: SubmissionPreset | null = null,
    hint?: string
  ) => {
    setDrawerPreset(preset);
    setDrawerHint(hint);
    setDrawerOpen(true);
  };

  const handleSelectCollege = (entry: ExamScopeCollegeWallEntry) => {
    goToCollege(entry.id, "forward");
  };

  const handleSelectBlankCollege = (entry: ExamScopeCollegeWallEntry) => {
    openSubmitDrawer(
      {
        termLabel: "2026 冬",
        collegeName: entry.submissionLabel,
      },
      `如果你正在学「${entry.shortLabel}」的课，欢迎一起补充题型、重点章节或不考项。`
    );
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
      "如果你有其他院系考试时间、考期勘误或范围线索，欢迎一起补充，审核后同步上墙。"
    );
  };

  const handleJumpToCourseFromSchedule = (slug: string) => {
    const target = courses.find((item) => item.id === slug);
    if (!target) return;
    goToCourse(target);
  };

  const handleToggleSchedule = () => {
    setScheduleOpen((prev) => {
      const next = !prev;
      if (next && typeof window !== "undefined") {
        window.setTimeout(() => {
          scheduleContainerRef.current?.scrollIntoView({
            behavior: prefersReducedMotion() ? "auto" : "smooth",
            block: "nearest",
          });
        }, 120);
      }
      return next;
    });
  };

  const getWallInviteText = () =>
    buildExamScopeInviteText({
      total: fullSummary.total,
      verified: fullSummary.verified,
      pendingReview: fullSummary.pendingReview,
      inferred: fullSummary.inferred,
      collecting: fullSummary.collecting,
      scheduleTotal: EXAM_SCHEDULE_ITEMS.length,
      origin: typeof window !== "undefined" ? window.location.origin : undefined,
    });

  const stageMotionClass =
    nav.direction === "forward"
      ? "wall-stage-forward"
      : nav.direction === "back"
        ? "wall-stage-back"
        : "";

  const currentLevel: WallViewLevel =
    nav.level === "course" && activeCourse
      ? "course"
      : nav.level === "college" && activeCollege
        ? "college"
        : "wall";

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
              className="wall-btn inline-flex min-h-11 shrink-0 items-center gap-2 border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
            >
              <span aria-hidden="true" className="size-1.5 bg-accent" />
              <span>投稿 / 补充</span>
            </button>
          </div>
        </header>
      }
    >
      <main className="mx-auto w-full max-w-site px-5 pt-4 pb-14 md:px-8 md:pt-10 md:pb-20">
        <div
          ref={stageTopRef}
          tabIndex={-1}
          key={`${currentLevel}-${nav.collegeId ?? "root"}-${nav.courseId ?? "none"}-${nav.transitionKey}`}
          className={`outline-none ${stageMotionClass}`}
        >
          {/* 一级：学院分块范围墙 */}
          {currentLevel === "wall" ? (
            <>
              <section
                aria-labelledby="exam-scope-title"
                className="border-b border-ink pb-3.5 md:pb-5"
              >
                <div className="flex flex-col gap-2 md:flex-row md:items-end md:justify-between md:gap-6">
                  <div>
                    <p className="font-mono text-xs text-accent-text">
                      <span className="tracking-[0.16em]">
                        HENU KIT // EXAM SCOPE
                      </span>
                    </p>
                    <h1
                      id="exam-scope-title"
                      className="mt-1 font-display text-3xl leading-tight font-bold tracking-tight text-ink md:mt-1.5 md:text-5xl"
                    >
                      期末范围墙
                    </h1>
                    <p className="mt-1 text-sm leading-6 text-ink/75 md:mt-1.5 md:text-base">
                      按学院与年级整理题型、重点与考期，虚线标注明往年真题推断。
                    </p>
                  </div>

                  <p className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-mono text-xs tabular-nums text-ink/70 md:shrink-0 md:pb-1">
                    <span>{summary.total} 门课程</span>
                    <span aria-hidden="true" className="text-ink/35">
                      ·
                    </span>
                    <span>{summary.verified} 已核实</span>
                    <span aria-hidden="true" className="text-ink/35">
                      ·
                    </span>
                    <span>{summary.pendingReview} 待复核</span>
                    {summary.inferred > 0 ? (
                      <>
                        <span aria-hidden="true" className="text-ink/35">
                          ·
                        </span>
                        <span>{summary.inferred} 往年推断</span>
                      </>
                    ) : null}
                    {summary.collecting > 0 ? (
                      <>
                        <span aria-hidden="true" className="text-ink/35">
                          ·
                        </span>
                        <span>{summary.collecting} 补充中</span>
                      </>
                    ) : null}
                  </p>
                </div>

                <div className="mt-3 md:mt-4">
                  <GradeFilterBar
                    options={gradeOptions}
                    selected={selectedGrade}
                    onSelect={handleSelectGrade}
                  />
                </div>
              </section>

              <CollegeWallGrid
                entries={collegeWalls}
                onSelectCollege={handleSelectCollege}
                onSelectBlankCollege={handleSelectBlankCollege}
              />

              {/* 底部极简次级入口：考期速查抽屉 / 邀请同学共建 / 说明与口径 */}
              <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-line pt-3.5 md:mt-6 md:pt-5">
                <button
                  type="button"
                  aria-expanded={scheduleOpen}
                  aria-controls="exam-schedule-disclosure"
                  onClick={handleToggleSchedule}
                  className="wall-btn group inline-flex min-h-11 w-full items-center justify-between gap-2 border border-ink bg-paper-raised px-3.5 font-mono text-xs font-medium text-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 sm:w-auto sm:justify-start md:px-4"
                >
                  <span>考期速查（{EXAM_SCHEDULE_TERM_LABEL}）</span>
                  <span className="inline-flex items-center gap-1.5">
                    <span className="tabular-nums text-accent-text group-hover:text-accent">
                      {EXAM_SCHEDULE_ITEMS.length} 场
                    </span>
                    <span aria-hidden="true">{scheduleOpen ? "▴" : "▾"}</span>
                  </span>
                </button>

                <div className="flex flex-wrap items-center gap-2">
                  <InviteCopyButton
                    getText={getWallInviteText}
                    idleLabel="邀请同学共建"
                    variant="subtle"
                  />
                  <button
                    type="button"
                    aria-expanded={notesOpen}
                    aria-controls="exam-scope-notes-panel"
                    onClick={() => setNotesOpen((prev) => !prev)}
                    className="wall-btn inline-flex min-h-11 items-center gap-1 border border-transparent px-2.5 font-mono text-xs text-ink/70 hover:border-line hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                  >
                    <span>说明与口径</span>
                    <span aria-hidden="true">{notesOpen ? "▴" : "▾"}</span>
                  </button>
                </div>
              </div>

              <DisclosurePanel id="exam-scope-notes-panel" open={notesOpen}>
                <div className="mt-3 space-y-4 border border-line bg-paper-raised p-4 text-xs leading-6 text-ink/75 md:p-5">
                  <div className="flex flex-wrap items-baseline justify-between gap-2 border-b border-line pb-3">
                    <p className="max-w-3xl">
                      以下内容包含同学根据课堂说明整理汇总的课程范围，以及标有「往年推断」虚线框的往年真题统计推断，均非河南大学及各学院官方考试通知；不同教学班进度与删减可能不同，请以教务系统与任课教师最新通知为准。
                    </p>
                    <span className="shrink-0 font-mono text-xs tabular-nums text-ink/60">
                      更新 {formatExamScopeDate(summary.latestUpdatedAt)}
                    </span>
                  </div>

                  <div>
                    <p className="font-mono text-xs font-medium text-ink">
                      共建与审核流转
                    </p>
                    <ol className="mt-2.5 grid grid-cols-1 gap-px border border-line bg-line md:grid-cols-3">
                      {AUDIT_FLOW_STEPS.map((step) => (
                        <li key={step.code} className="bg-paper p-3">
                          <p className="font-mono text-xs tracking-widest text-accent-text">
                            {step.code}
                          </p>
                          <h3 className="mt-1 font-display text-sm font-bold text-ink">
                            {step.title}
                          </h3>
                          <p className="mt-1 text-xs leading-5 text-ink/70">
                            {step.detail}
                          </p>
                        </li>
                      ))}
                    </ol>
                  </div>
                </div>
              </DisclosurePanel>

              <div ref={scheduleContainerRef} className="scroll-mt-16">
                <DisclosurePanel
                  id="exam-schedule-disclosure"
                  open={scheduleOpen}
                >
                  <ExamScheduleSection
                    availableCourseSlugs={availableCourseSlugs}
                    onJumpToCourse={handleJumpToCourseFromSchedule}
                    onOpenScheduleSubmit={handleOpenScheduleSubmit}
                    onBackToWall={() => setScheduleOpen(false)}
                  />
                </DisclosurePanel>
              </div>
            </>
          ) : null}

          {/* 二级：学院课程列表 */}
          {currentLevel === "college" && activeCollege ? (
            <section aria-labelledby="exam-scope-college-title">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line pb-3">
                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    data-testid="back-to-wall-btn"
                    onClick={goToWall}
                    className="wall-btn inline-flex min-h-11 items-center gap-1.5 border border-ink bg-paper-raised px-3.5 font-mono text-xs font-medium text-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                  >
                    <span aria-hidden="true">←</span>
                    <span>返回学院墙</span>
                  </button>
                  <nav
                    aria-label="层级导航"
                    className="hidden items-center gap-1.5 font-mono text-xs text-ink/60 sm:flex"
                  >
                    <button
                      type="button"
                      onClick={goToWall}
                      className="min-h-11 px-1 hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
                    >
                      学院墙
                    </button>
                    <span aria-hidden="true">/</span>
                    <span className="text-ink">{activeCollege.shortLabel}</span>
                  </nav>
                </div>

                <button
                  type="button"
                  onClick={() => handleSelectBlankCollege(activeCollege)}
                  className="wall-btn inline-flex min-h-11 items-center border border-line bg-paper-raised px-3.5 font-mono text-xs font-medium text-accent-text hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                >
                  + 补充本学院课程
                </button>
              </div>

              <div className="mt-4 border-b border-ink pb-4 md:mt-5 md:pb-5">
                <p className="font-mono text-xs text-accent-text">
                  <span className="tracking-[0.16em]">COLLEGE</span>
                  <span aria-hidden="true" className="mx-1.5 text-ink/35">
                    /
                  </span>
                  <span>期末范围墙</span>
                </p>
                <div className="mt-1.5 flex flex-col gap-2 md:flex-row md:items-end md:justify-between">
                  <h1
                    id="exam-scope-college-title"
                    className="font-display text-3xl leading-tight font-bold text-ink md:text-4xl"
                  >
                    {activeCollege.label}
                  </h1>
                  <p className="font-mono text-xs tabular-nums text-ink/70">
                    {activeCollege.count} 门课程
                    {activeCollege.verifiedCount > 0
                      ? ` · ${activeCollege.verifiedCount} 已核实`
                      : ""}
                    {activeCollege.pendingCount > 0
                      ? ` · ${activeCollege.pendingCount} 待复核`
                      : ""}
                    {activeCollege.inferredCount > 0
                      ? ` · ${activeCollege.inferredCount} 往年推断`
                      : ""}
                    {activeCollege.collectingCount > 0
                      ? ` · ${activeCollege.collectingCount} 持续补充中`
                      : ""}
                  </p>
                </div>

                {activeCollegeGradeOptions.length > 2 ? (
                  <div className="mt-3 md:mt-4">
                    <GradeFilterBar
                      options={activeCollegeGradeOptions}
                      selected={selectedGrade}
                      onSelect={handleSelectGrade}
                      ariaLabel={`按年级筛选${activeCollege.shortLabel}课程`}
                      testId={`college-grade-filter-${activeCollege.id}`}
                    />
                  </div>
                ) : null}
              </div>

              {activeCollege.courses.length === 0 ? (
                <div className="mt-5 border border-dashed border-ink/35 bg-paper-raised p-7 text-center md:p-12">
                  <p className="font-display text-xl font-bold text-ink">
                    {selectedGrade !== "all"
                      ? "当前年级下该学院暂无收录课程"
                      : "这个学院暂未收录课程范围"}
                  </p>
                  <p className="mx-auto mt-2 max-w-md text-sm leading-6 text-ink/70">
                    如果你正在学「{activeCollege.shortLabel}
                    」的课，欢迎一起补充题型、重点章节或不考项。
                  </p>
                  <div className="mt-5 flex flex-wrap items-center justify-center gap-2.5">
                    {selectedGrade !== "all" ? (
                      <button
                        type="button"
                        onClick={() => handleSelectGrade("all")}
                        className="wall-btn inline-flex min-h-11 items-center border border-ink bg-ink px-5 font-mono text-xs font-medium text-paper hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                      >
                        查看该学院全部年级
                      </button>
                    ) : null}
                    <button
                      type="button"
                      onClick={() => handleSelectBlankCollege(activeCollege)}
                      className="wall-btn inline-flex min-h-11 items-center border border-ink bg-paper px-5 font-mono text-xs font-medium text-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                    >
                      去补充范围
                    </button>
                    <button
                      type="button"
                      onClick={goToWall}
                      className="wall-btn inline-flex min-h-11 items-center border border-line bg-paper px-5 font-mono text-xs font-medium text-ink/80 hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                    >
                      返回学院墙
                    </button>
                  </div>
                </div>
              ) : selectedGrade === "all" && activeCollegeGradeGroups.length > 1 ? (
                <div
                  data-testid={`college-course-list-${activeCollege.id}`}
                  className="mt-4 space-y-6 md:mt-6 md:space-y-7"
                >
                  {activeCollegeGradeGroups.map((group) => (
                    <section
                      key={group.grade}
                      aria-label={`${activeCollege.shortLabel}${group.label}课程`}
                      data-testid={`college-grade-group-${group.grade}`}
                      className="space-y-3 md:space-y-4"
                    >
                      <div className="flex items-baseline justify-between gap-2 border-b border-ink pb-1.5">
                        <h2 className="font-mono text-xs font-semibold text-ink">
                          {group.label}
                        </h2>
                        <span className="font-mono text-xs tabular-nums text-ink/70">
                          {group.courses.length} 门
                        </span>
                      </div>
                      <div className="grid grid-cols-1 gap-3 md:grid-cols-2 md:gap-4">
                        {group.courses.map((course, idx) => (
                          <CourseScopeSummaryRow
                            key={course.id}
                            course={course}
                            index={idx}
                            onSelectCourse={goToCourse}
                          />
                        ))}
                      </div>
                    </section>
                  ))}
                </div>
              ) : (
                <div
                  data-testid={`college-course-list-${activeCollege.id}`}
                  className="mt-4 grid grid-cols-1 gap-3 md:mt-5 md:grid-cols-2 md:gap-4"
                >
                  {activeCollege.courses.map((course, idx) => (
                    <CourseScopeSummaryRow
                      key={course.id}
                      course={course}
                      index={idx}
                      onSelectCourse={goToCourse}
                    />
                  ))}
                </div>
              )}
            </section>
          ) : null}

          {/* 三级：单门课程完整范围与考期防混淆详情 */}
          {currentLevel === "course" && activeCourse ? (
            <section aria-label="课程考试范围详情">
              <div className="mb-4 flex flex-wrap items-center justify-between gap-2 border-b border-line pb-3">
                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    data-testid="back-to-college-btn"
                    onClick={() => goToCollege(activeCourse.collegeId, "back")}
                    className="wall-btn inline-flex min-h-11 items-center gap-1.5 border border-ink bg-paper-raised px-3.5 font-mono text-xs font-medium text-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                  >
                    <span aria-hidden="true">←</span>
                    <span>返回{activeCourse.collegeName}</span>
                  </button>
                  <nav
                    aria-label="层级导航"
                    className="hidden items-center gap-1.5 font-mono text-xs text-ink/60 sm:flex"
                  >
                    <button
                      type="button"
                      onClick={goToWall}
                      className="min-h-11 px-1 hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
                    >
                      学院墙
                    </button>
                    <span aria-hidden="true">/</span>
                    <button
                      type="button"
                      onClick={() => goToCollege(activeCourse.collegeId, "back")}
                      className="min-h-11 px-1 hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
                    >
                      {activeCourse.collegeName}
                    </button>
                    <span aria-hidden="true">/</span>
                    <span className="text-ink">{activeCourse.courseName}</span>
                  </nav>
                </div>

                <button
                  type="button"
                  onClick={goToWall}
                  className="wall-btn inline-flex min-h-11 items-center border border-line bg-paper-raised px-3 font-mono text-xs text-ink/75 hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                >
                  回到学院墙
                </button>
              </div>

              <CourseScopeDetail
                course={activeCourse}
                onOpenSubmitForCourse={handleSubmitForCourse}
              />
            </section>
          ) : null}
        </div>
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
