"use client";

import { useEffect, useState } from "react";
import { EmptyBlock, ErrorBanner, LoadingBlock } from "@/components/data-state";
import FavoritesLoginPrompt from "@/components/practice/favorites-login-prompt";
import PracticeExportDialog from "@/components/practice/practice-export-dialog";
import TransitionLink from "@/components/practice/transition/transition-link";
import { usePageEnter } from "@/components/practice/transition/use-page-enter";
import WrongQuestionsPanel from "@/components/practice/wrong-questions-panel";
import { fetchFavoritesOverview } from "@/lib/api/client";
import type { FavoriteFolder, PracticeReviewSource } from "@/lib/api/types";
import { useFetchState } from "@/lib/api/use-fetch-state";
import { cn } from "@/lib/cn";
import { LEVEL_LABELS } from "@/lib/navigation/parent-route";

function FolderCard({ folder, index }: { folder: FavoriteFolder; index: number }) {
  const total = folder.available_count + folder.unavailable_count;
  return (
    <TransitionLink
      href={`/practice/favorites/${encodeURIComponent(folder.bank_id)}?name=${encodeURIComponent(folder.bank_name)}`}
      morph={{ kind: "list", id: folder.bank_id, title: folder.bank_name, sub: `${total} 题` }}
      className="group block border border-ink/25 bg-paper p-5 transition-colors hover:border-ink"
    >
      <div className="flex items-start justify-between">
        <span className="font-mono text-xs text-accent-text">
          F-{String(index + 1).padStart(2, "0")}
        </span>
        <span aria-hidden className="font-mono text-xs text-ink/40">+</span>
      </div>
      <h3 className="mt-3 font-display text-xl font-bold leading-snug group-hover:underline">
        {folder.bank_name}
      </h3>
      <p className="mt-2 font-mono text-xs text-ink/60">
        {folder.available_count} 题可练习
        {folder.unavailable_count > 0 && ` · ${folder.unavailable_count} 题暂不可用`}
      </p>
      <div className="mt-5 border-t border-line pt-3">
        <span className="font-mono text-xs text-ink/60">
          查看收藏 →
        </span>
      </div>
    </TransitionLink>
  );
}

export default function FavoritesOverview() {
  usePageEnter(null);
  const [activeView, setActiveView] = useState<PracticeReviewSource>("favorites");
  const { state, retry } = useFetchState<FavoriteFolder[]>(() => fetchFavoritesOverview(), []);

  useEffect(() => {
    const tab = new URLSearchParams(window.location.search).get("tab");
    if (tab !== "wrong") return;
    const timer = window.setTimeout(() => setActiveView("wrong"), 0);
    return () => window.clearTimeout(timer);
  }, []);

  const switchView = (next: PracticeReviewSource) => {
    setActiveView(next);
    const url = new URL(window.location.href);
    if (next === "wrong") {
      url.searchParams.set("tab", "wrong");
    } else {
      url.searchParams.delete("tab");
    }
    window.history.replaceState(null, "", url.pathname + url.search);
  };

  const totalAvailableFavorites =
    state.status === "ready"
      ? state.data.reduce((sum, folder) => sum + folder.available_count, 0)
      : 0;
  const favoriteBankOptions =
    state.status === "ready"
      ? state.data.map((folder) => ({
          bank_id: folder.bank_id,
          bank_name: folder.bank_name,
          count: folder.available_count,
        }))
      : [];

  return (
    <main className="mx-auto max-w-site px-5 py-12 md:px-8 md:py-16">
      <div data-block data-enter>
        <p className="font-mono text-xs tracking-[0.3em] text-ink/60">
          <span className="text-accent-text">FAV</span>
          <span className="mx-2">/</span>
          COLLECTION
        </p>
        <h1 className="mt-3 font-display text-5xl font-bold tracking-tight md:text-6xl">
          {LEVEL_LABELS.practiceFavorites}
        </h1>
        <p className="mt-4 max-w-2xl text-sm leading-7 text-ink/65">
          集中复习收藏题与错题本，支持按题库筛选并一键导出为印刷级 PDF 或 Word 文档。
        </p>

        {/* View switcher: Starred Questions / Wrong Questions */}
        <div
          className="mt-6 inline-flex border border-ink/30 bg-paper-raised"
          role="tablist"
          aria-label="复习集合切换"
        >
          <button
            type="button"
            role="tab"
            data-testid="practice-review-tab-favorites"
            aria-selected={activeView === "favorites"}
            onClick={() => switchView("favorites")}
            className={cn(
              "min-h-11 px-5 py-2.5 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring",
              activeView === "favorites"
                ? "bg-ink text-paper"
                : "text-ink/70 hover:bg-ink/5 hover:text-ink"
            )}
          >
            收藏题
          </button>
          <button
            type="button"
            role="tab"
            data-testid="practice-review-tab-wrong"
            aria-selected={activeView === "wrong"}
            onClick={() => switchView("wrong")}
            className={cn(
              "min-h-11 border-l border-ink/30 px-5 py-2.5 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring",
              activeView === "wrong"
                ? "bg-ink text-paper"
                : "text-ink/70 hover:bg-ink/5 hover:text-ink"
            )}
          >
            错题本
          </button>
        </div>
      </div>

      {activeView === "wrong" ? (
        <WrongQuestionsPanel />
      ) : (
        <>
          {state.status === "loading" && (
            <section data-testid="practice-favorites-loading" className="mt-8">
              <LoadingBlock label="正在读取收藏夹" />
            </section>
          )}

          {state.status === "anonymous" && (
            <section data-testid="practice-favorites-anonymous">
              <FavoritesLoginPrompt next="/practice/favorites" />
            </section>
          )}

          {state.status === "error" && (
            <section data-testid="practice-favorites-error" className="mt-8">
              <ErrorBanner
                message={state.message}
                requestId={state.requestId}
                onRetry={() => retry()}
              />
            </section>
          )}

          {state.status === "ready" && (
            <section data-testid="practice-favorites-overview" className="mt-8">
              <div className="mb-6 flex flex-wrap items-center justify-between gap-4 border border-ink/25 bg-paper-raised p-4">
                <div>
                  <p className="font-mono text-xs text-ink/60">
                    按题库分组的收藏题目
                  </p>
                  <p
                    data-testid="practice-favorites-export-summary"
                    className="mt-1 font-display text-lg font-bold text-ink"
                  >
                    共 {totalAvailableFavorites} 道收藏题可导出
                  </p>
                </div>
                <PracticeExportDialog
                  source="favorites"
                  bankOptions={favoriteBankOptions}
                  availableCount={totalAvailableFavorites}
                />
              </div>

              {state.data.length === 0 ? (
                <EmptyBlock
                  label="还没有收藏任何题目，刷题时点击「收藏」即可加入"
                  action={{ label: "去题库", href: "/practice" }}
                />
              ) : (
                <div data-enter className="grid gap-5 md:grid-cols-2">
                  {state.data.map((folder, index) => (
                    <FolderCard key={folder.bank_id} folder={folder} index={index} />
                  ))}
                </div>
              )}
            </section>
          )}
        </>
      )}
    </main>
  );
}
