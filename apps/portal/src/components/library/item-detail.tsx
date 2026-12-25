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
  isPdfFormat,
} from "@/lib/library/material-format";
import { relatedMaterials } from "@/lib/library/related-materials";
import { getMaterials, loadLibraryMaterials } from "@/lib/library/gateway";
import MaterialCard from "@/components/library/material-card";
import { MaterialCover, MaterialCoverModal } from "@/components/library/material-cover";
import MaterialPreviewModal from "@/components/library/material-preview-modal";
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
  const [onlinePreviewMaterial, setOnlinePreviewMaterial] = useState<Material | null>(null);
  const [catalog, setCatalog] = useState<Material[]>(getMaterials);
  useDocumentTitle(state.loadState === "ready" ? readableMaterialTitle(state.material) : null, "library");

  useEffect(() => {
    if (state.loadState !== "ready") return;
    const params = new URLSearchParams(window.location.search);
    if (
      params.get("preview") === "1" &&
      state.material.price === 0 &&
      state.material.downloadAvailable
    ) {
      const timer = window.setTimeout(() => {
        setOnlinePreviewMaterial(state.material);
      }, 0);
      return () => window.clearTimeout(timer);
    }
  }, [state]);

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
  const isPdf = isPdfFormat(material.fileFormat);
  const canOnlinePreview = free && material.downloadAvailable && isPdf;
  const hasRichBody = Boolean(material.intro) || material.toc.length > 0;
  const rawRelated = relatedMaterials(catalog, material);
  const sameSubjectPool = !hasRichBody
    ? catalog
        .filter((item) => item.subject === material.subject && item.id !== material.id)
        .slice(0, 4)
    : [];
  const seriesIds = new Set(sameSubjectPool.map((item) => item.id));
  const dedupedRelated =
    seriesIds.size > 0
      ? relatedMaterials(
          catalog.filter((item) => !seriesIds.has(item.id)),
          material
        )
      : rawRelated;
  const showSeries = sameSubjectPool.length >= 2 && dedupedRelated.length > 0;
  const sameSubjectItems = showSeries ? sameSubjectPool : [];
  const related = showSeries ? dedupedRelated : rawRelated;
  const tocHead = material.toc.slice(0, 6);
  const tocRest = material.toc.slice(6);
  const formatDetail = formatFileDetail(material.fileFormat);
  const sizeLabel = formatBytes(material.fileSize);
  const sourceLabel = formatCollectionSource(material.author);

  const metaPills = [
    formatDetail,
    sizeLabel,
    material.pageCount && material.pageCount > 0 ? `共 ${material.pageCount} 页` : "",
    `${sourceLabel} · ↓ ${material.downloads}`,
    material.rating !== undefined ? `★ ${material.rating.toFixed(1)}` : "",
    material.favs !== undefined ? `收藏 ${material.favs}` : "",
    material.updatedAt ? `更新于 ${material.updatedAt}` : "",
  ].filter(Boolean);

  return (
    <main className="mx-auto max-w-site px-5 py-8 md:px-8 md:py-10">
      {/* 面包屑导航 */}
      <nav
        aria-label="面包屑"
        className="mb-6 flex min-w-0 items-center gap-2 font-mono text-xs text-ink/60"
      >
        <Link
          href="/library"
          className="-my-3 inline-flex min-h-11 min-w-11 shrink-0 items-center transition-colors hover:text-ink"
        >
          书库
        </Link>
        <span aria-hidden className="text-ink/35">/</span>
        <span className="shrink-0">{t.name}</span>
        <span aria-hidden className="text-ink/35">/</span>
        <span className="truncate text-ink">{material.subject}</span>
      </nav>

      <div className="gap-8 md:flex md:items-start lg:gap-12">
        {/* 左侧：真实封面预览 / 学术讲义装帧排版封面（PDF 点击直接进入多页在线预览） */}
        <MaterialCover
          title={title}
          typeName={t.name}
          materialType={material.type}
          subject={material.subject}
          fileFormat={material.fileFormat}
          fileSize={material.fileSize}
          pageCount={material.pageCount}
          coverUrl={material.coverUrl}
          toc={material.toc}
          onOpenPreview={
            canOnlinePreview
              ? () => setOnlinePreviewMaterial(material)
              : material.coverUrl
                ? () => setPreviewOpen(true)
                : undefined
          }
          previewAriaLabel={
            canOnlinePreview ? `在线预览 ${title}` : `查看 ${title} 封面`
          }
        />

        {/* 右侧：精炼信息层级 + 缺省态补实 + 主次操作区 */}
        <div className="mt-6 min-w-0 max-w-2xl flex-1 md:mt-0">
          <p data-enter className="font-mono text-xs text-ink/60">
            {t.name} · {material.subject}
          </p>

          <h1 data-enter className="mt-2 break-words font-display text-3xl font-bold tracking-tight md:text-4xl">
            {title}
          </h1>

          {/* 精炼元信息胶囊条 */}
          <div data-enter className="mt-4 flex flex-wrap items-center gap-2">
            {metaPills.map((item, idx) => (
              <span
                key={idx}
                className="border border-line bg-paper px-2.5 py-1 font-mono text-xs tabular-nums text-ink/75"
              >
                {item}
              </span>
            ))}
          </div>

          {material.tags && material.tags.length > 0 && (
            <div
              data-enter
              data-library-tags
              aria-label="知识点标签"
              className="mt-3 flex flex-wrap items-center gap-2"
            >
              {material.tags.map((tag) => (
                <Link
                  key={tag}
                  href={`/library?q=${encodeURIComponent(tag)}`}
                  className="inline-flex min-h-11 min-w-11 items-center justify-center border border-ink/25 bg-paper px-3 py-1.5 font-mono text-xs text-ink/75 transition-colors hover:border-ink hover:bg-accent-soft hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  {tag}
                </Link>
              ))}
            </div>
          )}

          {hasNonEmptyAttribution(material.attribution) && (
            <div
              data-enter
              data-library-attribution
              className="mt-4 border-l-2 border-ink/40 pl-3.5 font-mono text-xs leading-6 text-ink/75"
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
            <div data-enter className="mt-5">
              <p className="font-mono text-xs text-ink/60">
                <span className="tracking-[0.2em]">SUMMARY</span> / 资料简介
              </p>
              <p className="mt-1.5 text-sm leading-7 text-ink/80">
                {material.intro}
              </p>
            </div>
          )}

          {/* 目录 */}
          {material.toc.length > 0 && (
            <div data-enter className="mt-6">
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
                className="inline-flex min-h-11 items-center border border-ink bg-ink px-7 py-3 font-mono text-sm text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-wait disabled:opacity-60"
              />
            )}
            {canOnlinePreview && (
              <button
                type="button"
                onClick={() => setOnlinePreviewMaterial(material)}
                data-library-detail-preview
                className="inline-flex min-h-11 items-center gap-1.5 border border-ink bg-paper-raised px-6 py-3 font-mono text-sm font-medium text-ink transition-colors hover:bg-accent/5 hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                <span>在线预览</span>
                <span aria-hidden className="text-accent-text">
                  ↗
                </span>
              </button>
            )}
            {!canOnlinePreview && material.coverUrl && (
              <button
                type="button"
                onClick={() => setPreviewOpen(true)}
                className="inline-flex min-h-11 items-center border border-ink bg-paper-raised px-5 py-3 font-mono text-sm text-ink transition-colors hover:bg-ink/5 hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                查看封面
              </button>
            )}
          </div>

          {/* 真实缺省态补实：同科目快速目录 + 收录与格式说明，避免按钮下方大面积留白 */}
          {!hasRichBody && (
            <div data-enter className="mt-7 space-y-5 border-t border-line pt-5">
              {sameSubjectItems.length > 0 && (
                <div>
                  <p className="font-mono text-xs text-ink/60">
                    <span className="tracking-[0.2em]">SERIES</span> / {material.subject} · 同科资料快速切换
                  </p>
                  <ul className="mt-2.5 divide-y divide-line border border-line bg-paper">
                    {sameSubjectItems.map((item) => {
                      const itemType = MATERIAL_TYPES[item.type];
                      const itemFormat = formatFileBadge(item.fileFormat);
                      const itemSize = formatBytes(item.fileSize);
                      const itemMeta = [itemFormat, itemSize, `↓ ${item.downloads}`]
                        .filter(Boolean)
                        .join(" · ");
                      return (
                        <li key={item.id}>
                          <Link
                            href={`/library/item/${item.id}`}
                            className="group flex min-h-11 flex-col justify-center gap-1 px-3.5 py-2.5 transition-colors hover:bg-ink/[0.03] sm:flex-row sm:items-center sm:justify-between sm:gap-3"
                          >
                            <span className="flex min-w-0 items-center gap-2.5">
                              <span className="shrink-0 border border-line bg-paper px-1.5 py-0.5 font-mono text-xs text-ink/70">
                                {itemType.name}
                              </span>
                              <span className="line-clamp-1 text-sm font-medium text-ink group-hover:text-accent-text sm:truncate">
                                {readableMaterialTitle(item)}
                              </span>
                            </span>
                            <span className="shrink-0 font-mono text-xs tabular-nums text-ink/55">
                              {itemMeta} →
                            </span>
                          </Link>
                        </li>
                      );
                    })}
                  </ul>
                </div>
              )}

              <div className="border-l-2 border-ink/20 pl-3.5 font-mono text-xs leading-6 text-ink/65">
                <p>
                  {isPdfFormat(material.fileFormat)
                    ? `文件说明：支持在线多页预览（不计入下载次数），确认需要后再下载 ${formatDetail} 原件${sizeLabel ? `（${sizeLabel}）` : ""}。`
                    : `文件说明：当前为 ${formatDetail}${sizeLabel ? `（${sizeLabel}）` : ""}，暂仅支持 PDF 在线多页预览；可先查看封面与简介，再下载原件打开。`}
                </p>
              </div>
            </div>
          )}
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
              <MaterialCard
                key={m.id}
                material={m}
                onPreview={(target) => setOnlinePreviewMaterial(target)}
              />
            ))}
          </div>
        </section>
      )}

      {!canOnlinePreview && material.coverUrl && (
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

      <MaterialPreviewModal
        material={onlinePreviewMaterial}
        onClose={() => setOnlinePreviewMaterial(null)}
        showDetailLink={Boolean(onlinePreviewMaterial && onlinePreviewMaterial.id !== material.id)}
      />
    </main>
  );
}
