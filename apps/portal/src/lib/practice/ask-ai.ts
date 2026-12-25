import { PortalApiError, PortalHttpError, PortalNetworkError } from "@/lib/api/client";
import { gatewayUrlRaw } from "@/lib/api/env";
import type { PortalPracticeQuestion } from "@/lib/api/types";
import { normalizeBlankDraft, resolveBlankCount } from "@/lib/practice/blank-answer";

export type PracticeAskAiMode = "hint" | "direct_answer" | "explain";

export interface PracticeAskAiQuestionContext {
  bank_id?: string;
  question_id?: string;
  bank_name?: string;
  chapter?: string;
  question_type: PortalPracticeQuestion["type"];
  stem: string;
  options?: string[];
  user_answer?: string;
  submitted: boolean;
  correct?: boolean | null;
  expected_answer?: string;
  analysis?: string;
}

export interface PracticeAskAiMessage {
  role: "user" | "assistant";
  content: string;
}

export interface PracticeAskAiQuickPrompt {
  id: string;
  label: string;
  prompt: string;
  mode: PracticeAskAiMode;
  accent?: boolean;
}

export interface PracticeAssistantHandoffPayload {
  version: 1;
  source: "practice";
  created_at: string;
  bank_id?: string;
  bank_name?: string;
  chapter?: string;
  question_id?: string;
  question_type: PortalPracticeQuestion["type"];
  stem: string;
  options?: string[];
  user_answer?: string;
  submitted: boolean;
  correct?: boolean | null;
  expected_answer?: string;
  analysis?: string;
  latest_reply?: string;
  prompt: string;
}

export const PRACTICE_ASSISTANT_HANDOFF_STORAGE_KEY = "henukit.practice.ask_ai_handoff.v1";
export const MAX_ASSISTANT_HANDOFF_URL_LENGTH = 1800;
export const MAX_ASK_AI_INPUT_LENGTH = 1000;
export const MAX_ASK_AI_HISTORY_MESSAGES = 12;

const OPTION_LETTERS = ["A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L"];
const DEFAULT_ASSISTANT_PATH = "/assistant/";

export function questionTypeDisplay(type: PortalPracticeQuestion["type"]): string {
  switch (type) {
    case "single":
      return "单选题";
    case "multi":
      return "多选题";
    case "judge":
      return "判断题";
    case "blank":
      return "填空题";
  }
}

export function formatUserAnswerForAi(
  question: Pick<PortalPracticeQuestion, "type" | "options" | "blank_count" | "content">,
  selected: unknown
): string {
  if (selected === undefined || selected === null) return "";
  if (question.type === "judge") {
    if (typeof selected === "boolean") return selected ? "正确" : "错误";
    return "";
  }
  if (question.type === "single") {
    if (typeof selected === "number" && Number.isInteger(selected)) {
      const label = OPTION_LETTERS[selected] ?? String(selected + 1);
      const option = question.options?.[selected]?.trim();
      return option ? `${label}. ${option}` : label;
    }
    return "";
  }
  if (question.type === "multi") {
    if (!Array.isArray(selected)) return "";
    const picks = selected
      .filter((item): item is number => typeof item === "number" && Number.isInteger(item))
      .sort((a, b) => a - b)
      .map((index) => {
        const label = OPTION_LETTERS[index] ?? String(index + 1);
        const option = question.options?.[index]?.trim();
        return option ? `${label}. ${option}` : label;
      });
    return picks.join("；");
  }
  if (question.type === "blank") {
    const count = resolveBlankCount(question);
    const slots = normalizeBlankDraft(selected, count);
    if (count === 1) {
      return slots[0]?.trim() ?? "";
    }
    const filled = slots
      .map((slot, index) => {
        const text = slot.trim();
        return text ? `第 ${index + 1} 空：${text}` : "";
      })
      .filter(Boolean);
    return filled.join("；");
  }
  return "";
}

export function quickPromptsForQuestion(
  context: Pick<PracticeAskAiQuestionContext, "question_type" | "submitted" | "correct">
): PracticeAskAiQuickPrompt[] {
  if (!context.submitted) {
    const prompts: PracticeAskAiQuickPrompt[] = [
      {
        id: "hint-approach",
        label: "梳理思路（不剧透）",
        prompt: "我还没提交这道题，请先帮我梳理核心考点和解题思路，不要直接透露答案。",
        mode: "hint",
      },
      {
        id: "hint-concept",
        label: "拆解本题考点",
        prompt: "这道题主要考查哪个知识点？做题时最容易踩什么坑？请先别剧透答案。",
        mode: "hint",
      },
    ];
    if (context.question_type !== "blank") {
      prompts.push({
        id: "hint-eliminate",
        label: "怎么排除干扰项",
        prompt: "请提示我如何分析各个选项、排除明显干扰项，暂时不要直接告诉我最终选项。",
        mode: "hint",
      });
    }
    prompts.push({
      id: "direct-answer",
      label: "直接讲答案与思路",
      prompt: "请直接为我讲解这道题的推理过程、最终结论和记忆要点。",
      mode: "direct_answer",
      accent: true,
    });
    return prompts;
  }

  if (context.correct === false) {
    return [
      {
        id: "explain-why-wrong",
        label: "为什么我选的错",
        prompt: "请重点对比我选的答案和参考答案，帮我讲清楚为什么我选的是错的。",
        mode: "explain",
        accent: true,
      },
      {
        id: "explain-simple",
        label: "通俗讲一遍",
        prompt: "请用通俗直白的话，一步步把这道题的考点和推导重新讲一遍。",
        mode: "explain",
      },
      {
        id: "explain-mnemonic",
        label: "考前速记口诀",
        prompt: "请帮我提炼这道题的考前速记口诀和同类题辨析要点。",
        mode: "explain",
      },
    ];
  }

  return [
    {
      id: "explain-simple",
      label: "通俗讲一遍",
      prompt: "请用通俗直白的话把这道题的核心原理和解题步骤串讲一遍。",
      mode: "explain",
    },
    {
      id: "explain-pitfalls",
      label: "易错点与变式",
      prompt: "这道题有哪些常见易错点？考试时可能会怎么出变式题？",
      mode: "explain",
    },
    {
      id: "explain-mnemonic",
      label: "考前速记口诀",
      prompt: "请帮我总结这道题的考前速记口诀和关键结论。",
      mode: "explain",
    },
  ];
}

export function resolveAssistantBaseUrl(rawOverride?: string): string {
  const candidate = (rawOverride ?? process.env.NEXT_PUBLIC_ASSISTANT_URL ?? "").trim();
  if (!candidate) return DEFAULT_ASSISTANT_PATH;
  if (/[\r\n\t\0]/.test(candidate)) return DEFAULT_ASSISTANT_PATH;
  if (candidate.startsWith("/") && !candidate.startsWith("//")) {
    return candidate;
  }
  try {
    const parsed = new URL(candidate);
    const isHttps = parsed.protocol === "https:";
    const isLocalHttp =
      parsed.protocol === "http:" &&
      (parsed.hostname === "localhost" || parsed.hostname === "127.0.0.1");
    if ((isHttps || isLocalHttp) && !parsed.username && !parsed.password) {
      return parsed.toString();
    }
  } catch {
    // Fall back safely to same-origin student assistant route.
  }
  return DEFAULT_ASSISTANT_PATH;
}

function truncateText(value: string, maxChars: number): string {
  const cleaned = value.replace(/\s+/g, " ").trim();
  if (cleaned.length <= maxChars) return cleaned;
  return `${cleaned.slice(0, Math.max(0, maxChars - 1))}…`;
}

function composeContinuationPrompt(
  context: PracticeAskAiQuestionContext,
  latestReply?: string,
  limits: { stem: number; option: number; reply: number } = { stem: 240, option: 56, reply: 120 }
): string {
  const lines: string[] = ["我在刷题时遇到这道题，想继续深聊并举一反三："];
  const metaParts: string[] = [];
  if (context.bank_name?.trim()) metaParts.push(`题库：${truncateText(context.bank_name, 40)}`);
  if (context.chapter?.trim()) metaParts.push(`章节：${truncateText(context.chapter, 40)}`);
  metaParts.push(`题型：${questionTypeDisplay(context.question_type)}`);
  lines.push(metaParts.join("｜"));
  lines.push(`题干：${truncateText(context.stem, limits.stem)}`);

  if (context.options && context.options.length > 0 && limits.option > 0) {
    const formattedOptions = context.options
      .slice(0, 6)
      .map((opt, idx) => `${OPTION_LETTERS[idx] ?? idx + 1}.${truncateText(opt, limits.option)}`)
      .join(" ");
    lines.push(`选项：${formattedOptions}`);
  }
  if (context.user_answer?.trim()) {
    lines.push(`我的作答：${truncateText(context.user_answer, 60)}`);
  }
  if (context.submitted && context.expected_answer?.trim()) {
    lines.push(`参考答案：${truncateText(context.expected_answer, 60)}`);
  }
  if (latestReply?.trim() && limits.reply > 0) {
    lines.push(`刚才的要点：${truncateText(latestReply, limits.reply)}`);
  }
  lines.push("请帮我深入讲透核心概念，并出 1～2 道同类巩固题带我练。");
  return lines.join("\n");
}

export function buildAssistantHandoffPayload(
  context: PracticeAskAiQuestionContext,
  latestReply?: string
): PracticeAssistantHandoffPayload {
  const submitted = Boolean(context.submitted);
  return {
    version: 1,
    source: "practice",
    created_at: new Date().toISOString(),
    ...(context.bank_id ? { bank_id: context.bank_id } : {}),
    ...(context.bank_name?.trim() ? { bank_name: context.bank_name.trim().slice(0, 120) } : {}),
    ...(context.chapter?.trim() ? { chapter: context.chapter.trim().slice(0, 160) } : {}),
    ...(context.question_id ? { question_id: context.question_id } : {}),
    question_type: context.question_type,
    stem: context.stem.trim().slice(0, 4000),
    ...(context.options && context.options.length > 0
      ? { options: context.options.slice(0, 12).map((item) => item.trim().slice(0, 500)) }
      : {}),
    ...(context.user_answer?.trim() ? { user_answer: context.user_answer.trim().slice(0, 500) } : {}),
    submitted,
    ...(submitted && context.correct !== undefined ? { correct: context.correct } : {}),
    ...(submitted && context.expected_answer?.trim()
      ? { expected_answer: context.expected_answer.trim().slice(0, 500) }
      : {}),
    ...(submitted && context.analysis?.trim()
      ? { analysis: context.analysis.trim().slice(0, 2000) }
      : {}),
    ...(latestReply?.trim() ? { latest_reply: latestReply.trim().slice(0, 2000) } : {}),
    prompt: composeContinuationPrompt(context, latestReply),
  };
}

/**
 * Builds a length-bounded, secret-free URL to open the full Student Assistant
 * with the current question context pre-filled. Works both for the default
 * same-origin `/assistant/` route and cross-subdomain deployments.
 */
export function buildAssistantHandoffUrl(
  context: PracticeAskAiQuestionContext,
  latestReply?: string,
  rawBaseOverride?: string
): string {
  const base = resolveAssistantBaseUrl(rawBaseOverride);
  const [withoutHash] = base.split("#");
  const [pathOnly, existingQuery = ""] = withoutHash.split("?");

  const buildWithPrompt = (promptText: string): string => {
    const params = new URLSearchParams(existingQuery);
    params.set("source", "practice");
    if (context.bank_name?.trim()) {
      params.set("bank", truncateText(context.bank_name, 48));
    }
    if (context.chapter?.trim()) {
      params.set("chapter", truncateText(context.chapter, 48));
    }
    if (context.question_id?.trim()) {
      params.set("question", context.question_id.trim().slice(0, 64));
    }
    params.set("submitted", context.submitted ? "1" : "0");
    params.set("prompt", promptText);
    return `${pathOnly}?${params.toString()}`;
  };

  // Chinese characters expand up to 9 bytes when percent-encoded; progressively
  // shrink prompt length so the final URL strictly stays within browser/proxy limits.
  const presets = [
    { stem: 140, option: 32, reply: 80 },
    { stem: 100, option: 22, reply: 48 },
    { stem: 72, option: 0, reply: 0 },
    { stem: 40, option: 0, reply: 0 },
  ];
  for (const preset of presets) {
    const candidate = buildWithPrompt(composeContinuationPrompt(context, latestReply, preset));
    if (candidate.length <= MAX_ASSISTANT_HANDOFF_URL_LENGTH) {
      return candidate;
    }
  }

  let fallbackPrompt = composeContinuationPrompt(context, undefined, { stem: 36, option: 0, reply: 0 });
  while (fallbackPrompt.length > 12) {
    const candidate = buildWithPrompt(fallbackPrompt);
    if (candidate.length <= MAX_ASSISTANT_HANDOFF_URL_LENGTH) {
      return candidate;
    }
    fallbackPrompt = `${fallbackPrompt.slice(0, Math.floor(fallbackPrompt.length * 0.75))}…`;
  }
  return buildWithPrompt("继续深聊当前刷题题目");
}

export function writeAssistantHandoff(
  context: PracticeAskAiQuestionContext,
  latestReply?: string
): void {
  if (typeof window === "undefined") return;
  try {
    const payload = buildAssistantHandoffPayload(context, latestReply);
    window.sessionStorage.setItem(PRACTICE_ASSISTANT_HANDOFF_STORAGE_KEY, JSON.stringify(payload));
  } catch {
    // Private browsing or disabled storage: URL parameters still carry the bounded context.
  }
}

export function parseRetryAfterSeconds(raw: string | undefined): number | null {
  if (!raw) return null;
  const parsed = Number.parseInt(raw.trim(), 10);
  if (!Number.isFinite(parsed) || parsed <= 0) return null;
  return Math.min(parsed, 3600);
}

export async function streamPracticeAskAi(params: {
  question: PracticeAskAiQuestionContext;
  mode: PracticeAskAiMode;
  messages: PracticeAskAiMessage[];
  signal?: AbortSignal;
  onMeta?: (meta: { mode?: string; request_id?: string }) => void;
  onDelta: (chunk: string) => void;
}): Promise<{ fullText: string; mode: string }> {
  const path = "/api/v1/practice/ask-ai";
  const url = `${gatewayUrlRaw()}${path}`;
  const submitted = Boolean(params.question.submitted);

  const wireQuestion = {
    ...(params.question.bank_name?.trim() ? { bank_name: params.question.bank_name.trim().slice(0, 120) } : {}),
    ...(params.question.chapter?.trim() ? { chapter: params.question.chapter.trim().slice(0, 160) } : {}),
    question_type: params.question.question_type,
    stem: params.question.stem.trim().slice(0, 4000),
    ...(params.question.options && params.question.options.length > 0
      ? { options: params.question.options.slice(0, 12).map((opt) => opt.trim().slice(0, 1000)) }
      : {}),
    ...(params.question.user_answer?.trim()
      ? { user_answer: params.question.user_answer.trim().slice(0, 1000) }
      : {}),
    submitted,
    ...(submitted && params.question.correct !== undefined && params.question.correct !== null
      ? { correct: params.question.correct }
      : {}),
    ...(submitted && params.question.expected_answer?.trim()
      ? { expected_answer: params.question.expected_answer.trim().slice(0, 1000) }
      : {}),
    ...(submitted && params.question.analysis?.trim()
      ? { analysis: params.question.analysis.trim().slice(0, 3000) }
      : {}),
  };

  const wireMessages = params.messages.slice(-MAX_ASK_AI_HISTORY_MESSAGES).map((item) => ({
    role: item.role,
    content: item.content.trim(),
  }));

  let res: Response;
  try {
    res = await fetch(url, {
      method: "POST",
      cache: "no-store",
      credentials: "include",
      signal: params.signal,
      headers: {
        "Content-Type": "application/json",
        Accept: "text/event-stream, application/json",
      },
      body: JSON.stringify({
        question: wireQuestion,
        mode: params.mode,
        messages: wireMessages,
        stream: true,
      }),
    });
  } catch (error) {
    if (error instanceof DOMException && error.name === "AbortError") {
      throw error;
    }
    throw new PortalNetworkError(path, error);
  }

  const requestId = res.headers.get("X-Request-Id")?.trim() || undefined;
  const retryAfter = res.headers.get("Retry-After")?.trim() || undefined;

  if (!res.ok) {
    let errorCode: string | undefined;
    let serverMessage: string | undefined;
    let message = res.statusText || `HTTP ${res.status}`;
    try {
      const body = (await res.json()) as { error?: string | { code?: string; message?: string }; message?: string; request_id?: string };
      if (typeof body.error === "string") {
        errorCode = body.error;
        message = body.error;
        serverMessage = body.message;
      } else if (body.error && typeof body.error === "object") {
        errorCode = body.error.code;
        message = body.error.message || message;
      }
      throw new PortalHttpError(
        path,
        res.status,
        message,
        body.request_id || requestId,
        errorCode,
        serverMessage,
        retryAfter
      );
    } catch (inner) {
      if (inner instanceof PortalHttpError) throw inner;
      throw new PortalHttpError(path, res.status, message, requestId, errorCode, serverMessage, retryAfter);
    }
  }

  const contentType = (res.headers.get("Content-Type") || "").toLowerCase();
  if (contentType.includes("application/json")) {
    const body = (await res.json()) as { data?: { reply?: string; mode?: string } };
    const reply = body.data?.reply?.trim() ?? "";
    if (!reply) {
      throw new PortalApiError("Empty AI reply", { code: "PORTAL_EMPTY_RESPONSE", path, requestId });
    }
    const resolvedMode = body.data?.mode ?? params.mode;
    params.onMeta?.({ mode: resolvedMode, request_id: requestId });
    params.onDelta(reply);
    return { fullText: reply, mode: resolvedMode };
  }

  if (!res.body) {
    throw new PortalApiError("Missing response stream", { code: "PORTAL_EMPTY_RESPONSE", path, requestId });
  }

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let fullText = "";
  let resolvedMode: string = params.mode;
  let currentEvent = "";

  const processLine = (rawLine: string) => {
    const line = rawLine.replace(/\r$/, "");
    if (line === "") {
      currentEvent = "";
      return;
    }
    if (line.startsWith("event:")) {
      currentEvent = line.slice(6).trim();
      return;
    }
    if (!line.startsWith("data:")) return;
    const rawData = line.slice(5).trim();
    if (!rawData || rawData === "[DONE]") return;
    let parsed: Record<string, unknown>;
    try {
      parsed = JSON.parse(rawData) as Record<string, unknown>;
    } catch {
      return;
    }
    if (currentEvent === "meta") {
      if (typeof parsed.mode === "string") resolvedMode = parsed.mode;
      params.onMeta?.({
        mode: typeof parsed.mode === "string" ? parsed.mode : undefined,
        request_id: typeof parsed.request_id === "string" ? parsed.request_id : requestId,
      });
      return;
    }
    if (currentEvent === "error") {
      throw new PortalHttpError(
        path,
        502,
        typeof parsed.error === "string" ? parsed.error : "PRACTICE_AI_UPSTREAM_ERROR",
        requestId,
        typeof parsed.error === "string" ? parsed.error : "PRACTICE_AI_UPSTREAM_ERROR",
        typeof parsed.message === "string" ? parsed.message : "回答生成中断，请稍后重试。"
      );
    }
    if (typeof parsed.content === "string" && parsed.content.length > 0) {
      fullText += parsed.content;
      params.onDelta(parsed.content);
    }
  };

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let newlineIndex = buffer.indexOf("\n");
    while (newlineIndex !== -1) {
      const line = buffer.slice(0, newlineIndex);
      buffer = buffer.slice(newlineIndex + 1);
      processLine(line);
      newlineIndex = buffer.indexOf("\n");
    }
  }
  buffer += decoder.decode();
  if (buffer.trim()) {
    for (const line of buffer.split("\n")) {
      processLine(line);
    }
  }

  if (!fullText.trim()) {
    throw new PortalApiError("Empty AI stream", { code: "PORTAL_EMPTY_RESPONSE", path, requestId });
  }
  return { fullText, mode: resolvedMode };
}
