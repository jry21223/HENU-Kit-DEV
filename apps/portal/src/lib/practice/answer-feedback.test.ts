import { describe, expect, it } from "vitest";
import {
  ANSWER_SHEET_RESULT_CLASS,
  choiceOptionState,
  judgeOptionState,
  OPTION_FEEDBACK_CLASS,
  OPTION_PRE_SCORE_CLASS,
  OPTION_ROW_BASE_CLASS,
  optionLetterClass,
  optionRowClass,
  VERDICT_BADGE_CLASS,
} from "./answer-feedback";

const options = ["甲", "乙", "丙", "丁"];

describe("choiceOptionState", () => {
  it("single: marks the chosen right option, the chosen wrong option and the missed right option apart", () => {
    // expected = index 1, user picked index 0
    expect(choiceOptionState({ selected: true, expectedAnswer: 1, option: options[0], index: 0 })).toBe("wrong");
    expect(choiceOptionState({ selected: false, expectedAnswer: 1, option: options[1], index: 1 })).toBe("missed");
    expect(choiceOptionState({ selected: false, expectedAnswer: 1, option: options[2], index: 2 })).toBe("neutral");
    expect(choiceOptionState({ selected: true, expectedAnswer: 1, option: options[1], index: 1 })).toBe("correct");
  });

  it("multi: a partial pick leaves the unpicked right option as missed instead of looking chosen", () => {
    // expected BD = [1, 3], user picked only B
    const expected = [1, 3];
    expect(choiceOptionState({ selected: true, expectedAnswer: expected, option: options[1], index: 1 })).toBe("correct");
    expect(choiceOptionState({ selected: false, expectedAnswer: expected, option: options[3], index: 3 })).toBe("missed");
    expect(choiceOptionState({ selected: true, expectedAnswer: expected, option: options[0], index: 0 })).toBe("wrong");
    expect(choiceOptionState({ selected: false, expectedAnswer: expected, option: options[2], index: 2 })).toBe("neutral");
  });

  it("accepts an expected answer given as option text", () => {
    expect(choiceOptionState({ selected: false, expectedAnswer: ["乙"], option: options[1], index: 1 })).toBe("missed");
  });
});

describe("judgeOptionState", () => {
  it("shows a wrong judge pick as wrong and the other side as the correct answer", () => {
    expect(judgeOptionState({ selected: true, expectedAnswer: false, value: true })).toBe("wrong");
    expect(judgeOptionState({ selected: false, expectedAnswer: false, value: false })).toBe("missed");
  });

  it("shows a right judge pick as correct and leaves the other side neutral", () => {
    expect(judgeOptionState({ selected: true, expectedAnswer: true, value: true })).toBe("correct");
    expect(judgeOptionState({ selected: false, expectedAnswer: true, value: false })).toBe("neutral");
  });
});

describe("wrong-answer Swiss editorial outline classes", () => {
  it("styles wrong option rows with a 2px accent outline, subtle warm tint, ink text, and zero solid bg-accent fill", () => {
    const tokens = OPTION_FEEDBACK_CLASS.wrong.split(/\s+/);
    expect(tokens).toContain("border-accent");
    expect(tokens).toContain("ring-1");
    expect(tokens).toContain("ring-inset");
    expect(tokens).toContain("ring-accent");
    expect(tokens).toContain("bg-accent/5");
    expect(tokens).toContain("text-ink");
    expect(tokens).not.toContain("bg-accent");
  });

  it("styles the wrong verdict badge with crisp accent border, subtle warm tint, deep accent-text, and zero solid bg-accent fill", () => {
    const tokens = VERDICT_BADGE_CLASS.wrong.split(/\s+/);
    expect(tokens).toContain("border-accent");
    expect(tokens).toContain("bg-accent/5");
    expect(tokens).toContain("text-accent-text");
    expect(tokens).not.toContain("bg-accent");
  });

  it("styles wrong answer-sheet cells with the same restrained outline and zero solid bg-accent fill", () => {
    const tokens = ANSWER_SHEET_RESULT_CLASS.wrong.split(/\s+/);
    expect(tokens).toContain("border-accent");
    expect(tokens).toContain("ring-1");
    expect(tokens).toContain("ring-inset");
    expect(tokens).toContain("ring-accent");
    expect(tokens).toContain("bg-accent/5");
    expect(tokens).toContain("text-accent-text");
    expect(tokens).not.toContain("bg-accent");
  });

  it("keeps correct and missed option states clearly distinguishable in deep ink", () => {
    expect(OPTION_FEEDBACK_CLASS.correct.split(/\s+/)).toEqual(
      expect.arrayContaining(["border-ink", "bg-ink", "text-paper"])
    );
    expect(OPTION_FEEDBACK_CLASS.missed.split(/\s+/)).toEqual(
      expect.arrayContaining(["border-ink", "bg-paper", "text-ink", "ring-1", "ring-inset", "ring-ink"])
    );
    expect(OPTION_FEEDBACK_CLASS.wrong.split(/\s+/)).toContain("dark:bg-paper-raised");
    expect(VERDICT_BADGE_CLASS.correct.split(/\s+/)).toEqual(
      expect.arrayContaining(["border-ink", "bg-ink", "text-paper"])
    );
  });

  it("shares identical pre-score and post-score option row and letter styles across Quiz and Listening", () => {
    expect(OPTION_ROW_BASE_CLASS.split(/\s+/)).toEqual(
      expect.arrayContaining(["min-h-11", "items-center", "gap-4", "border", "px-4", "py-3", "text-base"])
    );
    expect(optionRowClass({ selected: true })).toContain(OPTION_PRE_SCORE_CLASS.selected);
    expect(optionRowClass({ selected: false, locked: false })).toContain(OPTION_PRE_SCORE_CLASS.idle);
    expect(optionRowClass({ selected: false, locked: true })).toContain(OPTION_PRE_SCORE_CLASS.locked);
    expect(optionRowClass({ feedback: "wrong", selected: true })).toContain(OPTION_FEEDBACK_CLASS.wrong);
    expect(optionRowClass({ feedback: "correct", selected: true })).toContain(OPTION_FEEDBACK_CLASS.correct);
    expect(optionRowClass({ feedback: "missed" })).toContain(OPTION_FEEDBACK_CLASS.missed);
    expect(optionRowClass({ feedback: "neutral" })).toContain(OPTION_FEEDBACK_CLASS.neutral);
    expect(optionRowClass({ feedback: "neutral", selected: true, locked: true })).toContain(
      OPTION_FEEDBACK_CLASS.neutral
    );
    expect(optionRowClass({ feedback: "neutral", selected: true, locked: true })).not.toContain(
      OPTION_PRE_SCORE_CLASS.selected
    );
    expect(optionRowClass({ feedback: "neutral", selected: true, locked: true })).not.toContain("opacity-50");
    expect(optionLetterClass("wrong")).toContain("text-accent-text");
    expect(optionLetterClass("correct")).toContain("text-paper");
  });
});
