"use client";

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import dynamic from "next/dynamic";
import { useRouter } from "next/navigation";
import {
  createPracticeFeedback,
  createPracticeSession,
  favoriteQuestion,
  fetchBankFavorites,
  fetchPracticeFeedbackStatus,
  formatPortalError,
  PortalHttpError,
  PortalUnauthorizedError,
  redirectToLogin,
  submitPracticeAnswer,
  unfavoriteQuestion,
} from "@/lib/api/client";
import type {
  PortalPracticeAnswerResponse,
  PortalPracticeFeedbackInput,
  PortalPracticeFeedbackStatusResponse,
  PortalPracticeQuestion,
  PortalPracticeSessionInput,
  PortalPracticeSessionResponse,
  PracticeFeedbackCategory,
} from "@/lib/api/types";
import { authStore } from "@/lib/auth/store";
import { useDeferredFetch } from "@/lib/api/use-deferred-fetch";
import SessionSetup, { type SessionSelection, type SessionStartResult } from "@/components/practice/session-setup/session-setup";
import { createIdempotencyKey, readPracticeSessionHandoff } from "@/lib/practice/session-handoff";
import { isValidQuestionCount } from "@/lib/practice/question-count";
import { useIdempotencyKey } from "@/lib/practice/use-idempotency-key";
import { usePageEnter } from "@/components/practice/transition/use-page-enter";
import TransitionLink from "@/components/practice/transition/transition-link";
import { gsap, REDUCED_MOTION } from "@/lib/gsap";
import QuestionMarkdown from "@/components/practice/question-markdown";
import {
  QuizDesktopAnswerSheet,
  QuizMobileAnswerSheetDialog,
} from "@/components/practice/quiz-answer-sheet";
import { QuizFeedbackPanel } from "@/components/practice/quiz-feedback-panel";
import { BlankAnswerInput } from "@/components/practice/blank-answer-input";
import { BankDifficultyPanel } from "@/components/practice/bank-difficulty-panel";
import { PracticeAskAiWidget } from "@/components/practice/practice-ask-ai";
import { LoadingBlock } from "@/components/data-state";
import { cn } from "@/lib/cn";
import { choiceOptionState, judgeOptionState, type OptionFeedbackState } from "@/lib/practice/answer-feedback";
import {
  formatUserAnswerForAi,
  type PracticeAskAiQuestionContext,
} from "@/lib/practice/ask-ai";
import {
  formatBlankExpectedSummary,
  hasBlankAnswer,
  resolveBlankCount,
  resolveBlankResults,
  stripLegacyBlankSeparatorHint,
} from "@/lib/practice/blank-answer";
import {
  DEFAULT_FEEDBACK_CATEGORY,
  quickAnswerChoicesForQuestion,
  resolveFeedbackSubmission,
  toggleSuggestedAnswer,
} from "@/lib/practice/feedback-presets";

// The pager owns its swipe track CSS; catalog prefetch and setup do not need it.
const QuestionPager = dynamic(() => import("@/components/practice/question-pager"), {
  ssr: false,
  loading: () => <LoadingBlock label="加载题目" />,
});

const OPTION_LABEL = ["A", "B", "C", "D", "E", "F", "G", "H"];
// Match the canonical UUID text form accepted by Gateway and QuizCraft Core;
// do not unnecessarily reject a newer UUID version issued by a real bank.
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

type LoadState = "loading" | "setup" | "ready" | "empty" | "missing-selection" | "error" | "finished";
type AnswerResult = PortalPracticeAnswerResponse["data"];
type PracticeSetup = { bankID: string; bankVersionID: string };

function fmtTime(sec: number) {
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

function questionKey(question: PortalPracticeQuestion) {
  return `${question.question_id}:${question.question_version_id}`;
}

function isUUID(value: string | null): value is string {
  return value !== null && UUID.test(value);
}

function practiceSetupFromLocation(): { setup?: PracticeSetup; error?: string } {
  const params = new URLSearchParams(window.location.search);
  const bankID = params.get("bank_id")?.trim() ?? "";
  const bankVersionID = params.get("bank_version_id")?.trim() ?? "";
  if (!bankID && !bankVersionID) {
    return { error: "请先从题库目录选择一组练习后开始。" };
  }
  if (!isUUID(bankID) || !isUUID(bankVersionID)) {
    return { error: "题库选择无效，请返回题库目录重新选择。" };
  }
  // URL state selects only the published bank version. It is never a command
  // payload: mode, chapter, and count come from the explicit setup confirmation.
  return { setup: { bankID, bankVersionID } };
}

function sessionIDFromLocation(): string {
  return new URLSearchParams(window.location.search).get("session_id")?.trim() ?? "";
}

type IdempotencyMemory = { current: Record<string, string> };

function idempotencyKeyFor(scope: string, prefix: string, memory: IdempotencyMemory) {
  const remembered = memory.current[scope];
  if (remembered) return remembered;
  const storageKey = `henukit.practice.idempotency.v1:${scope}`;
  try {
    const existing = window.sessionStorage.getItem(storageKey);
    if (existing) {
      memory.current[scope] = existing;
      return existing;
    }
    const created = createIdempotencyKey(prefix);
    window.sessionStorage.setItem(storageKey, created);
    memory.current[scope] = created;
    return created;
  } catch {
    // Storage can be disabled by the browser. Keep the key in this component
    // so a logical retry still reaches the same Core idempotency record; no
    // user answer or Core identity is persisted.
    const created = createIdempotencyKey(prefix);
    memory.current[scope] = created;
    return created;
  }
}

function clearIdempotencyKey(scope: string, memory: IdempotencyMemory) {
  delete memory.current[scope];
  try {
    window.sessionStorage.removeItem(`henukit.practice.idempotency.v1:${scope}`);
  } catch {
    // A disabled storage area has nothing to clear.
  }
}

function hasAnswer(question: PortalPracticeQuestion, value: unknown) {
  if (question.type === "multi") return Array.isArray(value) && value.length > 0;
  if (question.type === "blank") return hasBlankAnswer(value, resolveBlankCount(question));
  if (question.type === "judge") return typeof value === "boolean";
  return typeof value === "number";
}

// Post-score look of one option. Colour is never the only signal: every
// non-neutral state also carries a glyph or text label (see OptionFeedbackMark).
const OPTION_FEEDBACK_CLASS: Record<OptionFeedbackState, string> = {
  correct: "border-ink bg-ink text-paper",
  wrong: "border-accent bg-accent text-ink",
  // Inset ring doubles the outline without growing the box when the result lands.
  missed: "border-ink bg-paper text-ink ring-1 ring-inset ring-ink",
  neutral: "border-line text-ink/60",
};

function OptionFeedbackMark({ state }: { state: OptionFeedbackState }) {
  if (state === "correct") {
    return (
      <span className="font-mono text-xs">
        <span aria-hidden="true">✓</span>
        <span className="sr-only">你的选择，正确</span>
      </span>
    );
  }
  if (state === "wrong") {
    return (
      <span className="font-mono text-xs">
        <span aria-hidden="true">✗</span>
        <span className="sr-only">你的选择，错误</span>
      </span>
    );
  }
  if (state === "missed") return <span className="font-mono text-xs">正确答案</span>;
  return null;
}

function expectedAnswerText(expected: unknown, question: PortalPracticeQuestion) {
  if (question.type === "blank") {
    return formatBlankExpectedSummary(expected);
  }
  const textFor = (value: unknown): string => {
    if (typeof value === "number" && Number.isInteger(value) && question.options?.[value]) {
      return `${OPTION_LABEL[value] ?? value + 1}. ${question.options[value]}`;
    }
    if (typeof value === "boolean") return value ? "正确" : "错误";
    if (typeof value === "string") return value;
    try {
      return JSON.stringify(value);
    } catch {
      return "暂时无法显示";
    }
  };
  return Array.isArray(expected) ? expected.map(textFor).join("、") : textFor(expected);
}

function questionTypeLabel(type: PortalPracticeQuestion["type"]) {
  return { single: "单选题", multi: "多选题", judge: "判断题", blank: "填空题" }[type];
}

function isInteractiveTarget(target: EventTarget | null) {
  return target instanceof Element && target.closest("button, input, textarea, select, a, [contenteditable='true'], [data-no-question-swipe]") !== null;
}

export default function QuizPage() {
  const router = useRouter();
  const cardRef = usePageEnter<HTMLDivElement>("question");
  const explainRef = useRef<HTMLDivElement>(null);
  const navigationFocusRef = useRef<string | null>(null);
  const idempotencyKeys = useRef<Record<string, string>>({});
  const [loadState, setLoadState] = useState<LoadState>("loading");
  const [loadError, setLoadError] = useState<string | null>(null);
  const [setup, setSetup] = useState<PracticeSetup | null>(null);
  const [bankName, setBankName] = useState<string>("");
  const [session, setSession] = useState<PortalPracticeSessionResponse["data"] | null>(null);
  const [restart, setRestart] = useState(0);
  const [idx, setIdx] = useState(0);
  const [answers, setAnswers] = useState<Record<string, AnswerResult>>({});
  const [drafts, setDrafts] = useState<Record<string, unknown>>({});
  // Once a command begins, this is the immutable browser-side payload for
  // that question. An error means retry the same Core command, never change
  // the answer underneath its idempotency key.
  const [lockedDrafts, setLockedDrafts] = useState<Record<string, unknown>>({});
  const [answerErrors, setAnswerErrors] = useState<Record<string, string>>({});
  const [submitting, setSubmitting] = useState(false);
  const submittingRef = useRef(false);
  const [streak, setStreak] = useState(0);
  const [elapsed, setElapsed] = useState(0);
  // Correction feedback (signed-in only; Gateway returns 401 for guests).
  const [feedbackOpen, setFeedbackOpen] = useState(false);
  const [feedbackCategory, setFeedbackCategory] = useState<PracticeFeedbackCategory>(DEFAULT_FEEDBACK_CATEGORY);
  const [feedbackSuggestedAnswers, setFeedbackSuggestedAnswers] = useState<string[]>([]);
  const [feedbackDetail, setFeedbackDetail] = useState("");
  const [feedbackSubmitting, setFeedbackSubmitting] = useState(false);
  const [feedbackMessage, setFeedbackMessage] = useState("");
  const [feedbackError, setFeedbackError] = useState("");
  const feedbackRevision = useRef(0);
  const [feedbackID, setFeedbackID] = useState<string | null>(null);
  const [feedbackStatus, setFeedbackStatus] = useState<
    PortalPracticeFeedbackStatusResponse["data"]["status"] | null
  >(null);
  // In-question favorites are signed-in-only writes against the stable
  // bank_id + question_id reference, never the question version.
  const { user, ready: authReady } = useSyncExternalStore(
    authStore.subscribe,
    authStore.get,
    authStore.getServer
  );
  const [favorites, setFavorites] = useState<Set<string> | null>(null);
  const [favoriteBusy, setFavoriteBusy] = useState(false);
  const [favoriteError, setFavoriteError] = useState<string | null>(null);
  const favoriteKeys = useIdempotencyKey("practice-favorite");

  useEffect(() => {
    let cancelled = false;
    const load = async () => {
      const sessionIDParam = sessionIDFromLocation();
      if (sessionIDParam) {
        // 收藏练习会话由收藏夹页通过 createFavoritesSession 创建，经
        // sessionStorage 交接到本页（不存在按 ID 读取会话的服务端接口）。
        const payload = readPracticeSessionHandoff(sessionIDParam);
        if (!cancelled) {
          if (payload) {
            setSession(payload);
            setLoadState(payload.questions.length === 0 ? "empty" : "ready");
          } else {
            setLoadError("收藏练习会话已失效，请返回收藏夹重新发起。");
            setLoadState("error");
          }
        }
        return;
      }
      const parsed = practiceSetupFromLocation();
      if (!parsed.setup) {
        if (!cancelled) {
          setLoadError(parsed.error ?? "请先从题库目录选择一组练习后开始。");
          setLoadState("missing-selection");
        }
        return;
      }
      if (!cancelled) {
        setSetup(parsed.setup);
        setLoadError(null);
        setLoadState("setup");
      }
    };
    void load();
    return () => {
      cancelled = true;
    };
  }, [restart]);

  useEffect(() => {
    if (loadState !== "ready") return;
    const id = window.setInterval(() => setElapsed((value) => value + 1), 1000);
    return () => window.clearInterval(id);
  }, [loadState]);

  const sessionID = session?.session_id;
  const sessionBankID = session?.bank_id;
  // Best-effort seed of this bank's favorite set; a failed read keeps the
  // toggle usable and the server write result remains the source of truth.
  const { data: favoritesData, error: favoritesLoadError } = useDeferredFetch(
    () => {
      if (!user || !sessionBankID) return undefined;
      return fetchBankFavorites(sessionBankID);
    },
    [user, sessionID, sessionBankID]
  );
  const [favoritesSeedSessionID, setFavoritesSeedSessionID] = useState("");
  useEffect(() => {
    const timer = window.setTimeout(() => {
      if (favoritesData) {
        setFavorites(new Set(favoritesData.data.map((item) => item.question_id)));
        setFavoritesSeedSessionID(sessionID ?? "");
        return;
      }
      if (favoritesLoadError !== undefined && user) {
        setFavorites(new Set());
        setFavoriteError("收藏状态暂时无法读取，仍可重试收藏本题。");
        setFavoritesSeedSessionID(sessionID ?? "");
        return;
      }
      setFavorites(null);
      setFavoritesSeedSessionID("");
      setFavoriteError(null);
    }, 0);
    return () => window.clearTimeout(timer);
  }, [favoritesData, favoritesLoadError, sessionID, user]);

  const questions = session?.questions ?? [];
  const question = questions[idx];
  const currentKey = question ? questionKey(question) : "";
  const result = currentKey ? answers[currentKey] : undefined;
  const answerLocked = currentKey !== "" && Object.hasOwn(lockedDrafts, currentKey);
  const selected = currentKey ? (answerLocked ? lockedDrafts[currentKey] : drafts[currentKey]) : undefined;
  const correctCount = Object.values(answers).filter((item) => item.correct).length;
  const answeredCount = Object.keys(answers).length;

  const animateExplanation = () => {
    const panel = explainRef.current;
    if (!panel) return;
    if (window.matchMedia(REDUCED_MOTION).matches) {
      gsap.set(panel, { height: "auto" });
    } else {
      gsap.to(panel, { height: "auto", duration: 0.35, ease: "power2.out" });
    }
  };

  const resetFeedback = useCallback(() => {
    feedbackRevision.current += 1;
    setFeedbackOpen(false);
    setFeedbackCategory(DEFAULT_FEEDBACK_CATEGORY);
    setFeedbackSuggestedAnswers([]);
    setFeedbackDetail("");
    setFeedbackSubmitting(false);
    setFeedbackMessage("");
    setFeedbackError("");
    setFeedbackID(null);
    setFeedbackStatus(null);
  }, []);

  const goToQuestion = useCallback((nextIndex: number) => {
    if (submitting || nextIndex === idx || nextIndex < 0 || nextIndex >= questions.length) return;
    const focused = document.activeElement;
    if (focused instanceof HTMLElement && cardRef.current?.contains(focused)) {
      navigationFocusRef.current = focused.getAttribute("aria-label") ?? "";
    }
    resetFeedback();
    setIdx(nextIndex);
  }, [submitting, idx, questions.length, cardRef, resetFeedback]);

  // A result belongs to its immutable question key. Restore the explanation
  // after returning to a scored question; never hide a cached server result.
  useEffect(() => {
    if (explainRef.current) gsap.set(explainRef.current, { height: result ? "auto" : 0 });
    const label = navigationFocusRef.current;
    if (label !== null && cardRef.current) {
      navigationFocusRef.current = null;
      const button = label ? cardRef.current.querySelector<HTMLButtonElement>(`button[aria-label="${CSS.escape(label)}"]:not(:disabled)`) : null;
      const target = button ?? cardRef.current.querySelector<HTMLElement>("[data-question-stem]");
      target?.focus({ preventScroll: true });
    }
  }, [currentKey, result, cardRef]);

  useEffect(() => {
    if (loadState !== "ready") return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.isComposing || isInteractiveTarget(event.target) || submitting) return;
      if (event.key === "ArrowLeft" && idx > 0) {
        event.preventDefault();
        goToQuestion(idx - 1);
      } else if (event.key === "ArrowRight" && idx < questions.length - 1) {
        event.preventDefault();
        goToQuestion(idx + 1);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [goToQuestion, idx, loadState, questions.length, submitting]);

  const setSelected = (value: unknown) => {
    if (!question || result || answerLocked) return;
    setDrafts((current) => ({ ...current, [currentKey]: value }));
  };

  const submit = () => {
    if (!session || !question || result || submitting || submittingRef.current || !hasAnswer(question, selected)) return;
    submittingRef.current = true;
    const targetKey = currentKey;
    const submittedAnswer = selected;
    if (!answerLocked) {
      setLockedDrafts((current) => ({ ...current, [targetKey]: submittedAnswer }));
    }
    setSubmitting(true);
    setAnswerErrors((current) => {
      const next = { ...current };
      delete next[targetKey];
      return next;
    });
    const idempotencyKey = idempotencyKeyFor(
      `answer:${session.session_id}:${question.question_id}:${question.question_version_id}`,
      "practice-answer",
      idempotencyKeys
    );
    void submitPracticeAnswer(
      session.session_id,
      {
        question_id: question.question_id,
        question_version_id: question.question_version_id,
        answer: submittedAnswer,
      },
      idempotencyKey
    )
      .then((response) => {
        const serverResult = response.data;
        setAnswers((current) => (Object.hasOwn(current, targetKey) ? current : { ...current, [targetKey]: serverResult }));
        setStreak((current) => (serverResult.correct ? current + 1 : 0));
        if (!serverResult.correct && cardRef.current) {
          gsap.fromTo(
            cardRef.current,
            { x: 0 },
            { keyframes: [{ x: -7 }, { x: 6 }, { x: -3 }, { x: 0 }], duration: 0.35, ease: "power1.inOut" }
          );
        }
        animateExplanation();
      })
      .catch((error: unknown) => setAnswerErrors((current) => ({ ...current, [targetKey]: formatPortalError(error) })))
      .finally(() => {
        submittingRef.current = false;
        setSubmitting(false);
      });
  };

  const refreshFeedbackStatus = async (id: string) => {
    const revision = feedbackRevision.current;
    try {
      const response = await fetchPracticeFeedbackStatus(id);
      if (revision === feedbackRevision.current) setFeedbackStatus(response.data.status);
    } catch {
      // A later status read can still succeed; never block the accepted write.
    }
  };

  const handleFeedbackCategoryChange = (next: PracticeFeedbackCategory) => {
    setFeedbackCategory(next);
    setFeedbackError("");
    if (next !== "wrong_answer") {
      setFeedbackSuggestedAnswers([]);
    }
  };

  const handleToggleSuggestedAnswer = (key: string) => {
    const choices = quickAnswerChoicesForQuestion(question);
    if (!choices) return;
    setFeedbackError("");
    setFeedbackSuggestedAnswers((current) =>
      toggleSuggestedAnswer(
        current,
        key,
        choices.mode,
        choices.choices.map((item) => item.key)
      )
    );
  };

  const submitFeedback = async () => {
    if (feedbackSubmitting) return;
    if (!question || !session) return;
    const quickChoices = quickAnswerChoicesForQuestion(question);
    const resolved = resolveFeedbackSubmission({
      category: feedbackCategory,
      detail: feedbackDetail,
      suggestedAnswers: feedbackSuggestedAnswers,
      hasQuickChoices: quickChoices !== null,
    });
    if (!resolved.ok) {
      setFeedbackError(resolved.error);
      return;
    }
    const revision = feedbackRevision.current;
    const currentKeyValue = questionKey(question);
    const scope = `feedback:${currentKeyValue}:${feedbackCategory}:${resolved.detail}`;
    const idempotencyKey = idempotencyKeyFor(
      scope,
      "practice-feedback",
      idempotencyKeys
    );
    setFeedbackSubmitting(true);
    setFeedbackError("");
    setFeedbackMessage("");
    try {
      const input: PortalPracticeFeedbackInput = {
        bank_id: session.bank_id,
        question_id: question.question_id,
        question_version_id: question.question_version_id,
        category: feedbackCategory,
        detail: resolved.detail,
      };
      const response = await createPracticeFeedback(input, idempotencyKey);
      if (revision !== feedbackRevision.current) return;
      clearIdempotencyKey(scope, idempotencyKeys);
      setFeedbackID(response.data.resource_id);
      setFeedbackSuggestedAnswers([]);
      setFeedbackDetail("");
      setFeedbackMessage("反馈已提交，感谢你的建议！");
      void refreshFeedbackStatus(response.data.resource_id);
    } catch (error) {
      if (revision !== feedbackRevision.current) return;
      if (error instanceof PortalUnauthorizedError) {
        window.location.assign(
          `/account/login?next=${encodeURIComponent(window.location.pathname + window.location.search)}`
        );
        return;
      }
      setFeedbackError(formatPortalError(error));
    } finally {
      if (revision === feedbackRevision.current) setFeedbackSubmitting(false);
    }
  };

  const resetSessionView = () => {
    resetFeedback();
    setLoadError(null);
    setSession(null);
    setIdx(0);
    setAnswers({});
    setDrafts({});
    setLockedDrafts({});
    setAnswerErrors({});
    setStreak(0);
    setElapsed(0);
    if (explainRef.current) gsap.set(explainRef.current, { height: 0 });
  };

  const retrySessionLoad = () => {
    resetSessionView();
    setLoadState("loading");
    setRestart((value) => value + 1);
  };

  const startCommittedSession = async (selection: SessionSelection): Promise<SessionStartResult> => {
    if (!setup || !isValidQuestionCount(selection.questionCount)) {
      return "当前组卷设置无效，请重新选择题数。";
    }
    if (selection.mode === "chapter" && !selection.chapterID) {
      return "章节练习需要先选择章节。";
    }
    const input: PortalPracticeSessionInput = {
      bank_id: setup.bankID,
      bank_version_id: setup.bankVersionID,
      mode: selection.mode,
      ...(selection.mode === "chapter" ? { chapter_id: selection.chapterID } : {}),
      ...(selection.unansweredOnly ? { unanswered_only: true } : {}),
      question_count: selection.questionCount,
    };
    const scope = `create:${JSON.stringify(input)}`;
    const key = idempotencyKeyFor(scope, "practice-create", idempotencyKeys);
    try {
      const response = await createPracticeSession(input, key);
      // A confirmed Core result consumes this logical command. The same setup
      // can later start a fresh session with a new key; failures retain it.
      clearIdempotencyKey(scope, idempotencyKeys);
      resetSessionView();
      setBankName(selection.bankName ?? "");
      setSession(response.data);
      setLoadState(response.data.questions.length === 0 ? "empty" : "ready");
      return null;
    } catch (error) {
      if (
        selection.unansweredOnly &&
        error instanceof PortalHttpError &&
        error.errorCode === "no_unanswered_questions"
      ) {
        clearIdempotencyKey(scope, idempotencyKeys);
        return { kind: "no-unanswered" };
      }
      // Keep the setup mounted with its exact selection. Retry uses the same
      // command body and idempotency key, never a second read of the URL.
      return formatPortalError(error);
    }
  };

  const startAnotherSession = () => {
    // A handoff favorites session carries no bank params to re-create from;
    // send the user back to the folder for a fresh favorites session.
    if (sessionIDFromLocation()) {
      const bankIDValue = session?.bank_id;
      if (bankIDValue) {
        void router.replace(`/practice/favorites/${encodeURIComponent(bankIDValue)}`);
        return;
      }
    }
    resetSessionView();
    setLoadState("setup");
  };

  if (loadState === "loading") {
    return <PracticeState title="正在连接题库" detail="正在读取练习入口…" />;
  }
  if (loadState === "setup" && setup) {
    return <SessionSetup bankID={setup.bankID} bankVersionID={setup.bankVersionID} onStart={startCommittedSession} />;
  }
  if (loadState === "missing-selection") {
    return <PracticeState title="请先选择题库" detail={loadError ?? "请从题库目录选择练习后开始。"} />;
  }
  if (loadState === "error") {
    return (
      <PracticeState
        title="练习暂时不可用"
        detail={loadError ?? "暂时无法创建练习会话，请稍后重试。"}
        actionLabel="重试"
        onAction={retrySessionLoad}
      />
    );
  }
  if (loadState === "empty") {
    return session?.mode === "favorites" ? (
      <PracticeState
        title="收藏夹里暂时没有可练习题目"
        detail="不可用的收藏不会进入练习；可以返回收藏夹查看或取消收藏。"
      />
    ) : (
      <PracticeState title="当前题库没有可练习题目" detail="请返回题库目录重新选择。" />
    );
  }
  if (!session || !question) {
    return <PracticeState title="练习会话无效" detail="请返回题库目录重新选择。" />;
  }

  const weakChapters = Array.from(
    new Set(questions.filter((item) => answers[questionKey(item)]?.correct === false).map((item) => item.chapter))
  );

  if (loadState === "finished") {
    const accuracy = questions.length ? Math.round((correctCount / questions.length) * 100) : 0;
    return (
      <main className="mx-auto max-w-site px-5 py-16 md:px-8">
        <div className="max-w-3xl">
          <p data-enter className="font-mono text-xs text-ink/60">
            <span className="tracking-[0.3em] text-accent-text">RESULT</span>
            <span className="mx-2">/</span>
            本组结算
          </p>
          {session.repeat_notice ? (
            <p data-testid="chapter-repeat-notice" className="mt-6 border border-ink/20 px-4 py-3 text-sm leading-6 text-ink">
              {session.repeat_notice}
            </p>
          ) : null}
          <div data-enter className="mt-6 border border-ink p-8 md:p-12">
            <p className="font-display text-7xl font-bold md:text-8xl">
              {accuracy}
              <span className="ml-2 font-mono text-base font-normal text-ink/60">%</span>
            </p>
            <div className="mt-8 grid grid-cols-3 gap-4 border-t border-line pt-6 font-mono text-xs">
              <div>
                <p className="text-ink/60">正确率</p>
                <p className="mt-1 text-xl">{accuracy}%</p>
              </div>
              <div>
                <p className="text-ink/60">用时</p>
                <p className="mt-1 text-xl">{fmtTime(elapsed)}</p>
              </div>
              <div>
                <p className="text-ink/60">答对</p>
                <p className="mt-1 text-xl">{correctCount}/{questions.length}</p>
              </div>
            </div>
            <div className="mt-6 border-t border-line pt-6">
              <p className="font-mono text-xs text-ink/60">薄弱章节</p>
              {weakChapters.length ? (
                <div className="mt-2 flex flex-wrap gap-2">
                  {weakChapters.map((chapter) => (
                    <span key={chapter} className="border border-accent px-2 py-1 font-mono text-xs text-accent-text">{chapter}</span>
                  ))}
                </div>
              ) : (
                <p className="mt-2 font-mono text-xs text-ink/60">当前没有错误题目。</p>
              )}
            </div>
          </div>
          <BankDifficultyPanel
            bankID={session.bank_id}
            refreshKey={answeredCount}
            className="mt-6"
          />
          <div data-enter className="mt-8 flex flex-wrap gap-4">
            <button
              type="button"
              onClick={startAnotherSession}
              className="border border-ink bg-ink px-7 py-3.5 font-mono text-sm text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink"
            >
              再来一组
            </button>
            <TransitionLink
              href="/practice"
              className="border border-ink/30 px-7 py-3.5 font-mono text-sm text-ink transition-colors hover:border-accent hover:text-accent-text"
            >
              返回题库目录 →
            </TransitionLink>
          </div>
        </div>
      </main>
    );
  }

  const confirmed = result !== undefined;
  const favoriteSeedReady = !user || favoritesSeedSessionID === sessionID;

  const toggleFavorite = () => {
    if (!question || !session || favoriteBusy || !favoriteSeedReady) return;
    if (!authReady) return;
    if (!user) {
      redirectToLogin(window.location.pathname + window.location.search);
      return;
    }
    const wasFavorited = favorites?.has(question.question_id) ?? false;
    const scope = `favorite:${session.bank_id}:${question.question_id}`;
    const idempotencyKey = favoriteKeys.obtain(scope);
    setFavoriteBusy(true);
    setFavoriteError(null);
    const command = wasFavorited
      ? unfavoriteQuestion(session.bank_id, question.question_id, idempotencyKey)
      : favoriteQuestion(session.bank_id, question.question_id, idempotencyKey);
    command
      .then(() => {
        // One logical toggle consumed the key; the next toggle mints a fresh
        // key so Core never replays a stale favorite/unfavorite record.
        favoriteKeys.clear(scope);
        setFavorites((current) => {
          const next = new Set(current ?? []);
          if (wasFavorited) next.delete(question.question_id);
          else next.add(question.question_id);
          return next;
        });
      })
      .catch((error: unknown) => {
        if (error instanceof PortalUnauthorizedError) {
          redirectToLogin(window.location.pathname + window.location.search);
          return;
        }
        setFavoriteError(formatPortalError(error));
      })
      .finally(() => setFavoriteBusy(false));
  };

  const renderQuestion = (position: number, active: boolean) => {
    const question = questions[position];
    const idx = position;
    const currentKey = questionKey(question);
    const result = answers[currentKey];
    const confirmed = result !== undefined;
    const answerLocked = Object.hasOwn(lockedDrafts, currentKey);
    const selected = answerLocked ? lockedDrafts[currentKey] : drafts[currentKey];
    const answerError = answerErrors[currentKey];
    const options = question.options ?? [];
    const blankCount = resolveBlankCount(question);
    const stemContent =
      question.type === "blank"
        ? stripLegacyBlankSeparatorHint(question.content, blankCount)
        : question.content;
    const blankResults = confirmed ? resolveBlankResults(result?.blank_results) : null;
    const optionIndexes = Array.isArray(selected) ? selected.filter((value): value is number => typeof value === "number") : [];
    const isFavorited = !!(user && favorites?.has(question.question_id));
    const favoriteLabel = !authReady
      ? "收藏"
      : !user
        ? "登录后收藏"
        : !favoriteSeedReady
          ? "读取收藏中…"
          : favoriteBusy
          ? isFavorited
            ? "取消收藏中…"
            : "收藏中…"
          : isFavorited
            ? "已收藏 ✓"
            : "收藏 +";
    return (
          <div
            ref={active ? cardRef : undefined}
            data-testid={active ? "practice-question-card" : undefined}
            className="min-w-0 border border-ink bg-paper px-4 pt-3.5 pb-5 md:p-8"
          >
            <div className="flex items-center gap-2 sm:gap-3">
              <span className="shrink-0 font-mono text-xs text-accent-text">Q-{String(idx + 1).padStart(2, "0")}</span>
              <span className="min-w-0 truncate border border-line px-2 py-0.5 font-mono text-xs text-ink/60">{question.chapter}</span>
              <span className="shrink-0 border border-line px-2 py-0.5 font-mono text-xs text-ink/60">{questionTypeLabel(question.type)}</span>
              <span className="ml-auto shrink-0">
                <button
                  type="button"
                  onClick={toggleFavorite}
                  disabled={favoriteBusy || !authReady || !favoriteSeedReady}
                  aria-pressed={user ? isFavorited : undefined}
                  className={cn(
                    "min-h-11 whitespace-nowrap border px-2.5 py-1.5 font-mono text-xs transition-[border-color] sm:px-3",
                    favoriteBusy || !authReady || !favoriteSeedReady
                      ? "cursor-not-allowed border-line text-ink/30"
                      : !user
                        ? "border-ink/30 text-ink/60 hover:border-ink hover:text-ink"
                        : isFavorited
                          ? "border-accent bg-accent/5 text-accent-text hover:border-ink hover:text-ink"
                          : "border-ink/30 text-ink/60 hover:border-accent hover:text-accent-text"
                  )}
                >
                  {favoriteLabel}
                </button>
              </span>
            </div>
            {favoriteError && (
              <p role="alert" className="mt-3 font-mono text-xs text-accent-text">
                {favoriteError}
              </p>
            )}
            {/* The live region stays mounted so the verdict is announced when it arrives. */}
            <div role="status" data-testid="practice-verdict" className={result || answerError ? "mt-3 md:mt-5" : undefined}>
              {result ? (
                <div className="flex flex-wrap items-center gap-2.5">
                  <p
                    className={cn(
                      "inline-flex items-center gap-2 border px-3 py-1 font-mono text-sm",
                      result.correct ? OPTION_FEEDBACK_CLASS.correct : OPTION_FEEDBACK_CLASS.wrong
                    )}
                  >
                    <span aria-hidden="true">{result.correct ? "✓" : "✗"}</span>
                    {result.correct ? "回答正确" : "回答错误"}
                  </p>
                  <span className="font-mono text-xs text-ink/60">已记录</span>
                </div>
              ) : answerError ? (
                <p className="border border-accent px-4 py-3 font-mono text-xs text-accent-text">
                  本题尚未确认，成绩未记录。请重试提交；恢复后会用同一身份核对这次作答。
                </p>
              ) : null}
            </div>
            <div role="heading" aria-level={1} data-question-stem tabIndex={-1} className={cn("text-xl font-medium leading-relaxed md:text-2xl", result ? "mt-3 md:mt-4" : "mt-4 md:mt-5")}><QuestionMarkdown content={stemContent} /></div>

            <div className="mt-4 space-y-2.5 md:mt-8 md:space-y-3">
              {(question.type === "single" || question.type === "multi") && options.map((option, optionIndex) => {
                const selectedHere = question.type === "multi" ? optionIndexes.includes(optionIndex) : selected === optionIndex;
                const feedback = confirmed
                  ? choiceOptionState({ selected: selectedHere, expectedAnswer: result.expected_answer, option, index: optionIndex })
                  : null;
                return (
                  <button
                    key={optionIndex}
                    type="button"
                    disabled={confirmed || answerLocked}
                    onClick={() => {
                      if (question.type === "multi") {
                        setSelected(selectedHere ? optionIndexes.filter((value) => value !== optionIndex) : [...optionIndexes, optionIndex]);
                      } else {
                        setSelected(optionIndex);
                      }
                    }}
                    className={cn(
                    "flex w-full items-center gap-4 border px-4 py-3 text-left transition-colors",
                    !confirmed && selectedHere && "border-ink border-l-4 border-l-accent",
                    !confirmed && !selectedHere && !answerLocked && "border-line hover:border-ink/40",
                    !confirmed && !selectedHere && answerLocked && "border-line opacity-50",
                      feedback && OPTION_FEEDBACK_CLASS[feedback]
                    )}
                  >
                    <span className="font-mono text-xs">{OPTION_LABEL[optionIndex] ?? optionIndex + 1}</span>
                    <QuestionMarkdown option className="flex-1 text-sm md:text-base" content={option} />
                    {feedback && <OptionFeedbackMark state={feedback} />}
                  </button>
                );
              })}
              {question.type === "judge" && (
                <div className="grid grid-cols-2 gap-3">
                  {[true, false].map((value) => {
                    const selectedHere = selected === value;
                    const feedback = confirmed
                      ? judgeOptionState({ selected: selectedHere, expectedAnswer: result.expected_answer, value })
                      : null;
                    return (
                      <button
                        key={String(value)}
                        type="button"
                        disabled={confirmed || answerLocked}
                        onClick={() => setSelected(value)}
                        className={cn(
                          "border px-4 py-3 font-mono text-sm transition-colors",
                          !confirmed && selectedHere && "border-ink bg-ink text-paper",
                          !confirmed && !selectedHere && !answerLocked && "border-line hover:border-ink/40",
                          !confirmed && !selectedHere && answerLocked && "border-line opacity-50",
                          feedback && OPTION_FEEDBACK_CLASS[feedback]
                        )}
                      >
                        <span className="inline-flex items-center justify-center gap-3">
                          <span>{value ? "正确" : "错误"}</span>
                          {feedback && <OptionFeedbackMark state={feedback} />}
                        </span>
                      </button>
                    );
                  })}
                </div>
              )}
              {question.type === "blank" && (
                <BlankAnswerInput
                  blankCount={blankCount}
                  inputModeHint={question.blank_input_mode}
                  value={selected}
                  disabled={confirmed || answerLocked}
                  confirmed={confirmed}
                  blankResults={result?.blank_results}
                  onChange={(next) => setSelected(next)}
                  onSubmit={submit}
                />
              )}
              {(question.type === "single" || question.type === "multi") && options.length === 0 && (
                <p className="border border-accent px-4 py-3 text-sm text-accent-text">这道题的选项暂时显示不出来，可以先做其他题。</p>
              )}
            </div>

            <div ref={active ? explainRef : undefined} className={confirmed ? "overflow-hidden" : "h-0 overflow-hidden"}>
              {confirmed && (
                <div className="mt-6 border-t border-line pt-5">
                  <p className="font-mono text-xs text-accent-text">
                    解析 / <span className="tracking-[0.25em]">EXPLAIN</span>
                  </p>
                  {!blankResults && (
                    <QuestionMarkdown
                      className="mt-2 font-mono text-xs text-ink/60"
                      content={`参考答案：${expectedAnswerText(result.expected_answer, question)}`}
                    />
                  )}
                  <QuestionMarkdown className="mt-2 text-sm leading-7 text-ink/80" content={result.analysis || "本题暂无补充解析。"} />
                  {result.replayed && <p className="mt-2 font-mono text-xs text-ink/60">这次作答之前已提交成功，显示的是当时的判题结果。</p>}
                </div>
              )}
            </div>

            {answerError && (
              <p role="alert" className="mt-5 border border-accent px-4 py-3 text-sm text-accent-text">{answerError}</p>
            )}
            <div className="mt-6 flex flex-wrap gap-4 md:mt-8">
              {!confirmed ? (
                <button
                  type="button"
                  onClick={submit}
                  disabled={submitting || !hasAnswer(question, selected) || ((question.type === "single" || question.type === "multi") && options.length === 0)}
                  className={cn(
                    "border px-7 py-3 font-mono text-sm transition-[border-color]",
                    submitting || !hasAnswer(question, selected) || ((question.type === "single" || question.type === "multi") && options.length === 0)
                      ? "cursor-not-allowed border-line text-ink/30"
                      : "border-ink bg-ink text-paper hover:border-accent hover:bg-accent hover:text-ink dark:hover:text-paper"
                  )}
                >
                  {submitting ? "正在提交…" : answerError ? "重试提交" : "确认"}
                </button>
              ) : (
                <button
                  type="button"
                  onClick={() => {
                    if (idx === questions.length - 1) setLoadState("finished");
                    else goToQuestion(idx + 1);
                  }}
                  className="border border-ink bg-ink px-7 py-3 font-mono text-sm text-paper transition-[border-color] hover:border-accent hover:bg-accent hover:text-ink dark:hover:text-paper"
                >
                  {idx === questions.length - 1 ? "查看结算 →" : "下一题 →"}
                </button>
              )}
            </div>

            <div className="mt-4 flex items-center justify-between gap-2 lg:hidden" role="group" aria-label="题目导航">
              <button
                type="button"
                aria-label="上一道题"
                disabled={idx === 0 || submitting}
                onClick={() => goToQuestion(idx - 1)}
                className="min-h-11 border border-ink/30 px-4 font-mono text-xs disabled:cursor-not-allowed disabled:border-line disabled:text-ink/30"
              >
                ← 上一题
              </button>
              <QuizMobileAnswerSheetDialog
                questions={questions}
                currentIndex={idx}
                answers={answers}
                disabled={submitting}
                onSelect={goToQuestion}
              />
              <button
                type="button"
                aria-label="下一道题"
                disabled={idx === questions.length - 1 || submitting}
                onClick={() => goToQuestion(idx + 1)}
                className="min-h-11 border border-ink/30 px-4 font-mono text-xs disabled:cursor-not-allowed disabled:border-line disabled:text-ink/30"
              >
                下一题 →
              </button>
            </div>

            <QuizFeedbackPanel
              open={feedbackOpen}
              onToggle={() => setFeedbackOpen((open) => !open)}
              category={feedbackCategory}
              onCategoryChange={handleFeedbackCategoryChange}
              quickAnswerChoices={quickAnswerChoicesForQuestion(question)}
              suggestedAnswers={feedbackSuggestedAnswers}
              onToggleSuggestedAnswer={handleToggleSuggestedAnswer}
              detail={feedbackDetail}
              onDetailChange={(value) => {
                setFeedbackDetail(value);
                if (feedbackError) setFeedbackError("");
              }}
              submitting={feedbackSubmitting}
              message={feedbackMessage}
              status={feedbackStatus}
              error={feedbackError}
              feedbackId={feedbackID}
              onSubmit={() => void submitFeedback()}
              onRefreshStatus={(id) => void refreshFeedbackStatus(id)}
            />
          </div>
    );
  };

  const activeAskAiContext: PracticeAskAiQuestionContext = {
    bank_id: session.bank_id,
    question_id: question.question_id,
    ...(bankName ? { bank_name: bankName } : {}),
    chapter: question.chapter,
    question_type: question.type,
    stem:
      question.type === "blank"
        ? stripLegacyBlankSeparatorHint(question.content, resolveBlankCount(question))
        : question.content,
    ...(question.options && question.options.length > 0 ? { options: question.options } : {}),
    ...(formatUserAnswerForAi(question, selected)
      ? { user_answer: formatUserAnswerForAi(question, selected) }
      : {}),
    submitted: confirmed,
    ...(confirmed ? { correct: result.correct } : {}),
    ...(confirmed ? { expected_answer: expectedAnswerText(result.expected_answer, question) } : {}),
    ...(confirmed && result.analysis ? { analysis: result.analysis } : {}),
  };

  return (
    // 内容框与页头同为 max-w-site，左缘与返回链接对齐；答题区仍限在 max-w-6xl，行宽不随宽屏拉长。
    <main className="mx-auto max-w-site px-5 pt-3 pb-10 md:px-8 md:pt-6 lg:pt-10">
      <div className="flex max-w-6xl items-center gap-3 border-b border-line pb-2.5 md:pb-4">
        <div data-block data-enter className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-2 md:gap-x-8 md:gap-y-3">
          <p className="font-mono text-sm">第 <span className="text-accent-text">{idx + 1}</span> / {questions.length} 题</p>
          <div className="h-1 min-w-16 flex-1 bg-ink/10 sm:min-w-32">
            <div className="h-full bg-accent transition-[width] duration-300" style={{ width: `${((idx + (confirmed ? 1 : 0)) / questions.length) * 100}%` }} />
          </div>
          <p className="font-mono text-xs text-ink/60">用时 {fmtTime(elapsed)}</p>
          <p className="font-mono text-xs text-ink/60">已答 <span className="text-accent-text">{answeredCount}</span></p>
          <p className="font-mono text-xs text-ink/60">连对 <span className={streak >= 3 ? "text-accent-text" : ""}>{streak}</span></p>
        </div>
        <PracticeAskAiWidget
          questionKey={currentKey}
          questionLabel={`Q-${String(idx + 1).padStart(2, "0")}`}
          context={activeAskAiContext}
        />
      </div>

      {session.repeat_notice ? (
        <p data-testid="chapter-repeat-notice" className="mt-6 max-w-6xl border border-ink/20 px-4 py-3 text-sm leading-6 text-ink">
          {session.repeat_notice}
        </p>
      ) : null}

      <div className="mt-3 grid max-w-6xl gap-8 md:mt-8 lg:grid-cols-[minmax(0,1fr)_12rem]">
        <div data-block className="min-w-0 overflow-x-clip">
          <QuestionPager count={questions.length} index={idx} disabled={submitting} onChange={goToQuestion} renderQuestion={renderQuestion} />
        </div>

        <QuizDesktopAnswerSheet
          questions={questions}
          currentIndex={idx}
          answers={answers}
          onSelect={goToQuestion}
        />
      </div>
    </main>
  );
}

function PracticeState({
  title,
  detail,
  actionLabel,
  onAction,
}: {
  title: string;
  detail: string;
  actionLabel?: string;
  onAction?: () => void;
}) {
  return (
    // 与页头同一个内容框，左缘与返回链接对齐；卡片仍限在 max-w-3xl。
    <main className="mx-auto max-w-site px-5 py-16 md:px-8">
      <div className="max-w-3xl">
        <div data-enter className="border border-ink p-8 md:p-12">
          <p className="font-mono text-xs text-accent-text">
            <span className="tracking-[0.3em]">PRACTICE</span> / 刷题
          </p>
          <h1 className="mt-5 text-2xl font-medium md:text-3xl">{title}</h1>
          <p className="mt-4 max-w-xl text-sm leading-7 text-ink/70">{detail}</p>
          <div className="mt-8 flex flex-wrap gap-4">
            {actionLabel && onAction && (
              <button type="button" onClick={onAction} className="border border-ink bg-ink px-6 py-3 font-mono text-sm text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink">
                {actionLabel}
              </button>
            )}
            <TransitionLink href="/practice" className="border border-ink/30 px-6 py-3 font-mono text-sm text-ink transition-colors hover:border-accent hover:text-accent-text">
              返回题库目录 →
            </TransitionLink>
          </div>
        </div>
      </div>
    </main>
  );
}
