import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { readFile } from "node:fs/promises";

const bankID = "33333333-3333-4333-8333-333333333333";
const bankVersionID = "44444444-4444-4444-8444-444444444444";
const sessionID = "22222222-2222-4222-8222-222222222222";
const questionID = "55555555-5555-4555-8555-555555555555";
const questionVersionID = "66666666-6666-4666-8666-666666666666";

describe("QuizCraft Practice commands", () => {
  beforeEach(() => {
    vi.resetModules();
    vi.stubEnv("NEXT_PUBLIC_PORTAL_REQUIRE_GATEWAY", "1");
    vi.stubEnv("NODE_ENV", "test");
  });

  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
  });

  it("creates a real server-selected session with no browser answer key", async () => {
    const fetch = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          request_id: "req_session",
          data: {
            session_id: sessionID,
            bank_id: bankID,
            bank_version_id: bankVersionID,
            mode: "random",
            excluded_unavailable_count: 0,
            repeat_notice: "这一章还没做过的题只剩这些了。剩下的都是已经做过、会重复出现的题。",
            questions: [
              {
                question_id: questionID,
                question_version_id: questionVersionID,
                type: "single",
                chapter_id: "chapter-1",
                chapter: "基础",
                content: "服务端题干",
                options: ["甲", "乙"],
              },
            ],
          },
        }),
        { status: 201, headers: { "Content-Type": "application/json" } }
      )
    );
    vi.stubGlobal("fetch", fetch);

    const { createPracticeSession } = await import("./client");
    const result = await createPracticeSession(
      { bank_id: bankID, bank_version_id: bankVersionID, mode: "random", question_count: 1 },
      "practice-create-retry-0001"
    );

    expect(result.data.questions[0]).not.toHaveProperty("answer");
    expect(result.data.repeat_notice).toBe("这一章还没做过的题只剩这些了。剩下的都是已经做过、会重复出现的题。");
    expect(fetch).toHaveBeenCalledWith(
      "/api/v1/practice/sessions",
      expect.objectContaining({
        method: "POST",
        cache: "no-store",
        credentials: "same-origin",
        headers: expect.objectContaining({
          "Content-Type": "application/json",
          "Idempotency-Key": "practice-create-retry-0001",
        }),
      })
    );
  });

  it("submits the selected answer to Gateway and does not manufacture a score on failure", async () => {
    const fetch = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({ error: "practice_commands_unavailable", request_id: "req_core_down" }),
        { status: 503, headers: { "Content-Type": "application/json" } }
      )
    );
    vi.stubGlobal("fetch", fetch);

    const { PortalHttpError, submitPracticeAnswer } = await import("./client");
    await expect(
      submitPracticeAnswer(
        sessionID,
        { question_id: questionID, question_version_id: questionVersionID, answer: 0 },
        "practice-answer-retry-0001"
      )
    ).rejects.toBeInstanceOf(PortalHttpError);
    expect(fetch).toHaveBeenCalledWith(
      `/api/v1/practice/sessions/${sessionID}/answers`,
      expect.objectContaining({
        method: "POST",
        credentials: "same-origin",
        headers: expect.objectContaining({ "Idempotency-Key": "practice-answer-retry-0001" }),
        body: JSON.stringify({ question_id: questionID, question_version_id: questionVersionID, answer: 0 }),
      })
    );
  });

  it("rejects a malformed idempotency key before it can become a second attempt", async () => {
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    const { createPracticeSession, PortalApiError } = await import("./client");
    await expect(
      createPracticeSession({ bank_id: bankID, bank_version_id: bankVersionID, mode: "random" }, "short")
    ).rejects.toBeInstanceOf(PortalApiError);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("fails honestly on a truncated answer receipt and retries with the same Idempotency-Key", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response('{"request_id":"req_trunc', {
          status: 200,
          headers: { "Content-Type": "application/json", "X-Request-Id": "req_trunc" },
        })
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            request_id: "req_committed",
            data: {
              question_id: questionID,
              question_version_id: questionVersionID,
              correct: true,
              replayed: false,
              expected_answer: 1,
              analysis: "服务端确认",
            },
          }),
          { status: 200, headers: { "Content-Type": "application/json" } }
        )
      );
    vi.stubGlobal("fetch", fetch);

    const { PortalApiError, submitPracticeAnswer } = await import("./client");
    const payload = { question_id: questionID, question_version_id: questionVersionID, answer: 1 };
    const key = "practice-answer-truncated-0001";

    const dropped = await submitPracticeAnswer(sessionID, payload, key).catch((error: unknown) => error);
    expect(dropped).toBeInstanceOf(PortalApiError);
    expect(dropped).toMatchObject({ code: "PORTAL_PARSE_ERROR" });

    const retried = await submitPracticeAnswer(sessionID, payload, key);
    expect(retried.data.correct).toBe(true);
    expect(retried.data.replayed).toBe(false);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(fetch.mock.calls[0]?.[1]?.headers).toMatchObject({ "Idempotency-Key": key });
    expect(fetch.mock.calls[1]?.[1]?.headers).toMatchObject({ "Idempotency-Key": key });
  });

  it("surfaces a 409 conflict when an idempotency key is reused with different content", async () => {
    const fetch = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          error: "practice_command_conflict",
          message: "操作内容有更新，请刷新后重试",
          request_id: "req_conflict",
        }),
        { status: 409, headers: { "Content-Type": "application/json" } }
      )
    );
    vi.stubGlobal("fetch", fetch);

    const { PortalHttpError, submitPracticeAnswer } = await import("./client");
    const conflict = await submitPracticeAnswer(
      sessionID,
      { question_id: questionID, question_version_id: questionVersionID, answer: 0 },
      "practice-answer-conflict-0001"
    ).catch((error: unknown) => error);
    expect(conflict).toBeInstanceOf(PortalHttpError);
    expect(conflict).toMatchObject({
      status: 409,
      errorCode: "practice_command_conflict",
    });
  });

  it("passes unanswered_only: true and preserves 409 no_unanswered_questions for empty-state handling", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            request_id: "req_unanswered",
            data: {
              session_id: sessionID,
              bank_id: bankID,
              bank_version_id: bankVersionID,
              mode: "random",
              excluded_unavailable_count: 0,
              questions: [
                {
                  question_id: questionID,
                  question_version_id: questionVersionID,
                  type: "single",
                  chapter_id: "chapter-new",
                  chapter: "新增章节",
                  content: "新加入的题目",
                  options: ["甲", "乙"],
                },
              ],
            },
          }),
          { status: 201, headers: { "Content-Type": "application/json" } }
        )
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: "no_unanswered_questions",
            message: "当前范围的题你都刷完啦，可以切回随机重刷或去错题复习。",
            request_id: "req_unanswered_empty",
          }),
          { status: 409, headers: { "Content-Type": "application/json" } }
        )
      );
    vi.stubGlobal("fetch", fetch);

    const { createPracticeSession, formatPortalError, PortalHttpError } = await import("./client");
    const created = await createPracticeSession(
      {
        bank_id: bankID,
        bank_version_id: bankVersionID,
        mode: "random",
        question_count: 20,
        unanswered_only: true,
      },
      "practice-create-unanswered-0001"
    );
    expect(created.data.questions).toHaveLength(1);
    expect(JSON.parse(String(fetch.mock.calls[0]?.[1]?.body))).toMatchObject({
      mode: "random",
      unanswered_only: true,
      question_count: 20,
    });

    const empty = await createPracticeSession(
      {
        bank_id: bankID,
        bank_version_id: bankVersionID,
        mode: "random",
        question_count: 20,
        unanswered_only: true,
      },
      "practice-create-unanswered-0002"
    ).catch((error: unknown) => error);
    expect(empty).toBeInstanceOf(PortalHttpError);
    expect(empty).toMatchObject({
      status: 409,
      errorCode: "no_unanswered_questions",
    });
    expect(formatPortalError(empty)).toBe(
      "当前范围的题你都刷完啦，可以切回随机重刷或去错题复习。"
    );
  });

  it("keeps the live quiz route free of local question fixtures and local answer checks", async () => {
    const source = await readFile(new URL("../../app/practice/quiz/page.tsx", import.meta.url), "utf8");
    expect(source).not.toMatch(/@\/lib\/practice\/mock|\bQUIZ_SET\b/);
    expect(source).not.toMatch(/\b(?:q|question)\.answer\b/);
    expect(source).toMatch(/createPracticeSession/);
    expect(source).toMatch(/submitPracticeAnswer/);
  });
});
