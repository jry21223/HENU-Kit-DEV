"use client";

import { useEffect } from "react";

const proximityRatio = 0.075;
const proximityCapPx = 72;
const idleMs = 220;
const settleDurationMs = 180;

/** Offer a small correction after native wheel scrolling has stopped. */
export default function HomeEdgeSettle() {
  useEffect(() => {
    const desktop = window.matchMedia(
      "(min-width: 768px) and (pointer: fine) and (prefers-reduced-motion: no-preference)"
    );
    let timer: ReturnType<typeof setTimeout> | undefined;
    let frame: number | undefined;
    let start = 0;
    let last = window.scrollY;
    let direction = 0;

    function cancelMotion() {
      if (frame !== undefined) cancelAnimationFrame(frame);
      frame = undefined;
    }

    function reset() {
      cancelMotion();
      clearTimeout(timer);
      timer = undefined;
      direction = 0;
    }

    function settle() {
      const y = window.scrollY;
      const approach = direction;
      const from = start;
      reset();
      if (!desktop.matches || (y - from) * approach <= 0) return;

      const sections = document.querySelectorAll<HTMLElement>(
        "main[data-home-proximity-snap] > .snap-screen:not(:first-child)"
      );
      const maxY = document.documentElement.scrollHeight - window.innerHeight;
      const proximityPx = Math.min(proximityCapPx, window.innerHeight * proximityRatio);
      let correction = 0;
      for (const section of sections) {
        const top = Math.round(section.getBoundingClientRect().top + y);
        const gap = top - y;
        if (gap * approach > 0 && Math.abs(gap) <= proximityPx && top <= maxY &&
          (!correction || Math.abs(gap) < Math.abs(correction))) {
          correction = gap;
        }
      }
      if (!correction) return;
      const started = performance.now();
      let appliedY = y;
      const advance = (now: number) => {
        // A native scroll may already have happened before its input callback.
        if (Math.abs(window.scrollY - appliedY) > 2) {
          frame = undefined;
          return;
        }
        const t = Math.min(1, (now - started) / settleDurationMs);
        const easeOut = 1 - (1 - t) ** 2;
        appliedY = Math.round(y + correction * easeOut);
        window.scrollTo({ top: appliedY, behavior: "instant" });
        frame = t < 1 ? requestAnimationFrame(advance) : undefined;
      };
      frame = requestAnimationFrame(advance);
    }

    function schedule() {
      clearTimeout(timer);
      timer = setTimeout(settle, idleMs);
    }

    function onWheel(event: WheelEvent) {
      cancelMotion();
      if (!desktop.matches || event.ctrlKey || event.shiftKey ||
          Math.abs(event.deltaY) <= Math.abs(event.deltaX)) {
        reset();
        return;
      }
      const nextDirection = Math.sign(event.deltaY);
      if (nextDirection !== direction) {
        // WebKit may already expose the moved viewport in the wheel callback.
        start = last;
      }
      direction = nextDirection;
      schedule();
    }

    function onScroll() {
      const y = window.scrollY;
      const delta = y - last;
      last = y;
      if (!direction) return;
      if (delta * direction < 0) {
        reset();
        return;
      }
      schedule();
    }

    window.addEventListener("wheel", onWheel, { passive: true, capture: true });
    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("keydown", reset, true);
    window.addEventListener("touchstart", reset, { passive: true, capture: true });
    window.addEventListener("pointerdown", reset, { passive: true, capture: true });
    desktop.addEventListener("change", reset);
    return () => {
      reset();
      window.removeEventListener("wheel", onWheel, true);
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("keydown", reset, true);
      window.removeEventListener("touchstart", reset, true);
      window.removeEventListener("pointerdown", reset, true);
      desktop.removeEventListener("change", reset);
    };
  }, []);

  return null;
}
