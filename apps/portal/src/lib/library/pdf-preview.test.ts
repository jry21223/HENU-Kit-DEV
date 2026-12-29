import { describe, expect, it } from "vitest";
import {
  buildPdfDocumentOptions,
  clampPdfPage,
  classifyPdfJsError,
  computeCanvasBackingSize,
  computePdfPreviewLayout,
  formatPdfPageLabel,
  isPdfRenderCancelledError,
  PDFJS_CMAP_URL,
  PDFJS_ICC_URL,
  PDFJS_STANDARD_FONT_DATA_URL,
  PDFJS_WASM_URL,
  PDFJS_WORKER_SRC,
  PdfPreviewError,
  shouldSwipeTurnPage,
} from "./pdf-preview";

describe("pdf-preview pdfjs-dist configuration and error classification", () => {
  it("builds strictly self-hosted pdfjs-dist options with eval disabled and Range enabled", () => {
    const opts = buildPdfDocumentOptions("/api/v1/library/materials/mat-1/preview");
    expect(opts).toEqual({
      url: "/api/v1/library/materials/mat-1/preview",
      withCredentials: true,
      cMapUrl: PDFJS_CMAP_URL,
      cMapPacked: true,
      standardFontDataUrl: PDFJS_STANDARD_FONT_DATA_URL,
      wasmUrl: PDFJS_WASM_URL,
      iccUrl: PDFJS_ICC_URL,
      isEvalSupported: false,
      disableRange: false,
      disableStream: false,
      disableAutoFetch: true,
      rangeChunkSize: 65536,
    });
    for (const assetPath of [
      PDFJS_WORKER_SRC,
      opts.cMapUrl,
      opts.standardFontDataUrl,
      opts.wasmUrl,
      opts.iccUrl,
    ]) {
      expect(assetPath.startsWith("/pdfjs/")).toBe(true);
      expect(assetPath).not.toMatch(/^https?:\/\//i);
    }
  });

  it("classifies HTTP, password, invalid PDF, network, and decode errors cleanly", () => {
    const err404 = classifyPdfJsError({ name: "UnexpectedResponseException", status: 404 });
    expect(err404).toBeInstanceOf(PdfPreviewError);
    expect(err404.code).toBe("HTTP_ERROR");
    expect(err404.status).toBe(404);
    expect(err404.message).toContain("资料不存在");

    const err415 = classifyPdfJsError({ name: "UnexpectedResponseException", status: 415 });
    expect(err415.code).toBe("HTTP_ERROR");
    expect(err415.status).toBe(415);
    expect(err415.message).toContain("暂仅支持 PDF");

    const err503 = classifyPdfJsError({ name: "UnexpectedResponseException", status: 503 });
    expect(err503.code).toBe("HTTP_ERROR");
    expect(err503.status).toBe(503);
    expect(err503.message).toContain("在线预览暂时不可用");

    const errMissing = classifyPdfJsError({ name: "MissingPDFException" });
    expect(errMissing.code).toBe("HTTP_ERROR");
    expect(errMissing.status).toBe(404);

    const errPassword = classifyPdfJsError({ name: "PasswordException" });
    expect(errPassword.code).toBe("PASSWORD_REQUIRED");
    expect(errPassword.message).toContain("已加密");

    const errInvalid = classifyPdfJsError({ name: "InvalidPDFException" });
    expect(errInvalid.code).toBe("INVALID_PDF");
    expect(errInvalid.message).toContain("不是有效的 PDF");

    const errNet = classifyPdfJsError(new TypeError("Failed to fetch"));
    expect(errNet.code).toBe("NETWORK_ERROR");
    expect(errNet.message).toContain("网络连接中断");

    const errGeneric = classifyPdfJsError(new Error("boom"));
    expect(errGeneric.code).toBe("DECODE_FAILED");
    expect(errGeneric.message).toContain("PDF 解析失败");
  });

  it("identifies cancellation exceptions without misclassifying real failures", () => {
    expect(isPdfRenderCancelledError({ name: "RenderingCancelledException" })).toBe(true);
    expect(isPdfRenderCancelledError({ name: "AbortException" })).toBe(true);
    expect(isPdfRenderCancelledError({ name: "AbortError" })).toBe(true);
    expect(isPdfRenderCancelledError(new Error("Failed"))).toBe(false);
    expect(isPdfRenderCancelledError(null)).toBe(false);
  });

  it("clamps backing canvas dimensions to mobile GPU limits", () => {
    const normal = computeCanvasBackingSize({
      pageWidth: 595,
      pageHeight: 842,
      scale: 1,
      dpr: 2,
    });
    expect(normal).toEqual({
      cssWidth: 595,
      cssHeight: 842,
      pixelWidth: 1190,
      pixelHeight: 1684,
    });

    const oversized = computeCanvasBackingSize({
      pageWidth: 2000,
      pageHeight: 3000,
      scale: 2,
      dpr: 3,
    });
    expect(oversized.pixelWidth).toBeLessThanOrEqual(4096);
    expect(oversized.pixelHeight).toBeLessThanOrEqual(4096);
    expect(oversized.pixelWidth * oversized.pixelHeight).toBeLessThanOrEqual(16_000_000);
  });
});

describe("pdf-preview layout, paging, and swipe", () => {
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
});
