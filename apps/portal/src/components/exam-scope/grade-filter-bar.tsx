"use client";

import type {
  ExamScopeGrade,
  ExamScopeGradeOption,
} from "@/data/exam-scope";
import { cn } from "@/lib/cn";

export function GradeFilterBar({
  options,
  selected,
  onSelect,
  ariaLabel = "按年级筛选课程范围",
  testId = "exam-scope-grade-filter",
}: {
  options: readonly ExamScopeGradeOption[];
  selected: ExamScopeGrade | "all";
  onSelect: (grade: ExamScopeGrade | "all") => void;
  ariaLabel?: string;
  testId?: string;
}) {
  if (options.length <= 1) {
    return null;
  }

  return (
    <div
      role="group"
      aria-label={ariaLabel}
      data-testid={testId}
      className="-mx-1 flex flex-nowrap items-center gap-1.5 overflow-x-auto px-1 py-0.5"
    >
      {options.map((option) => {
        const active = selected === option.id;
        return (
          <button
            key={option.id}
            type="button"
            aria-pressed={active}
            data-testid={`grade-filter-${option.id}`}
            onClick={() => onSelect(option.id)}
            className={cn(
              "wall-btn inline-flex min-h-11 shrink-0 items-center gap-1.5 whitespace-nowrap border px-3 font-mono text-xs font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:px-3.5",
              active
                ? "border-ink bg-ink text-paper"
                : "border-line bg-paper-raised text-ink/80 hover:border-ink hover:text-ink"
            )}
          >
            <span>{option.label}</span>
            <span
              className={cn(
                "tabular-nums",
                active ? "text-accent" : "text-ink/65"
              )}
            >
              {option.count}
            </span>
          </button>
        );
      })}
    </div>
  );
}
