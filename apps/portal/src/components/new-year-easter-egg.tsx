"use client";

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { usePathname } from "next/navigation";
import { cn } from "@/lib/cn";
import Img from "@/components/ui/img";
import {
  generateNewYearPosterPng,
  NEW_YEAR_POSTER_COPY,
  NEW_YEAR_POSTER_FILENAME,
  NEW_YEAR_SHARE_URL,
} from "@/lib/new-year-poster";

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

// 本地存储不可写时，跨页切换入口也要保留当前文档内的关闭选择。
let dismissedInDocument = false;

function getClientEligibility(): boolean {
  if (dismissedInDocument || !isNewYearEasterEggActive(Date.now())) {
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

function triggerBlobDownload(blob: Blob, filename: string) {
  const objectUrl = window.URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = objectUrl;
  link.download = filename;
  link.rel = "noopener";
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  window.setTimeout(() => {
    window.URL.revokeObjectURL(objectUrl);
  }, 1500);
}

async function copyShareUrl(url: string): Promise<boolean> {
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(url);
      return true;
    } catch {
      // Fall through to execCommand fallback.
    }
  }

  try {
    const input = document.createElement("textarea");
    input.value = url;
    input.setAttribute("readonly", "");
    input.style.position = "fixed";
    input.style.opacity = "0";
    document.body.appendChild(input);
    input.select();
    input.setSelectionRange(0, url.length);
    const ok = document.execCommand("copy");
    document.body.removeChild(input);
    return ok;
  } catch {
    return false;
  }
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
    const width = canvas.clientWidth;
    const height = canvas.clientHeight;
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
      className="pointer-events-none absolute inset-0 -z-10 h-full w-full print:hidden"
    />
  );
}

export default function NewYearEasterEgg({ inSiteFooter = false }: { inSiteFooter?: boolean }) {
  const pathname = usePathname() ?? "/";
  // 列表加载和详情切换时复用页脚留白，避免短页面额外产生一行滚动空间。
  const usesFooter =
    pathname === "/library" || pathname === "/food" || /^\/food\/post\/[^/]+$/.test(pathname);
  if (usesFooter !== inSiteFooter || !shouldShowNewYearEasterEggOnPath(pathname)) {
    return null;
  }
  return <NewYearCard key={inSiteFooter ? pathname : undefined} inline={inSiteFooter} />;
}

function NewYearCard({ inline }: { inline: boolean }) {
  // Render null during SSR and outside the 2027 New Year window for zero hydration mismatch.
  const eligible = useSyncExternalStore(noopSubscribe, getClientEligibility, () => false);
  const [dismissed, setDismissed] = useState(false);
  const [open, setOpen] = useState(false);
  const [burstId, setBurstId] = useState(0);
  const [exporting, setExporting] = useState(false);
  const [posterPreviewUrl, setPosterPreviewUrl] = useState<string | null>(null);
  const [statusMessage, setStatusMessage] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const collapseRef = useRef<HTMLButtonElement | null>(null);
  const copyTimerRef = useRef<number | null>(null);

  const visible = eligible && !dismissed;

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  const handleCloseCard = useCallback(() => {
    setOpen(false);
    setBurstId(0);
    window.requestAnimationFrame(() => triggerRef.current?.focus());
  }, []);

  const handleDismissForWindow = useCallback(() => {
    try {
      window.localStorage.setItem(NEW_YEAR_EASTER_EGG_DISMISSED_KEY, "1");
    } catch {
      dismissedInDocument = true;
    }
    setOpen(false);
    setBurstId(0);
    setPosterPreviewUrl(null);
    setStatusMessage(null);
    setDismissed(true);
  }, []);

  const handleConfettiDone = useCallback(() => {
    setBurstId(0);
  }, []);

  const handleShareOrExportPoster = useCallback(async () => {
    if (exporting) return;
    setExporting(true);
    setStatusMessage(null);

    try {
      const asset = await generateNewYearPosterPng();
      const posterFile =
        typeof File === "function"
          ? new File([asset.blob], NEW_YEAR_POSTER_FILENAME, { type: "image/png" })
          : null;

      if (
        posterFile !== null &&
        typeof navigator !== "undefined" &&
        typeof navigator.share === "function" &&
        typeof navigator.canShare === "function"
      ) {
        const fullSharePayload: ShareData = {
          files: [posterFile],
          title: NEW_YEAR_POSTER_COPY.shareTitle,
          text: NEW_YEAR_POSTER_COPY.shareText,
        };
        const fileOnlySharePayload: ShareData = { files: [posterFile] };
        const sharePayload = navigator.canShare(fullSharePayload)
          ? fullSharePayload
          : navigator.canShare(fileOnlySharePayload)
            ? fileOnlySharePayload
            : null;

        if (sharePayload) {
          try {
            await navigator.share(sharePayload);
            setStatusMessage("已调起系统分享");
            return;
          } catch (error) {
            const isAbort =
              typeof error === "object" &&
              error !== null &&
              "name" in error &&
              error.name === "AbortError";
            if (isAbort) {
              return;
            }
            // Fall through to direct download + preview if share fails.
          }
        }
      }

      triggerBlobDownload(asset.blob, asset.filename);
      setPosterPreviewUrl(asset.dataUrl);
      setStatusMessage("已导出海报（长按也可保存）");
    } catch {
      setStatusMessage("导出失败，请稍后重试或直接截图保存。");
    } finally {
      setExporting(false);
    }
  }, [exporting]);

  const handleCopyLink = useCallback(async () => {
    const ok = await copyShareUrl(NEW_YEAR_SHARE_URL);
    if (!ok) {
      setStatusMessage("复制失败，请手动复制地址 henukit.cn");
      return;
    }
    setCopied(true);
    setStatusMessage("已复制链接 henukit.cn");
    if (copyTimerRef.current !== null) {
      window.clearTimeout(copyTimerRef.current);
    }
    copyTimerRef.current = window.setTimeout(() => {
      setCopied(false);
      copyTimerRef.current = null;
    }, 2200);
  }, []);

  useEffect(() => {
    if (!visible || !open) return;
    containerRef.current?.scrollIntoView({ block: "nearest" });
    collapseRef.current?.focus({ preventScroll: true });
  }, [open, visible]);

  if (!visible) {
    return null;
  }

  const handleOpen = () => {
    setOpen(true);
    if (!prefersReducedMotion()) {
      setBurstId((prev) => prev + 1);
    }
  };

  return (
    <div
      ref={containerRef}
      data-new-year-easter-egg=""
      data-footer-trigger={inline && !open ? "" : undefined}
      className={cn(
        "ml-auto flex w-fit flex-col items-end print:hidden",
        !inline && "mr-3 sm:mr-5",
        inline && !open ? "peer max-md:-mt-1" : "pt-3 pb-[calc(0.75rem+env(safe-area-inset-bottom,0px))]",
        inline && open && "w-full"
      )}
    >
      {open ? (
        <section
          id="henukit-new-year-2027-card"
          aria-label="2027 新年祝福"
          onKeyDown={(event) => {
            if (event.key === "Escape") handleCloseCard();
          }}
          className="relative isolate max-h-[calc(100svh-5.5rem-env(safe-area-inset-bottom,0px))] w-[min(420px,calc(100vw-24px))] max-w-full overflow-y-auto rounded-none border border-ink bg-paper-raised text-ink shadow-[6px_6px_0_0_rgba(22,21,19,0.18)]"
        >
          {burstId > 0 ? <ConfettiBurst burstId={burstId} onDone={handleConfettiDone} /> : null}
          <div aria-hidden="true" className="h-1 w-full bg-accent" />
          <div className="flex items-center justify-between border-b border-line">
            <div className="flex items-center gap-2 pl-5 font-mono text-xs text-accent-text">
              <span aria-hidden="true" className="inline-block size-2 shrink-0 bg-accent" />
              <span className="tracking-widest">{NEW_YEAR_POSTER_COPY.issueCode}</span>
              <span aria-hidden="true" className="text-ink/60">/</span>
              <span className="tracking-widest">{NEW_YEAR_POSTER_COPY.issueDate}</span>
            </div>
            <button
              ref={collapseRef}
              type="button"
              onClick={handleCloseCard}
              aria-label="收起 2027 新年祝福"
              className="ml-auto flex size-11 shrink-0 items-center justify-center border-l border-line text-xs text-ink hover:bg-paper focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring"
            >
              收起
            </button>
            <button
              type="button"
              onClick={handleDismissForWindow}
              aria-label="关闭并隐藏 2027 新年祝福"
              className="flex size-11 shrink-0 items-center justify-center rounded-none border-l border-line font-mono text-base leading-none text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring"
            >
              ×
            </button>
          </div>

          <div className="px-5 py-5 sm:px-6 sm:py-6">
            <div className="flex items-baseline justify-between gap-3">
              <span className="text-sm font-bold tracking-tight text-ink">
                {NEW_YEAR_POSTER_COPY.brandWordmark}
                <span aria-hidden="true" className="ml-0.5 text-accent-text">
                  {NEW_YEAR_POSTER_COPY.brandReg}
                </span>
              </span>
              <span className="font-mono text-xs tracking-widest text-ink/60">
                {NEW_YEAR_POSTER_COPY.tagline}
              </span>
            </div>

            <h2 className="mt-3.5 text-2xl font-bold leading-snug text-ink sm:text-[1.75rem]">
              <span className="font-mono">{NEW_YEAR_POSTER_COPY.headlineYear}</span>{" "}
              {NEW_YEAR_POSTER_COPY.headlineTitle}
            </h2>

            <p className="mt-3 text-base leading-relaxed text-ink/85">
              {NEW_YEAR_POSTER_COPY.blessing}
            </p>

            <p className="mt-4 border-l-2 border-accent bg-paper px-3 py-2 text-xs text-ink/75">
              {NEW_YEAR_POSTER_COPY.statsLine}
            </p>

            <div className="mt-4 flex items-center justify-between border-t border-line pt-3 text-xs text-ink/65">
              <span className="font-mono">{NEW_YEAR_POSTER_COPY.domain}</span>
              <span className="font-medium">{NEW_YEAR_POSTER_COPY.signature}</span>
            </div>

            <div className="mt-4 flex items-stretch gap-2">
              <button
                type="button"
                onClick={handleShareOrExportPoster}
                disabled={exporting}
                data-new-year-export-poster=""
                className="inline-flex min-h-11 flex-1 items-center justify-center rounded-none border border-ink bg-ink px-4 text-xs font-medium text-paper transition-colors hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-wait disabled:opacity-60"
              >
                {exporting ? "正在生成海报…" : "分享 / 导出海报"}
              </button>
              <button
                type="button"
                onClick={handleCopyLink}
                data-new-year-copy-link=""
                className="inline-flex min-h-11 shrink-0 items-center justify-center rounded-none border border-ink bg-paper-raised px-3.5 text-xs font-medium text-ink transition-colors hover:bg-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                {copied ? "已复制" : "复制链接"}
              </button>
            </div>

            <div
              role="status"
              className={statusMessage ? "mt-2.5 text-xs text-ink/65" : "sr-only"}
            >
              {statusMessage ?? ""}
            </div>

            {posterPreviewUrl ? (
              <div
                data-new-year-poster-preview=""
                className="mt-3 border border-line bg-paper p-3"
              >
                <div className="mb-2 flex items-center justify-between gap-2 text-xs text-ink/70">
                  <span>海报预览</span>
                  <button
                    type="button"
                    onClick={() => setPosterPreviewUrl(null)}
                    aria-label="收起海报预览"
                    className="inline-flex min-h-11 min-w-11 items-center justify-center px-2 text-xs text-ink underline underline-offset-4 hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                  >
                    收起
                  </button>
                </div>
                <Img
                  src={posterPreviewUrl}
                  alt="HENU Kit 2027 新年海报预览"
                  label="POSTER"
                  loading="eager"
                  className="mx-auto block aspect-[3/4] w-44 bg-paper object-contain"
                />
              </div>
            ) : null}
          </div>
        </section>
      ) : (
        <button
          ref={triggerRef}
          type="button"
          onClick={handleOpen}
          aria-label="打开 2027 新年祝福"
          className={cn(
            "inline-flex min-h-11 items-center rounded-none border border-ink bg-paper-raised text-xs leading-none text-ink transition-colors hover:bg-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
            inline
              ? "gap-1 px-2 max-[375px]:px-1"
              : "gap-2 px-3.5 shadow-[3px_3px_0_0_rgba(22,21,19,0.16)]"
          )}
        >
          <span aria-hidden="true" className={cn("inline-flex items-center gap-[inherit]", inline && "max-[375px]:hidden")}>
            <span className="size-2 shrink-0 bg-accent" />
            <span className="font-mono font-medium tracking-widest">2027</span>
          </span>
          {!inline && <span aria-hidden="true" className="text-ink/60">·</span>}
          <span className="font-medium">新年快乐</span>
          {!inline && <span aria-hidden="true" className="font-mono text-accent-text">↗</span>}
        </button>
      )}
    </div>
  );
}
