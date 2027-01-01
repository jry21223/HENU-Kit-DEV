import type { Metadata } from "next";
import BackLink from "@/components/back-link";
import SiteShell from "@/components/site-shell";
import {
  CHANGELOG_ENTRIES,
  formatChangelogDate,
  getLatestChangelogEntry,
  type ChangelogItemKind,
} from "@/data/changelog";
import { cn } from "@/lib/cn";
import { changelogMetadata } from "@/lib/seo";

export const metadata: Metadata = changelogMetadata;

const KIND_META: Record<
  ChangelogItemKind,
  { label: string; badgeClass: string }
> = {
  new: {
    label: "新增",
    badgeClass: "border border-ink bg-ink text-paper",
  },
  improved: {
    label: "优化",
    badgeClass: "border border-ink text-ink",
  },
  fixed: {
    label: "修复",
    badgeClass: "border border-accent-text text-accent-text",
  },
};

export default function ChangelogPage() {
  const latest = getLatestChangelogEntry();

  return (
    <SiteShell
      header={
        <header className="sticky top-0 z-40 border-b border-line bg-paper">
          <div className="mx-auto flex h-14 max-w-site items-center gap-4 px-5 md:px-8">
            <BackLink className="inline-flex min-h-11 items-center focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring" />
            <span className="font-display text-base font-bold tracking-tight">
              CHANGELOG
            </span>
          </div>
        </header>
      }
    >
      <main className="mx-auto w-full max-w-site px-5 pt-10 pb-16 md:px-8 md:pt-16 md:pb-24">
        <section
          aria-labelledby="changelog-title"
          className="flex flex-col gap-4 border-b-2 border-ink pb-6 md:flex-row md:items-end md:justify-between md:pb-8"
        >
          <div>
            <p className="font-mono text-xs tracking-[0.16em] text-accent-text">
              HENU KIT // CHANGELOG
            </p>
            <h1
              id="changelog-title"
              className="mt-2 font-display text-4xl leading-tight font-bold tracking-tight text-ink md:text-5xl"
            >
              更新日志
            </h1>
          </div>
          <p className="font-mono text-xs tabular-nums text-ink/60 md:text-right">
            共 {CHANGELOG_ENTRIES.length} 期更新 · 最近更新{" "}
            {formatChangelogDate(latest.date)}
          </p>
        </section>

        <ol aria-label="更新记录列表">
          {CHANGELOG_ENTRIES.map((entry) => (
            <li
              key={entry.issue}
              className="border-b border-ink"
            >
              <article className="grid grid-cols-1 md:grid-cols-[180px_1fr]">
                <div className="flex items-start justify-between gap-4 border-b border-line py-5 md:block md:border-r md:border-b-0 md:border-line md:py-10 md:pr-6">
                  <div className="shrink-0">
                    <time
                      dateTime={entry.date}
                      className="block font-mono text-3xl leading-none font-bold tabular-nums text-ink"
                    >
                      {entry.shortDate}
                    </time>
                    <p className="mt-2 font-mono text-xs text-accent-text">
                      <span className="tracking-wider">{entry.issue}</span>
                      <span aria-hidden="true"> · </span>
                      <span>{entry.label}</span>
                    </p>
                  </div>

                  <ul
                    aria-label="本期亮点"
                    className="space-y-1 text-right text-xs leading-5 text-ink/60 md:mt-6 md:text-left"
                  >
                    {entry.stats.map((stat) => (
                      <li key={stat}>{stat}</li>
                    ))}
                  </ul>
                </div>

                <div className="py-6 md:py-10 md:pl-10">
                  <h2 className="font-display text-xl leading-snug font-bold tracking-tight text-ink md:text-2xl">
                    {entry.title}
                  </h2>
                  <p className="mt-3 max-w-4xl text-base leading-7 text-ink/75">
                    {entry.summary}
                  </p>

                  <ul className="mt-6 border-t border-line">
                    {entry.items.map((item, idx) => {
                      const meta = KIND_META[item.kind];
                      return (
                        <li
                          key={`${entry.issue}-${idx}`}
                          className="flex items-start gap-3.5 border-b border-line py-3.5 last:border-b-0"
                        >
                          <span
                            className={cn(
                              "mt-1 inline-flex shrink-0 items-center justify-center px-1.5 py-0.5 font-mono text-xs leading-4 font-medium",
                              meta.badgeClass
                            )}
                          >
                            {meta.label}
                          </span>
                          <p className="min-w-0 max-w-4xl text-base leading-7 text-ink/85">
                            {item.text}
                          </p>
                        </li>
                      );
                    })}
                  </ul>
                </div>
              </article>
            </li>
          ))}
        </ol>
      </main>
    </SiteShell>
  );
}
