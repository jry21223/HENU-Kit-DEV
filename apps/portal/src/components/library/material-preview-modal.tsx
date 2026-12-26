"use client";

import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import Link from "next/link";
import type { Material } from "@/lib/library/mock";
import { MATERIAL_TYPES } from "@/lib/library/material-types";
import { readableMaterialTitle } from "@/lib/library/material-title";
import {
  formatBytes,
  formatCollectionSource,
  formatFileBadge,
  formatFileDetail,
  isPdfFormat,
} from "@/lib/library/material-format";
import {
  libraryMaterialDownloadURL,
  libraryMaterialPreviewURL,
} from "@/lib/api/client";
import {
  clampPdfPage,
  computePdfPreviewLayout,
  formatPdfPageLabel,
  parsePdfDocument,
  PdfPreviewError,
  renderPdfPageToCanvas,
  shouldSwipeTurnPage,
  type ParsedPdfDocument,
} from "@/lib/library/pdf-preview";
import { MaterialCover } from "@/components/library/material-cover";

const LARGE_PDF_THRESHOLD_BYTES = 15 * 1024 * 1024; // 15 MB bandwidth guard
const ZOOM_STEPS = [75, 100, 125, 150, 200] as const;
const MIN_ZOOM = 50;
const MAX_ZOOM = 250;

type PreviewEngine = "canvas" | "native";
type FitMode = "page" | "width";
type PdfLoadState =
  | { status: "loading"; loadedBytes: number; totalBytes: number }
  | { status: "ready"; doc: ParsedPdfDocument }
  | { status: "native-ready" }
  | { status: "error"; message: string; unsupported?: boolean };

function detectNativePdfViewer(): boolean {
  if (typeof navigator === "undefined") return false;
  return Boolean(
    (navigator as Navigator & { pdfViewerEnabled?: boolean }).pdfViewerEnabled
  );
}

export interface MaterialPreviewModalProps {
  material: Material | null;
  onClose: () => void;
  showDetailLink?: boolean;
}

/**
 * 资料在线多页预览弹层（DESIGN_SYSTEM v2.1 瑞士印刷 / 博朗工业阅读台）：
 * - PDF 资料：通过同源预览流安全加载（不计入下载次数），桌面端采用超薄单行 Header + 单行 44px 阅读控制栏，
 *   手机端采用顶部单行 Header + 底部单行阅读底栏，将视口高度归还正文；
 * - 非 PDF 资料（DOCX/PPTX/ZIP/MD 等）：沿用同一家族语言，沉静哑光台面展示封面、简介与标签，
 *   明确提示“暂仅支持 PDF 在线多页预览”并提供一键下载。
 */
export default function MaterialPreviewModal({
  material,
  onClose,
  showDetailLink = false,
}: MaterialPreviewModalProps) {
  if (!material) return null;
  return (
    <MaterialPreviewDialog
      key={material.id}
      material={material}
      onClose={onClose}
      showDetailLink={showDetailLink}
    />
  );
}

const useIsomorphicLayoutEffect =
  typeof window !== "undefined" ? useLayoutEffect : useEffect;

interface TouchSwipeStart {
  x: number;
  y: number;
  time: number;
  scrollLeft: number;
  scrollWidth: number;
  clientWidth: number;
}

function MaterialPreviewDialog({
  material,
  onClose,
  showDetailLink,
}: {
  material: Material;
  onClose: () => void;
  showDetailLink: boolean;
}) {
  const titleId = useId();
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const touchStartRef = useRef<TouchSwipeStart | null>(null);

  const [nativeSupported] = useState<boolean>(() => detectNativePdfViewer());
  // Default to canvas everywhere: iOS Safari reports navigator.pdfViewerEnabled=true
  // yet its embedded PDF <iframe> ignores #page=N, leaves pages uncentered, and hides
  // total page count. Desktop users can still opt into the browser's native viewer.
  const [engine, setEngine] = useState<PreviewEngine>("canvas");
  const [fitMode, setFitMode] = useState<FitMode>("page");
  const [page, setPage] = useState(1);
  const [pageInput, setPageInput] = useState("1");
  const [zoom, setZoom] = useState<number>(100);
  const [largeConfirmed, setLargeConfirmed] = useState(false);
  const [reloadNonce, setReloadNonce] = useState(0);
  const [parsedPageCount, setParsedPageCount] = useState<number | null>(null);
  const [stageMeasured, setStageMeasured] = useState(false);
  const [stageSize, setStageSize] = useState({ width: 760, height: 680 });
  const [renderFallbackHint, setRenderFallbackHint] = useState(false);
  const [pdfState, setPdfState] = useState<PdfLoadState>({
    status: "loading",
    loadedBytes: 0,
    totalBytes: material.fileSize ?? 0,
  });

  const isPdf = isPdfFormat(material.fileFormat);
  const previewUrl = libraryMaterialPreviewURL(material.id);
  const downloadUrl = libraryMaterialDownloadURL(material.id);
  const declaredSize = material.fileSize ?? 0;
  const needsLargeConfirm =
    isPdf &&
    engine === "canvas" &&
    declaredSize > LARGE_PDF_THRESHOLD_BYTES &&
    !largeConfirmed;

  const totalPages =
    pdfState.status === "ready"
      ? pdfState.doc.pageCount
      : parsedPageCount !== null && parsedPageCount > 0
        ? parsedPageCount
        : material.pageCount && material.pageCount > 0
          ? material.pageCount
          : null;

  // Lock background scroll while modal is open
  useEffect(() => {
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = prevOverflow;
    };
  }, []);

  // Track stage container width & height before painting the first canvas page
  useIsomorphicLayoutEffect(() => {
    const measure = () => {
      const node = stageRef.current;
      if (!node) return;
      const width = node.clientWidth;
      const height = node.clientHeight;
      if (width > 120 && height > 120) {
        setStageSize((prev) =>
          prev.width === width && prev.height === height
            ? prev
            : { width, height }
        );
        setStageMeasured(true);
      }
    };
    measure();
    if (typeof ResizeObserver === "undefined") {
      window.addEventListener("resize", measure);
      return () => window.removeEventListener("resize", measure);
    }
    const observer = new ResizeObserver(measure);
    if (stageRef.current) observer.observe(stageRef.current);
    return () => observer.disconnect();
  }, []);

  // Smooth Ctrl/Meta + wheel zoom on the PDF reading stage (plain wheel scrolls natively)
  useEffect(() => {
    if (!isPdf) return;
    const node = stageRef.current;
    if (!node) return;
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      const delta = e.deltaY < 0 ? 10 : -10;
      setZoom((current) =>
        Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, current + delta))
      );
    };
    node.addEventListener("wheel", onWheel, { passive: false });
    return () => node.removeEventListener("wheel", onWheel);
  }, [isPdf]);

  // Load PDF bytes for Canvas mode, or validate headers for Native mode
  useEffect(() => {
    if (!isPdf || needsLargeConfirm) return;

    const controller = new AbortController();
    let active = true;

    async function load() {
      if (engine === "native") {
        setPdfState({
          status: "loading",
          loadedBytes: 0,
          totalBytes: declaredSize,
        });
        try {
          const headResp = await fetch(previewUrl, {
            method: "HEAD",
            credentials: "same-origin",
            signal: controller.signal,
          });
          if (!active) return;
          if (!headResp.ok) {
            setPdfState(mapPreviewError(headResp.status));
            return;
          }
          setPdfState({ status: "native-ready" });
        } catch {
          if (!active || controller.signal.aborted) return;
          setPdfState({
            status: "error",
            message: "在线预览暂时不可用，请重试或直接下载原件。",
          });
        }
        return;
      }

      setPdfState({
        status: "loading",
        loadedBytes: 0,
        totalBytes: declaredSize,
      });

      try {
        const resp = await fetch(previewUrl, {
          method: "GET",
          credentials: "same-origin",
          signal: controller.signal,
        });
        if (!active) return;
        if (!resp.ok) {
          setPdfState(mapPreviewError(resp.status));
          return;
        }
        const contentType = resp.headers.get("Content-Type") ?? "";
        if (
          contentType &&
          !contentType.toLowerCase().includes("application/pdf")
        ) {
          setPdfState({
            status: "error",
            unsupported: true,
            message: "暂仅支持 PDF 在线多页预览，请下载原件查看。",
          });
          return;
        }
        const totalHeader = Number.parseInt(
          resp.headers.get("Content-Length") ?? "",
          10
        );
        const totalBytes =
          Number.isFinite(totalHeader) && totalHeader > 0
            ? totalHeader
            : declaredSize;

        let bytes: Uint8Array;
        if (resp.body && typeof resp.body.getReader === "function") {
          const reader = resp.body.getReader();
          const chunks: Uint8Array[] = [];
          let received = 0;
          while (true) {
            const { done, value } = await reader.read();
            if (done) break;
            if (value) {
              chunks.push(value);
              received += value.byteLength;
              if (active) {
                setPdfState({
                  status: "loading",
                  loadedBytes: received,
                  totalBytes,
                });
              }
            }
          }
          bytes = new Uint8Array(received);
          let offset = 0;
          for (const chunk of chunks) {
            bytes.set(chunk, offset);
            offset += chunk.byteLength;
          }
        } else {
          bytes = new Uint8Array(await resp.arrayBuffer());
        }

        if (!active) return;
        const parsed = await parsePdfDocument(bytes);
        if (!active) return;
        setParsedPageCount(parsed.pageCount);
        setPdfState({ status: "ready", doc: parsed });
      } catch (err) {
        if (!active || controller.signal.aborted) return;
        if (err instanceof PdfPreviewError) {
          setPdfState({
            status: "error",
            message: `${err.message}，请尝试新标签页打开或直接下载原件。`,
          });
          return;
        }
        setPdfState({
          status: "error",
          message: "在线预览加载失败，请稍后重试或直接下载原件。",
        });
      }
    }

    void load();
    return () => {
      active = false;
      controller.abort();
    };
  }, [isPdf, needsLargeConfirm, engine, declaredSize, previewUrl, reloadNonce]);

  // Render active page to canvas whenever page/zoom/fitMode/stageSize changes
  useEffect(() => {
    if (pdfState.status !== "ready" || engine !== "canvas" || !stageMeasured) {
      return;
    }
    const canvas = canvasRef.current;
    if (!canvas) return;
    const targetPage = pdfState.doc.pages[page - 1];
    if (!targetPage) return;

    let cancelled = false;
    const layout = computePdfPreviewLayout({
      pageWidth: targetPage.width,
      pageHeight: targetPage.height,
      stageWidth: stageSize.width,
      stageHeight: stageSize.height,
      fitMode,
      zoom,
    });

    void renderPdfPageToCanvas(pdfState.doc, page, canvas, {
      scale: layout.scale,
      isCancelled: () => cancelled,
    })
      .then((result) => {
        if (!cancelled && !result.cancelled) {
          setRenderFallbackHint(result.renderedPrimitives === 0);
        }
      })
      .catch(() => {
        if (!cancelled) setRenderFallbackHint(true);
      });

    return () => {
      cancelled = true;
    };
  }, [pdfState, engine, stageMeasured, page, zoom, fitMode, stageSize]);

  const goToPage = useCallback(
    (next: number) => {
      const clamped = clampPdfPage(next, totalPages);
      setPage(clamped);
      setPageInput(String(clamped));
      if (clamped !== page) {
        setRenderFallbackHint(false);
        stageRef.current?.scrollTo({ top: 0, left: 0 });
      }
    },
    [page, totalPages]
  );

  const stepZoom = useCallback((delta: number) => {
    setZoom((current) => {
      if (delta > 0) {
        const next = ZOOM_STEPS.find((step) => step > current);
        return next ?? ZOOM_STEPS[ZOOM_STEPS.length - 1];
      }
      const prev = [...ZOOM_STEPS].reverse().find((step) => step < current);
      return prev ?? ZOOM_STEPS[0];
    });
  }, []);

  // Keyboard shortcuts: Esc close, Left/Right page turn, +/-/0 zoom
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
        return;
      }
      if (!isPdf) return;
      const target = e.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.isContentEditable)
      ) {
        return;
      }
      if (e.key === "ArrowRight" || e.key === "PageDown") {
        e.preventDefault();
        goToPage(page + 1);
      } else if (e.key === "ArrowLeft" || e.key === "PageUp") {
        e.preventDefault();
        goToPage(page - 1);
      } else if (e.key === "+" || e.key === "=") {
        e.preventDefault();
        stepZoom(1);
      } else if (e.key === "-") {
        e.preventDefault();
        stepZoom(-1);
      } else if (e.key === "0") {
        e.preventDefault();
        setZoom(100);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isPdf, onClose, goToPage, page, stepZoom]);

  const typeMeta = MATERIAL_TYPES[material.type];
  const title = readableMaterialTitle(material);
  const formatBadge = formatFileBadge(material.fileFormat) || "FILE";
  const formatDetail = formatFileDetail(material.fileFormat);
  const sizeLabel = formatBytes(material.fileSize);
  const sourceLabel = formatCollectionSource(material.author);

  const canPrev = page > 1;
  const canNext = totalPages === null ? true : page < totalPages;
  const canDownload = material.price === 0 && material.downloadAvailable;

  const commitPageInput = () => {
    const parsed = Number.parseInt(pageInput.trim(), 10);
    if (Number.isFinite(parsed)) {
      goToPage(parsed);
    } else {
      setPageInput(String(page));
    }
  };

  const handleTouchStart = (e: React.TouchEvent<HTMLDivElement>) => {
    if (e.touches.length !== 1) {
      touchStartRef.current = null;
      return;
    }
    const touch = e.touches[0];
    const node = stageRef.current;
    touchStartRef.current = {
      x: touch.clientX,
      y: touch.clientY,
      time: Date.now(),
      scrollLeft: node?.scrollLeft ?? 0,
      scrollWidth: node?.scrollWidth ?? 0,
      clientWidth: node?.clientWidth ?? 0,
    };
  };

  const handleTouchEnd = (e: React.TouchEvent<HTMLDivElement>) => {
    const start = touchStartRef.current;
    touchStartRef.current = null;
    if (!start || e.changedTouches.length !== 1) return;
    const touch = e.changedTouches[0];
    const node = stageRef.current;
    const direction = shouldSwipeTurnPage({
      dx: touch.clientX - start.x,
      dy: touch.clientY - start.y,
      dt: Date.now() - start.time,
      scrollLeftStart: start.scrollLeft,
      scrollLeftEnd: node?.scrollLeft ?? start.scrollLeft,
      scrollWidth: node?.scrollWidth ?? start.scrollWidth,
      clientWidth: node?.clientWidth ?? start.clientWidth,
      canPrev,
      canNext,
    });
    if (direction !== 0) {
      goToPage(page + direction);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby={titleId}
      data-library-preview-modal={isPdf ? "pdf" : "non-pdf"}
      data-library-preview-engine={isPdf ? engine : undefined}
      className="fixed inset-0 z-50 flex items-center justify-center bg-ink/75 p-0 sm:p-4"
      onClick={onClose}
    >
      <div
        className={`relative flex w-full flex-col overflow-hidden bg-paper sm:max-w-5xl sm:border sm:border-ink ${
          isPdf
            ? "h-[100dvh] sm:h-[92dvh]"
            : "max-h-[100dvh] sm:max-h-[90dvh]"
        }`}
        onClick={(e) => e.stopPropagation()}
      >
        {/* 顶部超紧凑单行 Header（桌面端与手机端均为 48px 单行） */}
        <header
          data-library-preview-header
          className="order-1 flex h-12 shrink-0 items-center justify-between gap-2 border-b border-line bg-paper-raised px-2.5 sm:px-4"
        >
          <div className="flex min-w-0 flex-1 items-center gap-2 sm:gap-2.5">
            <span className="shrink-0 border border-ink bg-ink px-1.5 py-0.5 font-mono text-xs font-medium text-paper">
              <span className="tracking-widest">{formatBadge}</span>
            </span>
            <h2
              id={titleId}
              className="min-w-0 truncate font-display text-sm font-bold text-ink sm:text-base"
            >
              {title}
            </h2>
            {sizeLabel && (
              <span className="hidden shrink-0 font-mono text-xs tabular-nums text-ink/60 sm:inline">
                {sizeLabel}
              </span>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-1 sm:gap-1.5">
            {isPdf && nativeSupported && (
              <button
                type="button"
                onClick={() =>
                  setEngine((current) =>
                    current === "native" ? "canvas" : "native"
                  )
                }
                className="hidden min-h-11 min-w-11 items-center justify-center border border-transparent px-2.5 font-mono text-xs text-ink/75 transition-colors hover:border-line hover:bg-paper hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring md:inline-flex"
              >
                {engine === "native" ? "分页模式" : "系统视图"}
              </button>
            )}
            {isPdf && showDetailLink && (
              <Link
                href={`/library/item/${material.id}`}
                onClick={onClose}
                className="hidden min-h-11 min-w-11 items-center justify-center border border-transparent px-2.5 font-mono text-xs text-ink/75 transition-colors hover:border-line hover:bg-paper hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring sm:inline-flex"
              >
                详情
              </Link>
            )}
            {isPdf && (
              <a
                href={previewUrl}
                target="_blank"
                rel="noreferrer"
                className="hidden min-h-11 min-w-11 items-center justify-center border border-transparent px-2.5 font-mono text-xs text-ink/75 transition-colors hover:border-line hover:bg-paper hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring sm:inline-flex"
              >
                新标签页 ↗
              </a>
            )}
            {isPdf && canDownload && (
              <a
                href={downloadUrl}
                target="_blank"
                rel="noreferrer"
                aria-label="下载资料"
                className="inline-flex min-h-11 min-w-11 items-center justify-center border border-transparent font-mono text-xs font-medium text-ink transition-colors hover:bg-paper hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring sm:border-ink sm:bg-ink sm:px-3.5 sm:text-paper sm:hover:border-accent sm:hover:bg-accent sm:hover:text-ink"
              >
                <span className="hidden sm:inline">下载 ↓</span>
                <span aria-hidden className="text-sm sm:hidden">
                  ↓
                </span>
              </a>
            )}
            <button
              type="button"
              onClick={onClose}
              aria-label="关闭在线预览"
              className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center border border-transparent font-mono text-xs text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring sm:border-line sm:px-3"
            >
              <span className="hidden sm:inline">关闭 ×</span>
              <span aria-hidden className="text-base leading-none sm:hidden">
                ×
              </span>
            </button>
          </div>
        </header>

        {/* PDF 单行阅读控制栏：桌面端位于顶栏下方（order-2），手机端固定于视口底部（order-3） */}
        {isPdf && (
          <div
            data-library-preview-controls
            className="order-3 flex shrink-0 items-center justify-between gap-1 border-t border-line bg-paper-raised px-1.5 pb-safe sm:order-2 sm:border-t-0 sm:border-b sm:bg-paper sm:px-4 sm:pb-0"
          >
            <span
              className="sr-only"
              role="status"
              data-library-preview-page-badge
            >
              {formatPdfPageLabel(page, totalPages)}
            </span>

            {/* 翻页控制组 */}
            <div className="flex h-11 items-center gap-0.5 sm:gap-1">
              <button
                type="button"
                onClick={() => goToPage(page - 1)}
                disabled={!canPrev}
                aria-label="上一页"
                className="inline-flex min-h-11 min-w-11 items-center justify-center px-2 font-mono text-xs text-ink transition-colors hover:bg-ink/5 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-40 sm:px-2.5"
              >
                <span aria-hidden>←</span>
                <span className="ml-1 hidden sm:inline">上一页</span>
              </button>

              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  commitPageInput();
                }}
                className="inline-flex items-center gap-1 font-mono text-xs tabular-nums text-ink"
              >
                <input
                  type="text"
                  inputMode="numeric"
                  aria-label="当前页码"
                  value={pageInput}
                  onChange={(e) =>
                    setPageInput(e.target.value.replace(/[^0-9]/g, ""))
                  }
                  onBlur={commitPageInput}
                  className="min-h-11 w-11 border-x border-line bg-paper-raised px-1 text-center font-mono text-xs text-ink focus:border-focus-ring focus:outline-none sm:w-12"
                />
                <span
                  data-library-preview-page-total
                  className="shrink-0 whitespace-nowrap pr-1 text-ink/65"
                >
                  {totalPages ? `/ ${totalPages}` : "/ —"}
                  <span className="hidden sm:inline"> 页</span>
                </span>
              </form>

              <button
                type="button"
                onClick={() => goToPage(page + 1)}
                disabled={!canNext}
                aria-label="下一页"
                className="inline-flex min-h-11 min-w-11 items-center justify-center px-2 font-mono text-xs text-ink transition-colors hover:bg-ink/5 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-40 sm:px-2.5"
              >
                <span className="mr-1 hidden sm:inline">下一页</span>
                <span aria-hidden>→</span>
              </button>
            </div>

            {/* 缩放与适配切换组 */}
            <div className="flex h-11 items-center gap-0.5 sm:gap-1">
              <button
                type="button"
                onClick={() => stepZoom(-1)}
                disabled={zoom <= ZOOM_STEPS[0]}
                aria-label="缩小页面"
                className="inline-flex min-h-11 min-w-11 items-center justify-center font-mono text-sm text-ink transition-colors hover:bg-ink/5 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-40"
              >
                −
              </button>
              <button
                type="button"
                onClick={() => setZoom(100)}
                aria-label="重置缩放为 100%"
                className="inline-flex min-h-11 min-w-12 items-center justify-center px-1.5 font-mono text-xs tabular-nums text-ink transition-colors hover:bg-ink/5 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring"
              >
                {zoom}%
              </button>
              <button
                type="button"
                onClick={() => stepZoom(1)}
                disabled={zoom >= ZOOM_STEPS[ZOOM_STEPS.length - 1]}
                aria-label="放大页面"
                className="inline-flex min-h-11 min-w-11 items-center justify-center font-mono text-sm text-ink transition-colors hover:bg-ink/5 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-40"
              >
                +
              </button>

              <span
                aria-hidden
                className="mx-1 hidden h-4 w-px bg-line sm:inline-block"
              />

              <div
                role="group"
                aria-label="页面适配方式"
                className="hidden items-center sm:inline-flex"
              >
                <button
                  type="button"
                  onClick={() => {
                    setFitMode("width");
                    setZoom(100);
                  }}
                  aria-pressed={fitMode === "width"}
                  className={`inline-flex min-h-11 min-w-11 items-center justify-center px-2.5 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring ${
                    fitMode === "width"
                      ? "border-x border-ink/20 bg-paper-raised font-medium text-ink shadow-[inset_0_-2px_0_0_var(--color-ink)]"
                      : "text-ink/65 hover:bg-ink/5 hover:text-ink"
                  }`}
                >
                  适应宽度
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setFitMode("page");
                    setZoom(100);
                  }}
                  aria-pressed={fitMode === "page"}
                  className={`inline-flex min-h-11 min-w-11 items-center justify-center px-2.5 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring ${
                    fitMode === "page"
                      ? "border-x border-ink/20 bg-paper-raised font-medium text-ink shadow-[inset_0_-2px_0_0_var(--color-ink)]"
                      : "text-ink/65 hover:bg-ink/5 hover:text-ink"
                  }`}
                >
                  适应整页
                </button>
              </div>
            </div>
          </div>
        )}

        {/* 主体视区：沉静哑光暖纸台面（#E8E4DC），禁止背景网格线；滚动与内边距分离避免 Safari 溢出裁切 */}
        {isPdf ? (
          <div
            ref={stageRef}
            data-library-preview-stage
            onTouchStart={handleTouchStart}
            onTouchEnd={handleTouchEnd}
            onTouchCancel={() => {
              touchStartRef.current = null;
            }}
            className="order-2 relative min-h-0 flex-1 overflow-auto bg-[#E8E4DC] sm:order-3"
          >
            {needsLargeConfirm ? (
              <div className="box-border flex min-h-full w-full items-center justify-center p-3 sm:px-7 sm:py-4">
              <div className="w-full max-w-lg border border-ink bg-paper-raised p-5 sm:p-6">
                <p className="font-mono text-xs text-accent-text">
                  大文件流量提醒
                </p>
                <h3 className="mt-2 font-display text-lg font-bold text-ink">
                  该 PDF 体积为 {formatBytes(declaredSize)}
                </h3>
                <p className="mt-2 text-sm leading-6 text-ink/75">
                  在线多页预览需加载完整文件内容，移动网络下可能消耗较多流量。你可以确认后继续预览，或直接下载原件。
                </p>
                <div className="mt-5 flex flex-wrap items-center gap-3">
                  <button
                    type="button"
                    onClick={() => setLargeConfirmed(true)}
                    className="inline-flex min-h-11 items-center justify-center border border-ink bg-ink px-5 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                  >
                    继续在线预览
                  </button>
                  <a
                    href={downloadUrl}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex min-h-11 items-center justify-center border border-ink bg-paper-raised px-5 font-mono text-xs text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                  >
                    直接下载原件 ↓
                  </a>
                </div>
              </div>
              </div>
            ) : pdfState.status === "loading" ? (
              <div className="box-border flex min-h-full w-full items-center justify-center p-3 sm:px-7 sm:py-4">
              <div
                role="status"
                className="w-full max-w-md border border-ink/25 bg-paper-raised p-5"
              >
                <p className="font-mono text-xs text-ink">
                  正在加载 PDF 预览…
                </p>
                <div className="mt-3 h-1.5 w-full overflow-hidden border border-ink/20 bg-paper">
                  <div
                    className="h-full bg-ink transition-all duration-150"
                    style={{
                      width:
                        pdfState.totalBytes > 0
                          ? `${Math.min(
                              100,
                              Math.max(
                                12,
                                Math.round(
                                  (pdfState.loadedBytes / pdfState.totalBytes) *
                                    100
                                )
                              )
                            )}%`
                          : "35%",
                    }}
                  />
                </div>
                <p className="mt-2 font-mono text-xs tabular-nums text-ink/65">
                  {pdfState.loadedBytes > 0
                    ? pdfState.totalBytes > 0
                      ? `已加载 ${formatBytes(pdfState.loadedBytes)} / ${formatBytes(pdfState.totalBytes)}`
                      : `已加载 ${formatBytes(pdfState.loadedBytes)}`
                    : "在线浏览不计入下载次数，请稍候"}
                </p>
              </div>
              </div>
            ) : pdfState.status === "error" ? (
              <div className="box-border flex min-h-full w-full items-center justify-center p-3 sm:px-7 sm:py-4">
              <div
                role="alert"
                className="w-full max-w-lg border border-ink bg-paper-raised p-5 sm:p-6"
              >
                <p className="font-mono text-xs text-accent-text">
                  预览加载受限
                </p>
                <p className="mt-2 text-sm leading-6 text-ink">
                  {pdfState.message}
                </p>
                <div className="mt-5 flex flex-wrap items-center gap-3">
                  {!pdfState.unsupported && (
                    <button
                      type="button"
                      onClick={() => setReloadNonce((n) => n + 1)}
                      className="inline-flex min-h-11 items-center justify-center border border-ink bg-paper-raised px-4 font-mono text-xs text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                    >
                      重试加载
                    </button>
                  )}
                  {!pdfState.unsupported && (
                    <a
                      href={previewUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex min-h-11 items-center justify-center border border-ink/30 bg-paper-raised px-4 font-mono text-xs text-ink transition-colors hover:border-ink hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                    >
                      新标签页打开 ↗
                    </a>
                  )}
                  <a
                    href={downloadUrl}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex min-h-11 items-center justify-center border border-ink bg-ink px-5 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                  >
                    下载资料 ↓
                  </a>
                </div>
              </div>
              </div>
            ) : pdfState.status === "native-ready" && engine === "native" ? (
              <div className="box-border flex h-full min-h-0 w-full flex-col p-3 sm:px-7 sm:py-4">
                <iframe
                  key={`${material.id}-${page}-${zoom}-${fitMode}`}
                  title={`${title} 第 ${page} 页在线预览`}
                  src={`${previewUrl}#page=${page}&zoom=${zoom}&view=${fitMode === "page" ? "Fit" : "FitH"}&navpanes=0`}
                  className="min-h-0 w-full flex-1 border border-ink/25 bg-paper-raised"
                />
              </div>
            ) : pdfState.status === "ready" && engine === "canvas" ? (
              <div className="box-border flex min-h-full w-fit min-w-full flex-col items-center justify-center gap-3 p-3 sm:px-7 sm:py-4">
                <div
                  data-library-preview-page-frame
                  className="shrink-0 bg-paper-raised ring-1 ring-ink/25"
                >
                  <canvas
                    ref={canvasRef}
                    data-library-preview-canvas
                    aria-label={`${title} 第 ${page} 页预览`}
                    className="block max-w-none bg-paper-raised"
                  />
                </div>

                {renderFallbackHint && (
                  <div className="w-full max-w-xl border border-ink/20 border-l-2 border-l-accent-text bg-paper-raised px-4 py-3 text-xs leading-5 text-ink">
                    当前页包含特殊字库或扫描图像，若显示不完整可
                    <a
                      href={previewUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="mx-0.5 inline underline decoration-accent-text underline-offset-2 hover:text-accent-text"
                    >
                      新标签页打开 ↗
                    </a>
                    或直接下载原件查看完整排版。
                  </div>
                )}
              </div>
            ) : null}
          </div>
        ) : (
          /* 非 PDF 文档克制降级视图：与 PDF 预览保持统一暖纸台面与家族排版语言 */
          <div
            data-library-preview-stage
            className="order-2 overflow-auto bg-[#E8E4DC] p-4 sm:p-6"
          >
            <div className="mx-auto grid max-w-4xl gap-6 md:grid-cols-[288px_1fr] md:items-start">
              <div className="mx-auto w-full max-w-[288px]">
                <MaterialCover
                  title={title}
                  typeName={typeMeta.name}
                  materialType={material.type}
                  subject={material.subject}
                  fileFormat={material.fileFormat}
                  fileSize={material.fileSize}
                  pageCount={material.pageCount}
                  coverUrl={material.coverUrl}
                  toc={material.toc}
                />
              </div>

              <div className="min-w-0 space-y-4 border border-ink/20 bg-paper-raised p-4 sm:p-5">
                <div
                  data-library-preview-unsupported
                  className="border-l-2 border-l-accent-text bg-paper px-3.5 py-3"
                >
                  <p className="font-display text-base font-bold text-ink">
                    暂仅支持 PDF 在线多页预览
                  </p>
                  <p className="mt-1 text-sm leading-6 text-ink/75">
                    当前资料为 {formatDetail}
                    {sizeLabel ? `（${sizeLabel}）` : ""}
                    ，暂不支持在浏览器内直接翻页浏览。可先查看封面、简介与标签，确认需要后下载原件打开。
                  </p>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  {[
                    formatDetail,
                    sizeLabel,
                    material.pageCount && material.pageCount > 0
                      ? `共 ${material.pageCount} 页`
                      : "",
                    `${sourceLabel} · ↓ ${material.downloads}`,
                  ]
                    .filter(Boolean)
                    .map((pill) => (
                      <span
                        key={pill}
                        className="border border-line bg-paper px-2.5 py-1 font-mono text-xs tabular-nums text-ink/75"
                      >
                        {pill}
                      </span>
                    ))}
                </div>

                {material.intro ? (
                  <div className="border-t border-line pt-3.5">
                    <p className="font-mono text-xs text-ink/65">资料简介</p>
                    <p className="mt-1.5 text-sm leading-6 text-ink">
                      {material.intro}
                    </p>
                  </div>
                ) : (
                  <div className="border-t border-line pt-3.5">
                    <p className="font-mono text-xs text-ink/65">收录说明</p>
                    <p className="mt-1.5 text-sm leading-6 text-ink/80">
                      本资料归档于「{material.subject} · {typeMeta.name}
                      」，提供已校验的原件文件下载。
                    </p>
                  </div>
                )}

                {material.tags && material.tags.length > 0 && (
                  <div className="flex flex-wrap items-center gap-2">
                    {material.tags.map((tag) => (
                      <span
                        key={tag}
                        className="border border-ink/20 bg-paper px-2.5 py-1 font-mono text-xs text-ink/75"
                      >
                        {tag}
                      </span>
                    ))}
                  </div>
                )}

                {canDownload && (
                  <div className="flex flex-wrap items-center gap-3 border-t border-line pt-4">
                    <a
                      href={downloadUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex min-h-11 items-center justify-center border border-ink bg-ink px-6 font-mono text-sm text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                    >
                      下载资料 ↓{sizeLabel ? `（${sizeLabel}）` : ""}
                    </a>
                    {showDetailLink && (
                      <Link
                        href={`/library/item/${material.id}`}
                        onClick={onClose}
                        className="inline-flex min-h-11 items-center justify-center border border-ink bg-paper-raised px-5 font-mono text-sm text-ink transition-colors hover:bg-paper hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                      >
                        查看完整详情 →
                      </Link>
                    )}
                  </div>
                )}
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

function mapPreviewError(status: number): PdfLoadState {
  if (status === 404) {
    return {
      status: "error",
      message: "资料不存在或已下架，请返回资料库重新选择。",
    };
  }
  if (status === 415) {
    return {
      status: "error",
      unsupported: true,
      message: "暂仅支持 PDF 在线多页预览，请下载原件查看。",
    };
  }
  return {
    status: "error",
    message: "在线预览暂时不可用，请稍后重试或直接下载原件。",
  };
}
