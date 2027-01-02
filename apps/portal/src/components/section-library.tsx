"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { gsap, useGSAP, FINE_MOTION, ScrollTrigger } from "@/lib/gsap";
import SectionHeading from "@/components/ui/section-heading";
import MagneticButton from "@/components/ui/magnetic-button";
import TiltCard from "@/components/ui/tilt-card";
import AmbientSvg from "@/components/ui/ambient-svg";
import {
  fetchLibraryCourses,
  fetchLibraryMaterialCounts,
  formatPortalError,
  mockAllowed,
  portalErrorRequestId,
} from "@/lib/api/client";
import type { CourseSummary, MaterialType } from "@/lib/api/types";
import { STATIC_MATERIALS } from "@/lib/library/mock";
import { ErrorBanner } from "@/components/data-state";

const FEATURES = ["公开资料持续整理", "支持电子版教材分类", "按课程与类型检索"];

type LibraryCard = { id: string; code: string; title: string; meta: string; size: string };

/** 档案卡按真实资料类型统计；数量为 0 的类型不占位展示。 */
const CARD_DEFS = [
  { type: "handout", code: "HO", title: "复习讲义", meta: "知识点讲义 / 原文件下载", unit: "份" },
  { type: "exam", code: "EX", title: "往年真题", meta: "按课程归档 / 原文件下载", unit: "套" },
  { type: "slides", code: "SL", title: "课件", meta: "课程课件 / 原文件下载", unit: "份" },
  { type: "exercise", code: "PR", title: "题库练习", meta: "练习题与题库 / 原文件下载", unit: "份" },
  { type: "answer", code: "AN", title: "答案解析", meta: "答案与题解 / 原文件下载", unit: "份" },
  { type: "note", code: "NO", title: "笔记总结", meta: "公开学习笔记 / 原文件下载", unit: "份" },
  { type: "textbook", code: "TB", title: "电子版教材", meta: "按课程归档 / 原文件下载", unit: "本" },
] as const;

type TypeCounts = Record<MaterialType, number>;

function buildCards(byType: TypeCounts, courses: CourseSummary[]): LibraryCard[] {
  const cards: LibraryCard[] = [];
  for (const def of CARD_DEFS) {
    const count = byType[def.type];
    if (count > 0) {
      cards.push({
        id: def.type,
        code: def.code,
        title: def.title,
        meta: def.meta,
        size: `${count} ${def.unit}`,
      });
    }
  }
  if (courses.length > 0) {
    cards.push({
      id: "CU",
      code: "CU",
      title: "课程归档",
      meta: "按科目浏览 / 原文件下载",
      size: `${courses.length} 门`,
    });
  }
  return cards;
}

/** 开发环境的静态资料按同一口径计数。 */
function countByType(materials: ReadonlyArray<{ type: string }>): TypeCounts {
  return Object.fromEntries(
    CARD_DEFS.map((def) => [def.type, materials.filter((m) => m.type === def.type).length])
  ) as TypeCounts;
}

export default function SectionLibrary() {
  const sectionRef = useRef<HTMLElement>(null);
  const trackRef = useRef<HTMLDivElement>(null);
  const [counts, setCounts] = useState<TypeCounts | null>(null);
  const [totalCount, setTotalCount] = useState<number | null>(null);
  const [courses, setCourses] = useState<CourseSummary[] | null>(null);
  const [error, setError] = useState<{ message: string; requestId: string | null } | null>(null);
  const [courseError, setCourseError] = useState<{ message: string; requestId: string | null } | null>(null);
  const countsRequest = useRef(0);
  const coursesRequest = useRef(0);

  const readCourses = useCallback((request: number) => {
    void fetchLibraryCourses()
      .then((response) => {
        if (coursesRequest.current !== request) return;
        setCourses(response?.courses ?? []);
      })
      .catch((e: unknown) => {
        if (coursesRequest.current !== request) return;
        setCourses([]);
        setCourseError({
          message: "课程归档暂时不可用，资料类型仍可浏览，请稍后重试。",
          requestId: portalErrorRequestId(e),
        });
      });
  }, []);

  const load = useCallback(() => {
    const countsRead = ++countsRequest.current;
    const coursesRead = ++coursesRequest.current;
    setCounts(null);
    setTotalCount(null);
    setCourses(null);
    setError(null);
    setCourseError(null);

    if (mockAllowed) {
      setCounts(countByType(STATIC_MATERIALS));
      setTotalCount(STATIC_MATERIALS.length);
      setCourses([]);
      return;
    }

    // These are independent homepage capabilities. A slow compatibility course read
    // must not hold the type-count cards (or the practice entry) hostage.
    void fetchLibraryMaterialCounts()
      .then(({ counts: nextCounts }) => {
        if (countsRequest.current !== countsRead) return;
        setCounts(nextCounts.byType);
        setTotalCount(nextCounts.materialCount);
      })
      .catch((e: unknown) => {
        if (countsRequest.current !== countsRead) return;
        // Never turn an unavailable count into a convincing zero.
        setCounts(null);
        setError({ message: formatPortalError(e), requestId: portalErrorRequestId(e) });
      });

    readCourses(coursesRead);
  }, [readCourses]);

  const cards = counts ? buildCards(counts, courses ?? []) : null;
  const retryCourses = useCallback(() => {
    setCourses(null);
    setCourseError(null);
    readCourses(++coursesRequest.current);
  }, [readCourses]);

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0);
    return () => window.clearTimeout(timer);
  }, [load]);

  useGSAP(
    () => {
      const mm = gsap.matchMedia();
      mm.add(FINE_MOTION, () => {
        const track = trackRef.current;
        const cards = gsap.utils.toArray<HTMLElement>("[data-lib-card]");
        if (!track || cards.length === 0) return;
        // 进入视觉中心后自动播放：卡片依次入场 → 缓慢往返巡检（非线性、循环）
        const entrance = gsap.from(cards, {
          x: 140,
          opacity: 0,
          duration: 0.8,
          ease: "power3.out",
          stagger: 0.1,
          paused: true,
        });
        const sweep = gsap.to(track, {
          x: () =>
            -Math.max(
              0,
              track.scrollWidth - (track.parentElement?.clientWidth ?? 0)
            ),
          duration: 9,
          ease: "sine.inOut",
          yoyo: true,
          repeat: -1,
          repeatDelay: 1.4,
          paused: true,
        });
        const play = () => {
          entrance.restart();
          sweep.restart();
        };
        ScrollTrigger.create({
          trigger: sectionRef.current,
          start: "top 60%",
          onEnter: play,
          onEnterBack: play,
        });
      });
      return () => mm.revert();
    },
    { scope: sectionRef, dependencies: [cards, error], revertOnUpdate: true }
  );

  return (
    <section
      ref={sectionRef}
      className="snap-screen relative scroll-mt-16 border-t border-line bg-paper"
    >
      <div className="mx-auto flex max-w-site flex-col justify-center px-5 pt-20 pb-14 md:min-h-svh md:px-8 md:py-24">
        <div className="grid gap-6 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] md:items-end md:gap-8">
          <div>
            <SectionHeading index="01" en="LIBRARY" title="资料库" />
            <p className="mt-4 max-w-md text-sm leading-7 text-ink/70 md:mt-5">
              复习讲义、往年真题、课程课件和公开学习笔记，
              按课程与资料类型归档。
            </p>
          </div>
          <div className="md:justify-self-end">
            <ul className="hidden space-y-2 font-mono text-xs text-ink/60 md:block">
              {FEATURES.map((f) => (
                <li key={f}>
                  <span aria-hidden className="mr-2 text-accent-text">+</span>
                  {f}
                </li>
              ))}
            </ul>
            <div className="flex flex-wrap items-center gap-4 md:mt-6">
              <MagneticButton href="/library">
                进入模块
              </MagneticButton>
              <Link
                href="/exam-scope"
                className="hidden min-h-11 items-center border-b border-ink/40 font-mono text-xs font-medium text-accent-text transition-colors hover:border-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring md:inline-flex"
              >
                期末范围墙 · 查范围 / 投稿 →
              </Link>
            </div>
          </div>
        </div>

        {/* 档案卡轨道：自动循环巡检；reduced-motion 时回退为手动横滚 */}
        <div className="lib-track-wrap relative mt-8 overflow-hidden md:mt-12">
          {error ? (
            <ErrorBanner message={error.message} requestId={error.requestId} onRetry={load} />
          ) : (
            <>
              {courseError ? (
                <ErrorBanner
                  message={courseError.message}
                  requestId={courseError.requestId}
                  onRetry={retryCourses}
                  className="mb-5"
                />
              ) : null}
              <div
                ref={trackRef}
                className="flex w-max gap-5 py-2 will-change-transform"
              >
              {cards === null
                ? // 加载占位：保持整屏布局稳定，不展示虚构数字
                  [0, 1, 2].map((i) => (
                    <div key={i} className="shrink-0">
                      <div className="flex h-56 w-48 flex-col justify-between border border-ink/20 bg-paper-raised p-5 md:h-72 md:w-56">
                        <div className="flex items-start justify-between">
                          <span aria-hidden className="font-mono text-xs text-ink/30">--</span>
                          <span aria-hidden className="font-mono text-xs text-ink/20">+</span>
                        </div>
                        <div>
                          <div className="h-5 w-24 animate-pulse bg-ink/10" />
                          <div className="mt-3 h-3 w-40 animate-pulse bg-ink/10" />
                          <div className="mt-2 h-3 w-28 animate-pulse bg-ink/10" />
                        </div>
                      </div>
                    </div>
                  ))
                : cards.map((card) => (
                    <div key={card.id} data-lib-card className="shrink-0">
                      <TiltCard>
                        <article className="flex h-56 w-48 flex-col justify-between border border-ink/20 bg-paper-raised p-5 md:h-72 md:w-56">
                          {/* 缩写只作装饰：卡片的主标记是下方的中文类型名。 */}
                          <div className="flex items-start justify-between font-mono text-xs text-ink/30">
                            <span aria-hidden>{card.code}</span>
                            <span aria-hidden>+</span>
                          </div>
                          <div>
                            <h3 className="font-display text-2xl font-bold">{card.title}</h3>
                            <p className="mt-3 border-t border-line pt-3 font-mono text-xs leading-5 text-ink/60">
                              {card.meta}
                              <br />
                              收录 {card.size}
                            </p>
                          </div>
                        </article>
                      </TiltCard>
                    </div>
                  ))}
              {cards !== null && cards.length > 0 ? (
                <div data-lib-card className="shrink-0">
                  <div className="flex h-56 w-36 items-center justify-center border border-dashed border-ink/30 font-mono text-xs text-ink/60 md:h-72 md:w-40">
                    持续收录中…
                  </div>
                </div>
              ) : null}
              </div>
            </>
          )}
        </div>

        <div className="mt-8 hidden md:block">
          <div className="mb-4 flex items-center justify-between">
            <p className="font-mono text-xs text-ink/60">
              <span className="tracking-[0.3em]">AUTO-SCAN</span> / 档案卡循环巡检中
            </p>
            {/* 失败时只由上方 ErrorBanner 说明，这里不再叠一个状态。 */}
            {error ? null : (
              <p className="font-mono text-xs text-ink/60">
                {totalCount === null ? "加载中…" : `已收录 ${totalCount} 份`}
              </p>
            )}
          </div>
          <AmbientSvg variant="flow" className="text-ink/30" />
        </div>
      </div>
    </section>
  );
}
