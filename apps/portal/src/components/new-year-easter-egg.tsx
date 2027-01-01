"use client";

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { usePathname } from "next/navigation";
import Img from "@/components/ui/img";
import {
  getNextFlipStatIndex,
  NEW_YEAR_FLIP_INTERVAL_MS,
  NEW_YEAR_FLIP_STATS,
  NEW_YEAR_STATS_AS_OF_LABEL,
} from "@/data/new-year-stats";
import {
  generateNewYearPosterPng,
  NEW_YEAR_ARTWORK_ASSETS,
  NEW_YEAR_POSTER_COPY,
  NEW_YEAR_POSTER_FILENAME,
  NEW_YEAR_SHARE_URL,
} from "@/lib/new-year-poster";

export const NEW_YEAR_EASTER_EGG_START_MS = Date.parse("2026-12-31T23:30:00+08:00");
export const NEW_YEAR_EASTER_EGG_END_MS = Date.parse("2027-01-03T23:59:59+08:00");
export const NEW_YEAR_EASTER_EGG_DISMISSED_KEY = "henukit:easter-egg:2027-ny:dismissed";

const CONFETTI_PALETTE = ["#FF4D00", "#161513", "#E5B53A", "#EAE8E1"] as const;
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
    const width = window.innerWidth;
    const height = window.innerHeight;
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

    const originX = Math.max(width - 76, width * 0.5);
    const originY = Math.max(height - 54, height * 0.5);

    const particles: ConfettiParticle[] = Array.from({ length: CONFETTI_COUNT }, (_, index) => {
      // Fan upward and gently leftward from the bottom-right editorial stamp.
      const angle = -Math.PI * 0.86 + Math.random() * (Math.PI * 0.44);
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

/**
 * 网页弹窗专属「角落翻牌子」公开统计轮播。
 * 严格对齐画面左纵轴（left: 8.4%），位于祝福语与河大大礼堂飞檐之间的留白区。
 * 导出静态海报 PNG 时绝不叠加此模块。
 */
function CornerFlipStats({
  onAnnounce,
}: {
  onAnnounce: (message: string) => void;
}) {
  const [activeIndex, setActiveIndex] = useState(0);
  const [previousIndex, setPreviousIndex] = useState(0);
  const [paused, setPaused] = useState(false);
  const [flipping, setFlipping] = useState(false);
  const flipTimerRef = useRef<number | null>(null);

  const total = NEW_YEAR_FLIP_STATS.length;
  const activeStat = NEW_YEAR_FLIP_STATS[activeIndex % total];
  const previousStat = NEW_YEAR_FLIP_STATS[previousIndex % total];

  const advance = useCallback(() => {
    const nextIndex = getNextFlipStatIndex(activeIndex, total);
    setPreviousIndex(activeIndex);
    setActiveIndex(nextIndex);
    setFlipping(true);
    if (flipTimerRef.current !== null) window.clearTimeout(flipTimerRef.current);
    flipTimerRef.current = window.setTimeout(() => {
      setFlipping(false);
      flipTimerRef.current = null;
    }, 720);
    onAnnounce(NEW_YEAR_FLIP_STATS[nextIndex].ariaText);
  }, [activeIndex, onAnnounce, total]);

  useEffect(() => () => {
    if (flipTimerRef.current !== null) window.clearTimeout(flipTimerRef.current);
  }, []);

  useEffect(() => {
    if (paused || total <= 1 || prefersReducedMotion()) return;
    const timerId = window.setInterval(advance, NEW_YEAR_FLIP_INTERVAL_MS);
    return () => window.clearInterval(timerId);
  }, [advance, paused, total]);

  return (
    <div
      data-new-year-flip-stats=""
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
      className="absolute top-[54.5%] left-[8.4%] z-10 w-[39%] max-w-[162px] min-w-[132px]"
    >
      <p className="mb-1 flex items-center gap-1 font-mono text-xs leading-none text-ink/65 dark:text-paper/65">
        <span>公开统计</span><span aria-hidden="true" className="text-ink/35 dark:text-paper/35">·</span>
        <span className="tracking-wider">{NEW_YEAR_STATS_AS_OF_LABEL}</span>
      </p>
      <button
        type="button"
        onClick={advance}
        data-new-year-flip-trigger=""
        aria-label={`当前${activeStat.ariaText}，点击切换下一条公开统计`}
        className="group relative block w-full overflow-hidden rounded-none border border-ink/20 bg-paper/92 text-left [perspective:520px] transition-colors hover:border-ink/45 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring dark:border-paper/25 dark:bg-ink/88 dark:hover:border-paper/55"
      >
        <span aria-hidden="true" className="pointer-events-none absolute inset-x-0 top-1/2 z-30 h-px -translate-y-1/2 bg-ink/25 dark:bg-paper/30" />
        <span aria-hidden="true" className="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-1/2 bg-ink/5 dark:bg-paper/5" />
        <span aria-hidden="true" className="pointer-events-none absolute inset-x-1 top-1/2 z-40 h-px bg-paper/70 mix-blend-screen dark:bg-ink/70" />
        <span className="relative block min-h-14 [transform-style:preserve-3d]" aria-live="off">
          <span className="absolute inset-x-0 top-0 z-20 flex h-1/2 origin-bottom items-end overflow-hidden border-b border-ink/10 bg-paper px-2.5 pb-1 [backface-visibility:hidden] dark:border-paper/10 dark:bg-ink">
            <span className="translate-y-1/2 text-xs leading-none font-medium text-ink/75 dark:text-paper/75">{activeStat.label}</span>
          </span>
          <span className="absolute inset-x-0 bottom-0 z-10 flex h-1/2 origin-top items-start overflow-hidden bg-paper px-2.5 pt-1 dark:bg-ink">
            <span className="-translate-y-1/2 flex items-baseline gap-1 whitespace-nowrap">
              <span className="font-mono text-lg leading-none font-bold tabular-nums text-ink dark:text-paper">{activeStat.value}</span>
              <span className="text-xs leading-none text-ink/70 dark:text-paper/70">{activeStat.unit}</span>
            </span>
          </span>
          {flipping ? <>
            <span className="ny-flip-old-top absolute inset-x-0 top-0 z-30 flex h-1/2 origin-bottom items-end overflow-hidden border-b border-ink/10 bg-paper px-2.5 pb-1 dark:border-paper/10 dark:bg-ink"><span className="translate-y-1/2 text-xs leading-none font-medium text-ink/75 dark:text-paper/75">{previousStat.label}</span></span>
            <span className="ny-flip-new-bottom absolute inset-x-0 bottom-0 z-25 flex h-1/2 origin-top items-start overflow-hidden border-t border-ink/10 bg-paper px-2.5 pt-1 dark:border-paper/10 dark:bg-ink"><span className="-translate-y-1/2 flex items-baseline gap-1 whitespace-nowrap"><span className="font-mono text-lg leading-none font-bold tabular-nums text-ink dark:text-paper">{activeStat.value}</span><span className="text-xs leading-none text-ink/70 dark:text-paper/70">{activeStat.unit}</span></span></span>
          </> : null}
        </span>
      </button>
      <div aria-hidden="true" className="mt-1.5 flex items-center gap-1">
        {NEW_YEAR_FLIP_STATS.map((item, idx) => <span key={item.id} className={idx === activeIndex ? "h-0.5 w-3.5 bg-accent transition-all motion-reduce:transition-none" : "h-0.5 w-1.5 bg-ink/20 transition-all motion-reduce:transition-none dark:bg-paper/25"} />)}
      </div>
    </div>
  );
}

export default function NewYearEasterEgg() {
  const pathname = usePathname() ?? "/";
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
  const copyTimerRef = useRef<number | null>(null);

  const visible = eligible && !dismissed && shouldShowNewYearEasterEggOnPath(pathname);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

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
      setStatusMessage("已导出纯净版海报（长按也可保存）");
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
        className="fixed right-3 bottom-[calc(0.75rem+env(safe-area-inset-bottom,0px))] z-30 flex flex-col items-end sm:right-5 sm:bottom-5 print:hidden"
      >
        {open ? (
          <section
            id="henukit-new-year-2027-card"
            aria-label="2027 新年祝福"
            className="mb-2.5 max-h-[calc(100svh-5.25rem-env(safe-area-inset-bottom,0px))] w-[min(400px,calc(100vw-24px))] overflow-y-auto rounded-none border border-ink bg-paper text-ink shadow-[6px_6px_0_0_rgba(22,21,19,0.18)] dark:border-paper/35 dark:bg-ink dark:text-paper dark:shadow-[6px_6px_0_0_rgba(0,0,0,0.45)]"
          >
            {/* 视觉主体区：严格 3:4 比例展示暖棉纸铜版画 V2 / 黑曜石鎏金 V2 */}
            <div className="relative aspect-[3/4] w-full overflow-hidden bg-paper dark:bg-ink">
              <picture>
                <source
                  srcSet={NEW_YEAR_ARTWORK_ASSETS.obsidian}
                  media="(prefers-color-scheme: dark)"
                />
                <img
                  src={NEW_YEAR_ARTWORK_ASSETS.paper}
                  alt={NEW_YEAR_POSTER_COPY.artworkAlt}
                  width={864}
                  height={1152}
                  decoding="async"
                  fetchPriority="high"
                  data-new-year-artwork=""
                  className="block h-full w-full select-none object-cover"
                />
              </picture>

              <button
                type="button"
                onClick={handleDismissForWindow}
                aria-label="关闭并隐藏 2027 新年祝福"
                data-new-year-dismiss=""
                className="absolute top-0 right-0 z-20 flex size-11 items-center justify-center rounded-none bg-paper/75 font-mono text-base leading-none text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring dark:bg-ink/70 dark:text-paper dark:hover:bg-paper dark:hover:text-ink"
              >
                ×
              </button>

              {/* 网页端专属角落翻牌子轮播（静态导出海报不包含此动态层） */}
              <CornerFlipStats onAnnounce={setStatusMessage} />
            </div>

            {/* 极简底部操作条 */}
            <div className="border-t border-line bg-paper-raised p-2.5 dark:border-line-dark dark:bg-ink">
              <div className="flex items-stretch gap-2">
                <button
                  type="button"
                  onClick={handleShareOrExportPoster}
                  disabled={exporting}
                  data-new-year-export-poster=""
                  className="inline-flex min-h-11 flex-1 items-center justify-center rounded-none border border-ink bg-ink px-3.5 text-xs font-medium text-paper transition-colors hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-wait disabled:opacity-60 dark:border-paper/40 dark:bg-paper dark:text-ink dark:hover:bg-accent dark:hover:text-ink"
                >
                  {exporting ? "正在生成海报…" : "分享 / 导出海报"}
                </button>
                <button
                  type="button"
                  onClick={handleCopyLink}
                  data-new-year-copy-link=""
                  className="inline-flex min-h-11 shrink-0 items-center justify-center rounded-none border border-ink bg-paper-raised px-3.5 text-xs font-medium text-ink transition-colors hover:bg-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring dark:border-paper/35 dark:bg-ink dark:text-paper dark:hover:bg-paper/10"
                >
                  {copied ? "已复制" : "复制链接"}
                </button>
              </div>

              <div
                role="status"
                className={
                  statusMessage
                    ? "mt-2 text-xs text-ink/65 dark:text-paper/65"
                    : "sr-only"
                }
              >
                {statusMessage ?? ""}
              </div>

              {posterPreviewUrl ? (
                <div
                  data-new-year-poster-preview=""
                  className="mt-2.5 border border-line bg-paper p-2.5 dark:border-line-dark dark:bg-ink"
                >
                  <div className="mb-2 flex items-center justify-between gap-2 text-xs text-ink/70 dark:text-paper/70">
                    <span>纯净版海报预览</span>
                    <button
                      type="button"
                      onClick={() => setPosterPreviewUrl(null)}
                      aria-label="收起海报预览"
                      className="inline-flex min-h-11 min-w-11 items-center justify-center px-2 text-xs text-ink underline underline-offset-4 hover:text-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring dark:text-paper dark:hover:text-accent"
                    >
                      收起
                    </button>
                  </div>
                  <Img
                    src={posterPreviewUrl}
                    alt="HENU Kit 2027 新年海报预览"
                    label="POSTER"
                    loading="eager"
                    className="mx-auto block aspect-[3/4] w-40 bg-paper object-contain dark:bg-ink"
                  />
                </div>
              ) : null}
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
          className="inline-flex min-h-11 items-center gap-2 rounded-none border border-ink bg-paper-raised px-3.5 text-xs leading-none text-ink shadow-[3px_3px_0_0_rgba(22,21,19,0.16)] transition-colors hover:bg-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring dark:border-paper/35 dark:bg-ink dark:text-paper dark:hover:bg-paper/10"
        >
          <span aria-hidden="true" className="inline-block size-2 shrink-0 bg-accent" />
          <span className="font-mono font-medium tracking-widest">2027</span>
          <span aria-hidden="true" className="text-ink/60 dark:text-paper/60">·</span>
          <span className="font-medium">新年快乐</span>
          <span aria-hidden="true" className="font-mono text-accent-text dark:text-accent">
            {open ? "↓" : "↗"}
          </span>
        </button>
      </div>
    </>
  );
}
