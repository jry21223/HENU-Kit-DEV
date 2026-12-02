"use client";

import { Select, type SelectOption } from "@/components/ui/select";
import { Input } from "@/components/ui/input";
import { matchesSearchText } from "@/lib/search-text";

import Link from "next/link";
import { useEffect, useMemo, useRef, useState } from "react";

import { useReveal } from "@/components/account/use-reveal";
import { EmptyBlock, ErrorBanner, LoadingBlock } from "@/components/data-state";
import Img from "@/components/ui/img";
import { useScrollRestoration } from "@/components/use-scroll-restoration";
import { cn } from "@/lib/cn";
import { CAMPUSES, CAMPUS_KEYS, type CampusKey } from "@/lib/food/campuses";
import { HANG_TIER_KEY, groupFoodPostsByTier } from "@/lib/food/ranking";
import { useFoodPosts } from "@/lib/food/use-food-posts";
import { INSET_FOCUS_RING, revealKeyboardFocus } from "@/lib/navigation/scroller-focus";

// Like Library, retain only view state in this tab; owner data is always reread.
// Effects never run on the server, and a new document starts at all campuses.
let rememberedCampus: CampusKey | "all" = "all";

const FOOD_ORDER_OPTIONS: readonly SelectOption[] = [
  { value: "default", label: "默认" },
  { value: "latest", label: "最新发布" },
];

export default function FoodBoardPage() {
  const { posts, loadState, error, requestId, load } = useFoodPosts();
  const [campus, setCampus] = useState<CampusKey | "all">(rememberedCampus);
  const [query, setQuery] = useState("");
  const [order, setOrder] = useState("default");
  const allCampusRef = useRef<HTMLButtonElement>(null);
  useEffect(() => { rememberedCampus = campus; }, [campus]);

  useReveal([campus, loadState]);
  useScrollRestoration(loadState === "ready");

  const campusGroups = useMemo(() => groupFoodPostsByTier(posts, campus), [posts, campus]);
  const campusHasPosts = campusGroups.some((group) => group.posts.length > 0);
  const groups = useMemo(() => campusGroups.map(({ tier, posts: tierPosts }) => {
    const matches = tierPosts.filter((post) =>
      matchesSearchText(query, post.title, post.shop.name, post.excerpt, ...post.tags)
    );
    return { tier, posts: order === "latest" ? matches.toSorted((left, right) => {
      const leftTime = Date.parse(left.time);
      const rightTime = Date.parse(right.time);
      return (Number.isFinite(rightTime) ? rightTime : 0) - (Number.isFinite(leftTime) ? leftTime : 0);
    }) : matches };
  }), [campusGroups, order, query]);
  const visibleCount = groups.reduce((total, group) => total + group.posts.length, 0);

  return (
    <main>
      <section className="border-b border-ink bg-ink text-paper">
        <div className="mx-auto max-w-site px-5 py-6 md:px-8 md:py-16">
          <div className="grid gap-4 md:gap-10 lg:grid-cols-[minmax(0,1fr)_22rem] lg:items-end">
            <div data-enter>
              <p className="font-mono text-xs tracking-[0.3em] text-paper/55">
                <span className="text-accent">F-01</span>
                <span className="mx-2">/</span>
                FIVE-TIER BOARD
              </p>
              <h1 className="mt-3 font-display text-4xl font-bold tracking-tight sm:text-6xl md:mt-4 md:text-7xl">
                从夯到拉
              </h1>
              <p className="mt-3 max-w-2xl text-sm leading-6 text-paper/65 md:mt-5 md:text-base md:leading-7">
                夯、顶级、人上人、NPC、拉完了。学生视角分档，档内按最新投稿展示；
                不接受充值，不接受公关。
              </p>
            </div>

            <div data-enter className="md:border-t md:border-paper/25 md:pt-5 lg:border-l lg:border-t-0 lg:pl-7 lg:pt-0">
              <p className="hidden font-mono text-xs tracking-[0.28em] text-paper/50 md:block">
                STUDENT FOOD DESK
              </p>
              <p className="mt-2 hidden font-display text-2xl font-bold md:block">你吃到的好店，也该上榜。</p>
              <Link
                href="/food/publish"
                className="inline-flex min-h-11 items-center border border-paper px-5 font-mono text-xs transition-colors hover:border-accent hover:bg-accent hover:text-ink md:mt-5"
              >
                投稿一家好店
                <span aria-hidden className="ml-3">
                  →
                </span>
              </Link>
            </div>
          </div>
        </div>
      </section>

      <div className="mx-auto max-w-site px-5 py-3 md:px-8 md:py-12">
        <div data-enter className="flex flex-col gap-2 border-b border-ink pb-3 md:flex-row md:flex-wrap md:items-end md:justify-between md:gap-5 md:pb-6">
          <div>
            <p className="hidden font-mono text-xs tracking-[0.28em] text-ink/60 md:block">
              CAMPUS FILTER
            </p>
            <div className="grid grid-cols-4 gap-1 md:mt-3 md:flex md:flex-wrap md:gap-2">
              <button
                ref={allCampusRef}
                type="button"
                aria-pressed={campus === "all"}
                onClick={() => setCampus("all")}
                className={cn(
                  "min-h-11 border px-2 font-mono text-xs transition-colors md:px-4",
                  campus === "all"
                    ? "border-ink bg-ink text-paper"
                    : "border-line text-ink/60 hover:border-ink"
                )}
              >
                全部校区
              </button>
              {CAMPUS_KEYS.map((key) => (
                <button
                  key={key}
                  type="button"
                  aria-pressed={campus === key}
                  onClick={() => setCampus(key)}
                  className={cn(
                    "min-h-11 border px-2 font-mono text-xs transition-colors md:px-4",
                    campus === key
                      ? "border-ink bg-ink text-paper"
                      : "border-line text-ink/60 hover:border-ink"
                  )}
                >
                  {CAMPUSES[key].name}
                </button>
              ))}
            </div>
          </div>
          <div className="flex items-end gap-2 md:flex-wrap md:gap-3">
            <label className="min-w-36 flex-1 text-xs text-ink/70">
              <span className="sr-only md:not-sr-only">搜索美食点评</span>
              <Input type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="店名、菜品或关键词" className="md:mt-1" />
            </label>
            <label className="flex shrink-0 flex-col gap-1 text-xs text-ink/70">
              <span className="sr-only md:not-sr-only">排序</span>
              <Select
                value={order}
                onValueChange={setOrder}
                options={FOOD_ORDER_OPTIONS}
                className="w-auto min-w-28"
              />
            </label>
          </div>
          {/* 失败时只由下方 ErrorBanner 说明，这里不再挂着“还在同步”。 */}
          {loadState === "error" ? null : (
            <p className="font-mono text-xs text-ink/60">
              {loadState === "ready" ? `共 ${visibleCount} 条` : "同步中"}
            </p>
          )}
        </div>

        {/* 榜单区至少一屏高（#548）：加载占位和错误提示都比五档矮。不留这段高度，下方的“榜单说明”
            和页脚就露在首屏里，五档一到就被挤下去（1440 × 900 下 0.15 的布局偏移）；只在加载时留、
            失败时收起，又会把它们拉回首屏（0.1）。/campus、/library 把这条下限放在 <main> 上；
            这里列表下面还有榜单说明，要连它一起推到首屏以下，所以放在榜单区。 */}
        <div className={loadState !== "ready" || visibleCount > 0 ? "min-h-svh" : undefined}>
          {loadState === "error" && error && (
            <ErrorBanner message={error} requestId={requestId} onRetry={() => void load()} className="mt-8" />
          )}

          {loadState === "loading" ? (
            <div className="mt-8">
              <LoadingBlock label="加载五档榜单" />
            </div>
          ) : loadState === "error" ? null : (
            <>
              {/* 手机上五档放不下时横向滑动：焦点框画在每一档里面，键盘聚焦的那一档整个滑进来。 */}
              <nav
                data-enter
                aria-label="五档榜单导览"
                onFocus={revealKeyboardFocus}
                className="mt-4 flex max-w-full gap-px overflow-x-auto border border-ink bg-ink md:mt-8"
              >
                {groups.map(({ tier, posts: tierPosts }) => (
                  <a
                    key={tier.key}
                    href={visibleCount ? `#tier-${tier.key}` : "#food-empty"}
                    className={cn("group min-h-11 min-w-0 flex-1 bg-paper px-1 py-2 transition-colors hover:bg-accent md:min-w-28 md:px-4 md:py-3", INSET_FOCUS_RING)}
                  >
                    {/* 悬停时整格变强调橙，小字跟着转成墨色，在橙底上才够清楚。 */}
                    <span className="hidden font-mono text-xs tracking-[0.2em] text-ink/60 group-hover:text-ink md:block">
                      {tier.index}
                    </span>
                    <span className="block font-display text-sm font-bold md:mt-1 md:text-lg">{tier.label}</span>
                    <span className="mt-1 block font-mono text-xs text-ink/60 group-hover:text-ink">
                      {tierPosts.length} 条
                    </span>
                  </a>
                ))}
              </nav>

              {visibleCount === 0 ? (
                <div id="food-empty" className="mt-6 scroll-mt-28 border-t border-line py-6">
                  <EmptyBlock
                    label={campusHasPosts ? "没有找到匹配的美食点评" : campus === "all" ? "美食榜当前暂无上榜条目" : "该校区暂未收录"}
                    action={campusHasPosts ? { label: "清除搜索", onClick: () => setQuery("") } : campus === "all" ? undefined : {
                      label: "查看全部校区",
                      onClick: () => { setCampus("all"); allCampusRef.current?.focus(); },
                    }}
                  />
                  <Link href="/food/publish" className="mt-4 inline-flex min-h-11 items-center border border-ink px-4 font-mono text-xs transition-colors hover:bg-ink hover:text-paper">
                    推荐一家好店 →
                  </Link>
                </div>
              ) : (
                <div className="mt-6 md:mt-16">
                  {groups.map(({ tier, posts: tierPosts }) => (
                    <section
                      key={tier.key}
                      id={`tier-${tier.key}`}
                      data-food-tier={tier.key}
                      className="grid scroll-mt-28 border-t border-ink py-5 md:scroll-mt-20 md:grid-cols-[12rem_minmax(0,1fr)] md:gap-10 md:py-12"
                    >
                      <header data-enter className="grid grid-cols-[auto_1fr] items-baseline gap-x-3 pb-3 md:block md:pb-0">
                        <p className="font-mono text-xs tracking-[0.25em] text-ink/60">
                          {tier.index} / {tier.en}
                        </p>
                        <h2
                          data-food-tier-label
                          className={cn(
                            "font-display text-2xl font-bold tracking-tight md:mt-2 md:text-6xl",
                            tier.key === HANG_TIER_KEY && "text-accent-text"
                          )}
                        >
                          {tier.label}
                        </h2>
                        <p className="col-span-2 mt-2 font-mono text-xs text-ink/60 md:mt-3">{tier.blurb}</p>
                      </header>

                      {tierPosts.length === 0 ? (
                        <p
                          data-enter
                          className="border-t border-dashed border-line py-8 font-mono text-xs text-ink/60"
                        >
                          暂无上榜条目
                        </p>
                      ) : (
                        <ol className="border-t border-ink">
                          {tierPosts.map((post, index) => (
                            <li key={post.id} data-enter>
                              <Link
                                href={`/food/post/${post.id}`}
                                className="group grid grid-cols-[1.5rem_4rem_minmax(0,1fr)_auto] items-center gap-2 border-b border-line py-4 md:grid-cols-[3rem_7.5rem_minmax(0,1fr)_auto] md:gap-5 md:py-5"
                              >
                                <span className="font-mono text-sm text-ink/60">
                                  {String(index + 1).padStart(2, "0")}
                                </span>
                                <div className="h-16 overflow-hidden bg-ink/[0.04] md:h-20">
                                  {post.images?.[0] ? (
                                    <Img
                                      src={post.images[0]}
                                      alt=""
                                      label={tier.index}
                                      className="h-full w-full transition-transform duration-500 group-hover:scale-[1.04]"
                                    />
                                  ) : (
                                    <span aria-hidden className="flex h-full items-center justify-center font-display text-4xl font-bold text-ink/12">
                                      {tier.label}
                                    </span>
                                  )}
                                </div>
                                <span className="min-w-0">
                                  <span className="block break-words font-display text-base font-bold transition-colors group-hover:text-accent-text md:text-xl">
                                    {post.shop.name}
                                  </span>
                                  {post.title.trim() !== post.shop.name.trim() && (
                                    <span className="mt-1 block truncate text-sm text-ink/65">{post.title}</span>
                                  )}
                                  <span className="mt-2 block font-mono text-xs text-ink/60">
                                    {CAMPUSES[post.campus].name} · {post.tags.join(" / ")}
                                  </span>
                                </span>
                                <span className="flex items-center font-mono text-xs text-ink/50">
                                  <span className="transition-transform group-hover:translate-x-1" aria-hidden>
                                    →
                                  </span>
                                </span>
                              </Link>
                            </li>
                          ))}
                        </ol>
                      )}
                    </section>
                  ))}
                </div>
              )}
            </>
          )}
        </div>

        <div data-enter className="mt-4 border-y border-ink py-8 md:flex md:items-center md:justify-between">
          <div>
            <p className="font-mono text-xs tracking-[0.25em] text-ink/60">
              RANKING NOTE
            </p>
            <p className="mt-2 max-w-2xl text-sm leading-7 text-ink/65">
              分档来自同学的用餐体验，价格、营业时间和出品可能变化。吃过觉得不错或踩雷？欢迎投稿分享你的体验。
            </p>
          </div>
          <Link
            href="/food/publish"
            className="mt-5 inline-flex min-h-11 items-center border border-ink bg-ink px-5 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink md:mt-0"
          >
            提交推荐 →
          </Link>
        </div>
      </div>
    </main>
  );
}
