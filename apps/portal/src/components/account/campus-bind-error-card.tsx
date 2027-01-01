"use client";

import Link from "next/link";
import { useEffect, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  campusBindStageLabel,
  formatCampusBindDiagnostics,
  type CampusBindFeedback,
} from "@/lib/api/mcp-access";

const IDS_BROWSER_CODES = new Set([
  "IDS_CAPTCHA_REQUIRED",
  "IDS_MFA_REQUIRED",
  "IDS_PASSWORD_CHANGE_REQUIRED",
  "IDS_SECURITY_ACTION_REQUIRED",
  "IDS_ACCOUNT_LOCKED",
  "IDS_REDIRECT_FAILED",
]);

const JW_BROWSER_CODES = new Set([
  "JW_CAPTCHA_REQUIRED",
  "JW_ACCOUNT_LOCKED",
  "JW_REDIRECT_FAILED",
]);

const CREDENTIAL_CHECK_CODES = new Set([
  "BIND_INVALID_INPUT",
  "IDS_INVALID_CREDENTIALS",
  "JW_INVALID_CREDENTIALS",
  "INVALID_REQUEST",
]);

const MAINTAINER_REPORT_CODES = new Set([
  "IDS_PROTOCOL_ERROR",
  "JW_PROTOCOL_ERROR",
]);

const secondaryLinkClass =
  "inline-flex min-h-11 items-center gap-1.5 border border-ink/40 bg-transparent px-3 text-xs font-medium text-ink transition-colors hover:border-ink hover:bg-ink/5 active:border-ink active:bg-ink/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-focus-ring motion-reduce:transition-none";

function CopyIcon({ copied }: { copied: boolean }) {
  if (copied) {
    return (
      <svg
        viewBox="0 0 16 16"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.75"
        strokeLinecap="square"
        strokeLinejoin="miter"
        aria-hidden="true"
        className="size-4 shrink-0 text-ink transition-transform duration-150 motion-reduce:transition-none"
      >
        <path d="M3 8.5L6.5 12L13 4.5" />
      </svg>
    );
  }
  return (
    <svg
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="square"
      strokeLinejoin="miter"
      aria-hidden="true"
      className="size-4 shrink-0 text-ink transition-transform duration-150 motion-reduce:transition-none"
    >
      <rect x="5.5" y="5.5" width="8" height="8" />
      <path d="M10.5 5.5V2.5H2.5V10.5H5.5" />
    </svg>
  );
}

function ChevronIcon({ open }: { open: boolean }) {
  return (
    <svg
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="square"
      strokeLinejoin="miter"
      aria-hidden="true"
      className={`size-4 shrink-0 text-ink transition-transform duration-150 motion-reduce:transition-none ${open ? "rotate-180" : ""}`}
    >
      <path d="M4 6L8 10L12 6" />
    </svg>
  );
}

export function CampusBindErrorCard({
  feedback,
  onFocusUsername,
  onFocusPassword,
}: {
  feedback: CampusBindFeedback;
  onFocusUsername?: () => void;
  onFocusPassword?: () => void;
}) {
  const detailsId = useId();
  const [detailsOpen, setDetailsOpen] = useState(false);
  const [copyState, setCopyState] = useState<"idle" | "copied" | "failed">("idle");
  const copyTimer = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimer.current !== null) window.clearTimeout(copyTimer.current);
    };
  }, []);

  async function copyDiagnostics() {
    if (copyTimer.current !== null) {
      window.clearTimeout(copyTimer.current);
      copyTimer.current = null;
    }
    try {
      await navigator.clipboard.writeText(formatCampusBindDiagnostics(feedback));
      setCopyState("copied");
      copyTimer.current = window.setTimeout(() => {
        setCopyState("idle");
        copyTimer.current = null;
      }, 2000);
    } catch {
      setCopyState("failed");
    }
  }

  const showIdsLink = IDS_BROWSER_CODES.has(feedback.code);
  const showJwLink = JW_BROWSER_CODES.has(feedback.code);
  const showCredentialFocus = CREDENTIAL_CHECK_CODES.has(feedback.code);
  const showMaintainerLink = MAINTAINER_REPORT_CODES.has(feedback.code);
  const hasRedirectHosts = Boolean(feedback.fromHost || feedback.toHost);
  const showDetailCode = Boolean(feedback.detailCode && feedback.detailCode !== feedback.reason);

  return (
    <div
      data-campus-bind-error={feedback.code}
      className="max-w-xl border border-ink border-l-2 border-l-accent bg-paper-raised"
    >
      <div role="alert">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-mono text-xs font-semibold text-accent-text">绑定未完成</span>
            {feedback.retryable ? (
              <span className="border border-ink/30 bg-paper px-2 py-0.5 text-xs font-medium text-ink">
                可重试
              </span>
            ) : (
              <span className="bg-ink px-2 py-0.5 text-xs font-medium text-paper">需先处理</span>
            )}
          </div>
          <code className="break-all font-mono text-xs text-ink/70">{feedback.code}</code>
        </div>

        <div className="space-y-3 px-4 pt-4">
          <p className="text-base font-medium leading-6 text-ink">{feedback.text}</p>

          <div className="border-l-2 border-ink bg-paper px-3.5 py-2.5">
            <p className="text-xs font-semibold text-ink">下一步建议</p>
            <p className="mt-1 text-sm leading-6 text-ink/70">{feedback.actionHint}</p>
          </div>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2 px-4 pt-3.5 pb-4">
          {feedback.retryable && onFocusPassword && (
            <Button type="button" variant="outline" size="sm" onClick={onFocusPassword}>
              重新填写密码重试
            </Button>
          )}
          {!feedback.retryable && showCredentialFocus && onFocusUsername && (
            <Button type="button" variant="outline" size="sm" onClick={onFocusUsername}>
              核对学号与密码
            </Button>
          )}
          {showIdsLink && (
            <a
              href="https://ids.henu.edu.cn"
              target="_blank"
              rel="noopener noreferrer"
              className={secondaryLinkClass}
            >
              前往统一认证
              <span aria-hidden="true">↗</span>
            </a>
          )}
          {showJwLink && (
            <a
              href="https://xk.henu.edu.cn"
              target="_blank"
              rel="noopener noreferrer"
              className={secondaryLinkClass}
            >
              前往教务系统
              <span aria-hidden="true">↗</span>
            </a>
          )}
          {!feedback.retryable && (showIdsLink || showJwLink) && onFocusPassword && (
            <Button type="button" variant="outline" size="sm" onClick={onFocusPassword}>
              处理后重新绑定
            </Button>
          )}
          {showMaintainerLink && (
            <Link href="/account/tickets" className={secondaryLinkClass}>
              前往工单反馈
            </Link>
          )}
      </div>

      <div className="border-t border-line bg-paper">
        <button
          type="button"
          aria-expanded={detailsOpen}
          aria-controls={detailsId}
          onClick={() => setDetailsOpen((open) => !open)}
          className="flex min-h-11 w-full items-center justify-between gap-2 px-4 py-2.5 text-left text-xs font-medium text-ink transition-colors hover:bg-ink/5 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transition-none"
        >
          <span>排查详情</span>
          <span className="inline-flex items-center gap-1.5 text-ink/70">
            <span>{detailsOpen ? "收起" : "展开"}</span>
            <ChevronIcon open={detailsOpen} />
          </span>
        </button>

        {detailsOpen && (
          <div id={detailsId} className="space-y-3 border-t border-line px-4 py-3.5">
            <dl className="grid grid-cols-1 gap-x-6 gap-y-2.5 sm:grid-cols-2">
              <div className="min-w-0">
                <dt className="text-xs text-ink/70">错误码</dt>
                <dd className="mt-0.5 break-all font-mono text-xs text-ink">{feedback.code}</dd>
              </div>

              <div className="min-w-0">
                <dt className="text-xs text-ink/70">阶段</dt>
                <dd className="mt-0.5 break-all text-xs text-ink">
                  <span className="font-mono">{feedback.stage}</span>
                  <span className="ml-1.5 text-ink/70">（{campusBindStageLabel(feedback.stage)}）</span>
                </dd>
              </div>

              <div className="min-w-0">
                <dt className="text-xs text-ink/70">原因</dt>
                <dd className="mt-0.5 break-all font-mono text-xs text-ink">{feedback.reason}</dd>
              </div>

              {showDetailCode && (
                <div className="min-w-0">
                  <dt className="text-xs text-ink/70">细分原因</dt>
                  <dd className="mt-0.5 break-all font-mono text-xs text-ink">{feedback.detailCode}</dd>
                </div>
              )}

              {feedback.redirectReason && (
                <div className="min-w-0">
                  <dt className="text-xs text-ink/70">跳转原因</dt>
                  <dd className="mt-0.5 break-all font-mono text-xs text-ink">{feedback.redirectReason}</dd>
                </div>
              )}

              {hasRedirectHosts && (
                <div className="min-w-0">
                  <dt className="text-xs text-ink/70">跳转主机</dt>
                  <dd className="mt-0.5 break-all font-mono text-xs text-ink">
                    {feedback.fromHost ?? "未标明"} → {feedback.toHost ?? "未标明"}
                  </dd>
                </div>
              )}

              {feedback.httpStatus !== undefined && (
                <div className="min-w-0">
                  <dt className="text-xs text-ink/70">状态码</dt>
                  <dd className="mt-0.5 font-mono text-xs text-ink">{feedback.httpStatus}</dd>
                </div>
              )}

              <div className="min-w-0">
                <dt className="text-xs text-ink/70">是否可重试</dt>
                <dd className="mt-0.5 text-xs text-ink">
                  {feedback.retryable ? "是" : "否"}
                </dd>
              </div>

              {feedback.requestId && (
                <div className="min-w-0 sm:col-span-2">
                  <dt className="text-xs text-ink/70">排查编号</dt>
                  <dd className="mt-0.5 break-all font-mono text-xs text-ink">{feedback.requestId}</dd>
                </div>
              )}
            </dl>

            <div className="flex flex-wrap items-center gap-3 border-t border-line pt-3">
              <Button
                type="button"
                variant="outline"
                size="sm"
                data-copy-state={copyState}
                onClick={() => void copyDiagnostics()}
              >
                <CopyIcon copied={copyState === "copied"} />
                <span>{copyState === "copied" ? "已复制排查信息" : "复制排查信息"}</span>
              </Button>
              <span role="status" className="text-xs leading-5 text-ink/70">
                {copyState === "copied"
                  ? "已复制脱敏排查信息（不含学号与密码）"
                  : copyState === "failed"
                    ? "复制失败，请手动选中上方字段复制。"
                    : "仅含脱敏排查字段，不含学号与密码"}
              </span>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
