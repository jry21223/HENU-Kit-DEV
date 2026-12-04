"use client";

import { useEffect } from "react";

const proximityPx = 24;
const settleMs = 140;

/** Offer a small correction after native wheel scrolling has stopped. */
export default function HomeEdgeSettle() {
  useEffect(() => {
    const desktop = window.matchMedia(
      "(min-width: 768px) and (pointer: fine) and (prefers-reduced-motion: no-preference)"
    );
    let timer: ReturnType<typeof setTimeout> | undefined;
    let start = 0;
    let last = window.scrollY;
    let direction = 0;

    function reset() {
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
      let correction = 0;
      for (const section of sections) {
        const top = Math.round(section.getBoundingClientRect().top + y);
        const gap = top - y;
        if (gap * approach > 0 && Math.abs(gap) <= proximityPx && top <= maxY &&
          (!correction || Math.abs(gap) < Math.abs(correction))) {
          correction = gap;
        }
      }
      if (correction) window.scrollTo({ top: y + correction, behavior: "instant" });
    }

    function schedule() {
      clearTimeout(timer);
      timer = setTimeout(settle, settleMs);
    }

    function onWheel(event: WheelEvent) {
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

    window.addEventListener("wheel", onWheel, { passive: true });
    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("keydown", reset);
    window.addEventListener("pointerdown", reset, { passive: true });
    desktop.addEventListener("change", reset);
    return () => {
      reset();
      window.removeEventListener("wheel", onWheel);
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("keydown", reset);
      window.removeEventListener("pointerdown", reset);
      desktop.removeEventListener("change", reset);
    };
  }, []);

  return null;
}
