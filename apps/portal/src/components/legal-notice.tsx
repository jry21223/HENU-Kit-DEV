import type { ReactNode } from "react";
import Link from "next/link";
import { ChangelogFooterLink } from "@/components/changelog-footer-link";
import { ExamScopeFooterLink } from "@/components/exam-scope-footer-link";
import { QqGroupTrigger } from "@/components/qq-group-dialog";
import ThemeToggle from "@/components/theme-toggle";
import { getLatestChangelogEntry } from "@/data/changelog";
import { cn } from "@/lib/cn";
import {
  ICP_FILING,
  ICP_FILING_URL,
  LEGAL_LINKS,
  SITE_DISCLAIMER_SHORT,
} from "@/lib/site-legal";

const LINK_CLASS =
  "inline-flex min-h-11 items-center underline-offset-4 transition-colors hover:text-ink hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring";

/**
 * 主体声明、协议入口与备案号这一行。首页大页脚与子站页脚共用它，
 * 所以任何页面看到的都是同一份声明和同一组链接。
 */
export default function LegalNotice({ className, action }: { className?: string; action?: ReactNode }) {
  const latestChangelog = getLatestChangelogEntry();
  const links = (
    <nav aria-label="法律信息" className="flex flex-wrap items-center gap-x-6 md:max-xl:peer-data-[footer-trigger]:gap-x-2">
      <ExamScopeFooterLink />
      <ChangelogFooterLink shortDate={latestChangelog.shortDate} />
      <QqGroupTrigger className={cn(LINK_CLASS, "min-w-11 cursor-pointer justify-center")} />
      <ThemeToggle />
      {LEGAL_LINKS.map((link) => (
        <Link key={link.href} href={link.href} className={LINK_CLASS}>
          {link.label}
        </Link>
      ))}
      {ICP_FILING ? (
        <a href={ICP_FILING_URL} target="_blank" rel="noreferrer" className={LINK_CLASS}>
          {ICP_FILING}
        </a>
      ) : null}
    </nav>
  );

  return (
    <div
      className={cn(
        "flex flex-col gap-x-8 text-[13px] leading-6 text-ink/70 md:flex-row md:flex-wrap md:items-center md:justify-between",
        action && "has-[[data-footer-trigger]]:flex-row has-[[data-footer-trigger]]:flex-wrap has-[[data-footer-trigger]]:gap-x-2",
        className
      )}
    >
      <p className="py-2 md:py-0">{SITE_DISCLAIMER_SHORT}</p>
      {action ? (
        // 手机上入口与声明同排，平板上随链接一起换行，避免独占一行。
        <div className="contents flex-wrap items-center gap-x-2 md:has-[[data-footer-trigger]]:flex">
          {action}
          {links}
        </div>
      ) : links}
    </div>
  );
}
