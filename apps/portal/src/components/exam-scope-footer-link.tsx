"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { cn } from "@/lib/cn";

/**
 * 全站页脚中的「期末范围墙」入口，与「更新日志」共享克制的瑞士编辑视觉风格。
 */
export function ExamScopeFooterLink({ className }: { className?: string }) {
  const pathname = usePathname();
  const isCurrent = pathname === "/exam-scope";

  return (
    <Link
      href="/exam-scope"
      aria-current={isCurrent ? "page" : undefined}
      className={cn(
        "inline-flex min-h-11 items-center gap-1.5 underline-offset-4 transition-colors hover:text-ink hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
        isCurrent && "font-medium text-ink",
        className
      )}
    >
      <span>期末范围墙</span>
    </Link>
  );
}
