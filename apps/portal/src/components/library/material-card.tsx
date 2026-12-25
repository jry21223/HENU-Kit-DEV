"use client";

import Link from "next/link";
import type { Material } from "@/lib/library/mock";
import { MATERIAL_TYPES } from "@/lib/library/material-types";
import { readableMaterialTitle } from "@/lib/library/material-title";
import {
  formatBytes,
  formatCollectionSource,
  formatFileBadge,
  isPdfFormat,
} from "@/lib/library/material-format";
import { MaterialCoverThumb } from "@/components/library/material-cover";

/**
 * 资料卡：桌面端统一上方封面预览区（真图或同套学术排版缩略书封）+ 底部紧凑标题与单行元信息；
 * 移动端采用左图右文紧凑横排，兼顾首屏密度与视觉一致。
 */
export default function MaterialCard({
  material,
  onPreview,
}: {
  material: Material;
  onPreview?: (material: Material) => void;
}) {
  const t = MATERIAL_TYPES[material.type];
  const title = readableMaterialTitle(material);
  const formatBadge = formatFileBadge(material.fileFormat);
  const sizeLabel = formatBytes(material.fileSize);
  const sourceLabel = formatCollectionSource(material.author);

  const metaItems = [formatBadge, sizeLabel, sourceLabel].filter(Boolean);
  const visibleTags = (material.tags ?? []).slice(0, 3);
  const canPreview =
    Boolean(onPreview) && material.price === 0 && material.downloadAvailable;
  const pdf = isPdfFormat(material.fileFormat);

  return (
    <article className="group flex min-w-0 flex-row overflow-hidden border border-ink/20 bg-paper-raised transition-colors hover:border-ink md:flex-col">
      <Link
        href={`/library/item/${material.id}`}
        className="flex min-w-0 flex-1 flex-row focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring md:flex-col"
      >
        <MaterialCoverThumb
          title={title}
          materialType={material.type}
          fileFormat={material.fileFormat}
          coverUrl={material.coverUrl}
          className="w-16 shrink-0 border-r border-line sm:w-20 md:h-36 md:w-full md:border-b md:border-r-0"
        />

        <div className="flex min-w-0 flex-1 flex-col justify-between gap-2 p-2.5 sm:p-3 md:gap-2.5 md:p-4">
          <div className="min-w-0">
            <p className="flex min-w-0 items-center gap-1.5 font-mono text-xs text-ink/60">
              <span className="shrink-0">{t.name}</span>
              <span aria-hidden>·</span>
              <span className="truncate">{material.subject}</span>
            </p>
            <h2 className="mt-1 line-clamp-2 break-words font-display text-base font-bold leading-snug transition-colors group-hover:text-accent-text">
              {title}
            </h2>
            {visibleTags.length > 0 && (
              <div
                data-card-tags
                className="mt-2 flex flex-wrap items-center gap-1.5 overflow-hidden"
              >
                {visibleTags.map((tag, idx) => (
                  <span
                    key={tag}
                    className={`max-w-full truncate border border-line bg-paper px-1.5 py-0.5 font-mono text-xs text-ink/70 ${idx === 2 ? "hidden md:inline-block" : "inline-block"}`}
                  >
                    {tag}
                  </span>
                ))}
              </div>
            )}
          </div>

          <div className="flex items-center justify-between gap-2 border-t border-line pt-2 font-mono text-xs text-ink/60">
            <span className="truncate">{metaItems.join(" · ")}</span>
            <span className="shrink-0 tabular-nums">
              {material.rating !== undefined ? `★ ${material.rating.toFixed(1)} · ` : ""}
              ↓ {material.downloads}
            </span>
          </div>
        </div>
      </Link>

      {canPreview && onPreview && (
        <div className="flex shrink-0 border-l border-line bg-paper md:border-l-0 md:border-t">
          <button
            type="button"
            onClick={() => onPreview(material)}
            aria-label={pdf ? `在线预览 ${title}` : `查看封面与简介 ${title}`}
            data-library-card-preview={material.id}
            className={`inline-flex min-h-11 min-w-14 w-full flex-col items-center justify-center gap-0.5 px-2.5 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring md:min-w-0 md:flex-row md:justify-between md:px-4 ${
              pdf ? "hover:bg-accent/5" : "hover:bg-ink/5"
            }`}
          >
            {/* 桌面端：左沉静元信息 + 右单一干脆 CTA */}
            <span className="hidden truncate text-ink/65 md:inline">
              {pdf
                ? "PDF · 可在线阅读"
                : `${formatBadge || "文件"} · 封面与说明`}
            </span>
            <span
              className={`hidden shrink-0 whitespace-nowrap font-medium md:inline ${
                pdf ? "text-accent-text" : "text-ink"
              }`}
            >
              {pdf ? "在线预览 ↗" : "封面与简介 ↗"}
            </span>

            {/* 移动端：右侧竖向极简操作区 */}
            <span
              className={`whitespace-nowrap font-medium md:hidden ${
                pdf ? "text-accent-text" : "text-ink/65"
              }`}
            >
              {pdf ? "预览" : "简介"}
            </span>
            <span
              aria-hidden
              className={`md:hidden ${pdf ? "text-accent-text" : "text-ink/65"}`}
            >
              ↗
            </span>
          </button>
        </div>
      )}
    </article>
  );
}
