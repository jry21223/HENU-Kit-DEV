import { readFileSync } from "node:fs";
import { join } from "node:path";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import QuestionMarkdown from "./question-markdown";

describe("question Markdown", () => {
  it("preserves configuration indentation around figure rows in the actual Markdown renderer", () => {
    const path = `/practice-assets/h3c/${"a".repeat(64)}.png`;
    const html = renderToStaticMarkup(<QuestionMarkdown content={`检查配置。\n\n[MSR] interface GE1/0\n ip address 10.1.1.1 24\n\n![配置](${path})\n\n  [MSR] ospf 1\n area 0\n  network 10.1.1.0 0.0.0.255\n\n请选择正确描述。`} />);
    expect(html).toContain("[MSR] interface GE1/0\n ip address 10.1.1.1 24");
    expect(html).toContain("  [MSR] ospf 1\n area 0\n  network 10.1.1.0 0.0.0.255");
    expect(html).toContain("检查配置。");
    expect(html).toContain("请选择正确描述。");
  });

  it("does not pull figures across real paragraphs or fenced configuration", () => {
    const first = `/practice-assets/h3c/${"a".repeat(64)}.png`;
    const second = `/practice-assets/h3c/${"b".repeat(64)}.png`;
    const html = renderToStaticMarkup(<QuestionMarkdown content={`![前图](${first})\n\n**保留中间说明**\n\n\`\`\`text\n[MSR] ospf 1\n area 0\n\`\`\`\n\n![后图](${second})`} />);
    const body = html.slice(html.indexOf("<div"));
    expect(body.indexOf(`<img src="${first}"`)).toBeLessThan(body.indexOf("<strong>保留中间说明</strong>"));
    expect(body.indexOf("<strong>保留中间说明</strong>")).toBeLessThan(body.indexOf("<pre"));
    expect(body.indexOf("<pre")).toBeLessThan(body.indexOf(`<img src="${second}"`));
    expect(body).toContain("[MSR] ospf 1\n area 0");
  });

  it("preserves an explicit backslash line break between figures", () => {
    const first = `/practice-assets/h3c/${"a".repeat(64)}.png`;
    const second = `/practice-assets/h3c/${"b".repeat(64)}.png`;
    const html = renderToStaticMarkup(<QuestionMarkdown content={`![前图](${first})` + "\\\n" + `![后图](${second})`} />);
    const body = html.slice(html.indexOf("<div"));
    expect(body.indexOf(`<img src="${first}"`)).toBeLessThan(body.indexOf("<br"));
    expect(body.indexOf("<br")).toBeLessThan(body.indexOf(`<img src="${second}"`));
  });

  it("renders Java fences with indentation and generic type characters intact", () => {
    const html = renderToStaticMarkup(<QuestionMarkdown content={'阅读代码：\n\n```java\nList<String> list = new ArrayList<>();\n  list.add("aaa");\n```'} />);
    expect(html).toContain("<pre");
    expect(html).toContain("language-java");
    expect(html).toContain("  list.");
    expect(html).toContain("&lt;");
    expect(html).not.toContain("```");
  });

  it("renders tables and inline code while keeping raw HTML and unsafe URLs inert", () => {
    const html = renderToStaticMarkup(<QuestionMarkdown content={'使用 `List<String>`\n\n| A | B |\n| - | - |\n| 1 | 2 |\n\n<script>alert(1)</script>\n\n[危险](javascript:alert(1))'} />);
    expect(html).toContain("<table>");
    expect(html).toContain("<code>List&lt;String&gt;</code>");
    expect(html).not.toContain("<script");
    expect(html).not.toContain('href="javascript:');
  });

  it("keeps option content valid inside a native answer button", () => {
    const html = renderToStaticMarkup(<button><QuestionMarkdown option content={'**选项**\n\n```java\nList<String> value;\n```\n\n[链接](https://example.com)'} /></button>);
    expect(html).toContain("<strong>选项</strong>");
    expect(html.slice("<button>".length, -"</button>".length)).not.toMatch(/<(div|p|pre|a|input|button)[\s>]/g);
  });

  it("preserves rows and cells in a table option", () => {
    const html = renderToStaticMarkup(<QuestionMarkdown option content={'| A | B |\n| - | - |\n| 1 | 2 |'} />);
    expect(html).toContain('role="table"');
    expect(html.match(/role="row"/g)).toHaveLength(2);
    expect(html.match(/role="cell"/g)).toHaveLength(2);
    expect(html).toContain('class="table-cell border border-line p-2">1</span>');
  });

  it("keeps plain Java generic notation visible even when the source omitted code formatting", () => {
    const html = renderToStaticMarkup(<QuestionMarkdown content="List<String> values;" />);
    expect(html).toContain("List&lt;String&gt; values;");
  });

  it("keeps reviewed H3C figures inside an option without an interactive link", () => {
    const path = `/practice-assets/h3c/${"b".repeat(64)}.png`;
    const html = renderToStaticMarkup(<button><QuestionMarkdown option content={`![配置](${path})`} /></button>);
    expect(html).toContain(`src="${path}"`);
    expect(html).toContain('alt="配置"');
    expect(html).not.toContain("<a ");
  });


  it("combines fenced commands with reviewed figures without requesting untrusted images", () => {
    const path = `/practice-assets/h3c/${"a".repeat(64)}.png`;
    const dlPath = `/practice-assets/digital_logic/${"c".repeat(64)}.png`;
    const html = renderToStaticMarkup(<QuestionMarkdown content={`配置：\n\n\`\`\`\ninterface GE1/0\n ip address 10.1.1.1 24\n\`\`\`\n\n![网络拓扑](${path})\n\n![状态图](${dlPath})\n\n![外部图](https://outside.example/a.png)\n![越界图](/practice-assets/h3c/../secret.png)\n![嵌套图](/practice-assets/digital_logic/sub/${"d".repeat(64)}.png)\n![大写图](/practice-assets/digital_logic/${"D".repeat(64)}.png)`} />);
    expect(html).toContain("<pre");
    expect(html).toContain(" ip address 10.1.1.1 24");
    expect(html).toContain(`src="${path}"`);
    expect(html).toContain(`src="${dlPath}"`);
    expect(html).toContain('aria-label="打开网络拓扑原图"');
    expect(html).toContain('aria-label="打开状态图原图"');
    expect(html.match(/<img /g)).toHaveLength(2);
    expect(html).not.toContain('src="https://');
  });

});

describe("practice math", () => {
  it("typesets inline logic and display fractions in questions and buttons", () => {
    for (const option of [false, true]) {
      const content = String.raw`$\overline{A \oplus B}$

$$\begin{cases}\frac12 & x<1 \\ 1 & x\ge1\end{cases}$$

$$
\int_0^1 x dx
$$`;
      const html = renderToStaticMarkup(<QuestionMarkdown option={option} content={content} />);
      expect(html.match(/class="katex"/g)).toHaveLength(3);
      expect(html.match(/class="katex-display"/g)).toHaveLength(2);
      expect(html).toContain("overline-line");
      expect(html).toContain("mfrac");
      expect(html).not.toMatch(/katex-error|<pre/);
    }
  });
});

it("keeps prices, shell variables and fenced source literal alongside GFM", () => {
  const content = '费用 $5 到 $10\n\n单价 $8\n\n`$a$`\n\n```sh\necho "$HOME $PATH"\n```\n\n| A | B |\n| - | - |\n| 1 | 2 |';
  const html = renderToStaticMarkup(<QuestionMarkdown content={content} />);
  expect(html.replace(/<[^>]+>/g, "")).toContain("费用 $5 到 $10");
  expect(html).toContain("单价 $8");
  expect(html).toContain("$HOME $PATH");
  expect(html).toContain("<table>");
  expect(html).not.toContain("katex");
});

it("isolates broken formulas and refuses trusted commands and raw HTML", () => {
  const content = String.raw`$\href{javascript:alert(1)}{x}$ $\url{https://example.org}$ $\includegraphics{https://example.org/x}$ $\htmlClass{evil}{x}$ $\frac{<img onerror=alert(1)>$ $x$ <script>alert(1)</script>`;
  for (const option of [false, true]) {
    const html = renderToStaticMarkup(<QuestionMarkdown option={option} content={content} />);
    expect(html).not.toMatch(/<(a|script|img)\b|class="evil"/);
    expect(html).toContain("katex-error");
    expect(html).toContain('class="katex"');
  }
});

// The source banks stay outside the repository. Run with QUIZCRAFT_BANK_DIR
// pointing at the reviewed local export when accepting a bank change.
const bankDir = process.env.QUIZCRAFT_BANK_DIR;
it.runIf(bankDir)("renders all 59 formula questions from the two reviewed banks", () => {
  type Question = { source_question_id: string; content: string; options?: string[]; analysis?: string };
  for (const [bank, count] of [["digital_logic", 31], ["probability_statistics_a", 28]] as const) {
    const { questions }: { questions: Question[] } = JSON.parse(readFileSync(join(bankDir!, bank + ".json"), "utf8"));
    const math = questions.filter(q => [q.content, q.analysis, ...q.options ?? []].some(value => value?.includes("$")));
    expect(math).toHaveLength(count);
    for (const q of math) {
      [q.content, q.analysis, ...q.options ?? []].forEach((value, index) => {
        if (!value) return;
        const html = renderToStaticMarkup(<QuestionMarkdown option={index > 1} content={value} />);
        expect(html.includes("katex-error"), q.source_question_id).toBe(false);
        expect(html.match(/class="katex"/g) ?? [], q.source_question_id).toHaveLength((value.match(/\$\$?/g) ?? []).length / 2);
      });
    }
  }
});
