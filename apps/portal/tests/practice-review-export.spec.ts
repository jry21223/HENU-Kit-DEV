import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { mockSignedInGateway } from "./support/gateway";

const BANK_LOGIC = "10ca9b18-c303-4b7a-ab14-1241e41b665a";
const BANK_PROB = "20ca9b18-c303-4b7a-ab14-1241e41b665b";

const REVIEW_ITEMS = [
  {
    bank_id: BANK_LOGIC,
    bank_name: "数字逻辑",
    question_id: "55555555-5555-4555-8555-555555555501",
    question_version_id: "66666666-6666-4666-8666-666666666601",
    type: "single",
    chapter_id: "ch-1",
    chapter: "逻辑代数基础",
    content: "根据德摩根律，逻辑函数 $Y = \\overline{A \\oplus B}$ 与下列哪一项等价？",
    options: ["$A \\odot B$", "$\\overline{A} + \\overline{B}$", "$A \\cdot B$", "$A + B$"],
    answer: 0,
    analysis: "异或运算取反即为同或运算：$Y = \\overline{A \\oplus B} = A \\odot B$。",
    attempt_count: 3,
    correct_count: 1,
    recorded_at: "2026-12-23T08:00:00Z",
  },
  {
    bank_id: BANK_PROB,
    bank_name: "概率论与数理统计",
    question_id: "55555555-5555-4555-8555-555555555502",
    question_version_id: "66666666-6666-4666-8666-666666666602",
    type: "multi",
    chapter_id: "ch-2",
    chapter: "随机变量及其分布",
    content:
      "已知随机变量 $X$ 的概率密度函数为：\n\n$$f(x) = \\begin{cases} \\frac{1}{2} e^{-x/2}, & x > 0 \\\\ 0, & x \\le 0 \\end{cases}$$\n\n下表列出常用分布特征：\n\n| 指标 | 公式 |\n| --- | --- |\n| 数学期望 | $E(X)=2$ |\n| 方差 | $D(X)=4$ |\n\n下列结论正确的有：",
    options: ["$E(X) = 2$", "$P(X > 0) = 1$", "$D(X) = 2$", "$X \\sim E(\\frac{1}{2})$"],
    answer: [0, 1, 3],
    analysis: "",
    attempt_count: 2,
    correct_count: 0,
    recorded_at: "2026-12-23T08:10:00Z",
  },
  {
    bank_id: BANK_LOGIC,
    bank_name: "数字逻辑",
    question_id: "55555555-5555-4555-8555-555555555503",
    question_version_id: "66666666-6666-4666-8666-666666666603",
    type: "judge",
    chapter_id: "ch-3",
    chapter: "组合逻辑电路",
    content:
      "阅读下面 Verilog 代码片段，判断其是否实现了同或门：\n\n```cpp\n// 逻辑等价判断\nbool xnor_gate(bool a, bool b) {\n    return !(a ^ b);\n}\n```",
    answer: true,
    analysis: "!(a ^ b) 对异或结果取反，逻辑上等价于同或运算。",
    attempt_count: 2,
    correct_count: 1,
    recorded_at: "2026-12-23T08:15:00Z",
  },
];

const EVIDENCE_DIR = process.env.EXPORT_EVIDENCE_DIR?.trim() || "";

function saveEvidenceFile(name: string, data: Buffer) {
  if (!EVIDENCE_DIR) return;
  mkdirSync(EVIDENCE_DIR, { recursive: true });
  writeFileSync(path.join(EVIDENCE_DIR, name), data);
}

/** Minimal ZIP reader to inspect downloaded `.docx` XML in Playwright tests. */
function readZipXml(bytes: Buffer): Map<string, string> {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const decoder = new TextDecoder("utf-8");
  const entries = new Map<string, string>();
  let offset = 0;
  while (offset + 30 <= bytes.length) {
    if (view.getUint32(offset, true) !== 0x04034b50) break;
    const compSize = view.getUint32(offset + 18, true);
    const nameLen = view.getUint16(offset + 26, true);
    const extraLen = view.getUint16(offset + 28, true);
    const nameStart = offset + 30;
    const name = decoder.decode(bytes.subarray(nameStart, nameStart + nameLen));
    const dataStart = nameStart + nameLen + extraLen;
    entries.set(name, decoder.decode(bytes.subarray(dataStart, dataStart + compSize)));
    offset = dataStart + compSize;
  }
  return entries;
}

async function setupReviewExportMocks(page: Page) {
  await mockSignedInGateway(page);

  await page.route("**/api/v1/practice/favorites", async (route) => {
    await route.fulfill({
      json: {
        request_id: "req_fav_overview",
        data: [
          { bank_id: BANK_LOGIC, bank_name: "数字逻辑", available_count: 2, unavailable_count: 0 },
          { bank_id: BANK_PROB, bank_name: "概率论与数理统计", available_count: 1, unavailable_count: 0 },
        ],
      },
    });
  });

  await page.route(`**/api/v1/practice/banks/${BANK_LOGIC}/favorites`, async (route) => {
    await route.fulfill({
      json: {
        request_id: "req_fav_bank_logic",
        data: [
          { bank_id: BANK_LOGIC, question_id: REVIEW_ITEMS[0].question_id, available: true, question_version_id: REVIEW_ITEMS[0].question_version_id },
          { bank_id: BANK_LOGIC, question_id: REVIEW_ITEMS[2].question_id, available: true, question_version_id: REVIEW_ITEMS[2].question_version_id },
        ],
      },
    });
  });

  await page.route("**/api/v1/practice/review-questions*", async (route) => {
    const url = new URL(route.request().url());
    const source = url.searchParams.get("source") ?? "wrong";
    const bankID = url.searchParams.get("bank_id") ?? "";
    const limit = Number(url.searchParams.get("limit") ?? "50");
    const offset = Number(url.searchParams.get("offset") ?? "0");

    const filtered = bankID ? REVIEW_ITEMS.filter((item) => item.bank_id === bankID) : REVIEW_ITEMS;
    const slice = filtered.slice(offset, offset + limit);
    const next = offset + slice.length;

    await route.fulfill({
      json: {
        request_id: `req_review_${source}_${offset}`,
        data: {
          source,
          bank_id: bankID || undefined,
          total: filtered.length,
          limit,
          offset,
          has_more: next < filtered.length,
          next_offset: next < filtered.length ? next : null,
          banks: [
            { bank_id: BANK_LOGIC, bank_name: "数字逻辑", count: 2 },
            { bank_id: BANK_PROB, bank_name: "概率论与数理统计", count: 1 },
          ],
          items: slice,
        },
      },
    });
  });
}

test("Desktop 1440px: wrong questions export dialog, KaTeX print preview, and real .docx download in both modes", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await setupReviewExportMocks(page);

  await page.goto("/practice/favorites?tab=wrong", { waitUntil: "networkidle" });
  await expect(page.getByTestId("practice-wrong-panel")).toBeVisible();
  await expect(page.getByTestId("practice-wrong-filtered-count")).toContainText("共 3 道错题可导出");

  // Wait for KaTeX math in the wrong-questions list to render cleanly.
  await expect(page.locator(".katex").first()).toBeVisible();

  if (EVIDENCE_DIR) {
    mkdirSync(EVIDENCE_DIR, { recursive: true });
    await page.screenshot({
      path: path.join(EVIDENCE_DIR, "desktop-1440-wrong-book.png"),
      fullPage: true,
    });
  }

  // Filter by bank and confirm count updates.
  await page.getByTestId(`practice-wrong-bank-${BANK_LOGIC}`).click();
  await expect(page.getByTestId("practice-wrong-filtered-count")).toContainText("共 2 道错题可导出");

  // Reset back to all banks so we export both digital logic and probability questions.
  await page.getByTestId("practice-wrong-bank-all").click();
  await expect(page.getByTestId("practice-wrong-filtered-count")).toContainText("共 3 道错题可导出");

  // Open export dialog.
  await page.getByTestId("practice-export-trigger-wrong").click();
  await expect(page.getByTestId("practice-export-dialog")).toBeVisible();
  await expect(page.getByTestId("practice-export-count")).toContainText("本次将导出 3 道题");

  if (EVIDENCE_DIR) {
    await page.screenshot({
      path: path.join(EVIDENCE_DIR, "desktop-1440-export-dialog.png"),
    });
  }

  // 1) Download .docx in default with_answers mode and verify ZIP + OOXML content.
  const [downloadWithAnswers] = await Promise.all([
    page.waitForEvent("download"),
    page.getByTestId("practice-export-docx-btn").click(),
  ]);
  expect(downloadWithAnswers.suggestedFilename()).toMatch(/^HENU-Kit-错题本-全部题库-\d{4}-\d{2}-\d{2}\.docx$/);
  const withAnswersPath = await downloadWithAnswers.path();
  expect(withAnswersPath).toBeTruthy();
  const withAnswersBytes = readFileSync(withAnswersPath!);
  expect(withAnswersBytes.length).toBeGreaterThan(1000);
  saveEvidenceFile("wrong-with-answers.docx", withAnswersBytes);

  const withAnswersEntries = readZipXml(withAnswersBytes);
  const xmlWithAnswers = withAnswersEntries.get("word/document.xml") ?? "";
  expect(xmlWithAnswers).toContain("HENU Kit 错题本导出");
  expect(xmlWithAnswers).toContain('<w:headerReference w:type="default" r:id="rId2"/>');
  expect(xmlWithAnswers).toContain('<w:footerReference w:type="default" r:id="rId3"/>');
  expect(xmlWithAnswers).toContain("¬(A ⊕ B)");
  expect(xmlWithAnswers).toContain("A ⊙ B");
  expect(xmlWithAnswers).toContain("参考答案：");
  expect(xmlWithAnswers).toContain("异或运算取反即为同或运算");
  expect(xmlWithAnswers).toContain("<w:tbl>");
  expect(xmlWithAnswers).toContain("return !(a ^ b);");
  expect(xmlWithAnswers).not.toContain("暂无解析");
  expect(xmlWithAnswers).not.toContain("QuizCraft");

  const headerWithAnswers = withAnswersEntries.get("word/header1.xml") ?? "";
  expect(headerWithAnswers).toContain("PowerPlusWaterMarkObject1");
  expect(headerWithAnswers).toContain("HENU Kit · henukit.cn · 免费开源复习资料");
  const footerWithAnswers = withAnswersEntries.get("word/footer1.xml") ?? "";
  expect(footerWithAnswers).toContain("HENU Kit · henukit.cn · 免费开源复习资料");

  // 2) Switch to questions_only (pure blank paper, answer sheet unchecked) and verify ZERO answer leak.
  await page.getByRole("radio", { name: /仅题目自测卷版/ }).check();
  await page.getByTestId("practice-export-answer-sheet-toggle").uncheck();

  const [downloadBlank] = await Promise.all([
    page.waitForEvent("download"),
    page.getByTestId("practice-export-docx-btn").click(),
  ]);
  const blankPath = await downloadBlank.path();
  expect(blankPath).toBeTruthy();
  const blankBytes = readFileSync(blankPath!);
  saveEvidenceFile("wrong-questions-only-blank.docx", blankBytes);

  const xmlBlank = readZipXml(blankBytes).get("word/document.xml") ?? "";
  expect(xmlBlank).toContain("仅题目自测卷版");
  expect(xmlBlank).not.toContain("参考答案：");
  expect(xmlBlank).not.toContain("参考答案速查区");
  expect(xmlBlank).not.toContain("异或运算取反即为同或运算");
  expect(xmlBlank).not.toContain("逻辑上等价于同或运算");

  // 3) Switch back to with_answers and open print preview to verify real KaTeX + table + code block rendering.
  await page.getByRole("radio", { name: /含答案与解析复习版/ }).check();
  await page.getByTestId("practice-export-preview-btn").click();
  const previewSheet = page.getByTestId("practice-print-preview-sheet");
  await expect(previewSheet).toBeVisible();
  await expect(previewSheet).toContainText("HENU Kit 错题本导出");
  const previewWatermark = previewSheet.getByTestId("practice-print-preview-watermark");
  await expect(previewWatermark).toBeVisible();
  await expect(previewWatermark).toHaveAttribute("aria-hidden", "true");
  await expect(previewWatermark).toContainText("HENU Kit · henukit.cn");
  await expect(previewSheet.locator(".katex")).toHaveCount(14);
  await expect(previewSheet.locator(".katex-error")).toHaveCount(0);
  await expect(previewSheet.locator("table")).toHaveCount(1);
  await expect(previewSheet.locator("pre.question-code")).toHaveCount(1);
  await expect(previewSheet).not.toContainText("暂无解析");

  // Verify local KaTeX font faces loaded without broken fallback.
  const katexFontLoaded = await page.evaluate(async () => {
    await document.fonts.ready;
    return Array.from(document.fonts).some(
      (font) => font.family.toLowerCase().includes("katex") && font.status === "loaded"
    );
  });
  expect(katexFontLoaded).toBe(true);

  if (EVIDENCE_DIR) {
    await page.getByTestId("practice-print-preview-dialog").screenshot({
      path: path.join(EVIDENCE_DIR, "print-preview-a4-katex.png"),
    });
  }

  // Verify print media hides site navigation and keeps only print sheet.
  await page.evaluate(() => {
    document.body.classList.add("practice-print-active");
  });
  await page.emulateMedia({ media: "print" });
  const printSheet = page.getByTestId("practice-print-sheet");
  await expect(printSheet).toBeVisible();
  const printWatermark = printSheet.getByTestId("practice-print-watermark");
  await expect(printWatermark).toBeVisible();
  await expect(printWatermark).toHaveAttribute("aria-hidden", "true");
  await expect(printWatermark).toContainText("HENU Kit · henukit.cn");
  await expect(page.locator("header").first()).toBeHidden();
  if (EVIDENCE_DIR) {
    await page.screenshot({
      path: path.join(EVIDENCE_DIR, "print-media-pdf-layout.png"),
      fullPage: true,
    });
    await page.pdf({
      path: path.join(EVIDENCE_DIR, "sample-export-watermark.pdf"),
      format: "A4",
      printBackground: true,
      preferCSSPageSize: true,
    });
  }
  await page.emulateMedia({ media: "screen" });
});

test("Mobile 390px: favorites overview, bank folder export, and 0-question disabled state", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await setupReviewExportMocks(page);

  await page.goto("/practice/favorites", { waitUntil: "networkidle" });
  await expect(page.getByTestId("practice-favorites-overview")).toBeVisible();
  await expect(page.getByTestId("practice-favorites-export-summary")).toContainText("共 3 道收藏题可导出");

  // No horizontal overflow at 390px.
  const hasOverflow = await page.evaluate(
    () => document.documentElement.scrollWidth > document.documentElement.clientWidth
  );
  expect(hasOverflow).toBe(false);

  if (EVIDENCE_DIR) {
    mkdirSync(EVIDENCE_DIR, { recursive: true });
    await page.screenshot({
      path: path.join(EVIDENCE_DIR, "mobile-390-favorites.png"),
      fullPage: true,
    });
  }

  // Open favorites export dialog on mobile.
  await page.getByTestId("practice-export-trigger-favorites").click();
  await expect(page.getByTestId("practice-export-dialog")).toBeVisible();
  if (EVIDENCE_DIR) {
    await page.screenshot({
      path: path.join(EVIDENCE_DIR, "mobile-390-export-dialog.png"),
    });
  }

  // Download favorites docx for single bank.
  await page.getByRole("button", { name: "数字逻辑（2）" }).click();
  await expect(page.getByTestId("practice-export-count")).toContainText("本次将导出 2 道题");
  const [favDownload] = await Promise.all([
    page.waitForEvent("download"),
    page.getByTestId("practice-export-docx-btn").click(),
  ]);
  expect(favDownload.suggestedFilename()).toMatch(/^HENU-Kit-收藏题-数字逻辑-\d{4}-\d{2}-\d{2}\.docx$/);
  const favPath = await favDownload.path();
  const favBytes = readFileSync(favPath!);
  saveEvidenceFile("favorites-logic.docx", favBytes);
  expect(readZipXml(favBytes).get("word/document.xml")).toContain("HENU Kit 收藏题导出");

  // Check bank folder page also exposes export button.
  await page.goto(`/practice/favorites/${BANK_LOGIC}?name=${encodeURIComponent("数字逻辑")}`, {
    waitUntil: "networkidle",
  });
  await expect(page.getByTestId("practice-export-trigger-favorites")).toBeEnabled();

  // Check 0-question empty state disables export button cleanly.
  await page.unroute("**/api/v1/practice/favorites");
  await page.route("**/api/v1/practice/favorites", async (route) => {
    await route.fulfill({ json: { request_id: "req_fav_zero", data: [] } });
  });
  await page.goto("/practice/favorites", { waitUntil: "networkidle" });
  await expect(page.getByTestId("practice-favorites-export-summary")).toContainText("共 0 道收藏题可导出");
  await expect(page.getByTestId("practice-export-trigger-favorites")).toBeDisabled();
});
