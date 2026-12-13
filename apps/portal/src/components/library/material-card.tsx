"use client";

import Link from "next/link";
import { useState } from "react";
import type { Material } from "@/lib/library/mock";
import { MATERIAL_TYPES } from "@/lib/library/material-types";
import { readableMaterialTitle } from "@/lib/library/material-title";
import { formatBytes, formatCollectionSource, formatFileBadge } from "@/lib/library/material-format";

/**
 * 资料卡：有封面图时展示顶部缩略封面；无封面时使用干净的纯白纸面卡片 + 格式徽标 + 一行元信息，
 * 避免网格线压在标题文字下方影响可读性。
 */
export default function MaterialCard({ material }: { material: Material }) {
  const t = MATERIAL_TYPES[material.type];
  const [thumbFailed, setThumbFailed] = useState(false);
  const formatBadge = formatFileBadge(material.fileFormat);
  const sizeLabel = formatBytes(material.fileSize);
  const sourceLabel = formatCollectionSource(material.author);
  const showThumb = Boolean(material.coverUrl) && !thumbFailed;

  const metaItems = [
    formatBadge,
    sizeLabel,
    sourceLabel,
  ].filter(Boolean);

  return (
    <Link
      href={`/library/item/${material.id}`}
      className="group flex min-w-0 flex-col justify-between border border-ink/20 bg-paper transition-colors hover:border-ink focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring"
    >
      {showThumb && material.coverUrl ? (
        <div className="relative h-28 w-full overflow-hidden border-b border-line bg-paper">
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img
            src={material.coverUrl}
            alt={`${readableMaterialTitle(material)} 封面`}
            loading="lazy"
            decoding="async"
            onError={() => setThumbFailed(true)}
            className="h-full w-full object-cover object-top transition-transform duration-300 group-hover:scale-[1.02]"
          />
          {formatBadge && (
            <span className="absolute left-2.5 top-2 border border-ink bg-ink px-1.5 py-0.5 font-mono text-xs font-medium tracking-wider text-paper">
              {formatBadge}
            </span>
          )}
        </div>
      ) : null}

      <div className="flex flex-1 flex-col justify-between gap-3 p-4">
        <div>
          <div className="flex min-w-0 items-center gap-2 font-mono text-xs text-ink/60">
            <span className="shrink-0 border border-ink/20 bg-paper px-1.5 py-0.5 text-xs font-medium text-ink">
              {t.name}
            </span>
            <span className="truncate">{material.subject}</span>
          </div>
          <h2 className="mt-2.5 line-clamp-2 break-words font-display text-base font-bold leading-snug transition-colors group-hover:text-accent-text md:text-lg">
            {readableMaterialTitle(material)}
          </h2>
        </div>

        <div className="flex items-center justify-between gap-2 border-t border-line pt-2.5 font-mono text-xs text-ink/60">
          <span className="truncate">{metaItems.join(" · ")}</span>
          <span className="shrink-0 tabular-nums">
            {material.rating !== undefined ? `★ ${material.rating.toFixed(1)} · ` : ""}
            ↓ {material.downloads}
          </span>
        </div>
      </div>
    </Link>
  );
}
