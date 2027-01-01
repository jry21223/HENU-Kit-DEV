"use client";

import { useState } from "react";
import Link from "next/link";
import { InviteCopyButton } from "@/components/invite-copy-button";
import {
  DEFAULT_INFERENCE_DISCLAIMER,
  EXAM_SCOPE_CONFIDENCE_LABEL,
  EXAM_SCOPE_STATUS_META,
  formatExamScopeDate,
  type ExamScopeCourse,
  type ExamScopeVerificationStatus,
} from "@/data/exam-scope";
import {
  EXAM_SCHEDULE_DISCLAIMER,
  getExamScheduleForCourse,
} from "@/data/exam-schedule";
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
  inferred: {
    badge: "border-dashed border-ink/80 bg-paper text-ink",
    dot: "border border-ink bg-paper",
  },
  collecting: {
    badge: "border-accent-text bg-paper text-accent-text",
    dot: "bg-accent",
  },
};

function getStatusBadgeLabel(course: ExamScopeCourse): string {
  if (course.verificationStatus === "inferred" && course.confidence === "low") {
    return "往年推断·低置信";
  }
  return EXAM_SCOPE_STATUS_META[course.verificationStatus].label;
}

function getGradeContextCue(course: ExamScopeCourse): string {
  const parts: string[] = [];
  const gradeText = course.recommendedSemester || course.gradeLabel;
  if (gradeText) parts.push(gradeText);
  if (course.evidencePapers.length > 0) {
    parts.push(`依据 ${course.evidencePapers.length} 份真题`);
  }
  return parts.join(" · ");
}

function getCompactHighlight(course: ExamScopeCourse): string {
  if (course.confirmedExclusions.length > 0) {
    return `减负：${course.confirmedExclusions[0]}`;
  }
  if (course.scoreBreakdown.length > 0) {
    const first = course.scoreBreakdown[0];
    return `题型参考：${first.type} ${first.points} 分等，共 ${course.scoreBreakdown.length} 项`;
  }
  if (course.coreChapters.length > 0) {
    const count = course.coreChapters.length;
    return count === 1
      ? course.coreChapters[0]
      : `核心范围：${course.coreChapters[0]} 等 ${count} 块`;
  }
  return course.summary;
}

/**
 * 二级视图：学院下的精简课程卡片（仅呈课程名、考期摘要、状态徽章与轻量重点提示）。
 */
export function CourseScopeSummaryRow({
  course,
  index,
  onSelectCourse,
}: {
  course: ExamScopeCourse;
  index: number;
  onSelectCourse: (course: ExamScopeCourse) => void;
}) {
  const badgeStyle = STATUS_BADGE_STYLE[course.verificationStatus];
  const badgeLabel = getStatusBadgeLabel(course);
  const gradeCue = getGradeContextCue(course);
  const scheduleEntries = getExamScheduleForCourse(course.id);
  const primarySchedule = scheduleEntries[0] ?? null;
  const hasMultipleSchedules = scheduleEntries.length > 1;
  const highlight = getCompactHighlight(course);
  const isMixedInferred = course.sourceType === "mixed_inferred";

  return (
    <button
      type="button"
      data-testid={`course-item-${course.id}`}
      data-scope-status={course.verificationStatus}
      onClick={() => onSelectCourse(course)}
      style={{ animationDelay: `${index * 45}ms` }}
      className="wall-brick wall-brick-in group flex w-full flex-col justify-between gap-3 border border-r-2 border-b-2 border-ink bg-paper-raised p-4 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:p-5"
    >
      <div className="flex w-full items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2 font-mono text-xs">
          <span className="shrink-0 tracking-widest text-accent-text">
            {course.code}
          </span>
          <span aria-hidden="true" className="text-ink/40">
            /
          </span>
          <span className="truncate text-ink/70">{gradeCue}</span>
        </div>

        <span
          className={cn(
            "inline-flex shrink-0 items-center gap-1.5 border px-2 py-0.5 font-mono text-xs font-medium",
            badgeStyle.badge
          )}
        >
          <span
            aria-hidden="true"
            className={cn("size-1.5 shrink-0", badgeStyle.dot)}
          />
          {badgeLabel}
        </span>
      </div>

      <div className="w-full space-y-2">
        <h2 className="font-display text-xl leading-snug font-bold text-ink md:text-2xl">
          {course.courseName}
        </h2>

        {primarySchedule || isMixedInferred ? (
          <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-mono text-xs tabular-nums text-ink/75">
            {primarySchedule ? (
              <span>
                考期 {primarySchedule.date} {primarySchedule.timeRange}
              </span>
            ) : null}
            {hasMultipleSchedules ? (
              <span className="inline-flex items-center gap-1 border border-accent-text bg-accent/5 px-1.5 py-0.5 text-xs font-medium text-accent-text">
                两院日期不同
              </span>
            ) : null}
            {isMixedInferred ? (
              <span className="inline-flex items-center border border-dashed border-ink/70 bg-paper px-1.5 py-0.5 text-xs text-ink/80">
                题型据往年真题推断
              </span>
            ) : null}
          </div>
        ) : null}

        <p className="line-clamp-2 text-xs leading-5 text-ink/70 md:text-sm md:leading-6">
          {highlight}
        </p>
      </div>

      <div className="flex w-full items-center justify-between border-t border-line pt-2.5 font-mono text-xs">
        <span className="text-ink/70">
          {course.verificationStatus === "inferred"
            ? "查看推断范围与依据"
            : "查看题型与范围"}
        </span>
        <span
          aria-hidden="true"
          className="text-ink transition-transform duration-200 ease-out group-hover:translate-x-1 motion-reduce:transform-none motion-reduce:transition-none"
        >
          →
        </span>
      </div>
    </button>
  );
}

/**
 * 三级视图：单门课程的完整考试范围档案、考期防混淆提醒与资料/题库联动入口。
 */
export function CourseScopeDetail({
  course,
  onOpenSubmitForCourse,
}: {
  course: ExamScopeCourse;
  onOpenSubmitForCourse: (course: ExamScopeCourse) => void;
}) {
  const [evidenceExpanded, setEvidenceExpanded] = useState(false);
  const statusMeta = EXAM_SCOPE_STATUS_META[course.verificationStatus];
  const badgeStyle = STATUS_BADGE_STYLE[course.verificationStatus];
  const badgeLabel = getStatusBadgeLabel(course);
  const isPureInferred =
    course.verificationStatus === "inferred" ||
    course.sourceType === "past_exam_inferred";
  const isMixedInferred =
    !isPureInferred &&
    (course.sourceType === "mixed_inferred" ||
      course.scoreBreakdown.some((item) => item.inferred));
  const confidenceLabel =
    course.confidence && course.confidence in EXAM_SCOPE_CONFIDENCE_LABEL
      ? EXAM_SCOPE_CONFIDENCE_LABEL[course.confidence]
      : null;
  const gradeBadgeText = course.recommendedSemester || course.gradeLabel;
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
  const visibleEvidence = evidenceExpanded
    ? course.evidencePapers
    : course.evidencePapers.slice(0, 4);
  const hiddenEvidenceCount =
    course.evidencePapers.length - visibleEvidence.length;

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
      data-testid={`exam-scope-detail-${course.id}`}
      className="border border-r-2 border-b-2 border-ink bg-paper-raised"
    >
      {/* 顶部课程身份栏 */}
      <header className="border-b border-ink p-4 md:p-6">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2 font-mono text-xs">
            <span className="tracking-widest text-accent-text">
              {course.code}
            </span>
            <span aria-hidden="true" className="text-ink/40">
              /
            </span>
            <span className="border border-line bg-paper px-2 py-0.5 text-ink/80">
              {course.collegeName}
            </span>
            {gradeBadgeText ? (
              <span
                data-testid={`exam-scope-grade-badge-${course.id}`}
                className="border border-ink/50 bg-paper px-2 py-0.5 text-ink"
              >
                {gradeBadgeText}
              </span>
            ) : null}
            <span className="border border-line bg-paper px-2 py-0.5 text-ink/70">
              {course.termLabel}
            </span>
          </div>

          <span
            className={cn(
              "inline-flex items-center gap-1.5 border px-2.5 py-0.5 font-mono text-xs font-medium",
              badgeStyle.badge
            )}
          >
            <span
              aria-hidden="true"
              className={cn("size-1.5 shrink-0", badgeStyle.dot)}
            />
            {badgeLabel}
          </span>
        </div>

        <div className="mt-3 flex flex-wrap items-baseline justify-between gap-2 md:mt-4">
          <h1 className="font-display text-2xl leading-tight font-bold text-ink md:text-4xl">
            {course.courseName}
          </h1>
          <time
            dateTime={course.updatedAt}
            className="font-mono text-xs tabular-nums text-ink/65"
          >
            更新于 {formatExamScopeDate(course.updatedAt)}
          </time>
        </div>

        <p className="mt-2.5 max-w-3xl text-sm leading-6 text-ink/80 md:text-base md:leading-7">
          {course.summary}
        </p>
      </header>

      {/* 往年真题推断显式免责横幅（0px 虚线印刷框） */}
      {isPureInferred ? (
        <div
          data-testid="exam-scope-inferred-banner"
          className="flex flex-col gap-3 border-b border-dashed border-ink/70 bg-paper px-4 py-3.5 sm:flex-row sm:items-center sm:justify-between md:px-6"
        >
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2 font-mono text-xs">
              <span className="font-semibold text-ink">
                往年真题推断 · 仅供参考
              </span>
              {confidenceLabel ? (
                <span className="border border-dashed border-ink/70 bg-paper-raised px-1.5 py-0.5 text-ink/85">
                  {confidenceLabel}
                </span>
              ) : null}
              {course.evidencePapers.length > 0 ? (
                <span className="tabular-nums text-ink/70">
                  依据 {course.evidencePapers.length} 份真题
                </span>
              ) : null}
            </div>
            <p className="text-xs leading-5 text-ink/80">
              {course.inferenceDisclaimer || DEFAULT_INFERENCE_DISCLAIMER}
            </p>
          </div>

          <button
            type="button"
            onClick={() => onOpenSubmitForCourse(course)}
            className="wall-btn inline-flex min-h-11 shrink-0 items-center justify-center border border-ink bg-paper-raised px-3.5 font-mono text-xs font-medium text-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
          >
            我有本学期老师范围 →
          </button>
        </div>
      ) : null}

      {/* 主内容双栏编辑布局（手机端考期提醒优先置顶，避免防混淆提示被压在底部） */}
      <div className="grid grid-cols-1 lg:grid-cols-[minmax(0,1.45fr)_minmax(0,1fr)]">
        {/* 左栏：题型分值、高频考点与备考建议 */}
        <div className="order-2 space-y-6 p-4 lg:order-1 md:p-6">
          <section aria-label="题型与分值" className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="font-mono text-xs font-semibold text-ink">
                {course.scoreBreakdown.length > 0 ? "题型与分值明细" : "题型与分值"}
              </h2>
              {isMixedInferred ? (
                <span
                  data-testid="exam-scope-mixed-inferred-badge"
                  className="inline-flex items-center border border-dashed border-ink/75 bg-paper px-2 py-0.5 font-mono text-xs text-ink/85"
                >
                  题型据往年真题推断
                </span>
              ) : null}
            </div>
            <ScoreBreakdownBar
              items={course.scoreBreakdown}
              scoreNote={course.scoreNote}
            />
            {course.scoreBreakdown.length > 0 ? (
              <ScoreBreakdownTable
                items={course.scoreBreakdown}
                scoreNote={course.scoreNote}
              />
            ) : null}
            {isMixedInferred && course.inferenceDisclaimer ? (
              <p className="border-l-2 border-dashed border-ink/60 bg-paper px-3 py-2 text-xs leading-5 text-ink/75">
                {course.inferenceDisclaimer}
              </p>
            ) : null}
          </section>

          {course.highFrequencyPoints.length > 0 ? (
            <section aria-label="高频考点清单" className="space-y-2.5">
              <h2 className="font-mono text-xs font-semibold text-ink">
                高频考点清单
              </h2>
              <ul className="space-y-2 text-sm leading-6 text-ink/85">
                {course.highFrequencyPoints.map((point) => (
                  <li key={point} className="flex items-start gap-2">
                    <span
                      aria-hidden="true"
                      className="font-mono text-accent-text"
                    >
                      +
                    </span>
                    <span>{point}</span>
                  </li>
                ))}
              </ul>
            </section>
          ) : null}

          {course.studyTips.length > 0 ? (
            <section aria-label="备考建议" className="space-y-2.5">
              <h2 className="font-mono text-xs font-semibold text-ink">
                备考建议
              </h2>
              <ul className="space-y-2 text-sm leading-6 text-ink/80">
                {course.studyTips.map((tip) => (
                  <li key={tip} className="flex items-start gap-2">
                    <span aria-hidden="true" className="font-mono text-ink/60">
                      —
                    </span>
                    <span>{tip}</span>
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
        </div>

        {/* 右栏：考期与防混淆提醒、重点章节、不考项与差异说明 */}
        <aside className="order-1 space-y-5 border-b border-line bg-paper/50 p-4 lg:order-2 lg:border-b-0 lg:border-l md:p-6">
          {primarySchedule ? (
            <section
              data-testid={`exam-scope-schedule-badge-${course.id}`}
              aria-label="关联考期提醒"
              className="space-y-2.5 border border-ink bg-paper-raised p-3.5"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="font-mono text-xs font-semibold text-ink">
                  参考考期（{primarySchedule.department}）
                </h2>
                <ExamScheduleStatusBadge status={primarySchedule.status} />
              </div>

              <p className="font-mono text-sm font-bold tabular-nums text-ink">
                {primarySchedule.date}（{primarySchedule.weekday}）{" "}
                {primarySchedule.timeRange}
              </p>

              {primarySchedule.audience || primarySchedule.campus ? (
                <p className="text-xs text-ink/70">
                  {[primarySchedule.audience, primarySchedule.campus]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
              ) : null}

              {secondarySchedules.map((secondary) => (
                <div
                  key={secondary.id}
                  data-testid={`exam-scope-secondary-schedule-${secondary.id}`}
                  className="border-l-2 border-accent bg-accent/5 px-3 py-2 text-xs leading-5 text-accent-text"
                >
                  <p className="font-medium">
                    另见{secondary.department}公共课：
                    <span className="ml-1 whitespace-nowrap font-mono tabular-nums">
                      {secondary.date} {secondary.timeRange}
                    </span>
                  </p>
                  <p className="mt-0.5 text-ink/75">
                    {secondary.cautionNote ?? "不同学院排考日期可能不同，请勿混淆。"}
                  </p>
                </div>
              ))}

              <p className="border-t border-line pt-2 text-xs leading-5 text-ink/65">
                {EXAM_SCHEDULE_DISCLAIMER}
              </p>
            </section>
          ) : null}

          <section aria-label="重点章节" className="space-y-2">
            <h2 className="font-mono text-xs font-semibold text-ink">
              重点章节与范围
            </h2>
            <ul className="flex flex-wrap gap-1.5">
              {course.coreChapters.map((chapter) => (
                <li
                  key={chapter}
                  className="border border-line bg-paper-raised px-2.5 py-1 text-xs leading-5 text-ink/85"
                >
                  {chapter}
                </li>
              ))}
            </ul>
          </section>

          {course.confirmedExclusions.length > 0 ? (
            <section
              aria-label="已确认不考项"
              className="border-l-2 border-accent bg-accent/5 px-3.5 py-2.5"
            >
              <h2 className="font-mono text-xs font-semibold text-accent-text">
                已确认不考 / 减负提示
              </h2>
              <ul className="mt-1.5 space-y-1 text-xs leading-5 text-ink/85">
                {course.confirmedExclusions.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            </section>
          ) : null}

          {course.pendingNotes.length > 0 ? (
            <section
              aria-label="差异与待复核提醒"
              className="border border-line bg-paper-raised p-3.5"
            >
              <h2 className="font-mono text-xs font-semibold text-ink">
                待复核与教学班差异提醒
              </h2>
              <ul className="mt-2 space-y-1.5 text-xs leading-5 text-ink/75">
                {course.pendingNotes.map((note) => (
                  <li key={note}>{note}</li>
                ))}
              </ul>
            </section>
          ) : null}

          {course.evidencePapers.length > 0 ? (
            <section
              aria-label="推断依据（往年真题）"
              data-testid="exam-scope-evidence-list"
              className="border border-dashed border-ink/60 bg-paper-raised p-3.5"
            >
              <div className="flex items-baseline justify-between gap-2">
                <h2 className="font-mono text-xs font-semibold text-ink">
                  推断依据（{course.evidencePapers.length} 份往年真题）
                </h2>
                <Link
                  href={libraryHref}
                  className="inline-flex min-h-11 items-center font-mono text-xs text-accent-text hover:underline focus-visible:outline-2 focus-visible:outline-focus-ring"
                >
                  资料库查阅 →
                </Link>
              </div>
              <ul className="mt-1 divide-y divide-line">
                {visibleEvidence.map((paper) => (
                  <li key={paper.materialId} className="py-2 first:pt-1 last:pb-1">
                    <Link
                      href={`/library?q=${encodeURIComponent(paper.title)}`}
                      className="group block min-h-11 py-1 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                    >
                      <p className="text-xs font-medium leading-5 text-ink group-hover:text-accent-text">
                        {paper.title}
                      </p>
                      <p className="mt-0.5 font-mono text-xs leading-5 text-ink/70">
                        {[paper.term, paper.scoreSummary]
                          .filter(Boolean)
                          .join(" · ")}
                      </p>
                    </Link>
                  </li>
                ))}
              </ul>
              {hiddenEvidenceCount > 0 || evidenceExpanded ? (
                <button
                  type="button"
                  aria-expanded={evidenceExpanded}
                  onClick={() => setEvidenceExpanded((prev) => !prev)}
                  className="mt-2 inline-flex min-h-11 items-center border border-line bg-paper px-3 font-mono text-xs text-ink/80 hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  {evidenceExpanded
                    ? "收起部分依据 ▴"
                    : `展开其余 ${hiddenEvidenceCount} 份真题依据 ▾`}
                </button>
              ) : null}
            </section>
          ) : null}

          <p className="text-xs leading-5 text-ink/65">
            审核说明：{statusMeta.description}。
          </p>
        </aside>
      </div>

      {/* 底部操作栏：查资料 / 去刷题 / 补充本课 / 叫同学来补这科 */}
      <footer className="flex flex-col gap-3 border-t border-ink bg-paper p-4 sm:flex-row sm:items-center sm:justify-between md:px-6 md:py-4">
        <div className="flex flex-wrap items-center gap-2">
          <Link
            href={libraryHref}
            className="wall-btn inline-flex min-h-11 items-center border border-ink bg-paper-raised px-4 font-mono text-xs font-medium text-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
          >
            查资料 →
          </Link>
          {course.hasPracticeEntry ? (
            <Link
              href={practiceHref}
              className="wall-btn inline-flex min-h-11 items-center border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
            >
              去刷题 →
            </Link>
          ) : null}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => onOpenSubmitForCourse(course)}
            className="wall-btn inline-flex min-h-11 items-center border border-line bg-paper-raised px-3.5 font-mono text-xs font-medium text-accent-text hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
          >
            补充本课
          </button>
          <InviteCopyButton
            getText={getCourseInviteText}
            idleLabel="叫同学来补这科 →"
            copiedLabel="已复制本课链接"
            ariaLabel={`复制${course.courseName}补充邀请文案`}
            variant="subtle"
          />
        </div>
      </footer>
    </article>
  );
}
