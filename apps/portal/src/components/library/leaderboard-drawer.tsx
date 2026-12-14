"use client";

import { useMemo, useState } from "react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type {
  PublicLibraryHistoricalAcknowledgement,
  PublicLibraryLeaderboardData,
  PublicLibraryLeaderboardEntry,
} from "@/lib/api/types";
import { cn } from "@/lib/cn";
import { formatTimestamp } from "@/lib/format-date";

export interface LeaderboardDrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  leaderboard: PublicLibraryLeaderboardData | null;
  leaderboardState: "loading" | "ready" | "unavailable";
  onRetry: () => void;
  onStartSubmit: () => void;
}

type BadgeTone = "author" | "collector" | "anonymous";

interface HonorItem {
  key: string;
  rank: number;
  name: string;
  count: number;
  badge?: {
    label: string;
    tone: BadgeTone;
  };
}

const BADGE_STYLES: Record<BadgeTone, string> = {
  author: "border-[#2f5d46]/25 bg-[#f3f7f3] text-[#234836]",
  collector: "border-[#2c4a6e]/25 bg-[#f2f5f8] text-[#233d5c]",
  anonymous: "border-line bg-paper text-ink/70",
};

const PODIUM_STYLES: Record<
  number,
  { card: string; accent: string; rankText: string }
> = {
  1: {
    card: "border-[#8b5e34]/35 bg-[#faf6ee]",
    accent: "bg-[#8b5e34]/25",
    rankText: "text-[#6b4423]",
  },
  2: {
    card: "border-[#4f5459]/30 bg-[#f4f5f6]",
    accent: "bg-[#4f5459]/20",
    rankText: "text-[#3b3f44]",
  },
  3: {
    card: "border-[#7c4d3a]/30 bg-[#f8f3ee]",
    accent: "bg-[#7c4d3a]/20",
    rankText: "text-[#5c3626]",
  },
};

function formatRankNumber(rank: number): string {
  return String(rank).padStart(2, "0");
}

function mapRankingEntries(entries: PublicLibraryLeaderboardEntry[]): HonorItem[] {
  return entries.slice(0, 10).map((entry) => ({
    key: `${entry.rank}-${entry.display_name}`,
    rank: entry.rank,
    name: entry.display_name,
    count: entry.count,
    badge: entry.is_anonymous
      ? { label: "匿名保护", tone: "anonymous" }
      : undefined,
  }));
}

function mapHistoricalAcks(
  acks: PublicLibraryHistoricalAcknowledgement[]
): HonorItem[] {
  return [...acks]
    .sort((a, b) => b.count - a.count)
    .map((ack, index) => ({
      key: `${ack.role}-${ack.name}-${index}`,
      rank: index + 1,
      name: ack.name,
      count: ack.count,
      badge: {
        label: ack.role === "author" ? "原创" : "整理",
        tone: ack.role === "author" ? "author" : "collector",
      },
    }));
}

function HonorLeaderboard({
  items,
  emptyText,
}: {
  items: HonorItem[];
  emptyText: string;
}) {
  if (items.length === 0) {
    return (
      <p className="border-y border-line py-5 text-center font-mono text-xs text-ink/70">
        {emptyText}
      </p>
    );
  }

  const topThree = items.slice(0, 3);
  const rest = items.slice(3);
  const maxCount = Math.max(1, ...items.map((item) => item.count));

  return (
    <div className="space-y-3">
      <ol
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
              <div className="mt-3 flex items-baseline gap-1 border-t border-ink/10 pt-2">
                <span className="font-mono text-xl font-bold tabular-nums text-ink">
                  {item.count}
                </span>
                <span className="font-mono text-xs text-ink/70">{" "}份</span>
              </div>
            </li>
          );
        })}
      </ol>

      {rest.length > 0 ? (
        <ol className="border-t border-ink/20" start={4}>
          {rest.map((item) => {
            const ratioPercent = Math.max(
              6,
              Math.min(100, Math.round((item.count / maxCount) * 100))
            );
            return (
              <li
                key={item.key}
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
                    className="hidden h-1.5 w-20 overflow-hidden bg-ink/8 sm:block"
                  >
                    <div
                      className="h-full bg-[#8b5e34]/45"
                      style={{ width: `${ratioPercent}%` }}
                    />
                  </div>
                  <span className="w-12 text-right font-mono text-xs font-medium tabular-nums text-ink/80">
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
  const season = leaderboard?.season ?? null;
  const seasonRankings = useMemo(
    () => leaderboard?.season_rankings ?? [],
    [leaderboard?.season_rankings]
  );
  const allTimeRankings = useMemo(
    () => leaderboard?.all_time_rankings ?? [],
    [leaderboard?.all_time_rankings]
  );
  const historicalAcks = useMemo(
    () => leaderboard?.historical_acknowledgements ?? [],
    [leaderboard?.historical_acknowledgements]
  );
  const myRank = leaderboard?.my_rank ?? null;

  const preferredTab =
    season !== null || seasonRankings.length > 0
      ? "season"
      : allTimeRankings.length > 0 || historicalAcks.length > 0
        ? "all-time"
        : "season";

  const [selectedTab, setSelectedTab] = useState<string | null>(null);
  const activeTab = selectedTab ?? preferredTab;

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) {
      setSelectedTab(null);
    }
    onOpenChange(nextOpen);
  };

  const seasonItems = useMemo(
    () => mapRankingEntries(seasonRankings),
    [seasonRankings]
  );
  const allTimeItems = useMemo(
    () => mapRankingEntries(allTimeRankings),
    [allTimeRankings]
  );
  const historicalItems = useMemo(
    () => mapHistoricalAcks(historicalAcks),
    [historicalAcks]
  );

  const historicalSummary = useMemo(() => {
    const totalDocs = historicalAcks.reduce((sum, ack) => sum + ack.count, 0);
    return {
      contributors: historicalAcks.length,
      totalDocs,
    };
  }, [historicalAcks]);

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent
        className="w-[calc(100vw-2rem)] max-w-2xl max-h-[85dvh] flex flex-col overflow-hidden"
        bodyClassName="flex flex-col overflow-hidden p-0 sm:p-0"
      >
        <div className="shrink-0 border-b border-line px-4 pt-4 pb-3 sm:px-6 sm:pt-5 sm:pb-3.5">
          <DialogHeader className="pr-12">
            <p className="font-mono text-xs text-ink/70">
              <span className="tracking-[0.2em]">LEADERBOARD</span> / 资料贡献榜与规则
            </p>
            <DialogTitle className="mt-1">
              {season ? season.name : "资料库贡献榜"}
            </DialogTitle>
            <DialogDescription className="mt-1 text-xs leading-5 sm:text-sm sm:leading-6">
              经审核并正式上架的公开资料计入贡献统计；仅展示公开署名或匿名代号，不公开邮箱与学号。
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
          <Tabs
            value={activeTab}
            onValueChange={setSelectedTab}
            className="flex min-h-0 flex-1 flex-col overflow-hidden"
          >
            <TabsList className="w-full shrink-0 px-4 pt-1 sm:px-6">
              <TabsTrigger value="season">本期赛季榜</TabsTrigger>
              <TabsTrigger value="all-time">总榜与历史致谢</TabsTrigger>
            </TabsList>

            <TabsContent
              value="season"
              className="mt-0 min-h-0 flex-1 space-y-4 overflow-y-auto overflow-x-hidden overscroll-contain px-4 py-4 sm:px-6"
            >
              {season ? (
                <div className="border border-line bg-ink/5 p-3.5 text-xs leading-6 text-ink/75">
                  <p className="font-mono text-ink">
                    赛季周期：{formatTimestamp(season.starts_at)} —{" "}
                    {formatTimestamp(season.ends_at)}
                  </p>
                  {season.prize_summary ? (
                    <p className="mt-1">
                      <strong className="font-medium text-ink">前三激励：</strong>
                      {season.prize_summary}
                    </p>
                  ) : null}
                  {season.claim_guidance ? (
                    <p className="mt-1">
                      <strong className="font-medium text-ink">领奖方式：</strong>
                      {season.claim_guidance}
                    </p>
                  ) : null}
                </div>
              ) : (
                <div className="border border-line bg-ink/5 p-3.5 text-xs leading-6 text-ink/70">
                  当前暂无进行中的限定赛季。现在投稿通过并上架的资料仍会计入长期总榜。
                </div>
              )}

              {myRank ? (
                <div
                  data-library-my-rank
                  className="flex flex-wrap items-center justify-between gap-2 border border-ink bg-accent/5 px-3.5 py-2.5 text-xs"
                >
                  <span className="font-mono font-medium text-accent-text">
                    我的本期排名：#{myRank.rank} · {myRank.display_name}
                  </span>
                  <span className="font-mono text-ink/75">
                    已计入 {myRank.count} 份
                  </span>
                </div>
              ) : null}

              <div>
                <h3 className="mb-2.5 font-mono text-xs text-ink/70">
                  本期前十名
                </h3>
                <HonorLeaderboard
                  items={seasonItems}
                  emptyText={
                    season
                      ? "本期赛季尚未产生上架计分记录，欢迎率先投稿。"
                      : "当前没有进行中的赛季榜单，可先查看「总榜与历史致谢」。"
                  }
                />
              </div>

              <div className="border-t border-line pt-3 text-xs leading-6 text-ink/70">
                <p className="font-mono font-medium text-ink">计分与隐私规则</p>
                <ul className="mt-1.5 list-disc space-y-1 pl-4">
                  <li>
                    每份经审核并正式上架的资料计 1 分，同分按更早达到该分数的上架时间排序。
                  </li>
                  <li>若资料因版权、隐私或勘误原因下架回滚，对应分值同步扣减。</li>
                  <li>
                    同一同学在榜单范围内若既有实名投稿又有匿名投稿，将统一展示为「匿名同学 #xxxx」，避免匿名记录与实名署名被关联。
                  </li>
                  <li>
                    获奖通知通过「账户中心 → 系统通知」私密发送，领奖无需在榜单公开真实身份。
                  </li>
                </ul>
              </div>
            </TabsContent>

            <TabsContent
              value="all-time"
              className="mt-0 min-h-0 flex-1 space-y-5 overflow-y-auto overflow-x-hidden overscroll-contain px-4 py-4 sm:px-6"
            >
              {allTimeItems.length > 0 ? (
                <>
                  <div>
                    <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
                      <h3 className="font-mono text-xs text-ink/70">
                        站内投稿长期总榜（前十名）
                      </h3>
                      <span className="font-mono text-xs text-ink/65">
                        实时上架计分
                      </span>
                    </div>
                    <HonorLeaderboard
                      items={allTimeItems}
                      emptyText="总榜尚无计分记录，期待你的第一份贡献。"
                    />
                  </div>

                  {historicalItems.length > 0 ? (
                    <div className="border-t border-line pt-4">
                      <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
                        <h3 className="font-mono text-xs text-ink/70">
                          历史资料整理与原创致谢
                        </h3>
                        <span className="font-mono text-xs text-ink/65">
                          已署名贡献 · {historicalSummary.contributors} 位同学 ·{" "}
                          {historicalSummary.totalDocs} 份资料
                        </span>
                      </div>
                      <HonorLeaderboard
                        items={historicalItems}
                        emptyText="暂无历史署名致谢记录。"
                      />
                    </div>
                  ) : null}
                </>
              ) : historicalItems.length > 0 ? (
                <>
                  <div
                    data-library-leaderboard-summary
                    className="flex flex-wrap items-center justify-between gap-2 border border-[#8b5e34]/25 bg-[#faf6ee] px-3.5 py-2.5 font-mono text-xs"
                  >
                    <span className="font-medium text-[#6b4423]">
                      已署名贡献 · {historicalSummary.contributors} 位同学 ·{" "}
                      {historicalSummary.totalDocs} 份资料
                    </span>
                    <span className="text-ink/70">历史整理与原创致谢</span>
                  </div>

                  <div>
                    <HonorLeaderboard
                      items={historicalItems}
                      emptyText="暂无历史署名致谢记录。"
                    />
                  </div>

                  <div className="border border-line bg-ink/[0.03] px-3.5 py-2.5 text-xs leading-5 text-ink/70">
                    <p className="font-mono font-medium text-ink">
                      站内投稿长期总榜 · 尚无计分记录
                    </p>
                    <p className="mt-0.5">
                      登录后投递并通过审核上架的公开资料将实时计入站内总榜（每份计 1 分）。
                    </p>
                  </div>
                </>
              ) : (
                <div>
                  <h3 className="mb-2.5 font-mono text-xs text-ink/70">
                    长期总榜（前十名）
                  </h3>
                  <HonorLeaderboard
                    items={[]}
                    emptyText="总榜尚无计分记录，期待你的第一份贡献。"
                  />
                </div>
              )}
            </TabsContent>
          </Tabs>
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
