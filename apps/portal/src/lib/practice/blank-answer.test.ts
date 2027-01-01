import { describe, expect, it } from "vitest";
import {
  applyPastedBlanks,
  formatBlankExpectedSummary,
  hasBlankAnswer,
  nextBlankFocusIndex,
  normalizeBlankDraft,
  resolveBlankCount,
  splitPastedBlankText,
  stripLegacyBlankSeparatorHint,
} from "./blank-answer";

describe("resolveBlankCount", () => {
  it("uses server blank_count when provided", () => {
    expect(resolveBlankCount({ type: "blank", content: "____", blank_count: 18 })).toBe(18);
    expect(resolveBlankCount({ type: "blank", content: "[填空1]", blank_count: 1 })).toBe(1);
  });

  it("falls back to stem [填空N] markers when blank_count is omitted", () => {
    expect(resolveBlankCount({ type: "blank", content: "[填空1]\n[填空2]\n[填空3]" })).toBe(3);
    expect(resolveBlankCount({ type: "blank", content: "只有一个空" })).toBe(1);
    expect(resolveBlankCount({ type: "single", content: "[填空1][填空2]" })).toBe(0);
  });
});

describe("stripLegacyBlankSeparatorHint", () => {
  it("removes hardcoded English semicolon instructions when multi-blank inputs are active", () => {
    const stem = [
      "以下代码运行结果为：",
      "[填空1]",
      "[填空2]",
      "[填空3]",
      "```python",
      "print(1)",
      "```",
      "请按空格编号顺序作答，各答案之间用英文分号（;）分隔。",
    ].join("\n");

    const cleaned = stripLegacyBlankSeparatorHint(stem, 3);
    expect(cleaned).not.toContain("英文分号");
    expect(cleaned).toContain("print(1)");
    expect(cleaned.endsWith("```")).toBe(true);
  });

  it("preserves content unchanged for single-blank questions and inside code fences", () => {
    const stem = "```python\n# 请按空格编号顺序作答，各答案之间用英文分号（;）分隔。\nprint(1)\n```";
    expect(stripLegacyBlankSeparatorHint(stem, 3)).toBe(stem);
    expect(stripLegacyBlankSeparatorHint("请按空格编号顺序作答，各答案之间用英文分号（;）分隔。", 1)).toContain("英文分号");
  });
});

describe("multi-blank draft, paste splitting, and Enter focus flow", () => {
  it("normalizes drafts and checks non-empty answers", () => {
    expect(normalizeBlankDraft(undefined, 3)).toEqual(["", "", ""]);
    expect(hasBlankAnswer(["", "   ", ""], 3)).toBe(false);
    expect(hasBlankAnswer(["1000", "", ""], 3)).toBe(true);
    expect(hasBlankAnswer("  main ", 1)).toBe(true);
    expect(hasBlankAnswer("   ", 1)).toBe(false);
  });

  it("splits pasted text on ASCII semicolons, fullwidth semicolons, and newlines", () => {
    expect(splitPastedBlankText("1000;1000;10")).toEqual(["1000", "1000", "10"]);
    expect(splitPastedBlankText("局部 x= 110；全局 x= 110；")).toEqual(["局部 x= 110", "全局 x= 110"]);
    expect(splitPastedBlankText("时序\n组合\n组合\n")).toEqual(["时序", "组合", "组合"]);
    expect(splitPastedBlankText("single-token")).toBeNull();
  });

  it("fills slots sequentially from startIndex and focuses next empty slot", () => {
    const applied = applyPastedBlanks(["", "", "", ""], 0, ["1000", "1000"]);
    expect(applied.next).toEqual(["1000", "1000", "", ""]);
    expect(applied.focusIndex).toBe(2);

    const middle = applyPastedBlanks(["1000", "", ""], 1, ["1000", "10"]);
    expect(middle.next).toEqual(["1000", "1000", "10"]);
    expect(middle.focusIndex).toBe(2);
  });

  it("advances Enter to the next unfilled blank and returns null on the last blank", () => {
    expect(nextBlankFocusIndex(["1000", "", ""], 0)).toBe(1);
    expect(nextBlankFocusIndex(["1000", "1000", ""], 0)).toBe(2);
    expect(nextBlankFocusIndex(["1000", "1000", "10"], 0)).toBe(1);
    expect(nextBlankFocusIndex(["1000", "1000", "10"], 2)).toBeNull();
    expect(nextBlankFocusIndex(["10"], 0)).toBeNull();
  });

  it("formats array expected answers cleanly", () => {
    expect(formatBlankExpectedSummary(["1000;1000;10", "func2中的a= 1000;func1中的a= 1000;10"])).toBe(
      "1000;1000;10 / func2中的a= 1000;func1中的a= 1000;10"
    );
  });
});
