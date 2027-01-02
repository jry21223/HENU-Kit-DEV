"use client";

import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type CSSProperties,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
} from "react";
import QuestionMarkdown from "@/components/practice/question-markdown";
import { formatPortalError, PortalHttpError } from "@/lib/api/client";
import { cn } from "@/lib/cn";
import { compactStemPreview, normalizeAiMarkdown } from "@/lib/practice/ask-ai-markdown";
import {
  ASK_AI_KEYBOARD_LARGE_STEP_PX,
  ASK_AI_KEYBOARD_STEP_PX,
  ASK_AI_MOBILE_DEFAULT_MAX_PX,
  ASK_AI_MOBILE_DEFAULT_RATIO,
  ASK_AI_SIZE_STORAGE_KEY,
  ASK_AI_SIZE_STORAGE_VERSION,
  clampDesktopSize,
  computeDesktopResizeDelta,
  computeMobileResizeRatio,
  getDefaultDesktopSize,
  getDesktopBounds,
  getMobileBounds,
  isDesktopSizeExpanded,
  parseAskAiSizePreference,
  readAskAiSizePreference,
  resolveMobileHeightPx,
  toggleDesktopSize,
  writeAskAiSizePreference,
  type AskAiDesktopSize,
  type AskAiResizeDirection,
  type AskAiStoredSizePreference,
  type AskAiViewportSize,
} from "@/lib/practice/ask-ai-size";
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

const DEFAULT_VIEWPORT: AskAiViewportSize = { width: 1440, height: 900 };
const DEFAULT_SIZE_PREFERENCE: AskAiStoredSizePreference = {
  version: ASK_AI_SIZE_STORAGE_VERSION,
};

const sizeStoreListeners = new Set<() => void>();
let cachedRawSizePref: string | null | undefined;
let cachedParsedSizePref: AskAiStoredSizePreference = DEFAULT_SIZE_PREFERENCE;
let cachedViewport: AskAiViewportSize = DEFAULT_VIEWPORT;

function readSizePreferenceSnapshot(): AskAiStoredSizePreference {
  if (typeof window === "undefined") return DEFAULT_SIZE_PREFERENCE;
  try {
    const raw = window.localStorage.getItem(ASK_AI_SIZE_STORAGE_KEY);
    if (raw !== cachedRawSizePref) {
      cachedRawSizePref = raw;
      cachedParsedSizePref = parseAskAiSizePreference(raw);
    }
    return cachedParsedSizePref;
  } catch {
    return cachedParsedSizePref;
  }
}

function subscribeSizePreference(listener: () => void): () => void {
  sizeStoreListeners.add(listener);
  const onStorage = (event: StorageEvent) => {
    if (event.key === null || event.key === ASK_AI_SIZE_STORAGE_KEY) {
      cachedRawSizePref = undefined;
      listener();
    }
  };
  if (typeof window !== "undefined") {
    window.addEventListener("storage", onStorage);
  }
  return () => {
    sizeStoreListeners.delete(listener);
    if (typeof window !== "undefined") {
      window.removeEventListener("storage", onStorage);
    }
  };
}

function commitSizePreference(next: AskAiStoredSizePreference): void {
  cachedParsedSizePref = next;
  const serialized = JSON.stringify(next);
  if (writeAskAiSizePreference(next)) {
    cachedRawSizePref = serialized;
  } else {
    cachedRawSizePref = undefined;
  }
  for (const listener of sizeStoreListeners) {
    listener();
  }
}

function readViewportSnapshot(): AskAiViewportSize {
  if (typeof window === "undefined") return DEFAULT_VIEWPORT;
  const width = window.innerWidth;
  const height = window.innerHeight;
  if (cachedViewport.width !== width || cachedViewport.height !== height) {
    cachedViewport = { width, height };
  }
  return cachedViewport;
}

function subscribeViewport(listener: () => void): () => void {
  if (typeof window === "undefined") return () => {};
  const onResize = () => listener();
  window.addEventListener("resize", onResize);
  return () => window.removeEventListener("resize", onResize);
}

function compactContextStatus(context: PracticeAskAiQuestionContext): string {
  if (!context.submitted) return "未提交";
  if (context.correct === false) return "已提交 · 答错";
  if (context.correct === true) return "已提交 · 答对";
  return "已含解析";
}

function fullContextStatus(context: PracticeAskAiQuestionContext): string {
  if (!context.submitted) return "未提交 · 启发引导";
  if (context.correct === false) return "已提交 · 错题精讲";
  if (context.correct === true) return "已提交 · 巩固拓展";
  return "已含答案与解析";
}

function cursorForDirection(direction: AskAiResizeDirection): string {
  switch (direction) {
    case "left":
      return "ew-resize";
    case "top":
    case "mobile-top":
      return "ns-resize";
    case "top-left":
      return "nwse-resize";
  }
}

interface ActiveDragState {
  direction: AskAiResizeDirection;
  pointerId: number;
  startX: number;
  startY: number;
  startDesktopSize: AskAiDesktopSize;
  startMobileHeightPx: number;
  moved: boolean;
  prevUserSelect: string;
  prevCursor: string;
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
  const contextDetailId = useId();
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
  const [contextExpanded, setContextExpanded] = useState(false);

  const viewport = useSyncExternalStore(
    subscribeViewport,
    readViewportSnapshot,
    () => DEFAULT_VIEWPORT
  );
  const storedPreference = useSyncExternalStore(
    subscribeSizePreference,
    readSizePreferenceSnapshot,
    () => DEFAULT_SIZE_PREFERENCE
  );

  const [dragDesktopSize, setDragDesktopSize] = useState<AskAiDesktopSize | null>(null);
  const [dragMobileHeightPx, setDragMobileHeightPx] = useState<number | null>(null);
  const [activeDirection, setActiveDirection] = useState<AskAiResizeDirection | null>(null);

  const abortRef = useRef<AbortController | null>(null);
  const scrollContainerRef = useRef<HTMLDivElement | null>(null);
  const fabButtonRef = useRef<HTMLButtonElement | null>(null);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);
  const panelRef = useRef<HTMLElement | null>(null);
  const dragRef = useRef<ActiveDragState | null>(null);

  if (trackedQuestionKey !== questionKey) {
    setTrackedQuestionKey(questionKey);
    setInputValue("");
    setStreamingKey(null);
    setStreamingDraft("");
    setSwitchNotice(isOpen ? `已切换至 ${questionLabel}，上下文已同步` : null);
  }

  const desktopBounds = useMemo(() => getDesktopBounds(viewport), [viewport]);
  // 答题页为手势安全区留出阅读空间，错题本的外部入口沿用原尺寸。
  const defaultMobileRatio = showFab ? 0.9 : ASK_AI_MOBILE_DEFAULT_RATIO;
  const mobileBounds = useMemo(
    () => getMobileBounds(viewport.height, 0, defaultMobileRatio),
    [viewport.height, defaultMobileRatio]
  );

  const effectiveDesktopSize = useMemo(() => {
    const raw =
      dragDesktopSize ??
      storedPreference.desktop ??
      getDefaultDesktopSize(viewport);
    return clampDesktopSize(raw, viewport);
  }, [dragDesktopSize, storedPreference.desktop, viewport]);

  const effectiveMobileHeightPx = useMemo(() => {
    if (dragMobileHeightPx !== null) return dragMobileHeightPx;
    if (storedPreference.mobileHeightRatio !== undefined) {
      return resolveMobileHeightPx(storedPreference.mobileHeightRatio, viewport.height);
    }
    return null;
  }, [dragMobileHeightPx, storedPreference.mobileHeightRatio, viewport.height]);

  const isExpanded = isDesktopSizeExpanded(effectiveDesktopSize, viewport);

  const panelStyle = useMemo<CSSProperties>(
    () =>
      ({
        "--ask-ai-w": `${effectiveDesktopSize.width}px`,
        "--ask-ai-h": `${effectiveDesktopSize.height}px`,
        "--ask-ai-mh":
          effectiveMobileHeightPx !== null
            ? `${effectiveMobileHeightPx}px`
            : `min(${ASK_AI_MOBILE_DEFAULT_MAX_PX}px, ${defaultMobileRatio * 100}dvh)`,
      }) as CSSProperties,
    [effectiveDesktopSize.height, effectiveDesktopSize.width, effectiveMobileHeightPx, defaultMobileRatio]
  );

  const restoreBodyDragStyles = useCallback(() => {
    const active = dragRef.current;
    if (!active) return;
    document.body.style.userSelect = active.prevUserSelect;
    document.body.style.cursor = active.prevCursor;
    dragRef.current = null;
  }, []);

  useEffect(() => {
    return () => {
      restoreBodyDragStyles();
    };
  }, [restoreBodyDragStyles]);

  const persistDesktopSize = useCallback(
    (nextSize: AskAiDesktopSize) => {
      const clamped = clampDesktopSize(nextSize, viewport);
      const latest = readAskAiSizePreference();
      commitSizePreference({
        ...latest,
        version: ASK_AI_SIZE_STORAGE_VERSION,
        desktop: clamped,
      });
    },
    [viewport]
  );

  const resetDesktopSize = useCallback(() => {
    const latest = readAskAiSizePreference();
    commitSizePreference({
      version: ASK_AI_SIZE_STORAGE_VERSION,
      ...(latest.mobileHeightRatio !== undefined
        ? { mobileHeightRatio: latest.mobileHeightRatio }
        : {}),
    });
  }, []);

  const persistMobileRatio = useCallback((ratio: number) => {
    const latest = readAskAiSizePreference();
    commitSizePreference({
      ...latest,
      version: ASK_AI_SIZE_STORAGE_VERSION,
      mobileHeightRatio: ratio,
    });
  }, []);

  const resetMobileHeight = useCallback(() => {
    const latest = readAskAiSizePreference();
    commitSizePreference({
      version: ASK_AI_SIZE_STORAGE_VERSION,
      ...(latest.desktop ? { desktop: latest.desktop } : {}),
    });
  }, []);

  const handleToggleExpand = useCallback(() => {
    const next = toggleDesktopSize(effectiveDesktopSize, viewport);
    const defaultSize = getDefaultDesktopSize(viewport);
    if (next.width === defaultSize.width && next.height === defaultSize.height) {
      resetDesktopSize();
    } else {
      persistDesktopSize(next);
    }
  }, [effectiveDesktopSize, persistDesktopSize, resetDesktopSize, viewport]);

  const handleResizePointerDown = useCallback(
    (direction: AskAiResizeDirection) =>
      (event: ReactPointerEvent<HTMLElement>) => {
        if (event.button !== 0 && event.pointerType === "mouse") return;
        event.stopPropagation();
        event.preventDefault();

        const rect = panelRef.current?.getBoundingClientRect();
        const startDesktopSize = rect
          ? clampDesktopSize({ width: rect.width, height: rect.height }, viewport)
          : effectiveDesktopSize;
        const startMobileHeightPx = rect
          ? Math.round(rect.height)
          : (effectiveMobileHeightPx ?? mobileBounds.defaultHeight);

        restoreBodyDragStyles();
        const prevUserSelect = document.body.style.userSelect;
        const prevCursor = document.body.style.cursor;
        document.body.style.userSelect = "none";
        document.body.style.cursor = cursorForDirection(direction);

        dragRef.current = {
          direction,
          pointerId: event.pointerId,
          startX: event.clientX,
          startY: event.clientY,
          startDesktopSize,
          startMobileHeightPx,
          moved: false,
          prevUserSelect,
          prevCursor,
        };
        setActiveDirection(direction);

        try {
          event.currentTarget.setPointerCapture(event.pointerId);
        } catch {
          // Synthetic pointer events in some environments may omit active pointer ids.
        }
      },
    [
      effectiveDesktopSize,
      effectiveMobileHeightPx,
      mobileBounds.defaultHeight,
      restoreBodyDragStyles,
      viewport,
    ]
  );

  const handleResizePointerMove = useCallback(
    (event: ReactPointerEvent<HTMLElement>) => {
      const drag = dragRef.current;
      if (!drag || drag.pointerId !== event.pointerId) return;
      event.stopPropagation();

      const deltaX = event.clientX - drag.startX;
      const deltaY = event.clientY - drag.startY;
      if (Math.abs(deltaX) > 2 || Math.abs(deltaY) > 2) {
        drag.moved = true;
      }

      if (drag.direction === "mobile-top") {
        const next = computeMobileResizeRatio({
          startHeightPx: drag.startMobileHeightPx,
          deltaY,
          viewportHeight: viewport.height,
        });
        setDragMobileHeightPx(next.heightPx);
      } else {
        const next = computeDesktopResizeDelta({
          direction: drag.direction,
          startSize: drag.startDesktopSize,
          deltaX,
          deltaY,
          viewport,
        });
        setDragDesktopSize(next);
      }
    },
    [viewport]
  );

  const finishResizeDrag = useCallback(
    (event: ReactPointerEvent<HTMLElement>, commit: boolean) => {
      const drag = dragRef.current;
      if (!drag || drag.pointerId !== event.pointerId) return;
      event.stopPropagation();

      const deltaX = event.clientX - drag.startX;
      const deltaY = event.clientY - drag.startY;
      const shouldCommit = commit && drag.moved;
      const { direction, startDesktopSize, startMobileHeightPx } = drag;

      try {
        if (event.currentTarget.hasPointerCapture(event.pointerId)) {
          event.currentTarget.releasePointerCapture(event.pointerId);
        }
      } catch {
        // Ignore if capture was already released.
      }

      restoreBodyDragStyles();
      setActiveDirection(null);
      setDragDesktopSize(null);
      setDragMobileHeightPx(null);

      if (!shouldCommit) return;

      if (direction === "mobile-top") {
        const next = computeMobileResizeRatio({
          startHeightPx: startMobileHeightPx,
          deltaY,
          viewportHeight: viewport.height,
        });
        persistMobileRatio(next.ratio);
      } else {
        const next = computeDesktopResizeDelta({
          direction,
          startSize: startDesktopSize,
          deltaX,
          deltaY,
          viewport,
        });
        persistDesktopSize(next);
      }
    },
    [persistDesktopSize, persistMobileRatio, restoreBodyDragStyles, viewport]
  );

  const handleResizeKeyDown = useCallback(
    (direction: AskAiResizeDirection) =>
      (event: ReactKeyboardEvent<HTMLElement>) => {
        const step = event.shiftKey
          ? ASK_AI_KEYBOARD_LARGE_STEP_PX
          : ASK_AI_KEYBOARD_STEP_PX;

        if (direction === "mobile-top") {
          const currentPx = effectiveMobileHeightPx ?? mobileBounds.defaultHeight;
          if (event.key === "ArrowUp") {
            event.preventDefault();
            const next = computeMobileResizeRatio({
              startHeightPx: currentPx,
              deltaY: -step,
              viewportHeight: viewport.height,
            });
            persistMobileRatio(next.ratio);
          } else if (event.key === "ArrowDown") {
            event.preventDefault();
            const next = computeMobileResizeRatio({
              startHeightPx: currentPx,
              deltaY: step,
              viewportHeight: viewport.height,
            });
            persistMobileRatio(next.ratio);
          } else if (event.key === "Home") {
            event.preventDefault();
            persistMobileRatio(mobileBounds.maxHeight / viewport.height);
          } else if (event.key === "End") {
            event.preventDefault();
            resetMobileHeight();
          }
          return;
        }

        let deltaX = 0;
        let deltaY = 0;
        if ((direction === "left" || direction === "top-left") && event.key === "ArrowLeft") {
          deltaX = -step;
        } else if ((direction === "left" || direction === "top-left") && event.key === "ArrowRight") {
          deltaX = step;
        } else if ((direction === "top" || direction === "top-left") && event.key === "ArrowUp") {
          deltaY = -step;
        } else if ((direction === "top" || direction === "top-left") && event.key === "ArrowDown") {
          deltaY = step;
        } else if (event.key === "Home") {
          event.preventDefault();
          handleToggleExpand();
          return;
        } else if (event.key === "End") {
          event.preventDefault();
          resetDesktopSize();
          return;
        } else {
          return;
        }

        event.preventDefault();
        persistDesktopSize(
          computeDesktopResizeDelta({
            direction,
            startSize: effectiveDesktopSize,
            deltaX,
            deltaY,
            viewport,
          })
        );
      },
    [
      effectiveDesktopSize,
      effectiveMobileHeightPx,
      handleToggleExpand,
      mobileBounds.defaultHeight,
      mobileBounds.maxHeight,
      persistDesktopSize,
      persistMobileRatio,
      resetDesktopSize,
      resetMobileHeight,
      viewport,
    ]
  );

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

  const handleClose = useCallback(() => {
    setOpen(false);
    window.requestAnimationFrame(() => fabButtonRef.current?.focus());
  }, [setOpen]);

  useEffect(() => {
    if (!isOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        handleClose();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isOpen, handleClose]);

  useEffect(() => {
    const el = scrollContainerRef.current;
    if (!el || !isOpen) return;
    el.scrollTop = el.scrollHeight;
  }, [isOpen, thread.messages.length, streamingDraft, thread.error]);

  const syncTextareaHeight = (el: HTMLTextAreaElement | null) => {
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 112)}px`;
  };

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
      if (inputRef.current) {
        inputRef.current.style.height = "";
      }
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
      {showFab && (
        <button
          ref={fabButtonRef}
          type="button"
          data-testid="practice-ask-ai-fab"
          onClick={handleOpen}
          aria-label={`打开问 AI 刷题助教（当前 ${questionLabel}）`}
          aria-expanded={isOpen}
          className={cn(
            "relative inline-flex h-11 items-center justify-center gap-1.5 rounded-full border border-ink bg-ink px-3.5 whitespace-nowrap text-paper shadow-[0_6px_20px_rgba(22,21,19,0.2)] transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
            isOpen && "invisible"
          )}
        >
          <span
            aria-hidden="true"
            className="absolute -top-0.5 -right-0.5 size-2.5 rounded-full bg-accent ring-2 ring-paper"
          />
          <svg
            aria-hidden="true"
            viewBox="0 0 20 20"
            fill="none"
            className="size-3.5 shrink-0"
          >
            <path
              d="M10 2.5L11.8 7.5L16.8 9.3L11.8 11.1L10 16.1L8.2 11.1L3.2 9.3L8.2 7.5L10 2.5Z"
              stroke="currentColor"
              strokeWidth="1.5"
              strokeLinejoin="round"
            />
          </svg>
          <span className="text-xs leading-none font-medium">问 AI</span>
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
            ref={panelRef}
            role="dialog"
            aria-label="AI 刷题助教"
            data-testid="practice-ask-ai-panel"
            data-resizing={activeDirection ?? undefined}
            style={panelStyle}
            className="fixed inset-x-0 bottom-0 z-50 flex h-[var(--ask-ai-mh)] max-h-[calc(100dvh-env(safe-area-inset-top,0px)-0.75rem)] flex-col border-t border-ink bg-paper-raised text-ink shadow-[0_12px_36px_rgba(22,21,19,0.18)] md:inset-x-auto md:right-6 md:bottom-6 md:h-[var(--ask-ai-h)] md:max-h-[calc(100dvh-5.5rem)] md:w-[var(--ask-ai-w)] md:max-w-[calc(100vw-3rem)] md:rounded-[4px] md:border"
          >
            {/* Desktop resize handles (left edge, top edge, top-left corner) */}
            <div
              role="separator"
              aria-orientation="vertical"
              aria-label="调整助教面板宽度（双击恢复默认）"
              aria-valuemin={desktopBounds.minWidth}
              aria-valuemax={desktopBounds.maxWidth}
              aria-valuenow={effectiveDesktopSize.width}
              tabIndex={0}
              data-testid="practice-ask-ai-resize-left"
              onPointerDown={handleResizePointerDown("left")}
              onPointerMove={handleResizePointerMove}
              onPointerUp={(event) => finishResizeDrag(event, true)}
              onPointerCancel={(event) => finishResizeDrag(event, false)}
              onDoubleClick={resetDesktopSize}
              onKeyDown={handleResizeKeyDown("left")}
              className="group absolute top-4 bottom-4 -left-1.5 z-10 hidden w-3 cursor-ew-resize touch-none items-center justify-center select-none focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-focus-ring md:flex"
            >
              <span
                aria-hidden="true"
                className={cn(
                  "h-8 w-[2px] rounded-full transition-colors",
                  activeDirection === "left"
                    ? "bg-accent"
                    : "bg-ink/20 group-hover:bg-accent"
                )}
              />
            </div>

            <div
              role="separator"
              aria-orientation="horizontal"
              aria-label="调整助教面板高度（双击恢复默认）"
              aria-valuemin={desktopBounds.minHeight}
              aria-valuemax={desktopBounds.maxHeight}
              aria-valuenow={effectiveDesktopSize.height}
              tabIndex={0}
              data-testid="practice-ask-ai-resize-top"
              onPointerDown={handleResizePointerDown("top")}
              onPointerMove={handleResizePointerMove}
              onPointerUp={(event) => finishResizeDrag(event, true)}
              onPointerCancel={(event) => finishResizeDrag(event, false)}
              onDoubleClick={resetDesktopSize}
              onKeyDown={handleResizeKeyDown("top")}
              className="group absolute right-4 -top-1.5 left-4 z-10 hidden h-3 cursor-ns-resize touch-none items-center justify-center select-none focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-focus-ring md:flex"
            >
              <span
                aria-hidden="true"
                className={cn(
                  "h-[2px] w-8 rounded-full transition-colors",
                  activeDirection === "top"
                    ? "bg-accent"
                    : "bg-ink/20 group-hover:bg-accent"
                )}
              />
            </div>

            <div
              role="button"
              tabIndex={0}
              aria-label="同时调整助教面板宽高（双击恢复默认，方向键微调）"
              data-testid="practice-ask-ai-resize-corner"
              onPointerDown={handleResizePointerDown("top-left")}
              onPointerMove={handleResizePointerMove}
              onPointerUp={(event) => finishResizeDrag(event, true)}
              onPointerCancel={(event) => finishResizeDrag(event, false)}
              onDoubleClick={resetDesktopSize}
              onKeyDown={(event) => {
                if (event.key === "Enter" || event.key === " ") {
                  event.preventDefault();
                  handleToggleExpand();
                  return;
                }
                handleResizeKeyDown("top-left")(event);
              }}
              className="group absolute -top-1.5 -left-1.5 z-20 hidden size-5 cursor-nwse-resize touch-none items-start justify-start p-0.5 select-none focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-focus-ring md:flex"
            >
              <span
                aria-hidden="true"
                className={cn(
                  "block size-2.5 rounded-tl-[2px] border-t-2 border-l-2 transition-colors",
                  activeDirection === "top-left"
                    ? "border-accent"
                    : "border-ink/40 group-hover:border-accent"
                )}
              />
            </div>

            {/* Mobile bottom-drawer drag handle */}
            <div
              role="separator"
              aria-orientation="horizontal"
              aria-label="上下拖拽调整助教抽屉高度（双击恢复默认）"
              aria-valuemin={mobileBounds.minHeight}
              aria-valuemax={mobileBounds.maxHeight}
              aria-valuenow={effectiveMobileHeightPx ?? mobileBounds.defaultHeight}
              tabIndex={0}
              data-testid="practice-ask-ai-mobile-resize"
              onPointerDown={handleResizePointerDown("mobile-top")}
              onPointerMove={handleResizePointerMove}
              onPointerUp={(event) => finishResizeDrag(event, true)}
              onPointerCancel={(event) => finishResizeDrag(event, false)}
              onDoubleClick={resetMobileHeight}
              onKeyDown={handleResizeKeyDown("mobile-top")}
              className="group flex h-6 w-full shrink-0 cursor-ns-resize touch-none items-center justify-center bg-paper select-none focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring md:hidden"
            >
              <span
                aria-hidden="true"
                className={cn(
                  "h-[3px] w-10 rounded-full transition-colors",
                  activeDirection === "mobile-top"
                    ? "bg-accent"
                    : "bg-ink/25 group-hover:bg-accent"
                )}
              />
            </div>

            {/* Header */}
            <header className="flex shrink-0 items-center justify-between gap-1.5 border-b border-line bg-paper px-3 py-0.5 md:rounded-t-[4px] md:px-3.5 md:py-1.5">
              <div className="flex min-w-0 items-center gap-1.5">
                <span className="font-mono text-xs font-bold tracking-[0.16em] text-accent-text">
                  AI
                </span>
                <h2 className="font-display text-sm font-bold whitespace-nowrap text-ink">
                  刷题助教
                </h2>
                <span className="border border-ink/25 bg-paper-raised px-1.5 py-0.5 font-mono text-xs whitespace-nowrap text-ink/70">
                  {questionLabel}
                </span>
              </div>
              <div className="flex shrink-0 items-center gap-0.5">
                <a
                  data-testid="practice-ask-ai-assistant-link"
                  href={assistantHref}
                  target="_blank"
                  rel="noopener noreferrer"
                  title="去 AI 助手继续深聊 / 做同类巩固"
                  aria-label="去 AI 助手继续深聊或做同类巩固"
                  onClick={() =>
                    writeAssistantHandoff(context, latestAssistantReply)
                  }
                  className="inline-flex min-h-11 items-center gap-1 border border-transparent px-2 font-mono text-xs whitespace-nowrap text-ink/65 transition-colors hover:border-ink/25 hover:text-accent-text focus-visible:outline-2 focus-visible:outline-focus-ring md:min-h-9"
                >
                  <span>深聊</span>
                  <svg
                    aria-hidden="true"
                    viewBox="0 0 12 12"
                    fill="none"
                    className="size-3 shrink-0"
                  >
                    <path
                      d="M4.5 2.5H9.5V7.5M9.5 2.5L3 9"
                      stroke="currentColor"
                      strokeWidth="1.25"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    />
                  </svg>
                </a>
                {thread.messages.length > 0 && (
                  <button
                    type="button"
                    data-testid="practice-ask-ai-clear"
                    onClick={clearCurrentThread}
                    className="inline-flex min-h-11 items-center border border-transparent px-2 font-mono text-xs whitespace-nowrap text-ink/65 transition-colors hover:border-ink/25 hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring md:min-h-9"
                  >
                    清空
                  </button>
                )}
                <button
                  type="button"
                  data-testid="practice-ask-ai-resize-toggle"
                  onClick={handleToggleExpand}
                  aria-label={isExpanded ? "还原默认尺寸" : "展开阅读尺寸"}
                  title={isExpanded ? "还原默认尺寸" : "展开阅读尺寸"}
                  aria-pressed={isExpanded}
                  className="hidden min-h-9 min-w-9 items-center justify-center border border-transparent text-ink/65 transition-colors hover:border-ink/25 hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring md:inline-flex"
                >
                  {isExpanded ? (
                    <svg
                      aria-hidden="true"
                      viewBox="0 0 16 16"
                      fill="none"
                      className="size-3.5"
                    >
                      <path
                        d="M6.5 2.5V6.5H2.5M9.5 13.5V9.5H13.5M6.5 6.5L2.5 2.5M9.5 9.5L13.5 13.5"
                        stroke="currentColor"
                        strokeWidth="1.3"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                      />
                    </svg>
                  ) : (
                    <svg
                      aria-hidden="true"
                      viewBox="0 0 16 16"
                      fill="none"
                      className="size-3.5"
                    >
                      <path
                        d="M2.5 6.5V2.5H6.5M13.5 9.5V13.5H9.5M2.5 2.5L6.5 6.5M13.5 13.5L9.5 9.5"
                        stroke="currentColor"
                        strokeWidth="1.3"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                      />
                    </svg>
                  )}
                </button>
                <button
                  type="button"
                  data-testid="practice-ask-ai-close"
                  onClick={handleClose}
                  aria-label="收起 AI 助教"
                  className="inline-flex min-h-11 items-center border border-ink/30 bg-paper-raised px-2.5 font-mono text-xs whitespace-nowrap text-ink transition-colors hover:border-ink hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-focus-ring md:min-h-9"
                >
                  收起
                </button>
              </div>
            </header>

            {/* Collapsible single-line context bar */}
            <div
              data-testid="practice-ask-ai-context"
              className="shrink-0 border-b border-line bg-paper"
            >
              <button
                type="button"
                data-testid="practice-ask-ai-context-toggle"
                aria-expanded={contextExpanded}
                aria-controls={contextDetailId}
                onClick={() => setContextExpanded((prev) => !prev)}
                className="flex min-h-11 w-full items-center justify-between gap-2 px-3.5 py-1 text-left text-xs text-ink/70 transition-colors hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring md:min-h-9"
              >
                {switchNotice ? (
                  <span
                    role="status"
                    data-testid="practice-ask-ai-switch-notice"
                    className="min-w-0 truncate text-accent-text"
                  >
                    {switchNotice}
                  </span>
                ) : (
                  <span className="min-w-0 truncate">
                    已带入 {questionLabel} · {compactContextStatus(context)}
                  </span>
                )}
                <span className="inline-flex shrink-0 items-center gap-1 font-mono text-xs text-ink/60">
                  <span>{contextExpanded ? "收起" : "摘要"}</span>
                  <svg
                    aria-hidden="true"
                    viewBox="0 0 12 12"
                    fill="none"
                    className={cn(
                      "size-3 transition-transform",
                      contextExpanded && "rotate-180"
                    )}
                  >
                    <path
                      d="M3 4.5L6 7.5L9 4.5"
                      stroke="currentColor"
                      strokeWidth="1.25"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    />
                  </svg>
                </span>
              </button>

              {contextExpanded && (
                <div
                  id={contextDetailId}
                  data-testid="practice-ask-ai-context-detail"
                  className="space-y-1 border-t border-line bg-paper-raised/60 px-3.5 py-2 text-xs text-ink/70"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="font-medium text-ink">
                      {context.bank_name ? `${context.bank_name} · ` : ""}
                      {questionTypeDisplay(context.question_type)}
                    </span>
                    <span className="text-xs text-accent-text">
                      {fullContextStatus(context)}
                    </span>
                  </div>
                  <p className="line-clamp-2 leading-5 text-ink/65">
                    {compactStemPreview(context.stem)}
                  </p>
                  {context.submitted && (context.user_answer || context.expected_answer) && (
                    <p
                      data-testid="practice-ask-ai-answer-summary"
                      className="truncate font-mono text-xs text-ink/70"
                    >
                      {context.user_answer ? `你的作答：${context.user_answer}` : ""}
                      {context.user_answer && context.expected_answer ? " · " : ""}
                      {context.expected_answer ? `参考答案：${context.expected_answer}` : ""}
                    </p>
                  )}
                </div>
              )}
            </div>

            {/* Conversation area */}
            <div
              ref={scrollContainerRef}
              className="min-h-0 flex-1 space-y-4 overflow-y-auto px-4 py-3.5"
            >
              {thread.messages.length === 0 && !isStreamingHere ? (
                <div className="space-y-3">
                  <p className="text-xs leading-6 text-ink/65">
                    {context.submitted
                      ? "已带入题干、作答与解析，点一个快捷问题："
                      : "已带入题干与选项，未提交前只给思路提示："}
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
                          ? "ml-8 min-w-0 border border-ink/20 bg-paper px-3 py-2 text-sm leading-6 text-ink"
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

            {/* Compact single-row composer */}
            <form
              onSubmit={(event) => {
                event.preventDefault();
                if (canSend) {
                  void sendPrompt(inputValue);
                }
              }}
              className={cn(
                "shrink-0 border-t border-line bg-paper-raised px-3.5 pt-2 md:rounded-b-[4px] md:px-4 md:py-2.5",
                showFab
                  ? "pb-[max(0.5rem,env(safe-area-inset-bottom,0px))]"
                  : "pb-[calc(0.5rem+env(safe-area-inset-bottom,0px))]"
              )}
            >
              <label htmlFor={inputId} className="sr-only">
                输入你对这道题的追问
              </label>
              <div className="flex items-end gap-2">
                <textarea
                  ref={inputRef}
                  id={inputId}
                  data-testid="practice-ask-ai-input"
                  rows={1}
                  maxLength={MAX_ASK_AI_INPUT_LENGTH}
                  value={inputValue}
                  onChange={(event) => {
                    setInputValue(event.target.value);
                    syncTextareaHeight(event.target);
                  }}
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
                      ? `冷却中，${retryCountdown}s 后再试`
                      : "继续追问…"
                  }
                  className="min-h-11 max-h-28 flex-1 resize-none border border-ink/30 bg-paper px-3 py-2.5 text-sm leading-5 text-ink placeholder:text-ink/60 focus-visible:outline-2 focus-visible:outline-focus-ring"
                />
                <button
                  type="submit"
                  data-testid="practice-ask-ai-send"
                  disabled={!canSend}
                  className={cn(
                    "inline-flex min-h-11 shrink-0 items-center justify-center border px-3.5 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring",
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
