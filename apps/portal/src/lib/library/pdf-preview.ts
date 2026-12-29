/**
 * Client-side PDF multi-page preview engine backed by self-hosted pdfjs-dist
 * (legacy build for Safari 16+ and mobile WebViews) plus pure layout, paging,
 * and touch-swipe helpers.
 *
 * All worker, CMap, standard font, ICC, and WASM decoder assets are served
 * strictly from same-origin `/pdfjs/` with `isEvalSupported: false` and zero
 * external CDN requests.
 */

import type {
  PDFDocumentProxy,
  PDFPageProxy,
  RenderTask,
} from "pdfjs-dist/types/src/display/api";

export type PdfPreviewErrorCode =
  | "INVALID_PDF"
  | "EMPTY_PAGES"
  | "PASSWORD_REQUIRED"
  | "HTTP_ERROR"
  | "NETWORK_ERROR"
  | "DECODE_FAILED";

export class PdfPreviewError extends Error {
  readonly code: PdfPreviewErrorCode;
  readonly status?: number;

  constructor(code: PdfPreviewErrorCode, message: string, status?: number) {
    super(message);
    this.name = "PdfPreviewError";
    this.code = code;
    this.status = status;
  }
}

export interface PdfRenderResult {
  width: number;
  height: number;
  cancelled?: boolean;
}

export interface PdfPreviewLayout {
  scale: number;
  cssWidth: number;
  cssHeight: number;
  padX: number;
  padY: number;
  effectiveFitMode: "page" | "width";
}

export interface LoadedPdfDocument {
  readonly pageCount: number;
  getPageSize(pageNumber: number): Promise<{ width: number; height: number }>;
  renderPageToCanvas(
    pageNumber: number,
    canvas: HTMLCanvasElement,
    options: {
      scale: number;
      dpr?: number;
      isCancelled?: () => boolean;
    }
  ): Promise<PdfRenderResult>;
  destroy(): Promise<void>;
}

const DEFAULT_PAGE_WIDTH = 595.28;
const DEFAULT_PAGE_HEIGHT = 841.89;
const MAX_CANVAS_SIDE = 4096;
const MAX_CANVAS_AREA = 16_000_000;

export const PDF_SWIPE_MAX_MS = 800;
export const PDF_SWIPE_MIN_DISTANCE = 48;
export const PDF_SWIPE_AXIS_RATIO = 1.4;

export const PDFJS_ASSET_BASE = "/pdfjs";
export const PDFJS_WORKER_SRC = `${PDFJS_ASSET_BASE}/pdf.worker.min.mjs`;
export const PDFJS_CMAP_URL = `${PDFJS_ASSET_BASE}/cmaps/`;
export const PDFJS_STANDARD_FONT_DATA_URL = `${PDFJS_ASSET_BASE}/standard_fonts/`;
export const PDFJS_WASM_URL = `${PDFJS_ASSET_BASE}/wasm/`;
export const PDFJS_ICC_URL = `${PDFJS_ASSET_BASE}/iccs/`;

type PdfJsModule = typeof import("pdfjs-dist/legacy/build/pdf.mjs");

let pdfJsModulePromise: Promise<PdfJsModule> | null = null;
const activeCanvasRenderTasks = new WeakMap<HTMLCanvasElement, RenderTask>();

/**
 * Clamps a requested 1-based page number to the valid range for the document.
 */
export function clampPdfPage(next: number, totalPages: number | null): number {
  const safeNext = Number.isFinite(next) ? Math.trunc(next) : 1;
  if (totalPages !== null && Number.isFinite(totalPages) && totalPages > 0) {
    return Math.max(1, Math.min(Math.trunc(totalPages), safeNext));
  }
  return Math.max(1, safeNext);
}

/**
 * Formats the accessible status label for the current PDF page.
 */
export function formatPdfPageLabel(
  page: number,
  totalPages: number | null
): string {
  return totalPages !== null && totalPages > 0
    ? `第 ${page} / ${totalPages} 页`
    : `第 ${page} 页`;
}

/**
 * Computes responsive scale and page box dimensions so mobile viewports always
 * fit width symmetrically while desktop respects the selected fit mode.
 */
export function computePdfPreviewLayout(params: {
  pageWidth: number;
  pageHeight: number;
  stageWidth: number;
  stageHeight: number;
  fitMode: "page" | "width";
  zoom: number;
  maxDesktopWidth?: number;
}): PdfPreviewLayout {
  const safePageWidth =
    params.pageWidth > 0 ? params.pageWidth : DEFAULT_PAGE_WIDTH;
  const safePageHeight =
    params.pageHeight > 0 ? params.pageHeight : DEFAULT_PAGE_HEIGHT;
  const isDesktop = params.stageWidth >= 640;
  const padX = isDesktop ? 56 : 24;
  const padY = isDesktop ? 32 : 24;
  const maxDesktopWidth = params.maxDesktopWidth ?? 860;

  const usableWidth = isDesktop
    ? Math.max(240, Math.min(params.stageWidth - padX, maxDesktopWidth))
    : Math.max(200, params.stageWidth - padX);
  const usableHeight = Math.max(200, params.stageHeight - padY);

  // Mobile has no fit-mode toggle; always fit width so narrow/short Safari
  // viewports fill the horizontal space symmetrically without right-side voids.
  const effectiveFitMode: "page" | "width" = isDesktop
    ? params.fitMode
    : "width";
  const widthScale = usableWidth / safePageWidth;
  const heightScale = usableHeight / safePageHeight;
  const baseScale =
    effectiveFitMode === "page"
      ? Math.min(widthScale, heightScale)
      : widthScale;
  const scale = Math.max(0.3, baseScale * (params.zoom / 100));

  return {
    scale,
    cssWidth: Math.max(120, Math.round(safePageWidth * scale)),
    cssHeight: Math.max(120, Math.round(safePageHeight * scale)),
    padX,
    padY,
    effectiveFitMode,
  };
}

/**
 * Decides whether a single-finger horizontal swipe should turn the page.
 * When the stage overflows horizontally (zoomed in), page turning is allowed
 * only if the gesture both started and ended at the matching horizontal edge.
 */
export function shouldSwipeTurnPage(params: {
  dx: number;
  dy: number;
  dt: number;
  scrollLeftStart: number;
  scrollLeftEnd: number;
  scrollWidth: number;
  clientWidth: number;
  canPrev: boolean;
  canNext: boolean;
}): -1 | 0 | 1 {
  const {
    dx,
    dy,
    dt,
    scrollLeftStart,
    scrollLeftEnd,
    scrollWidth,
    clientWidth,
    canPrev,
    canNext,
  } = params;

  if (
    dt > PDF_SWIPE_MAX_MS ||
    Math.abs(dx) < PDF_SWIPE_MIN_DISTANCE ||
    Math.abs(dx) < Math.abs(dy) * PDF_SWIPE_AXIS_RATIO
  ) {
    return 0;
  }

  const hasHorizontalOverflow = scrollWidth > clientWidth + 2;
  if (dx < 0 && canNext) {
    if (hasHorizontalOverflow) {
      const startedAtRightEdge =
        scrollLeftStart + clientWidth >= scrollWidth - 2;
      const endedAtRightEdge = scrollLeftEnd + clientWidth >= scrollWidth - 2;
      if (!startedAtRightEdge || !endedAtRightEdge) return 0;
    }
    return 1;
  }

  if (dx > 0 && canPrev) {
    if (hasHorizontalOverflow) {
      const startedAtLeftEdge = scrollLeftStart <= 2;
      const endedAtLeftEdge = scrollLeftEnd <= 2;
      if (!startedAtLeftEdge || !endedAtLeftEdge) return 0;
    }
    return -1;
  }

  return 0;
}

/**
 * Builds self-hosted pdfjs-dist `getDocument` options with HTTP Range support,
 * CJK CMap tables, standard fonts, ICC profiles, WASM decoders, and strict
 * `isEvalSupported: false`.
 */
export function buildPdfDocumentOptions(url: string) {
  return {
    url,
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
  };
}

/**
 * Returns true if an error originates from intentional pdf.js task cancellation.
 */
export function isPdfRenderCancelledError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  const name = "name" in error ? String(error.name) : "";
  return (
    name === "RenderingCancelledException" ||
    name === "AbortException" ||
    name === "AbortError"
  );
}

/**
 * Maps an HTTP response status from `/preview` into a user-facing PdfPreviewError.
 */
export function mapPreviewHttpError(status?: number): PdfPreviewError {
  if (status === 404) {
    return new PdfPreviewError(
      "HTTP_ERROR",
      "资料不存在或已下架，请返回资料库重新选择。",
      404
    );
  }
  if (status === 415) {
    return new PdfPreviewError(
      "HTTP_ERROR",
      "暂仅支持 PDF 在线多页预览，请下载原件查看。",
      415
    );
  }
  return new PdfPreviewError(
    "HTTP_ERROR",
    "在线预览暂时不可用，请稍后重试或直接下载原件。",
    status
  );
}

/**
 * Maps raw pdf.js / network errors into complete, actionable user-facing PdfPreviewError instances.
 */
export function classifyPdfJsError(error: unknown): PdfPreviewError {
  if (error instanceof PdfPreviewError) return error;

  const obj =
    error && typeof error === "object"
      ? (error as { name?: unknown; message?: unknown; status?: unknown })
      : null;
  const name = typeof obj?.name === "string" ? obj.name : "";
  const rawMessage = typeof obj?.message === "string" ? obj.message : "";
  const status =
    typeof obj?.status === "number" && Number.isFinite(obj.status)
      ? obj.status
      : undefined;

  if (
    name === "UnexpectedResponseException" ||
    name === "ResponseException" ||
    status !== undefined
  ) {
    return mapPreviewHttpError(status);
  }

  if (name === "MissingPDFException") {
    return mapPreviewHttpError(404);
  }

  if (name === "PasswordException") {
    return new PdfPreviewError(
      "PASSWORD_REQUIRED",
      "该 PDF 已加密，暂不支持在线预览，请下载原件后使用本地阅读器打开。"
    );
  }

  if (name === "InvalidPDFException" || name === "FormatError") {
    return new PdfPreviewError(
      "INVALID_PDF",
      "文件内容不是有效的 PDF 文档，请尝试新标签页打开或直接下载原件。"
    );
  }

  if (
    error instanceof TypeError ||
    /failed to fetch|networkerror|load failed|network request failed/i.test(
      rawMessage
    )
  ) {
    return new PdfPreviewError(
      "NETWORK_ERROR",
      "网络连接中断，在线预览加载失败，请重试或直接下载原件。"
    );
  }

  return new PdfPreviewError(
    "DECODE_FAILED",
    "PDF 解析失败，请尝试新标签页打开或直接下载原件。"
  );
}

/**
 * Computes safe CSS and backing-store canvas dimensions clamped to mobile GPU bounds.
 */
export function computeCanvasBackingSize(params: {
  pageWidth: number;
  pageHeight: number;
  scale: number;
  dpr: number;
}): { cssWidth: number; cssHeight: number; pixelWidth: number; pixelHeight: number } {
  const safeDpr = Math.max(1, Math.min(3, params.dpr));
  let cssWidth = Math.max(120, Math.round(params.pageWidth * params.scale));
  let cssHeight = Math.max(120, Math.round(params.pageHeight * params.scale));
  let pixelWidth = Math.round(cssWidth * safeDpr);
  let pixelHeight = Math.round(cssHeight * safeDpr);

  if (pixelWidth > MAX_CANVAS_SIDE || pixelHeight > MAX_CANVAS_SIDE) {
    const ratio = Math.min(
      MAX_CANVAS_SIDE / pixelWidth,
      MAX_CANVAS_SIDE / pixelHeight
    );
    pixelWidth = Math.round(pixelWidth * ratio);
    pixelHeight = Math.round(pixelHeight * ratio);
    cssWidth = Math.round(pixelWidth / safeDpr);
    cssHeight = Math.round(pixelHeight / safeDpr);
  }
  if (pixelWidth * pixelHeight > MAX_CANVAS_AREA) {
    const areaRatio = Math.sqrt(MAX_CANVAS_AREA / (pixelWidth * pixelHeight));
    pixelWidth = Math.floor(pixelWidth * areaRatio);
    pixelHeight = Math.floor(pixelHeight * areaRatio);
    cssWidth = Math.round(pixelWidth / safeDpr);
    cssHeight = Math.round(pixelHeight / safeDpr);
  }

  return { cssWidth, cssHeight, pixelWidth, pixelHeight };
}

async function getPdfJsModule(): Promise<PdfJsModule> {
  if (!pdfJsModulePromise) {
    pdfJsModulePromise = import("pdfjs-dist/legacy/build/pdf.mjs")
      .then((mod) => {
        if (mod.GlobalWorkerOptions.workerSrc !== PDFJS_WORKER_SRC) {
          mod.GlobalWorkerOptions.workerSrc = PDFJS_WORKER_SRC;
        }
        return mod;
      })
      .catch((err) => {
        pdfJsModulePromise = null;
        throw err;
      });
  }
  return pdfJsModulePromise;
}

/**
 * Loads a remote same-origin PDF document via self-hosted pdfjs-dist with
 * incremental HTTP Range support, progress callbacks, and abort cleanup.
 */
export async function loadPdfDocument(
  url: string,
  options?: {
    signal?: AbortSignal;
    onProgress?: (loadedBytes: number, totalBytes: number) => void;
  }
): Promise<LoadedPdfDocument> {
  const pdfjs = await getPdfJsModule();
  if (options?.signal?.aborted) {
    throw new DOMException("Aborted", "AbortError");
  }

  const loadingTask = pdfjs.getDocument(buildPdfDocumentOptions(url));
  if (options?.onProgress) {
    loadingTask.onProgress = ({
      loaded,
      total,
    }: {
      loaded: number;
      total: number;
    }) => {
      options.onProgress?.(
        Number.isFinite(loaded) ? loaded : 0,
        Number.isFinite(total) ? total : 0
      );
    };
  }

  const onAbort = () => {
    void loadingTask.destroy().catch(() => undefined);
  };
  options?.signal?.addEventListener("abort", onAbort, { once: true });

  let pdfDoc: PDFDocumentProxy;
  try {
    pdfDoc = await loadingTask.promise;
  } catch (err) {
    if (options?.signal?.aborted || isPdfRenderCancelledError(err)) {
      throw new DOMException("Aborted", "AbortError");
    }
    throw classifyPdfJsError(err);
  } finally {
    options?.signal?.removeEventListener("abort", onAbort);
  }

  if (options?.signal?.aborted) {
    await pdfDoc.destroy().catch(() => undefined);
    throw new DOMException("Aborted", "AbortError");
  }

  if (!Number.isFinite(pdfDoc.numPages) || pdfDoc.numPages <= 0) {
    await pdfDoc.destroy().catch(() => undefined);
    throw new PdfPreviewError(
      "EMPTY_PAGES",
      "未能解析到可预览的 PDF 页面，请尝试新标签页打开或直接下载原件。"
    );
  }

  let destroyed = false;
  const pageCache = new Map<number, Promise<PDFPageProxy>>();
  const activeTasks = new Set<RenderTask>();

  const getPage = (pageNumber: number): Promise<PDFPageProxy> => {
    if (destroyed) {
      return Promise.reject(new DOMException("Aborted", "AbortError"));
    }
    if (pageNumber < 1 || pageNumber > pdfDoc.numPages) {
      return Promise.reject(
        new PdfPreviewError("EMPTY_PAGES", `第 ${pageNumber} 页不存在`)
      );
    }
    let cached = pageCache.get(pageNumber);
    if (!cached) {
      cached = pdfDoc.getPage(pageNumber).catch((err) => {
        pageCache.delete(pageNumber);
        throw err;
      });
      pageCache.set(pageNumber, cached);
    }
    return cached;
  };

  return {
    pageCount: pdfDoc.numPages,

    async getPageSize(pageNumber: number) {
      const page = await getPage(pageNumber);
      // getViewport({ scale: 1 }) automatically honors /Rotate and /CropBox.
      const baseViewport = page.getViewport({ scale: 1 });
      return {
        width:
          baseViewport.width > 0 ? baseViewport.width : DEFAULT_PAGE_WIDTH,
        height:
          baseViewport.height > 0 ? baseViewport.height : DEFAULT_PAGE_HEIGHT,
      };
    },

    async renderPageToCanvas(pageNumber, canvas, renderOptions) {
      const isCancelled = () =>
        destroyed || Boolean(renderOptions.isCancelled?.());

      if (isCancelled()) {
        return {
          width: 0,
          height: 0,
          cancelled: true,
        };
      }

      const page = await getPage(pageNumber);
      if (isCancelled()) {
        return {
          width: 0,
          height: 0,
          cancelled: true,
        };
      }

      const baseViewport = page.getViewport({ scale: 1 });
      const dpr =
        renderOptions.dpr ??
        (typeof window !== "undefined" ? window.devicePixelRatio || 1 : 1);
      const { cssWidth, cssHeight, pixelWidth, pixelHeight } =
        computeCanvasBackingSize({
          pageWidth: baseViewport.width,
          pageHeight: baseViewport.height,
          scale: renderOptions.scale,
          dpr,
        });

      // Cancel and settle any in-flight render on the same canvas so pdf.js
      // never rejects with "Cannot use the same canvas during multiple render()".
      const previousTask = activeCanvasRenderTasks.get(canvas);
      if (previousTask) {
        try {
          previousTask.cancel();
        } catch {
          // Ignore already-settled task
        }
        await previousTask.promise.catch(() => undefined);
      }

      if (isCancelled()) {
        return {
          width: cssWidth,
          height: cssHeight,
          cancelled: true,
        };
      }

      canvas.width = pixelWidth;
      canvas.height = pixelHeight;
      canvas.style.width = `${cssWidth}px`;
      canvas.style.height = `${cssHeight}px`;

      const cssScale = cssWidth / baseViewport.width;
      const outputScaleX = pixelWidth / cssWidth;
      const outputScaleY = pixelHeight / cssHeight;
      const viewport = page.getViewport({ scale: cssScale });
      const transform =
        outputScaleX !== 1 || outputScaleY !== 1
          ? [outputScaleX, 0, 0, outputScaleY, 0, 0]
          : undefined;

      const renderTask = page.render({
        canvas,
        viewport,
        transform,
        background: "#FFFFFF",
      });
      activeCanvasRenderTasks.set(canvas, renderTask);
      activeTasks.add(renderTask);

      try {
        await renderTask.promise;
        if (isCancelled()) {
          return {
            width: cssWidth,
            height: cssHeight,
            cancelled: true,
          };
        }
        return {
          width: cssWidth,
          height: cssHeight,
        };
      } catch (err) {
        if (isCancelled() || isPdfRenderCancelledError(err)) {
          return {
            width: cssWidth,
            height: cssHeight,
            cancelled: true,
          };
        }
        throw classifyPdfJsError(err);
      } finally {
        activeTasks.delete(renderTask);
        if (activeCanvasRenderTasks.get(canvas) === renderTask) {
          activeCanvasRenderTasks.delete(canvas);
        }
      }
    },

    async destroy() {
      if (destroyed) return;
      destroyed = true;
      for (const task of activeTasks) {
        try {
          task.cancel();
        } catch {
          // Ignore already-settled task
        }
      }
      activeTasks.clear();
      pageCache.clear();
      await pdfDoc.destroy().catch(() => undefined);
    },
  };
}
