"use client";

import { useId, useRef, type ClipboardEvent, type KeyboardEvent } from "react";
import type { PortalPracticeBlankResult } from "@/lib/api/types";
import { cn } from "@/lib/cn";
import {
  applyPastedBlanks,
  hasBlankAnswer,
  nextBlankFocusIndex,
  normalizeBlankDraft,
  resolveBlankResults,
  splitPastedBlankText,
} from "@/lib/practice/blank-answer";

export interface BlankAnswerInputProps {
  blankCount: number;
  inputModeHint?: "code" | "text";
  value: unknown;
  disabled: boolean;
  confirmed: boolean;
  blankResults?: PortalPracticeBlankResult[];
  onChange: (next: string | string[]) => void;
  onSubmit: () => void;
}

function formatSlotCode(slotNumber: number) {
  return String(slotNumber).padStart(2, "0");
}

export function BlankAnswerInput({
  blankCount,
  inputModeHint,
  value,
  disabled,
  confirmed,
  blankResults,
  onChange,
  onSubmit,
}: BlankAnswerInputProps) {
  const baseId = useId();
  const inputRefs = useRef<Array<HTMLInputElement | null>>([]);
  const count = Math.max(1, blankCount);
  const values = normalizeBlankDraft(value, count);
  const resolvedResults = confirmed ? resolveBlankResults(blankResults) : null;
  const isMulti = count >= 2;
  const isCompactGrid = count >= 6;
  const placeholder = inputModeHint === "code" ? "输入输出或代码结果" : "输入答案";

  const emit = (next: string[]) => {
    onChange(isMulti ? next : next[0] ?? "");
  };

  const handleSlotChange = (index: number, nextValue: string) => {
    if (disabled) return;
    const next = [...values];
    next[index] = nextValue;
    emit(next);
  };

  const handlePaste = (index: number, event: ClipboardEvent<HTMLInputElement>) => {
    if (!isMulti || disabled) return;
    const pasted = event.clipboardData?.getData("text") ?? "";
    const segments = splitPastedBlankText(pasted);
    if (!segments) return;
    event.preventDefault();
    const applied = applyPastedBlanks(values, index, segments);
    emit(applied.next);
    const target = inputRefs.current[applied.focusIndex];
    target?.focus();
  };

  const handleKeyDown = (index: number, event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key !== "Enter") return;
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    event.preventDefault();
    const nextIndex = nextBlankFocusIndex(values, index);
    if (nextIndex !== null) {
      inputRefs.current[nextIndex]?.focus();
      return;
    }
    if (!disabled && hasBlankAnswer(isMulti ? values : values[0], count)) {
      onSubmit();
    }
  };

  if (resolvedResults) {
    const correctCount = resolvedResults.filter((item) => item.correct).length;
    return (
      <div data-testid="blank-results-comparison" className="space-y-2">
        <div className="flex items-center justify-between gap-2 font-mono text-xs text-ink/60">
          <span>作答校对</span>
          {isMulti && (
            <span className="tabular-nums">
              {correctCount} / {resolvedResults.length} 正确
            </span>
          )}
        </div>
        {isCompactGrid ? (
          <div className="grid grid-cols-1 border-t border-t-ink sm:grid-cols-2 sm:border-l sm:border-l-line lg:grid-cols-3">
            {resolvedResults.map((item) => {
              const emptyUser = item.user_value.trim() === "";
              const slotCode = formatSlotCode(item.index);
              return (
                <div
                  key={item.index}
                  data-testid={`blank-result-${item.index}`}
                  data-correct={item.correct ? "true" : "false"}
                  className="flex min-w-0 items-baseline gap-2.5 border-b border-line py-2 sm:border-r sm:px-2.5"
                >
                  <span
                    className={cn(
                      "w-6 shrink-0 font-mono text-xs leading-5 tabular-nums",
                      item.correct ? "text-ink/60" : "text-accent-text"
                    )}
                  >
                    {slotCode}
                  </span>
                  <div className="min-w-0 flex-1 font-mono text-xs leading-5">
                    {item.correct ? (
                      <p className="wrap-anywhere text-ink">
                        {emptyUser ? "未填写" : item.user_value}
                      </p>
                    ) : (
                      <div className="flex flex-wrap items-baseline gap-x-1.5 gap-y-0.5">
                        <span
                          className={cn(
                            "wrap-anywhere text-accent-text",
                            !emptyUser && "line-through decoration-accent-text/70"
                          )}
                        >
                          {emptyUser ? "未填写" : item.user_value}
                        </span>
                        <span className="inline-flex min-w-0 items-baseline gap-x-1.5">
                          <span aria-hidden="true" className="shrink-0 text-ink/60">
                            →
                          </span>
                          <span className="sr-only">参考答案</span>
                          <span className="wrap-anywhere font-semibold text-ink">
                            {item.expected_value}
                          </span>
                        </span>
                      </div>
                    )}
                  </div>
                  <span
                    className={cn(
                      "shrink-0 font-mono text-xs leading-5",
                      item.correct ? "text-ink" : "text-accent-text"
                    )}
                  >
                    <span aria-hidden="true">{item.correct ? "✓" : "✗"}</span>
                    <span className="sr-only">{item.correct ? "正确" : "错误"}</span>
                  </span>
                </div>
              );
            })}
          </div>
        ) : (
          <div className="border-t border-ink">
            {resolvedResults.map((item) => {
              const emptyUser = item.user_value.trim() === "";
              const slotCode = formatSlotCode(item.index);
              return (
                <div
                  key={item.index}
                  data-testid={`blank-result-${item.index}`}
                  data-correct={item.correct ? "true" : "false"}
                  className="flex items-baseline gap-3 border-b border-line py-2.5"
                >
                  <span
                    className={cn(
                      "shrink-0 font-mono text-xs tabular-nums",
                      isMulti ? "w-8" : "w-10",
                      item.correct ? "text-ink/60" : "text-accent-text"
                    )}
                  >
                    {isMulti ? slotCode : "作答"}
                  </span>
                  <div className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2.5 gap-y-1 font-mono text-sm">
                    {item.correct ? (
                      <span className="wrap-anywhere text-ink">
                        {emptyUser ? "未填写" : item.user_value}
                      </span>
                    ) : (
                      <>
                        <span
                          className={cn(
                            "wrap-anywhere text-accent-text",
                            !emptyUser && "line-through decoration-accent-text/70"
                          )}
                        >
                          {emptyUser ? "未填写" : item.user_value}
                        </span>
                        <span className="inline-flex min-w-0 items-baseline gap-x-2">
                          <span aria-hidden="true" className="shrink-0 text-ink/60">
                            →
                          </span>
                          <span className="sr-only">参考答案</span>
                          <span className="wrap-anywhere font-semibold text-ink">
                            {item.expected_value}
                          </span>
                        </span>
                      </>
                    )}
                  </div>
                  <span
                    className={cn(
                      "shrink-0 font-mono text-sm",
                      item.correct ? "text-ink" : "text-accent-text"
                    )}
                  >
                    <span aria-hidden="true">{item.correct ? "✓" : "✗"}</span>
                    <span className="sr-only">{item.correct ? "正确" : "错误"}</span>
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </div>
    );
  }

  if (!isMulti) {
    const inputId = `${baseId}-blank-1`;
    return (
      <div className="border-t border-line">
        <div className="group flex items-stretch border-b border-line transition-colors focus-within:border-b-focus-ring">
          <label
            htmlFor={inputId}
            className="flex min-h-11 shrink-0 cursor-text items-center pr-4 font-mono text-xs text-ink/60 transition-colors group-focus-within:text-accent-text"
          >
            填写答案
          </label>
          <input
            id={inputId}
            ref={(node) => {
              inputRefs.current[0] = node;
            }}
            aria-label="填写答案"
            type="text"
            disabled={disabled}
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            enterKeyHint="done"
            value={values[0] ?? ""}
            onChange={(event) => handleSlotChange(0, event.target.value)}
            onKeyDown={(event) => handleKeyDown(0, event)}
            className="min-h-11 min-w-0 flex-1 bg-paper-raised px-3.5 py-2.5 font-mono text-sm text-ink outline-none transition-colors placeholder:text-ink/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:bg-paper disabled:text-ink/60"
            placeholder={placeholder}
          />
        </div>
      </div>
    );
  }

  if (isCompactGrid) {
    return (
      <div
        data-testid="multi-blank-group"
        data-blank-count={count}
        className="grid grid-cols-2 border-t border-l border-line sm:grid-cols-3 lg:grid-cols-4"
      >
        {values.map((slotValue, index) => {
          const slotNumber = index + 1;
          const slotCode = formatSlotCode(slotNumber);
          const inputId = `${baseId}-blank-${slotNumber}`;
          const isLast = index === count - 1;
          return (
            <div
              key={slotNumber}
              className={cn(
                "group relative flex min-h-11 min-w-0 items-stretch border-r border-b border-line transition-colors focus-within:z-10 focus-within:ring-2 focus-within:ring-inset focus-within:ring-focus-ring",
                disabled ? "bg-paper" : "bg-paper-raised"
              )}
            >
              <label
                htmlFor={inputId}
                className="flex min-h-11 w-8 shrink-0 cursor-text items-center justify-center pl-1 font-mono text-xs tabular-nums text-ink/60 transition-colors group-focus-within:text-accent-text"
              >
                <span className="sr-only">空 </span>
                {slotCode}
              </label>
              <input
                id={inputId}
                ref={(node) => {
                  inputRefs.current[index] = node;
                }}
                type="text"
                disabled={disabled}
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                enterKeyHint={isLast ? "done" : "next"}
                value={slotValue}
                onChange={(event) => handleSlotChange(index, event.target.value)}
                onPaste={(event) => handlePaste(index, event)}
                onKeyDown={(event) => handleKeyDown(index, event)}
                className="min-h-11 min-w-0 flex-1 bg-transparent py-2 pr-2.5 pl-1 font-mono text-sm text-ink outline-none disabled:cursor-not-allowed disabled:text-ink/60"
              />
            </div>
          );
        })}
      </div>
    );
  }

  return (
    <div
      data-testid="multi-blank-group"
      data-blank-count={count}
      className="border-t border-line"
    >
      {values.map((slotValue, index) => {
        const slotNumber = index + 1;
        const slotCode = formatSlotCode(slotNumber);
        const inputId = `${baseId}-blank-${slotNumber}`;
        const isLast = index === count - 1;
        return (
          <div
            key={slotNumber}
            className="group relative flex items-stretch border-b border-line transition-colors focus-within:z-10 focus-within:border-b-focus-ring"
          >
            <label
              htmlFor={inputId}
              className="flex min-h-11 w-9 shrink-0 cursor-text items-center font-mono text-xs tabular-nums text-ink/60 transition-colors group-focus-within:text-accent-text"
            >
              <span className="sr-only">空 </span>
              {slotCode}
            </label>
            <input
              id={inputId}
              ref={(node) => {
                inputRefs.current[index] = node;
              }}
              type="text"
              disabled={disabled}
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              enterKeyHint={isLast ? "done" : "next"}
              value={slotValue}
              onChange={(event) => handleSlotChange(index, event.target.value)}
              onPaste={(event) => handlePaste(index, event)}
              onKeyDown={(event) => handleKeyDown(index, event)}
              className="min-h-11 min-w-0 flex-1 bg-paper-raised px-3.5 py-2.5 font-mono text-sm text-ink outline-none transition-colors placeholder:text-ink/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:bg-paper disabled:text-ink/60"
              placeholder={placeholder}
            />
          </div>
        );
      })}
    </div>
  );
}
