"use client";

import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/cn";
import { copyTextToClipboard } from "@/lib/share-invite";

export type InviteCopyVariant = "outline" | "subtle" | "ghost";

export function InviteCopyButton({
  getText,
  idleLabel = "邀请同学共建",
  copiedLabel = "已复制，发群里即可",
  failedLabel = "复制受限，请重试",
  ariaLabel,
  variant = "outline",
  className,
  showFeedbackText = true,
}: {
  getText: () => string;
  idleLabel?: string;
  copiedLabel?: string;
  failedLabel?: string;
  ariaLabel?: string;
  variant?: InviteCopyVariant;
  className?: string;
  showFeedbackText?: boolean;
}) {
  const [status, setStatus] = useState<"idle" | "copied" | "failed">("idle");
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current);
    };
  }, []);

  const handleClick = async () => {
    const ok = await copyTextToClipboard(getText());
    setStatus(ok ? "copied" : "failed");
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => {
      setStatus("idle");
      timerRef.current = null;
    }, 2600);
  };

  const label =
    status === "copied"
      ? copiedLabel
      : status === "failed"
        ? failedLabel
        : idleLabel;

  const variantClasses: Record<InviteCopyVariant, string> = {
    outline:
      "border border-ink bg-paper-raised px-3.5 text-ink hover:bg-ink hover:text-paper",
    subtle:
      "border border-line bg-paper-raised px-3 text-ink/80 hover:border-ink hover:text-ink",
    ghost:
      "border border-transparent bg-transparent px-2 text-ink/75 hover:border-line hover:text-ink",
  };

  return (
    <button
      type="button"
      onClick={() => void handleClick()}
      aria-label={ariaLabel ?? idleLabel}
      data-copy-state={status}
      className={cn(
        "inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center gap-1.5 whitespace-nowrap font-mono text-xs font-medium transition-[transform,color,background-color,border-color,opacity] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100",
        status === "copied"
          ? "border border-ink bg-ink px-3.5 text-paper"
          : status === "failed"
            ? "border border-accent-text bg-paper-raised px-3.5 text-accent-text"
            : variantClasses[variant],
        className
      )}
    >
      {status === "copied" ? (
        <svg
          aria-hidden="true"
          viewBox="0 0 16 16"
          className="feedback-pop size-3.5 shrink-0 text-accent"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="square"
          strokeLinejoin="miter"
        >
          <path d="M2.5 8.5L6.2 12L13.5 4.5" />
        </svg>
      ) : (
        <svg
          aria-hidden="true"
          viewBox="0 0 16 16"
          className="size-3.5 shrink-0 opacity-80"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.5"
          strokeLinecap="square"
        >
          <rect x="5.5" y="5.5" width="8" height="8" />
          <path d="M10.5 5.5V2.5H2.5V10.5H5.5" />
        </svg>
      )}
      <span>{label}</span>
      {showFeedbackText ? (
        <span role="status" aria-live="polite" className="sr-only">
          {status === "copied"
            ? "已复制邀请文案与链接，可直接发送给同学。"
            : status === "failed"
              ? "浏览器限制了剪贴板访问，请重试。"
              : ""}
        </span>
      ) : null}
    </button>
  );
}
