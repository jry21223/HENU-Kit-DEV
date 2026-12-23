"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";

export const QQ_GROUP_NAME = "河大Kit | Keep In Touch";
export const QQ_GROUP_NUMBER = "1031855485";
export const QQ_GROUP_QR_SRC = "/images/henu-kit-qq-group.svg";
export const QQ_GROUP_QR_DARK_SRC = "/images/henu-kit-qq-group-dark.svg";

/**
 * 复制文本到剪贴板：优先使用 Clipboard API，不支持或受限时降级到临时 textarea。
 */
async function copyText(text: string): Promise<boolean> {
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // 权限受限或非安全上下文时继续走 execCommand 降级
    }
  }

  if (typeof document === "undefined") return false;
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.left = "-9999px";
  textarea.style.opacity = "0";
  document.body.appendChild(textarea);
  textarea.select();
  let ok = false;
  try {
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  } finally {
    document.body.removeChild(textarea);
  }
  return ok;
}

export function QqGroupDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [copyState, setCopyState] = useState<"idle" | "copied" | "failed">("idle");
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current) {
        clearTimeout(timerRef.current);
        timerRef.current = null;
      }
    };
  }, []);

  const handleOpenChange = useCallback(
    (nextOpen: boolean) => {
      if (!nextOpen) {
        if (timerRef.current) {
          clearTimeout(timerRef.current);
          timerRef.current = null;
        }
        setCopyState("idle");
      }
      onOpenChange(nextOpen);
    },
    [onOpenChange]
  );

  const handleCopy = useCallback(async () => {
    const ok = await copyText(QQ_GROUP_NUMBER);
    setCopyState(ok ? "copied" : "failed");
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => {
      setCopyState("idle");
      timerRef.current = null;
    }, 2000);
  }, []);

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className="w-[min(92vw,24rem)]">
        <DialogHeader>
          <DialogTitle>加入 QQ 交流群</DialogTitle>
          <DialogDescription>
            {QQ_GROUP_NAME} · 欢迎反馈问题与交流使用
          </DialogDescription>
        </DialogHeader>

        <div className="mt-4 space-y-4">
          <div className="space-y-2">
            <div className="mx-auto aspect-square w-full max-w-[240px] bg-paper">
              {/* eslint-disable-next-line @next/next/no-img-element */}
              <img
                src={QQ_GROUP_QR_SRC}
                alt={`${QQ_GROUP_NAME} QQ 群二维码（群号 ${QQ_GROUP_NUMBER}）`}
                width={1024}
                height={1024}
                loading="lazy"
                decoding="async"
                className="block h-full w-full object-contain"
              />
            </div>
            <p className="text-center text-xs text-ink/65">使用手机 QQ 扫码入群</p>
          </div>

          <div className="flex items-center justify-between gap-3 border border-line bg-paper px-3.5 py-2">
            <div className="min-w-0">
              <p className="font-mono text-xs text-ink/65">QQ 群号</p>
              <p className="font-mono text-sm font-medium tracking-wider text-ink select-all">
                {QQ_GROUP_NUMBER}
              </p>
            </div>
            <button
              type="button"
              onClick={handleCopy}
              className="inline-flex min-h-11 shrink-0 items-center justify-center border border-ink bg-ink px-3.5 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
            >
              {copyState === "copied" ? "已复制" : copyState === "failed" ? "请手动复制" : "复制群号"}
            </button>
          </div>

          <p aria-live="polite" className="sr-only">
            {copyState === "copied"
              ? `已复制 QQ 群号 ${QQ_GROUP_NUMBER}`
              : copyState === "failed"
                ? `自动复制失败，请手动复制群号 ${QQ_GROUP_NUMBER}`
                : ""}
          </p>
        </div>
      </DialogContent>
    </Dialog>
  );
}

/**
 * 供服务端组件（如 LegalNotice）直接挂载的「交流群」触发按钮与按需弹窗。
 */
export function QqGroupTrigger({ className }: { className?: string }) {
  const [open, setOpen] = useState(false);

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        className={className}
      >
        交流群
      </button>
      <QqGroupDialog open={open} onOpenChange={setOpen} />
    </>
  );
}
