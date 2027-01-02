import type { OptionFeedbackState } from "@/lib/practice/answer-feedback";

/**
 * Post-score right-aligned glyph paired with OPTION_FEEDBACK_CLASS so colour
 * is never the only signal across Quiz and Listening.
 */
export function OptionFeedbackMark({
  state,
  correctSrLabel = "你的选择，正确",
  wrongSrLabel = "你的选择，错误",
  missedLabel = "正确答案",
}: {
  state: OptionFeedbackState;
  correctSrLabel?: string;
  wrongSrLabel?: string;
  missedLabel?: string;
}) {
  if (state === "correct") {
    return (
      <span className="shrink-0 font-mono text-xs">
        <span aria-hidden="true">✓</span>
        <span className="sr-only">{correctSrLabel}</span>
      </span>
    );
  }
  if (state === "wrong") {
    return (
      <span className="shrink-0 font-mono text-xs font-semibold text-accent-text">
        <span aria-hidden="true">✗</span>
        <span className="sr-only">{wrongSrLabel}</span>
      </span>
    );
  }
  if (state === "missed") {
    return <span className="shrink-0 font-mono text-xs">{missedLabel}</span>;
  }
  return null;
}
