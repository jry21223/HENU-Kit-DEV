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
 * Post-score look of one option (single, multi, and judge). Colour is never
 * the only signal: every non-neutral state also carries a glyph or text label.
 *
 * Wrong options use a restrained Swiss editorial outline (2px accent border via
 * 1px border + 1px inset ring to avoid layout shift, 5% warm tint over paper,
 * high-contrast ink text) instead of a solid accent fill, keeping total accent
 * area within the site's <=2% restraint rule.
 */
export const OPTION_FEEDBACK_CLASS: Record<OptionFeedbackState, string> = {
  correct: "border-ink bg-ink text-paper",
  wrong: "border-accent bg-accent/5 text-ink ring-1 ring-inset ring-accent",
  // Inset ring doubles the outline without growing the box when the result lands.
  missed: "border-ink bg-paper text-ink ring-1 ring-inset ring-ink",
  neutral: "border-line text-ink/60",
};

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
