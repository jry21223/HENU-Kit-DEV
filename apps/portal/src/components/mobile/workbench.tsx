"use client";
import Link from "next/link";
import { useEffect, useRef, useSyncExternalStore, type ReactNode } from "react";
import SiteFooter from "@/components/site-footer";
import { modules, lastModule } from "./modules";
import { useMobile, MyPanel } from "./navigation";

// Timing and returnSettle from henu-home-flip-preview.html (Taylor Chen, MIT).
function scheduleFlips(grid: HTMLElement) {
  const cards = Array.from(grid.querySelectorAll<HTMLElement>("[data-paper]"));
  const motion = matchMedia("(prefers-reduced-motion: reduce)");
  const timers = new Set<number>();
  function later(fn: () => void, ms: number) {
    const timer = window.setTimeout(() => {
      timers.delete(timer);
      fn();
    }, ms);
    timers.add(timer);
  }
  function flip(card: HTMLElement) {
    const direction = Math.random() < 0.5 ? -1 : 1;
    card.style.setProperty(
      "--flip-x",
      direction * (1 + Math.random() * 2) + "px",
    );
    card.style.setProperty(
      "--flip-z",
      direction * (0.25 + Math.random() * 0.5) + "deg",
    );
    card.style.setProperty("--flip-lift", -(1 + Math.random() * 3) + "px");
    card.dataset.paper = "flip";
    later(
      () => {
        card.dataset.paper = "settling";
        later(() => {
          card.dataset.paper = "";
        }, 880);
      },
      880 + 1500 + Math.random() * 900,
    );
  }
  function schedule(first: boolean) {
    later(
      () => {
        const pool = cards.slice();
        flip(pool.splice(Math.floor(Math.random() * pool.length), 1)[0]);
        if (Math.random() < 0.2)
          later(
            () => flip(pool[Math.floor(Math.random() * pool.length)]),
            520 + Math.random() * 280,
          );
        schedule(false);
      },
      first ? 18000 + Math.random() * 10000 : 35000 + Math.random() * 35000,
    );
  }
  function stop() {
    timers.forEach((id) => clearTimeout(id));
    timers.clear();
    cards.forEach((card) => {
      card.dataset.paper = "";
    });
  }
  function sync() {
    stop();
    if (!motion.matches && !document.hidden) schedule(true);
  }
  motion.addEventListener("change", sync);
  document.addEventListener("visibilitychange", sync);
  sync();
  return () => {
    stop();
    motion.removeEventListener("change", sync);
    document.removeEventListener("visibilitychange", sync);
  };
}

function subscribe(fn: () => void) {
  window.addEventListener("storage", fn);
  return () => window.removeEventListener("storage", fn);
}

function Workbench({ live }: { live: boolean }) {
  const grid = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const last = useSyncExternalStore(subscribe, lastModule, () => modules[1]);
  useEffect(() => live ? scheduleFlips(grid.current!) : undefined, [live]);
  useEffect(() => {
    if (!live) return;
    const element = canvas.current!;
    let cancelled = false,
      stop: (() => void) | undefined;
    void import("./orange-run").then(({ startTrack }) => {
      if (!cancelled) stop = startTrack(element);
    });
    return () => {
      cancelled = true;
      stop?.();
    };
  }, [live]);
  return (
    <>
      <main className="kit-work">
        <header className="kit-brand">
          <strong>HENU  KIT</strong>
          <MyPanel menu />
        </header>
        <h1>继续上次的工作</h1>
        <div className="kit-grid" ref={grid}>
          <Link href={last.href} className="kit-primary">
            <strong>{last.title}</strong>
            <span className="kit-band">
              继续打开<span aria-hidden>→</span>
            </span>
          </Link>
          {modules
            .filter((item) => item.href !== "/practice")
            .map(({ title, href, description }) => (
              <Link key={href} href={href} data-paper="" aria-label={title}>
                <span className="kit-turn">
                  <span className="kit-face" aria-hidden>
                    <strong>
                      {title}
                      <span>→</span>
                    </strong>
                  </span>
                  <span className="kit-face kit-note" aria-hidden>
                    <strong>{title}</strong>
                    {description}
                  </span>
                </span>
              </Link>
            ))}
        </div>
        <button type="button" className="kit-track" aria-label="双击橙子跑道触发彩蛋">
          <canvas aria-hidden ref={canvas} />
        </button>
      </main>
      <SiteFooter />
    </>
  );
}
export default function ResponsiveHome({ children }: { children: ReactNode }) {
  // Static HTML cannot know the viewport. CSS chooses the first frame, then
  // React unmounts the inactive surface without remounting the selected one.
  const mobile = useMobile();
  return <>
    {mobile !== true && children}
    {mobile !== false && <div className={mobile === null ? "kit-first" : "contents"}>
      <Workbench live={mobile === true} />
    </div>}
  </>;
}
