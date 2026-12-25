import { describe, expect, it, vi } from "vitest";
import type { PracticeReviewQuestion, PracticeReviewQuestionsResponse } from "@/lib/api/types";
import {
  buildExportDocument,
  buildExportFilename,
  buildReviewDocxBytes,
  EXPORT_FOOTER_TEXT,
  EXPORT_WATERMARK_LINE,
  EXPORT_WATERMARK_PRIMARY,
  fetchAllReviewQuestionsForExport,
  formatLatexForWord,
  formatReferenceAnswer,
  hasQuestionAnalysis,
  parseMarkdownBlocks,
} from "./index";

const SAMPLE_QUESTIONS: PracticeReviewQuestion[] = [
  {
    bank_id: "10ca9b18-c303-4b7a-ab14-1241e41b665a",
    bank_name: "数字逻辑",
    question_id: "55555555-5555-4555-8555-555555555501",
    question_version_id: "66666666-6666-4666-8666-666666666601",
    type: "single",
    chapter_id: "ch-1",
    chapter: "逻辑代数基础",
    content: "根据德摩根律，函数 $Y = \\overline{A \\oplus B}$ 等价于下列哪一项？",
    options: ["$A \\odot B$", "$\\overline{A} + \\overline{B}$", "$A \\cdot B$", "$A + B$"],
    answer: 0,
    analysis: "异或运算取反即为同或运算：$Y = \\overline{A \\oplus B} = A \\odot B$。",
    attempt_count: 3,
    correct_count: 1,
    recorded_at: "2026-12-23T08:00:00Z",
  },
  {
    bank_id: "20ca9b18-c303-4b7a-ab14-1241e41b665b",
    bank_name: "概率论与数理统计",
    question_id: "55555555-5555-4555-8555-555555555502",
    question_version_id: "66666666-6666-4666-8666-666666666602",
    type: "multi",
    chapter_id: "ch-2",
    chapter: "随机变量及其分布",
    content:
      "已知随机变量 $X$ 的概率密度函数为：\n\n$$f(x) = \\begin{cases} \\frac{1}{2} e^{-x/2}, & x > 0 \\\\ 0, & x \\le 0 \\end{cases}$$\n\n下表给出部分特征值：\n\n| 指标 | 公式 |\n| --- | --- |\n| 期望 | $E(X)=2$ |\n| 方差 | $D(X)=4$ |\n\n下列结论正确的有：",
    options: ["$E(X) = 2$", "$P(X > 0) = 1$", "$D(X) = 2$", "$X \\sim E(1/2)$"],
    answer: [0, 1, 3],
    analysis: "",
    attempt_count: 2,
    correct_count: 0,
    recorded_at: "2026-12-23T08:10:00Z",
  },
  {
    bank_id: "30ca9b18-c303-4b7a-ab14-1241e41b665c",
    bank_name: "数据结构",
    question_id: "55555555-5555-4555-8555-555555555503",
    question_version_id: "66666666-6666-4666-8666-666666666603",
    type: "judge",
    chapter_id: "ch-3",
    chapter: "栈与队列",
    content: "阅读下面代码，判断其时间复杂度是否为 $O(n)$：\n\n```cpp\nfor (int i = 0; i < n; ++i) {\n    sum += a[i];\n}\n```",
    answer: true,
    analysis: "单层循环执行 $n$ 次，时间复杂度为 $O(n)$。",
    recorded_at: "2026-12-23T08:15:00Z",
  },
  {
    bank_id: "30ca9b18-c303-4b7a-ab14-1241e41b665c",
    bank_name: "数据结构",
    question_id: "55555555-5555-4555-8555-555555555504",
    question_version_id: "66666666-6666-4666-8666-666666666604",
    type: "blank",
    chapter_id: "ch-4",
    chapter: "二叉树",
    content: "含有 $n$ 个结点的二叉树，其空指针域个数为____。",
    answer: ["n+1", "$n+1$"],
    analysis: "每个结点有 2 个指针域，共 $2n$ 个，其中 $n-1$ 个指向子结点，故空指针域为 $n+1$。",
    recorded_at: "2026-12-23T08:20:00Z",
  },
];

/** Minimal ZIP reader for unit-testing generated `.docx` archives without external deps. */
function readZipEntries(bytes: Uint8Array): Map<string, string> {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const decoder = new TextDecoder("utf-8");
  const entries = new Map<string, string>();
  let offset = 0;
  while (offset + 30 <= bytes.length) {
    const sig = view.getUint32(offset, true);
    if (sig !== 0x04034b50) break;
    const method = view.getUint16(offset + 8, true);
    expect(method).toBe(0);
    const compSize = view.getUint32(offset + 18, true);
    const nameLen = view.getUint16(offset + 26, true);
    const extraLen = view.getUint16(offset + 28, true);
    const nameStart = offset + 30;
    const name = decoder.decode(bytes.subarray(nameStart, nameStart + nameLen));
    const dataStart = nameStart + nameLen + extraLen;
    const content = decoder.decode(bytes.subarray(dataStart, dataStart + compSize));
    entries.set(name, content);
    offset = dataStart + compSize;
  }
  return entries;
}

describe("review export formatting and naming", () => {
  it("formats student-facing filenames without internal terms", () => {
    const date = new Date(2026, 11, 23);
    expect(buildExportFilename({ source: "wrong", date })).toBe("HENU-Kit-错题本-全部题库-2026-12-23.docx");
    expect(buildExportFilename({ source: "favorites", bankName: "数字逻辑 / 期末", date })).toBe(
      "HENU-Kit-收藏题-数字逻辑-期末-2026-12-23.docx"
    );
  });

  it("formats reference answers across single, multi, judge, and blank types", () => {
    expect(formatReferenceAnswer(SAMPLE_QUESTIONS[0])).toBe("A");
    expect(formatReferenceAnswer(SAMPLE_QUESTIONS[1])).toBe("A、B、D");
    expect(formatReferenceAnswer(SAMPLE_QUESTIONS[2])).toBe("正确");
    expect(formatReferenceAnswer(SAMPLE_QUESTIONS[3])).toBe("n+1；$n+1$");
    expect(
      formatReferenceAnswer({
        ...SAMPLE_QUESTIONS[0],
        answer: "$A \\cdot B$",
      })
    ).toBe("C");
  });

  it("detects empty analyses cleanly", () => {
    expect(hasQuestionAnalysis(SAMPLE_QUESTIONS[0])).toBe(true);
    expect(hasQuestionAnalysis(SAMPLE_QUESTIONS[1])).toBe(false);
    expect(hasQuestionAnalysis({ analysis: "   \n\t  " })).toBe(false);
  });
});

describe("LaTeX and Markdown conversion for Word", () => {
  it("converts digital logic and probability LaTeX cleanly without raw HTML", () => {
    expect(formatLatexForWord("\\overline{A}")).toBe("A\u0304");
    expect(formatLatexForWord("\\overline{A \\oplus B} = A \\odot B")).toBe("¬(A ⊕ B) = A ⊙ B");
    expect(formatLatexForWord("\\frac{1}{2} + x^2 + x_1 \\le \\infty")).toBe("1/2 + x² + x₁ ≤ ∞");
    const cases = formatLatexForWord(
      "f(x) = \\begin{cases} \\frac{1}{2} e^{-x/2}, & x > 0 \\\\ 0, & x \\le 0 \\end{cases}"
    );
    expect(cases).toContain("1/2");
    expect(cases).toContain("x ≤ 0");
    expect(cases).not.toMatch(/\\begin|\\end|<[^>]+>/);
  });

  it("parses code fences, tables, display math, and strips raw HTML tags", () => {
    const blocks = parseMarkdownBlocks(SAMPLE_QUESTIONS[1].content);
    expect(blocks.some((b) => b.kind === "math-block")).toBe(true);
    expect(blocks.some((b) => b.kind === "table")).toBe(true);

    const codeBlocks = parseMarkdownBlocks(SAMPLE_QUESTIONS[2].content);
    const code = codeBlocks.find((b) => b.kind === "code-block");
    expect(code?.kind).toBe("code-block");
    if (code?.kind === "code-block") {
      expect(code.language).toBe("cpp");
      expect(code.code).toContain("    sum += a[i];");
    }

    const sanitized = parseMarkdownBlocks("注意 <span>重点</span> 与 <script>alert(1)</script> 概念");
    expect(sanitized[0].kind).toBe("paragraph");
    if (sanitized[0].kind === "paragraph") {
      const joined = sanitized[0].runs.map((r) => r.text).join("");
      expect(joined).not.toMatch(/<[^>]+>/);
      expect(joined).toContain("重点");
    }
  });
});

describe("paginated export loader", () => {
  it("loads all pages safely, deduplicates, reports progress, and respects maxItems cap", async () => {
    const fetchPage = vi.fn(
      async ({ offset, limit }: { offset: number; limit: number }): Promise<PracticeReviewQuestionsResponse> => {
        const slice = SAMPLE_QUESTIONS.slice(offset, offset + limit);
        const next = offset + slice.length;
        return {
          request_id: `req_page_${offset}`,
          data: {
            source: "wrong",
            total: SAMPLE_QUESTIONS.length,
            limit,
            offset,
            has_more: next < SAMPLE_QUESTIONS.length,
            next_offset: next < SAMPLE_QUESTIONS.length ? next : null,
            banks: [{ bank_id: SAMPLE_QUESTIONS[0].bank_id, bank_name: "数字逻辑", count: 4 }],
            items: slice,
          },
        };
      }
    );

    const progressUpdates: Array<{ loaded: number; total: number }> = [];
    const result = await fetchAllReviewQuestionsForExport({
      source: "wrong",
      pageSize: 2,
      maxItems: 3,
      fetchPage,
      onProgress: (p) => progressUpdates.push(p),
    });

    expect(fetchPage).toHaveBeenCalledTimes(2);
    expect(result.items).toHaveLength(3);
    expect(result.totalAvailable).toBe(4);
    expect(result.truncated).toBe(true);
    expect(progressUpdates).toEqual([
      { loaded: 2, total: 3 },
      { loaded: 3, total: 3 },
    ]);
  });

  it("handles empty result cleanly", async () => {
    const result = await fetchAllReviewQuestionsForExport({
      source: "favorites",
      fetchPage: async () => ({
        request_id: "req_empty",
        data: {
          source: "favorites",
          total: 0,
          limit: 100,
          offset: 0,
          has_more: false,
          next_offset: null,
          banks: [],
          items: [],
        },
      }),
    });
    expect(result.items).toEqual([]);
    expect(result.totalAvailable).toBe(0);
    expect(result.truncated).toBe(false);
  });
});

describe("Word (.docx) OOXML binary builder", () => {
  it("builds a valid OOXML archive in with_answers mode, omitting empty analysis", () => {
    const doc = buildExportDocument(SAMPLE_QUESTIONS, {
      source: "wrong",
      bankName: "全部题库",
      mode: "with_answers",
      exportedAt: new Date(2026, 11, 23),
    });
    const bytes = buildReviewDocxBytes(doc);
    // ZIP magic PK\x03\x04
    expect(bytes[0]).toBe(0x50);
    expect(bytes[1]).toBe(0x4b);
    expect(bytes[2]).toBe(0x03);
    expect(bytes[3]).toBe(0x04);

    const entries = readZipEntries(bytes);
    expect(entries.has("[Content_Types].xml")).toBe(true);
    expect(entries.has("_rels/.rels")).toBe(true);
    expect(entries.has("word/document.xml")).toBe(true);
    expect(entries.has("word/styles.xml")).toBe(true);
    expect(entries.has("word/header1.xml")).toBe(true);
    expect(entries.has("word/footer1.xml")).toBe(true);
    expect(entries.has("docProps/core.xml")).toBe(true);

    const contentTypes = entries.get("[Content_Types].xml") ?? "";
    expect(contentTypes).toContain('PartName="/word/header1.xml"');
    expect(contentTypes).toContain('PartName="/word/footer1.xml"');

    const docRels = entries.get("word/_rels/document.xml.rels") ?? "";
    expect(docRels).toContain('Id="rId2"');
    expect(docRels).toContain('Target="header1.xml"');
    expect(docRels).toContain('Id="rId3"');
    expect(docRels).toContain('Target="footer1.xml"');

    const headerXml = entries.get("word/header1.xml") ?? "";
    expect(headerXml).toContain('id="PowerPlusWaterMarkObject1"');
    expect(headerXml).toContain(`string="${EXPORT_WATERMARK_PRIMARY}"`);
    expect(headerXml).toContain(EXPORT_WATERMARK_LINE);
    expect(headerXml).toContain("rotation:325");
    expect(headerXml).toContain("z-index:-251658240");

    const footerXml = entries.get("word/footer1.xml") ?? "";
    expect(footerXml).toContain(EXPORT_WATERMARK_LINE);
    expect(footerXml).toContain(" PAGE ");
    expect(footerXml).toContain(" NUMPAGES ");

    const xml = entries.get("word/document.xml") ?? "";
    expect(xml).toContain('xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"');
    expect(xml).toContain('<w:headerReference w:type="default" r:id="rId2"/>');
    expect(xml).toContain('<w:footerReference w:type="default" r:id="rId3"/>');
    expect(xml).toContain(EXPORT_FOOTER_TEXT);
    expect(xml).toContain("HENU Kit 错题本导出");
    expect(xml).toContain("¬(A ⊕ B)");
    expect(xml).toContain("A ⊙ B");
    expect(xml).toContain("参考答案：");
    expect(xml).toContain("异或运算取反即为同或运算");
    expect(xml).toContain("<w:tbl>");
    expect(xml).toContain('w:ascii="Consolas"');
    expect(xml).toContain("sum += a[i];");
    // Must never print filler text when analysis is empty, and never mention internal names.
    expect(xml).not.toContain("暂无解析");
    expect(xml).not.toContain("QuizCraft");
    expect(xml).not.toContain("MCP");
  });

  it("leaks zero answers or analyses in pure questions_only mode", () => {
    const doc = buildExportDocument(SAMPLE_QUESTIONS, {
      source: "favorites",
      bankName: "数字逻辑",
      mode: "questions_only",
      includeAnswerSheet: false,
      exportedAt: new Date(2026, 11, 23),
    });
    const xml = readZipEntries(buildReviewDocxBytes(doc)).get("word/document.xml") ?? "";
    expect(xml).toContain("HENU Kit 收藏题导出");
    expect(xml).toContain("仅题目自测卷版");
    expect(xml).not.toContain("参考答案：");
    expect(xml).not.toContain("参考答案速查区");
    expect(xml).not.toContain("异或运算取反即为同或运算");
    expect(xml).not.toContain("单层循环执行");
  });

  it("appends a page-broken answer key table when questions_only enables includeAnswerSheet", () => {
    const doc = buildExportDocument(SAMPLE_QUESTIONS, {
      source: "wrong",
      mode: "questions_only",
      includeAnswerSheet: true,
      exportedAt: new Date(2026, 11, 23),
    });
    const xml = readZipEntries(buildReviewDocxBytes(doc)).get("word/document.xml") ?? "";
    expect(xml).toContain('<w:br w:type="page"/>');
    expect(xml).toContain("参考答案速查区");
    expect(xml).toContain("A、B、D");
    expect(xml).not.toContain("异或运算取反即为同或运算");
  });

  it("includes consistent HENU Kit watermark headers and footers across all export modes", () => {
    const modes = [
      { mode: "with_answers" as const, includeAnswerSheet: false },
      { mode: "questions_only" as const, includeAnswerSheet: false },
      { mode: "questions_only" as const, includeAnswerSheet: true },
    ];
    for (const cfg of modes) {
      const doc = buildExportDocument(SAMPLE_QUESTIONS, {
        source: "favorites",
        bankName: "数据结构",
        mode: cfg.mode,
        includeAnswerSheet: cfg.includeAnswerSheet,
        exportedAt: new Date(2026, 11, 25),
      });
      const entries = readZipEntries(buildReviewDocxBytes(doc));
      const headerXml = entries.get("word/header1.xml") ?? "";
      const footerXml = entries.get("word/footer1.xml") ?? "";
      const docXml = entries.get("word/document.xml") ?? "";
      const coreXml = entries.get("docProps/core.xml") ?? "";

      expect(headerXml).toContain("PowerPlusWaterMarkObject1");
      expect(headerXml).toContain(EXPORT_WATERMARK_LINE);
      expect(footerXml).toContain(EXPORT_WATERMARK_LINE);
      expect(docXml).toContain('<w:headerReference w:type="default" r:id="rId2"/>');
      expect(docXml).toContain('<w:footerReference w:type="default" r:id="rId3"/>');
      expect(coreXml).toContain(`<dc:description>${EXPORT_WATERMARK_LINE}</dc:description>`);
      // Confirm headerReference precedes pgSz per ECMA-376 CT_SectPr order.
      expect(docXml.indexOf("<w:headerReference")).toBeLessThan(docXml.indexOf("<w:pgSz"));
    }
  });
});
