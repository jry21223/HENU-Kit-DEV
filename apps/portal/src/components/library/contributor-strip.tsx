"use client";

import type { PublicLibraryLeaderboardData } from "@/lib/api/types";

export interface ContributorStripProps {
  leaderboard: PublicLibraryLeaderboardData | null;
  leaderboardState: "loading" | "ready" | "unavailable";
  isSignedIn: boolean;
  onOpenLeaderboard: () => void;
  onOpenSubmit: () => void;
  onOpenMySubmissions: () => void;
}

export default function ContributorStrip({
  leaderboard,
  leaderboardState,
  isSignedIn,
  onOpenLeaderboard,
  onOpenSubmit,
  onOpenMySubmissions,
}: ContributorStripProps) {
  const activeSeason = leaderboard?.season ?? null;
  const topEntries = (
    activeSeason ? leaderboard?.season_rankings : leaderboard?.all_time_rankings
  )?.slice(0, 3) ?? [];
  const heading = activeSeason ? activeSeason.name : "长期贡献榜";
  const prizeSummary = activeSeason?.prize_summary?.trim() || "";

  return (
    <section
      aria-label="资料贡献榜与投稿入口"
      data-library-contributor-strip
      className="mb-3 border border-line bg-paper px-3 py-2 md:mb-5 md:px-4 md:py-2.5"
    >
      <div className="flex flex-col gap-2 md:flex-row md:items-center md:justify-between md:gap-4">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs">
            <span className="font-mono font-medium text-accent-text">{heading}</span>
            {leaderboardState === "ready" && topEntries.length > 0 ? (
              <ol
                aria-label="贡献前三名"
                className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-0.5 font-mono text-xs text-ink/75"
              >
                {topEntries.map((entry) => (
                  <li key={`${entry.rank}-${entry.display_name}`} className="inline-flex min-w-0 items-center gap-1">
                    <span className="text-ink/60">#{entry.rank}</span>
                    <span className="max-w-[6.5rem] truncate sm:max-w-[9rem]">{entry.display_name}</span>
                    <span className="text-ink/60">{entry.count}份</span>
                  </li>
                ))}
              </ol>
            ) : leaderboardState === "ready" ? (
              <span className="font-mono text-xs text-ink/60">
                虚位以待，欢迎投递第一份公开学习资料
              </span>
            ) : leaderboardState === "unavailable" ? (
              <span className="font-mono text-xs text-ink/60">
                榜单暂未加载，不影响浏览与投稿
              </span>
            ) : (
              <span className="font-mono text-xs text-ink/60">贡献榜加载中…</span>
            )}
          </div>
          {prizeSummary ? (
            <p className="mt-0.5 hidden truncate font-mono text-xs text-ink/60 md:block">
              本期前三激励：{prizeSummary}
            </p>
          ) : null}
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={onOpenLeaderboard}
            className="inline-flex min-h-11 items-center border border-line px-3 py-1.5 font-mono text-xs text-ink/75 transition-colors hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
          >
            查看榜单与规则
          </button>
          {isSignedIn ? (
            <button
              type="button"
              onClick={onOpenMySubmissions}
              className="inline-flex min-h-11 items-center border border-line px-3 py-1.5 font-mono text-xs text-ink/75 transition-colors hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
            >
              我的投稿
            </button>
          ) : null}
          <button
            type="button"
            onClick={onOpenSubmit}
            className="inline-flex min-h-11 items-center border border-ink bg-ink px-3.5 py-1.5 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
          >
            我要投稿 +
          </button>
        </div>
      </div>
    </section>
  );
}
