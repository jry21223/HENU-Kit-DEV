"use client";

import { useEffect, useMemo, useState, useSyncExternalStore } from "react";
import {
  fetchPracticeBankDifficulty,
  formatPortalError,
  PortalUnauthorizedError,
  redirectToLogin,
  upsertPracticeBankDifficultyRating,
} from "@/lib/api/client";
import type {
  PracticeBankDifficultyDetail,
  PracticeCommunityDifficulty,
  PracticeObjectiveDifficulty,
  SubjectiveDifficultyRating,
} from "@/lib/api/types";
import { authStore } from "@/lib/auth/store";
import { cn } from "@/lib/cn";
import {
  DIFFICULTY_LEVEL_LABELS,
  difficultyDistributionPercents,
  formatRatingUpdatedDate,
  SUBJECTIVE_RATING_OPTIONS,
  subjectiveRatingLabel,
} from "@/lib/practice/difficulty";
import { useIdempotencyKey } from "@/lib/practice/use-idempotency-key";

interface BankDifficultyPanelProps {
  bankID: string;
  initialObjective?: PracticeObjectiveDifficulty;
  initialCommunity?: PracticeCommunityDifficulty;
  refreshKey?: number;
  className?: string;
}

function objectiveLevelClass(level: PracticeObjectiveDifficulty["level"]): string {
  if (level === "hard") return "border-accent bg-accent/5 text-accent-text";
  if (level === "medium") return "border-ink/40 bg-paper text-ink";
  return "border-line bg-paper text-ink/80";
}

export function BankDifficultyPanel({
  bankID,
  initialObjective,
  initialCommunity,
  refreshKey = 0,
  className,
}: BankDifficultyPanelProps) {
  const { user, ready: authReady } = useSyncExternalStore(
    authStore.subscribe,
    authStore.get,
    authStore.getServer
  );
  const [detail, setDetail] = useState<PracticeBankDifficultyDetail | null>(null);
  const [loadedBankKey, setLoadedBankKey] = useState<string>("");
  const [submittingRating, setSubmittingRating] = useState<SubjectiveDifficultyRating | null>(null);
  const [statusMessage, setStatusMessage] = useState<string>("");
  const [submitError, setSubmitError] = useState<string>("");
  const ratingKeys = useIdempotencyKey("practice-difficulty-rating");

  const requestKey = `${bankID}:${user?.uid ?? "guest"}:${refreshKey}`;

  useEffect(() => {
    let cancelled = false;
    void fetchPracticeBankDifficulty(bankID)
      .then((response) => {
        if (cancelled) return;
        setDetail(response.data);
        setLoadedBankKey(requestKey);
      })
      .catch(() => {
        if (cancelled) return;
        setDetail(null);
        setLoadedBankKey(requestKey);
      });
    return () => {
      cancelled = true;
    };
  }, [bankID, requestKey]);

  const effectiveObjective = detail?.objective_difficulty ?? initialObjective;
  const effectiveCommunity = detail?.community_difficulty ?? initialCommunity;
  const loading = loadedBankKey !== requestKey;
  const myRatingUpdatedDate = formatRatingUpdatedDate(detail?.my_rating_updated_at);

  const percents = useMemo(
    () =>
      effectiveCommunity
        ? difficultyDistributionPercents(effectiveCommunity)
        : { easy: 0, medium: 0, hard: 0 },
    [effectiveCommunity]
  );

  // 后台难度接口不可用且目录也未携带摘要时静默收起，不干扰主刷题流程。
  if (!loading && !detail && !effectiveObjective && !effectiveCommunity) {
    return null;
  }

  const handleRate = async (rating: SubjectiveDifficultyRating) => {
    if (submittingRating !== null) return;
    if (!user) {
      redirectToLogin(window.location.pathname + window.location.search);
      return;
    }
    const hadRating = detail?.my_rating !== null && detail?.my_rating !== undefined;
    const scope = `rating:${bankID}:${rating}`;
    const idempotencyKey = ratingKeys.obtain(scope);
    setSubmittingRating(rating);
    setSubmitError("");
    setStatusMessage("");
    try {
      const response = await upsertPracticeBankDifficultyRating(bankID, rating, idempotencyKey);
      ratingKeys.clear(scope);
      setDetail(response.data);
      const label = subjectiveRatingLabel(rating);
      setStatusMessage(hadRating ? `体感评价已更新：${label}` : `体感评价已保存：${label}`);
    } catch (error) {
      if (error instanceof PortalUnauthorizedError) {
        redirectToLogin(window.location.pathname + window.location.search);
        return;
      }
      setSubmitError(formatPortalError(error));
    } finally {
      setSubmittingRating(null);
    }
  };

  return (
    <section
      data-testid="bank-difficulty-panel"
      aria-label="题库难度参考与体感评价"
      className={cn("border border-ink/25 bg-paper p-5 md:p-6", className)}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="font-mono text-xs text-ink/60">
          <span className="tracking-[0.25em] text-accent-text">DIFFICULTY</span>
          <span className="mx-2" aria-hidden="true">/</span>
          难度参考
        </p>
        {loading && (
          <span className="font-mono text-xs text-ink/60">同步中…</span>
        )}
      </div>

      <div className="mt-4 grid gap-4 sm:grid-cols-2">
        <div
          data-testid="objective-difficulty-box"
          className="border border-line bg-paper-raised p-4"
        >
          <p className="font-mono text-xs text-ink/60">客观正确率</p>
          {effectiveObjective &&
          effectiveObjective.level !== "insufficient_data" &&
          effectiveObjective.correct_rate != null ? (
            <>
              <div className="mt-2 flex items-baseline gap-3">
                <span className="font-display text-3xl font-bold text-ink">
                  {Math.round(effectiveObjective.correct_rate * 100)}%
                </span>
                <span
                  className={cn(
                    "border px-2 py-0.5 font-mono text-xs",
                    objectiveLevelClass(effectiveObjective.level)
                  )}
                >
                  {DIFFICULTY_LEVEL_LABELS[effectiveObjective.level]}
                </span>
              </div>
              <p className="mt-2 font-mono text-xs text-ink/60">
                全站 {effectiveObjective.sample_count} 次有效作答
              </p>
              <p className="mt-1 font-mono text-xs text-ink/60">
                ≥75% 偏易 · 50%–74% 适中 · &lt;50% 偏难
              </p>
            </>
          ) : (
            <>
              <p className="mt-2 font-display text-lg font-bold text-ink">难度统计中</p>
              <p className="mt-2 font-mono text-xs leading-5 text-ink/60">
                已累计 {effectiveObjective?.sample_count ?? 0} / 20 次有效作答，满 20 次后自动评定。
              </p>
            </>
          )}
        </div>

        <div
          data-testid="community-difficulty-box"
          className="border border-line bg-paper-raised p-4"
        >
          <div className="flex items-baseline justify-between gap-2">
            <p className="font-mono text-xs text-ink/60">同学体感评价</p>
            {effectiveCommunity && effectiveCommunity.rating_count > 0 ? (
              <span className="font-mono text-xs text-ink">
                {effectiveCommunity.summary_level === "insufficient_data"
                  ? `评价积累中（${effectiveCommunity.rating_count} 人）`
                  : `${DIFFICULTY_LEVEL_LABELS[effectiveCommunity.summary_level]}（${effectiveCommunity.rating_count} 人）`}
              </span>
            ) : (
              <span className="font-mono text-xs text-ink/60">暂无评价</span>
            )}
          </div>

          <div className="mt-3 space-y-2">
            {SUBJECTIVE_RATING_OPTIONS.map((option) => {
              const count = effectiveCommunity?.distribution[option.level] ?? 0;
              const pct = percents[option.level];
              return (
                <div key={option.level} className="flex items-center gap-2 font-mono text-xs">
                  <span className="w-8 shrink-0 text-ink">{option.label}</span>
                  <div className="h-2 flex-1 bg-ink/10" aria-hidden="true">
                    <div
                      className={cn(
                        "h-full transition-all",
                        option.level === "hard" ? "bg-accent" : "bg-ink"
                      )}
                      style={{ width: `${pct}%` }}
                    />
                  </div>
                  <span className="w-11 shrink-0 text-right text-ink/60">{count} 人</span>
                </div>
              );
            })}
          </div>
        </div>
      </div>

      {detail && (
        <div
          data-testid="difficulty-rating-controls"
          className="mt-4 border-t border-line pt-4"
        >
          {!authReady ? (
            <p className="font-mono text-xs text-ink/60">正在读取账户状态…</p>
          ) : !user ? (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <p className="text-xs leading-5 text-ink/60">
                登录后，在本题库作答满 {detail.required_count} 题或完成 {detail.required_sessions} 轮练习即可评价体感难度。
              </p>
              <button
                type="button"
                onClick={() =>
                  redirectToLogin(window.location.pathname + window.location.search)
                }
                className="min-h-11 border border-ink/30 px-4 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper"
              >
                登录后评价
              </button>
            </div>
          ) : !detail.can_rate ? (
            <p
              data-testid="difficulty-rating-gate-hint"
              className="border border-line bg-ink/5 px-4 py-3 text-xs leading-6 text-ink/65"
            >
              在本题库作答满 {detail.required_count} 题或完成 {detail.required_sessions} 轮练习后即可评价体感难度（当前已作答 {detail.answered_count}/{detail.required_count} 题）。
            </p>
          ) : (
            <div>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="font-mono text-xs text-ink">我的体感评价</p>
                <p className="font-mono text-xs text-ink/60">
                  {detail.my_rating
                    ? myRatingUpdatedDate
                      ? `已评为「${subjectiveRatingLabel(detail.my_rating)}」（${myRatingUpdatedDate}），点击可随时修改`
                      : `已评为「${subjectiveRatingLabel(detail.my_rating)}」，点击可随时修改`
                    : "结合本题库作答体验，点选一档即可提交"}
                </p>
              </div>
              <div
                role="group"
                aria-label="评价本题库体感难度"
                className="mt-3 grid grid-cols-3 gap-2"
              >
                {SUBJECTIVE_RATING_OPTIONS.map((option) => {
                  const selected = detail.my_rating === option.value;
                  const busy = submittingRating !== null;
                  return (
                    <button
                      key={option.value}
                      type="button"
                      data-testid={`difficulty-rate-${option.level}`}
                      aria-pressed={selected}
                      disabled={busy}
                      onClick={() => void handleRate(option.value)}
                      className={cn(
                        "min-h-11 border px-3 py-2 font-mono text-xs transition-colors motion-reduce:transition-none",
                        selected
                          ? "border-ink bg-ink text-paper"
                          : "border-ink/30 bg-paper text-ink hover:border-ink hover:bg-ink/5",
                        busy && "cursor-wait opacity-70"
                      )}
                    >
                      {submittingRating === option.value ? "提交中…" : option.label}
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          <div role="status" className={statusMessage ? "mt-3" : undefined}>
            {statusMessage && (
              <p className="font-mono text-xs text-ink">{statusMessage}</p>
            )}
          </div>
          {submitError && (
            <p
              role="alert"
              className="mt-3 border border-accent bg-accent/5 px-3 py-2 font-mono text-xs text-accent-text"
            >
              {submitError}
            </p>
          )}
        </div>
      )}
    </section>
  );
}
