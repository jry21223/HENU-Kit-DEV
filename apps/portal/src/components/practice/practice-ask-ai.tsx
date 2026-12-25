"use client";

import { useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import QuestionMarkdown from "@/components/practice/question-markdown";
import { formatPortalError, PortalHttpError } from "@/lib/api/client";
import { cn } from "@/lib/cn";
import { compactStemPreview, normalizeAiMarkdown } from "@/lib/practice/ask-ai-markdown";
import {
  buildAssistantHandoffUrl,
  MAX_ASK_AI_HISTORY_MESSAGES,
  MAX_ASK_AI_INPUT_LENGTH,
  parseRetryAfterSeconds,
  questionTypeDisplay,
  quickPromptsForQuestion,
  streamPracticeAskAi,
  writeAssistantHandoff,
  type PracticeAskAiMessage,
  type PracticeAskAiMode,
  type PracticeAskAiQuestionContext,
} from "@/lib/practice/ask-ai";

interface ThreadState {
  messages: PracticeAskAiMessage[];
  error: string | null;
  lastFailedPrompt: { prompt: string; mode: PracticeAskAiMode } | null;
}

const EMPTY_THREAD: ThreadState = {
  messages: [],
  error: null,
  lastFailedPrompt: null,
};

function contextStatusLabel(context: PracticeAskAiQuestionContext): string {
  if (!context.submitted) return "未提交 · 启发引导";
  if (context.correct === false) return "已提交 · 错题精讲";
  if (context.correct === true) return "已提交 · 巩固拓展";
  return "已含答案与解析";
}

export interface PracticeAskAiWidgetProps {
  questionKey: string;
  questionLabel: string;
  context: PracticeAskAiQuestionContext;
  /** Controlled open state (optional, used by review cards). */
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** Whether to render the floating circle trigger when closed. */
  showFab?: boolean;
}

export function PracticeAskAiWidget({
  questionKey,
  questionLabel,
  context,
  open: controlledOpen,
  onOpenChange,
  showFab = true,
}: PracticeAskAiWidgetProps) {
  const inputId = useId();
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
  const isOpen = controlledOpen !== undefined ? controlledOpen : uncontrolledOpen;
  const setOpen = useCallback(
    (next: boolean) => {
      if (controlledOpen === undefined) {
        setUncontrolledOpen(next);
      }
      onOpenChange?.(next);
    },
    [controlledOpen, onOpenChange]
  );

  const [threads, setThreads] = useState<Record<string, ThreadState>>({});
  const [inputValue, setInputValue] = useState("");
  const [streamingKey, setStreamingKey] = useState<string | null>(null);
  const [streamingDraft, setStreamingDraft] = useState("");
  const [switchNotice, setSwitchNotice] = useState<string | null>(null);
  const [retryCountdown, setRetryCountdown] = useState(0);
  const [trackedQuestionKey, setTrackedQuestionKey] = useState(questionKey);

  const abortRef = useRef<AbortController | null>(null);
  const scrollContainerRef = useRef<HTMLDivElement | null>(null);
  const fabButtonRef = useRef<HTMLButtonElement | null>(null);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);

  if (trackedQuestionKey !== questionKey) {
    setTrackedQuestionKey(questionKey);
    setInputValue("");
    setStreamingKey(null);
    setStreamingDraft("");
    setSwitchNotice(isOpen ? `已切换至 ${questionLabel}，题目上下文已同步` : null);
  }

  const thread = threads[questionKey] ?? EMPTY_THREAD;
  const isStreamingHere = streamingKey === questionKey;
  const quickPrompts = useMemo(
    () =>
      quickPromptsForQuestion({
        question_type: context.question_type,
        submitted: context.submitted,
        correct: context.correct,
      }),
    [context.question_type, context.submitted, context.correct]
  );

  const latestAssistantReply = useMemo(() => {
    if (isStreamingHere && streamingDraft.trim()) return streamingDraft;
    for (let i = thread.messages.length - 1; i >= 0; i -= 1) {
      if (thread.messages[i].role === "assistant") return thread.messages[i].content;
    }
    return undefined;
  }, [isStreamingHere, streamingDraft, thread.messages]);

  const assistantHref = useMemo(
    () => buildAssistantHandoffUrl(context, latestAssistantReply),
    [context, latestAssistantReply]
  );

  const cancelInFlight = useCallback(() => {
    abortRef.current?.abort();
    abortRef.current = null;
    setStreamingKey(null);
    setStreamingDraft("");
  }, []);

  // Abort any in-flight stream when switching questions or unmounting.
  useEffect(() => {
    return () => {
      abortRef.current?.abort();
      abortRef.current = null;
    };
  }, [questionKey]);

  useEffect(() => {
    if (retryCountdown <= 0) return;
    const timer = window.setInterval(() => {
      setRetryCountdown((prev) => (prev <= 1 ? 0 : prev - 1));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [retryCountdown]);

  useEffect(() => {
    if (!isOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        setOpen(false);
        fabButtonRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isOpen, setOpen]);

  useEffect(() => {
    const el = scrollContainerRef.current;
    if (!el || !isOpen) return;
    el.scrollTop = el.scrollHeight;
  }, [isOpen, thread.messages.length, streamingDraft, thread.error]);

  const sendPrompt = useCallback(
    async (rawPrompt: string, explicitMode?: PracticeAskAiMode) => {
      const prompt = rawPrompt.trim();
      if (!prompt || streamingKey !== null || retryCountdown > 0) return;
      if (prompt.length > MAX_ASK_AI_INPUT_LENGTH) return;

      const targetKey = questionKey;
      const mode: PracticeAskAiMode =
        explicitMode ?? (context.submitted ? "explain" : "hint");
      const baseMessages = (threads[targetKey]?.messages ?? []).slice(
        -(MAX_ASK_AI_HISTORY_MESSAGES - 1)
      );
      const nextMessages: PracticeAskAiMessage[] = [
        ...baseMessages,
        { role: "user", content: prompt },
      ];

      setSwitchNotice(null);
      setInputValue("");
      setThreads((prev) => ({
        ...prev,
        [targetKey]: {
          messages: nextMessages,
          error: null,
          lastFailedPrompt: null,
        },
      }));

      const controller = new AbortController();
      abortRef.current = controller;
      setStreamingKey(targetKey);
      setStreamingDraft("");

      let assembled = "";
      try {
        const result = await streamPracticeAskAi({
          question: context,
          mode,
          messages: nextMessages,
          signal: controller.signal,
          onDelta: (chunk) => {
            assembled += chunk;
            setStreamingDraft(assembled);
          },
        });

        const finalText = result.fullText.trim() || assembled.trim();
        setThreads((prev) => {
          const current = prev[targetKey] ?? EMPTY_THREAD;
          return {
            ...prev,
            [targetKey]: {
              messages: [
                ...current.messages,
                { role: "assistant" as const, content: finalText },
              ].slice(-MAX_ASK_AI_HISTORY_MESSAGES),
              error: null,
              lastFailedPrompt: null,
            },
          };
        });
      } catch (error) {
        if (error instanceof DOMException && error.name === "AbortError") {
          if (assembled.trim()) {
            const partial = assembled.trim();
            setThreads((prev) => {
              const current = prev[targetKey] ?? EMPTY_THREAD;
              return {
                ...prev,
                [targetKey]: {
                  messages: [
                    ...current.messages,
                    { role: "assistant" as const, content: `${partial}\n\n（已停止生成）` },
                  ].slice(-MAX_ASK_AI_HISTORY_MESSAGES),
                  error: null,
                  lastFailedPrompt: null,
                },
              };
            });
          }
          return;
        }

        let errorText = formatPortalError(error);
        if (error instanceof PortalHttpError && error.status === 429) {
          const secs = parseRetryAfterSeconds(error.retryAfter) ?? 15;
          setRetryCountdown(secs);
          errorText = `提问太频繁了，请 ${secs} 秒后再试。`;
        }
        setThreads((prev) => {
          const current = prev[targetKey] ?? EMPTY_THREAD;
          return {
            ...prev,
            [targetKey]: {
              messages: current.messages,
              error: errorText,
              lastFailedPrompt: { prompt, mode },
            },
          };
        });
      } finally {
        if (abortRef.current === controller) {
          abortRef.current = null;
        }
        setStreamingKey((current) => (current === targetKey ? null : current));
        setStreamingDraft("");
      }
    },
    [context, questionKey, retryCountdown, streamingKey, threads]
  );

  const clearCurrentThread = () => {
    cancelInFlight();
    setSwitchNotice(null);
    setThreads((prev) => ({
      ...prev,
      [questionKey]: EMPTY_THREAD,
    }));
  };

  const handleClose = () => {
    setOpen(false);
    window.setTimeout(() => fabButtonRef.current?.focus(), 0);
  };

  const handleOpen = () => {
    setOpen(true);
    window.setTimeout(() => inputRef.current?.focus(), 0);
  };

  const canSend =
    inputValue.trim().length > 0 &&
    inputValue.trim().length <= MAX_ASK_AI_INPUT_LENGTH &&
    streamingKey === null &&
    retryCountdown === 0;

  return (
    <div data-no-question-swipe>
      {showFab && !isOpen && (
        <button
          ref={fabButtonRef}
          type="button"
          data-testid="practice-ask-ai-fab"
          onClick={handleOpen}
          aria-label={`打开问 AI 刷题助教（当前 ${questionLabel}）`}
          aria-expanded={false}
          className="fixed right-4 bottom-4 z-40 inline-flex size-14 flex-col items-center justify-center rounded-full border border-ink bg-ink text-paper shadow-[0_6px_20px_rgba(22,21,19,0.2)] transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring lg:right-6 lg:bottom-20"
        >
          <span
            aria-hidden="true"
            className="absolute top-1 right-1 size-2.5 rounded-full bg-accent ring-2 ring-paper"
          />
          <svg
            aria-hidden="true"
            viewBox="0 0 20 20"
            fill="none"
            className="size-4 shrink-0"
          >
            <path
              d="M10 2.5L11.8 7.5L16.8 9.3L11.8 11.1L10 16.1L8.2 11.1L3.2 9.3L8.2 7.5L10 2.5Z"
              stroke="currentColor"
              strokeWidth="1.5"
              strokeLinejoin="round"
            />
          </svg>
          <span className="mt-0.5 text-xs leading-none font-medium">问 AI</span>
        </button>
      )}

      {isOpen && (
        <>
          <div
            aria-hidden="true"
            onClick={handleClose}
            className="fixed inset-0 z-40 bg-ink/35 md:hidden"
          />
          <section
            role="dialog"
            aria-label="AI 刷题助教"
            data-testid="practice-ask-ai-panel"
            className="fixed inset-x-0 bottom-0 z-50 flex h-[80dvh] max-h-[640px] flex-col border-t border-ink bg-paper-raised text-ink shadow-[0_12px_36px_rgba(22,21,19,0.18)] md:inset-x-auto md:right-6 md:bottom-6 md:h-[min(620px,calc(100vh-3.5rem))] md:w-[min(436px,calc(100vw-3rem))] md:rounded-[4px] md:border"
          >
            {/* Header */}
            <header className="flex items-center justify-between gap-2 border-b border-line bg-paper px-4 py-2.5">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs font-bold tracking-[0.18em] text-accent-text">
                    AI
                  </span>
                  <h2 className="font-display text-sm font-bold text-ink">
                    刷题助教
                  </h2>
                  <span className="border border-ink/25 bg-paper-raised px-1.5 py-0.5 font-mono text-xs text-ink/70">
                    {questionLabel}
                  </span>
                  <span className="font-mono text-xs text-ink/60">
                    {questionTypeDisplay(context.question_type)}
                  </span>
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                {thread.messages.length > 0 && (
                  <button
                    type="button"
                    data-testid="practice-ask-ai-clear"
                    onClick={clearCurrentThread}
                    className="inline-flex min-h-11 items-center border border-transparent px-2.5 font-mono text-xs text-ink/65 transition-colors hover:border-ink/25 hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
                  >
                    清空
                  </button>
                )}
                <button
                  type="button"
                  data-testid="practice-ask-ai-close"
                  onClick={handleClose}
                  aria-label="收起 AI 助教"
                  className="inline-flex min-h-11 items-center border border-ink/30 bg-paper-raised px-3 font-mono text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-focus-ring"
                >
                  收起
                </button>
              </div>
            </header>

            {/* Auto-injected context bar */}
            <div
              data-testid="practice-ask-ai-context"
              className="border-b border-line bg-paper px-4 py-2.5"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-xs font-medium text-ink">
                  已自动带入当前题目
                  {context.bank_name ? ` · ${context.bank_name}` : ""}
                </span>
                <span
                  className={cn(
                    "border px-2 py-0.5 text-xs",
                    !context.submitted || context.correct === false
                      ? "border-accent/50 bg-accent-soft text-accent-text"
                      : "border-ink/30 bg-paper-raised text-ink"
                  )}
                >
                  {contextStatusLabel(context)}
                </span>
              </div>
              <p className="mt-1 truncate text-xs text-ink/65">
                {compactStemPreview(context.stem)}
              </p>
              {context.submitted && (context.user_answer || context.expected_answer) && (
                <p
                  data-testid="practice-ask-ai-answer-summary"
                  className="mt-1 truncate font-mono text-xs text-ink/70"
                >
                  {context.user_answer ? `你的作答：${context.user_answer}` : ""}
                  {context.user_answer && context.expected_answer ? " · " : ""}
                  {context.expected_answer ? `参考答案：${context.expected_answer}` : ""}
                </p>
              )}
              {switchNotice && (
                <p
                  role="status"
                  data-testid="practice-ask-ai-switch-notice"
                  className="mt-1.5 border-l-2 border-accent pl-2 text-xs text-accent-text"
                >
                  {switchNotice}
                </p>
              )}
            </div>

            {/* Conversation area */}
            <div
              ref={scrollContainerRef}
              className="min-h-0 flex-1 space-y-4 overflow-y-auto px-4 py-4"
            >
              {thread.messages.length === 0 && !isStreamingHere ? (
                <div className="space-y-3">
                  <p className="text-xs leading-6 text-ink/70">
                    {context.submitted
                      ? "不用复制题目，已自动带入题干、选项、你的作答与参考解析。点一个问题马上开讲："
                      : "不用复制题目，已自动带入题干与选项。未提交前默认只给思路提示，不直接剧透答案："}
                  </p>
                  <div
                    className="flex flex-wrap gap-2"
                    role="group"
                    aria-label="快捷提问"
                  >
                    {quickPrompts.map((item) => (
                      <button
                        key={item.id}
                        type="button"
                        data-testid={`practice-ask-ai-quick-${item.id}`}
                        disabled={streamingKey !== null || retryCountdown > 0}
                        onClick={() => void sendPrompt(item.prompt, item.mode)}
                        className={cn(
                          "min-h-11 rounded-full border px-3.5 py-2 text-left text-xs transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-45",
                          item.accent
                            ? "border-accent bg-accent-soft text-accent-text hover:bg-accent hover:text-ink"
                            : "border-ink/30 bg-paper text-ink hover:border-ink hover:bg-ink hover:text-paper"
                        )}
                      >
                        {item.label}
                      </button>
                    ))}
                  </div>
                </div>
              ) : (
                <>
                  {thread.messages.map((message, index) => (
                    <div
                      key={`${questionKey}-${index}`}
                      data-testid={
                        message.role === "user"
                          ? "practice-ask-ai-msg-user"
                          : "practice-ask-ai-msg-assistant"
                      }
                      className={cn(
                        message.role === "user"
                          ? "ml-6 min-w-0 border border-ink/20 bg-paper px-3.5 py-2.5 text-sm leading-6 text-ink"
                          : "min-w-0 max-w-full border-l-2 border-accent bg-paper-raised py-0.5 pl-3.5 text-sm leading-7 text-ink"
                      )}
                    >
                      <p className="mb-1 text-xs font-medium text-ink/65">
                        {message.role === "user" ? "你" : "AI 助教"}
                      </p>
                      {message.role === "user" ? (
                        <p className="whitespace-pre-wrap">{message.content}</p>
                      ) : (
                        <QuestionMarkdown
                          content={normalizeAiMarkdown(message.content)}
                          className="ask-ai-markdown text-sm leading-7 text-ink"
                        />
                      )}
                    </div>
                  ))}

                  {isStreamingHere && (
                    <div
                      data-testid="practice-ask-ai-streaming"
                      className="min-w-0 max-w-full border-l-2 border-accent bg-paper-raised py-0.5 pl-3.5 text-sm leading-7 text-ink"
                    >
                      <div className="mb-1 flex items-center justify-between gap-2">
                        <span className="text-xs font-medium text-accent-text">
                          AI 助教正在回答…
                        </span>
                        <button
                          type="button"
                          onClick={cancelInFlight}
                          className="min-h-11 px-2 text-xs text-ink/65 underline-offset-4 hover:text-ink hover:underline focus-visible:outline-2 focus-visible:outline-focus-ring"
                        >
                          停止生成
                        </button>
                      </div>
                      {streamingDraft ? (
                        <QuestionMarkdown
                          content={normalizeAiMarkdown(streamingDraft, { streaming: true })}
                          className="ask-ai-markdown text-sm leading-7 text-ink"
                        />
                      ) : (
                        <p role="status" className="text-xs text-ink/60">
                          正在梳理本题思路…
                        </p>
                      )}
                    </div>
                  )}

                  {!isStreamingHere && (
                    <div
                      className="flex flex-wrap gap-1.5 border-t border-line pt-2.5"
                      role="group"
                      aria-label="继续快捷提问"
                    >
                      {quickPrompts
                        .filter(
                          (item) =>
                            !thread.messages.some(
                              (msg) => msg.role === "user" && msg.content === item.prompt
                            )
                        )
                        .slice(0, 3)
                        .map((item) => (
                          <button
                            key={item.id}
                            type="button"
                            disabled={retryCountdown > 0}
                            onClick={() => void sendPrompt(item.prompt, item.mode)}
                            className="min-h-11 rounded-full border border-ink/25 bg-paper px-3 py-1.5 text-xs text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-45"
                          >
                            {item.label}
                          </button>
                        ))}
                    </div>
                  )}
                </>
              )}

              {thread.error && (
                <div
                  role="alert"
                  data-testid="practice-ask-ai-error"
                  className="border border-accent bg-accent-soft px-3.5 py-2.5 text-xs leading-6 text-accent-text"
                >
                  <p>
                    {retryCountdown > 0
                      ? `提问太频繁了，请 ${retryCountdown} 秒后再试。`
                      : thread.error}
                  </p>
                  {thread.lastFailedPrompt && retryCountdown === 0 && (
                    <button
                      type="button"
                      onClick={() =>
                        void sendPrompt(
                          thread.lastFailedPrompt!.prompt,
                          thread.lastFailedPrompt!.mode
                        )
                      }
                      className="mt-1 inline-flex min-h-11 items-center border border-accent bg-paper-raised px-3 text-xs font-medium text-accent-text hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
                    >
                      重试提问
                    </button>
                  )}
                </div>
              )}
            </div>

            {/* Deep-chat / practice handoff bar to full Student Assistant */}
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line bg-paper px-4 py-2">
              <span className="text-xs text-ink/65">
                想系统追问或做同类巩固？
              </span>
              <a
                data-testid="practice-ask-ai-assistant-link"
                href={assistantHref}
                target="_blank"
                rel="noopener noreferrer"
                onClick={() =>
                  writeAssistantHandoff(context, latestAssistantReply)
                }
                className="inline-flex min-h-11 items-center border border-ink/30 bg-paper-raised px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent hover:text-accent-text focus-visible:outline-2 focus-visible:outline-focus-ring"
              >
                去 AI 助手继续深聊 / 刷题 ↗
              </a>
            </div>

            {/* Free-text composer */}
            <form
              onSubmit={(event) => {
                event.preventDefault();
                if (canSend) {
                  void sendPrompt(inputValue);
                }
              }}
              className="border-t border-line bg-paper-raised px-4 py-3"
            >
              <label htmlFor={inputId} className="sr-only">
                输入你对这道题的追问
              </label>
              <div className="flex items-end gap-2">
                <textarea
                  ref={inputRef}
                  id={inputId}
                  data-testid="practice-ask-ai-input"
                  rows={2}
                  maxLength={MAX_ASK_AI_INPUT_LENGTH}
                  value={inputValue}
                  onChange={(event) => setInputValue(event.target.value)}
                  onKeyDown={(event) => {
                    if (
                      event.key === "Enter" &&
                      !event.shiftKey &&
                      !event.nativeEvent.isComposing
                    ) {
                      event.preventDefault();
                      if (canSend) {
                        void sendPrompt(inputValue);
                      }
                    }
                  }}
                  placeholder={
                    retryCountdown > 0
                      ? `冷却中，${retryCountdown} 秒后可继续提问`
                      : "继续追问（如：这一步公式怎么来的？）"
                  }
                  className="min-h-11 max-h-28 flex-1 resize-none border border-ink/30 bg-paper px-3 py-2 text-sm leading-5 text-ink placeholder:text-ink/60 focus-visible:outline-2 focus-visible:outline-focus-ring"
                />
                <button
                  type="submit"
                  data-testid="practice-ask-ai-send"
                  disabled={!canSend}
                  className={cn(
                    "inline-flex min-h-11 shrink-0 items-center justify-center border px-4 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring",
                    canSend
                      ? "border-ink bg-ink text-paper hover:border-accent hover:bg-accent hover:text-ink"
                      : "cursor-not-allowed border-line bg-paper text-ink/40"
                  )}
                >
                  {isStreamingHere ? "回答中" : "发送"}
                </button>
              </div>
            </form>
          </section>
        </>
      )}
    </div>
  );
}
