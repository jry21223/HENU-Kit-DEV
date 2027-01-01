"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { cn } from "@/lib/cn";

/**
 * 页脚右侧导航最左侧的「更新日志」入口：
 * 6px×6px 直角强调橙小方块 + 中文标签 + 最新一期等宽短日期（浅底橙字用 text-accent-text）。
 */
export function ChangelogFooterLink({
  shortDate,
  className,
}: {
  shortDate: string;
  className?: string;
}) {
  const pathname = usePathname();
  const isCurrent = pathname === "/changelog";

  return (
    <Link
      href="/changelog"
      aria-current={isCurrent ? "page" : undefined}
      className={cn(
        "inline-flex min-h-11 items-center gap-1.5 underline-offset-4 transition-colors hover:text-ink hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
        isCurrent && "font-medium text-ink",
        className
      )}
    >
      <span aria-hidden="true" className="size-1.5 shrink-0 bg-accent" />
      <span>更新日志</span>
      <span className="font-mono text-xs tabular-nums text-accent-text">
        {shortDate}
      </span>
    </Link>
  );
}
