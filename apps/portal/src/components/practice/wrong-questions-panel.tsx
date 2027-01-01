"use client";

import { useCallback, useEffect, useState } from "react";
import { EmptyBlock, ErrorBanner, LoadingBlock } from "@/components/data-state";
import FavoritesLoginPrompt from "@/components/practice/favorites-login-prompt";
import PracticeExportDialog from "@/components/practice/practice-export-dialog";
import { PracticeAskAiWidget } from "@/components/practice/practice-ask-ai";
import QuestionMarkdown from "@/components/practice/question-markdown";
import {
  fetchPracticeReviewQuestions,
  formatPortalError,
  portalErrorRequestId,
  PortalUnauthorizedError,
} from "@/lib/api/client";
import type {
  PracticeReviewBankCount,
  PracticeReviewQuestion,
} from "@/lib/api/types";
import { cn } from "@/lib/cn";
import type { PracticeAskAiQuestionContext } from "@/lib/practice/ask-ai";
import {
  formatReferenceAnswer,
  hasQuestionAnalysis,
  optionLetter,
  questionTypeLabel,
} from "@/lib/practice/review-export";

const WRONG_PAGE_SIZE = 20;

type WrongPanelState =
  | { status: "loading" }
  | { status: "anonymous" }
  | { status: "error"; message: string; requestId: string | null }
  | {
      status: "ready";
      total: number;
      hasMore: boolean;
      nextOffset: number | null;
      banks: PracticeReviewBankCount[];
      items: PracticeReviewQuestion[];
    };

function WrongQuestionCard({
  item,
  index,
  onAskAi,
}: {
  item: PracticeReviewQuestion;
  index: number;
  onAskAi: (target: {
    questionKey: string;
    questionLabel: string;
    context: PracticeAskAiQuestionContext;
  }) => void;
}) {
  const [revealed, setRevealed] = useState(false);
  const answerText = formatReferenceAnswer(item);
  const showAnalysis = hasQuestionAnalysis(item);
  const wrongCount =
    item.attempt_count !== undefined && item.correct_count !== undefined
      ? Math.max(1, item.attempt_count - item.correct_count)
      : null;

  return (
    <article
      data-testid="practice-wrong-question-card"
      className="border border-ink/25 bg-paper-raised p-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line pb-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-mono text-xs font-bold text-accent-text">
            W-{String(index + 1).padStart(2, "0")}
          </span>
          <span className="border border-ink/40 px-1.5 py-0.5 font-mono text-xs text-ink">
            {questionTypeLabel(item.type)}
          </span>
          <span className="font-mono text-xs text-ink/65">
            {item.bank_name}
            {item.chapter ? ` · ${item.chapter}` : ""}
          </span>
        </div>
        {wrongCount !== null && (
          <span className="font-mono text-xs text-ink/60">
            累计错 {wrongCount} 次
          </span>
        )}
      </div>

      <div className="mt-4 text-sm leading-7 text-ink">
        <QuestionMarkdown content={item.content} />
      </div>

      {(item.type === "single" || item.type === "multi") &&
        item.options &&
        item.options.length > 0 && (
          <ul className="mt-3 space-y-1.5 border-t border-line pt-3 text-sm leading-6 text-ink">
            {item.options.map((opt, optIdx) => (
              <li key={optIdx} className="flex items-start gap-2">
                <span className="shrink-0 font-mono text-xs font-bold leading-6 text-ink/70">
                  {optionLetter(optIdx)}.
                </span>
                <div className="min-w-0 flex-1">
                  <QuestionMarkdown content={opt} option />
                </div>
              </li>
            ))}
          </ul>
        )}

      <div className="mt-4 flex flex-wrap items-center justify-between gap-3 border-t border-line pt-3">
        <button
          type="button"
          onClick={() => setRevealed((prev) => !prev)}
          aria-expanded={revealed}
          className="inline-flex min-h-11 items-center border border-ink/30 px-3 py-1.5 font-mono text-xs text-ink transition-colors hover:border-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
        >
          {revealed ? "收起答案与解析" : "查看答案与解析"}
        </button>
        <button
          type="button"
          data-testid={`practice-wrong-ask-ai-${index}`}
          onClick={() =>
            onAskAi({
              questionKey: `${item.question_id}:${item.question_version_id}`,
              questionLabel: `W-${String(index + 1).padStart(2, "0")}`,
              context: {
                bank_id: item.bank_id,
                question_id: item.question_id,
                bank_name: item.bank_name,
                chapter: item.chapter,
                question_type: item.type,
                stem: item.content,
                ...(item.options && item.options.length > 0 ? { options: item.options } : {}),
                submitted: revealed,
                ...(revealed ? { correct: false } : {}),
                ...(revealed && answerText ? { expected_answer: answerText } : {}),
                ...(revealed && showAnalysis ? { analysis: item.analysis } : {}),
              },
            })
          }
          className="inline-flex min-h-11 items-center gap-1.5 rounded-full border border-ink bg-ink px-4 py-1.5 text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
        >
          问 AI
        </button>
      </div>

      {revealed && (
        <div className="mt-3 border-l-2 border-accent bg-accent/5 px-4 py-3 text-sm leading-6">
          <div className="flex flex-wrap items-baseline gap-1.5">
            <span className="shrink-0 font-mono text-xs font-bold text-accent-text">
              参考答案：
            </span>
            <div className="min-w-0 flex-1 font-medium text-ink">
              {answerText ? <QuestionMarkdown content={answerText} option /> : <span>—</span>}
            </div>
          </div>
          {showAnalysis && (
            <div className="mt-2 border-t border-line pt-2 text-xs leading-6 text-ink/80">
              <span className="font-mono font-bold text-ink/70">解析：</span>
              <QuestionMarkdown content={item.analysis} className="mt-1" />
            </div>
          )}
        </div>
      )}
    </article>
  );
}

export default function WrongQuestionsPanel() {
  const [selectedBankID, setSelectedBankID] = useState("");
  const [state, setState] = useState<WrongPanelState>({ status: "loading" });
  const [loadingMore, setLoadingMore] = useState(false);
  const [loadMoreError, setLoadMoreError] = useState<string | null>(null);
  const [askAiTarget, setAskAiTarget] = useState<{
    questionKey: string;
    questionLabel: string;
    context: PracticeAskAiQuestionContext;
  } | null>(null);
  const [askAiOpen, setAskAiOpen] = useState(false);

  const loadFirstPage = useCallback(async (bankID: string) => {
    setState({ status: "loading" });
    setLoadMoreError(null);
    try {
      const response = await fetchPracticeReviewQuestions({
        source: "wrong",
        bankID: bankID || undefined,
        limit: WRONG_PAGE_SIZE,
        offset: 0,
      });
      const page = response.data;
      setState({
        status: "ready",
        total: page.total,
        hasMore: page.has_more,
        nextOffset: page.next_offset,
        banks: page.banks,
        items: page.items,
      });
    } catch (error) {
      if (error instanceof PortalUnauthorizedError) {
        setState({ status: "anonymous" });
        return;
      }
      setState({
        status: "error",
        message: formatPortalError(error),
        requestId: portalErrorRequestId(error),
      });
    }
  }, []);

  useEffect(() => {
    const timer = window.setTimeout(() => void loadFirstPage(selectedBankID), 0);
    return () => window.clearTimeout(timer);
  }, [loadFirstPage, selectedBankID]);

  const handleLoadMore = async () => {
    if (state.status !== "ready" || !state.hasMore || loadingMore) return;
    const offset = state.nextOffset ?? state.items.length;
    setLoadingMore(true);
    setLoadMoreError(null);
    try {
      const response = await fetchPracticeReviewQuestions({
        source: "wrong",
        bankID: selectedBankID || undefined,
        limit: WRONG_PAGE_SIZE,
        offset,
      });
      const page = response.data;
      setState((current) => {
        if (current.status !== "ready") return current;
        const existing = new Set(current.items.map((item) => item.question_id));
        const appended = page.items.filter((item) => !existing.has(item.question_id));
        return {
          status: "ready",
          total: page.total,
          hasMore: page.has_more,
          nextOffset: page.next_offset,
          banks: page.banks,
          items: [...current.items, ...appended],
        };
      });
    } catch (error) {
      if (error instanceof PortalUnauthorizedError) {
        setState({ status: "anonymous" });
        return;
      }
      setLoadMoreError(formatPortalError(error));
    } finally {
      setLoadingMore(false);
    }
  };

  if (state.status === "loading") {
    return (
      <section data-testid="practice-wrong-loading" className="mt-8">
        <LoadingBlock label="正在读取错题本" />
      </section>
    );
  }

  if (state.status === "anonymous") {
    return (
      <section data-testid="practice-wrong-anonymous">
        <FavoritesLoginPrompt next="/practice/favorites?tab=wrong" />
      </section>
    );
  }

  if (state.status === "error") {
    return (
      <section data-testid="practice-wrong-error" className="mt-8">
        <ErrorBanner
          message={state.message}
          requestId={state.requestId}
          onRetry={() => void loadFirstPage(selectedBankID)}
        />
      </section>
    );
  }

  const totalAcrossBanks = state.banks.reduce((sum, bank) => sum + bank.count, 0);
  const selectedBank = state.banks.find((bank) => bank.bank_id === selectedBankID);

  return (
    <section data-testid="practice-wrong-panel" className="mt-8">
      {/* Toolbar: Bank Filter + Export Action */}
      <div className="flex flex-wrap items-center justify-between gap-4 border border-ink/25 bg-paper-raised p-4">
        <div>
          <p className="font-mono text-xs text-ink/60">
            当前筛选：{selectedBank ? selectedBank.bank_name : "全部题库"}
          </p>
          <p
            data-testid="practice-wrong-filtered-count"
            className="mt-1 font-display text-lg font-bold text-ink"
          >
            共 {state.total} 道错题可导出
          </p>
        </div>
        <PracticeExportDialog
          source="wrong"
          bankOptions={state.banks}
          initialBankID={selectedBankID}
          availableCount={state.total}
        />
      </div>

      {/* Bank Filter Pills */}
      {state.banks.length > 0 && (
        <div
          className="mt-4 flex flex-wrap gap-2"
          role="group"
          aria-label="按题库筛选错题"
        >
          <button
            type="button"
            data-testid="practice-wrong-bank-all"
            onClick={() => setSelectedBankID("")}
            aria-pressed={selectedBankID === ""}
            className={cn(
              "min-h-11 border px-3 py-2 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring",
              selectedBankID === ""
                ? "border-ink bg-ink text-paper"
                : "border-ink/25 bg-paper-raised text-ink hover:border-ink"
            )}
          >
            全部题库（{totalAcrossBanks}）
          </button>
          {state.banks.map((bank) => {
            const active = selectedBankID === bank.bank_id;
            return (
              <button
                key={bank.bank_id}
                type="button"
                data-testid={`practice-wrong-bank-${bank.bank_id}`}
                onClick={() => setSelectedBankID(bank.bank_id)}
                aria-pressed={active}
                className={cn(
                  "min-h-11 border px-3 py-2 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring",
                  active
                    ? "border-ink bg-ink text-paper"
                    : "border-ink/25 bg-paper-raised text-ink hover:border-ink"
                )}
              >
                {bank.bank_name}（{bank.count}）
              </button>
            );
          })}
        </div>
      )}

      {/* Question List */}
      {state.items.length === 0 ? (
        <div className="mt-6">
          <EmptyBlock
            label={
              selectedBank
                ? `「${selectedBank.bank_name}」暂无待复习错题`
                : "目前没有错题记录，答错的题目会自动收入错题本"
            }
            action={{ label: "去题库", href: "/practice" }}
          />
        </div>
      ) : (
        <>
          <div className="mt-6 space-y-4">
            {state.items.map((item, index) => (
              <WrongQuestionCard
                key={item.question_id}
                item={item}
                index={index}
                onAskAi={(target) => {
                  setAskAiTarget(target);
                  setAskAiOpen(true);
                }}
              />
            ))}
          </div>

          {loadMoreError && (
            <p role="alert" className="mt-4 font-mono text-xs text-accent-text">
              {loadMoreError}
            </p>
          )}

          {state.hasMore && (
            <div className="mt-6 flex justify-center">
              <button
                type="button"
                disabled={loadingMore}
                onClick={() => void handleLoadMore()}
                className="min-h-11 border border-ink bg-paper-raised px-6 py-2.5 font-mono text-xs text-ink transition-colors hover:border-accent hover:bg-accent hover:text-ink disabled:cursor-not-allowed disabled:opacity-40 focus-visible:outline-2 focus-visible:outline-focus-ring"
              >
                {loadingMore ? "正在加载更多…" : `加载更多（已显示 ${state.items.length} / ${state.total}）`}
              </button>
            </div>
          )}
        </>
      )}

      {askAiTarget && (
        <PracticeAskAiWidget
          questionKey={askAiTarget.questionKey}
          questionLabel={askAiTarget.questionLabel}
          context={askAiTarget.context}
          open={askAiOpen}
          onOpenChange={setAskAiOpen}
          showFab={false}
        />
      )}
    </section>
  );
}
