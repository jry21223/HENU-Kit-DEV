"use client";

import { useMemo } from "react";
import type { PublicLibraryLeaderboardData } from "@/lib/api/types";
import { buildUnifiedLibraryLeaderboard } from "@/lib/library/leaderboard";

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
  const unified = useMemo(
    () => buildUnifiedLibraryLeaderboard(leaderboard),
    [leaderboard]
  );
  const topEntries = unified.topThree;
  const heading = "资料库贡献榜";

  return (
    <section
      aria-label="资料贡献榜与投稿入口"
      data-library-contributor-strip
      className="mb-2 border border-line bg-paper px-2.5 py-1.5 md:mb-5 md:px-4 md:py-2.5"
    >
      <div className="flex flex-col gap-1 md:flex-row md:items-center md:justify-between md:gap-4">
        <div className="min-w-0 flex-1">
          <div className="flex flex-col gap-0.5 text-xs leading-tight md:flex-row md:flex-wrap md:items-center md:gap-x-2.5 md:gap-y-1 md:leading-normal">
            <span
              title={heading}
              className="block truncate font-mono font-medium text-accent-text md:inline md:max-w-none md:overflow-visible md:text-clip md:whitespace-normal"
            >
              {heading}
            </span>
            {leaderboardState === "ready" && topEntries.length > 0 ? (
              <ol
                aria-label="贡献前三名"
                className="grid min-w-0 grid-flow-col auto-cols-fr gap-x-1.5 font-mono text-xs text-ink/80 md:flex md:flex-wrap md:items-center md:gap-x-2.5 md:gap-y-0.5"
              >
                {topEntries.map((entry) => (
                  <li
                    key={entry.key}
                    className="flex min-w-0 items-center gap-0.5 md:inline-flex md:gap-1"
                  >
                    <span className="shrink-0 text-ink/65">#{entry.rank}</span>
                    <span
                      title={entry.name}
                      className="min-w-0 truncate md:max-w-36"
                    >
                      {entry.name}
                    </span>
                    <span className="shrink-0 text-ink/65">{entry.count}份</span>
                  </li>
                ))}
              </ol>
            ) : leaderboardState === "ready" ? (
              <span className="block truncate font-mono text-xs text-ink/65 md:inline md:whitespace-normal">
                虚位以待，欢迎投递第一份公开学习资料
              </span>
            ) : leaderboardState === "unavailable" ? (
              <span className="block truncate font-mono text-xs text-ink/65 md:inline md:whitespace-normal">
                榜单暂未加载，不影响浏览与投稿
              </span>
            ) : (
              <span className="block truncate font-mono text-xs text-ink/65 md:inline md:whitespace-normal">
                贡献榜加载中…
              </span>
            )}
          </div>
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-1.5 md:gap-2">
          <button
            type="button"
            onClick={onOpenLeaderboard}
            className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center whitespace-nowrap border border-line px-2 py-1 font-mono text-xs text-ink/75 transition-[transform,color,border-color] duration-150 ease-out hover:border-ink hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:px-3 md:py-1.5"
          >
            查看完整榜单
          </button>
          {isSignedIn ? (
            <button
              type="button"
              onClick={onOpenMySubmissions}
              className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center whitespace-nowrap border border-line px-2 py-1 font-mono text-xs text-ink/75 transition-[transform,color,border-color] duration-150 ease-out hover:border-ink hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:px-3 md:py-1.5"
            >
              我的投稿
            </button>
          ) : null}
          <button
            type="button"
            onClick={onOpenSubmit}
            className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center whitespace-nowrap border border-ink bg-ink px-2.5 py-1 font-mono text-xs text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:px-3.5 md:py-1.5"
          >
            我要投稿 +
          </button>
        </div>
      </div>
    </section>
  );
}
