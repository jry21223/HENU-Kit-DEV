import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { BlankAnswerInput } from "./blank-answer-input";

const noop = () => {};

describe("BlankAnswerInput Swiss/Braun layout", () => {
  it("renders 2-5 blanks as a hairline parameter table without grey prefix blocks or helper prose", () => {
    const html = renderToStaticMarkup(
      <BlankAnswerInput
        blankCount={3}
        inputModeHint="code"
        value={["1000", "", ""]}
        disabled={false}
        confirmed={false}
        onChange={noop}
        onSubmit={noop}
      />
    );

    expect(html).toContain('data-testid="multi-blank-group"');
    expect(html).toContain('data-blank-count="3"');
    expect(html).toContain("border-t border-line");
    expect(html).toContain("01");
    expect(html).toContain("02");
    expect(html).toContain("03");
    // No heavy grey prefix block and no verbose helper copy.
    expect(html).not.toContain("bg-ink/5");
    expect(html).not.toContain("按 Enter 跳转");
    expect(html).not.toContain("支持粘贴");
    expect(html).not.toContain("空 1");
  });

  it("renders 6+ blanks as a shared-1px compact Swiss grid without duplicate slot placeholders", () => {
    const html = renderToStaticMarkup(
      <BlankAnswerInput
        blankCount={15}
        inputModeHint="text"
        value={Array.from({ length: 15 }, () => "")}
        disabled={false}
        confirmed={false}
        onChange={noop}
        onSubmit={noop}
      />
    );

    expect(html).toContain('data-blank-count="15"');
    expect(html).toContain("grid-cols-2");
    expect(html).toContain("lg:grid-cols-4");
    expect(html).toContain("01");
    expect(html).toContain("15");
    expect(html).not.toContain("第 1 空");
    expect(html).not.toContain("第 15 空");
    expect(html).not.toContain("按 Enter 跳转");
    expect(html).not.toContain("bg-ink/5");
  });

  it("renders graded 3-blank proofread table using only ink and accent-text without green badges or heavy cards", () => {
    const html = renderToStaticMarkup(
      <BlankAnswerInput
        blankCount={3}
        inputModeHint="code"
        value={["1000", "100", "10"]}
        disabled={true}
        confirmed={true}
        blankResults={[
          { index: 1, user_value: "1000", correct: true, expected_value: "1000" },
          { index: 2, user_value: "100", correct: false, expected_value: "1000" },
          { index: 3, user_value: "10", correct: true, expected_value: "10" },
        ]}
        onChange={noop}
        onSubmit={noop}
      />
    );

    expect(html).toContain('data-testid="blank-results-comparison"');
    expect(html).toContain("border-t border-ink");
    expect(html).toContain("2 / 3 正确");
    expect(html).toContain("line-through");
    expect(html).toContain("text-accent-text");
    expect(html).toContain("→");
    expect(html).toContain("✓");
    expect(html).toContain("✗");
    // Strictly zero green tokens and zero heavy tinted card/pill backgrounds.
    expect(html).not.toContain("easy");
    expect(html).not.toContain("emerald");
    expect(html).not.toContain("bg-accent");
  });

  it("renders graded 15-blank proofread grid compactly without green tokens", () => {
    const results = Array.from({ length: 15 }, (_, index) => ({
      index: index + 1,
      user_value: index === 4 ? "wrong" : `v${index + 1}`,
      correct: index !== 4,
      expected_value: `v${index + 1}`,
    }));
    const html = renderToStaticMarkup(
      <BlankAnswerInput
        blankCount={15}
        inputModeHint="text"
        value={results.map((item) => item.user_value)}
        disabled={true}
        confirmed={true}
        blankResults={results}
        onChange={noop}
        onSubmit={noop}
      />
    );

    expect(html).toContain("sm:grid-cols-2");
    expect(html).toContain("lg:grid-cols-3");
    expect(html).toContain("border-t-ink");
    expect(html).toContain("14 / 15 正确");
    expect(html).toContain("15");
    expect(html).not.toContain("easy");
    expect(html).not.toContain("emerald");
    expect(html).not.toContain("bg-accent");
  });
});
