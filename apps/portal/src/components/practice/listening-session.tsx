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
    <main className="mx-auto max-w-site px-5 py-8 md:px-8 md:py-12">
      <div className={complete ? "" : "max-w-3xl"}>
        <p className="font-mono text-xs tracking-[0.2em] text-accent-text">LISTENING</p>
        <h1 className="mt-3 break-words font-display text-3xl font-bold md:text-4xl">{session.unit.title}</h1>
        <p className="mt-4 text-sm leading-7 text-ink/70">{session.recovery_scope === "account" ? "已保存的答案记录在你的账号中。" : "同一浏览器保留站点数据时，可恢复已保存的答案。"} 提交后首次答案不可更改。</p>
        <ListeningAudio key={sessionID} ref={audioRef} media={unit.media} segments={unit.segments ?? []} onSelection={setSelection} onClockStateChange={setClock} />
        <p role="status" className="mt-5 font-mono text-sm text-ink/70">{complete ? "已完成" : "已保存"} {session.saved_count}/{session.total_count} 题{saving ? " · 正在保存…" : ""}</p>
        {complete && <section ref={resultRef} tabIndex={-1} aria-label="训练结果" className="mt-8 scroll-mt-32 border-y border-line py-6 focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring">
          <h2 className="font-display text-2xl font-bold">本组训练已完成</h2>
          <p className="mt-3 text-sm leading-7">独立答对 {session.receipts.filter(item => item.outcome === "independent_correct").length} 题 · 需要复习 {session.receipts.filter(item => item.review_required).length} 题</p>
          <p className="mt-2 text-xs leading-6 text-ink/70">训练结果不计入普通刷题统计与排行榜。</p>
          {reviewError || (snapshot && !review) ? <ErrorBanner className="mt-4" message={reviewError ?? "复盘与这次训练的版本不一致，请重新读取。"} onRetry={() => void loadReview()} /> : !review ? <div className="mt-4"><LoadingBlock label="加载复盘" /></div> : null}
          <div className="mt-5 flex flex-wrap gap-3"><Button asChild variant="outline"><Link href="/practice/training/review">查看待复习训练</Link></Button><Button asChild variant="ghost"><Link href="/practice/training">返回听力目录</Link></Button></div>
        </section>}
        {review && <section aria-label="复盘文字" className="mt-6">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="font-display text-2xl font-bold">逐句精听</h2>
            <Button type="button" variant={chinese ? "outline" : "accent"} aria-disabled={!!revealing || chinese} onClick={() => {
              if (!revealing && !chinese) void reveal(english ? "chinese" : "english");
            }}>{revealing ? "正在读取文字…" : chinese ? "文字已全部展开" : english ? "查看中文译文" : "查看英文原文"}</Button>
          </div>
          {revealError && revealGroup === null && <ErrorBanner className="mt-4" message={revealError} />}
          <nav aria-label="按题精听" className="mt-4 flex flex-wrap gap-2">
            {groups.map(({ first, last }) => {
              const label = first === last ? `${first}` : `${first}–${last}`;
              return <Button key={first} type="button" variant="outline" aria-label={`前往第 ${label} 题`} onClick={() => {
                audioRef.current?.stopPlayback();
                document.getElementById(`listening-${first}`)?.focus();
              }}>第 {label} 题</Button>;
            })}
          </nav>
        </section>}
        {!complete && <p className="mt-4 text-sm text-ink/70">提交整组答案后，可逐句复听，查看英文原文和中文译文。</p>}
        <form className="mt-6 space-y-8" onSubmit={event => { event.preventDefault(); void saveUnit(); }}>
          {groups.map(({ first, last, range }) => {
            const label = first === last ? `${first}` : `${first}–${last}`;
            const repeating = selection?.loop && selection.range.key === range?.key;
            return <div key={first} id={`listening-${first}`} tabIndex={-1}
              className={review ? "grid scroll-mt-32 items-start gap-5 border-t border-line py-6 outline-none lg:grid-cols-2 lg:gap-12" : "space-y-8"}>
              <div className="min-w-0 space-y-6">
                {!complete && range && <div className="flex flex-wrap gap-2">
                  <Button type="button" size="sm" variant="outline" onClick={() => audioRef.current?.playRange(range, false)}>播放第 {label} 题</Button>
                  <Button type="button" size="sm" variant="outline" aria-pressed={!!repeating}
                    onClick={() => repeating ? audioRef.current?.stopPlayback() : audioRef.current?.playRange(range, true)}>
                    {repeating ? "停止循环" : `循环第 ${label} 题`}
                  </Button>
                </div>}
                {unit.questions.slice(first - 1, last).map((question, offset) => {
                  const index = first - 1 + offset;
                  const receipt = receipts.get(question.question_id);
                  const selected = receipt?.answer ?? drafts[question.question_id]?.input.answer;
                  const detail = complete ? review?.questions.find(item => item.question_id === question.question_id && item.question_version_id === question.question_version_id) : undefined;
                  return <fieldset key={question.question_id} className="min-w-0">
                    <legend className="max-w-full pr-3 text-base font-semibold leading-7"><span className="mr-2 font-mono text-sm text-accent-text">{String(index + 1).padStart(2, "0")}</span>{question.content}</legend>
                    <div className="mt-4 space-y-2">
                      {question.options.map((option, optionIndex) => <label key={optionIndex} className={`flex min-h-12 cursor-pointer items-start gap-3 border px-4 py-3 text-sm leading-6 transition-colors motion-reduce:transition-none ${selected === optionIndex ? "border-ink bg-ink/5" : "border-ink/25 hover:border-ink/60"}`}>
                        <input type="radio" disabled={!!receipt || saving || drafts[question.question_id]?.locked} name={question.question_id} value={optionIndex} checked={selected === optionIndex} onChange={() => {
                          if (selection && selection.range.key !== range?.key) audioRef.current?.stopPlayback();
                          choose(question.question_id, optionIndex);
                        }} className="mt-1 size-4 shrink-0 accent-ink focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring" />
                        <span className="min-w-0 break-words"><span className="mr-2 font-mono">{String.fromCharCode(65 + optionIndex)}.</span>{option}</span>
                      </label>)}
                    </div>
                    {receipt && <p className="mt-3 text-sm text-ink/70">{complete ? outcomes[receipt.outcome] : "答案已保存"}</p>}
                    {detail && <div className="mt-4 border-l-2 border-accent pl-4 text-sm leading-7">
                      <p className="font-semibold">参考答案：{String.fromCharCode(65 + detail.expected_answer)}. {question.options[detail.expected_answer]}</p>
                    </div>}
                  </fieldset>;
                })}
              </div>
              {review && <section aria-label={`第 ${label} 题精听`} tabIndex={-1} className="min-w-0 scroll-mt-32 border-l-2 border-line bg-ink/[0.03] p-4 focus-visible:outline-focus-ring md:p-5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h3 className="font-semibold">第 {label} 题 · {english ? chinese ? "英中对照" : "英文原文" : "逐句精听"}</h3>
                  {range && <div className="flex gap-2">
                    <Button type="button" size="sm" variant="outline" onClick={() => audioRef.current?.playRange(range, false)}>播放本段</Button>
                    <Button type="button" size="sm" variant="outline" aria-pressed={!!repeating}
                      onClick={() => repeating ? audioRef.current?.stopPlayback() : audioRef.current?.playRange(range, true)}>
                      {repeating ? "停止循环" : "循环本段"}
                    </Button>
                  </div>}
                </div>
                {range && !chinese && <Button type="button" className="mt-3 w-full lg:hidden" variant="outline" disabled={!!revealing}
                  onClick={event => {
                    localReveal.current = event.currentTarget.closest("section");
                    void reveal(english ? "chinese" : "english", first);
                  }}>{english ? "展开全组中文译文" : "展开全组英文原文"}</Button>}
                {revealGroup === first && revealError && <ErrorBanner className="mt-3" message={revealError} />}
                {!range ? <p className="mt-3 text-sm">本题暂无对应片段，可用上方播放器复听整段录音。</p> : <ol className="mt-3 divide-y divide-line">
                  {range.sentenceNumbers.map(number => {
                    const { segment, englishText, chineseText } = rows[number - 1];
                    const sentence = sentencePlaybackRange(segment, number);
                    const active = clock.playing && clock.segmentID === segment.segment_id;
                    const looping = selection?.loop && selection.range.key === sentence.key;
                    return <li key={segment.segment_id} aria-current={active || undefined} className="-mx-2 px-2 py-3 aria-current:bg-accent/5 aria-current:shadow-[inset_2px_0_var(--color-accent)]">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="font-mono text-xs text-ink/70">{timeLabel(segment.start_ms)}–{timeLabel(segment.end_ms)}</span>
                        <div className="flex gap-1">
                          <Button type="button" size="sm" variant="ghost" className="w-24 px-1 text-ink/80" onClick={() => audioRef.current?.playRange(sentence, false)}>{`播放第 ${number} 句`}</Button>
                          <Button type="button" size="sm" variant="outline" className="w-14 px-1" aria-label={looping ? `停止第 ${number} 句循环` : `循环第 ${number} 句`} aria-pressed={!!looping} onClick={() => looping ? audioRef.current?.stopPlayback() : audioRef.current?.playRange(sentence, true)}>{looping ? "停止" : "循环"}</Button>
                        </div>
                      </div>
                      {english && (englishText ? <button type="button" className="mt-2 block min-h-11 w-full break-words text-left leading-7 hover:underline focus-visible:outline-focus-ring" onClick={() => audioRef.current?.playRange(sentence, false)}>
                        <span lang="en">{englishText}</span>
                        {chinese && <span lang="zh-CN" className="mt-1 block text-sm leading-6 text-ink/75">{chineseText || "本句暂无译文"}</span>}
                      </button> : <p>本句暂无原文</p>)}
                    </li>;
                  })}
                </ol>}
              </section>}
            </div>;
          })}
          {error && !complete && <ErrorBanner message={error} />}
          {!complete && <Button ref={retryRef} type="submit" variant="accent" disabled={!ready || saving}>{saving ? "正在保存…" : error || session.saved_count > 0 || Object.values(drafts).some(draft => draft.locked) ? "继续保存答案" : "提交整组答案"}</Button>}
        </form>

        <TrainingAttributionList records={session.unit.attributions} />
      </div>
    </main>
  );
}
