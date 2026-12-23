"use client";

import { useId } from "react";
import Collapse from "@/components/ui/collapse";
import { Textarea } from "@/components/ui/textarea";
import type {
  PortalPracticeFeedbackStatusResponse,
  PracticeFeedbackCategory,
} from "@/lib/api/types";
import { cn } from "@/lib/cn";
import {
  FEEDBACK_PRESETS,
  feedbackPlaceholder,
  feedbackTextareaLabel,
  type QuickAnswerChoices,
} from "@/lib/practice/feedback-presets";

const FEEDBACK_STATUS_LABEL: Record<
  PortalPracticeFeedbackStatusResponse["data"]["status"],
  string
> = {
  pending: "已受理",
  in_progress: "处理中",
  blocked: "暂时受阻",
  resolved: "已解决",
  archived: "已归档",
};

export interface QuizFeedbackPanelProps {
  open: boolean;
  onToggle: () => void;
  category: PracticeFeedbackCategory;
  onCategoryChange: (value: PracticeFeedbackCategory) => void;
  quickAnswerChoices: QuickAnswerChoices | null;
  suggestedAnswers: string[];
  onToggleSuggestedAnswer: (key: string) => void;
  detail: string;
  onDetailChange: (value: string) => void;
  submitting: boolean;
  message: string | null;
  status: PortalPracticeFeedbackStatusResponse["data"]["status"] | null;
  error: string | null;
  feedbackId: string | null;
  onSubmit: () => void;
  onRefreshStatus: (id: string) => void;
}

export function QuizFeedbackPanel({
  open,
  onToggle,
  category,
  onCategoryChange,
  quickAnswerChoices,
  suggestedAnswers,
  onToggleSuggestedAnswer,
  detail,
  onDetailChange,
  submitting,
  message,
  status,
  error,
  feedbackId,
  onSubmit,
  onRefreshStatus,
}: QuizFeedbackPanelProps) {
  const textareaId = useId();
  const errorId = useId();
  const showQuickAnswers = category === "wrong_answer" && quickAnswerChoices !== null;
  const textareaLabel = feedbackTextareaLabel(category, suggestedAnswers);
  const placeholder = feedbackPlaceholder(category, quickAnswerChoices !== null);

  return (
    <div data-feedback className="mt-5 border-t border-line pt-4">
      {/* 文字按钮的点击区撑到 44px 高，等量负外边距让文字和下面的面板都不挪位置。 */}
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className="-my-3.5 inline-flex min-h-11 items-center font-mono text-xs text-ink/60 transition-colors hover:text-accent-text"
      >
        {open ? "收起纠错 −" : "这道题有问题？提交纠错 +"}
      </button>

      <Collapse open={open}>
        <div className="mt-4 border border-dashed border-ink/25 p-4 md:p-5">
          <p className="font-mono text-xs text-ink/60">题内纠错</p>
          <div
            role="group"
            aria-label="纠错类型"
            className="mt-3 grid grid-cols-2 gap-2 sm:flex sm:flex-wrap"
          >
            {FEEDBACK_PRESETS.map((item, index) => (
              <button
                key={item.value}
                type="button"
                onClick={() => onCategoryChange(item.value)}
                aria-pressed={category === item.value}
                className={cn(
                  "min-h-11 border px-3 py-2 font-mono text-xs whitespace-nowrap transition-colors",
                  index === FEEDBACK_PRESETS.length - 1 && "col-span-2 sm:col-span-1",
                  category === item.value
                    ? "border-ink bg-ink text-paper"
                    : "border-line text-ink/60 hover:border-ink/40 hover:text-ink"
                )}
              >
                {item.label}
              </button>
            ))}
          </div>

          {showQuickAnswers && (
            <div
              data-feedback-quick-answers
              className="mt-3 border border-line bg-paper-raised p-3"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="font-mono text-xs text-ink/60">
                  {quickAnswerChoices.mode === "multi" ? "建议改为（可多选）" : "建议改为"}
                </p>
                {suggestedAnswers.length > 0 && (
                  <p className="font-mono text-xs text-accent-text">
                    已选：{suggestedAnswers.join("、")}（理由选填）
                  </p>
                )}
              </div>
              <div role="group" aria-label="建议答案" className="mt-2 flex flex-wrap gap-2">
                {quickAnswerChoices.choices.map((choice) => {
                  const active = suggestedAnswers.includes(choice.key);
                  return (
                    <button
                      key={choice.key}
                      type="button"
                      onClick={() => onToggleSuggestedAnswer(choice.key)}
                      aria-pressed={active}
                      className={cn(
                        "min-h-11 min-w-11 border px-3.5 py-2 font-mono text-xs transition-colors",
                        active
                          ? "border-accent bg-accent font-medium text-ink"
                          : "border-ink/30 bg-paper text-ink hover:border-ink"
                      )}
                    >
                      {choice.label}
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          <label
            htmlFor={textareaId}
            className="mt-4 block font-mono text-xs text-ink/60"
          >
            {textareaLabel}
          </label>
          <Textarea
            id={textareaId}
            value={detail}
            onChange={(event) => onDetailChange(event.target.value)}
            rows={3}
            maxLength={4000}
            placeholder={placeholder}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? errorId : undefined}
            className="mt-2"
          />
          {message && (
            <p role="status" className="mt-3 text-sm text-ink/70">
              {message}
              {status && (
                <span className="ml-2 border border-accent/60 px-1.5 py-0.5 font-mono text-xs text-accent-text">
                  {FEEDBACK_STATUS_LABEL[status]}
                </span>
              )}
            </p>
          )}
          {error && (
            <p id={errorId} role="alert" className="mt-3 text-sm text-accent-text">
              {error}
            </p>
          )}
          <div className="mt-4 flex flex-wrap gap-3">
            <button
              type="button"
              onClick={onSubmit}
              disabled={submitting}
              className={cn(
                "min-h-11 border px-5 py-2 font-mono text-xs transition-colors",
                submitting
                  ? "cursor-not-allowed border-line text-ink/30"
                  : "border-ink bg-ink text-paper hover:border-accent hover:bg-accent hover:text-ink"
              )}
            >
              {submitting ? "提交中…" : "提交纠错"}
            </button>
            {feedbackId && (
              <button
                type="button"
                onClick={() => onRefreshStatus(feedbackId)}
                className="min-h-11 border border-ink/30 px-4 py-2 font-mono text-xs transition-colors hover:border-ink"
              >
                刷新状态
              </button>
            )}
          </div>
          <p className="mt-3 font-mono text-xs leading-5 text-ink/60">
            提交后自动关联本题，核实后同步更新。
          </p>
        </div>
      </Collapse>
    </div>
  );
}
