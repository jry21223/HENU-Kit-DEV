"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  fetchPracticeFeedbackBoard,
  PortalNetworkError,
  portalErrorRequestId,
} from "@/lib/api/client";
import type {
  PracticeFeedbackBoardBank,
  PracticeFeedbackBoardData,
} from "@/lib/api/types";
import { cn } from "@/lib/cn";
import {
  filterSafeRecentResolved,
  formatFeedbackBoardDate,
  formatFeedbackBoardTimestamp,
  resolveFeedbackCategoryLabel,
  resolveProgressPercent,
} from "@/lib/practice/feedback-board";

type BoardState =
  | { status: "loading" }
  | { status: "ready"; data: PracticeFeedbackBoardData }
  | { status: "error"; message: string; requestId: string | null };

const BOARD_FETCH_LIMIT = 30;

function pendingTotalOf(item: {
  pending: number;
  in_progress: number;
  blocked: number;
}): number {
  return Math.max(0, item.pending + item.in_progress + item.blocked);
}

function BoardSkeleton() {
  return (
    <div
      role="status"
      aria-label="正在加载勘误看板"
      className="space-y-5 py-4"
    >
      <div className="grid grid-cols-3 border border-ink/25 bg-paper-raised dark:border-paper/25 dark:bg-ink">
        {[0, 1, 2].map((index) => (
          <div
            key={index}
            className="border-r border-line p-4 last:border-r-0 dark:border-line-dark"
          >
            <div className="h-3 w-14 bg-ink/10 dark:bg-paper/15" />
            <div className="mt-3 h-7 w-16 bg-ink/15 dark:bg-paper/20" />
          </div>
        ))}
      </div>
      <div className="grid gap-3 md:grid-cols-2">
        {[0, 1, 2, 3].map((index) => (
          <div
            key={index}
            className="h-24 border border-line bg-paper-raised p-4 dark:border-line-dark dark:bg-ink"
          >
            <div className="h-3 w-28 bg-ink/10 dark:bg-paper/15" />
            <div className="mt-3 h-4 w-3/4 bg-ink/10 dark:bg-paper/15" />
          </div>
        ))}
      </div>
      <p className="font-mono text-xs text-ink/60 dark:text-paper/65">
        正在加载题库勘误进度…
      </p>
    </div>
  );
}

function BankRowButton({
  bank,
  selected,
  onSelect,
}: {
  bank: PracticeFeedbackBoardBank;
  selected: boolean;
  onSelect: () => void;
}) {
  const activePending = pendingTotalOf(bank);
  const progress = resolveProgressPercent(bank.resolved, bank.total);
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-pressed={selected}
      data-testid={`feedback-bank-${bank.bank_key}`}
      className={cn(
        "group flex min-h-11 w-full flex-col justify-between border p-3.5 text-left transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transition-none",
        selected
          ? "border-ink border-r-2 border-b-2 bg-accent/5 dark:border-accent dark:bg-ink"
          : "border-ink/20 bg-paper-raised hover:border-ink dark:border-line-dark dark:bg-ink dark:hover:border-paper/60"
      )}
    >
      <div className="flex w-full items-start justify-between gap-2">
        <span className="min-w-0 font-display text-sm font-bold leading-snug text-ink dark:text-paper">
          {bank.bank_name}
        </span>
        <span
          className={cn(
            "shrink-0 font-mono text-xs font-medium tabular-nums",
            activePending > 0
              ? "text-accent-text dark:text-accent"
              : "text-ink/65 dark:text-paper/70"
          )}
        >
          {activePending > 0 ? `待修 ${activePending}` : "已清零"}
        </span>
      </div>

      <div className="mt-2.5 flex w-full items-center justify-between gap-2 font-mono text-xs tabular-nums text-ink/65 dark:text-paper/70">
        <span>已修复 {bank.resolved} 条</span>
        <span>
          {bank.last_resolved_at
            ? formatFeedbackBoardDate(bank.last_resolved_at)
            : "暂无修复"}
        </span>
      </div>

      <div
        aria-hidden="true"
        className="mt-2 h-1 w-full bg-ink/10 dark:bg-paper/15"
      >
        <div
          className={cn(
            "h-full",
            selected
              ? "bg-accent"
              : "bg-ink dark:bg-paper"
          )}
          style={{ width: `${progress}%` }}
        />
      </div>
    </button>
  );
}

export default function FeedbackBoardClient() {
  const [selectedBankId, setSelectedBankId] = useState<string>("");
  const [boardState, setBoardState] = useState<BoardState>({ status: "loading" });
  const [isRefreshing, setIsRefreshing] = useState(false);
  const requestCounterRef = useRef(0);

  const loadBoard = useCallback(
    async (bankId: string, options?: { soft?: boolean }) => {
      const seq = ++requestCounterRef.current;
      if (options?.soft) {
        setIsRefreshing(true);
      } else {
        setBoardState({ status: "loading" });
      }
      try {
        const res = await fetchPracticeFeedbackBoard({
          bankID: bankId || undefined,
          limit: BOARD_FETCH_LIMIT,
        });
        if (seq !== requestCounterRef.current) return;
        setBoardState({ status: "ready", data: res.data });
      } catch (err) {
        if (seq !== requestCounterRef.current) return;
        setBoardState({
          status: "error",
          message:
            err instanceof PortalNetworkError
              ? "网络连接异常，题库勘误看板暂时无法加载。"
              : "题库勘误看板暂时不可用，请稍后重试。",
          requestId: portalErrorRequestId(err),
        });
      } finally {
        if (seq === requestCounterRef.current) {
          setIsRefreshing(false);
        }
      }
    },
    []
  );

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void loadBoard(selectedBankId, { soft: boardState.status === "ready" });
    }, 0);
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedBankId, loadBoard]);

  const data = boardState.status === "ready" ? boardState.data : null;

  const safeRecentResolved = useMemo(
    () => filterSafeRecentResolved(data?.recent_resolved),
    [data]
  );

  const selectedBank = useMemo(() => {
    if (!selectedBankId || !data) return null;
    return data.by_bank.find((bank) => bank.bank_id === selectedBankId) ?? null;
  }, [data, selectedBankId]);

  const activePendingCount = data ? pendingTotalOf(data.summary) : 0;
  const resolveRate = data
    ? resolveProgressPercent(data.summary.resolved, data.summary.total_active)
    : 0;

  return (
    <main
      data-testid="practice-feedback-board"
      className="min-h-[calc(100svh-4rem)] overflow-x-clip bg-paper text-ink dark:bg-ink dark:text-paper"
    >
      {/* 顶部标题区：390×664 手机首屏紧凑排布，确保标题 + KPI + 筛选区一屏可读 */}
      <section className="border-b border-line dark:border-line-dark">
        <div className="mx-auto max-w-site px-5 pt-4 pb-4 md:px-8 md:pt-8 md:pb-6">
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div className="min-w-0">
              <p className="font-mono text-xs text-ink/65 dark:text-paper/70">
                <span className="tracking-[0.25em] text-accent-text dark:text-accent">
                  P-FB
                </span>
                <span aria-hidden="true" className="mx-2">
                  /
                </span>
                <span>题库勘误进度</span>
              </p>
              <h1 className="mt-1.5 font-display text-2xl font-bold leading-tight sm:text-3xl md:text-4xl">
                题库反馈与勘误看板
              </h1>
              <p className="mt-1.5 max-w-2xl text-sm leading-6 text-ink/70 dark:text-paper/75">
                汇总同学们提交的题库纠错与修复进度；仅展示汇总统计与已确认的修复记录，不显示个人信息。
              </p>
            </div>

            <div className="flex flex-wrap items-center gap-3">
              {data?.summary.updated_at ? (
                <span className="font-mono text-xs tabular-nums text-ink/60 dark:text-paper/65">
                  更新于 {formatFeedbackBoardTimestamp(data.summary.updated_at)}
                </span>
              ) : null}
              <button
                type="button"
                onClick={() => void loadBoard(selectedBankId, { soft: true })}
                disabled={isRefreshing || boardState.status === "loading"}
                className="inline-flex min-h-11 items-center border border-ink bg-paper-raised px-3.5 font-mono text-xs font-medium text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-wait disabled:opacity-60 motion-reduce:transition-none dark:border-paper/40 dark:bg-ink dark:text-paper dark:hover:bg-paper dark:hover:text-ink"
              >
                {isRefreshing ? "刷新中…" : "刷新数据"}
              </button>
            </div>
          </div>
        </div>
      </section>

      <div className="mx-auto max-w-site space-y-6 px-5 py-5 md:space-y-8 md:px-8 md:py-7">
        {boardState.status === "loading" ? (
          <BoardSkeleton />
        ) : boardState.status === "error" ? (
          <section
            role="alert"
            data-testid="feedback-board-error"
            className="border border-ink/30 bg-paper-raised p-5 dark:border-paper/30 dark:bg-ink md:p-6"
          >
            <p className="font-mono text-xs text-accent-text dark:text-accent">
              暂时无法加载
            </p>
            <h2 className="mt-2 font-display text-xl font-bold">
              {boardState.message}
            </h2>
            <p className="mt-2 text-sm leading-6 text-ink/70 dark:text-paper/75">
              看板不可用不影响正常刷题；你可以稍后重试，或先返回题库继续练习。
            </p>
            {boardState.requestId ? (
              <p className="mt-2 font-mono text-xs text-ink/60 dark:text-paper/65">
                错误编号：{boardState.requestId}
              </p>
            ) : null}
            <div className="mt-4 flex flex-wrap items-center gap-3">
              <button
                type="button"
                onClick={() => void loadBoard(selectedBankId)}
                className="inline-flex min-h-11 items-center border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-colors hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transition-none dark:border-paper dark:bg-paper dark:text-ink dark:hover:bg-accent dark:hover:text-ink"
              >
                重新加载
              </button>
              <Link
                href="/practice"
                className="inline-flex min-h-11 items-center border border-ink/30 px-4 font-mono text-xs font-medium text-ink transition-colors hover:border-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transition-none dark:border-paper/30 dark:text-paper dark:hover:border-paper"
              >
                返回题库
              </Link>
            </div>
          </section>
        ) : data ? (
          <>
            {/* 1. 顶部 KPI 指标条 + 极简建筑进度条 */}
            <section aria-label="勘误总览指标" data-testid="feedback-board-kpi">
              <div className="border border-ink border-r-2 border-b-2 bg-paper-raised dark:border-paper/35 dark:bg-ink">
                <div className="grid grid-cols-3 divide-x divide-line dark:divide-line-dark">
                  <div className="p-3.5 sm:p-5">
                    <p className="font-mono text-xs text-ink/60 dark:text-paper/65">
                      已解决
                    </p>
                    <div className="mt-1.5 flex flex-wrap items-baseline gap-x-2">
                      <span
                        data-testid="kpi-resolved"
                        className="font-display text-2xl font-bold tabular-nums sm:text-3xl md:text-4xl"
                      >
                        {data.summary.resolved}
                      </span>
                      <span className="font-mono text-xs font-medium tabular-nums text-accent-text dark:text-accent">
                        {data.summary.total_active > 0 ? `${resolveRate}%` : "0%"}
                      </span>
                    </div>
                  </div>

                  <div className="p-3.5 sm:p-5">
                    <p className="font-mono text-xs text-ink/60 dark:text-paper/65">
                      待处理
                    </p>
                    <div className="mt-1.5 flex flex-wrap items-baseline gap-x-2">
                      <span
                        data-testid="kpi-pending"
                        className={cn(
                          "font-display text-2xl font-bold tabular-nums sm:text-3xl md:text-4xl",
                          activePendingCount > 0 && "text-accent-text dark:text-accent"
                        )}
                      >
                        {activePendingCount}
                      </span>
                      <span className="font-mono text-xs text-ink/60 dark:text-paper/65">
                        {activePendingCount === 0 ? "已清零" : "核验中"}
                      </span>
                    </div>
                  </div>

                  <div className="p-3.5 sm:p-5">
                    <p className="font-mono text-xs text-ink/60 dark:text-paper/65">
                      覆盖题库
                    </p>
                    <div className="mt-1.5 flex flex-wrap items-baseline gap-x-1.5">
                      <span
                        data-testid="kpi-banks"
                        className="font-display text-2xl font-bold tabular-nums sm:text-3xl md:text-4xl"
                      >
                        {data.summary.bank_count}
                      </span>
                      <span className="font-mono text-xs text-ink/60 dark:text-paper/65">
                        门
                      </span>
                    </div>
                  </div>
                </div>

                {/* 极简进度横条：墨色主进度 + 国际橙端点 */}
                <div className="border-t border-line px-3.5 py-2.5 sm:px-5 dark:border-line-dark">
                  <div className="flex items-center justify-between gap-2 font-mono text-xs text-ink/65 dark:text-paper/70">
                    <span>
                      {selectedBank
                        ? `当前筛选：${selectedBank.bank_name}`
                        : "全站有效反馈处理进度"}
                    </span>
                    <span className="tabular-nums">
                      {data.summary.resolved} / {data.summary.total_active}
                    </span>
                  </div>
                  <div
                    role="progressbar"
                    aria-label="勘误处理进度"
                    aria-valuenow={resolveRate}
                    aria-valuemin={0}
                    aria-valuemax={100}
                    className="mt-2 h-1.5 w-full bg-ink/10 dark:bg-paper/15"
                  >
                    <div
                      className="relative h-full bg-ink dark:bg-paper"
                      style={{ width: `${resolveRate}%` }}
                    >
                      {resolveRate > 0 ? (
                        <span
                          aria-hidden="true"
                          className="absolute inset-y-0 right-0 w-1.5 bg-accent"
                        />
                      ) : null}
                    </div>
                  </div>
                </div>
              </div>
            </section>

            {/* 空态：全站尚无任何有效反馈 */}
            {data.summary.total_active === 0 && data.by_bank.length === 0 ? (
              <section
                role="status"
                data-testid="feedback-board-empty"
                className="border border-ink/25 bg-paper-raised p-6 dark:border-line-dark dark:bg-ink"
              >
                <h2 className="font-display text-lg font-bold">
                  暂无公开勘误记录
                </h2>
                <p className="mt-2 text-sm leading-6 text-ink/70 dark:text-paper/75">
                  目前还没有已收录的题库勘误统计。如果在刷题时发现题目或解析有误，点击答题页的「提交纠错」即可反馈。
                </p>
                <Link
                  href="/practice"
                  className="mt-4 inline-flex min-h-11 items-center border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-colors hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transition-none dark:border-paper dark:bg-paper dark:text-ink"
                >
                  返回题库开始刷题 →
                </Link>
              </section>
            ) : (
              <>
                {/* 2. 按题库筛选与统计 */}
                <section aria-labelledby="feedback-by-bank-heading">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <p className="font-mono text-xs text-ink/60 dark:text-paper/65">
                        <span className="tracking-[0.25em] text-accent-text dark:text-accent">
                          01
                        </span>
                        <span aria-hidden="true" className="mx-1.5">
                          /
                        </span>
                        <span>按题库筛选</span>
                      </p>
                      <h2
                        id="feedback-by-bank-heading"
                        className="mt-1 font-display text-xl font-bold"
                      >
                        各题库处理状态
                      </h2>
                    </div>

                    {selectedBankId ? (
                      <button
                        type="button"
                        onClick={() => setSelectedBankId("")}
                        className="inline-flex min-h-11 items-center border border-ink/30 bg-paper-raised px-3 font-mono text-xs font-medium text-accent-text transition-colors hover:border-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transition-none dark:border-paper/30 dark:bg-ink dark:text-accent dark:hover:border-paper"
                      >
                        查看全部题库
                      </button>
                    ) : null}
                  </div>

                  {/* 快速筛选按钮行（含“全部题库”复位） */}
                  <div className="mt-3 grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
                    {data.by_bank.map((bank) => {
                      const isSelected = selectedBankId === bank.bank_id;
                      return (
                        <BankRowButton
                          key={bank.bank_id}
                          bank={bank}
                          selected={isSelected}
                          onSelect={() =>
                            setSelectedBankId((prev) =>
                              prev === bank.bank_id ? "" : bank.bank_id
                            )
                          }
                        />
                      );
                    })}
                  </div>

                  {/* 问题类型统计条 */}
                  {data.by_category.length > 0 ? (
                    <div className="mt-4 border border-line bg-paper-raised p-3.5 dark:border-line-dark dark:bg-ink">
                      <p className="font-mono text-xs text-ink/60 dark:text-paper/65">
                        问题类型分布
                      </p>
                      <ul className="mt-2.5 flex flex-wrap gap-2">
                        {data.by_category.map((cat) => (
                          <li
                            key={cat.category}
                            className="inline-flex items-center gap-2 border border-ink/20 bg-paper px-2.5 py-1 font-mono text-xs text-ink dark:border-line-dark dark:bg-ink dark:text-paper"
                          >
                            <span>
                              {resolveFeedbackCategoryLabel(cat.category, cat.label)}
                            </span>
                            <span className="font-semibold tabular-nums text-accent-text dark:text-accent">
                              {cat.count}
                            </span>
                          </li>
                        ))}
                      </ul>
                    </div>
                  ) : null}
                </section>

                {/* 3. 近期已修复动态列表 */}
                <section aria-labelledby="feedback-recent-heading">
                  <div className="flex flex-wrap items-end justify-between gap-2">
                    <div>
                      <p className="font-mono text-xs text-ink/60 dark:text-paper/65">
                        <span className="tracking-[0.25em] text-accent-text dark:text-accent">
                          02
                        </span>
                        <span aria-hidden="true" className="mx-1.5">
                          /
                        </span>
                        <span>已核验记录</span>
                      </p>
                      <h2
                        id="feedback-recent-heading"
                        className="mt-1 font-display text-xl font-bold"
                      >
                        近期已修复动态
                      </h2>
                    </div>
                    <p className="font-mono text-xs tabular-nums text-ink/60 dark:text-paper/65">
                      {selectedBank
                        ? `${selectedBank.bank_name} · 显示 ${safeRecentResolved.length} 条`
                        : `全站最近 ${safeRecentResolved.length} 条已修复`}
                    </p>
                  </div>

                  {safeRecentResolved.length === 0 ? (
                    <div
                      role="status"
                      className="mt-3 border border-line bg-paper-raised p-5 dark:border-line-dark dark:bg-ink"
                    >
                      <p className="font-mono text-xs text-ink/65 dark:text-paper/70">
                        当前筛选下暂无已修复动态。
                      </p>
                    </div>
                  ) : (
                    <ol
                      data-testid="feedback-recent-list"
                      className="mt-3 divide-y divide-line border border-ink/25 bg-paper-raised dark:divide-line-dark dark:border-paper/25 dark:bg-ink"
                    >
                      {safeRecentResolved.map((item) => (
                        <li
                          key={item.id}
                          data-testid="feedback-recent-item"
                          className="p-4 sm:px-5"
                        >
                          <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5">
                            <div className="flex min-w-0 flex-wrap items-center gap-2">
                              <span className="font-mono text-xs font-medium text-ink/60 dark:text-paper/65">
                                {item.id}
                              </span>
                              <span className="font-display text-sm font-bold text-ink dark:text-paper">
                                {item.bank_name}
                              </span>
                              <span className="text-xs text-ink/65 dark:text-paper/70">
                                {item.chapter_name}
                              </span>
                            </div>

                            <div className="flex shrink-0 flex-wrap items-center gap-2 font-mono text-xs">
                              <span className="border border-ink/25 bg-paper px-2 py-0.5 text-accent-text dark:border-accent/60 dark:bg-ink dark:text-accent">
                                {item.category_label}
                              </span>
                              <span className="border border-easy/40 px-2 py-0.5 text-ink dark:border-paper/30 dark:text-paper">
                                已修复
                              </span>
                              <time
                                dateTime={item.updated_at}
                                className="tabular-nums text-ink/60 dark:text-paper/65"
                              >
                                {formatFeedbackBoardTimestamp(item.updated_at)}
                              </time>
                            </div>
                          </div>

                          <p className="mt-2.5 break-words text-sm leading-6 text-ink/85 dark:text-paper/85">
                            {item.summary}
                          </p>
                        </li>
                      ))}
                    </ol>
                  )}
                </section>
              </>
            )}

            {/* 4. 底部友好引导 */}
            <section
              aria-label="报错入口说明"
              className="flex flex-wrap items-center justify-between gap-4 border border-ink/25 bg-paper-raised p-4 sm:px-5 dark:border-paper/25 dark:bg-ink"
            >
              <p className="text-sm leading-6 text-ink/80 dark:text-paper/85">
                发现错题或解析问题？在刷题页点击「提交纠错」即可反馈，核验后同步公开更新。
              </p>
              <Link
                href="/practice"
                className="inline-flex min-h-11 shrink-0 items-center border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-colors hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transition-none dark:border-paper dark:bg-paper dark:text-ink dark:hover:bg-accent dark:hover:text-ink"
              >
                返回题库去刷题 →
              </Link>
            </section>
          </>
        ) : null}
      </div>
    </main>
  );
}
