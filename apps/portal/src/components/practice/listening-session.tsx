"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { EmptyBlock, ErrorBanner, LoadingBlock } from "@/components/data-state";
import { Button } from "@/components/ui/button";
import { PortalHttpError, PortalUnauthorizedError } from "@/lib/api/client";
import { fetchTrainingReview, fetchTrainingSession, revealTrainingLayer, submitTrainingAnswer } from "@/lib/api/training";
import type { TrainingAnswerSubmission, TrainingListeningReview, TrainingSession } from "@/lib/api/generated/training";
import { createIdempotencyKey } from "@/lib/practice/session-handoff";
import { buildCloseReadingRows, listeningGroups, sentencePlaybackRange } from "@/lib/practice/listening-segments";
import TrainingAttributionList from "./training-attribution";
import ListeningAudio, { type PlaybackSelection, type PlaybackClockState, type ListeningAudioHandle } from "./listening-audio";
import { usePageEnter } from "./transition/use-page-enter";

type Draft = { input: TrainingAnswerSubmission; key: string; locked: boolean };
type Drafts = Record<string, Draft>;
const storageKey = (sessionID: string) => `training-unsaved:${sessionID}`;
const outcomes = { independent_correct: "独立答对", assisted_completion: "提示后答对", review_required: "需要复习" };

// Only unsaved input and its retry identity live in this tab. Saved results always come from Core.
function readDrafts(session: TrainingSession): Drafts {
  try {
    const value: unknown = JSON.parse(sessionStorage.getItem(storageKey(session.session_id)) || "{}");
    if (!value || typeof value !== "object" || Array.isArray(value)) return {};
    const drafts: Drafts = {};
    for (const question of session.unit.questions) {
      const draft = (value as Record<string, Draft>)[question.question_id];
      if (draft && draft.input?.unit_version_id === session.unit.unit_version_id && draft.input.question_id === question.question_id && draft.input.question_version_id === question.question_version_id && Number.isInteger(draft.input.answer) && draft.input.answer >= 0 && draft.input.answer < question.options.length && /^[A-Za-z0-9._:-]{16,160}$/.test(draft.key) && typeof draft.locked === "boolean") drafts[question.question_id] = draft;
    }
    return drafts;
  } catch { return {}; }
}

function rememberDrafts(sessionID: string, drafts: Drafts) {
  try { sessionStorage.setItem(storageKey(sessionID), JSON.stringify(drafts)); } catch { /* Storage is optional; server recovery still works. */ }
}

function trainingReadError(cause: unknown, review: boolean) {
  if (cause instanceof PortalUnauthorizedError) return "登录状态已失效，请重新登录后打开这次训练。";
  if (cause instanceof PortalHttpError) {
    if (cause.status === 404) return "找不到这次训练，请核对登录账号或返回听力目录。";
    if (cause.status === 502) return "暂时无法确认训练内容和音频片段，请稍后重试或返回听力目录。";
  }
  return review ? "答案已保存，复盘暂时无法读取，请重试。" : "这次训练暂时无法读取，请重试或返回听力目录。";
}

function PlaybackIcon({ loop = false, stop = false }: { loop?: boolean; stop?: boolean }) {
  return <svg aria-hidden="true" viewBox="0 0 20 20" fill="currentColor">
    {stop ? <rect x="4" y="4" width="12" height="12" rx="1" /> : loop ? (
      <path d="M3 9V7a3 3 0 0 1 3-3h10m-3-3 3 3-3 3m4 4v2a3 3 0 0 1-3 3H4m3 3-3-3 3-3" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
    ) : <path d="M5 3 17 10 5 17Z" />}
  </svg>;
}

function timeLabel(ms: number) {
  return `${Math.floor(ms / 60_000)}:${String(Math.floor(ms / 1000) % 60).padStart(2, "0")}`;
}

export default function ListeningSession({ sessionID }: { sessionID: string }) {
  usePageEnter(null);
  const [session, setSession] = useState<TrainingSession | null>(null);
  const [drafts, setDrafts] = useState<Drafts>({});
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [snapshot, setReview] = useState<TrainingListeningReview | null>(null);
  const [reviewError, setReviewError] = useState<string | null>(null);
  const [selection, setSelection] = useState<PlaybackSelection | null>(null);
  const [clock, setClock] = useState<PlaybackClockState>({ playing: false, segmentID: null });
  const [revealing, setRevealing] = useState<"english" | "chinese" | null>(null);
  const [revealGroup, setRevealGroup] = useState<number | null>(null);
  const [revealError, setRevealError] = useState<string | null>(null);
  const revealKeys = useRef<Partial<Record<"english" | "chinese", string>>>({});
  const revealBusy = useRef(false);
  const localReveal = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (!revealing && localReveal.current) {
      localReveal.current.focus({ preventScroll: true });
      localReveal.current.scrollIntoView({ block: "start" });
      localReveal.current = null;
    }
  }, [revealing]);
  const audioRef = useRef<ListeningAudioHandle>(null);
  const resultRef = useRef<HTMLElement>(null);
  const retryRef = useRef<HTMLButtonElement>(null);
  const submittedHere = useRef(false);
  const busy = useRef(false);
  const alive = useRef(true);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setError(null);
    try {
      const response = await fetchTrainingSession(sessionID, signal);
      if (signal?.aborted) return;
      setSession(response.data);
      setDrafts(readDrafts(response.data));
    } catch (cause) {
      if (!signal?.aborted) setError(trainingReadError(cause, false));
    } finally { if (!signal?.aborted) setLoading(false); }
  }, [sessionID]);

  useEffect(() => {
    alive.current = true;
    const controller = new AbortController();
    const timer = window.setTimeout(() => void load(controller.signal), 0);
    return () => { alive.current = false; window.clearTimeout(timer); controller.abort(); };
  }, [load]);

  const loadReview = useCallback(async (signal?: AbortSignal) => {
    setReviewError(null);
    try {
      const response = await fetchTrainingReview(sessionID, signal);
      if (response.data.kind !== "listening" || response.data.session_id !== sessionID) throw new Error("Unexpected training review");
      if (!signal?.aborted && alive.current) setReview(response.data);
    } catch (cause) {
      if (!signal?.aborted && alive.current) setReviewError(trainingReadError(cause, true));
    }
  }, [sessionID]);

  useEffect(() => {
    if (session?.phase !== "completed") return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => void loadReview(controller.signal), 0);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [session?.phase, loadReview]);

  useEffect(() => {
    if (!submittedHere.current) return;
    if (session?.phase === "completed") {
      resultRef.current?.focus({ preventScroll: true });
      resultRef.current?.scrollIntoView({ behavior: "auto", block: "start" });
      submittedHere.current = false;
    } else if (error) {
      retryRef.current?.focus({ preventScroll: true });
      retryRef.current?.scrollIntoView({ behavior: "auto", block: "end" });
    }
  }, [session?.phase, error]);

  async function reveal(layer: "english" | "chinese", group: number | null = null) {
    if (!session || session.phase !== "completed" || revealBusy.current) return;
    revealBusy.current = true;
    setRevealing(layer);
    setRevealGroup(group);
    setRevealError(null);
    const key = revealKeys.current[layer] ??= createIdempotencyKey("training-reveal");
    try {
      // Recover first: a previous response may have been lost after committing.
      const recovered = (await fetchTrainingSession(sessionID)).data;
      if (!alive.current) return;
      setSession(recovered);
      if (!recovered.revealed_layers.includes(layer)) {
        const disclosure = (await revealTrainingLayer(sessionID, { unit_version_id: recovered.unit.unit_version_id, layer }, key)).data;
        if (!alive.current) return;
        if (disclosure.content.kind !== "listening" || disclosure.content.layer !== layer) throw new Error("Unexpected training layer");
      }
      const [confirmed, fullReview] = await Promise.all([fetchTrainingSession(sessionID), fetchTrainingReview(sessionID)]);
      if (!alive.current) return;
      if (fullReview.data.kind !== "listening" || fullReview.data.session_id !== sessionID) throw new Error("Unexpected training review");
      setSession(confirmed.data);
      setReview(fullReview.data);
      setReviewError(null);
    } catch (cause) {
      if (!alive.current) return;
      let confirmed = false;
      try {
        const recovered = (await fetchTrainingSession(sessionID)).data;
        if (!alive.current) return;
        setSession(recovered);
        if (recovered.revealed_layers.includes(layer)) {
          const fullReview = (await fetchTrainingReview(sessionID)).data;
          if (!alive.current) return;
          if (fullReview.kind === "listening" && fullReview.session_id === sessionID) { setReview(fullReview); confirmed = true; }
        }
      } catch { /* Keep the last confirmed content; retry reads Core again. */ }
      if (!confirmed && alive.current) setRevealError(cause instanceof PortalUnauthorizedError ? "登录状态已失效，请重新登录后继续查看文字。" : "文字暂时无法读取，请重试。");
    } finally {
      revealBusy.current = false;
      if (alive.current) setRevealing(null);
    }
  }

  function choose(questionID: string, answer: number) {
    if (!session || saving || drafts[questionID]?.locked) return;
    const question = session.unit.questions.find(item => item.question_id === questionID);
    if (!question) return;
    const next = { ...drafts, [questionID]: { input: { unit_version_id: session.unit.unit_version_id, question_id: questionID, question_version_id: question.question_version_id, answer }, key: createIdempotencyKey("training-answer"), locked: false } };
    setDrafts(next);
    rememberDrafts(sessionID, next);
  }

  async function saveUnit() {
    if (!session || busy.current) return;
    const saved = new Set(session.receipts.map(item => item.question_id));
    if (session.unit.questions.some(question => !saved.has(question.question_id) && !drafts[question.question_id])) return;
    busy.current = true;
    submittedHere.current = true;
    setSaving(true);
    setError(null);
    const frozen = Object.fromEntries(Object.entries(drafts).map(([id, draft]) => [id, { ...draft, locked: true }]));
    audioRef.current?.stopPlayback();
    setDrafts(frozen);
    rememberDrafts(sessionID, frozen);
    try {
      // An uncertain prior response may already be committed. Recover before retrying missing first answers.
      let recovered = (await fetchTrainingSession(sessionID)).data;
      if (!alive.current) return;
      setSession(recovered);
      const committed = new Set(recovered.receipts.map(item => item.question_id));
      for (const question of recovered.unit.questions) {
        if (committed.has(question.question_id)) continue;
        const draft = frozen[question.question_id];
        if (!draft) throw new Error("Missing answer");
        const receipt = (await submitTrainingAnswer(sessionID, draft.input, draft.key)).data;
        if (!alive.current) return;
        committed.add(receipt.question_id);
        recovered = { ...recovered, receipts: [...recovered.receipts, receipt], saved_count: receipt.saved_count, phase: receipt.phase };
        setSession(recovered);
      }
      const confirmed = (await fetchTrainingSession(sessionID)).data;
      if (alive.current) {
        setSession(confirmed);
        setDrafts({});
        rememberDrafts(sessionID, {});
      }
    } catch (cause) {
      if (!alive.current) return;
      // A failed response is not a failed write. Never infer completion or resubmit already saved questions.
      try { const response = await fetchTrainingSession(sessionID); if (alive.current) setSession(response.data); } catch { /* Keep the last confirmed snapshot and frozen input. */ }
      if (alive.current) setError(cause instanceof PortalUnauthorizedError ? "登录状态已失效，请重新登录后继续保存。已确认保存的答案不会重复提交。" : "部分答案可能尚未保存。请检查网络后重试；会先读取已保存的答案，再继续缺失项。");
    } finally {
      busy.current = false;
      if (alive.current) setSaving(false);
    }
  }

  if (loading) return <main className="mx-auto max-w-site px-5 py-10 md:px-8"><LoadingBlock label="恢复听力训练" /></main>;
  if (!session) return <main className="mx-auto max-w-site px-5 py-10 md:px-8"><ErrorBanner message={error || "无法读取这次训练。"} onRetry={() => void load()} /><div className="mt-6"><Button asChild variant="outline"><Link href="/practice/training">返回听力目录</Link></Button></div></main>;
  if (session.unit.kind !== "listening") return <main className="mx-auto max-w-site px-5 py-10 md:px-8"><EmptyBlock label="请从听力目录选择材料。" action={{ href: "/practice/training", label: "返回听力目录" }} /></main>;

  const complete = session.phase === "completed";
  const unit = session.unit;
  const review = complete && snapshot?.unit_version_id === unit.unit_version_id ? snapshot : null;
  const groups = listeningGroups(unit);
  const rows = buildCloseReadingRows(unit, review?.layers ?? [], review?.questions ?? []);
  const english = review?.layers.some(layer => layer.content.layer === "english");
  const chinese = review?.layers.some(layer => layer.content.layer === "chinese");
  const receipts = new Map(session.receipts.map(receipt => [receipt.question_id, receipt]));
  const ready = session.unit.questions.every(question => receipts.has(question.question_id) || drafts[question.question_id]);
  return (
    <main className="mx-auto max-w-site px-5 py-6 md:px-8 md:py-8">
      <div className={complete ? "max-w-7xl" : "max-w-3xl"}>
        <p className="font-mono text-xs text-ink/60">
          <span className="tracking-[0.3em] text-accent-text">01</span>
          <span aria-hidden="true" className="mx-2">/</span>
          <span className="tracking-[0.3em]">LISTENING</span>
        </p>
        <h1 className="mt-2 break-words font-display text-3xl font-bold leading-tight tracking-tight md:text-4xl">{session.unit.title}</h1>
        {!complete && <p className="mt-2 text-sm leading-6 text-ink/70">{session.recovery_scope === "account" ? "已保存的答案记录在你的账号中。" : "同一浏览器保留站点数据时，可恢复已保存的答案。"} 提交后首次答案不可更改。</p>}
        <ListeningAudio key={sessionID} ref={audioRef} media={unit.media} segments={unit.segments ?? []} onSelection={setSelection} onClockStateChange={setClock} />
        <p role="status" className={complete ? "sr-only" : "mt-3 font-mono text-xs tabular-nums text-ink/70"}>{complete ? "已完成" : "已保存"} {session.saved_count}/{session.total_count} 题{saving ? " · 正在保存…" : ""}</p>
        {complete && <section ref={resultRef} tabIndex={-1} aria-label="训练结果" className="mt-4 grid scroll-mt-32 items-center gap-3 border border-ink/20 bg-paper-raised px-4 py-3 dark:border-line md:grid-cols-[1fr_auto] md:gap-x-4 focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring">
          <h2 className="sr-only">本组训练已完成</h2>
          <p className="text-base font-medium leading-7 tabular-nums">独立答对 {session.receipts.filter(item => item.outcome === "independent_correct").length} 题 · 需要复习 {session.receipts.filter(item => item.review_required).length} 题</p>
          <p className="text-xs leading-5 text-ink/70 md:col-start-1">训练结果不计入普通刷题统计与排行榜。</p>
          {reviewError || (snapshot && !review) ? <ErrorBanner className="mt-2 md:col-span-full" message={reviewError ?? "复盘与这次训练的版本不一致，请重新读取。"} onRetry={() => void loadReview()} /> : !review ? <div className="mt-2 md:col-span-full"><LoadingBlock label="加载复盘" /></div> : null}
          <div className="flex flex-wrap gap-2 md:col-start-2 md:row-span-2 md:row-start-1">
            <Button asChild size="sm" variant="outline" className="border-ink/25 bg-paper dark:border-line"><Link href="/practice/training/review">查看待复习训练</Link></Button>
            <Button asChild size="sm" variant="outline" className="border-line bg-transparent text-ink/75 hover:border-ink hover:text-ink dark:border-line"><Link href="/practice/training">返回听力目录</Link></Button>
          </div>
        </section>}
        {review && <section aria-label="复盘文字" className="mt-5 border-t border-line pt-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="font-display text-xl font-bold tracking-tight md:text-2xl">逐句精听</h2>
            <Button
              type="button"
              size="sm"
              variant={chinese ? "outline" : "default"}
              className={chinese ? "cursor-default border-line bg-paper-raised text-ink/60 hover:border-line active:scale-100 active:border-line active:bg-paper-raised dark:border-line" : undefined}
              aria-disabled={!!revealing || chinese}
              onClick={() => {
                if (!revealing && !chinese) void reveal(english ? "chinese" : "english");
              }}
            >
              {revealing ? "正在读取文字…" : chinese ? "文字已全部展开" : english ? "查看中文译文" : "查看英文原文"}
            </Button>
          </div>
          {revealError && revealGroup === null && <ErrorBanner className="mt-3" message={revealError} />}
          <nav aria-label="按题精听" className="mt-3 flex flex-wrap gap-2">
            {groups.map(({ first, last }) => {
              const label = first === last ? `${first}` : `${first}–${last}`;
              return (
                <Button
                  key={first}
                  type="button"
                  size="sm"
                  variant="outline"
                  className="min-w-11 border-line bg-paper-raised px-3 font-mono text-xs text-ink/75 hover:border-ink hover:text-ink dark:border-line"
                  aria-label={`前往第 ${label} 题`}
                  onClick={() => {
                    audioRef.current?.stopPlayback();
                    document.getElementById(`listening-${first}`)?.focus();
                  }}
                >
                  第 {label} 题
                </Button>
              );
            })}
          </nav>
        </section>}
        {!complete && <p className="mt-3 text-sm text-ink/70">提交整组答案后，可逐句复听，查看英文原文和中文译文。</p>}
        <form className="mt-4 space-y-5" onSubmit={event => { event.preventDefault(); void saveUnit(); }}>
          {groups.map(({ first, last, range }) => {
            const label = first === last ? `${first}` : `${first}–${last}`;
            const repeating = selection?.loop && selection.range.key === range?.key;
            return <div key={first} id={`listening-${first}`} tabIndex={-1}
              className={review
                ? "grid scroll-mt-32 items-start gap-5 border border-ink/20 bg-paper-raised p-4 dark:border-line md:p-6 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)] lg:gap-8"
                : "border border-ink/20 bg-paper-raised p-4 dark:border-line md:p-6"}>
              <div className="min-w-0 space-y-4">
                {!complete && range && <div className="flex flex-wrap gap-2 border-b border-line pb-3">
                  <Button type="button" size="sm" variant="outline" className="border-line bg-paper text-ink hover:border-ink dark:border-line" onClick={() => audioRef.current?.playRange(range, false)}><PlaybackIcon />播放第 {label} 题</Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="border-line bg-paper text-ink/75 hover:border-ink hover:text-ink aria-pressed:border-ink aria-pressed:bg-ink aria-pressed:text-paper dark:border-line"
                    aria-pressed={!!repeating}
                    onClick={() => repeating ? audioRef.current?.stopPlayback() : audioRef.current?.playRange(range, true)}
                  >
                    <PlaybackIcon loop stop={!!repeating} />{repeating ? "停止循环" : `循环第 ${label} 题`}
                  </Button>
                </div>}
                {unit.questions.slice(first - 1, last).map((question, offset) => {
                  const index = first - 1 + offset;
                  const receipt = receipts.get(question.question_id);
                  const selected = receipt?.answer ?? drafts[question.question_id]?.input.answer;
                  const detail = complete ? review?.questions.find(item => item.question_id === question.question_id && item.question_version_id === question.question_version_id) : undefined;
                  return <fieldset key={question.question_id} className="min-w-0">
                    <legend className="w-full break-words text-lg font-semibold leading-7 md:text-xl md:leading-8">
                      <span className="sr-only">第 {index + 1} 题：</span>
                      <span aria-hidden="true" className="mb-2 flex items-center gap-2 font-mono text-xs font-normal text-ink/60">
                        <span className="tracking-[0.2em] text-accent-text">{String(index + 1).padStart(2, "0")}</span>
                        <span>/</span>
                        <span className="tracking-[0.2em]">QUESTION</span>
                      </span>
                      {question.content}
                    </legend>
                    <div className="mt-3 space-y-2">
                      {question.options.map((option, optionIndex) => {
                        const chosen = selected === optionIndex;
                        const correct = detail?.expected_answer === optionIndex;
                        const locked = !!receipt || saving || drafts[question.question_id]?.locked;
                        const cursorClass = complete ? "" : saving ? "cursor-wait opacity-60" : locked ? "cursor-not-allowed opacity-60" : "cursor-pointer";
                        const boxClass = detail
                          ? correct && chosen
                            ? "border-ink bg-ink text-paper"
                            : correct
                              ? "border-ink bg-paper-raised text-ink shadow-[inset_0_0_0_1px_var(--color-ink)]"
                              : chosen
                                ? "border-accent bg-paper-raised text-ink shadow-[inset_0_0_0_1px_var(--color-accent)]"
                                : "border-line bg-paper text-ink/60"
                          : chosen
                            ? "border-ink bg-paper-raised text-ink shadow-[inset_3px_0_0_var(--color-accent)] dark:bg-[color-mix(in_srgb,var(--color-paper-raised)_97%,var(--color-ink))]"
                            : `border-line bg-paper text-ink ${!locked && !complete ? "hover:border-ink/40" : ""}`;
                        return <label key={optionIndex} className={`relative flex min-h-11 items-start gap-3 border px-3.5 py-2.5 text-base leading-7 transition-colors has-[input:focus-visible]:outline-2 has-[input:focus-visible]:outline-offset-2 has-[input:focus-visible]:outline-focus-ring ${cursorClass} ${boxClass}`}>
                          <input type="radio" disabled={locked} name={question.question_id} value={optionIndex} checked={chosen} onChange={() => {
                            if (selection && selection.range.key !== range?.key) audioRef.current?.stopPlayback();
                            choose(question.question_id, optionIndex);
                          }} className="peer absolute inset-0 h-full w-full scroll-mt-32 cursor-[inherit] opacity-0" />
                          <span className={`mt-0.5 w-4 shrink-0 font-mono text-xs font-medium ${detail && chosen && !correct ? "text-accent-text" : detail && correct && chosen ? "text-paper" : "text-ink/70"}`}>{String.fromCharCode(65 + optionIndex)}</span>
                          <span className={`min-w-0 flex-1 break-words ${chosen || correct ? "font-medium" : ""}`}>
                            {option}
                            {detail && (correct || chosen) && <span className={`ml-2 inline-block whitespace-nowrap font-mono text-xs ${correct ? (chosen ? "text-paper" : "text-ink") : "text-accent-text"}`}>
                              {correct ? <><span aria-hidden="true">✓ </span>{chosen ? <><span className="sr-only">参考答案 · </span>答对</> : "参考答案"}</> : "你选的"}
                            </span>}
                          </span>
                        </label>;
                      })}
                    </div>
                    {receipt && !detail && <p className="mt-2 font-mono text-xs text-ink/70">{complete ? outcomes[receipt.outcome] : "答案已保存"}</p>}
                  </fieldset>;
                })}
              </div>
              {review && <section aria-label={`第 ${label} 题精听`} tabIndex={-1} className="min-w-0 scroll-mt-32 border-t border-line pt-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring lg:border-l lg:border-t-0 lg:pl-8 lg:pt-0">
                <div className="flex flex-wrap items-center justify-between gap-2 pb-2">
                  <h3 className="font-mono text-xs font-medium text-ink/70"><span className={first === last ? "sr-only" : undefined}>第 {label} 题 · </span>{english ? chinese ? "英中对照" : "英文原文" : "逐句精听"}</h3>
                  {range && <div className="flex flex-wrap gap-2">
                    <Button type="button" size="sm" variant="outline" className="border-line bg-paper text-ink hover:border-ink dark:border-line" onClick={() => audioRef.current?.playRange(range, false)}><PlaybackIcon />播放本段</Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="border-line bg-paper text-ink/75 hover:border-ink hover:text-ink aria-pressed:border-ink aria-pressed:bg-ink aria-pressed:text-paper dark:border-line"
                      aria-pressed={!!repeating}
                      onClick={() => repeating ? audioRef.current?.stopPlayback() : audioRef.current?.playRange(range, true)}
                    >
                      <PlaybackIcon loop stop={!!repeating} />{repeating ? "停止循环" : "循环本段"}
                    </Button>
                  </div>}
                </div>
                {range && !chinese && <Button type="button" size="sm" className="mb-3 w-full lg:hidden" variant="default" disabled={!!revealing}
                  onClick={event => {
                    localReveal.current = event.currentTarget.closest("section");
                    void reveal(english ? "chinese" : "english", first);
                  }}>{english ? "展开全组中文译文" : "展开全组英文原文"}</Button>}
                {revealGroup === first && revealError && <ErrorBanner className="mb-3" message={revealError} />}
                {!range ? <p className="mt-2 text-sm text-ink/70">本题暂无对应片段，可用上方播放器复听整段录音。</p> : <ol className="divide-y divide-line border border-line bg-paper">
                  {range.sentenceNumbers.map(number => {
                    const { segment, englishText, chineseText } = rows[number - 1];
                    const sentence = sentencePlaybackRange(segment, number);
                    const active = clock.playing && clock.segmentID === segment.segment_id;
                    const looping = selection?.loop && selection.range.key === sentence.key;
                    const timing = `${timeLabel(segment.start_ms)}–${timeLabel(segment.end_ms)}`;
                    return <li
                      key={segment.segment_id}
                      aria-current={active || undefined}
                      className="grid grid-cols-[44px_minmax(0,1fr)] items-start gap-x-1 py-2 pr-2 transition-colors aria-current:bg-paper-raised aria-current:shadow-[inset_2px_0_0_var(--color-accent),inset_0_0_0_1px_var(--color-ink)] dark:aria-current:bg-[color-mix(in_srgb,var(--color-paper-raised)_97%,var(--color-ink))] dark:aria-current:shadow-[inset_2px_0_0_var(--color-accent),inset_0_0_0_1px_color-mix(in_srgb,var(--color-ink)_32%,transparent)] md:gap-x-2"
                    >
                      <Button type="button" size="icon" variant="ghost" className={active ? "text-accent-text hover:text-accent-text" : "text-ink/75 hover:text-ink"} title={`播放第 ${number} 句 · ${timing}`} onClick={() => audioRef.current?.playRange(sentence, false)}>
                        <PlaybackIcon /><span className="sr-only">{`播放第 ${number} 句`}</span>
                      </Button>
                      {english && englishText ? <button type="button" className="row-span-2 min-h-11 break-words py-2 pr-2 text-left text-base leading-7 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring md:text-lg md:leading-8" onClick={() => audioRef.current?.playRange(sentence, false)}>
                        <span lang="en">{englishText}</span>
                        {chinese && <span lang="zh-CN" className="mt-1 block text-base leading-7 text-ink/70">{chineseText || "本句暂无译文"}</span>}
                        <span className="mt-1.5 block font-mono text-xs leading-5 tabular-nums text-ink/60">{timing}</span>
                      </button> : <p className="flex min-h-11 items-center font-mono text-xs tabular-nums text-ink/70">{english ? "本句暂无原文" : `第 ${number} 句 · ${timing}`}</p>}
                      <Button type="button" size="icon" variant="ghost" className={`text-ink/60 hover:text-ink aria-pressed:text-accent-text ${english && englishText ? "col-start-1 row-start-2" : "col-start-3 row-start-1"}`} title={looping ? "停止循环" : "单句循环"} aria-label={looping ? `停止第 ${number} 句循环` : `循环第 ${number} 句`} aria-pressed={!!looping} onClick={() => looping ? audioRef.current?.stopPlayback() : audioRef.current?.playRange(sentence, true)}>
                        <PlaybackIcon loop stop={!!looping} />
                      </Button>
                    </li>;
                  })}
                </ol>}
              </section>}
            </div>;
          })}
          {error && !complete && <ErrorBanner message={error} />}
          {!complete && <div className="pt-1"><Button ref={retryRef} type="submit" variant="default" className="w-full sm:w-auto" disabled={!ready || saving}>{saving ? "正在保存…" : error || session.saved_count > 0 || Object.values(drafts).some(draft => draft.locked) ? "继续保存答案" : "提交整组答案"}</Button></div>}
        </form>

        <TrainingAttributionList records={session.unit.attributions} />
      </div>
    </main>
  );
}
