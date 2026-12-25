"use client";

import { useCallback, useEffect, useId, useRef, useState } from "react";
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
  parsePdfDocument,
  PdfPreviewError,
  renderPdfPageToCanvas,
  type ParsedPdfDocument,
} from "@/lib/library/pdf-preview";
import { MaterialCover } from "@/components/library/material-cover";

const LARGE_PDF_THRESHOLD_BYTES = 15 * 1024 * 1024; // 15 MB bandwidth guard
const ZOOM_STEPS = [75, 100, 125, 150, 200] as const;

type PreviewEngine = "canvas" | "native";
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
 * 资料在线多页预览弹层：
 * - PDF 资料：通过同源预览流安全加载（不计入下载次数），支持多页翻页、页码跳转、
 *   缩放、键盘快捷键与手机左右滑动翻页，以及大文件流量确认与失败优雅降级；
 * - 非 PDF 资料（DOCX/PPTX/ZIP/MD 等）：展示高清封面、简介、标签与文件大小，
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
  const touchStartRef = useRef<{ x: number; y: number; time: number } | null>(
    null
  );

  const [nativeSupported] = useState<boolean>(() => detectNativePdfViewer());
  const [engine, setEngine] = useState<PreviewEngine>(() =>
    detectNativePdfViewer() ? "native" : "canvas"
  );
  const [page, setPage] = useState(1);
  const [pageInput, setPageInput] = useState("1");
  const [zoom, setZoom] = useState<number>(100);
  const [largeConfirmed, setLargeConfirmed] = useState(false);
  const [reloadNonce, setReloadNonce] = useState(0);
  const [stageWidth, setStageWidth] = useState(760);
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

  // Track stage container width for responsive fit-to-width canvas scaling
  useEffect(() => {
    const measure = () => {
      const width = stageRef.current?.clientWidth;
      if (width && width > 120) setStageWidth(width);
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

  // Render active page to canvas whenever page/zoom/stageWidth changes
  useEffect(() => {
    if (pdfState.status !== "ready" || engine !== "canvas") return;
    const canvas = canvasRef.current;
    if (!canvas) return;
    const targetPage = pdfState.doc.pages[page - 1];
    if (!targetPage) return;

    let cancelled = false;
    const usableWidth = Math.max(240, Math.min(stageWidth - 24, 860));
    const fitScale = usableWidth / targetPage.width;
    const effectiveScale = Math.max(0.3, fitScale * (zoom / 100));

    void renderPdfPageToCanvas(pdfState.doc, page, canvas, {
      scale: effectiveScale,
    })
      .then((result) => {
        if (!cancelled) {
          setRenderFallbackHint(result.renderedPrimitives === 0);
        }
      })
      .catch(() => {
        if (!cancelled) setRenderFallbackHint(true);
      });

    return () => {
      cancelled = true;
    };
  }, [pdfState, engine, page, zoom, stageWidth]);

  const goToPage = useCallback(
    (next: number) => {
      const clamped =
        totalPages !== null
          ? Math.max(1, Math.min(totalPages, next))
          : Math.max(1, next);
      setPage(clamped);
      setPageInput(String(clamped));
    },
    [totalPages]
  );

  const stepZoom = useCallback((delta: number) => {
    setZoom((current) => {
      const idx = ZOOM_STEPS.findIndex((z) => z >= current);
      const base = idx === -1 ? 1 : idx;
      const nextIdx = Math.max(0, Math.min(ZOOM_STEPS.length - 1, base + delta));
      return ZOOM_STEPS[nextIdx];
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

  const commitPageInput = () => {
    const parsed = Number.parseInt(pageInput.trim(), 10);
    if (Number.isFinite(parsed)) {
      goToPage(parsed);
    } else {
      setPageInput(String(page));
    }
  };

  const handleTouchStart = (e: React.TouchEvent<HTMLDivElement>) => {
    if (e.touches.length !== 1) return;
    const touch = e.touches[0];
    touchStartRef.current = {
      x: touch.clientX,
      y: touch.clientY,
      time: Date.now(),
    };
  };

  const handleTouchEnd = (e: React.TouchEvent<HTMLDivElement>) => {
    const start = touchStartRef.current;
    touchStartRef.current = null;
    if (!start || e.changedTouches.length !== 1) return;
    const touch = e.changedTouches[0];
    const dx = touch.clientX - start.x;
    const dy = touch.clientY - start.y;
    const dt = Date.now() - start.time;
    if (dt > 800 || Math.abs(dx) < 48 || Math.abs(dx) < Math.abs(dy) * 1.4) {
      return;
    }
    if (dx < 0 && canNext) {
      goToPage(page + 1);
    } else if (dx > 0 && canPrev) {
      goToPage(page - 1);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby={titleId}
      data-library-preview-modal={isPdf ? "pdf" : "non-pdf"}
      className="fixed inset-0 z-50 flex items-center justify-center bg-ink/75 p-2 sm:p-4"
      onClick={onClose}
    >
      <div
        className="relative flex max-h-[94dvh] w-full max-w-5xl flex-col overflow-hidden border border-ink bg-paper shadow-xl"
        onClick={(e) => e.stopPropagation()}
      >
        {/* 顶部标题与主操作栏 */}
        <div className="flex flex-col gap-2 border-b border-line bg-paper-raised px-3 py-2.5 sm:flex-row sm:items-center sm:justify-between sm:px-5 sm:py-3">
          <div className="flex min-w-0 flex-1 items-center justify-between gap-2.5">
            <div className="flex min-w-0 flex-1 items-center gap-2.5">
              <span className="shrink-0 border border-ink bg-ink px-2 py-0.5 font-mono text-xs font-medium text-paper">
                <span className="tracking-widest">{formatBadge}</span>
              </span>
              <div className="min-w-0">
                <h2
                  id={titleId}
                  className="truncate font-display text-sm font-bold text-ink sm:text-base"
                >
                  {title}
                </h2>
                <p className="truncate font-mono text-xs text-ink/65">
                  {[
                    typeMeta.name,
                    material.subject,
                    sizeLabel,
                    totalPages ? `共 ${totalPages} 页` : "",
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
              </div>
            </div>
            <button
              type="button"
              onClick={onClose}
              aria-label="关闭在线预览"
              className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center border border-ink/25 bg-paper-raised px-3 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring sm:hidden"
            >
              关闭 ×
            </button>
          </div>

          <div className="flex shrink-0 flex-wrap items-center gap-2">
            {isPdf && nativeSupported && (
              <button
                type="button"
                onClick={() =>
                  setEngine((current) =>
                    current === "native" ? "canvas" : "native"
                  )
                }
                className="inline-flex min-h-11 min-w-11 items-center justify-center border border-ink/25 bg-paper px-3 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                {engine === "native" ? "切换分页模式" : "切换系统视图"}
              </button>
            )}
            {showDetailLink && (
              <Link
                href={`/library/item/${material.id}`}
                onClick={onClose}
                className="inline-flex min-h-11 min-w-11 items-center justify-center border border-ink/25 bg-paper px-3 font-mono text-xs text-ink transition-colors hover:border-ink hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                资料详情
              </Link>
            )}
            {material.price === 0 && material.downloadAvailable && (
              <a
                href={downloadUrl}
                target="_blank"
                rel="noreferrer"
                className="inline-flex min-h-11 min-w-11 items-center justify-center border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                下载资料 ↓
              </a>
            )}
            <button
              type="button"
              onClick={onClose}
              aria-label="关闭在线预览"
              className="hidden min-h-11 min-w-11 shrink-0 items-center justify-center border border-ink/25 bg-paper-raised px-3 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring sm:inline-flex"
            >
              关闭 ×
            </button>
          </div>
        </div>

        {/* PDF 多页控制栏 */}
        {isPdf && (
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-paper px-3 py-2 sm:px-5">
            <div className="flex flex-wrap items-center gap-1.5 sm:gap-2">
              <button
                type="button"
                onClick={() => goToPage(page - 1)}
                disabled={!canPrev}
                aria-label="上一页"
                className="inline-flex min-h-11 min-w-11 items-center justify-center border border-ink/30 bg-paper-raised px-3 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-45"
              >
                ← 上一页
              </button>

              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  commitPageInput();
                }}
                className="inline-flex items-center gap-1.5 font-mono text-xs tabular-nums text-ink"
              >
                <span>第</span>
                <input
                  type="text"
                  inputMode="numeric"
                  aria-label="当前页码"
                  value={pageInput}
                  onChange={(e) =>
                    setPageInput(e.target.value.replace(/[^0-9]/g, ""))
                  }
                  onBlur={commitPageInput}
                  className="min-h-11 w-14 border border-ink/30 bg-paper-raised px-2 text-center font-mono text-xs text-ink focus:border-focus-ring focus:outline-none"
                />
                <span>{totalPages ? `/ ${totalPages} 页` : "页"}</span>
              </form>

              <button
                type="button"
                onClick={() => goToPage(page + 1)}
                disabled={!canNext}
                aria-label="下一页"
                className="inline-flex min-h-11 min-w-11 items-center justify-center border border-ink/30 bg-paper-raised px-3 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-45"
              >
                下一页 →
              </button>
            </div>

            <div className="flex flex-wrap items-center gap-1.5 sm:gap-2">
              <button
                type="button"
                onClick={() => stepZoom(-1)}
                disabled={zoom <= ZOOM_STEPS[0]}
                aria-label="缩小页面"
                className="inline-flex min-h-11 min-w-11 items-center justify-center border border-ink/30 bg-paper-raised px-2.5 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-45"
              >
                −
              </button>
              <button
                type="button"
                onClick={() => setZoom(100)}
                aria-label="重置缩放为 100%"
                className="inline-flex min-h-11 min-w-14 items-center justify-center border border-ink/20 bg-paper-raised px-2.5 font-mono text-xs tabular-nums text-ink transition-colors hover:border-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                {zoom}%
              </button>
              <button
                type="button"
                onClick={() => stepZoom(1)}
                disabled={zoom >= ZOOM_STEPS[ZOOM_STEPS.length - 1]}
                aria-label="放大页面"
                className="inline-flex min-h-11 min-w-11 items-center justify-center border border-ink/30 bg-paper-raised px-2.5 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-45"
              >
                +
              </button>
              <a
                href={previewUrl}
                target="_blank"
                rel="noreferrer"
                className="hidden min-h-11 min-w-11 items-center justify-center border border-ink/25 bg-paper-raised px-3 font-mono text-xs text-accent-text transition-colors hover:border-ink hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring md:inline-flex"
              >
                新标签页打开 ↗
              </a>
            </div>
          </div>
        )}

        {/* 主体视区 */}
        {isPdf ? (
          <div
            ref={stageRef}
            onTouchStart={handleTouchStart}
            onTouchEnd={handleTouchEnd}
            className="relative flex min-h-[55dvh] flex-1 flex-col items-center overflow-auto bg-blueprint p-3 sm:min-h-[62dvh] sm:p-6"
          >
            {needsLargeConfirm ? (
              <div className="my-auto w-full max-w-lg border border-ink bg-paper-raised p-5 sm:p-6">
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
                    className="inline-flex min-h-11 items-center justify-center border border-ink bg-accent px-5 font-mono text-xs font-medium text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                  >
                    继续在线预览
                  </button>
                  <a
                    href={downloadUrl}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex min-h-11 items-center justify-center border border-ink bg-ink px-5 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                  >
                    直接下载原件 ↓
                  </a>
                </div>
              </div>
            ) : pdfState.status === "loading" ? (
              <div
                role="status"
                className="my-auto w-full max-w-md border border-ink/25 bg-paper-raised p-5"
              >
                <p className="font-mono text-xs text-ink">
                  正在加载 PDF 预览…
                </p>
                <div className="mt-3 h-2 w-full overflow-hidden border border-ink/20 bg-paper">
                  <div
                    className="h-full bg-accent transition-all duration-150"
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
                    : "预览不计入下载次数，请稍候"}
                </p>
              </div>
            ) : pdfState.status === "error" ? (
              <div
                role="alert"
                className="my-auto w-full max-w-lg border border-ink bg-paper-raised p-5 sm:p-6"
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
                      className="inline-flex min-h-11 items-center justify-center border border-ink bg-paper px-4 font-mono text-xs text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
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
            ) : pdfState.status === "native-ready" && engine === "native" ? (
              <div className="flex w-full flex-1 flex-col">
                <iframe
                  key={`${material.id}-${page}-${zoom}`}
                  title={`${title} 第 ${page} 页在线预览`}
                  src={`${previewUrl}#page=${page}&zoom=${zoom}&navpanes=0`}
                  className="min-h-[60dvh] w-full flex-1 border border-ink bg-paper-raised"
                />
              </div>
            ) : pdfState.status === "ready" && engine === "canvas" ? (
              <div className="flex flex-col items-center gap-3">
                <div className="flex w-full items-center justify-between gap-3 font-mono text-xs text-ink/70">
                  <span data-library-preview-page-badge>
                    第 {page} / {pdfState.doc.pageCount} 页
                  </span>
                  <span className="hidden sm:inline">
                    方向键 ← / → 翻页 · 缩放 {zoom}%
                  </span>
                  <span className="sm:hidden">左右滑动可翻页</span>
                </div>

                <div className="border border-ink bg-paper-raised p-1 shadow-[4px_4px_0_0_rgba(22,21,19,0.12)] sm:p-2">
                  <canvas
                    ref={canvasRef}
                    data-library-preview-canvas
                    aria-label={`${title} 第 ${page} 页预览`}
                    className="block max-w-none bg-paper-raised"
                  />
                </div>

                {renderFallbackHint && (
                  <div className="w-full max-w-xl border border-ink/25 border-l-4 border-l-accent bg-accent-soft px-4 py-3 text-xs leading-5 text-ink">
                    当前页包含特殊字库或扫描图像，若显示不完整可点击右上角“新标签页打开”或直接下载原件查看完整排版。
                  </div>
                )}
              </div>
            ) : null}
          </div>
        ) : (
          /* 非 PDF 文档优雅降级视图 */
          <div className="overflow-auto bg-paper p-4 sm:p-6">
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

              <div className="min-w-0 space-y-4">
                <div
                  data-library-preview-unsupported
                  className="border border-ink/25 border-l-4 border-l-accent bg-accent-soft px-4 py-3.5"
                >
                  <p className="font-display text-base font-bold text-ink">
                    暂仅支持 PDF 在线多页预览
                  </p>
                  <p className="mt-1.5 text-sm leading-6 text-ink/80">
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
                        className="border border-line bg-paper-raised px-2.5 py-1 font-mono text-xs tabular-nums text-ink/75"
                      >
                        {pill}
                      </span>
                    ))}
                </div>

                {material.intro ? (
                  <div className="border border-line bg-paper-raised p-4">
                    <p className="font-mono text-xs text-ink/65">资料简介</p>
                    <p className="mt-1.5 text-sm leading-6 text-ink">
                      {material.intro}
                    </p>
                  </div>
                ) : (
                  <div className="border border-line bg-paper-raised p-4">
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
                        className="border border-ink/20 bg-paper-raised px-2.5 py-1 font-mono text-xs text-ink/75"
                      >
                        {tag}
                      </span>
                    ))}
                  </div>
                )}

                {material.price === 0 && material.downloadAvailable && (
                  <div className="flex flex-wrap items-center gap-3 pt-1">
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
                        className="inline-flex min-h-11 items-center justify-center border border-ink/30 bg-paper-raised px-5 font-mono text-sm text-ink transition-colors hover:border-ink hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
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

        {/* 底部状态条 */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line bg-paper-raised px-3 py-2 font-mono text-xs text-ink/65 sm:px-5">
          <span>在线预览仅浏览不计入下载次数</span>
          <span>学生自主运营 · 非河南大学官方项目</span>
        </div>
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
