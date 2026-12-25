"use client";

import { useMemo } from "react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import type { PublicLibraryLeaderboardData } from "@/lib/api/types";
import { cn } from "@/lib/cn";
import {
  buildUnifiedLibraryLeaderboard,
  type UnifiedContributorBadgeTone,
  type UnifiedLeaderboardItem,
} from "@/lib/library/leaderboard";

export interface LeaderboardDrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  leaderboard: PublicLibraryLeaderboardData | null;
  leaderboardState: "loading" | "ready" | "unavailable";
  onRetry: () => void;
  onStartSubmit: () => void;
}

const BADGE_STYLES: Record<UnifiedContributorBadgeTone, string> = {
  author: "border-accent-text/30 bg-accent-soft text-accent-text",
  both: "border-accent-text/30 bg-accent-soft text-accent-text",
  collector: "border-ink/20 bg-paper text-ink/75",
  submission: "border-ink/25 bg-paper text-ink/80",
  anonymous: "border-line bg-paper text-ink/70",
};

const PODIUM_STYLES: Record<
  number,
  { card: string; accent: string; rankText: string }
> = {
  1: {
    card: "border-ink/35 bg-paper-raised",
    accent: "bg-accent",
    rankText: "text-accent-text",
  },
  2: {
    card: "border-ink/25 bg-paper-raised",
    accent: "bg-ink/45",
    rankText: "text-ink",
  },
  3: {
    card: "border-line bg-paper-raised",
    accent: "bg-ink/20",
    rankText: "text-ink/75",
  },
};

function formatRankNumber(rank: number): string {
  return String(rank).padStart(2, "0");
}

function UnifiedHonorLeaderboard({
  items,
  emptyText,
}: {
  items: UnifiedLeaderboardItem[];
  emptyText: string;
}) {
  if (items.length === 0) {
    return (
      <p className="border-y border-line py-6 text-center font-mono text-xs text-ink/70">
        {emptyText}
      </p>
    );
  }

  const topThree = items.slice(0, 3);
  const rest = items.slice(3);
  const maxCount = Math.max(1, ...items.map((item) => item.count));

  return (
    <div className="space-y-3" data-library-unified-leaderboard>
      <ol
        aria-label="贡献榜前三名"
        className={cn(
          "grid gap-2.5",
          topThree.length === 1
            ? "grid-cols-1"
            : topThree.length === 2
              ? "grid-cols-1 sm:grid-cols-2"
              : "grid-cols-1 sm:grid-cols-3"
        )}
      >
        {topThree.map((item) => {
          const style = PODIUM_STYLES[item.rank] ?? PODIUM_STYLES[3];
          return (
            <li
              key={item.key}
              data-leaderboard-entry
              className={cn(
                "relative flex flex-col justify-between overflow-hidden border p-3.5",
                style.card
              )}
            >
              <span
                aria-hidden="true"
                className={cn("absolute inset-x-0 top-0 h-1", style.accent)}
              />
              <div>
                <div className="flex items-center justify-between gap-2">
                  <span
                    className={cn(
                      "font-mono text-sm font-bold tabular-nums",
                      style.rankText
                    )}
                  >
                    {formatRankNumber(item.rank)}
                  </span>
                  {item.badge ? (
                    <span
                      className={cn(
                        "shrink-0 border px-1.5 py-0.5 font-mono text-xs leading-none",
                        BADGE_STYLES[item.badge.tone]
                      )}
                    >
                      {item.badge.label}
                    </span>
                  ) : null}
                </div>
                <p
                  title={item.name}
                  className="mt-2 font-medium text-sm leading-snug text-ink break-words"
                >
                  {item.name}
                </p>
              </div>
              <div className="mt-3 flex items-baseline gap-1 border-t border-line pt-2">
                <span className="font-mono text-xl font-bold tabular-nums text-ink">
                  {item.count}
                </span>
                <span className="font-mono text-xs text-ink/70"> 份</span>
              </div>
            </li>
          );
        })}
      </ol>

      {rest.length > 0 ? (
        <ol
          aria-label="更多贡献同学"
          className="border-t border-ink/20"
          start={4}
        >
          {rest.map((item) => {
            const ratioPercent = Math.max(
              6,
              Math.min(100, Math.round((item.count / maxCount) * 100))
            );
            return (
              <li
                key={item.key}
                data-leaderboard-entry
                className="flex items-center justify-between gap-2.5 border-b border-line py-2.5 text-sm"
              >
                <div className="flex min-w-0 flex-1 items-center gap-2.5">
                  <span className="w-6 shrink-0 font-mono text-xs font-medium tabular-nums text-ink/65">
                    {formatRankNumber(item.rank)}
                  </span>
                  <span
                    title={item.name}
                    className="min-w-0 truncate font-medium text-ink"
                  >
                    {item.name}
                  </span>
                  {item.badge ? (
                    <span
                      className={cn(
                        "shrink-0 border px-1.5 py-0.5 font-mono text-xs leading-none",
                        BADGE_STYLES[item.badge.tone]
                      )}
                    >
                      {item.badge.label}
                    </span>
                  ) : null}
                </div>
                <div className="flex shrink-0 items-center gap-2.5">
                  <div
                    aria-hidden="true"
                    className="hidden h-1.5 w-20 overflow-hidden bg-ink/10 sm:block"
                  >
                    <div
                      className="h-full bg-ink/40"
                      style={{ width: `${ratioPercent}%` }}
                    />
                  </div>
                  <span className="w-14 text-right font-mono text-xs font-medium tabular-nums text-ink/80">
                    {item.count} 份
                  </span>
                </div>
              </li>
            );
          })}
        </ol>
      ) : null}
    </div>
  );
}

export default function LeaderboardDrawer({
  open,
  onOpenChange,
  leaderboard,
  leaderboardState,
  onRetry,
  onStartSubmit,
}: LeaderboardDrawerProps) {
  const unified = useMemo(
    () => buildUnifiedLibraryLeaderboard(leaderboard),
    [leaderboard]
  );

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="w-[calc(100vw-2rem)] max-w-2xl max-h-[85dvh] flex flex-col overflow-hidden"
        bodyClassName="flex flex-col overflow-hidden p-0 sm:p-0"
      >
        <div className="shrink-0 border-b border-line px-4 pt-4 pb-3 sm:px-6 sm:pt-5 sm:pb-3.5">
          <DialogHeader className="pr-12">
            <p className="font-mono text-xs text-ink/70">
              <span className="tracking-[0.2em]">LEADERBOARD</span> / 资料贡献榜与规则
            </p>
            <DialogTitle className="mt-1">资料库贡献榜</DialogTitle>
            <DialogDescription className="mt-1 text-xs leading-5 sm:text-sm sm:leading-6">
              经审核并正式上架的公开资料统一计入贡献榜；按署名去重统计，不公开邮箱与学号。
            </DialogDescription>
          </DialogHeader>
        </div>

        {leaderboardState === "unavailable" ? (
          <div className="min-h-0 flex-1 overflow-y-auto px-4 py-4 sm:px-6">
            <div className="border border-line bg-ink/5 p-4 text-sm text-ink/75">
              <p>贡献榜暂时无法加载，请稍后重试；你仍可直接投递资料。</p>
              <div className="mt-3 flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={onRetry}
                  className="inline-flex min-h-11 items-center border border-ink px-4 font-mono text-xs text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-focus-ring"
                >
                  重新加载
                </button>
              </div>
            </div>
          </div>
        ) : leaderboardState === "loading" && !leaderboard ? (
          <div className="min-h-0 flex-1 overflow-y-auto px-4 py-6 sm:px-6">
            <p className="border-y border-line py-8 text-center font-mono text-xs text-ink/70">
              正在加载贡献榜数据…
            </p>
          </div>
        ) : (
          <div className="min-h-0 flex-1 space-y-4 overflow-y-auto overflow-x-hidden overscroll-contain px-4 py-4 sm:px-6">
            <section>
              {unified.items.length > 0 ? (
                <div className="mb-3 flex flex-wrap items-center justify-between gap-2 border-b border-line pb-2.5 font-mono text-xs text-ink/70">
                  <span data-library-leaderboard-summary className="text-ink/80">
                    已署名贡献 · {unified.contributorCount} 位同学 ·{" "}
                    {unified.totalMaterials} 份资料
                  </span>
                </div>
              ) : null}
              <UnifiedHonorLeaderboard
                items={unified.items}
                emptyText="贡献榜尚无记录，期待你的第一份贡献。"
              />
            </section>
            <div className="border-t border-line pt-3 text-xs leading-6 text-ink/70">
              <p className="font-mono font-medium text-ink">计分与隐私规则</p>
              <ul className="mt-1.5 list-disc space-y-1 pl-4">
                <li>
                  每份经审核并正式上架的公开资料计 1 份，同一资料按署名去重不重复计数；同分按更早达到该份数的上架时间排序。
                </li>
                <li>若资料因版权、隐私或勘误原因下架回滚，对应计数同步扣减。</li>
                <li>
                  同一同学在线投稿若既有实名记录又有匿名记录，在线投稿将统一展示为「匿名同学 #xxxx」，避免匿名记录与实名署名被关联。
                </li>
              </ul>
            </div>
          </div>
        )}

        <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t border-line bg-paper px-4 py-3 sm:px-6 sm:py-3.5">
          <span className="hidden font-mono text-xs text-ink/70 sm:inline">
            欢迎投递真题、笔记与讲义，审核上架即署名致谢
          </span>
          <button
            type="button"
            onClick={onStartSubmit}
            className="ml-auto inline-flex min-h-11 shrink-0 items-center whitespace-nowrap border border-ink bg-ink px-4 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
          >
            我要投稿 +
          </button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
