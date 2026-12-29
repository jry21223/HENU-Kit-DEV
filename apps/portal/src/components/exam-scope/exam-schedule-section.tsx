"use client";

import { useMemo, useState } from "react";
import { DisclosurePanel } from "@/components/disclosure-panel";
import {
  EXAM_SCHEDULE_DISCLAIMER,
  EXAM_SCHEDULE_GROUPS,
  EXAM_SCHEDULE_ITEMS,
  EXAM_SCHEDULE_STATUS_META,
  EXAM_SCHEDULE_TERM_LABEL,
  filterExamScheduleItems,
  getExamScheduleSummary,
  groupExamScheduleByDate,
  type ExamScheduleCategory,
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
      className="flex flex-col gap-2 border-t border-line py-3 first:border-t-0 first:pt-0 last:pb-0 md:grid md:grid-cols-[7.5rem_minmax(0,1fr)_auto] md:items-start md:gap-4 md:py-3.5"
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
      <div className="min-w-0 space-y-1">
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
            className="inline-flex min-h-11 items-center border border-ink bg-paper px-3 font-mono text-xs font-medium text-ink transition-[transform,color,background-color,border-color] duration-150 ease-out hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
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
  onBackToWall,
  className,
}: {
  items?: readonly ExamScheduleItem[];
  availableCourseSlugs: ReadonlySet<string>;
  onJumpToCourse?: (slug: string) => void;
  onOpenScheduleSubmit: (category: ExamScheduleFilterCategory) => void;
  onBackToWall?: () => void;
  className?: string;
}) {
  const [activeCategory, setActiveCategory] =
    useState<ExamScheduleFilterCategory>("all");
  const [expandedGroups, setExpandedGroups] = useState<ReadonlySet<ExamScheduleCategory>>(
    () => new Set()
  );
  const [legendOpen, setLegendOpen] = useState(false);

  const summary = useMemo(() => getExamScheduleSummary(items), [items]);
  const visibleGroups = useMemo(() => {
    const groups =
      activeCategory === "all"
        ? EXAM_SCHEDULE_GROUPS
        : EXAM_SCHEDULE_GROUPS.filter((g) => g.id === activeCategory);

    return groups.map((group) => {
      const groupItems = filterExamScheduleItems(items, group.id);
      const isExpanded =
        activeCategory === group.id || expandedGroups.has(group.id);
      const visibleItems = isExpanded
        ? groupItems
        : groupItems.filter((item) => Boolean(item.cautionNote));
      return {
        meta: group,
        count: groupItems.length,
        isExpanded,
        hiddenCount: Math.max(0, groupItems.length - visibleItems.length),
        dateGroups: groupExamScheduleByDate(visibleItems),
      };
    });
  }, [activeCategory, expandedGroups, items]);

  const toggleGroup = (groupId: ExamScheduleCategory) => {
    setExpandedGroups((prev) => {
      const next = new Set(prev);
      if (next.has(groupId)) next.delete(groupId);
      else next.add(groupId);
      return next;
    });
  };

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
      className={cn("mt-4 border border-ink bg-paper-raised", className)}
    >
      {/* 标题与计数 */}
      <div className="border-b border-ink p-3.5 md:p-6">
        <div className="flex flex-col gap-3 lg:flex-row lg:items-end lg:justify-between">
          <div>
            <p className="font-mono text-xs tracking-[0.16em] text-accent-text">
              EXAM SCHEDULE // {EXAM_SCHEDULE_TERM_LABEL}
            </p>
            <h2
              id="exam-schedule-title"
              className="mt-1 font-display text-xl font-bold leading-snug text-ink md:mt-1.5 md:text-3xl"
            >
              期末考期速查
              <span className="ml-1 inline-block whitespace-nowrap font-mono text-sm font-medium text-ink/70 md:text-lg">
                （2026-2027-1）
              </span>
            </h2>
            <p className="mt-1 text-xs leading-5 text-ink/75 md:mt-1.5 md:text-sm md:leading-6">
              已汇总 {summary.total} 场公共考期，不含个人座号与教师信息。
            </p>
          </div>

          {onBackToWall ? (
            <button
              type="button"
              onClick={onBackToWall}
              className="wall-btn inline-flex min-h-11 shrink-0 items-center self-start border border-ink/40 bg-paper px-3.5 font-mono text-xs font-medium text-ink hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 lg:self-auto"
            >
              收起考期 ↑
            </button>
          ) : null}
        </div>

        {/* 通用免责声明（保持可见但轻盈） */}
        <p
          role="note"
          className="mt-3 border-l-2 border-accent bg-accent/5 px-3 py-2 text-xs font-medium leading-5 text-ink md:mt-4 md:px-4 md:py-2.5 md:text-sm md:leading-6"
        >
          <span className="mr-2 font-mono text-xs text-accent-text">提醒</span>
          {EXAM_SCHEDULE_DISCLAIMER}
        </p>

        {/* 类别筛选（点击单一类别自动展开该组全部考期） */}
        <div className="mt-3 flex flex-col gap-3 border-t border-line pt-3 md:mt-4 md:pt-4 xl:flex-row xl:items-center xl:justify-between">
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
                  "min-h-11 min-w-11 border px-3 font-mono text-xs font-medium tabular-nums transition-[transform,color,background-color,border-color] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:px-3.5",
                  activeCategory === tab.value
                    ? "border-ink bg-ink text-paper"
                    : "border-line bg-paper text-ink/75 hover:border-ink/50 hover:text-ink"
                )}
              >
                {tab.label}（{tab.count}）
              </button>
            ))}
          </div>

          <button
            type="button"
            aria-expanded={legendOpen}
            aria-controls="exam-schedule-legend-panel"
            onClick={() => setLegendOpen((prev) => !prev)}
            className="inline-flex min-h-11 shrink-0 items-center gap-1.5 self-start px-1 font-mono text-xs text-ink/70 transition-colors hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring xl:self-auto"
          >
            <span>{legendOpen ? "收起状态说明" : "考期状态说明"}</span>
            <span aria-hidden="true">{legendOpen ? "▴" : "▾"}</span>
          </button>
        </div>

        <DisclosurePanel id="exam-schedule-legend-panel" open={legendOpen}>
          <ul
            aria-label="考期信息状态图例"
            className="mt-3 space-y-2 border-t border-line pt-3 text-xs leading-5 text-ink/75"
          >
            {LEGEND_ORDER.map((status) => (
              <li key={status} className="flex flex-wrap items-center gap-2">
                <ExamScheduleStatusBadge status={status} />
                <span>{EXAM_SCHEDULE_STATUS_META[status].description}</span>
              </li>
            ))}
          </ul>
        </DisclosurePanel>
      </div>

      {/* 按分组与日期渲染考期表（默认仅露重点防混淆提醒，一键展开全部） */}
      <div className="divide-y divide-ink">
        {visibleGroups.map(({ meta, count, isExpanded, hiddenCount, dateGroups }) => (
          <div
            key={meta.id}
            data-testid={`exam-schedule-group-${meta.id}`}
            className="p-3.5 md:p-5"
          >
            <div className="flex flex-col gap-2 border-b border-ink pb-2.5 sm:flex-row sm:items-start sm:justify-between">
              <div className="min-w-0 space-y-0.5">
                <h3 className="font-display text-base font-bold leading-snug text-ink md:text-lg">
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

            {dateGroups.length > 0 ? (
              <div className="divide-y divide-line">
                {dateGroups.map((dateGroup) => (
                  <div
                    key={`${meta.id}-${dateGroup.date}`}
                    className="flex flex-col gap-2.5 py-3 first:pt-3 last:pb-0 md:flex-row md:gap-6 md:py-3.5"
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
            ) : null}

            {activeCategory === "all" && (hiddenCount > 0 || isExpanded) ? (
              <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-line pt-2.5">
                <p className="font-mono text-xs text-ink/65">
                  {isExpanded
                    ? `已展开全部 ${count} 项考期`
                    : `已先展示防混淆提醒，折叠其余 ${hiddenCount} 项`}
                </p>
                <button
                  type="button"
                  aria-expanded={isExpanded}
                  onClick={() => toggleGroup(meta.id)}
                  className="inline-flex min-h-11 items-center border border-ink/40 bg-paper px-3 font-mono text-xs font-medium text-ink transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-ink hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                >
                  {isExpanded ? "收起考期列表 ▴" : `展开全部 ${count} 项考期 ▾`}
                </button>
              </div>
            ) : null}
          </div>
        ))}
      </div>

      {/* 投稿纠错入口 */}
      <div className="flex flex-col gap-3 border-t border-ink bg-paper p-3.5 sm:flex-row sm:items-center sm:justify-between md:p-5">
        <div className="min-w-0 space-y-1">
          <p className="font-display text-sm font-bold text-ink md:text-base">
            补充其他院系考期或提交勘误
          </p>
          <p className="text-xs leading-5 text-ink/70">
            提交后进入人工核实队列，请勿包含个人姓名、学号、座号或教师联系方式。
          </p>
        </div>

        <button
          type="button"
          onClick={() => onOpenScheduleSubmit(activeCategory)}
          className="inline-flex min-h-11 shrink-0 items-center justify-center border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:px-5"
        >
          投稿考期 / 纠错 →
        </button>
      </div>
    </section>
  );
}
