"use client";

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type {
  PublicLibraryLeaderboardData,
  PublicLibraryLeaderboardEntry,
} from "@/lib/api/types";
import { formatTimestamp } from "@/lib/format-date";

export interface LeaderboardDrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  leaderboard: PublicLibraryLeaderboardData | null;
  leaderboardState: "loading" | "ready" | "unavailable";
  onRetry: () => void;
  onStartSubmit: () => void;
}

function RankingRows({
  entries,
  emptyText,
}: {
  entries: PublicLibraryLeaderboardEntry[];
  emptyText: string;
}) {
  if (entries.length === 0) {
    return (
      <p className="border-y border-line py-6 text-center font-mono text-xs text-ink/60">
        {emptyText}
      </p>
    );
  }
  return (
    <ol className="border-t border-ink">
      {entries.slice(0, 10).map((entry) => (
        <li
          key={`${entry.rank}-${entry.display_name}`}
          className="flex items-center justify-between gap-3 border-b border-line py-2.5 text-sm"
        >
          <div className="flex min-w-0 items-center gap-3">
            <span
              className={
                entry.rank <= 3
                  ? "w-7 shrink-0 font-mono text-xs font-bold text-accent-text"
                  : "w-7 shrink-0 font-mono text-xs text-ink/60"
              }
            >
              #{entry.rank}
            </span>
            <span className="truncate font-medium text-ink">{entry.display_name}</span>
            {entry.is_anonymous ? (
              <span className="shrink-0 border border-line px-1.5 py-0.5 font-mono text-xs text-ink/60">
                匿名保护
              </span>
            ) : null}
          </div>
          <span className="shrink-0 font-mono text-xs text-ink/75">{entry.count} 份</span>
        </li>
      ))}
    </ol>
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
  const seasonRankings = leaderboard?.season_rankings ?? [];
  const allTimeRankings = leaderboard?.all_time_rankings ?? [];
  const historicalAcks = leaderboard?.historical_acknowledgements ?? [];
  const myRank = leaderboard?.my_rank ?? null;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="w-[min(94vw,42rem)] p-5 sm:p-6">
        <DialogHeader>
          <p className="font-mono text-xs text-ink/60">
            <span className="tracking-[0.2em]">LEADERBOARD</span> / 资料贡献榜与规则
          </p>
          <DialogTitle className="mt-1">
            {season ? season.name : "资料库贡献榜"}
          </DialogTitle>
          <DialogDescription>
            经审核并正式上架的公开资料计入贡献统计；排行榜仅展示公开署名或匿名代号，不公开邮箱与学号。
          </DialogDescription>
        </DialogHeader>

        {leaderboardState === "unavailable" ? (
          <div className="mt-5 border border-line bg-ink/5 p-4 text-sm text-ink/75">
            <p>贡献榜暂时无法加载，请稍后重试；你仍可直接投递资料。</p>
            <div className="mt-3 flex flex-wrap gap-2">
              <button
                type="button"
                onClick={onRetry}
                className="inline-flex min-h-11 items-center border border-ink px-4 font-mono text-xs text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-focus-ring"
              >
                重新加载
              </button>
              <button
                type="button"
                onClick={onStartSubmit}
                className="inline-flex min-h-11 items-center border border-ink bg-ink px-4 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
              >
                我要投稿 +
              </button>
            </div>
          </div>
        ) : (
          <Tabs defaultValue="season" className="mt-4">
            <TabsList className="w-full">
              <TabsTrigger value="season">本期赛季榜</TabsTrigger>
              <TabsTrigger value="all-time">总榜与历史致谢</TabsTrigger>
            </TabsList>

            <TabsContent value="season" className="space-y-4">
              {season ? (
                <div className="border border-line bg-ink/5 p-3.5 text-xs leading-6 text-ink/75">
                  <p className="font-mono text-ink">
                    赛季周期：{formatTimestamp(season.starts_at)} — {formatTimestamp(season.ends_at)}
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
                  <span className="font-mono text-ink/75">已计入 {myRank.count} 份</span>
                </div>
              ) : null}

              <div>
                <h3 className="mb-2 font-mono text-xs text-ink/60">本期前十名</h3>
                <RankingRows
                  entries={seasonRankings}
                  emptyText={season ? "本期赛季尚未产生上架计分记录，欢迎率先投稿。" : "当前没有进行中的赛季榜单。"}
                />
              </div>

              <div className="border-t border-line pt-3 text-xs leading-6 text-ink/65">
                <p className="font-mono font-medium text-ink">计分与隐私规则</p>
                <ul className="mt-1.5 list-disc space-y-1 pl-4">
                  <li>每份经审核并正式上架的资料计 1 分，同分按更早达到该分数的上架时间排序。</li>
                  <li>若资料因版权、隐私或勘误原因下架回滚，对应分值同步扣减。</li>
                  <li>同一同学在榜单范围内若既有实名投稿又有匿名投稿，将统一展示为「匿名同学 #xxxx」，避免匿名记录与实名署名被关联。</li>
                  <li>获奖通知通过「账户中心 → 系统通知」私密发送，领奖无需在榜单公开真实身份。</li>
                </ul>
              </div>
            </TabsContent>

            <TabsContent value="all-time" className="space-y-5">
              <div>
                <h3 className="mb-2 font-mono text-xs text-ink/60">长期总榜（前十名）</h3>
                <RankingRows
                  entries={allTimeRankings}
                  emptyText="总榜尚无计分记录，期待你的第一份贡献。"
                />
              </div>

              <div>
                <h3 className="mb-2 font-mono text-xs text-ink/60">历史资料整理与原创致谢</h3>
                {historicalAcks.length === 0 ? (
                  <p className="border-y border-line py-5 text-center font-mono text-xs text-ink/60">
                    暂无历史署名致谢记录。
                  </p>
                ) : (
                  <ul className="flex flex-wrap gap-2">
                    {historicalAcks.map((ack) => (
                      <li
                        key={`${ack.role}-${ack.name}`}
                        className="inline-flex items-center gap-1.5 border border-line px-2.5 py-1 font-mono text-xs text-ink/75"
                      >
                        <span>{ack.name}</span>
                        <span className="text-ink/60">
                          {ack.role === "author" ? "原创" : "整理"} · {ack.count}
                        </span>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </TabsContent>
          </Tabs>
        )}

        <div className="mt-5 flex flex-wrap justify-end gap-2 border-t border-line pt-4">
          <button
            type="button"
            onClick={onStartSubmit}
            className="inline-flex min-h-11 items-center border border-ink bg-ink px-4 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
          >
            我要投稿 +
          </button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
