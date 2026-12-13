"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import type { Material } from "@/lib/library/mock";
import { MATERIAL_TYPES } from "@/lib/library/material-types";
import { readableMaterialTitle } from "@/lib/library/material-title";
import {
  formatBytes,
  formatCollectionSource,
  formatFileBadge,
  formatFileDetail,
} from "@/lib/library/material-format";
import { relatedMaterials } from "@/lib/library/related-materials";
import { getMaterials, loadLibraryMaterials } from "@/lib/library/gateway";
import MaterialCard from "@/components/library/material-card";
import { MaterialCover, MaterialCoverModal } from "@/components/library/material-cover";
import Collapse from "@/components/ui/collapse";
import { useReveal } from "@/components/account/use-reveal";
import { LibraryLoading, LibraryNotFound, LibraryUnavailable } from "@/components/library/material-states";
import { useMaterialDetail } from "@/lib/library/use-material-detail";
import { hasNonEmptyAttribution } from "@/lib/library/submissions";
import MaterialDownloadButton from "@/components/library/material-download-button";
import { useDocumentTitle } from "@/components/use-document-title";

export default function ItemDetail({ id }: { id: string }) {
  const state = useMaterialDetail(id);
  useReveal();
  const [tocOpen, setTocOpen] = useState(false);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [catalog, setCatalog] = useState<Material[]>(getMaterials);
  useDocumentTitle(state.loadState === "ready" ? readableMaterialTitle(state.material) : null, "library");

  useEffect(() => {
    let active = true;
    // “相关资料”要用全量目录：进入详情时才读，列表页已读过就直接复用共享缓存（#546）。
    // 读取失败只是不展示相关资料，详情本身照常。
    loadLibraryMaterials().then(
      (materials) => {
        if (active) setCatalog(materials);
      },
      () => {}
    );
    return () => {
      active = false;
    };
  }, []);

  if (state.loadState !== "ready") {
    if (state.loadState === "loading") return <LibraryLoading />;
    if (state.loadState === "not-found") return <LibraryNotFound />;
    return <LibraryUnavailable message={state.error} requestId={state.requestId} onRetry={state.retry} />;
  }
  const { material } = state;

  const t = MATERIAL_TYPES[material.type];
  const title = readableMaterialTitle(material);
  const free = material.price === 0;
  const related = relatedMaterials(catalog, material);
  const tocHead = material.toc.slice(0, 6);
  const tocRest = material.toc.slice(6);
  const formatDetail = formatFileDetail(material.fileFormat);
  const formatBadge = formatFileBadge(material.fileFormat);
  const sizeLabel = formatBytes(material.fileSize);
  const sourceLabel = formatCollectionSource(material.author);

  return (
    <main className="mx-auto max-w-site px-5 py-8 md:px-8 md:py-10">
      {/* 面包屑导航 */}
      <nav
        aria-label="面包屑"
        className="mb-6 flex min-w-0 items-center gap-2 font-mono text-xs text-ink/60"
      >
        <Link href="/library" className="shrink-0 transition-colors hover:text-ink">
          书库
        </Link>
        <span aria-hidden className="text-ink/35">/</span>
        <span className="shrink-0">{t.name}</span>
        <span aria-hidden className="text-ink/35">/</span>
        <span className="shrink-0">{material.subject}</span>
        <span aria-hidden className="text-ink/35">/</span>
        <span className="truncate text-ink">{title}</span>
      </nav>

      <div className="gap-8 md:flex md:items-start lg:gap-10">
        {/* 左侧：封面预览 / 优雅文档占位兜底 */}
        <MaterialCover
          title={title}
          typeName={t.name}
          subject={material.subject}
          fileFormat={material.fileFormat}
          fileSize={material.fileSize}
          pageCount={material.pageCount}
          coverUrl={material.coverUrl}
          toc={material.toc}
          onOpenPreview={material.coverUrl ? () => setPreviewOpen(true) : undefined}
        />

        {/* 右侧：结构化元信息 + 操作区 */}
        <div className="mt-6 min-w-0 flex-1 md:mt-0">
          <div data-enter className="flex flex-wrap items-center gap-2 font-mono text-xs text-ink/60">
            <span>{t.name}</span>
            <span aria-hidden>·</span>
            <span>{material.subject}</span>
            {formatBadge && (
              <>
                <span aria-hidden>·</span>
                <span className="border border-ink/25 bg-paper px-1.5 py-0.5 text-xs font-medium text-ink">
                  {formatBadge}
                </span>
              </>
            )}
          </div>

          <h1 data-enter className="mt-2.5 break-words font-display text-3xl font-bold tracking-tight md:text-4xl">
            {title}
          </h1>

          {/* 结构化元信息网格 */}
          <dl
            data-enter
            className="mt-5 grid grid-cols-2 gap-px border border-line bg-line sm:grid-cols-4"
          >
            <div className="bg-paper px-3.5 py-2.5">
              <dt className="font-mono text-xs text-ink/55">文件格式</dt>
              <dd className="mt-1 truncate font-mono text-xs font-medium text-ink">
                {formatDetail}
              </dd>
            </div>
            <div className="bg-paper px-3.5 py-2.5">
              <dt className="font-mono text-xs text-ink/55">文件大小</dt>
              <dd className="mt-1 truncate font-mono text-xs font-medium tabular-nums text-ink">
                {sizeLabel || "—"}
              </dd>
            </div>
            <div className="bg-paper px-3.5 py-2.5">
              <dt className="font-mono text-xs text-ink/55">所属科目</dt>
              <dd className="mt-1 truncate font-mono text-xs font-medium text-ink">
                {material.subject}
              </dd>
            </div>
            <div className="bg-paper px-3.5 py-2.5">
              <dt className="font-mono text-xs text-ink/55">来源与热度</dt>
              <dd className="mt-1 truncate font-mono text-xs font-medium tabular-nums text-ink">
                {sourceLabel} · ↓ {material.downloads}
              </dd>
            </div>
          </dl>

          {(material.rating !== undefined || material.favs !== undefined || material.updatedAt) && (
            <p data-enter className="mt-3 font-mono text-xs text-ink/60">
              {[
                material.rating !== undefined ? `★ ${material.rating.toFixed(1)}` : "",
                material.favs !== undefined ? `收藏 ${material.favs}` : "",
                material.updatedAt ? `更新于 ${material.updatedAt}` : "",
              ]
                .filter(Boolean)
                .join(" · ")}
            </p>
          )}

          {hasNonEmptyAttribution(material.attribution) && (
            <div
              data-enter
              data-library-attribution
              className="mt-4 max-w-xl border-l-2 border-ink/40 pl-3.5 font-mono text-xs leading-6 text-ink/75"
            >
              {material.attribution?.authors && material.attribution.authors.length > 0 ? (
                <p>原创署名：{material.attribution.authors.join("、")}</p>
              ) : null}
              {material.attribution?.collectors && material.attribution.collectors.length > 0 ? (
                <p>整理贡献：{material.attribution.collectors.join("、")}</p>
              ) : null}
            </div>
          )}

          {material.intro && (
            <div data-enter className="mt-5 max-w-2xl">
              <p className="font-mono text-xs text-ink/55">
                <span className="tracking-[0.2em]">SUMMARY</span> / 资料简介
              </p>
              <p className="mt-1.5 text-sm leading-7 text-ink/80">
                {material.intro}
              </p>
            </div>
          )}

          {/* 目录 */}
          {material.toc.length > 0 && (
            <div data-enter className="mt-6 max-w-2xl">
              <p className="font-mono text-xs text-ink/60">
                <span className="tracking-[0.25em]">CONTENTS</span> / 目录
              </p>
              <ul className="mt-2 border-t border-line">
                {tocHead.map((c, i) => (
                  <li key={i} className="flex gap-3 border-b border-line py-2 font-mono text-xs text-ink/70">
                    <span className="text-ink/60">{String(i + 1).padStart(2, "0")}</span>
                    {c}
                  </li>
                ))}
              </ul>
              {/* 第七节起按高度展开 / 收起，前六节不动。 */}
              {tocRest.length > 0 && (
                <Collapse open={tocOpen}>
                  <ul>
                    {tocRest.map((c, i) => (
                      <li key={i} className="flex gap-3 border-b border-line py-2 font-mono text-xs text-ink/70">
                        <span className="text-ink/60">{String(i + 7).padStart(2, "0")}</span>
                        {c}
                      </li>
                    ))}
                  </ul>
                </Collapse>
              )}
              {/* 文字按钮的点击区撑到 44 × 44：上下各多出 14px，外边距跟着让出，文字仍在原位（原先 mt-2）。 */}
              {material.toc.length > 6 && (
                <button
                  type="button"
                  onClick={() => setTocOpen((v) => !v)}
                  aria-expanded={tocOpen}
                  className="-mb-3.5 -mt-1.5 inline-flex min-h-11 min-w-11 items-center font-mono text-xs text-ink/60 hover:text-accent-text"
                >
                  {tocOpen ? "收起 −" : `展开全部 ${material.toc.length} 节 +`}
                </button>
              )}
            </div>
          )}

          {/* 操作条 */}
          <div data-enter className="mt-6 flex flex-wrap items-center gap-3">
            {free ? (
              !material.downloadAvailable ? (
                <p className="border border-ink/30 px-6 py-3 font-mono text-sm text-ink/60">
                  下载即将开放
                </p>
              ) : null
            ) : (
              <p
                data-library-purchase-state="unavailable"
                className="border border-ink/30 px-6 py-3 font-mono text-sm text-ink/60"
              >
                积分兑换暂未开放
              </p>
            )}
            {free && material.downloadAvailable && (
              <MaterialDownloadButton
                materialId={material.id}
                label={`下载资料 ↓${sizeLabel ? `（${sizeLabel}）` : ""}`}
                className="border border-ink bg-ink px-7 py-3 font-mono text-sm text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink disabled:cursor-wait disabled:opacity-60"
              />
            )}
            {material.coverUrl && (
              <button
                type="button"
                onClick={() => setPreviewOpen(true)}
                className="border border-ink bg-paper px-5 py-3 font-mono text-sm text-ink transition-colors hover:border-accent hover:text-accent-text"
              >
                预览封面
              </button>
            )}
          </div>
        </div>
      </div>

      {/* 相关推荐 */}
      {related.length > 0 && (
        <section data-enter className="mt-10 border-t border-line pt-8">
          <p className="font-mono text-xs text-ink/60">
            <span className="tracking-[0.25em]">MORE</span> / 同科目或同类型的资料
          </p>
          <div className="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {related.map((m: Material) => (
              <MaterialCard key={m.id} material={m} />
            ))}
          </div>
        </section>
      )}

      {material.coverUrl && (
        <MaterialCoverModal
          open={previewOpen}
          onClose={() => setPreviewOpen(false)}
          title={title}
          coverUrl={material.coverUrl}
          formatLabel={formatDetail}
          sizeLabel={sizeLabel}
          pageCount={material.pageCount}
        />
      )}
    </main>
  );
}
