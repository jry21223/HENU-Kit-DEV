"use client";

import { matchesSearchText } from "@/lib/search-text";
import {
  formatCommunityDifficultySummary,
  formatObjectiveDifficultyBadge,
} from "@/lib/practice/difficulty";
import { cn } from "@/lib/cn";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  buildPracticeQuizHref,
  fallbackLabelForBankParam,
  findMatchingPracticeBank,
} from "@/lib/practice/bank-lookup";
import {
  fetchPracticeFeedbackBoard,
  fetchQuizCraftCatalog,
  PortalNetworkError,
  portalErrorRequestId,
} from "@/lib/api/client";
import { quizCraftCatalogEnabled } from "@/lib/api/env";
import type { QuizCraftCatalogBank } from "@/lib/api/types";
import { usePersonalPracticeStats } from "@/lib/practice/personal-stats";
import { usePageEnter } from "@/components/practice/transition/use-page-enter";
import BankHero from "@/components/practice/bank-hero";
import { EmptyBlock, ErrorBanner, LoadingBlock } from "@/components/data-state";

const quizCraftCatalogIsEnabled = quizCraftCatalogEnabled();

function QuizCraftCatalogCard({
  bank,
  index,
}: {
  bank: QuizCraftCatalogBank;
  index: number;
}) {
  const href = buildPracticeQuizHref(bank);
  const objectiveBadge = formatObjectiveDifficultyBadge(bank.objective_difficulty);
  const communitySummary = formatCommunityDifficultySummary(bank.community_difficulty);
  return (
    <article
      data-testid="quizcraft-catalog"
      className="group border border-ink/25 bg-paper p-5"
    >
      <div className="flex items-start justify-between">
        <span className="font-mono text-xs text-accent-text">
          题库 {String(index + 1).padStart(2, "0")}
        </span>
        <span className="font-mono text-xs text-ink/60">
          {bank.available ? "可练习" : "暂不可用"}
        </span>
      </div>
      <h3 className="mt-3 font-display text-xl font-bold leading-snug">{bank.name}</h3>
      <p className="mt-2 font-mono text-xs text-ink/60">
        {bank.question_count} 题
      </p>
      {(objectiveBadge || communitySummary) && (
        <div
          data-testid="quizcraft-catalog-difficulty"
          className="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1.5 font-mono text-xs"
        >
          {objectiveBadge && (
            <span
              className={cn(
                "border px-2 py-0.5",
                objectiveBadge.level === "hard"
                  ? "border-accent bg-accent/5 text-accent-text"
                  : objectiveBadge.level === "medium"
                    ? "border-ink/30 text-ink"
                    : objectiveBadge.level === "easy"
                      ? "border-line text-ink/80"
                      : "border-line text-ink/60"
              )}
            >
              {objectiveBadge.text}
            </span>
          )}
          {communitySummary && (
            <span className="text-ink/60">{communitySummary}</span>
          )}
        </div>
      )}
      <div className="mt-5 border-t border-line pt-3">
        {bank.available ? (
          <Link
            data-testid="quizcraft-catalog-start"
            href={href}
            className="inline-flex min-h-11 items-center border border-ink px-3 font-mono text-xs transition-colors hover:bg-ink hover:text-paper"
          >
            开始刷题 →
          </Link>
        ) : (
          <span className="font-mono text-xs text-ink/60">
            当前版本暂不可练习
          </span>
        )}
      </div>
    </article>
  );
}

type LoadState = "loading" | "ready" | "error";

export default function PracticeBankPage() {
  usePageEnter(null);
  const router = useRouter();
  const { state: masteryState } = usePersonalPracticeStats();

  const [quizCraftBanks, setQuizCraftBanks] = useState<QuizCraftCatalogBank[]>([]);
  const [loadState, setLoadState] = useState<LoadState>("loading");
  const [error, setError] = useState<{ message: string; requestId: string | null } | null>(null);
  const [redirectingBank, setRedirectingBank] = useState<string | null>(null);

  const [query, setQuery] = useState("");
  const [resolvedFeedbackCount, setResolvedFeedbackCount] = useState<number | null>(null);
  const searchRef = useRef<HTMLDivElement>(null);
  const handledBankParamRef = useRef(false);

  const load = useCallback(async () => {
    setLoadState("loading");
    setError(null);
    if (!quizCraftCatalogIsEnabled) {
      // Browser flag off: render an empty, non-probing state. ADR-0036 removed
      // the legacy schools/banks → gateway cache → mock fallback chain, so
      // there is no other data source to try and nothing to probe.
      setQuizCraftBanks([]);
      setLoadState("ready");
      return;
    }
    try {
      const response = await fetchQuizCraftCatalog();
      const targetBankParam =
        !handledBankParamRef.current && typeof window !== "undefined"
          ? new URLSearchParams(window.location.search).get("bank")?.trim() ?? ""
          : "";
      if (targetBankParam) {
        handledBankParamRef.current = true;
        const matched = findMatchingPracticeBank(response.banks, targetBankParam);
        if (matched && matched.available) {
          setRedirectingBank(matched.name);
          router.replace(buildPracticeQuizHref(matched));
          return;
        }
        setQuery(fallbackLabelForBankParam(targetBankParam));
      }
      setQuizCraftBanks(response.banks);
      setLoadState("ready");
    } catch (loadError) {
      // The flag is a real-data cutover seam. Never replace a failed Core
      // read with legacy Portal API, cached, or local mock catalog data.
      setQuizCraftBanks([]);
      // 只有断网才让用户查网络；服务端答复了（带错误编号）就是服务那边的问题。
      setError({
        message:
          loadError instanceof PortalNetworkError
            ? "题库暂时加载不出来，请检查网络后重试。"
            : "题库暂时加载不出来，请稍后重试。",
        requestId: portalErrorRequestId(loadError),
      });
      setLoadState("error");
    }
  }, [router]);

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0);
    return () => window.clearTimeout(timer);
  }, [load]);

  useEffect(() => {
    if (!quizCraftCatalogIsEnabled) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      void fetchPracticeFeedbackBoard({ limit: 1, signal: controller.signal })
        .then((res) => {
          if (!controller.signal.aborted && typeof res.data?.summary?.resolved === "number") {
            setResolvedFeedbackCount(res.data.summary.resolved);
          }
        })
        .catch(() => {
          // 勘误计数是辅助信息，加载失败时保持静默入口，不干扰刷题主流程。
        });
    }, 0);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, []);

  const searching = query.trim().length > 0;
  const filteredQuizCraftBanks = useMemo(() => {
    if (!searching) return quizCraftBanks;
    return quizCraftBanks.filter((bank) => matchesSearchText(query, bank.name));
  }, [query, quizCraftBanks, searching]);
  const clearSearch = () => {
    setQuery("");
    // 清除搜索按钮会随空状态一起消失；焦点交给搜索区，键盘和读屏用户不丢位置。
    // 不直接聚焦搜索框：手机上会弹出输入法，挡住刚恢复的题库。
    searchRef.current?.focus();
  };

  return (
    <main>
      <BankHero
        query={query}
        onQueryChange={setQuery}
        catalogMode={quizCraftCatalogIsEnabled}
        masteryState={masteryState}
        searchRef={searchRef}
      />

      <div data-block className="border-t border-line">
        <div className="mx-auto flex max-w-site flex-wrap items-center justify-between gap-x-4 gap-y-1 px-5 py-2 md:px-8">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <p className="font-mono text-xs tracking-[0.3em] text-ink/60">
              <span className="text-accent-text">02</span>
              <span className="mx-2">/</span>
              BROWSE
            </p>
            {quizCraftCatalogIsEnabled && (
              <Link
                href="/practice/training"
                data-testid="practice-training-entry"
                className="inline-flex min-h-11 items-center gap-1 font-mono text-xs font-medium text-ink underline-offset-4 transition-colors hover:text-accent-text hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                <span>英语听力训练</span>
                <span aria-hidden="true">→</span>
              </Link>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <Link
              href="/practice/feedback"
              data-testid="practice-feedback-board-entry"
              className="inline-flex min-h-11 items-center gap-1.5 font-mono text-xs font-medium text-ink underline-offset-4 transition-colors hover:text-accent-text hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
            >
              <span>勘误看板</span>
              {resolvedFeedbackCount !== null && resolvedFeedbackCount > 0 ? (
                <span className="border border-ink/25 bg-paper-raised px-1.5 py-0.5 tabular-nums text-accent-text">
                  已修 {resolvedFeedbackCount}
                </span>
              ) : null}
              <span aria-hidden="true">→</span>
            </Link>
            <Link
              href="/exam-scope"
              className="inline-flex min-h-11 items-center font-mono text-xs font-medium text-accent-text underline-offset-4 transition-colors hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
            >
              期末范围墙 · 查范围 / 投稿 →
            </Link>
          </div>
        </div>
      </div>

      {loadState === "error" && error && (
        <div className="mx-auto max-w-site px-5 pt-6 md:px-8">
          <ErrorBanner message={error.message} requestId={error.requestId} onRetry={() => void load()} className="mb-6" />
        </div>
      )}

      {loadState === "loading" || redirectingBank ? (
        <div className="mx-auto max-w-site px-5 py-6 md:px-8 lg:py-10">
          <LoadingBlock label={redirectingBank ? `正在进入「${redirectingBank}」题库` : "加载题库"} />
        </div>
      ) : loadState === "error" ? null : (
        <div className="mx-auto max-w-site lg:flex">
          <div data-block className="flex-1 px-5 py-6 md:px-8 lg:py-10">
            {quizCraftCatalogIsEnabled ? (
              filteredQuizCraftBanks.length === 0 ? (
                <EmptyBlock
                  label={searching ? "无匹配题库" : "暂无题库"}
                  action={searching ? { label: "清除搜索", onClick: clearSearch } : undefined}
                />
              ) : (
                <div data-enter className="grid gap-5 md:grid-cols-2">
                  {filteredQuizCraftBanks.map((bank, index) => (
                    <QuizCraftCatalogCard
                      key={`${bank.bank_id}:${bank.bank_version_id}`}
                      bank={bank}
                      index={index}
                    />
                  ))}
                </div>
              )
            ) : (
              <EmptyBlock label="暂无题库" />
            )}
          </div>
        </div>
      )}
    </main>
  );
}
