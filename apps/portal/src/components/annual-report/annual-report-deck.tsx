"use client";

import React, { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import Link from "next/link";
import {
  ANNUAL_REPORT_SITE,
  POSTER_ASSETS,
  REPORT_SLIDES,
} from "@/data/annual-report-2026";
import {
  SlideCocreation,
  SlideCover,
  SlideDownloads,
  SlideLibrary,
  SlidePersonalShare,
  SlideQuizcraft,
  SlideTraffic,
} from "./report-slides";

const SLIDE_COUNT = REPORT_SLIDES.length;
const DARK_SLIDE_INDICES = new Set<number>([0, 4]);
const WHEEL_COOLDOWN_MS = 650;
const TOUCH_THRESHOLD_PX = 48;

function clampIndex(idx: number): number {
  return Math.max(0, Math.min(SLIDE_COUNT - 1, idx));
}

function parseSlideIndexFromLocation(): number {
  if (typeof window === "undefined") return 0;
  const hash = window.location.hash.replace(/^#(?:slide-)?/, "");
  if (hash) {
    const parsed = Number.parseInt(hash, 10);
    if (Number.isFinite(parsed) && parsed >= 1 && parsed <= SLIDE_COUNT) {
      return parsed - 1;
    }
    const byId = REPORT_SLIDES.findIndex((s) => s.id === hash);
    if (byId >= 0) return byId;
  }
  const params = new URLSearchParams(window.location.search);
  const querySlide = params.get("slide");
  if (querySlide) {
    const parsed = Number.parseInt(querySlide, 10);
    if (Number.isFinite(parsed) && parsed >= 1 && parsed <= SLIDE_COUNT) {
      return parsed - 1;
    }
  }
  return 0;
}

const slideListeners = new Set<() => void>();

function subscribeSlideIndex(onStoreChange: () => void): () => void {
  slideListeners.add(onStoreChange);
  window.addEventListener("hashchange", onStoreChange);
  window.addEventListener("popstate", onStoreChange);
  return () => {
    slideListeners.delete(onStoreChange);
    window.removeEventListener("hashchange", onStoreChange);
    window.removeEventListener("popstate", onStoreChange);
  };
}

function notifySlideListeners() {
  slideListeners.forEach((listener) => listener());
}

function setSlideLocation(nextIndex: number) {
  const clamped = clampIndex(nextIndex);
  const current = parseSlideIndexFromLocation();
  if (clamped === current) return;
  const numberStr = REPORT_SLIDES[clamped].number;
  const url = `${window.location.pathname}#${numberStr}`;
  window.history.replaceState(null, "", url);
  notifySlideListeners();
}

export default function AnnualReportDeck() {
  // useSyncExternalStore keeps SSR deterministic at slide 0 while syncing
  // ?slide=N or #0N cleanly after hydration without cascading effect setState.
  const activeIndex = useSyncExternalStore(
    subscribeSlideIndex,
    parseSlideIndexFromLocation,
    () => 0
  );
  const [downloadingPosters, setDownloadingPosters] = useState<boolean>(false);
  const lastWheelAtRef = useRef<number>(0);
  const touchStartRef = useRef<{ x: number; y: number } | null>(null);
  const stageRef = useRef<HTMLDivElement | null>(null);

  const goTo = useCallback((nextIndex: number) => {
    setSlideLocation(nextIndex);
  }, []);

  const goNext = useCallback(() => {
    setSlideLocation(parseSlideIndexFromLocation() + 1);
  }, []);

  const goPrev = useCallback(() => {
    setSlideLocation(parseSlideIndexFromLocation() - 1);
  }, []);

  // Keyboard navigation: arrows, PageUp/Down, Space, Home/End, digits 1-7
  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.isContentEditable)
      ) {
        return;
      }

      switch (event.key) {
        case "ArrowDown":
        case "ArrowRight":
        case "PageDown":
          event.preventDefault();
          goNext();
          break;
        case "ArrowUp":
        case "ArrowLeft":
        case "PageUp":
          event.preventDefault();
          goPrev();
          break;
        case " ":
          if (target?.tagName !== "BUTTON" && target?.tagName !== "A") {
            event.preventDefault();
            goNext();
          }
          break;
        case "Home":
          event.preventDefault();
          goTo(0);
          break;
        case "End":
          event.preventDefault();
          goTo(SLIDE_COUNT - 1);
          break;
        default:
          if (/^[1-7]$/.test(event.key)) {
            event.preventDefault();
            goTo(Number.parseInt(event.key, 10) - 1);
          }
          break;
      }
    };

    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [goNext, goPrev, goTo]);

  // Wheel navigation with burst cooldown (respects internal scroll if active slide overflows)
  const handleWheel = useCallback(
    (event: React.WheelEvent<HTMLDivElement>) => {
      const absY = Math.abs(event.deltaY);
      const absX = Math.abs(event.deltaX);
      const delta = absY >= absX ? event.deltaY : event.deltaX;
      if (Math.abs(delta) < 18) return;

      const activeSlideEl = stageRef.current?.querySelector<HTMLElement>(
        '[data-active-slide="true"] > section'
      );
      if (activeSlideEl && absY >= absX) {
        const canScrollDown =
          activeSlideEl.scrollTop + activeSlideEl.clientHeight <
          activeSlideEl.scrollHeight - 4;
        const canScrollUp = activeSlideEl.scrollTop > 4;
        if (delta > 0 && canScrollDown) return;
        if (delta < 0 && canScrollUp) return;
      }

      const now = Date.now();
      if (now - lastWheelAtRef.current < WHEEL_COOLDOWN_MS) return;
      lastWheelAtRef.current = now;

      if (delta > 0) {
        goNext();
      } else {
        goPrev();
      }
    },
    [goNext, goPrev]
  );

  // Touch swipe navigation (vertical or horizontal)
  const handleTouchStart = useCallback((event: React.TouchEvent<HTMLDivElement>) => {
    const touch = event.touches[0];
    if (!touch) return;
    touchStartRef.current = { x: touch.clientX, y: touch.clientY };
  }, []);

  const handleTouchEnd = useCallback(
    (event: React.TouchEvent<HTMLDivElement>) => {
      const start = touchStartRef.current;
      touchStartRef.current = null;
      const touch = event.changedTouches[0];
      if (!start || !touch) return;

      const dx = touch.clientX - start.x;
      const dy = touch.clientY - start.y;
      const absX = Math.abs(dx);
      const absY = Math.abs(dy);

      if (Math.max(absX, absY) < TOUCH_THRESHOLD_PX) return;

      if (absY >= absX) {
        const activeSlideEl = stageRef.current?.querySelector<HTMLElement>(
          '[data-active-slide="true"] > section'
        );
        if (activeSlideEl) {
          const canScrollDown =
            activeSlideEl.scrollTop + activeSlideEl.clientHeight <
            activeSlideEl.scrollHeight - 4;
          const canScrollUp = activeSlideEl.scrollTop > 4;
          if (dy < 0 && canScrollDown) return;
          if (dy > 0 && canScrollUp) return;
        }
        if (dy < 0) goNext();
        else goPrev();
      } else {
        if (dx < 0) goNext();
        else goPrev();
      }
    },
    [goNext, goPrev]
  );

  const handleDownloadAllPosters = useCallback(() => {
    if (downloadingPosters) return;
    setDownloadingPosters(true);
    POSTER_ASSETS.forEach((poster, idx) => {
      window.setTimeout(() => {
        const link = document.createElement("a");
        link.href = poster.href;
        link.download = poster.filename;
        link.rel = "noopener";
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
        if (idx === POSTER_ASSETS.length - 1) {
          window.setTimeout(() => setDownloadingPosters(false), 600);
        }
      }, idx * 240);
    });
  }, [downloadingPosters]);

  const isDark = DARK_SLIDE_INDICES.has(activeIndex);
  const progressPct = ((activeIndex + 1) / SLIDE_COUNT) * 100;
  const activeSlideMeta = REPORT_SLIDES[activeIndex];

  const slides: React.ReactNode[] = [
    <SlideCover key="cover" onStart={() => goTo(1)} />,
    <SlideTraffic key="traffic" />,
    <SlideLibrary key="library" />,
    <SlideDownloads key="downloads" />,
    <SlideQuizcraft key="quizcraft" />,
    <SlideCocreation key="cocreation" />,
    <SlidePersonalShare
      key="personal"
      onDownloadAllPosters={handleDownloadAllPosters}
      downloadingPosters={downloadingPosters}
    />,
  ];

  return (
    <main
      ref={stageRef}
      onWheel={handleWheel}
      onTouchStart={handleTouchStart}
      onTouchEnd={handleTouchEnd}
      className="relative h-dvh w-full overflow-hidden bg-ink"
    >
      {/* Slim international-orange progress rail */}
      <div
        aria-hidden="true"
        className="fixed left-0 right-0 top-0 z-40 h-[3px] bg-ink/15"
      >
        <div
          style={{ width: `${progressPct}%` }}
          className="h-full bg-accent transition-[width] duration-300 ease-out motion-reduce:transition-none"
        />
      </div>

      {/* Fixed Swiss Top Bar */}
      <header
        className={`fixed left-0 right-0 top-[3px] z-30 border-b backdrop-blur-xs transition-colors duration-200 ${
          isDark
            ? "border-line-dark bg-ink/88 text-paper"
            : "border-line bg-paper/92 text-ink"
        }`}
      >
        <div className="mx-auto flex h-13 w-full max-w-site items-center justify-between px-4 md:px-10">
          <div className="flex items-center gap-3">
            <Link
              href="/"
              className={`inline-flex min-h-11 items-center gap-2 font-mono text-xs font-semibold transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring ${
                isDark
                  ? "text-paper hover:text-accent"
                  : "text-ink hover:text-accent-text"
              }`}
            >
              <span aria-hidden="true">←</span>
              <span className="tracking-widest">HENU KIT</span>
            </Link>
            <span
              aria-hidden="true"
              className={`hidden h-3.5 w-px sm:inline-block ${
                isDark ? "bg-paper/25" : "bg-ink/20"
              }`}
            />
            <span
              className={`hidden font-mono text-xs sm:inline ${
                isDark ? "text-paper/70" : "text-ink/65"
              }`}
            >
              2026 年度报告 · {activeSlideMeta.label}
            </span>
          </div>

          <div className="flex items-center gap-3">
            <span
              aria-live="polite"
              className={`font-mono text-xs font-semibold tabular-nums tracking-widest ${
                isDark ? "text-accent" : "text-accent-text"
              }`}
            >
              {activeSlideMeta.number} / 0{SLIDE_COUNT}
            </span>
            <button
              type="button"
              onClick={() => goTo(SLIDE_COUNT - 1)}
              className={`inline-flex min-h-11 cursor-pointer items-center border px-3 py-1.5 font-mono text-xs font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring ${
                isDark
                  ? "border-paper/30 text-paper hover:border-accent hover:bg-accent hover:text-ink"
                  : "border-ink/25 text-ink hover:border-ink hover:bg-ink hover:text-paper"
              }`}
            >
              海报分享
            </button>
          </div>
        </div>
      </header>

      {/* Active Slide Viewport Stage */}
      <div className="relative h-full w-full">
        {slides.map((slide, index) => {
          const isActive = index === activeIndex;
          return (
            <div
              key={REPORT_SLIDES[index].id}
              data-slide-index={index + 1}
              data-active-slide={isActive ? "true" : "false"}
              aria-hidden={!isActive}
              className={`absolute inset-0 h-full w-full transition-opacity duration-300 ease-out motion-reduce:transition-none ${
                isActive
                  ? "pointer-events-auto z-10 opacity-100"
                  : "pointer-events-none z-0 opacity-0"
              }`}
            >
              {slide}
            </div>
          );
        })}
      </div>

      {/* Fixed Bottom Jump Navigation & Arrow Controls */}
      <nav
        aria-label="年度报告页面导航"
        className={`fixed bottom-0 left-0 right-0 z-30 border-t backdrop-blur-xs transition-colors duration-200 pb-safe ${
          isDark
            ? "border-line-dark bg-ink/90 text-paper"
            : "border-line bg-paper/94 text-ink"
        }`}
      >
        <div className="mx-auto flex h-13 w-full max-w-site items-center justify-between gap-1.5 px-3 md:px-10">
          {/* Jump pills 01..07 */}
          <div className="scrollbar-none flex items-center gap-0.5 overflow-x-auto sm:gap-1">
            {REPORT_SLIDES.map((slide, idx) => {
              const selected = idx === activeIndex;
              return (
                <button
                  key={slide.id}
                  type="button"
                  onClick={() => goTo(idx)}
                  aria-current={selected ? "step" : undefined}
                  aria-label={`跳至第 ${slide.number} 页：${slide.label}`}
                  className={`inline-flex min-h-11 min-w-8 cursor-pointer items-center justify-center gap-1.5 border px-1.5 font-mono text-xs tabular-nums transition-colors focus-visible:outline-2 focus-visible:outline-offset-[-3px] focus-visible:outline-focus-ring sm:min-w-10 sm:px-2.5 ${
                    selected
                      ? "border-accent bg-accent font-bold text-ink"
                      : isDark
                        ? "border-transparent text-paper/70 hover:border-paper/30 hover:text-paper"
                        : "border-transparent text-ink/65 hover:border-ink/25 hover:text-ink"
                  }`}
                >
                  <span>{slide.number}</span>
                  <span className="hidden lg:inline">{slide.shortTitle}</span>
                </button>
              );
            })}
          </div>

          {/* Prev / Next Controls */}
          <div className="flex shrink-0 items-center gap-1.5">
            <span
              className={`mr-2 hidden font-mono text-xs md:inline ${
                isDark ? "text-paper/60" : "text-ink/60"
              }`}
            >
              {ANNUAL_REPORT_SITE}
            </span>
            <button
              type="button"
              onClick={goPrev}
              disabled={activeIndex === 0}
              aria-label="上一页"
              className={`inline-flex min-h-11 min-w-11 cursor-pointer items-center justify-center border font-mono text-sm transition-colors disabled:cursor-not-allowed disabled:opacity-35 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring ${
                isDark
                  ? "border-paper/30 text-paper hover:border-accent hover:bg-accent hover:text-ink"
                  : "border-ink/25 text-ink hover:border-ink hover:bg-ink hover:text-paper"
              }`}
            >
              ↑
            </button>
            <button
              type="button"
              onClick={goNext}
              disabled={activeIndex === SLIDE_COUNT - 1}
              aria-label="下一页"
              className={`inline-flex min-h-11 min-w-11 cursor-pointer items-center justify-center border font-mono text-sm transition-colors disabled:cursor-not-allowed disabled:opacity-35 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring ${
                isDark
                  ? "border-accent bg-accent font-bold text-ink hover:border-paper hover:bg-paper"
                  : "border-ink bg-ink font-bold text-paper hover:border-accent hover:bg-accent hover:text-ink"
              }`}
            >
              ↓
            </button>
          </div>
        </div>
      </nav>
    </main>
  );
}
