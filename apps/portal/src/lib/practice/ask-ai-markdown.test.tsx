import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import QuestionMarkdown from "@/components/practice/question-markdown";
import { compactStemPreview, normalizeAiMarkdown } from "./ask-ai-markdown";

describe("ask-ai Markdown & LaTeX normalizer", () => {
  it("converts inline \\(...\\) and display \\[...\\] into KaTeX without errors", () => {
    const raw = String.raw`已知 \(X \sim \chi^2(6)\)、\(Y \sim \chi^2(9)\) 相互独立，则 \(T = \frac{X/6}{Y/9} \sim F(6,9)\)。

密度函数分段形式如下：
\[
f(x) = \begin{cases}
\frac{1}{2} e^{-x/2}, & x > 0 \\
0, & x \le 0
\end{cases}
\]

以及协方差矩阵与积分验证：
\[
\Sigma = \begin{pmatrix} 1 & \rho \\ \rho & 1 \end{pmatrix}, \quad \int_0^{+\infty} \sum_{k=1}^{n} \frac{x^k}{k!} e^{-x} \, dx
\]`;

    const normalized = normalizeAiMarkdown(raw);
    const html = renderToStaticMarkup(<QuestionMarkdown content={normalized} />);

    expect(html).not.toContain("katex-error");
    expect(html).not.toContain("\\(");
    expect(html).not.toContain("\\[");
    expect(html.match(/class="katex"/g)?.length).toBeGreaterThanOrEqual(5);
    expect(html.match(/class="katex-display"/g)).toHaveLength(2);
    expect(html).toContain("mfrac");
    expect(html).toContain("mtable");
  });

  it("preserves backslashes and parens inside fenced code blocks and inline code", () => {
    const raw = [
      "行内代码 `\\(a + b\\)` 与 `\\[x_1, x_2\\]` 必须保持原样。",
      "",
      "```python",
      'pattern = r"\\(group\\) and \\[0-9\\]"',
      "def solve(x):",
      "    return f'\\({x}\\)'",
      "```",
      "",
      "```c",
      'printf("\\(escaped\\) and \\[arr\\]\\n");',
      "```",
      "",
      "正文公式 \\(E(X) = \\mu\\) 仍正常渲染。",
    ].join("\n");

    const normalized = normalizeAiMarkdown(raw);
    expect(normalized).toContain("`\\(a + b\\)`");
    expect(normalized).toContain("`\\[x_1, x_2\\]`");
    expect(normalized).toContain('pattern = r"\\(group\\) and \\[0-9\\]"');
    expect(normalized).toContain('printf("\\(escaped\\) and \\[arr\\]\\n");');

    const html = renderToStaticMarkup(<QuestionMarkdown content={normalized} />);
    expect(html).toContain("language-python");
    expect(html).toContain("language-c");
    expect(html).toContain("\\(a + b\\)");
    expect(html).toContain("\\[x_1, x_2\\]");
    expect(html).toContain('class="katex"');
    expect(html).not.toContain("katex-error");
  });

  it("renders Markdown comparison tables alongside LaTeX formulas", () => {
    const raw = [
      "| 分布 | 统计量表达式 | 自由度 |",
      "| --- | --- | --- |",
      "| 卡方分布 | \\(\\chi^2 = \\sum_{i=1}^n Z_i^2\\) | \\(n\\) |",
      "| F 分布 | \\(F = \\frac{U/m}{V/n}\\) | \\((m, n)\\) |",
    ].join("\n");

    const html = renderToStaticMarkup(<QuestionMarkdown content={normalizeAiMarkdown(raw)} />);
    expect(html).toContain("<table>");
    expect(html).toContain("<thead>");
    expect(html).toContain("卡方分布");
    expect(html.match(/class="katex"/g)?.length).toBe(4);
    expect(html).not.toContain("katex-error");
  });

  it("handles unclosed streaming math and code fences without KaTeX errors", () => {
    const samples = [
      String.raw`先推导：\[ \begin{cases} \frac{1}{2} & x > 0`,
      String.raw`行内推导一半：\( \sum_{i=1}^{n} X_i`,
      String.raw`双美元未闭合：$$ \int_0^1 \frac{x^2}{1+x`,
      String.raw`单美元未闭合：当 $F(6, 9`,
      "```python\ndef demo():\n    x = 1",
    ];

    for (const sample of samples) {
      const normalized = normalizeAiMarkdown(sample, { streaming: true });
      const html = renderToStaticMarkup(<QuestionMarkdown content={normalized} />);
      expect(html, sample).not.toContain("katex-error");
    }
    const closedCode = normalizeAiMarkdown("```python\nprint(1)", { streaming: true });
    expect(closedCode.endsWith("\n```")).toBe(true);
  });

  it("cleans LaTeX syntax in compactStemPreview without leaking raw backslashes", () => {
    const preview = compactStemPreview(
      String.raw`设 \(X \sim \chi^2(6)\)，求 \[ \frac{X/6}{Y/9} \ge 1 \] 的分布`,
      80
    );
    expect(preview).not.toContain("\\(");
    expect(preview).not.toContain("\\[");
    expect(preview).not.toContain("\\frac");
    expect(preview).toContain("χ^2(6)");
    expect(preview).toContain("≥ 1");
  });
});
