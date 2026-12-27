"use client";

import { useMemo, useState } from "react";
import {
  EXAM_SCHEDULE_DISCLAIMER,
  EXAM_SCHEDULE_GROUPS,
  EXAM_SCHEDULE_ITEMS,
  EXAM_SCHEDULE_STATUS_META,
  EXAM_SCHEDULE_TERM_LABEL,
  filterExamScheduleItems,
  getExamScheduleSummary,
  groupExamScheduleByDate,
  type ExamScheduleFilterCategory,
  type ExamScheduleItem,
  type ExamScheduleStatus,
} from "@/data/exam-schedule";
import { cn } from "@/lib/cn";

export const SCHEDULE_STATUS_BADGE_STYLE: Record<
  ExamScheduleStatus,
  { badge: string; dot: string }
> = {
  dept_verified: {
    badge: "border-ink bg-ink text-paper",
    dot: "bg-accent",
  },
  public_pending: {
    badge: "border-ink bg-paper text-ink",
    dot: "bg-mid",
  },
  student_compiled: {
    badge: "border-accent-text bg-paper text-accent-text",
    dot: "bg-accent",
  },
};

const LEGEND_ORDER: readonly ExamScheduleStatus[] = [
  "dept_verified",
  "public_pending",
  "student_compiled",
];

export function ExamScheduleStatusBadge({
  status,
  className,
}: {
  status: ExamScheduleStatus;
  className?: string;
}) {
  const meta = EXAM_SCHEDULE_STATUS_META[status];
  const style = SCHEDULE_STATUS_BADGE_STYLE[status];

  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap border px-2 py-0.5 font-mono text-xs font-medium",
        style.badge,
        className
      )}
    >
      <span aria-hidden="true" className={cn("size-1.5 shrink-0", style.dot)} />
      {meta.label}
    </span>
  );
}

function ScheduleRow({
  item,
  linkedCourseExists,
  onJumpToCourse,
}: {
  item: ExamScheduleItem;
  linkedCourseExists: boolean;
  onJumpToCourse?: (slug: string) => void;
}) {
  const metaParts = [item.department, item.audience, item.campus].filter(
    (part): part is string => Boolean(part)
  );
  const canJump = Boolean(item.scopeSlug && linkedCourseExists);

  return (
    <li
      data-testid={`exam-schedule-item-${item.id}`}
      className="flex flex-col gap-2.5 border-t border-line py-3.5 first:border-t-0 first:pt-0 last:pb-0 md:grid md:grid-cols-[7.5rem_minmax(0,1fr)_auto] md:items-start md:gap-4"
    >
      {/* 考试时段 */}
      <div className="flex flex-wrap items-center justify-between gap-2 md:block">
        <p className="font-mono text-sm font-semibold tabular-nums text-ink">
          {item.timeRange}
        </p>
        <div className="md:hidden">
          <ExamScheduleStatusBadge status={item.status} />
        </div>
      </div>

      {/* 课程名称、归属与防混淆提醒 */}
      <div className="min-w-0 space-y-1.5">
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
          {item.courseCode ? (
            <span className="font-mono text-xs tabular-nums text-ink/65">
              [{item.courseCode}]
            </span>
          ) : null}
          <h4 className="min-w-0 break-words font-display text-base font-bold leading-snug text-ink">
            {item.courseName}
          </h4>
        </div>

        <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs leading-5 text-ink/70">
          {metaParts.map((part, idx) => (
            <span key={part} className="inline-flex items-center gap-2">
              {idx > 0 ? (
                <span aria-hidden="true" className="text-ink/35">
                  ｜
                </span>
              ) : null}
              <span>{part}</span>
            </span>
          ))}
        </p>

        {item.cautionNote ? (
          <p className="border-l-2 border-accent bg-accent/5 px-2.5 py-1.5 text-xs leading-5 font-medium text-accent-text">
            注意：{item.cautionNote}
          </p>
        ) : null}
      </div>

      {/* 状态徽章与范围墙跳转 */}
      <div className="flex flex-wrap items-center gap-2 md:flex-col md:items-end md:gap-2">
        <div className="hidden md:block">
          <ExamScheduleStatusBadge status={item.status} />
        </div>

        {canJump && item.scopeSlug ? (
          <a
            href={`#exam-scope-card-${item.scopeSlug}`}
            onClick={(event) => {
              if (!onJumpToCourse) return;
              event.preventDefault();
              onJumpToCourse(item.scopeSlug!);
            }}
            className="inline-flex min-h-11 items-center border border-ink bg-paper px-3 font-mono text-xs font-medium text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
          >
            查看范围 →
          </a>
        ) : null}
      </div>
    </li>
  );
}

export function ExamScheduleSection({
  items = EXAM_SCHEDULE_ITEMS,
  availableCourseSlugs,
  onJumpToCourse,
  onOpenScheduleSubmit,
}: {
  items?: readonly ExamScheduleItem[];
  availableCourseSlugs: ReadonlySet<string>;
  onJumpToCourse?: (slug: string) => void;
  onOpenScheduleSubmit: (category: ExamScheduleFilterCategory) => void;
}) {
  const [activeCategory, setActiveCategory] =
    useState<ExamScheduleFilterCategory>("all");

  const summary = useMemo(() => getExamScheduleSummary(items), [items]);
  const visibleGroups = useMemo(() => {
    const groups =
      activeCategory === "all"
        ? EXAM_SCHEDULE_GROUPS
        : EXAM_SCHEDULE_GROUPS.filter((g) => g.id === activeCategory);

    return groups.map((group) => {
      const groupItems = filterExamScheduleItems(items, group.id);
      return {
        meta: group,
        count: groupItems.length,
        dateGroups: groupExamScheduleByDate(groupItems),
      };
    });
  }, [activeCategory, items]);

  const filterTabs: ReadonlyArray<{
    readonly value: ExamScheduleFilterCategory;
    readonly label: string;
    readonly count: number;
  }> = [
    { value: "all", label: "全部", count: summary.total },
    { value: "public", label: "公共必修课", count: summary.publicCount },
    {
      value: "software_2025",
      label: "软件学院 25 级",
      count: summary.software2025Count,
    },
  ];

  return (
    <section
      id="exam-schedule-section"
      aria-labelledby="exam-schedule-title"
      className="mt-6 border border-ink bg-paper-raised md:mt-8"
    >
      {/* 标题与计数 */}
      <div className="border-b border-ink p-4 md:p-6">
        <div className="flex flex-col gap-4 lg:flex-row lg:items-end lg:justify-between">
          <div>
            <p className="font-mono text-xs tracking-[0.16em] text-accent-text">
              EXAM SCHEDULE // {EXAM_SCHEDULE_TERM_LABEL}
            </p>
            <h2
              id="exam-schedule-title"
              className="mt-1.5 font-display text-2xl font-bold leading-snug text-ink md:text-3xl"
            >
              期末考期速查
              <span className="inline-block whitespace-nowrap">
                （2026-2027-1）
              </span>
            </h2>
            <p className="mt-1.5 text-sm leading-6 text-ink/75">
              已汇总 {summary.total} 场公共考期（公共必修课 {summary.publicCount} 项、软件学院 25 级专业课 {summary.software2025Count} 门），不含个人座位号与教师信息。
            </p>
          </div>

          <a
            href="#exam-scope-filter"
            className="inline-flex min-h-11 shrink-0 items-center self-start border border-ink/40 bg-paper px-3.5 font-mono text-xs font-medium text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring lg:self-auto"
          >
            跳至课程范围 ↓
          </a>
        </div>

        {/* 通用免责声明 */}
        <p
          role="note"
          className="mt-4 border-l-2 border-accent bg-accent/5 px-4 py-3 text-sm font-medium leading-6 text-ink"
        >
          <span className="mr-2 font-mono text-xs text-accent-text">提醒</span>
          {EXAM_SCHEDULE_DISCLAIMER}
        </p>

        {/* 状态图例与类别筛选 */}
        <div className="mt-4 flex flex-col gap-4 border-t border-line pt-4 xl:flex-row xl:items-center xl:justify-between">
          <div
            role="group"
            aria-label="按类别筛选考期"
            className="flex flex-wrap gap-2"
          >
            {filterTabs.map((tab) => (
              <button
                key={tab.value}
                type="button"
                aria-pressed={activeCategory === tab.value}
                onClick={() => setActiveCategory(tab.value)}
                className={cn(
                  "min-h-11 min-w-11 border px-3.5 font-mono text-xs font-medium tabular-nums transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
                  activeCategory === tab.value
                    ? "border-ink bg-ink text-paper"
                    : "border-line bg-paper text-ink/75 hover:border-ink/50 hover:text-ink"
                )}
              >
                {tab.label}（{tab.count}）
              </button>
            ))}
          </div>

          <dl
            aria-label="考期信息状态图例"
            className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-ink/70"
          >
            {LEGEND_ORDER.map((status) => (
              <div key={status} className="inline-flex items-center gap-2">
                <dt>
                  <ExamScheduleStatusBadge status={status} />
                </dt>
                <dd className="sr-only">
                  {EXAM_SCHEDULE_STATUS_META[status].description}
                </dd>
              </div>
            ))}
          </dl>
        </div>
      </div>

      {/* 按分组与日期渲染考期表 */}
      <div className="divide-y divide-ink">
        {visibleGroups.map(({ meta, count, dateGroups }) => (
          <div
            key={meta.id}
            data-testid={`exam-schedule-group-${meta.id}`}
            className="p-4 md:p-6"
          >
            <div className="flex flex-col gap-2 border-b border-ink pb-3 sm:flex-row sm:items-start sm:justify-between">
              <div className="min-w-0 space-y-1">
                <h3 className="font-display text-lg font-bold leading-snug text-ink md:text-xl">
                  {meta.title}
                </h3>
                <p className="text-xs leading-5 text-ink/70">
                  来源：{meta.sourceNote}
                </p>
              </div>
              <div className="flex shrink-0 flex-wrap items-center gap-2">
                <span className="font-mono text-xs tabular-nums text-ink/65">
                  共 {count} 项
                </span>
                <ExamScheduleStatusBadge status={meta.status} />
              </div>
            </div>

            <div className="divide-y divide-line">
              {dateGroups.map((dateGroup) => (
                <div
                  key={`${meta.id}-${dateGroup.date}`}
                  className="flex flex-col gap-3 py-4 first:pt-4 last:pb-0 md:flex-row md:gap-6"
                >
                  {/* 日期列 */}
                  <div className="flex shrink-0 items-baseline gap-2 md:w-36 md:flex-col md:gap-1">
                    <time
                      dateTime={dateGroup.date}
                      className="font-mono text-sm font-bold tabular-nums text-ink"
                    >
                      {dateGroup.date}
                    </time>
                    <span className="font-mono text-xs text-ink/65">
                      {dateGroup.weekday}
                    </span>
                  </div>

                  {/* 当日考试条目 */}
                  <ul className="min-w-0 flex-1">
                    {dateGroup.items.map((item) => (
                      <ScheduleRow
                        key={item.id}
                        item={item}
                        linkedCourseExists={
                          Boolean(item.scopeSlug) &&
                          availableCourseSlugs.has(item.scopeSlug!)
                        }
                        onJumpToCourse={onJumpToCourse}
                      />
                    ))}
                  </ul>
                </div>
              ))}
            </div>
          </div>
        ))}
      </div>

      {/* 状态图例详细说明与投稿纠错入口 */}
      <div className="flex flex-col gap-4 border-t border-ink bg-paper p-4 md:flex-row md:items-center md:justify-between md:p-6">
        <div className="min-w-0 space-y-1.5">
          <p className="font-display text-base font-bold text-ink">
            补充其他院系考期或提交勘误
          </p>
          <p className="text-xs leading-6 text-ink/75">
            欢迎同学提交「其他院系考试时间 / 重点范围 / 往年真题或勘误」，提交后进入待人工核实队列，核实后同步上墙。请勿包含个人姓名、学号、座号或教师联系方式。
          </p>
          <ul className="flex flex-wrap gap-x-4 gap-y-1 pt-1 text-xs leading-5 text-ink/65">
            {LEGEND_ORDER.map((status) => (
              <li key={status}>
                <span className="font-medium text-ink/80">
                  {EXAM_SCHEDULE_STATUS_META[status].label}：
                </span>
                {EXAM_SCHEDULE_STATUS_META[status].description}
              </li>
            ))}
          </ul>
        </div>

        <button
          type="button"
          onClick={() => onOpenScheduleSubmit(activeCategory)}
          className="inline-flex min-h-11 shrink-0 items-center justify-center border border-ink bg-ink px-5 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
        >
          投稿考期 / 纠错 →
        </button>
      </div>
    </section>
  );
}
