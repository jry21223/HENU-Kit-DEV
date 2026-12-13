"use client";

import { useEffect, useState } from "react";
import { formatBytes, formatFileBadge } from "@/lib/library/material-format";

export interface MaterialCoverProps {
  title: string;
  typeName: string;
  subject: string;
  fileFormat?: string;
  fileSize?: number;
  pageCount?: number;
  coverUrl?: string;
  toc?: string[];
  onOpenPreview?: () => void;
}

/**
 * 资料封面预览块：
 * - 有可用 coverUrl 时渲染真实封面图，支持加载态与点击放大预览；
 * - 无封面或图片加载失败时，回退为带格式/大小/目录摘要的纸张文档占位封面，
 *   保留网格底纹但避免纯文字重复与破损。
 */
export function MaterialCover({
  title,
  typeName,
  subject,
  fileFormat,
  fileSize,
  pageCount,
  coverUrl,
  toc = [],
  onOpenPreview,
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

  if (hasRealCover && coverUrl) {
    return (
      <div
        data-enter
        data-library-cover="image"
        className="group relative aspect-[3/4] w-full shrink-0 overflow-hidden border border-ink bg-paper md:w-64"
      >
        {!isLoaded && (
          <div
            aria-hidden
            className="bg-blueprint absolute inset-0 flex items-center justify-center"
          >
            <span className="border border-ink/20 bg-paper/90 px-2.5 py-1 font-mono text-xs text-ink/60">
              封面加载中…
            </span>
          </div>
        )}
        <button
          type="button"
          onClick={onOpenPreview}
          disabled={!onOpenPreview}
          aria-label={`放大预览 ${title} 封面`}
          className="relative block h-full w-full cursor-zoom-in text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-default"
        >
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img
            src={coverUrl}
            alt={`${title} 封面预览`}
            loading="eager"
            decoding="async"
            onLoad={() => setImgStatus({ url: coverUrl, status: "loaded" })}
            onError={() => setImgStatus({ url: coverUrl, status: "error" })}
            className="h-full w-full object-cover object-top transition-transform duration-300 group-hover:scale-[1.02]"
          />
          <div className="pointer-events-none absolute inset-x-0 top-0 flex items-center justify-between p-2.5">
            <span className="border border-ink bg-ink px-1.5 py-0.5 font-mono text-xs font-medium tracking-wider text-paper">
              {formatBadge || typeName}
            </span>
            {pageCount !== undefined && pageCount > 0 && (
              <span className="border border-ink/30 bg-paper/95 px-1.5 py-0.5 font-mono text-xs text-ink">
                {pageCount} 页
              </span>
            )}
          </div>
          {onOpenPreview && (
            <div className="pointer-events-none absolute inset-x-0 bottom-0 flex items-center justify-between border-t border-ink/15 bg-paper/92 px-3 py-2 font-mono text-xs text-ink/75 backdrop-blur-xs">
              <span className="truncate">{typeName} · {subject}</span>
              <span className="shrink-0 text-ink group-hover:text-accent-text">放大 ↗</span>
            </div>
          )}
        </button>
      </div>
    );
  }

  const tocPreview = toc.slice(0, 4);

  return (
    <div
      data-enter
      data-library-cover="placeholder"
      className="bg-blueprint relative aspect-[3/4] w-full shrink-0 border border-ink p-3.5 md:w-64"
    >
      <div className="flex h-full flex-col justify-between border border-ink/25 bg-paper p-4">
        {/* 顶部格式与大小标识 */}
        <div className="flex items-center justify-between gap-2 border-b border-line pb-2.5">
          <span className="bg-ink px-1.5 py-0.5 font-mono text-xs font-medium tracking-wider text-paper">
            {formatBadge || typeName}
          </span>
          <span className="truncate font-mono text-xs text-ink/60">
            {[pageCount && pageCount > 0 ? `${pageCount} 页` : "", sizeLabel]
              .filter(Boolean)
              .join(" · ") || "电子原件"}
          </span>
        </div>

        {/* 中部：有目录时展示微型目录摘要，无目录时展示文档轮廓与兜底提示 */}
        {tocPreview.length > 0 ? (
          <div className="my-auto py-3">
            <p className="font-mono text-xs tracking-[0.2em] text-ink/45">
              CONTENTS
            </p>
            <ul className="mt-2 space-y-1.5">
              {tocPreview.map((item, idx) => (
                <li
                  key={idx}
                  className="flex items-baseline gap-2 truncate font-mono text-xs text-ink/70"
                >
                  <span className="shrink-0 text-ink/40">
                    {String(idx + 1).padStart(2, "0")}
                  </span>
                  <span className="truncate">{item}</span>
                </li>
              ))}
            </ul>
          </div>
        ) : (
          <div className="my-auto flex flex-col items-center justify-center py-4 text-center">
            <div aria-hidden className="w-full space-y-2 px-3">
              <div className="h-1.5 w-2/3 bg-ink/12" />
              <div className="h-1.5 w-full bg-ink/8" />
              <div className="h-1.5 w-5/6 bg-ink/8" />
              <div className="h-1.5 w-3/4 bg-ink/8" />
            </div>
            <p className="mt-4 font-display text-2xl font-bold tracking-widest text-ink/20">
              {formatBadge || "DOC"}
            </p>
            <p className="mt-1 font-mono text-xs text-ink/55">
              暂无封面预览
            </p>
          </div>
        )}

        {/* 底部类型与科目 */}
        <div className="border-t border-line pt-2.5 font-mono text-xs text-ink/70">
          <p className="truncate font-medium text-ink">{typeName}</p>
          <p className="mt-0.5 truncate text-xs text-ink/60">{subject}</p>
        </div>
      </div>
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
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  coverUrl: string;
  formatLabel: string;
  sizeLabel: string;
  pageCount?: number;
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
        <div className="flex items-center justify-between gap-4 border-b border-line px-4 py-3">
          <div className="min-w-0">
            <p className="truncate font-display text-sm font-bold text-ink">
              {title}
            </p>
            <p className="mt-0.5 font-mono text-xs text-ink/60">
              {[formatLabel, sizeLabel, pageCount && pageCount > 0 ? `共 ${pageCount} 页` : ""]
                .filter(Boolean)
                .join(" · ")}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭封面预览"
            className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center border border-ink/25 px-3 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper"
          >
            关闭 ×
          </button>
        </div>
        <div className="overflow-auto bg-blueprint p-4 sm:p-6">
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img
            src={coverUrl}
            alt={`${title} 封面大图`}
            className="mx-auto max-h-[70vh] w-auto border border-ink/20 bg-paper object-contain shadow-sm"
          />
        </div>
      </div>
    </div>
  );
}
