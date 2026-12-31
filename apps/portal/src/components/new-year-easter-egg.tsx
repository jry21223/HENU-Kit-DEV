"use client";

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { usePathname } from "next/navigation";

export const NEW_YEAR_EASTER_EGG_START_MS = Date.parse("2026-12-31T23:30:00+08:00");
export const NEW_YEAR_EASTER_EGG_END_MS = Date.parse("2027-01-03T23:59:59+08:00");
export const NEW_YEAR_EASTER_EGG_DISMISSED_KEY = "henukit:easter-egg:2027-ny:dismissed";

const CONFETTI_PALETTE = ["#FF4500", "#111111", "#E5B53A", "#EAE8E1"] as const;
const CONFETTI_DURATION_MS = 1850;
const CONFETTI_COUNT = 54;

export function isNewYearEasterEggActive(nowMs: number = Date.now()): boolean {
  return (
    Number.isFinite(nowMs) &&
    nowMs >= NEW_YEAR_EASTER_EGG_START_MS &&
    nowMs <= NEW_YEAR_EASTER_EGG_END_MS
  );
}

export function shouldShowNewYearEasterEggOnPath(pathname: string): boolean {
  return !pathname.startsWith("/practice/quiz") && !pathname.startsWith("/bind/");
}

const noopSubscribe = () => () => {};

function getClientEligibility(): boolean {
  if (!isNewYearEasterEggActive(Date.now())) {
    return false;
  }
  try {
    return window.localStorage.getItem(NEW_YEAR_EASTER_EGG_DISMISSED_KEY) !== "1";
  } catch {
    return true;
  }
}

interface ConfettiParticle {
  x: number;
  y: number;
  vx: number;
  vy: number;
  width: number;
  height: number;
  rotation: number;
  vr: number;
  wobble: number;
  wobbleSpeed: number;
  color: string;
}

function prefersReducedMotion(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return true;
  }
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function ConfettiBurst({ burstId, onDone }: { burstId: number; onDone: () => void }) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    if (burstId <= 0 || prefersReducedMotion()) {
      onDone();
      return;
    }

    const canvas = canvasRef.current;
    if (!canvas) {
      onDone();
      return;
    }

    const ctx = canvas.getContext("2d");
    if (!ctx) {
      onDone();
      return;
    }

    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const width = window.innerWidth;
    const height = window.innerHeight;
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

    const originX = Math.max(width - 76, width * 0.5);
    const originY = Math.max(height - 54, height * 0.5);

    const particles: ConfettiParticle[] = Array.from({ length: CONFETTI_COUNT }, (_, index) => {
      // Fan upward and gently leftward from the bottom-right editorial stamp.
      const angle = (-Math.PI * 0.86) + Math.random() * (Math.PI * 0.44);
      const speed = 5.5 + Math.random() * 8.5;
      return {
        x: originX + (Math.random() - 0.5) * 28,
        y: originY + (Math.random() - 0.5) * 14,
        vx: Math.cos(angle) * speed,
        vy: Math.sin(angle) * speed - 2.2,
        width: 4 + Math.random() * 5,
        height: 2.5 + Math.random() * 3.5,
        rotation: Math.random() * Math.PI * 2,
        vr: (Math.random() - 0.5) * 0.22,
        wobble: Math.random() * Math.PI * 2,
        wobbleSpeed: 0.12 + Math.random() * 0.12,
        color: CONFETTI_PALETTE[index % CONFETTI_PALETTE.length],
      };
    });

    const startTime = performance.now();
    let frameId = 0;

    const tick = (now: number) => {
      const elapsed = now - startTime;
      const progress = Math.min(elapsed / CONFETTI_DURATION_MS, 1);
      ctx.clearRect(0, 0, width, height);

      const alpha = progress < 0.65 ? 1 : Math.max(0, 1 - (progress - 0.65) / 0.35);

      for (const particle of particles) {
        particle.vx *= 0.985;
        particle.vy = particle.vy * 0.985 + 0.24;
        particle.x += particle.vx;
        particle.y += particle.vy;
        particle.rotation += particle.vr;
        particle.wobble += particle.wobbleSpeed;

        const tilt = Math.cos(particle.wobble);
        ctx.save();
        ctx.globalAlpha = alpha;
        ctx.translate(particle.x, particle.y);
        ctx.rotate(particle.rotation);
        ctx.scale(1, Math.max(0.25, Math.abs(tilt)));
        ctx.fillStyle = particle.color;
        ctx.fillRect(-particle.width / 2, -particle.height / 2, particle.width, particle.height);
        ctx.restore();
      }

      if (progress < 1) {
        frameId = window.requestAnimationFrame(tick);
      } else {
        ctx.clearRect(0, 0, width, height);
        onDone();
      }
    };

    frameId = window.requestAnimationFrame(tick);
    return () => {
      window.cancelAnimationFrame(frameId);
    };
  }, [burstId, onDone]);

  return (
    <canvas
      ref={canvasRef}
      aria-hidden="true"
      data-new-year-confetti=""
      className="pointer-events-none fixed inset-0 z-50 h-full w-full print:hidden"
    />
  );
}

export default function NewYearEasterEgg() {
  const pathname = usePathname() ?? "/";
  // Render null during SSR and outside the 2027 New Year window for zero hydration mismatch.
  const eligible = useSyncExternalStore(noopSubscribe, getClientEligibility, () => false);
  const [dismissed, setDismissed] = useState(false);
  const [open, setOpen] = useState(false);
  const [burstId, setBurstId] = useState(0);
  const triggerRef = useRef<HTMLButtonElement | null>(null);

  const visible = eligible && !dismissed && shouldShowNewYearEasterEggOnPath(pathname);

  const handleCloseCard = useCallback(() => {
    setOpen(false);
    triggerRef.current?.focus();
  }, []);

  const handleDismissForWindow = useCallback(() => {
    try {
      window.localStorage.setItem(NEW_YEAR_EASTER_EGG_DISMISSED_KEY, "1");
    } catch {
      // Ignore storage quota or private-mode failures; session state still hides it.
    }
    setOpen(false);
    setBurstId(0);
    setDismissed(true);
  }, []);

  const handleConfettiDone = useCallback(() => {
    setBurstId(0);
  }, []);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        handleCloseCard();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, handleCloseCard]);

  if (!visible) {
    return null;
  }

  const handleToggle = () => {
    if (open) {
      setOpen(false);
      return;
    }
    setOpen(true);
    if (!prefersReducedMotion()) {
      setBurstId((prev) => prev + 1);
    }
  };

  return (
    <>
      {burstId > 0 ? <ConfettiBurst burstId={burstId} onDone={handleConfettiDone} /> : null}
      <div
        data-new-year-easter-egg=""
        className="fixed right-3 bottom-[calc(0.875rem+env(safe-area-inset-bottom,0px))] z-30 flex flex-col items-end sm:right-5 sm:bottom-5 print:hidden"
      >
        {open ? (
          <section
            id="henukit-new-year-2027-card"
            aria-label="2027 新年祝福"
            className="mb-2.5 w-[min(21.5rem,calc(100vw-1.5rem))] rounded-none border border-ink bg-paper-raised text-ink shadow-[5px_5px_0_0_rgba(22,21,19,0.18)]"
          >
            <div aria-hidden="true" className="h-[3px] w-full bg-accent" />
            <div className="flex items-center justify-between border-b border-line">
              <div className="flex items-center gap-2 pl-4 font-mono text-xs text-accent-text">
                <span aria-hidden="true" className="inline-block size-1.5 shrink-0 bg-accent" />
                <span className="tracking-widest">NO.2027</span>
                <span aria-hidden="true" className="text-ink/60">/</span>
                <span className="tracking-widest">01.01</span>
              </div>
              <button
                type="button"
                onClick={handleDismissForWindow}
                aria-label="关闭并隐藏 2027 新年祝福"
                className="flex size-11 shrink-0 items-center justify-center rounded-none border-l border-line font-mono text-base leading-none text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring"
              >
                ×
              </button>
            </div>
            <div className="px-4 py-3.5">
              <p className="text-sm leading-relaxed text-ink">
                <span className="font-mono font-semibold">2027</span> 新年快乐！祝河南大学的你期末顺利、门门高分、万事顺意
              </p>
              <p className="mt-3 border-t border-line pt-2.5 text-xs text-ink/65">
                — HENU Kit 学生自主运营
              </p>
            </div>
          </section>
        ) : null}

        <button
          ref={triggerRef}
          type="button"
          onClick={handleToggle}
          aria-expanded={open}
          aria-controls="henukit-new-year-2027-card"
          aria-label={open ? "收起 2027 新年祝福" : "打开 2027 新年祝福"}
          className="inline-flex min-h-11 items-center gap-2 rounded-none border border-ink bg-paper-raised px-3.5 text-xs leading-none text-ink shadow-[3px_3px_0_0_rgba(22,21,19,0.16)] transition-colors hover:bg-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
        >
          <span aria-hidden="true" className="inline-block size-2 shrink-0 bg-accent" />
          <span className="font-mono font-medium tracking-widest">2027</span>
          <span aria-hidden="true" className="text-ink/60">·</span>
          <span className="font-medium">新年快乐</span>
          <span aria-hidden="true" className="font-mono text-accent-text">
            {open ? "↓" : "↗"}
          </span>
        </button>
      </div>
    </>
  );
}
