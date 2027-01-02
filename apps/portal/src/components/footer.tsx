"use client";

import Link from "next/link";
import { useRef } from "react";
import { gsap, useGSAP, FINE_MOTION, isOnScreen } from "@/lib/gsap";
import AmbientSvg from "@/components/ui/ambient-svg";
import LegalNotice from "@/components/legal-notice";

const LINKS = [
  { index: "01", label: "资料库", href: "/library" },
  { index: "02", label: "智能刷题", href: "/practice" },
  { index: "03", label: "美食榜", href: "/food" },
  { index: "04", label: "互助平台", href: "/campus" },
  { index: "05", label: "求职雷达", href: "/career" },
];

export default function Footer({ copyrightYear }: { copyrightYear: number }) {
  const sectionRef = useRef<HTMLElement>(null);
  const giantRef = useRef<HTMLParagraphElement>(null);

  useGSAP(
    () => {
      const mm = gsap.matchMedia();
      mm.add(FINE_MOTION, () => {
        // 从中间位置加载、页脚已经在视口里：巨型字和底栏是服务端画好的，
        // 不再藏起来重播入场（#557）；下面的水平视差照常。
        const entrance = !isOnScreen(sectionRef.current);
        // 巨型字进入揭示（接近视窗中部时开始，可重播）
        if (entrance) {
          gsap.from(giantRef.current, {
            y: 80,
            opacity: 0,
            duration: 1,
            ease: "power3.out",
            scrollTrigger: {
              trigger: sectionRef.current,
              start: "top 60%",
              toggleActions: "play none none reverse",
            },
          });
        }
        // 巨型字水平视差（位置联动，贯穿 Footer 过场全程）
        gsap.fromTo(
          giantRef.current,
          { x: "4%" },
          {
            x: "-4%",
            ease: "none",
            scrollTrigger: {
              trigger: sectionRef.current,
              start: "top bottom",
              end: "bottom top",
              scrub: 1,
            },
          }
        );
        if (entrance) {
          gsap.from("[data-footer-bottom]", {
            y: 24,
            opacity: 0,
            duration: 0.7,
            ease: "power3.out",
            scrollTrigger: {
              trigger: sectionRef.current,
              start: "top 55%",
              toggleActions: "play none none reverse",
            },
          });
        }
      });
      return () => mm.revert();
    },
    { scope: sectionRef }
  );

  return (
    <footer
      ref={sectionRef}
      className="snap-screen relative scroll-mt-16 overflow-hidden border-t border-line bg-paper"
    >
      {/* 环境装饰：背景刻度盘 */}
      <AmbientSvg
        variant="dial"
        className="absolute -right-10 top-1/2 hidden -translate-y-1/2 text-ink/20 md:block"
      />

      <div className="mx-auto flex max-w-site flex-col px-5 pt-20 md:min-h-svh md:px-8 md:pt-24">
        <div className="flex flex-1 items-center">
          <p
            ref={giantRef}
            data-footer-giant
            aria-hidden
            className="text-outline mb-6 font-display text-[clamp(2.5rem,10vw,10rem)] leading-none font-bold whitespace-nowrap select-none md:mb-0"
          >
            KEEP IN TOUCH
          </p>
        </div>

        <AmbientSvg variant="flow" className="mb-8 hidden text-ink/30 md:block" />

        <div data-footer-bottom className="border-t border-line py-8">
          <div className="flex flex-col justify-between gap-8 md:flex-row md:items-center">
            <p className="font-display text-xl font-bold">
              henukit<span className="text-accent">®</span>
            </p>
            {/* 链接撑到 44px 高，折行时上下两行的点击区紧挨着而不重叠；下划线挂在里层 span 上，仍贴着文字。 */}
            <nav aria-label="模块导航" className="flex flex-wrap gap-x-8">
              {LINKS.map((link) => (
                <Link
                  key={link.href}
                  href={link.href}
                  className="group inline-flex min-h-11 items-center font-mono text-xs text-ink/70 transition-colors hover:text-ink"
                >
                  <span className="relative">
                    <span className="mr-1.5 tracking-widest text-accent-text">{link.index}</span>
                    {link.label}
                    <span
                      aria-hidden
                      className="absolute inset-x-0 -bottom-1 h-px origin-left scale-x-0 bg-accent transition-transform duration-300 group-hover:scale-x-100"
                    />
                  </span>
                </Link>
              ))}
            </nav>
            <p className="font-mono text-xs tracking-widest text-ink/60">
              © {copyrightYear} henukit
            </p>
          </div>
          <LegalNotice className="mt-6 border-t border-line pt-4" />
        </div>
      </div>
    </footer>
  );
}
