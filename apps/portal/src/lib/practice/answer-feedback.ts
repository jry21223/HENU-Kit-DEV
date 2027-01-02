import { cn } from "@/lib/cn";

/**
 * How one answer option reads after the server has scored the question.
 *
 * - correct: the learner picked it and it is part of the answer.
 * - wrong:   the learner picked it but it is not part of the answer.
 * - missed:  the learner did not pick it but it is part of the answer.
 * - neutral: not picked, not part of the answer.
 *
 * Whether the whole question counts as right is never derived here: it is the
 * server's `correct` verdict, so a partly right multi-choice pick stays wrong.
 */
export type OptionFeedbackState = "correct" | "wrong" | "missed" | "neutral";

/**
 * Shared option-row geometry across Quiz (`/practice/quiz`) and Listening
 * (`/practice/training/[session_id]`).
 */
export const OPTION_ROW_BASE_CLASS =
  "flex min-h-11 w-full items-center gap-4 border px-4 py-3 text-left text-base leading-7 transition-colors";

/**
 * Shared pre-score option styling across Quiz and Listening.
 * Selected rows use the ink border plus a 4px left accent rule (no orange fill).
 */
export const OPTION_PRE_SCORE_CLASS = {
  // Inset shadow adds the 3px inner accent rule without growing the 1px border (0px horizontal shift).
  selected: "border-ink shadow-[inset_3px_0_0_var(--color-accent)]",
  idle: "border-line hover:border-ink/40",
  locked: "border-line opacity-50",
} as const;

/**
 * Post-score look of one option (single, multi, judge, and listening). Colour
 * is never the only signal: every non-neutral state also carries a glyph or
 * text label from OptionFeedbackMark.
 *
 * Wrong options use a restrained Swiss editorial outline (2px accent border via
 * 1px border + 1px inset ring to avoid layout shift, 5% warm tint over light
 * paper, neutral raised charcoal in dark mode to avoid muddy brown blending,
 * high-contrast ink text) instead of a solid accent fill.
 */
export const OPTION_FEEDBACK_CLASS: Record<OptionFeedbackState, string> = {
  correct: "border-ink bg-ink text-paper",
  wrong: "border-accent bg-accent/5 text-ink ring-1 ring-inset ring-accent dark:bg-paper-raised",
  // Inset ring doubles the outline without growing the box when the result lands.
  missed: "border-ink bg-paper text-ink ring-1 ring-inset ring-ink",
  neutral: "border-line text-ink/60",
};

/**
 * Returns the complete option row class for a single pre-score or post-score
 * choice row so Quiz and Listening render identical state visuals.
 */
export function optionRowClass(input: {
  feedback?: OptionFeedbackState | null;
  selected?: boolean;
  locked?: boolean;
}): string {
  const { feedback, selected = false, locked = false } = input;
  return cn(
    OPTION_ROW_BASE_CLASS,
    !feedback && selected && OPTION_PRE_SCORE_CLASS.selected,
    !feedback && !selected && !locked && OPTION_PRE_SCORE_CLASS.idle,
    !feedback && !selected && locked && OPTION_PRE_SCORE_CLASS.locked,
    feedback && OPTION_FEEDBACK_CLASS[feedback]
  );
}

/** Shared monospace option index (A/B/C/D) class across Quiz and Listening. */
export function optionLetterClass(feedback?: OptionFeedbackState | null): string {
  return cn(
    "w-4 shrink-0 font-mono text-xs",
    feedback === "wrong" && "font-semibold text-accent-text",
    feedback === "correct" && "text-paper",
    feedback === "missed" && "text-ink"
  );
}

/**
 * Post-score verdict badge ("✓ 回答正确" / "✗ 回答错误").
 * Wrong verdict uses a crisp 1px accent outline, 5% warm tint, and #BB3800
 * accent-text (>= 4.5:1 WCAG AA contrast on paper + 5% accent tint).
 */
export const VERDICT_BADGE_CLASS: Record<"correct" | "wrong", string> = {
  correct: "border-ink bg-ink text-paper",
  wrong: "border-accent bg-accent/5 text-accent-text",
};

/**
 * Post-score jump cell styling in the desktop and mobile answer sheets.
 * Mirrors the wrong-answer editorial outline without solid accent fills.
 */
export const ANSWER_SHEET_RESULT_CLASS: Record<"correct" | "wrong", string> = {
  correct: "border-ink bg-ink text-paper",
  wrong: "border-accent bg-accent/5 font-semibold text-accent-text ring-1 ring-inset ring-accent",
};

function stateFor(selected: boolean, expected: boolean): OptionFeedbackState {
  if (expected) return selected ? "correct" : "missed";
  return selected ? "wrong" : "neutral";
}

/** True when the server's expected answer names this option by index or text. */
export function optionIsExpected(expectedAnswer: unknown, option: string, index: number): boolean {
  if (Array.isArray(expectedAnswer)) return expectedAnswer.some((item) => optionIsExpected(item, option, index));
  return expectedAnswer === index || expectedAnswer === option;
}

export function choiceOptionState(input: {
  selected: boolean;
  expectedAnswer: unknown;
  option: string;
  index: number;
}): OptionFeedbackState {
  return stateFor(input.selected, optionIsExpected(input.expectedAnswer, input.option, input.index));
}

export function judgeOptionState(input: {
  selected: boolean;
  expectedAnswer: unknown;
  value: boolean;
}): OptionFeedbackState {
  return stateFor(input.selected, input.expectedAnswer === input.value);
}
