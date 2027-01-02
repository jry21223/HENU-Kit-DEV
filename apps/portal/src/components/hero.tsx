"use client";

import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import dynamic from "next/dynamic";
import Link from "next/link";
import { gsap, useGSAP, FINE_MOTION, REDUCED_MOTION, ScrollTrigger } from "@/lib/gsap";
import Marquee from "@/components/marquee";
import AmbientSvg from "@/components/ui/ambient-svg";
import { DisclosurePanel } from "@/components/disclosure-panel";
import { SITE_STATEMENT_FULL } from "@/lib/site-legal";

const Hero3D = dynamic(() => import("@/components/hero-3d"), { ssr: false });

const PRIMARY_ENTRIES = [
  { label: "找资料", href: "/library" },
  { label: "开始刷题", href: "/practice" },
] as const;

const MORE_ENTRIES = [
  { label: "期末范围", href: "/exam-scope" },
  { label: "看岗位", href: "/career" },
] as const;

const HERO_MORE_ID = "hero-more-entries";

const MARQUEE_ITEMS = [
  "往年真题",
  "智能刷题",
  "美食榜",
  "校园互助",
  "笔记总结",
  "KEEP IN TOUCH",
];

/** 订阅 prefers-reduced-motion（SSR 时按 false 处理） */
function useReducedMotion() {
  return useSyncExternalStore(
    (onChange) => {
      const mq = window.matchMedia(REDUCED_MOTION);
      mq.addEventListener("change", onChange);
      return () => mq.removeEventListener("change", onChange);
    },
    () => window.matchMedia(REDUCED_MOTION).matches,
    () => false
  );
}

/** 订阅桌面端视口（与 3D 场景容器的 md: 断点一致；SSR 首屏按移动端处理，避免 3D 闪现） */
function useDesktop() {
  return useSyncExternalStore(
    (onChange) => {
      const mq = window.matchMedia("(min-width: 768px)");
      mq.addEventListener("change", onChange);
      return () => mq.removeEventListener("change", onChange);
    },
    () => window.matchMedia("(min-width: 768px)").matches,
    () => false
  );
}

/**
 * 不渲染 3D 时（手机、减少动态效果）的图纸 SVG。画面与原来一致；动效开启时外圈虚线、方框和
 * 三个橙点慢速公转、橙点呼吸，内圈与十字基准线不动；减少动态效果时整幅静止。
 */
function StaticBlueprint() {
  return (
    <svg
      viewBox="0 0 400 400"
      aria-hidden
      className="h-full w-full text-ink/40"
      fill="none"
      stroke="currentColor"
    >
      <circle cx="200" cy="200" r="70" />
      <path d="M200 40v320M40 200h320" strokeDasharray="2 6" />
      <g data-blueprint-orbit>
        <circle cx="200" cy="200" r="120" strokeDasharray="4 6" />
        <rect x="130" y="130" width="140" height="140" strokeDasharray="4 6" />
        <circle data-blueprint-node cx="200" cy="80" r="6" className="fill-accent stroke-none" />
        <circle data-blueprint-node cx="320" cy="200" r="6" className="fill-accent stroke-none" />
        <circle data-blueprint-node cx="140" cy="290" r="6" className="fill-accent stroke-none" />
      </g>
    </svg>
  );
}

export default function Hero() {
  const sectionRef = useRef<HTMLElement>(null);
  const reduced = useReducedMotion();
  const isDesktop = useDesktop();
  const use3D = isDesktop && !reduced;
  // Hero 有任何一部分在视窗内才驱动 3D 渲染循环
  const [inView, setInView] = useState(true);
  const [moreOpen, setMoreOpen] = useState(false);

  useEffect(() => {
    const el = sectionRef.current;
    if (!el) return;
    const io = new IntersectionObserver(
      ([entry]) => setInView(entry.isIntersecting),
      { threshold: 0 }
    );
    io.observe(el);
    return () => io.disconnect();
  }, []);

  // 引入动画（标题逐行 3D 翻转 → 网格线生长 → 橙色擦除 → 3D 淡入 → marquee 进入）是
  // globals.css 里的 enter-* keyframes，首帧即开始播放（#537）；各元素的 animationDelay
  // 按原 GSAP 时间轴排好。这里只剩不参与入场的装饰循环。
  useGSAP(
    () => {
      // 旋转的 ®：纯装饰的慢速循环，减少动态设置下停着不转（® 本身照常显示）。
      const mm = gsap.matchMedia();
      mm.add(FINE_MOTION, () => {
        gsap.to("[data-hero-reg]", {
          rotate: 360,
          duration: 20,
          repeat: -1,
          ease: "none",
        });
        // 图纸 SVG 的公转：只在 Hero 可见时播放，滚走就停。
        if (use3D) return;
        const orbit = gsap.timeline({ paused: true });
        orbit.to("[data-blueprint-orbit]", { rotate: 360, svgOrigin: "200 200", duration: 48, repeat: -1, ease: "none" }, 0);
        orbit.to(
          "[data-blueprint-node]",
          { scale: 1.5, opacity: 0.5, transformOrigin: "50% 50%", duration: 1.6, yoyo: true, repeat: -1, ease: "sine.inOut", stagger: 0.5 },
          0
        );
        const watcher = ScrollTrigger.create({
          trigger: sectionRef.current,
          start: "top bottom",
          end: "bottom top",
          onToggle: (self) => (self.isActive ? orbit.play() : orbit.pause()),
        });
        if (watcher.isActive) orbit.play();
      });
      return () => mm.revert();
    },
    { scope: sectionRef, dependencies: [use3D], revertOnUpdate: true }
  );

  return (
    <section
      ref={sectionRef}
      className="snap-screen relative flex min-h-svh flex-col overflow-x-clip bg-paper md:h-svh md:overflow-hidden"
    >
      {/* 图纸网格背景 */}
      <div aria-hidden className="bg-blueprint absolute inset-0 opacity-70" />

      {/* 环境装饰：旋转刻度盘 + 呼吸十字 */}
      <AmbientSvg variant="dial" className="absolute bottom-[16%] left-[4%] hidden text-ink/25 md:block" />
      <AmbientSvg variant="crosshair" className="absolute top-[22%] left-[42%] hidden text-ink/30 md:block" />

      {/* 十字对位标记：手机窄屏隐藏，避免与短屏（390×664）细线与底栏文字重合 */}
      <span aria-hidden className="absolute left-6 top-24 hidden font-mono text-lg text-ink/40 md:inline">+</span>
      <span aria-hidden className="absolute right-6 top-24 hidden font-mono text-lg text-ink/40 md:inline">+</span>
      <span aria-hidden className="absolute bottom-24 left-6 hidden font-mono text-lg text-ink/40 md:inline">+</span>
      <span aria-hidden className="absolute bottom-24 right-6 hidden font-mono text-lg text-accent-text md:inline">+</span>

      {/* 3D 场景 / 静态替代：常驻 Hero，不做滚动淡出。WebGL 只对桌面端渲染，移动端统一用静态图纸 SVG */}
      <div
        className={`enter-fade pointer-events-none absolute inset-y-0 right-0 w-full ${use3D ? "" : "md:w-[55%]"}`}
        style={{ animationDelay: "1.14s" }}
      >
        {!use3D ? (
          <div className="h-full w-full p-16 opacity-25 md:opacity-60">
            <StaticBlueprint />
          </div>
        ) : (
          <Hero3D active={inView} />
        )}
      </div>

      {/* 左侧文案 */}
      <div className="relative z-10 mx-auto flex w-full max-w-site flex-1 flex-col justify-center px-5 pt-20 pb-8 md:px-8 md:pt-28 md:pb-16">
        <div data-hero-gridline className="enter-grow-x mb-5 h-px w-24 bg-accent md:mb-8" style={{ animationDelay: "0.68s" }} />

        <p className="mb-4 flex items-center gap-2 font-mono text-xs tracking-[0.35em] text-ink/60">
          HENU — STUDENT PLATFORM
          {/* 旋转的 ® 只是装饰，读屏跳过；10px 只留给这类读屏隐藏的拉丁装饰。 */}
          <span
            data-hero-reg
            aria-hidden
            className="inline-flex h-8 w-8 items-center justify-center rounded-full border border-ink/30 text-[10px] text-ink/60"
          >
            ®
          </span>
        </p>

        <div className="relative" style={{ perspective: "900px" }}>
          <h1 className="font-display text-[clamp(3.5rem,12vw,9rem)] leading-[0.95] font-bold tracking-tight">
            <span data-hero-line className="enter-flip block">HENUKIT</span>
            <span
              data-hero-line
              className="enter-flip mt-2 block text-[clamp(1.6rem,4.5vw,3.2rem)] font-medium"
              style={{ animationDelay: "0.14s" }}
            >
              保持联系，保持热爱
            </span>
          </h1>
          {/* 橙色块擦除 */}
          <span
            data-hero-wipe
            aria-hidden
            className="enter-wipe-x absolute inset-0 bg-accent"
            style={{ transform: "scaleX(0)", animationDelay: "0.84s" }}
          />
        </div>

        <p
          data-hero-line
          className="enter-flip mt-5 max-w-md text-sm leading-7 text-ink/70 md:mt-8 md:text-base"
          style={{ animationDelay: "0.28s" }}
        >
          资料库、智能刷题、美食榜、校园互助与求职雷达，
          五个模块，陪你处理校园日常。
        </p>

        <nav aria-label="常用功能" className="mt-5 w-full max-w-lg md:mt-7">
          <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
            {PRIMARY_ENTRIES.map((entry, index) => (
              <Link
                key={entry.href}
                href={entry.href}
                className={`inline-flex min-h-12 touch-manipulation items-center justify-center whitespace-nowrap border px-3 py-3 font-mono text-sm transition-[color,background-color,border-color,transform] duration-150 active:scale-[0.98] motion-reduce:active:scale-100 focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring ${index === 0 ? "border-ink bg-ink text-paper hover:border-accent hover:bg-accent hover:text-ink active:border-accent active:bg-accent active:text-ink" : "border-ink/30 bg-paper-raised text-ink hover:border-ink hover:bg-ink hover:text-paper active:border-ink active:bg-ink/5"}`}
              >
                {entry.label}
              </Link>
            ))}
            {isDesktop
              ? MORE_ENTRIES.map((entry) => (
                  <Link
                    key={entry.href}
                    href={entry.href}
                    className="inline-flex min-h-12 touch-manipulation items-center justify-center whitespace-nowrap border border-ink/30 bg-paper-raised px-3 py-3 font-mono text-sm text-ink transition-[color,background-color,border-color,transform] duration-150 active:scale-[0.98] motion-reduce:active:scale-100 hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring"
                  >
                    {entry.label}
                  </Link>
                ))
              : null}
          </div>

          {!isDesktop ? (
            <div className="mt-2">
              <button
                type="button"
                aria-expanded={moreOpen}
                aria-controls={HERO_MORE_ID}
                onClick={() => setMoreOpen((v) => !v)}
                className="inline-flex min-h-11 w-full touch-manipulation items-center justify-between border border-ink/25 bg-paper px-3 py-2 font-mono text-xs text-ink/75 transition-colors hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                <span>{moreOpen ? "收起更多入口" : "更多入口（期末范围 / 岗位）"}</span>
                <span aria-hidden className="text-sm text-accent-text">{moreOpen ? "−" : "+"}</span>
              </button>
              <DisclosurePanel id={HERO_MORE_ID} open={moreOpen} innerClassName="pt-2">
                <div className="grid grid-cols-2 gap-2">
                  {MORE_ENTRIES.map((entry) => (
                    <Link
                      key={entry.href}
                      href={entry.href}
                      className="inline-flex min-h-11 touch-manipulation items-center justify-center whitespace-nowrap border border-ink/30 bg-paper-raised px-3 py-2.5 font-mono text-sm text-ink transition-[color,background-color,border-color,transform] duration-150 active:scale-[0.98] motion-reduce:active:scale-100 hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring"
                    >
                      {entry.label}
                    </Link>
                  ))}
                </div>
              </DisclosurePanel>
            </div>
          ) : null}
        </nav>

        <div data-hero-gridline className="enter-grow-x mt-5 h-px w-full max-w-md bg-line md:mt-8" style={{ animationDelay: "0.74s" }} />
        {/* 首页首屏的完整声明（DESIGN_SYSTEM §16）；其余页面只在页脚放短版。 */}
        <p className="enter-fade mt-3 max-w-md text-xs leading-5 break-keep text-ink/60" style={{ animationDelay: "0.74s" }}>
          {SITE_STATEMENT_FULL}
        </p>
        <p className="mt-2 font-mono text-xs text-ink/60">
          <span className="tracking-[0.3em]">SCROLL</span> / 向下滚动查看模块 01—05
        </p>
      </div>

      {/* 底部 marquee：移动端用暖纸底以控制强调橙面积 ≤ 5%，桌面端保持强调橙条带 */}
      <div className="enter-slide-up relative z-10" style={{ animationDelay: "1.54s" }}>
        <Marquee items={MARQUEE_ITEMS} mobileTone="paper" />
      </div>
    </section>
  );
}
