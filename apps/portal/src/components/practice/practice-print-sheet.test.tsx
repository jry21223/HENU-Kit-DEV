import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import PracticePrintSheet from "@/components/practice/practice-print-sheet";
import type { PracticeReviewQuestion } from "@/lib/api/types";
import {
  buildExportDocument,
  EXPORT_FOOTER_TEXT,
  EXPORT_WATERMARK_PRIMARY,
  EXPORT_WATERMARK_SECONDARY,
} from "@/lib/practice/review-export";

const SAMPLE_ITEMS: PracticeReviewQuestion[] = [
  {
    bank_id: "10ca9b18-c303-4b7a-ab14-1241e41b665a",
    bank_name: "数字逻辑",
    question_id: "55555555-5555-4555-8555-555555555501",
    question_version_id: "66666666-6666-4666-8666-666666666601",
    type: "single",
    chapter_id: "ch-1",
    chapter: "逻辑代数基础",
    content: "函数 $Y = \\overline{A \\oplus B}$ 等价于下列哪一项？",
    options: ["$A \\odot B$", "$\\overline{A} + \\overline{B}$"],
    answer: 0,
    analysis: "异或取反即同或。",
    recorded_at: "2026-12-25T08:00:00Z",
  },
  {
    bank_id: "30ca9b18-c303-4b7a-ab14-1241e41b665c",
    bank_name: "Python 程序设计",
    question_id: "55555555-5555-4555-8555-555555555504",
    question_version_id: "66666666-6666-4666-8666-666666666604",
    type: "blank",
    chapter_id: "ch-2",
    chapter: "面向对象",
    content: "在 Python 中定义属性 getter 与 setter 分别使用 [填空1] 和 [填空2] 装饰器。",
    answer: ["@property", "@x.setter"],
    analysis: "标准属性装饰器写法。",
    recorded_at: "2026-12-25T08:10:00Z",
  },
];

describe("PracticePrintSheet brand watermark", () => {
  it("renders a low-opacity aria-hidden repeating vector watermark and attribution in print mode", () => {
    const doc = buildExportDocument(SAMPLE_ITEMS, {
      source: "wrong",
      bankName: "全部题库",
      mode: "with_answers",
      exportedAt: new Date(2026, 11, 25),
    });

    const html = renderToStaticMarkup(<PracticePrintSheet document={doc} />);

    expect(html).toContain('data-testid="practice-print-watermark"');
    expect(html).toContain('aria-hidden="true"');
    expect(html).toContain('id="hk-practice-watermark-print"');
    expect(html).toContain('fill="url(#hk-practice-watermark-print)"');
    expect(html).toContain(EXPORT_WATERMARK_PRIMARY);
    expect(html).toContain(EXPORT_WATERMARK_SECONDARY);
    expect(html).toContain("出处：henukit.cn");
    expect(html).toContain(EXPORT_FOOTER_TEXT);
    expect(html).toContain("practice-print-content");
    // Multi-blank answers remain intact above the watermark.
    expect(html).toContain("@property；@x.setter");
  });

  it("uses a distinct SVG pattern ID in preview mode so preview and print layers never collide", () => {
    const doc = buildExportDocument(SAMPLE_ITEMS, {
      source: "favorites",
      bankName: "数字逻辑",
      mode: "questions_only",
      includeAnswerSheet: true,
      exportedAt: new Date(2026, 11, 25),
    });

    const previewHtml = renderToStaticMarkup(<PracticePrintSheet document={doc} preview />);
    const printHtml = renderToStaticMarkup(<PracticePrintSheet document={doc} />);

    expect(previewHtml).toContain('data-testid="practice-print-preview-watermark"');
    expect(previewHtml).toContain('id="hk-practice-watermark-preview"');
    expect(previewHtml).toContain('fill="url(#hk-practice-watermark-preview)"');
    expect(previewHtml).not.toContain('id="hk-practice-watermark-print"');

    expect(printHtml).toContain('id="hk-practice-watermark-print"');
    expect(printHtml).not.toContain('id="hk-practice-watermark-preview"');
    // Answer sheet still renders in questions_only + includeAnswerSheet mode.
    expect(previewHtml).toContain("参考答案速查区");
  });
});
