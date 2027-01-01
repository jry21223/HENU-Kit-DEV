"use client";

import type {
  ExamScopeCollegeWallEntry,
  ExamScopeCourse,
} from "@/data/exam-scope";
import { cn } from "@/lib/cn";

function desktopSpanClass(
  entry: ExamScopeCollegeWallEntry,
  filledCount: number,
  blankCount: number,
  blankIndex: number
): string {
  if (!entry.isBlank) {
    if (filledCount === 1) return "md:col-span-12";
    if (filledCount === 2) {
      return entry.count > 2 ? "md:col-span-6" : "md:col-span-6";
    }
    if (filledCount === 3) return "md:col-span-4";
    return "md:col-span-6 lg:col-span-4";
  }

  if (blankCount === 4) return "md:col-span-3";
  if (blankCount === 3) return "md:col-span-4";
  if (blankCount === 2) return "md:col-span-6";
  if (blankCount === 1) return "md:col-span-12";
  // 5+ 留白砖时按每行最多 4 块匀称排布
  if (blankCount % 3 === 0) return "md:col-span-4";
  void blankIndex;
  return "md:col-span-3";
}

function statusDotClass(course: ExamScopeCourse): string {
  if (course.verificationStatus === "verified") {
    return "bg-accent border border-ink";
  }
  if (course.verificationStatus === "pending_review") {
    return "bg-mid border border-ink/70";
  }
  if (course.verificationStatus === "inferred") {
    return "bg-paper border border-dashed border-ink/80";
  }
  return "bg-paper border border-accent-text";
}

function statusSummaryText(entry: ExamScopeCollegeWallEntry): string {
  const parts: string[] = [];
  if (entry.verifiedCount > 0) parts.push(`${entry.verifiedCount} 已核实`);
  if (entry.pendingCount > 0) parts.push(`${entry.pendingCount} 待复核`);
  if (entry.inferredCount > 0) parts.push(`${entry.inferredCount} 往年推断`);
  if (entry.collectingCount > 0) parts.push(`${entry.collectingCount} 补充中`);
  return parts.join(" · ");
}

export function CollegeWallGrid({
  entries,
  onSelectCollege,
  onSelectBlankCollege,
}: {
  entries: readonly ExamScopeCollegeWallEntry[];
  onSelectCollege: (entry: ExamScopeCollegeWallEntry) => void;
  onSelectBlankCollege: (entry: ExamScopeCollegeWallEntry) => void;
}) {
  const filledEntries = entries.filter((entry) => !entry.isBlank);
  const blankEntries = entries.filter((entry) => entry.isBlank);

  return (
    <section
      aria-label="学院分块范围墙"
      data-testid="exam-scope-college-wall"
      className="mt-4 grid grid-cols-2 gap-2.5 sm:gap-3.5 md:mt-6 md:grid-cols-12 md:gap-4"
    >
      {filledEntries.map((entry, index) => {
        const brickCode = String(index + 1).padStart(2, "0");
        const spanClass = desktopSpanClass(
          entry,
          filledEntries.length,
          blankEntries.length,
          0
        );
        const summaryLabel = statusSummaryText(entry);

        return (
          <button
            key={entry.id}
            type="button"
            data-testid={`college-brick-${entry.id}`}
            data-brick-kind="filled"
            onClick={() => onSelectCollege(entry)}
            style={{ animationDelay: `${index * 55}ms` }}
            className={cn(
              "wall-brick wall-brick-in group flex min-h-[136px] flex-col justify-between border border-r-2 border-b-2 border-ink bg-paper-raised p-3.5 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 sm:min-h-[160px] sm:p-5 md:min-h-[192px] md:p-6",
              spanClass
            )}
          >
            {/* 顶栏：序号与轻量状态小点（每点对应一门课程） */}
            <div className="flex w-full items-center justify-between gap-2">
              <span className="font-mono text-xs tracking-widest text-accent-text">
                {brickCode}
              </span>
              <span
                aria-hidden="true"
                className="flex flex-wrap items-center justify-end gap-1 sm:gap-1.5"
              >
                {entry.courses.map((course) => (
                  <span
                    key={course.id}
                    className={cn("size-2 shrink-0", statusDotClass(course))}
                  />
                ))}
              </span>
            </div>

            {/* 学院主标题与收录计数（固定最小底部高度保证移动端并排标题基线对齐） */}
            <div className="mt-4 flex w-full flex-1 flex-col justify-end md:mt-6">
              <div className="flex items-end justify-between gap-2">
                <h2 className="min-w-0 font-display text-lg leading-tight font-bold text-ink sm:text-2xl md:text-3xl">
                  {entry.label}
                </h2>
                <span
                  aria-hidden="true"
                  className="shrink-0 font-mono text-sm text-ink transition-transform duration-200 ease-out group-hover:translate-x-1 motion-reduce:transform-none motion-reduce:transition-none md:text-base"
                >
                  →
                </span>
              </div>

              <div className="mt-2 flex min-h-[3.75rem] flex-col gap-0.5 border-t border-line pt-2 md:min-h-0 md:flex-row md:flex-wrap md:items-center md:gap-x-3 md:gap-y-1 md:pt-2.5">
                <span className="font-mono text-xs font-semibold tabular-nums text-ink md:text-sm">
                  {entry.count} 门课程
                </span>
                {summaryLabel ? (
                  <span className="text-xs leading-4 text-ink/65">
                    {summaryLabel}
                  </span>
                ) : null}
              </div>
            </div>
          </button>
        );
      })}

      {blankEntries.map((entry, index) => {
        const brickCode = String(filledEntries.length + index + 1).padStart(
          2,
          "0"
        );
        const spanClass = desktopSpanClass(
          entry,
          filledEntries.length,
          blankEntries.length,
          index
        );

        return (
          <button
            key={entry.id}
            type="button"
            data-testid={`college-brick-${entry.id}`}
            data-brick-kind="blank"
            onClick={() => onSelectBlankCollege(entry)}
            style={{
              animationDelay: `${(filledEntries.length + index) * 45}ms`,
            }}
            className={cn(
              "wall-brick wall-brick-in group flex min-h-[104px] flex-col justify-between border border-dashed border-ink/30 bg-paper/70 p-3 text-left hover:border-solid hover:border-ink/60 hover:bg-paper-raised focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 sm:min-h-[120px] sm:p-4 md:min-h-[144px] md:p-5",
              spanClass
            )}
          >
            <div className="flex w-full items-center justify-between gap-2">
              <span className="font-mono text-xs tracking-widest text-ink/60">
                {brickCode}
              </span>
              <span
                aria-hidden="true"
                className="font-mono text-sm leading-none text-accent-text transition-transform duration-200 ease-out group-hover:scale-125 motion-reduce:transform-none motion-reduce:transition-none"
              >
                +
              </span>
            </div>

            <div className="mt-3 w-full space-y-1">
              <h2 className="font-display text-sm leading-snug font-medium text-ink/80 group-hover:text-ink md:text-base">
                {entry.shortLabel}
              </h2>
              <p className="font-mono text-xs text-ink/65">
                待补充 · 欢迎来投
              </p>
            </div>
          </button>
        );
      })}
    </section>
  );
}
