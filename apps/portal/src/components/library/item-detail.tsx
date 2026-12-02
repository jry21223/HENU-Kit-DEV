"use client";

import { useEffect, useState } from "react";
import type { Material } from "@/lib/library/mock";
import { MATERIAL_TYPES } from "@/lib/library/material-types";
import { readableMaterialTitle } from "@/lib/library/material-title";
import { relatedMaterials } from "@/lib/library/related-materials";
import { getMaterials, loadLibraryMaterials } from "@/lib/library/gateway";
import MaterialCard from "@/components/library/material-card";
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

  return (
    <main className="mx-auto max-w-site px-5 py-10 md:px-8">
      <div className="gap-10 md:flex">
        {/* 封面只标类型与科目；标题只在右侧以易读标题 H1 出现；入库时的原始标题不对用户展示。 */}
        <div data-enter className="bg-blueprint relative flex h-72 w-full shrink-0 flex-col justify-between border border-ink p-5 md:w-64">
          <div className="mt-auto">
            <p className="font-display text-2xl font-bold leading-snug">{t.name}</p>
            <p className="mt-2 break-words font-mono text-xs text-ink/60">{material.subject}</p>
          </div>
        </div>

        {/* 元信息 + 操作 */}
        <div className="mt-8 min-w-0 flex-1 md:mt-0">
          <p data-enter className="font-mono text-xs text-ink/60">
            {t.name} · {material.subject}
          </p>
          <h1 data-enter className="mt-3 break-words font-display text-3xl font-bold tracking-tight md:text-4xl">
            {title}
          </h1>
          <p data-enter className="mt-3 font-mono text-xs text-ink/60">
            {material.author}
            {material.rating !== undefined ? ` · ★ ${material.rating.toFixed(1)}` : ""}
            {` · ↓ ${material.downloads}`}
            {material.favs !== undefined ? ` · 收藏 ${material.favs}` : ""}
          </p>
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
            <p data-enter className="mt-5 max-w-xl text-sm leading-7 text-ink/75">
              {material.intro}
            </p>
          )}

          {/* 目录 */}
          {material.toc.length > 0 && (
            <div data-enter className="mt-6 max-w-xl">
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
          <div data-enter className="mt-8 flex flex-wrap items-center gap-3">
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
                label={`下载资料 ↓${material.fileSize ? `（${formatBytes(material.fileSize)}）` : ""}`}
                className="border border-ink bg-ink px-7 py-3 font-mono text-sm text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink disabled:cursor-wait disabled:opacity-60"
              />
            )}
          </div>
        </div>
      </div>

      {/* 相关推荐 */}
      {related.length > 0 && (
        <section data-enter className="mt-14">
          <p className="font-mono text-xs text-ink/60">
            <span className="tracking-[0.25em]">MORE</span> / 同科目或同类型的资料
          </p>
          <div className="mt-5 grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
            {related.map((m: Material) => (
              <MaterialCard key={m.id} material={m} />
            ))}
          </div>
        </section>
      )}
    </main>
  );
}

function formatBytes(bytes: number): string {
  if (bytes >= 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${bytes} B`;
}
