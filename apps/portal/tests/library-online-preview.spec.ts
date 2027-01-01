import { expect, test } from "@playwright/test";
import { contrastViolations, revealTextBackgrounds } from "./support/color-contrast";
import { expectTouchTargets } from "./support/touch-targets";

const COVER_SVG_DATA_URL =
  "data:image/svg+xml;utf8," +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="600" height="800" viewBox="0 0 600 800">' +
      '<rect width="600" height="800" fill="#FFFFFF"/>' +
      '<rect x="28" y="28" width="544" height="744" fill="none" stroke="#161513" stroke-width="2"/>' +
      '<rect x="28" y="28" width="544" height="12" fill="#FF4D00"/>' +
      '<text x="56" y="106" font-family="monospace" font-size="22" fill="#6B6A66">HENU KIT LIBRARY · 2026</text>' +
      '<text x="56" y="186" font-family="sans-serif" font-size="38" font-weight="bold" fill="#161513">Operating Systems</text>' +
      '<text x="56" y="236" font-family="sans-serif" font-size="30" fill="#161513">Final Review Notes</text>' +
      '<line x1="56" y1="274" x2="544" y2="274" stroke="#161513" stroke-width="1.5"/>' +
      '<rect x="56" y="316" width="460" height="18" fill="#E8E5DC"/>' +
      '<rect x="56" y="356" width="410" height="18" fill="#E8E5DC"/>' +
      '<rect x="56" y="396" width="440" height="18" fill="#E8E5DC"/>' +
      '<rect x="56" y="468" width="220" height="160" fill="#F2F0EA" stroke="#161513" stroke-width="1"/>' +
      '<rect x="300" y="468" width="220" height="160" fill="#FFE9DE" stroke="#161513" stroke-width="1"/>' +
      "</svg>"
  );

const DOCX_COVER_SVG_DATA_URL =
  "data:image/svg+xml;utf8," +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="600" height="800" viewBox="0 0 600 800">' +
      '<rect width="600" height="800" fill="#FFFFFF"/>' +
      '<rect x="28" y="28" width="544" height="744" fill="none" stroke="#161513" stroke-width="2"/>' +
      '<text x="56" y="112" font-family="monospace" font-size="22" fill="#BB3800">DOCX OUTLINE</text>' +
      '<text x="56" y="190" font-family="sans-serif" font-size="36" font-weight="bold" fill="#161513">Computer Networks</text>' +
      '<line x1="56" y1="240" x2="544" y2="240" stroke="#161513" stroke-width="1.5"/>' +
      '<rect x="56" y="284" width="440" height="16" fill="#E8E5DC"/>' +
      '<rect x="56" y="324" width="380" height="16" fill="#E8E5DC"/>' +
      "</svg>"
  );

/**
 * Generates a real, spec-compliant 5-page PDF binary with distinct visual layout
 * on each page so multi-page canvas rendering and page turning can be verified.
 */
function buildFivePagePdfBytes(): Buffer {
  const streams = [
    // Page 1: Title block + orange rule + structured outline
    [
      "0.95 0.94 0.92 rg 36 690 523 112 re f",
      "1 0.30 0 rg 36 794 523 8 re f",
      "0.09 0.08 0.07 RG 1.5 w 36 690 523 112 re S",
      "0.09 0.08 0.07 rg",
      "BT /F1 13 Tf 56 766 Td (HENU KIT LIBRARY - SAMPLE PDF DOCUMENT) Tj ET",
      "BT /F1 24 Tf 56 730 Td (PAGE 01 : PROCESS & THREAD SCHEDULING) Tj ET",
      "BT /F1 13 Tf 56 704 Td (Chapter 1 - CPU Scheduling, Deadlock Avoidance, Memory Paging) Tj ET",
      "0.09 0.08 0.07 RG 1 w 36 662 m 559 662 l S",
      "BT /F1 15 Tf 48 626 Td (1.1 Core Concepts & Exam Checklist) Tj ET",
      "BT /F1 12 Tf 48 594 Td (- Preemptive vs Non-preemptive scheduling latency bounds) Tj ET",
      "BT /F1 12 Tf 48 570 Td (- Multilevel feedback queue priority aging formulas) Tj ET",
      "BT /F1 12 Tf 48 546 Td (- Banker algorithm safety sequence verification table) Tj ET",
      "0.95 0.94 0.92 rg 48 390 499 120 re f",
      "0.09 0.08 0.07 RG 1 w 48 390 499 120 re S",
      "0.09 0.08 0.07 rg",
      "BT /F1 13 Tf 68 476 Td (Key Formula Box: Turnaround = Completion - Arrival) Tj ET",
      "BT /F1 12 Tf 68 446 Td (Weighted Turnaround = Turnaround / Burst Time) Tj ET",
      "BT /F1 11 Tf 48 72 Td (Page 1 of 5  |  HENU Kit Online Multi-Page Preview) Tj ET",
    ].join("\n"),
    // Page 2: Distinct memory paging diagram + table layout
    [
      "0.09 0.08 0.07 rg 36 720 523 82 re f",
      "1 0.30 0 rg 36 720 12 82 re f",
      "0.95 0.94 0.92 rg",
      "BT /F1 12 Tf 64 776 Td (SECTION 02 / VIRTUAL MEMORY & PAGE REPLACEMENT) Tj ET",
      "BT /F1 22 Tf 64 742 Td (PAGE 02 : LRU, OPT & CLOCK ALGORITHMS) Tj ET",
      "0.09 0.08 0.07 rg",
      "BT /F1 14 Tf 48 676 Td (2.1 Page Fault Rate Comparison Matrix) Tj ET",
      "0.95 0.94 0.92 rg 48 520 240 130 re f",
      "1 0.91 0.87 rg 308 520 239 130 re f",
      "0.09 0.08 0.07 RG 1.2 w 48 520 240 130 re S 308 520 239 130 re S",
      "0.09 0.08 0.07 rg",
      "BT /F1 14 Tf 68 616 Td (LRU Replacement) Tj ET",
      "BT /F1 12 Tf 68 588 Td (Stack / Counter implementation) Tj ET",
      "BT /F1 12 Tf 68 562 Td (Free of Belady Anomaly) Tj ET",
      "BT /F1 14 Tf 328 616 Td (CLOCK / Second Chance) Tj ET",
      "BT /F1 12 Tf 328 588 Td (Circular list with R bit) Tj ET",
      "BT /F1 12 Tf 328 562 Td (Low hardware overhead) Tj ET",
      "BT /F1 12 Tf 48 468 Td (Practice Question: Reference string 7, 0, 1, 2, 0, 3, 0, 4 with 3 frames) Tj ET",
      "BT /F1 12 Tf 48 440 Td (Expected Page Faults -> OPT: 6  |  LRU: 8  |  FIFO: 9) Tj ET",
      "BT /F1 11 Tf 48 72 Td (Page 2 of 5  |  HENU Kit Online Multi-Page Preview) Tj ET",
    ].join("\n"),
    // Page 3: Exam summary & checklist
    [
      "1 0.91 0.87 rg 36 720 523 82 re f",
      "0.09 0.08 0.07 RG 1.5 w 36 720 523 82 re S",
      "0.09 0.08 0.07 rg",
      "BT /F1 22 Tf 56 756 Td (PAGE 03 : FINAL EXAM MOCK EXERCISES) Tj ET",
      "BT /F1 13 Tf 48 666 Td (Q1. Derive effective access time with TLB hit ratio 95%.) Tj ET",
      "BT /F1 13 Tf 48 632 Td (Q2. Compare inode direct vs indirect block addressing limits.) Tj ET",
      "BT /F1 13 Tf 48 598 Td (Q3. Prove semaphore mutual exclusion in producer-consumer.) Tj ET",
      "BT /F1 11 Tf 48 72 Td (Page 3 of 5  |  HENU Kit Online Multi-Page Preview) Tj ET",
    ].join("\n"),
    // Page 4: Disk scheduling & file systems
    [
      "0.95 0.94 0.92 rg 36 720 523 82 re f",
      "0.09 0.08 0.07 RG 1.5 w 36 720 523 82 re S",
      "0.09 0.08 0.07 rg",
      "BT /F1 22 Tf 56 756 Td (PAGE 04 : DISK SCHEDULING & I/O) Tj ET",
      "BT /F1 13 Tf 48 666 Td (SSTF vs SCAN vs C-SCAN seek distance comparison.) Tj ET",
      "BT /F1 13 Tf 48 632 Td (DMA controller cycle stealing and interrupt overhead.) Tj ET",
      "BT /F1 11 Tf 48 72 Td (Page 4 of 5  |  HENU Kit Online Multi-Page Preview) Tj ET",
    ].join("\n"),
    // Page 5: Answer key
    [
      "0.09 0.08 0.07 rg 36 720 523 82 re f",
      "0.95 0.94 0.92 rg",
      "BT /F1 22 Tf 56 756 Td (PAGE 05 : REFERENCE ANSWER KEY) Tj ET",
      "0.09 0.08 0.07 rg",
      "BT /F1 13 Tf 48 666 Td (1. A  2. C  3. D  4. B  5. A  6. C  7. D  8. B) Tj ET",
      "BT /F1 13 Tf 48 632 Td (Check all unit conversions before final submission.) Tj ET",
      "BT /F1 11 Tf 48 72 Td (Page 5 of 5  |  HENU Kit Online Multi-Page Preview) Tj ET",
    ].join("\n"),
  ];

  const objects = [
    "1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
    "2 0 obj\n<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R 6 0 R 7 0 R] /Count 5 /MediaBox [0 0 595 842] >>\nendobj\n",
    "3 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 8 0 R >> >> /Contents 9 0 R >>\nendobj\n",
    "4 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 8 0 R >> >> /Contents 10 0 R >>\nendobj\n",
    "5 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 8 0 R >> >> /Contents 11 0 R >>\nendobj\n",
    "6 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 8 0 R >> >> /Contents 12 0 R >>\nendobj\n",
    "7 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 8 0 R >> >> /Contents 13 0 R >>\nendobj\n",
    "8 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
    `9 0 obj\n<< /Length ${Buffer.byteLength(streams[0], "latin1")} >>\nstream\n${streams[0]}\nendstream\nendobj\n`,
    `10 0 obj\n<< /Length ${Buffer.byteLength(streams[1], "latin1")} >>\nstream\n${streams[1]}\nendstream\nendobj\n`,
    `11 0 obj\n<< /Length ${Buffer.byteLength(streams[2], "latin1")} >>\nstream\n${streams[2]}\nendstream\nendobj\n`,
    `12 0 obj\n<< /Length ${Buffer.byteLength(streams[3], "latin1")} >>\nstream\n${streams[3]}\nendstream\nendobj\n`,
    `13 0 obj\n<< /Length ${Buffer.byteLength(streams[4], "latin1")} >>\nstream\n${streams[4]}\nendstream\nendobj\n`,
  ];

  const header = "%PDF-1.4\n";
  let offset = Buffer.byteLength(header, "latin1");
  const xrefEntries = ["0000000000 65535 f \n"];
  for (const obj of objects) {
    xrefEntries.push(`${String(offset).padStart(10, "0")} 00000 n \n`);
    offset += Buffer.byteLength(obj, "latin1");
  }
  const xrefStart = offset;
  const trailer =
    `xref\n0 ${objects.length + 1}\n` +
    xrefEntries.join("") +
    `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\n` +
    `startxref\n${xrefStart}\n%%EOF\n`;

  return Buffer.from(header + objects.join("") + trailer, "latin1");
}

const PDF_MATERIAL = {
  id: "mat-pdf-01",
  type: "handout",
  subject: "操作系统",
  title: "操作系统_讲义_期末核心考点精讲",
  author: "资料库收录",
  intro: "覆盖进程调度、死锁检测、虚拟内存与文件系统高频考点，支持在线多页翻阅后再决定下载。",
  tags: ["进程调度", "虚拟内存", "期末复习"],
  toc: ["第一章 进程与线程调度", "第二章 死锁避免与银行家算法", "第三章 虚拟内存与页面置换"],
  pages: [],
  price: 0,
  previewPages: 0,
  downloads: 86,
  fileSize: 2_457_600,
  fileFormat: "pdf",
  coverUrl: COVER_SVG_DATA_URL,
  // Intentionally omit pageCount to match real production catalog payloads.
  downloadAvailable: true,
};

const DOCX_MATERIAL = {
  id: "mat-docx-01",
  type: "note",
  subject: "计算机网络",
  title: "计算机网络_笔记_复习提纲汇总",
  author: "资料库收录",
  intro: "整理 TCP 拥塞控制、子网划分与 HTTP/DNS 核心问答，适合考前速记。",
  tags: ["TCP/IP", "子网划分", "考前速记"],
  toc: [],
  pages: [],
  price: 0,
  previewPages: 0,
  downloads: 41,
  fileSize: 384_000,
  fileFormat: "docx",
  coverUrl: DOCX_COVER_SVG_DATA_URL,
  downloadAvailable: true,
};

const LARGE_PDF_MATERIAL = {
  id: "mat-pdf-large",
  type: "textbook",
  subject: "高等数学",
  title: "高等数学_电子教材_上册高清扫描版",
  author: "资料库收录",
  intro: "完整上册高清扫描版，体积较大，在线预览前将提示确认流量消耗。",
  tags: ["微积分", "电子教材"],
  toc: [],
  pages: [],
  price: 0,
  previewPages: 0,
  downloads: 124,
  fileSize: 28 * 1024 * 1024,
  fileFormat: "pdf",
  coverUrl: COVER_SVG_DATA_URL,
  downloadAvailable: true,
};

const ALL_MATERIALS = [PDF_MATERIAL, DOCX_MATERIAL, LARGE_PDF_MATERIAL];

for (const viewport of [
  { name: "desktop", width: 1440, height: 900, mobile: false },
  { name: "mobile", width: 390, height: 844, mobile: true },
  { name: "mobile-compact", width: 390, height: 664, mobile: true },
]) {
  test(`${viewport.name}: library shelf & detail support PDF multi-page preview, non-PDF fallback, zero contrast violations`, async ({
    page,
  }) => {
    // Simulate Safari/Chrome reporting navigator.pdfViewerEnabled = true.
    await page.addInitScript(() => {
      Object.defineProperty(navigator, "pdfViewerEnabled", {
        get: () => true,
        configurable: true,
      });
    });
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    const pdfBytes = buildFivePagePdfBytes();
    let previewHits = 0;
    let downloadHits = 0;

    await page.route("**/api/v1/session", (route) =>
      route.fulfill({ status: 401, contentType: "application/json", body: "{}" })
    );
    await page.route("**/api/v1/library/leaderboard", (route) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({
          data: {
            season: null,
            all_time: [],
            my_rank: null,
            acknowledgements: [],
          },
          request_id: "req_lb",
        }),
      })
    );
    await page.route("**/api/v1/library/materials", (route) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({
          materials: ALL_MATERIALS,
          statistics: {
            releaseId: "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
            materialCount: ALL_MATERIALS.length,
            downloadStarts: 251,
            countingSince: "2026-08-11T00:00:00Z",
            asOf: "2026-12-25T10:00:00Z",
          },
          request_id: "req_catalog",
        }),
      })
    );
    await page.route("**/api/v1/library/materials/mat-pdf-01", (route) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({ material: PDF_MATERIAL, request_id: "req_pdf_detail" }),
      })
    );
    await page.route("**/api/v1/library/materials/mat-docx-01", (route) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({ material: DOCX_MATERIAL, request_id: "req_docx_detail" }),
      })
    );
    await page.route("**/api/v1/library/materials/mat-pdf-01/preview", (route) => {
      previewHits++;
      return route.fulfill({
        status: 200,
        headers: {
          "Content-Type": "application/pdf",
          "Content-Disposition": 'inline; filename="os-notes.pdf"',
          "Content-Length": String(pdfBytes.byteLength),
          "Accept-Ranges": "bytes",
          "X-Content-Type-Options": "nosniff",
          "Referrer-Policy": "no-referrer",
        },
        body: pdfBytes,
      });
    });
    await page.route("**/api/v1/library/materials/*/download", (route) => {
      downloadHits++;
      return route.abort();
    });

    // 1. Library shelf entry: honest CTA copy & single accent on PDF only
    await page.goto("/library", { waitUntil: "domcontentloaded" });
    // CI runs `next dev`, whose floating bottom-left indicator intercepts taps
    // on the mobile bottom-left "上一页" button. Production builds omit it.
    await page.addStyleTag({ content: "nextjs-portal { display: none !important; }" });
    const pdfPreviewBtn = page.locator('[data-library-card-preview="mat-pdf-01"]');
    const docxPreviewBtn = page.locator('[data-library-card-preview="mat-docx-01"]');
    await expect(pdfPreviewBtn).toBeVisible();
    await expect(docxPreviewBtn).toBeVisible();
    if (viewport.name === "desktop") {
      await expect(pdfPreviewBtn).toContainText("PDF · 可在线阅读");
      await expect(pdfPreviewBtn).toContainText("在线预览 ↗");
      await expect(docxPreviewBtn).toContainText("DOCX · 封面与说明");
      await expect(docxPreviewBtn).toContainText("封面与简介 ↗");
      await expect(docxPreviewBtn).not.toContainText("在线预览");
    } else {
      await expect(pdfPreviewBtn).toContainText("预览");
      await expect(docxPreviewBtn).toContainText("简介");
      await expect(docxPreviewBtn).not.toContainText("在线预览");
    }

    // 2. Open PDF multi-page preview directly from card
    await pdfPreviewBtn.click();
    const pdfDialog = page.locator('[data-library-preview-modal="pdf"]');
    await expect(pdfDialog).toBeVisible();
    await expect(pdfDialog).toHaveAttribute("data-library-preview-engine", "canvas");
    await expect(pdfDialog.locator("[data-library-preview-page-badge]")).toHaveText("第 1 / 5 页");
    await expect(pdfDialog.locator("[data-library-preview-page-total]")).toContainText("/ 5");
    await expect(pdfDialog.getByLabel("当前页码")).toHaveValue("1");
    await expect(pdfDialog.getByRole("button", { name: "上一页" })).toBeDisabled();
    const canvas = pdfDialog.locator("[data-library-preview-canvas]");
    await expect(canvas).toBeVisible();

    // Verify no duplicate status bar or gridlines inside reading stage
    const stage = pdfDialog.locator("[data-library-preview-stage]");
    await expect(stage).not.toHaveClass(/bg-blueprint/);
    await expect(stage.getByText("左右滑动可翻页")).toHaveCount(0);
    await expect(stage.getByText(/方向键/)).toHaveCount(0);

    // Verify compact chrome geometry (header + single control bar; mobile top + bottom with >= 80% stage)
    const headerBox = await pdfDialog.locator("[data-library-preview-header]").boundingBox();
    const controlsBox = await pdfDialog.locator("[data-library-preview-controls]").boundingBox();
    const stageBox = await stage.boundingBox();
    expect(headerBox).not.toBeNull();
    expect(controlsBox).not.toBeNull();
    expect(stageBox).not.toBeNull();
    expect(headerBox!.height).toBeLessThanOrEqual(49);
    expect(controlsBox!.height).toBeLessThanOrEqual(52);
    // Hard centering check: canvas must be horizontally centered inside the stage.
    const page1CanvasBox = await canvas.boundingBox();
    expect(page1CanvasBox).not.toBeNull();
    const leftGap = page1CanvasBox!.x - stageBox!.x;
    const rightGap = stageBox!.x + stageBox!.width - (page1CanvasBox!.x + page1CanvasBox!.width);
    expect(Math.abs(leftGap - rightGap)).toBeLessThanOrEqual(2);

    if (viewport.mobile) {
      expect(controlsBox!.y).toBeGreaterThanOrEqual(stageBox!.y + stageBox!.height - 2);
      expect(stageBox!.height / viewport.height).toBeGreaterThanOrEqual(0.8);
      const fillRatio = page1CanvasBox!.width / stageBox!.width;
      expect(fillRatio).toBeGreaterThanOrEqual(0.85);
      expect(fillRatio).toBeLessThanOrEqual(0.96);
    } else {
      expect(controlsBox!.y).toBeGreaterThanOrEqual(headerBox!.y + headerBox!.height - 2);
      // Default fit-page mode keeps Page 1 uncropped inside the stage
      expect(page1CanvasBox!.height).toBeLessThanOrEqual(stageBox!.height + 2);

      // Fit-width expands page width; fit-page restores full page
      const widthFitPage = page1CanvasBox!.width;
      await pdfDialog.getByRole("button", { name: "适应宽度" }).click();
      await expect
        .poll(async () => canvas.evaluate((el) => el.getBoundingClientRect().width))
        .toBeGreaterThan(widthFitPage);
      await pdfDialog.getByRole("button", { name: "适应整页" }).click();
      await expect
        .poll(async () => canvas.evaluate((el) => el.getBoundingClientRect().width))
        .toBeLessThanOrEqual(widthFitPage + 4);
    }

    // Capture page 1 canvas data URL to verify page 2 renders distinct content
    const page1DataUrl = await canvas.evaluate((el) => (el as HTMLCanvasElement).toDataURL());
    expect(page1DataUrl.length).toBeGreaterThan(200);

    // Check touch targets and Axe contrast inside open PDF preview modal
    await expectTouchTargets(page, `${viewport.name} PDF 预览弹层`, {
      within: '[data-library-preview-modal="pdf"]',
    });
    await revealTextBackgrounds(page);
    expect(
      await contrastViolations(page, '[data-library-preview-modal="pdf"]'),
      `${viewport.name} PDF preview modal color-contrast`
    ).toEqual([]);

    // 3. Turn to page 2 -> page 3 -> back to page 2 and verify real canvas redraws
    await pdfDialog.getByRole("button", { name: "下一页" }).click();
    await expect(pdfDialog.locator("[data-library-preview-page-badge]")).toHaveText("第 2 / 5 页");
    await expect(pdfDialog.getByLabel("当前页码")).toHaveValue("2");
    await expect
      .poll(async () => canvas.evaluate((el) => (el as HTMLCanvasElement).toDataURL()))
      .not.toBe(page1DataUrl);
    const page2DataUrl = await canvas.evaluate((el) => (el as HTMLCanvasElement).toDataURL());

    await pdfDialog.getByRole("button", { name: "下一页" }).click();
    await expect(pdfDialog.locator("[data-library-preview-page-badge]")).toHaveText("第 3 / 5 页");
    await expect
      .poll(async () => canvas.evaluate((el) => (el as HTMLCanvasElement).toDataURL()))
      .not.toBe(page2DataUrl);

    await pdfDialog.getByRole("button", { name: "上一页" }).click();
    await expect(pdfDialog.locator("[data-library-preview-page-badge]")).toHaveText("第 2 / 5 页");
    await expect
      .poll(async () => canvas.evaluate((el) => (el as HTMLCanvasElement).toDataURL()))
      .toBe(page2DataUrl);

    // 4. Jump to last page (5) via page input and test zoom + paging at 125%
    const pageInput = pdfDialog.getByLabel("当前页码");
    await pageInput.fill("5");
    await pageInput.press("Enter");
    await expect(pdfDialog.locator("[data-library-preview-page-badge]")).toHaveText("第 5 / 5 页");
    await expect(pdfDialog.getByRole("button", { name: "下一页" })).toBeDisabled();

    const widthBeforeZoom = await canvas.evaluate((el) => el.getBoundingClientRect().width);
    await pdfDialog.getByRole("button", { name: "放大页面" }).click();
    await expect(pdfDialog.getByRole("button", { name: "重置缩放为 100%" })).toHaveText("125%");
    await expect
      .poll(async () => canvas.evaluate((el) => el.getBoundingClientRect().width))
      .toBeGreaterThan(widthBeforeZoom);
    const page5ZoomedUrl = await canvas.evaluate((el) => (el as HTMLCanvasElement).toDataURL());
    await pdfDialog.getByRole("button", { name: "上一页" }).click();
    await expect(pdfDialog.locator("[data-library-preview-page-badge]")).toHaveText("第 4 / 5 页");
    await expect
      .poll(async () => canvas.evaluate((el) => (el as HTMLCanvasElement).toDataURL()))
      .not.toBe(page5ZoomedUrl);

    // Close PDF preview
    await pdfDialog.getByRole("button", { name: "关闭在线预览" }).click();
    await expect(pdfDialog).toHaveCount(0);

    // 5. Open non-PDF (DOCX) preview modal -> graceful fallback without hitting /preview
    const hitsBeforeDocx = previewHits;
    await page.locator('[data-library-card-preview="mat-docx-01"]').click();
    const nonPdfDialog = page.locator('[data-library-preview-modal="non-pdf"]');
    await expect(nonPdfDialog).toBeVisible();
    await expect(nonPdfDialog.getByText("暂仅支持 PDF 在线多页预览")).toBeVisible();
    await expect(nonPdfDialog.getByText(DOCX_MATERIAL.intro)).toBeVisible();
    await expect(nonPdfDialog.getByRole("link", { name: /下载资料/ }).first()).toHaveAttribute(
      "href",
      "/api/v1/library/materials/mat-docx-01/download"
    );
    expect(previewHits).toBe(hitsBeforeDocx);
    expect(downloadHits).toBe(0);

    await expectTouchTargets(page, `${viewport.name} 非 PDF 降级弹层`, {
      within: '[data-library-preview-modal="non-pdf"]',
    });
    expect(
      await contrastViolations(page, '[data-library-preview-modal="non-pdf"]'),
      `${viewport.name} non-PDF preview modal color-contrast`
    ).toEqual([]);
    await nonPdfDialog.getByRole("button", { name: "关闭在线预览" }).click();

    // 6. PDF detail page: only 2 buttons (download + online preview), no redundant cover button;
    //    clicking the left cover triggers multi-page PDF preview directly
    await page.goto("/library/item/mat-pdf-01", { waitUntil: "domcontentloaded" });
    await expect(page.locator("[data-library-detail-preview]")).toBeVisible();
    await expect(page.getByRole("button", { name: "预览封面", exact: true })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "查看封面", exact: true })).toHaveCount(0);
    await page.locator('[data-library-cover="image"] button').click();
    await expect(page.locator('[data-library-preview-modal="pdf"]')).toBeVisible();
    await expect(page.locator("[data-library-preview-page-badge]")).toHaveText("第 1 / 5 页");
    await page.locator('[data-library-preview-modal="pdf"]').getByRole("button", { name: "关闭在线预览" }).click();

    // 7. Non-PDF detail page keeps download + "查看封面" cover lightbox (no online preview button)
    await page.goto("/library/item/mat-docx-01", { waitUntil: "domcontentloaded" });
    await expect(page.locator("[data-library-detail-preview]")).toHaveCount(0);
    const viewCoverBtn = page.getByRole("button", { name: "查看封面", exact: true });
    await expect(viewCoverBtn).toBeVisible();
    await viewCoverBtn.click();
    const coverDialog = page.getByRole("dialog", { name: /封面大图预览/ });
    await expect(coverDialog).toBeVisible();
    await coverDialog.getByRole("button", { name: "关闭封面预览" }).click();
    await expect(coverDialog).toHaveCount(0);

    // Verify no horizontal overflow
    const overflow = await page.evaluate(() => ({
      client: document.documentElement.clientWidth,
      scroll: document.documentElement.scrollWidth,
    }));
    expect(overflow.scroll).toBeLessThanOrEqual(overflow.client + 2);
  });
}

test("large PDF shows traffic confirmation before loading and preview failure recovers on retry", async ({
  page,
}) => {
  const pdfBytes = buildFivePagePdfBytes();
  let largeFetchCount = 0;
  let failOnce = true;

  await page.route("**/api/v1/library/materials", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        materials: ALL_MATERIALS,
        statistics: {
          releaseId: "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
          materialCount: ALL_MATERIALS.length,
          downloadStarts: 251,
          countingSince: "2026-08-11T00:00:00Z",
          asOf: "2026-12-25T10:00:00Z",
        },
        request_id: "req_catalog",
      }),
    })
  );
  await page.route("**/api/v1/library/materials/mat-pdf-large/preview", (route) => {
    largeFetchCount++;
    if (failOnce) {
      failOnce = false;
      return route.fulfill({
        status: 503,
        contentType: "application/json",
        body: JSON.stringify({ error: "PREVIEW_TEMPORARILY_UNAVAILABLE", message: "unavailable" }),
      });
    }
    return route.fulfill({
      status: 200,
      headers: {
        "Content-Type": "application/pdf",
        "Content-Length": String(pdfBytes.byteLength),
        "Accept-Ranges": "bytes",
        "X-Content-Type-Options": "nosniff",
      },
      body: pdfBytes,
    });
  });

  await page.goto("/library", { waitUntil: "domcontentloaded" });
  await page.locator('[data-library-card-preview="mat-pdf-large"]').click();
  const dialog = page.locator('[data-library-preview-modal="pdf"]');
  await expect(dialog.getByText("大文件流量提醒")).toBeVisible();
  await expect(dialog.getByRole("heading", { name: "该 PDF 体积为 28.0 MB" })).toBeVisible();
  expect(largeFetchCount).toBe(0);

  // Confirm load -> hits 503 -> shows error fallback with retry + download
  await dialog.getByRole("button", { name: "继续在线预览" }).click();
  await expect(dialog.getByRole("alert")).toContainText("在线预览暂时不可用");
  expect(largeFetchCount).toBe(1);

  // Retry succeeds and renders multi-page PDF
  await dialog.getByRole("button", { name: "重试加载" }).click();
  await expect(dialog.locator("[data-library-preview-page-badge]")).toHaveText("第 1 / 5 页");
  expect(largeFetchCount).toBe(2);
});

/**
 * Generates a valid single-page PDF with `/Rotate 90` and content drawn inside
 * a `/Subtype /Form` XObject (the exact patterns that broke the legacy regex renderer).
 */
function buildRotatedFormXObjectPdfBytes(): Buffer {
  const formStream = [
    "0.09 0.08 0.07 rg 40 40 500 320 re f",
    "1 0.30 0 rg 40 360 500 40 re f",
    "0.95 0.94 0.92 rg",
    "BT /F1 24 Tf 70 200 Td (FORM XOBJECT ROTATED 90) Tj ET",
  ].join("\n");
  const pageStream = "q /Fm0 Do Q";

  const objects = [
    "1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
    "2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
    "3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Rotate 90 /Resources << /XObject << /Fm0 5 0 R >> >> /Contents 6 0 R >>\nendobj\n",
    "4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
    `5 0 obj\n<< /Type /XObject /Subtype /Form /BBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Length ${Buffer.byteLength(formStream, "latin1")} >>\nstream\n${formStream}\nendstream\nendobj\n`,
    `6 0 obj\n<< /Length ${Buffer.byteLength(pageStream, "latin1")} >>\nstream\n${pageStream}\nendstream\nendobj\n`,
  ];

  const header = "%PDF-1.4\n";
  let offset = Buffer.byteLength(header, "latin1");
  const xrefEntries = ["0000000000 65535 f \n"];
  for (const obj of objects) {
    xrefEntries.push(`${String(offset).padStart(10, "0")} 00000 n \n`);
    offset += Buffer.byteLength(obj, "latin1");
  }
  const trailer =
    `xref\n0 ${objects.length + 1}\n` +
    xrefEntries.join("") +
    `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\n` +
    `startxref\n${offset}\n%%EOF\n`;

  return Buffer.from(header + objects.join("") + trailer, "latin1");
}

test("self-hosted pdfjs-dist renders /Rotate 90 + Form XObject upright and handles invalid PDF payloads", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const rotatedPdf = buildRotatedFormXObjectPdfBytes();
  const pdfjsRequests: Array<{ url: string; status: number }> = [];
  const consoleErrors: string[] = [];

  page.on("response", (resp) => {
    if (resp.url().includes("/pdfjs/")) {
      pdfjsRequests.push({ url: resp.url(), status: resp.status() });
    }
  });
  page.on("console", (msg) => {
    if (msg.type() === "error") consoleErrors.push(msg.text());
  });

  await page.route("**/api/v1/session", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"authenticated":false}' })
  );
  await page.route("**/api/v1/library/leaderboard", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        data: { season: null, all_time: [], my_rank: null, acknowledgements: [] },
        request_id: "req_lb",
      }),
    })
  );
  await page.route("**/api/v1/library/materials", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        materials: [PDF_MATERIAL],
        statistics: {
          releaseId: "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
          materialCount: 1,
          downloadStarts: 10,
          countingSince: "2026-08-11T00:00:00Z",
          asOf: "2026-12-29T10:00:00Z",
        },
        request_id: "req_catalog",
      }),
    })
  );

  let mode: "rotated" | "invalid" = "rotated";
  await page.route("**/api/v1/library/materials/mat-pdf-01/preview", (route) => {
    if (mode === "invalid") {
      return route.fulfill({
        status: 200,
        headers: { "Content-Type": "application/pdf" },
        body: Buffer.from("<html>not a pdf</html>", "utf8"),
      });
    }
    return route.fulfill({
      status: 200,
      headers: {
        "Content-Type": "application/pdf",
        "Content-Length": String(rotatedPdf.byteLength),
        "Accept-Ranges": "bytes",
      },
      body: rotatedPdf,
    });
  });

  await page.goto("/library", { waitUntil: "domcontentloaded" });
  await page.locator('[data-library-card-preview="mat-pdf-01"]').click();
  const dialog = page.locator('[data-library-preview-modal="pdf"]');
  const canvas = dialog.locator("[data-library-preview-canvas]");
  await expect(dialog.locator("[data-library-preview-page-badge]")).toHaveText("第 1 / 1 页");
  await expect(canvas).toBeVisible();

  // /Rotate 90 on 595x842 MediaBox must render landscape (width > height) with non-blank Form XObject content.
  await expect
    .poll(async () =>
      canvas.evaluate((el) => {
        const c = el as HTMLCanvasElement;
        const rect = c.getBoundingClientRect();
        const data = c.getContext("2d")?.getImageData(0, 0, c.width, c.height).data;
        let nonWhite = 0;
        if (data) {
          for (let i = 0; i < data.length; i += 16) {
            if (data[i] < 245 || data[i + 1] < 245 || data[i + 2] < 245) nonWhite++;
          }
        }
        return { landscape: rect.width > rect.height, nonWhite };
      })
    )
    .toMatchObject({ landscape: true });

  const nonWhitePixels = await canvas.evaluate((el) => {
    const c = el as HTMLCanvasElement;
    const data = c.getContext("2d")!.getImageData(0, 0, c.width, c.height).data;
    let nonWhite = 0;
    for (let i = 0; i < data.length; i += 16) {
      if (data[i] < 245 || data[i + 1] < 245 || data[i + 2] < 245) nonWhite++;
    }
    return nonWhite;
  });
  expect(nonWhitePixels).toBeGreaterThan(200);
  expect(dialog.getByText("当前页包含特殊字库或扫描图像")).toHaveCount(0);
  expect(pdfjsRequests.some((r) => r.url.endsWith("/pdfjs/pdf.worker.min.mjs") && r.status === 200)).toBe(true);
  expect(pdfjsRequests.every((r) => r.status === 200)).toBe(true);
  expect(consoleErrors).toEqual([]);

  await dialog.getByRole("button", { name: "关闭在线预览" }).click();

  // Invalid PDF bytes show actionable error + fallback links
  mode = "invalid";
  await page.locator('[data-library-card-preview="mat-pdf-01"]').click();
  await expect(dialog.getByRole("alert")).toContainText("文件内容不是有效的 PDF 文档");
  await expect(dialog.getByRole("alert").getByRole("link", { name: /下载资料/ })).toBeVisible();
});
