"use client";

import type { ReactNode } from "react";
import { cn } from "@/lib/cn";

/**
 * 渐进式披露折叠容器：使用 CSS grid-template-rows 做平滑展开/收起，
 * 收起态自动切换 visibility 避免隐藏控件被键盘 Tab 误聚焦，并严格尊重 prefers-reduced-motion。
 */
export function DisclosurePanel({
  id,
  open,
  children,
  className,
  innerClassName,
}: {
  id?: string;
  open: boolean;
  children: ReactNode;
  className?: string;
  innerClassName?: string;
}) {
  return (
    <div
      id={id}
      aria-hidden={!open}
      className={cn(
        "grid transition-[grid-template-rows,opacity] duration-200 ease-out motion-reduce:transition-none",
        open ? "grid-rows-[1fr] opacity-100" : "grid-rows-[0fr] opacity-0",
        className
      )}
    >
      <div
        className={cn(
          "overflow-hidden transition-[visibility] duration-200 motion-reduce:transition-none",
          open ? "visible" : "invisible",
          innerClassName
        )}
      >
        {children}
      </div>
    </div>
  );
}
