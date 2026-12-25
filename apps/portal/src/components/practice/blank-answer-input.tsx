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
    return (
      <div
        data-testid="blank-results-comparison"
        className={cn(
          isCompactGrid ? "grid grid-cols-1 gap-2.5 sm:grid-cols-2" : "space-y-2.5"
        )}
      >
        {resolvedResults.map((item) => {
          const emptyUser = item.user_value.trim() === "";
          return (
            <div
              key={item.index}
              data-testid={`blank-result-${item.index}`}
              className={cn(
                "border p-3.5",
                item.correct ? "border-easy bg-paper-raised" : "border-accent bg-accent/5"
              )}
            >
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line pb-2">
                <span className="font-mono text-xs text-ink">
                  {isMulti ? `空 ${item.index}` : "作答对照"}
                </span>
                <span
                  className={cn(
                    "inline-flex items-center gap-1 px-2 py-0.5 font-mono text-xs",
                    item.correct ? "bg-easy text-paper-raised" : "bg-accent text-ink"
                  )}
                >
                  <span aria-hidden="true">{item.correct ? "✓" : "✗"}</span>
                  <span>{item.correct ? "正确" : "错误"}</span>
                </span>
              </div>
              <div className="mt-2.5 grid grid-cols-1 gap-2 sm:grid-cols-2">
                <div className="min-w-0">
                  <p className="font-mono text-xs text-ink/65">你的答案</p>
                  <p
                    className={cn(
                      "mt-1 break-all font-mono text-sm",
                      emptyUser ? "text-ink/65" : item.correct ? "text-ink" : "text-accent-text"
                    )}
                  >
                    {emptyUser ? "未填写" : item.user_value}
                  </p>
                </div>
                <div className="min-w-0 border-t border-line pt-2 sm:border-t-0 sm:border-l sm:pt-0 sm:pl-3">
                  <p className="font-mono text-xs text-ink/65">参考答案</p>
                  <p className="mt-1 break-all font-mono text-sm text-ink">
                    {item.expected_value}
                  </p>
                </div>
              </div>
            </div>
          );
        })}
      </div>
    );
  }

  if (!isMulti) {
    const inputId = `${baseId}-blank-1`;
    return (
      <div className="space-y-1.5">
        <label htmlFor={inputId} className="block font-mono text-xs text-ink/60">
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
          className="min-h-11 w-full border border-ink/30 bg-paper-raised px-4 py-2.5 font-mono text-sm text-ink outline-none transition-colors placeholder:text-ink/60 focus:border-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:bg-paper disabled:opacity-60"
          placeholder={placeholder}
        />
      </div>
    );
  }

  return (
    <div className="space-y-3" data-testid="multi-blank-group" data-blank-count={count}>
      <p className="font-mono text-xs text-ink/60">
        共 {count} 空 · 按 Enter 跳转下一空，支持粘贴多段内容自动拆分
      </p>
      <div
        className={cn(
          isCompactGrid
            ? "grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4"
            : "space-y-3"
        )}
      >
        {values.map((slotValue, index) => {
          const slotNumber = index + 1;
          const inputId = `${baseId}-blank-${slotNumber}`;
          const isLast = index === count - 1;
          return isCompactGrid ? (
            <div key={slotNumber} className="min-w-0 space-y-1">
              <label
                htmlFor={inputId}
                className="block font-mono text-xs text-ink/60"
              >
                空 {slotNumber}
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
                className="min-h-11 w-full border border-ink/30 bg-paper-raised px-3 py-2 font-mono text-sm text-ink outline-none transition-colors placeholder:text-ink/60 focus:border-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:bg-paper disabled:opacity-60"
                placeholder={`第 ${slotNumber} 空`}
              />
            </div>
          ) : (
            <div key={slotNumber} className="flex items-stretch">
              <label
                htmlFor={inputId}
                className="flex min-h-11 w-16 shrink-0 items-center justify-center border border-r-0 border-ink/30 bg-ink/5 px-2 font-mono text-xs text-ink/65"
              >
                空 {slotNumber}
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
                className="min-h-11 min-w-0 flex-1 border border-ink/30 bg-paper-raised px-4 py-2.5 font-mono text-sm text-ink outline-none transition-colors placeholder:text-ink/60 focus:border-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:bg-paper disabled:opacity-60"
                placeholder={placeholder}
              />
            </div>
          );
        })}
      </div>
    </div>
  );
}
