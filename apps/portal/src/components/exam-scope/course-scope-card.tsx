"use client";

import Link from "next/link";
import { InviteCopyButton } from "@/components/invite-copy-button";
import {
  EXAM_SCOPE_STATUS_META,
  formatExamScopeDate,
  type ExamScopeCourse,
  type ExamScopeVerificationStatus,
} from "@/data/exam-scope";
import { getExamScheduleForCourse } from "@/data/exam-schedule";
import { buildCourseInviteText } from "@/lib/share-invite";
import { cn } from "@/lib/cn";
import { ExamScheduleStatusBadge } from "./exam-schedule-section";
import { ScoreBreakdownBar, ScoreBreakdownTable } from "./score-breakdown";

const STATUS_BADGE_STYLE: Record<
  ExamScopeVerificationStatus,
  { badge: string; dot: string }
> = {
  verified: {
    badge: "border-ink bg-ink text-paper",
    dot: "bg-accent",
  },
  pending_review: {
    badge: "border-ink bg-paper text-ink",
    dot: "bg-mid",
  },
  collecting: {
    badge: "border-accent-text bg-paper text-accent-text",
    dot: "bg-accent",
  },
};

export function CourseScopeCard({
  course,
  expanded,
  onToggleExpand,
  onOpenSubmitForCourse,
}: {
  course: ExamScopeCourse;
  expanded: boolean;
  onToggleExpand: () => void;
  onOpenSubmitForCourse: (course: ExamScopeCourse) => void;
}) {
  const statusMeta = EXAM_SCOPE_STATUS_META[course.verificationStatus];
  const badgeStyle = STATUS_BADGE_STYLE[course.verificationStatus];
  const detailId = `exam-scope-detail-${course.id}`;
  const libraryHref =
    course.libraryUrl || `/library?q=${encodeURIComponent(course.libraryQuery)}`;
  const practiceHref =
    course.practiceUrl ||
    (course.practiceBankKey
      ? `/practice?bank=${encodeURIComponent(course.practiceBankKey)}`
      : "/practice");
  const scheduleEntries = getExamScheduleForCourse(course.id);
  const primarySchedule = scheduleEntries[0] ?? null;
  const secondarySchedules = scheduleEntries.slice(1);

  const getCourseInviteText = () =>
    buildCourseInviteText({
      courseName: course.courseName,
      collegeName: course.collegeName,
      slug: course.id,
      status: course.verificationStatus,
      origin: typeof window !== "undefined" ? window.location.origin : undefined,
    });

  return (
    <article
      id={`exam-scope-card-${course.id}`}
      data-testid={`exam-scope-card-${course.id}`}
      className="flex scroll-mt-20 flex-col border border-ink bg-paper-raised"
    >
      {/* 顶部编号与审核状态条 */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-3 md:px-5 md:py-3.5">
        <div className="flex flex-wrap items-center gap-2 font-mono text-xs">
          <span className="tracking-widest text-accent-text">{course.code}</span>
          <span aria-hidden="true" className="text-ink/40">
            /
          </span>
          <span className="border border-line bg-paper px-2 py-0.5 text-ink/80">
            {course.collegeName}
          </span>
          <span className="border border-line bg-paper px-2 py-0.5 text-ink/70">
            {course.termLabel}
          </span>
        </div>

        <span
          className={cn(
            "inline-flex items-center gap-1.5 border px-2 py-0.5 font-mono text-xs font-medium",
            badgeStyle.badge
          )}
        >
          <span aria-hidden="true" className={cn("size-1.5 shrink-0", badgeStyle.dot)} />
          {statusMeta.label}
        </span>
      </div>

      {/* 主体摘要 */}
      <div className="flex flex-1 flex-col gap-3.5 p-4 md:gap-4 md:p-5">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <h2 className="font-display text-xl leading-snug font-bold tracking-tight text-ink md:text-2xl">
            {course.courseName}
          </h2>
          <time
            dateTime={course.updatedAt}
            className="font-mono text-xs tabular-nums text-ink/60"
          >
            更新于 {formatExamScopeDate(course.updatedAt)}
          </time>
        </div>

        <p className="text-sm leading-6 text-ink/80">{course.summary}</p>

        {/* 关联考期角标 */}
        {primarySchedule ? (
          <div
            data-testid={`exam-scope-schedule-badge-${course.id}`}
            className="space-y-1.5 border border-line bg-paper px-3 py-2"
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="font-mono text-xs tabular-nums text-ink">
                <span className="text-ink/70">考期：</span>
                <span className="font-medium">
                  {primarySchedule.date} {primarySchedule.timeRange}
                </span>
              </p>
              <ExamScheduleStatusBadge status={primarySchedule.status} />
            </div>
            {secondarySchedules.map((secondary) => (
              <p
                key={secondary.id}
                className="border-l-2 border-accent bg-accent/5 px-2.5 py-1 text-xs leading-5 text-accent-text"
              >
                另见{secondary.department}：
                <span className="whitespace-nowrap font-mono tabular-nums">
                  {secondary.date} {secondary.timeRange}
                </span>
                （公开汇总·待核），注意区分
              </p>
            ))}
          </div>
        ) : null}

        {/* 题型与分值结构条 */}
        <ScoreBreakdownBar
          items={course.scoreBreakdown}
          scoreNote={course.scoreNote}
        />

        {/* 核心章节标签 */}
        <div className="space-y-1.5">
          <p className="font-mono text-xs text-ink/70">重点章节与范围</p>
          <ul className="flex flex-wrap gap-1.5">
            {course.coreChapters.map((chapter) => (
              <li
                key={chapter}
                className="border border-line bg-paper px-2.5 py-1 text-xs leading-5 text-ink/85"
              >
                {chapter}
              </li>
            ))}
          </ul>
        </div>

        {/* 确认不考 / 减负提示 */}
        {course.confirmedExclusions.length > 0 ? (
          <div className="border-l-2 border-accent bg-accent/5 px-3.5 py-2.5">
            <p className="font-mono text-xs font-medium text-accent-text">
              已确认不考 / 减负提示
            </p>
            <ul className="mt-1 space-y-1 text-xs leading-5 text-ink/85">
              {course.confirmedExclusions.map((item) => (
                <li key={item}>{item}</li>
              ))}
            </ul>
          </div>
        ) : null}

        {/* 高频考点速览（收起态最多展示 2 条，展开后展示全部） */}
        {!expanded && course.highFrequencyPoints.length > 0 ? (
          <div className="space-y-1.5">
            <p className="font-mono text-xs text-ink/70">高频考点速览</p>
            <ul className="space-y-1 text-xs leading-5 text-ink/75">
              {course.highFrequencyPoints.slice(0, 2).map((point) => (
                <li key={point} className="flex items-start gap-2">
                  <span aria-hidden="true" className="font-mono text-accent-text">
                    +
                  </span>
                  <span>{point}</span>
                </li>
              ))}
            </ul>
          </div>
        ) : null}

        {/* 展开后的完整档案 */}
        {expanded ? (
          <div
            id={detailId}
            data-testid={`exam-scope-detail-${course.id}`}
            className="enter-drop space-y-5 border-t border-ink pt-4"
          >
            {course.scoreBreakdown.length > 0 ? (
              <div className="space-y-2">
                <h3 className="font-mono text-xs font-medium text-ink">
                  题型与分值明细
                </h3>
                <ScoreBreakdownTable
                  items={course.scoreBreakdown}
                  scoreNote={course.scoreNote}
                />
              </div>
            ) : null}

            <div className="space-y-2">
              <h3 className="font-mono text-xs font-medium text-ink">
                高频考点清单
              </h3>
              <ul className="space-y-1.5 text-sm leading-6 text-ink/85">
                {course.highFrequencyPoints.map((point) => (
                  <li key={point} className="flex items-start gap-2">
                    <span aria-hidden="true" className="font-mono text-accent-text">
                      +
                    </span>
                    <span>{point}</span>
                  </li>
                ))}
              </ul>
            </div>

            {course.studyTips.length > 0 ? (
              <div className="space-y-2">
                <h3 className="font-mono text-xs font-medium text-ink">
                  备考建议
                </h3>
                <ul className="space-y-1.5 text-sm leading-6 text-ink/80">
                  {course.studyTips.map((tip) => (
                    <li key={tip} className="flex items-start gap-2">
                      <span aria-hidden="true" className="font-mono text-ink/60">
                        —
                      </span>
                      <span>{tip}</span>
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}

            {course.pendingNotes.length > 0 ? (
              <div className="border border-line bg-paper p-3.5">
                <h3 className="font-mono text-xs font-medium text-ink">
                  待复核与教学班差异提醒
                </h3>
                <ul className="mt-2 space-y-1.5 text-xs leading-5 text-ink/75">
                  {course.pendingNotes.map((note) => (
                    <li key={note}>{note}</li>
                  ))}
                </ul>
              </div>
            ) : null}

            <p className="text-xs leading-5 text-ink/65">
              审核说明：{statusMeta.description}。
            </p>
          </div>
        ) : null}
      </div>

      {/* 底部操作栏：查阅联动 + 补充本课 + 叫同学来补这科 */}
      <div className="mt-auto space-y-2 border-t border-line bg-paper px-4 py-3 md:px-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <button
            type="button"
            onClick={onToggleExpand}
            aria-expanded={expanded}
            aria-controls={expanded ? detailId : undefined}
            className="inline-flex min-h-11 items-center border border-ink bg-paper-raised px-3.5 font-mono text-xs font-medium text-ink transition-[transform,color,background-color,border-color] duration-150 ease-out hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
          >
            {expanded ? "收起详情" : "展开完整范围"}
          </button>

          <div className="flex flex-wrap items-center gap-2">
            <Link
              href={libraryHref}
              className="inline-flex min-h-11 items-center border border-line bg-paper-raised px-3 font-mono text-xs text-ink/80 transition-[transform,color,border-color] duration-150 ease-out hover:border-ink hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
            >
              查资料 →
            </Link>
            {course.hasPracticeEntry ? (
              <Link
                href={practiceHref}
                className="inline-flex min-h-11 items-center border border-line bg-paper-raised px-3 font-mono text-xs text-ink/80 transition-[transform,color,border-color] duration-150 ease-out hover:border-ink hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
              >
                去刷题 →
              </Link>
            ) : null}
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line/70 pt-2">
          <button
            type="button"
            onClick={() => onOpenSubmitForCourse(course)}
            className="inline-flex min-h-11 items-center px-1 font-mono text-xs font-medium text-accent-text underline-offset-4 transition-colors hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
          >
            补充本课
          </button>
          <InviteCopyButton
            getText={getCourseInviteText}
            idleLabel="叫同学来补这科 →"
            copiedLabel="已复制本课链接"
            ariaLabel={`复制${course.courseName}补充邀请文案`}
            variant="ghost"
            className="px-2"
          />
        </div>
      </div>
    </article>
  );
}
