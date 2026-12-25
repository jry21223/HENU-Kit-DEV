"use client";

import { useEffect, useRef, useState } from "react";
import {
  formatBytes,
  formatFileBadge,
  getCoverTheme,
} from "@/lib/library/material-format";

export interface MaterialCoverProps {
  title: string;
  typeName: string;
  materialType: string;
  subject: string;
  fileFormat?: string;
  fileSize?: number;
  pageCount?: number;
  coverUrl?: string;
  toc?: string[];
  onOpenPreview?: () => void;
  previewAriaLabel?: string;
}

/**
 * 资料详情页左侧封面：
 * - 有可用 coverUrl 时渲染真实封面图，支持加载态与点击放大灯箱预览；
 * - 无真实封面图时渲染学术讲义/出版物装帧风格的动态排版封面（左侧书脊 + 分类配色 + 标题/科目/格式印章），
 *   不展示灰色骨架或“暂无封面预览”。
 */
export function MaterialCover({
  title,
  typeName,
  materialType,
  subject,
  fileFormat,
  fileSize,
  pageCount,
  coverUrl,
  toc = [],
  onOpenPreview,
  previewAriaLabel,
}: MaterialCoverProps) {
  const [imgStatus, setImgStatus] = useState<{
    url: string;
    status: "loaded" | "error";
  } | null>(null);

  const formatBadge = formatFileBadge(fileFormat);
  const sizeLabel = formatBytes(fileSize);
  const isError =
    !coverUrl || (imgStatus?.url === coverUrl && imgStatus.status === "error");
  const isLoaded =
    Boolean(coverUrl) &&
    imgStatus?.url === coverUrl &&
    imgStatus?.status === "loaded";
  const hasRealCover = Boolean(coverUrl) && !isError;

  const theme = getCoverTheme(materialType);

  if (hasRealCover && coverUrl) {
    return (
      <div
        data-enter
        data-library-cover="image"
        className={`group relative flex aspect-[3/4] w-full shrink-0 overflow-hidden border border-ink shadow-[4px_4px_0_0_rgba(24,24,27,0.08)] md:w-72 ${theme.bg}`}
      >
        <div
          aria-hidden
          className={`w-3 shrink-0 border-r ${theme.spine} ${theme.rule}`}
        />
        <div className="relative flex min-w-0 flex-1 items-center justify-center p-4 sm:p-5">
          {!isLoaded && (
            <div
              aria-hidden
              className="absolute inset-4 flex items-center justify-center border border-ink/15 bg-paper/90 sm:inset-5"
            >
              <span className="font-mono text-xs text-ink/60">
                封面加载中…
              </span>
            </div>
          )}
          <button
            type="button"
            onClick={onOpenPreview}
            disabled={!onOpenPreview}
            aria-label={previewAriaLabel ?? `放大预览 ${title} 封面`}
            className="relative flex h-full w-full flex-col cursor-zoom-in overflow-hidden border border-ink/15 bg-paper text-left shadow-[0_8px_22px_rgba(24,24,27,0.14)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-default"
          >
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img
              src={coverUrl}
              alt={`${title} 封面预览`}
              loading="eager"
              decoding="async"
              onLoad={() => setImgStatus({ url: coverUrl, status: "loaded" })}
              onError={() => setImgStatus({ url: coverUrl, status: "error" })}
              className="min-h-0 w-full flex-1 object-contain"
            />
            <div className="pointer-events-none order-first flex shrink-0 items-center justify-between p-2">
              <span className="border border-ink bg-ink/90 px-1.5 py-0.5 font-mono text-xs font-medium tracking-wider text-paper">
                {formatBadge || typeName}
              </span>
              {pageCount !== undefined && pageCount > 0 && (
                <span className="border border-ink/25 bg-paper/95 px-1.5 py-0.5 font-mono text-xs text-ink">
                  {pageCount} 页
                </span>
              )}
            </div>
            {onOpenPreview && (
              <div className="pointer-events-none flex shrink-0 items-center justify-between border-t border-ink/15 px-2.5 py-1.5 font-mono text-xs text-ink/75">
                <span className="truncate">{typeName} · {subject}</span>
                <span className="shrink-0 text-ink group-hover:text-accent-text">放大 ↗</span>
              </div>
            )}
          </button>
        </div>
      </div>
    );
  }

  const tocPreview = toc.slice(0, 3);
  const stampItems = [
    formatBadge,
    pageCount && pageCount > 0 ? `${pageCount} 页` : "",
    sizeLabel,
  ].filter(Boolean);

  return (
    <div
      data-enter
      data-library-cover="typeset"
      className={`relative flex aspect-[3/4] w-full shrink-0 overflow-hidden border border-ink shadow-[4px_4px_0_0_rgba(24,24,27,0.08)] md:w-72 ${theme.bg}`}
    >
      {/* 左侧装订书脊 */}
      <div
        aria-hidden
        className={`flex w-3.5 shrink-0 flex-col justify-between border-r py-4 ${theme.spine} ${theme.rule}`}
      >
        <span className="mx-auto h-3 w-px bg-ink/25" />
        <span className="mx-auto h-3 w-px bg-ink/25" />
      </div>

      {/* 封面排版主体 */}
      <div className="flex min-w-0 flex-1 flex-col justify-between p-5">
        {/* 顶栏：类型与格式印章 */}
        <div className={`flex items-center justify-between gap-2 border-b pb-3 ${theme.rule}`}>
          <span className={`font-mono text-xs font-medium ${theme.accentText}`}>
            {typeName}
          </span>
          {stampItems.length > 0 && (
            <span className="truncate border border-ink/20 bg-paper/80 px-1.5 py-0.5 font-mono text-xs text-ink/75">
              {stampItems[0]}
            </span>
          )}
        </div>

        {/* 中部：科目与讲义主标题 */}
        <div className="my-auto py-4">
          <p className="truncate font-mono text-xs text-ink/60">
            {subject}
          </p>
          <p className="mt-2 line-clamp-4 break-words font-display text-2xl font-bold leading-snug tracking-tight text-ink">
            {title}
          </p>

          {tocPreview.length > 0 ? (
            <ul className={`mt-4 space-y-1 border-t pt-3 ${theme.rule}`}>
              {tocPreview.map((item, idx) => (
                <li
                  key={idx}
                  className="flex items-baseline gap-2 truncate font-mono text-xs text-ink/65"
                >
                  <span className="shrink-0 text-ink/40">
                    {String(idx + 1).padStart(2, "0")}
                  </span>
                  <span className="truncate">{item}</span>
                </li>
              ))}
            </ul>
          ) : (
            <div className={`mt-5 flex items-center gap-2 border-t pt-3 ${theme.rule}`}>
              <span className="h-1.5 w-1.5 shrink-0 bg-ink/40" aria-hidden />
              <span className="font-mono text-xs text-ink/55">
                {sizeLabel ? `原件体积 ${sizeLabel}` : "公开存档原件"}
              </span>
            </div>
          )}
        </div>

        {/* 底部出版印记 */}
        <div className={`flex items-center justify-between gap-2 border-t pt-3 font-mono text-xs text-ink/55 ${theme.rule}`}>
          <span className="truncate">HENU KIT LIBRARY</span>
          {pageCount && pageCount > 0 ? (
            <span className="shrink-0 tabular-nums">{pageCount}P</span>
          ) : null}
        </div>
      </div>
    </div>
  );
}

/** 书架和推荐共用同一装帧。鼠标悬停时显示首页，无悬停能力的设备直接展示。 */
export function MaterialCoverThumb({
  title,
  materialType,
  fileFormat,
  coverUrl,
  className = "",
}: {
  title: string;
  materialType: string;
  fileFormat?: string;
  coverUrl?: string;
  className?: string;
}) {
  const [imgFailed, setImgFailed] = useState<{ url: string } | null>(null);
  const [intentReady, setIntentReady] = useState(false);
  const hoverTimerRef = useRef<number | null>(null);
  const formatBadge = formatFileBadge(fileFormat);
  const showImage = Boolean(coverUrl) && imgFailed?.url !== coverUrl;
  const theme = getCoverTheme(materialType);

  useEffect(() => {
    return () => {
      if (hoverTimerRef.current !== null) {
        window.clearTimeout(hoverTimerRef.current);
      }
    };
  }, []);

  const handlePointerEnter = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!showImage || e.pointerType !== "mouse") return;
    if (hoverTimerRef.current !== null) window.clearTimeout(hoverTimerRef.current);
    hoverTimerRef.current = window.setTimeout(() => setIntentReady(true), 140);
  };

  const handlePointerLeave = () => {
    if (hoverTimerRef.current !== null) {
      window.clearTimeout(hoverTimerRef.current);
      hoverTimerRef.current = null;
    }
    setIntentReady(false);
  };

  return (
    <div
      data-library-thumb={showImage ? "hover-preview" : "binding"}
      onPointerEnter={handlePointerEnter}
      onPointerLeave={handlePointerLeave}
      onFocus={() => { if (showImage) setIntentReady(true); }}
      onBlur={handlePointerLeave}
      className={`relative flex overflow-hidden ${theme.bg} ${className}`}
    >
      <div
        aria-hidden
        className={`w-2 shrink-0 border-r ${theme.spine} ${theme.rule}`}
      />
      <div className="flex min-w-0 flex-1 flex-col justify-between p-3">
        <div className="flex items-start justify-between gap-2">
          <div aria-hidden className="min-w-0 flex-1 space-y-1.5">
            <div className="h-1 w-2/3 bg-ink/10" />
            <div className="h-1 w-1/2 bg-ink/8" />
          </div>
          {showImage && (
            <span className="hidden shrink-0 border border-ink/20 bg-paper/90 px-1.5 py-0.5 font-mono text-xs text-ink/65 opacity-0 transition-opacity duration-150 group-hover:opacity-100 [@media(hover:hover)]:inline-block">
              悬停看第1页
            </span>
          )}
        </div>
        <div aria-hidden className="flex items-end justify-between">
          <div className="h-1 w-1/3 bg-ink/8" />
          <span className="font-display text-lg font-bold tracking-widest text-ink/18 md:text-xl">
            {formatBadge || "DOC"}
          </span>
        </div>
      </div>

      {showImage && coverUrl && (
        <div
          aria-hidden
          className={`pointer-events-none absolute inset-0 flex items-center justify-center p-1 transition-opacity duration-200 md:p-2.5 ${
            intentReady ? "opacity-100" : "[@media(hover:hover)]:opacity-0"
          } ${theme.bg}`}
        >
          <div className="relative h-full w-full overflow-hidden border border-ink/20 bg-paper p-1 shadow-[0_6px_16px_rgba(24,24,27,0.16)]">
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img
              src={coverUrl}
              alt={`${title} 第1页预览`}
              loading="lazy"
              decoding="async"
              onError={() => setImgFailed({ url: coverUrl })}
              className="h-full w-full object-contain"
            />
          </div>
        </div>
      )}
    </div>
  );
}

export function MaterialCoverModal({
  open,
  onClose,
  title,
  coverUrl,
  formatLabel,
  sizeLabel,
  pageCount,
  onOpenOnlinePreview,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  coverUrl: string;
  formatLabel: string;
  sizeLabel: string;
  pageCount?: number;
  onOpenOnlinePreview?: () => void;
}) {
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={`${title} 封面大图预览`}
      className="fixed inset-0 z-50 flex items-center justify-center bg-ink/75 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="relative flex max-h-[90vh] w-full max-w-2xl flex-col border border-ink bg-paper shadow-xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-line bg-paper-raised px-3 sm:px-4">
          <div className="flex min-w-0 flex-1 items-center gap-2">
            <p className="min-w-0 truncate font-display text-sm font-bold text-ink">
              {title}
            </p>
            <span className="hidden shrink-0 font-mono text-xs text-ink/60 sm:inline">
              {[formatLabel, sizeLabel, pageCount && pageCount > 0 ? `共 ${pageCount} 页` : ""]
                .filter(Boolean)
                .join(" · ")}
            </span>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            {onOpenOnlinePreview && (
              <button
                type="button"
                onClick={onOpenOnlinePreview}
                className="inline-flex min-h-11 min-w-11 items-center justify-center border border-ink bg-ink px-3.5 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring"
              >
                在线预览
              </button>
            )}
            <button
              type="button"
              onClick={onClose}
              aria-label="关闭封面预览"
              className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center border border-line bg-paper-raised px-3 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring"
            >
              关闭 ×
            </button>
          </div>
        </div>
        <div className="overflow-auto bg-[#E8E4DC] p-4 sm:p-6">
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img
            src={coverUrl}
            alt={`${title} 封面大图`}
            className="mx-auto max-h-[72vh] w-auto border border-ink/25 bg-paper-raised object-contain"
          />
        </div>
      </div>
    </div>
  );
}
