import { describe, expect, it } from "vitest";
import {
  clampPdfPage,
  computePdfPreviewLayout,
  estimatePdfPageCountFromSlice,
  formatPdfPageLabel,
  hasPdfMagicHeader,
  parsePdfDocument,
  parseToUnicodeCMap,
  PdfPreviewError,
  renderPdfPageToCanvas,
  shouldSwipeTurnPage,
} from "./pdf-preview";

function buildSampleMultiPagePdf(): Uint8Array {
  const text = [
    "%PDF-1.4",
    "1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj",
    "2 0 obj<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 /MediaBox [0 0 595 842] >>endobj",
    "3 0 obj<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>endobj",
    "4 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 842 595] /Contents 7 0 R >>endobj",
    "5 0 obj<< /Type /Page /Parent 2 0 R /Contents 8 0 R >>endobj",
    "6 0 obj<< /Length 42 >>stream\nBT /F1 18 Tf 40 760 Td (Page 1 Cover) Tj ET\nendstream\nendobj",
    "7 0 obj<< /Length 44 >>stream\nBT /F1 18 Tf 40 520 Td (Page 2 Lecture) Tj ET\nendstream\nendobj",
    "8 0 obj<< /Length 44 >>stream\nBT /F1 18 Tf 40 760 Td (Page 3 Summary) Tj ET\nendstream\nendobj",
    "%%EOF",
  ].join("\n");
  return new TextEncoder().encode(text);
}

describe("pdf-preview parser", () => {
  it("parses multi-page PDF page tree with inherited and overridden MediaBox", async () => {
    const bytes = buildSampleMultiPagePdf();
    expect(hasPdfMagicHeader(bytes)).toBe(true);
    expect(estimatePdfPageCountFromSlice(bytes)).toBe(3);

    const doc = await parsePdfDocument(bytes);
    expect(doc.pageCount).toBe(3);
    expect(doc.pages[0]).toMatchObject({ pageNumber: 1, width: 595, height: 842, contentRefs: [6] });
    expect(doc.pages[1]).toMatchObject({ pageNumber: 2, width: 842, height: 595, contentRefs: [7] });
    expect(doc.pages[2]).toMatchObject({ pageNumber: 3, width: 595, height: 842, contentRefs: [8] });
  });

  it("rejects non-PDF payloads such as spoofed HTML", async () => {
    const html = new TextEncoder().encode("<html><script>alert(1)</script></html>");
    expect(hasPdfMagicHeader(html)).toBe(false);
    await expect(parsePdfDocument(html)).rejects.toBeInstanceOf(PdfPreviewError);
  });

  it("decodes ToUnicode CMap bfchar and bfrange tables for CJK text", () => {
    const cmap = `
      1 beginbfchar
      <0041> <6CB3>
      endbfchar
      1 beginbfrange
      <0042> <0043> <5357>
      endbfrange
    `;
    const parsed = parseToUnicodeCMap(cmap);
    expect(parsed.get("0041")).toBe("河");
    expect(parsed.get("0042")).toBe("南");
    expect(parsed.get("0043")).toBe(String.fromCodePoint(0x5358));
  });

  it("guards against cyclic /Pages references without infinite recursion", async () => {
    const cyclic = new TextEncoder().encode(
      [
        "%PDF-1.4",
        "1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj",
        "2 0 obj<< /Type /Pages /Kids [2 0 R 3 0 R] /Count 1 >>endobj",
        "3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 400 600] >>endobj",
        "%%EOF",
      ].join("\n")
    );
    const doc = await parsePdfDocument(cyclic);
    expect(doc.pageCount).toBe(1);
    expect(doc.pages[0].width).toBe(400);
  });
});

describe("pdf-preview layout, paging, swipe, and cancellation", () => {
  it("fits mobile width symmetrically on narrow and compact Safari viewports", () => {
    const compact = computePdfPreviewLayout({
      pageWidth: 595,
      pageHeight: 842,
      stageWidth: 390,
      stageHeight: 572,
      fitMode: "page",
      zoom: 100,
    });
    expect(compact.effectiveFitMode).toBe("width");
    expect(compact.cssWidth).toBe(366);
    expect(compact.cssWidth / 390).toBeGreaterThanOrEqual(0.85);
    expect(compact.cssWidth / 390).toBeLessThanOrEqual(0.96);

    const ultraShort = computePdfPreviewLayout({
      pageWidth: 595,
      pageHeight: 842,
      stageWidth: 390,
      stageHeight: 420,
      fitMode: "page",
      zoom: 100,
    });
    expect(ultraShort.effectiveFitMode).toBe("width");
    expect(ultraShort.cssWidth).toBe(366);
  });

  it("honors fit-page vs fit-width on desktop and scales with zoom", () => {
    const fitPage = computePdfPreviewLayout({
      pageWidth: 595,
      pageHeight: 842,
      stageWidth: 1022,
      stageHeight: 730,
      fitMode: "page",
      zoom: 100,
    });
    const fitWidth = computePdfPreviewLayout({
      pageWidth: 595,
      pageHeight: 842,
      stageWidth: 1022,
      stageHeight: 730,
      fitMode: "width",
      zoom: 100,
    });
    const zoomed = computePdfPreviewLayout({
      pageWidth: 595,
      pageHeight: 842,
      stageWidth: 1022,
      stageHeight: 730,
      fitMode: "page",
      zoom: 125,
    });
    expect(fitPage.effectiveFitMode).toBe("page");
    expect(fitPage.cssHeight).toBeLessThanOrEqual(730 - fitPage.padY + 1);
    expect(fitWidth.cssWidth).toBeGreaterThan(fitPage.cssWidth);
    expect(zoomed.cssWidth).toBeGreaterThan(fitPage.cssWidth);
  });

  it("clamps page numbers and formats accessible page labels", () => {
    expect(clampPdfPage(0, 5)).toBe(1);
    expect(clampPdfPage(-3, 5)).toBe(1);
    expect(clampPdfPage(3, 5)).toBe(3);
    expect(clampPdfPage(99, 5)).toBe(5);
    expect(clampPdfPage(Number.NaN, 5)).toBe(1);
    expect(clampPdfPage(0, null)).toBe(1);
    expect(clampPdfPage(4, null)).toBe(4);

    expect(formatPdfPageLabel(1, 5)).toBe("第 1 / 5 页");
    expect(formatPdfPageLabel(2, null)).toBe("第 2 页");
  });

  it("turns pages on swipe when unzoomed and blocks accidental turns while panning zoomed pages", () => {
    expect(
      shouldSwipeTurnPage({
        dx: -90,
        dy: 8,
        dt: 220,
        scrollLeftStart: 0,
        scrollLeftEnd: 0,
        scrollWidth: 390,
        clientWidth: 390,
        canPrev: false,
        canNext: true,
      })
    ).toBe(1);

    expect(
      shouldSwipeTurnPage({
        dx: 90,
        dy: 8,
        dt: 220,
        scrollLeftStart: 0,
        scrollLeftEnd: 0,
        scrollWidth: 390,
        clientWidth: 390,
        canPrev: true,
        canNext: true,
      })
    ).toBe(-1);

    // Zoomed in and panning mid-page must not flip pages.
    expect(
      shouldSwipeTurnPage({
        dx: -90,
        dy: 5,
        dt: 220,
        scrollLeftStart: 40,
        scrollLeftEnd: 130,
        scrollWidth: 620,
        clientWidth: 390,
        canPrev: true,
        canNext: true,
      })
    ).toBe(0);

    // Zoomed in at exact right edge may advance.
    expect(
      shouldSwipeTurnPage({
        dx: -90,
        dy: 5,
        dt: 220,
        scrollLeftStart: 230,
        scrollLeftEnd: 230,
        scrollWidth: 620,
        clientWidth: 390,
        canPrev: true,
        canNext: true,
      })
    ).toBe(1);

    // Vertical scroll or slow drag must not flip.
    expect(
      shouldSwipeTurnPage({
        dx: -60,
        dy: 70,
        dt: 200,
        scrollLeftStart: 0,
        scrollLeftEnd: 0,
        scrollWidth: 390,
        clientWidth: 390,
        canPrev: false,
        canNext: true,
      })
    ).toBe(0);
    expect(
      shouldSwipeTurnPage({
        dx: -90,
        dy: 0,
        dt: 950,
        scrollLeftStart: 0,
        scrollLeftEnd: 0,
        scrollWidth: 390,
        clientWidth: 390,
        canPrev: false,
        canNext: true,
      })
    ).toBe(0);
  });

  it("aborts stale canvas renders before mutating canvas pixels", async () => {
    const doc = await parsePdfDocument(buildSampleMultiPagePdf());
    let contextRequested = false;
    const mockCanvas = {
      width: 100,
      height: 100,
      style: { width: "100px", height: "100px" },
      getContext: () => {
        contextRequested = true;
        return null;
      },
    } as unknown as HTMLCanvasElement;

    const result = await renderPdfPageToCanvas(doc, 1, mockCanvas, {
      scale: 0.6,
      dpr: 3,
      isCancelled: () => true,
    });
    expect(result.cancelled).toBe(true);
    expect(contextRequested).toBe(false);
    expect(mockCanvas.width).toBe(100);
  });
});
