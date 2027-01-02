"use client";

import Link from "next/link";
import { useMemo, useRef, useState } from "react";
import { gsap, useGSAP, FINE_MOTION } from "@/lib/gsap";
import SectionHeading from "@/components/ui/section-heading";
import MagneticButton from "@/components/ui/magnetic-button";
import AmbientSvg from "@/components/ui/ambient-svg";
import { cn } from "@/lib/cn";
import type { FoodPost } from "@/lib/api/types";
import { HANG_TIER_KEY, groupFoodPostsByTier, type FoodTier } from "@/lib/food/ranking";
import { useFoodPosts } from "@/lib/food/use-food-posts";

interface RankRowItem {
  rank: string;
  name: string;
  tier: FoodTier;
  review: string;
  href: string;
}

function RankRow({ item }: { item: RankRowItem }) {
  const reviewRef = useRef<HTMLDivElement>(null);
  const [expanded, setExpanded] = useState(false);

  // 卸载时清理未完成的补间
  useGSAP(
    () => () => {
      if (reviewRef.current) gsap.killTweensOf(reviewRef.current);
    },
    { scope: reviewRef }
  );

  const animateReview = (show: boolean) => {
    const el = reviewRef.current;
    if (!el) return;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      gsap.set(el, { height: show ? "auto" : 0 });
      return;
    }
    gsap.to(el, {
      height: show ? "auto" : 0,
      duration: show ? 0.35 : 0.3,
      ease: show ? "power2.out" : "power2.in",
    });
  };

  const openOnHover = () => {
    if (!window.matchMedia("(hover: hover) and (pointer: fine)").matches) return;
    setExpanded(true);
    animateReview(true);
  };
  const closeOnHover = () => {
    if (!window.matchMedia("(hover: hover) and (pointer: fine)").matches) return;
    setExpanded(false);
    animateReview(false);
  };
  const toggleReview = () => {
    const next = !expanded;
    setExpanded(next);
    animateReview(next);
  };

  return (
    <li
      data-rank-row
      onMouseEnter={openOnHover}
      onMouseLeave={closeOnHover}
      className="border-b border-line"
    >
      <div className="flex items-baseline gap-4 py-4 md:gap-10 md:py-5">
        {/* 编号列定宽、等宽数字，01–05 下店名左缘对齐；宽度与下方锐评的缩进一致。
            名次是信息：36px 粗体算大字，ink/50 在纸白上 3.35:1，过大字的 3:1。 */}
        <span className="w-[3.25rem] shrink-0 font-display text-4xl font-bold tabular-nums text-ink/50 md:w-20 md:text-6xl">
          {item.rank}
        </span>
        {/* 店名一行只有 28px 高：上下各借 8px 撑满 44px 点击区，行距不变。 */}
        <Link
          href={item.href}
          className="-my-2 flex-1 py-2 text-lg font-medium transition-colors hover:text-accent-text md:text-2xl"
        >
          {item.name}
        </Link>
        <span
          className={cn(
            "border px-2.5 py-1 font-mono text-xs",
            item.tier.key === HANG_TIER_KEY
              ? "border-accent text-accent-text"
              : "border-ink/30 text-ink/60"
          )}
        >
          {item.tier.label}
        </span>
        {/* 触屏设备无 hover：用克制的 + / − 符号按钮展开锐评，避免叠加多余线框，同时保证 44×44 触控区 */}
        <button
          type="button"
          aria-expanded={expanded}
          aria-label={`${expanded ? "收起" : "展开"} ${item.name} 锐评`}
          onClick={toggleReview}
          className="-my-2 -mr-2 inline-flex min-h-11 min-w-11 shrink-0 touch-manipulation items-center justify-center font-mono text-base text-ink/60 transition-colors active:text-accent-text hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring md:hidden"
        >
          <span aria-hidden>{expanded ? "−" : "+"}</span>
        </button>
      </div>
      <div ref={reviewRef} className={cn("overflow-hidden", expanded ? "h-auto" : "h-0")}>
        <p className="pb-5 pl-[4.25rem] text-sm text-ink/65 md:pl-[7.5rem]">
          锐评：{item.review}
        </p>
      </div>
    </li>
  );
}

function toRankRows(posts: FoodPost[]): RankRowItem[] {
  // groupFoodPostsByTier 保证档位按 FOOD_TIERS 顺序，并保留 owner 的新到旧顺序。
  // 注意：这是档位优先的局部 TOP 5，序号是全局序——首档条数 ≥5 时
  // 会出现 01-05 全为同一档的情况，属预期行为。
  return groupFoodPostsByTier(posts)
    .flatMap(({ tier, posts: tierPosts }) =>
      tierPosts.map((post) => ({ tier, post }))
    )
    .slice(0, 5)
    .map(({ tier, post }, index) => ({
      rank: String(index + 1).padStart(2, "0"),
      name: post.shop.name,
      tier,
      review: post.excerpt || post.title,
      href: `/food/post/${post.id}`,
    }));
}

export default function SectionFood() {
  const sectionRef = useRef<HTMLElement>(null);
  const { posts, loadState, error, load } = useFoodPosts();

  const rows = useMemo(() => toRankRows(posts), [posts]);

  useGSAP(
    () => {
      const mm = gsap.matchMedia();
      mm.add(FINE_MOTION, () => {
        const targets = gsap.utils.toArray<HTMLElement>("[data-rank-row]");
        if (targets.length === 0) return;
        gsap.from(targets, {
          x: -60,
          opacity: 0,
          duration: 0.7,
          ease: "power3.out",
          stagger: 0.12,
          scrollTrigger: {
            trigger: sectionRef.current,
            start: "top 60%",
            toggleActions: "play none none reverse",
          },
        });
      });
      return () => mm.revert();
    },
    { scope: sectionRef, dependencies: [loadState], revertOnUpdate: true }
  );

  return (
    <section ref={sectionRef} className="snap-screen scroll-mt-16 border-t border-line bg-paper">
      <div className="mx-auto grid max-w-site items-center gap-8 px-5 pt-20 pb-14 md:min-h-svh md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] md:gap-12 md:px-8 md:py-24">
        <div>
          <SectionHeading index="03" en="FOOD RANKING" title="美食排行榜" />
          <p className="mt-4 font-display text-xl font-medium text-accent-text md:mt-6">
            「从夯到拉，只说人话。」
          </p>
          <p className="mt-3 max-w-sm text-sm leading-7 text-ink/70 md:mt-4">
            学生视角分档，档内按最新投稿展示；不接受充值，不接受公关，
            难吃就是难吃。
          </p>
          <MagneticButton href="/food" className="mt-6 md:mt-8">
            进入模块
          </MagneticButton>
          <AmbientSvg variant="flow" className="mt-8 hidden text-ink/30 md:mt-12 md:block" />
        </div>

        <ul className="border-t border-line">
          {loadState === "loading" && (
            <li className="border-b border-line py-5 font-mono text-xs text-ink/60">
              榜单加载中…
            </li>
          )}
          {loadState === "error" && (
            <li className="border-b border-line py-5">
              <p className="font-mono text-xs text-ink/60">
                榜单暂时加载不出来，请稍后刷新试试。
              </p>
              {error ? (
                <button
                  type="button"
                  onClick={() => void load()}
                  className="inline-flex min-h-11 items-center font-mono text-xs text-accent-text underline underline-offset-4"
                >
                  重新加载
                </button>
              ) : null}
            </li>
          )}
          {loadState === "ready" && rows.length === 0 && (
            <li className="border-b border-line py-5 font-mono text-xs text-ink/60">
              还没有上榜条目。
            </li>
          )}
          {loadState === "ready" &&
            rows.map((item) => <RankRow key={item.rank} item={item} />)}
        </ul>
      </div>
    </section>
  );
}
