import { expect, test, type Page } from "@playwright/test";
import { contrastViolations, revealTextBackgrounds } from "./support/color-contrast";

const bankID = "33333333-3333-4333-8333-333333333333";
const bankVersionID = "44444444-4444-4444-8444-444444444444";
const sessionID = "22222222-2222-4222-8222-222222222222";
const q1ID = "55555555-5555-4555-8555-555555555555";
const q1VerID = "66666666-6666-4666-8666-666666666666";
const q2ID = "77777777-7777-4777-8777-777777777777";
const q2VerID = "88888888-8888-4888-8888-888888888888";

function mockSessionPayload() {
  return {
    request_id: "req_ask_ai_session",
    data: {
      session_id: sessionID,
      bank_id: bankID,
      bank_version_id: bankVersionID,
      mode: "random",
      excluded_unavailable_count: 0,
      questions: [
        {
          question_id: q1ID,
          question_version_id: q1VerID,
          type: "single",
          chapter_id: "ch-sort",
          chapter: "第八章 内部排序",
          content: "在最坏情况下，下列排序算法时间复杂度仍为 $O(n \\log n)$ 的是？",
          options: ["快速排序", "归并排序", "直接插入排序", "冒泡排序"],
        },
        {
          question_id: q2ID,
          question_version_id: q2VerID,
          type: "judge",
          chapter_id: "ch-tree",
          chapter: "第五章 树与二叉树",
          content: "完全二叉树的叶子结点只可能出现在最下面两层。",
        },
      ],
    },
  };
}

async function setupQuizRoutes(page: Page) {
  await page.route("**/api/v1/session", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        user_id: "11111111-1111-4111-8111-111111111111",
        display_name: "测试同学",
        expires_at: "2099-01-01T00:00:00Z",
      }),
    });
  });

  await page.route("**/api/v1/practice/catalog", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        banks: [
          {
            bank_id: bankID,
            bank_version_id: bankVersionID,
            name: "数据结构与算法",
            question_count: 120,
            available: true,
            chapters: [{ id: "ch-sort", name: "第八章 内部排序" }],
          },
        ],
        request_id: "req_catalog_ask_ai",
      }),
    });
  });

  await page.route("**/api/v1/practice/sessions", async (route) => {
    await route.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify(mockSessionPayload()),
    });
  });

  await page.route(`**/api/v1/practice/banks/${bankID}/favorites`, async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ request_id: "req_fav_empty", data: [] }),
    });
  });

  await page.route(`**/api/v1/practice/sessions/${sessionID}/answers`, async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_answer_q1",
        data: {
          question_id: q1ID,
          question_version_id: q1VerID,
          correct: false,
          replayed: false,
          expected_answer: 1,
          analysis: "归并排序始终保持严格二分归并，最好、平均、最坏时间复杂度均为 $O(n \\log n)$；快速排序最坏会退化到 $O(n^2)$。",
        },
      }),
    });
  });
}

async function openQuiz(page: Page) {
  await page.goto(`/practice/quiz?bank_id=${bankID}&bank_version_id=${bankVersionID}`);
  await expect(page.getByRole("heading", { name: "组卷设置" })).toBeVisible();
  await page.getByLabel("题数 / COUNT").fill("2");
  await page.getByTestId("practice-session-start").click();
  await expect(page.getByTestId("practice-question-card")).toBeVisible();
}

test("Desktop 1440x900: Ask AI floating popover injects context, streams math, switches question, handles 429, and links to Assistant", async ({ page }) => {
  const askRequests: Array<{
    question: Record<string, unknown>;
    mode: string;
    messages: Array<{ role: string; content: string }>;
  }> = [];

  await setupQuizRoutes(page);
  await page.route("**/api/v1/practice/ask-ai", async (route) => {
    const body = route.request().postDataJSON() as (typeof askRequests)[number];
    askRequests.push(body);

    if (askRequests.length === 4) {
      await route.fulfill({
        status: 429,
        headers: { "Retry-After": "12", "X-Request-Id": "req_rl_429" },
        contentType: "application/json",
        body: JSON.stringify({
          error: "PRACTICE_AI_RATE_LIMITED",
          message: "提问太频繁了，请 12 秒后再试。",
          request_id: "req_rl_429",
        }),
      });
      return;
    }

    const sseText =
      body.mode === "hint"
        ? [
            `event: meta\ndata: ${JSON.stringify({ mode: "hint", request_id: "req_ai_1" })}\n\n`,
            `event: delta\ndata: ${JSON.stringify({ content: "先别急着猜选项，可以从**最坏划分**入手：\n\n1. 想想哪种排序在输入已经有序时会退化为 $O(n^2)$；\n2. 对比递归树高度是否始终固定为 $\\log_2 n$。" })}\n\n`,
            `event: done\ndata: {"finish_reason":"stop"}\n\n`,
          ].join("")
        : [
            `event: meta\ndata: ${JSON.stringify({ mode: "explain", request_id: "req_ai_2" })}\n\n`,
            `event: delta\ndata: ${JSON.stringify({ content: "你选的 **A. 快速排序** 在基本有序且枢轴选端值时会退化为 $O(n^2)$。\n\n而 **B. 归并排序** 无论数据分布如何，时间复杂度都稳定为 $O(n \\log n)$。\n\n```text\n速记口诀：快排看枢轴，最坏 n 方；归并稳二分，恒定 n log n。\n```" })}\n\n`,
            `event: done\ndata: {"finish_reason":"stop"}\n\n`,
          ].join("");

    await route.fulfill({
      status: 200,
      contentType: "text/event-stream; charset=utf-8",
      body: sseText,
    });
  });

  await page.setViewportSize({ width: 1440, height: 900 });
  await openQuiz(page);

  const fab = page.getByTestId("practice-ask-ai-fab");
  await expect(fab).toBeVisible();
  await revealTextBackgrounds(page);
  expect(await contrastViolations(page, '[data-testid="practice-ask-ai-fab"]')).toEqual([]);

  // Open floating popover — context bar defaults to a compact single line
  await fab.click();
  const panel = page.getByTestId("practice-ask-ai-panel");
  await expect(panel).toBeVisible();
  await expect(page.getByTestId("practice-ask-ai-context")).toContainText("已带入 Q-01 · 未提交");
  await expect(page.getByTestId("practice-ask-ai-context-detail")).toHaveCount(0);

  // Expand context summary on demand
  await page.getByTestId("practice-ask-ai-context-toggle").click();
  await expect(page.getByTestId("practice-ask-ai-context-detail")).toContainText("数据结构与算法");
  await expect(page.getByTestId("practice-ask-ai-context-detail")).toContainText("未提交 · 启发引导");
  await page.getByTestId("practice-ask-ai-context-toggle").click();
  await expect(page.getByTestId("practice-ask-ai-context-detail")).toHaveCount(0);

  // Assistant deep-chat handoff link present & safe
  const assistantLink = page.getByTestId("practice-ask-ai-assistant-link");
  await expect(assistantLink).toBeVisible();
  const initialHref = await assistantLink.getAttribute("href");
  expect(initialHref).toMatch(/^\/assistant\/\?/);
  expect((initialHref ?? "").length).toBeLessThanOrEqual(1800);
  expect(initialHref).toContain("source=practice");
  expect(initialHref).toContain("submitted=0");

  // Click quick spoiler-safe prompt
  await page.getByTestId("practice-ask-ai-quick-hint-approach").click();
  await expect(page.getByTestId("practice-ask-ai-msg-assistant").first()).toContainText("最坏划分");
  await expect(page.getByTestId("practice-ask-ai-msg-assistant").first().locator(".katex")).toHaveCount(2);

  expect(askRequests[0].mode).toBe("hint");
  expect(askRequests[0].question.bank_name).toBe("数据结构与算法");
  expect(askRequests[0].question.submitted).toBe(false);
  expect(askRequests[0].question.expected_answer).toBeUndefined();

  // Free-text follow-up
  await page.getByTestId("practice-ask-ai-input").fill("那归并排序的空间复杂度是多少？");
  await page.getByTestId("practice-ask-ai-send").click();
  await expect(page.getByTestId("practice-ask-ai-msg-user")).toHaveCount(2);
  expect(askRequests[1].messages).toHaveLength(3);

  // Axe contrast check on open popover
  expect(await contrastViolations(page, '[data-testid="practice-ask-ai-panel"]')).toEqual([]);

  // Submit wrong answer A, then ask why wrong (context switches to submitted)
  await page.getByRole("button", { name: /快速排序/ }).click();
  await page.getByRole("button", { name: "确认", exact: true }).click();
  await expect(page.getByText("回答错误")).toBeVisible();
  await expect(page.getByTestId("practice-ask-ai-context")).toContainText("已提交 · 答错");
  await page.getByTestId("practice-ask-ai-context-toggle").click();
  await expect(page.getByTestId("practice-ask-ai-context-detail")).toContainText("已提交 · 错题精讲");
  await expect(page.getByTestId("practice-ask-ai-answer-summary")).toContainText("快速排序");
  await expect(page.getByTestId("practice-ask-ai-answer-summary")).toContainText("归并排序");
  await page.getByTestId("practice-ask-ai-context-toggle").click();

  await page.getByTestId("practice-ask-ai-clear").click();
  await page.getByTestId("practice-ask-ai-quick-explain-why-wrong").click();
  await expect(page.getByTestId("practice-ask-ai-msg-assistant").first()).toContainText("速记口诀");
  expect(askRequests[2].question.submitted).toBe(true);
  expect(askRequests[2].question.expected_answer).toContain("归并排序");
  expect(askRequests[2].question.analysis).toContain("归并排序");

  // Rate limit 429 shows friendly countdown
  await page.getByTestId("practice-ask-ai-input").fill("再出两道变式题");
  await page.getByTestId("practice-ask-ai-send").click();
  await expect(page.getByTestId("practice-ask-ai-error")).toContainText("提问太频繁了");

  // Switch to Q-02 via desktop answer sheet → context syncs automatically
  await page.getByRole("button", { name: /第 2 题/ }).click();
  await expect(page.getByTestId("practice-ask-ai-switch-notice")).toContainText("已切换至 Q-02");
  await page.getByTestId("practice-ask-ai-context-toggle").click();
  await expect(page.getByTestId("practice-ask-ai-context-detail")).toContainText("完全二叉树");

  // One-click collapse restores FAB
  await page.getByTestId("practice-ask-ai-close").click();
  await expect(panel).toHaveCount(0);
  await expect(fab).toBeVisible();
});

test("Mobile 390x844: Ask AI FAB does not obstruct action bar and drawer passes contrast", async ({ page }) => {
  await setupQuizRoutes(page);
  await page.route("**/api/v1/practice/ask-ai", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "text/event-stream; charset=utf-8",
      body: [
        `event: meta\ndata: {"mode":"hint","request_id":"req_m1"}\n\n`,
        `event: delta\ndata: ${JSON.stringify({ content: "核心思路：比较几种排序在**最坏输入**下的时间复杂度，排除会退化到 $O(n^2)$ 的算法。" })}\n\n`,
        `event: done\ndata: {"finish_reason":"stop"}\n\n`,
      ].join(""),
    });
  });

  await page.setViewportSize({ width: 390, height: 844 });
  await openQuiz(page);

  const fab = page.getByTestId("practice-ask-ai-fab");
  const nextBtn = page.getByRole("button", { name: "下一道题" });
  await expect(fab).toBeVisible();
  await expect(nextBtn).toBeVisible();

  // Verify FAB doesn't overlap the mobile navigation bar
  const fabBox = await fab.boundingBox();
  const nextBox = await nextBtn.boundingBox();
  expect(fabBox).not.toBeNull();
  expect(nextBox).not.toBeNull();
  if (fabBox && nextBox) {
    const overlaps =
      fabBox.x < nextBox.x + nextBox.width &&
      fabBox.x + fabBox.width > nextBox.x &&
      fabBox.y < nextBox.y + nextBox.height &&
      fabBox.y + fabBox.height > nextBox.y;
    expect(overlaps).toBe(false);
  }

  // Open mobile drawer and ask a quick question
  await fab.click();
  const panel = page.getByTestId("practice-ask-ai-panel");
  await expect(panel).toBeVisible();
  await page.getByTestId("practice-ask-ai-quick-hint-approach").click();
  await expect(page.getByTestId("practice-ask-ai-msg-assistant").first()).toContainText("核心思路");
  await expect(page.getByTestId("practice-ask-ai-assistant-link")).toBeVisible();

  await revealTextBackgrounds(page);
  expect(await contrastViolations(page, '[data-testid="practice-ask-ai-panel"]')).toEqual([]);

  const widths = await page.evaluate(() => ({
    client: document.documentElement.clientWidth,
    scroll: document.documentElement.scrollWidth,
  }));
  expect(widths.scroll).toBeLessThanOrEqual(widths.client + 1);

  await page.getByTestId("practice-ask-ai-close").click();
  await expect(panel).toHaveCount(0);
  await expect(fab).toBeVisible();
});

test("Wrong questions review card opens Ask AI drawer with question context", async ({ page }) => {
  await page.route("**/api/v1/session", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        user_id: "11111111-1111-4111-8111-111111111111",
        display_name: "测试同学",
        expires_at: "2099-01-01T00:00:00Z",
      }),
    });
  });
  await page.route("**/api/v1/practice/review-questions*", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_wrong_list",
        data: {
          source: "wrong",
          total: 1,
          limit: 20,
          offset: 0,
          has_more: false,
          next_offset: null,
          banks: [{ bank_id: bankID, bank_name: "数据结构与算法", count: 1 }],
          items: [
            {
              bank_id: bankID,
              bank_name: "数据结构与算法",
              question_id: q1ID,
              question_version_id: q1VerID,
              type: "single",
              chapter_id: "ch-sort",
              chapter: "第八章 内部排序",
              content: "归并排序的空间复杂度是多少？",
              options: ["O(1)", "O(n)", "O(log n)", "O(n^2)"],
              answer: 1,
              analysis: "需要长度与原数组相同的辅助数组，因此空间复杂度为 O(n)。",
              attempt_count: 3,
              correct_count: 1,
              recorded_at: "2026-12-25T10:00:00Z",
            },
          ],
        },
      }),
    });
  });

  await page.setViewportSize({ width: 1280, height: 860 });
  await page.goto("/practice/favorites?tab=wrong");
  await expect(page.getByTestId("practice-wrong-question-card")).toBeVisible();
  await page.getByTestId("practice-wrong-ask-ai-0").click();
  await expect(page.getByTestId("practice-ask-ai-panel")).toBeVisible();
  await page.getByTestId("practice-ask-ai-context-toggle").click();
  await expect(page.getByTestId("practice-ask-ai-context-detail")).toContainText("归并排序的空间复杂度");
});

test("Rich LaTeX (\\(...\\), \\[...\\], cases, matrix), wide table, and code blocks render with zero overflow and zero contrast violations at 390px", async ({ page }) => {
  await setupQuizRoutes(page);
  const richLatexReply = [
    String.raw`已知 \(X \sim \chi^2(6)\)、\(Y \sim \chi^2(9)\) 相互独立，则统计量 \(F = \frac{X/6}{Y/9} \sim F(6, 9)\)。`,
    "",
    String.raw`\[`,
    String.raw`f(x) = \begin{cases} \frac{1}{2^3 \Gamma(3)} x^2 e^{-x/2}, & x > 0 \\ 0, & x \le 0 \end{cases}, \quad \Sigma = \begin{pmatrix} \sigma_1^2 & \rho\sigma_1\sigma_2 & 0 \\ \rho\sigma_1\sigma_2 & \sigma_2^2 & 0 \\ 0 & 0 & \sigma_3^2 \end{pmatrix}`,
    String.raw`\]`,
    "",
    "| 分布类型 | 统计量构造公式 | 自由度参数 | 典型检验场景 |",
    "| --- | --- | --- | --- |",
    String.raw`| 卡方分布 | \(\chi^2 = \sum_{i=1}^n Z_i^2\) | \(n\) | 方差区间估计与拟合优度 |`,
    String.raw`| F 分布 | \(F = \frac{U/m}{V/n}\) | \((m, n)\) | 两总体方差齐性检验 |`,
    "",
    "```python",
    "def check_f_ratio(chi2_x: float, chi2_y: float, df1: int = 6, df2: int = 9) -> float:",
    '    """Verify F-statistic ratio without touching \\(raw\\) strings."""',
    "    return (chi2_x / df1) / (chi2_y / df2)",
    "```",
  ].join("\n");

  await page.route("**/api/v1/practice/ask-ai", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "text/event-stream; charset=utf-8",
      body: [
        `event: meta\ndata: {"mode":"hint","request_id":"req_rich_latex"}\n\n`,
        `event: delta\ndata: ${JSON.stringify({ content: richLatexReply })}\n\n`,
        `event: done\ndata: {"finish_reason":"stop"}\n\n`,
      ].join(""),
    });
  });

  await page.setViewportSize({ width: 390, height: 844 });
  await openQuiz(page);
  await page.getByTestId("practice-ask-ai-fab").click();
  await page.getByTestId("practice-ask-ai-quick-hint-approach").click();

  const assistantMsg = page.getByTestId("practice-ask-ai-msg-assistant").first();
  await expect(assistantMsg).toBeVisible();
  await expect(assistantMsg.locator(".katex-error")).toHaveCount(0);
  await expect(assistantMsg.locator(".katex-display")).toHaveCount(1);
  expect(await assistantMsg.locator(".katex").count()).toBeGreaterThanOrEqual(7);
  await expect(assistantMsg.locator("table")).toHaveCount(1);
  await expect(assistantMsg.locator("pre.question-code")).toHaveCount(1);
  // Raw code string inside Python block must stay intact
  await expect(assistantMsg.locator("pre.question-code")).toContainText("\\(raw\\)");

  // Zero page or drawer horizontal overflow at 390px
  const layout = await page.evaluate(() => {
    const panel = document.querySelector('[data-testid="practice-ask-ai-panel"]');
    const panelRect = panel?.getBoundingClientRect();
    return {
      docClient: document.documentElement.clientWidth,
      docScroll: document.documentElement.scrollWidth,
      panelWidth: panelRect?.width ?? 0,
      panelScroll: panel?.scrollWidth ?? 0,
    };
  });
  expect(layout.docScroll).toBeLessThanOrEqual(layout.docClient + 1);
  expect(layout.panelScroll).toBeLessThanOrEqual(layout.panelWidth + 1);

  await revealTextBackgrounds(page);
  expect(await contrastViolations(page, '[data-testid="practice-ask-ai-panel"]')).toEqual([]);
});

test("Desktop 1440x900: Ask AI supports edge/corner drag resize, expand toggle, keyboard nudge, double-click reset, persistence, and viewport clamp", async ({ page }) => {
  const pageErrors: string[] = [];
  page.on("pageerror", (error) => pageErrors.push(String(error)));

  await setupQuizRoutes(page);
  await page.route("**/api/v1/practice/ask-ai", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "text/event-stream; charset=utf-8",
      body: [
        `event: meta\ndata: {"mode":"hint","request_id":"req_resize_d1"}\n\n`,
        `event: delta\ndata: ${JSON.stringify({ content: "归并排序递推式：$$T(n) = 2T(n/2) + O(n) = O(n \\log n)$$" })}\n\n`,
        `event: done\ndata: {"finish_reason":"stop"}\n\n`,
      ].join(""),
    });
  });

  await page.setViewportSize({ width: 1440, height: 900 });
  await openQuiz(page);
  await page.getByTestId("practice-ask-ai-fab").click();

  const panel = page.getByTestId("practice-ask-ai-panel");
  await expect(panel).toBeVisible();

  const initialBox = await panel.boundingBox();
  expect(initialBox).not.toBeNull();
  expect(Math.round(initialBox!.width)).toBe(436);
  expect(Math.round(initialBox!.height)).toBe(620);

  // Drag left edge left by 160px -> widens width while keeping height stable
  const leftHandle = page.getByTestId("practice-ask-ai-resize-left");
  const leftBox = (await leftHandle.boundingBox())!;
  await page.mouse.move(leftBox.x + leftBox.width / 2, leftBox.y + leftBox.height / 2);
  await page.mouse.down();
  await page.mouse.move(leftBox.x + leftBox.width / 2 - 160, leftBox.y + leftBox.height / 2, { steps: 6 });
  await page.mouse.up();

  const afterLeft = (await panel.boundingBox())!;
  expect(afterLeft.width).toBeGreaterThan(570);
  expect(Math.abs(afterLeft.height - 620)).toBeLessThanOrEqual(4);

  // Drag top edge up by 90px -> increases height
  const topHandle = page.getByTestId("practice-ask-ai-resize-top");
  const topBox = (await topHandle.boundingBox())!;
  await page.mouse.move(topBox.x + topBox.width / 2, topBox.y + topBox.height / 2);
  await page.mouse.down();
  await page.mouse.move(topBox.x + topBox.width / 2, topBox.y + topBox.height / 2 - 90, { steps: 6 });
  await page.mouse.up();

  const afterTop = (await panel.boundingBox())!;
  expect(afterTop.height).toBeGreaterThan(690);

  // Drag top-left corner up-left -> resizes both axes together
  const cornerHandle = page.getByTestId("practice-ask-ai-resize-corner");
  const cornerBox = (await cornerHandle.boundingBox())!;
  await page.mouse.move(cornerBox.x + cornerBox.width / 2, cornerBox.y + cornerBox.height / 2);
  await page.mouse.down();
  await page.mouse.move(cornerBox.x + cornerBox.width / 2 - 100, cornerBox.y + cornerBox.height / 2 - 40, { steps: 6 });
  await page.mouse.up();

  const afterCorner = (await panel.boundingBox())!;
  expect(afterCorner.width).toBeGreaterThan(afterTop.width + 60);
  expect(afterCorner.height).toBeGreaterThan(afterTop.height + 20);

  // Keyboard arrow nudge on left handle
  await leftHandle.focus();
  await page.keyboard.press("ArrowLeft");
  const afterKey = (await panel.boundingBox())!;
  expect(Math.round(afterKey.width)).toBe(Math.round(afterCorner.width) + 24);

  // Reload & reopen preserves persisted desktop dimensions
  await openQuiz(page);
  await page.getByTestId("practice-ask-ai-fab").click();
  await expect(panel).toBeVisible();
  const persistedBox = (await panel.boundingBox())!;
  expect(Math.abs(persistedBox.width - afterKey.width)).toBeLessThanOrEqual(4);
  expect(Math.abs(persistedBox.height - afterKey.height)).toBeLessThanOrEqual(4);

  // Viewport shrink re-clamps safely without overflowing or hiding behind header
  await page.setViewportSize({ width: 780, height: 520 });
  await page.waitForTimeout(100);
  const clampedBox = (await panel.boundingBox())!;
  expect(clampedBox.x).toBeGreaterThanOrEqual(16);
  expect(clampedBox.y).toBeGreaterThanOrEqual(56);
  expect(clampedBox.x + clampedBox.width).toBeLessThanOrEqual(780);
  expect(clampedBox.y + clampedBox.height).toBeLessThanOrEqual(520);

  // Restore viewport and test header expand/restore toggle + double-click reset
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.waitForTimeout(100);
  const toggleBtn = page.getByTestId("practice-ask-ai-resize-toggle");
  await toggleBtn.click();
  const toggledFirst = (await panel.boundingBox())!;
  await toggleBtn.click();
  const toggledSecond = (await panel.boundingBox())!;
  expect(Math.max(toggledFirst.width, toggledSecond.width)).toBeGreaterThanOrEqual(740);
  expect(Math.min(toggledFirst.width, toggledSecond.width)).toBeLessThanOrEqual(444);

  // Expand again then double-click left handle to reset to default 436x620
  if (toggledSecond.width < 600) {
    await toggleBtn.click();
  }
  await expect(panel).toBeVisible();
  const expandedBox = (await panel.boundingBox())!;
  expect(expandedBox.width).toBeGreaterThanOrEqual(740);

  const resetLeftBox = (await leftHandle.boundingBox())!;
  await page.mouse.dblclick(resetLeftBox.x + resetLeftBox.width / 2, resetLeftBox.y + resetLeftBox.height / 2);
  const resetBox = (await panel.boundingBox())!;
  expect(Math.abs(resetBox.width - 436)).toBeLessThanOrEqual(4);
  expect(Math.abs(resetBox.height - 620)).toBeLessThanOrEqual(4);

  await page.getByTestId("practice-ask-ai-quick-hint-approach").click();
  await expect(page.getByTestId("practice-ask-ai-msg-assistant").first()).toContainText("归并排序");
  await revealTextBackgrounds(page);
  expect(await contrastViolations(page, '[data-testid="practice-ask-ai-panel"]')).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test("Mobile 390x844: Decluttered drawer leaves >=65% conversation space and supports vertical drag resize with persistence", async ({ page }) => {
  const pageErrors: string[] = [];
  page.on("pageerror", (error) => pageErrors.push(String(error)));

  await setupQuizRoutes(page);
  await page.route("**/api/v1/practice/ask-ai", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "text/event-stream; charset=utf-8",
      body: [
        `event: meta\ndata: {"mode":"hint","request_id":"req_resize_m1"}\n\n`,
        `event: delta\ndata: ${JSON.stringify({ content: "核心思路：先比较递归树深度，归并排序始终保持 $\\log_2 n$。" })}\n\n`,
        `event: done\ndata: {"finish_reason":"stop"}\n\n`,
      ].join(""),
    });
  });

  await page.setViewportSize({ width: 390, height: 844 });
  await openQuiz(page);
  await page.getByTestId("practice-ask-ai-fab").click();

  const panel = page.getByTestId("practice-ask-ai-panel");
  await expect(panel).toBeVisible();

  // Check default conversation area ratio >= 65%
  const ratio = await page.evaluate(() => {
    const p = document.querySelector('[data-testid="practice-ask-ai-panel"]') as HTMLElement;
    const scroller = p.querySelector(".overflow-y-auto") as HTMLElement;
    return scroller.getBoundingClientRect().height / p.getBoundingClientRect().height;
  });
  expect(ratio).toBeGreaterThanOrEqual(0.65);

  const initialBox = (await panel.boundingBox())!;
  const handle = page.getByTestId("practice-ask-ai-mobile-resize");
  const handleBox = (await handle.boundingBox())!;

  // Drag up by 140px -> drawer expands safely up to ~92vh
  await page.mouse.move(handleBox.x + handleBox.width / 2, handleBox.y + handleBox.height / 2);
  await page.mouse.down();
  await page.mouse.move(handleBox.x + handleBox.width / 2, handleBox.y + handleBox.height / 2 - 140, { steps: 8 });
  await page.mouse.up();

  const tallerBox = (await panel.boundingBox())!;
  expect(tallerBox.height).toBeGreaterThan(initialBox.height + 80);
  expect(tallerBox.height).toBeLessThanOrEqual(Math.floor(844 * 0.92) + 2);

  // Reload & reopen restores mobile height preference
  await openQuiz(page);
  await page.getByTestId("practice-ask-ai-fab").click();
  await expect(panel).toBeVisible();
  const persistedBox = (await panel.boundingBox())!;
  expect(Math.abs(persistedBox.height - tallerBox.height)).toBeLessThanOrEqual(4);

  // Drag down far -> clamps safely at >=45vh
  const h2 = (await handle.boundingBox())!;
  await page.mouse.move(h2.x + h2.width / 2, h2.y + h2.height / 2);
  await page.mouse.down();
  await page.mouse.move(h2.x + h2.width / 2, h2.y + h2.height / 2 + 520, { steps: 8 });
  await page.mouse.up();

  const shorterBox = (await panel.boundingBox())!;
  expect(shorterBox.height).toBeGreaterThanOrEqual(Math.round(844 * 0.45) - 2);
  expect(shorterBox.height).toBeLessThan(initialBox.height - 150);

  // Double-click mobile handle resets to default height
  const h3 = (await handle.boundingBox())!;
  await page.mouse.dblclick(h3.x + h3.width / 2, h3.y + h3.height / 2);
  const resetBox = (await panel.boundingBox())!;
  expect(Math.abs(resetBox.height - initialBox.height)).toBeLessThanOrEqual(4);

  // Zero horizontal overflow & Axe contrast check
  const overflow = await page.evaluate(() => ({
    client: document.documentElement.clientWidth,
    scroll: document.documentElement.scrollWidth,
  }));
  expect(overflow.scroll).toBeLessThanOrEqual(overflow.client + 1);

  await revealTextBackgrounds(page);
  expect(await contrastViolations(page, '[data-testid="practice-ask-ai-panel"]')).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test("Mobile compact 390x664 (iOS Safari height): Ask AI pill clears Option D and drawer keeps >=65% reading space", async ({ page }) => {
  await page.route("**/api/v1/session", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        user_id: "11111111-1111-4111-8111-111111111111",
        display_name: "测试同学",
        expires_at: "2099-01-01T00:00:00Z",
      }),
    });
  });
  await page.route("**/api/v1/practice/catalog", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        banks: [
          {
            bank_id: bankID,
            bank_version_id: bankVersionID,
            name: "中国近现代史纲要",
            question_count: 100,
            available: true,
            chapters: [{ id: "ch-1", name: "第一章 反对外国侵略的斗争" }],
          },
        ],
        request_id: "req_cat_compact",
      }),
    });
  });
  await page.route("**/api/v1/practice/sessions", async (route) => {
    await route.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_sess_compact",
        data: {
          session_id: sessionID,
          bank_id: bankID,
          bank_version_id: bankVersionID,
          mode: "random",
          excluded_unavailable_count: 0,
          questions: [
            {
              question_id: q1ID,
              question_version_id: q1VerID,
              type: "single",
              chapter_id: "ch-1",
              chapter: "第一章 反对外国侵略的斗争",
              content: "鸦片战争后，中国社会逐步沦为半殖民地主要是因为（ ）",
              options: ["中国主权遭到破坏", "中国资源被掠夺", "自然经济解体", "民族资本主义产生"],
            },
          ],
        },
      }),
    });
  });
  await page.route(`**/api/v1/practice/banks/${bankID}/favorites`, async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ request_id: "req_fav_compact", data: [] }),
    });
  });
  await page.route(`**/api/v1/practice/sessions/${sessionID}/answers`, async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_ans_compact",
        data: {
          question_id: q1ID,
          question_version_id: q1VerID,
          correct: true,
          replayed: false,
          expected_answer: 0,
          analysis: "主权遭到破坏是沦为半殖民地的决定性原因。",
        },
      }),
    });
  });

  await page.setViewportSize({ width: 390, height: 664 });
  await page.clock.setFixedTime(new Date("2027-01-02T08:00:00+08:00"));
  await page.goto(`/practice/quiz?bank_id=${bankID}&bank_version_id=${bankVersionID}`);
  const attributionDialog = page.getByTestId("political-quiz-attribution-dialog");
  // 来源说明打开时，背景里的组卷标题对读屏隐藏。关闭后再检查标题。
  await expect(attributionDialog).toBeVisible();
  await expect(page.locator("[data-new-year-easter-egg]")).toHaveCount(0);
  await page.getByTestId("political-quiz-attribution-dismiss").click();
  await expect(attributionDialog).toBeHidden();
  await expect(page.getByRole("heading", { name: "组卷设置" })).toBeVisible();
  await expect(page.locator("[data-new-year-easter-egg]")).toHaveCount(0);
  await page.getByLabel("题数 / COUNT").fill("1");
  await page.getByTestId("practice-session-start").click();
  await expect(page.getByTestId("practice-question-card")).toBeVisible();

  await page.getByRole("button", { name: /中国主权遭到破坏/ }).click();
  await page.getByRole("button", { name: "确认", exact: true }).click();
  await expect(page.getByText("回答正确")).toBeVisible();

  // Confirm floating Ask AI pill does not overlap Option D at 390x664
  const overlap = await page.evaluate(() => {
    const fab = document.querySelector('[data-testid="practice-ask-ai-fab"]')!.getBoundingClientRect();
    const btns = [...document.querySelectorAll('[data-testid="practice-question-card"] button')];
    const dBtn = btns.find((b) => b.textContent?.includes("民族资本主义产生"));
    if (!dBtn) return { found: false, overlaps: true };
    const d = dBtn.getBoundingClientRect();
    const overlaps = fab.left < d.right && fab.right > d.left && fab.top < d.bottom && fab.bottom > d.top;
    return { found: true, overlaps, gap: Math.round(fab.top - d.bottom) };
  });
  expect(overlap.found).toBe(true);
  expect(overlap.overlaps).toBe(false);

  // Confirm expanded drawer still dedicates >=65% height to conversation
  await page.getByTestId("practice-ask-ai-fab").click();
  const panel = page.getByTestId("practice-ask-ai-panel");
  await expect(panel).toBeVisible();
  const ratio = await page.evaluate(() => {
    const p = document.querySelector('[data-testid="practice-ask-ai-panel"]') as HTMLElement;
    const s = p.querySelector(".overflow-y-auto") as HTMLElement;
    return s.getBoundingClientRect().height / p.getBoundingClientRect().height;
  });
  expect(ratio).toBeGreaterThanOrEqual(0.65);
});

async function setupCompactQuiz(page: Page) {
  await page.setViewportSize({ width: 390, height: 664 });
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets: { bottom: 34 } });
  await setupQuizRoutes(page);
}

async function expectQuizFooterAboveInset(page: Page, inset: number) {
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  const link = page.locator("footer").getByRole("link", { name: /ICP备/ });
  await expect(link).toBeInViewport();
  const box = (await link.boundingBox())!;
  expect(box.y + box.height).toBeLessThanOrEqual(page.viewportSize()!.height - inset);
}

test("组卷滚到底时备案链接完整避开底部安全区", async ({ page }) => {
  await setupCompactQuiz(page);
  await page.goto(`/practice/quiz?bank_id=${bankID}&bank_version_id=${bankVersionID}`);
  await expect(page.getByTestId("practice-session-start")).toBeEnabled();
  await expectQuizFooterAboveInset(page, 34);
});

test("问 AI 不拦截判题后的选项、页脚主题与备案链接", async ({ page }) => {
  await setupCompactQuiz(page);
  await openQuiz(page);
  await page.getByRole("button", { name: /快速排序/ }).click();
  await page.getByRole("button", { name: "确认", exact: true }).click();
  await expect(page.getByText("回答错误")).toBeVisible();

  const fab = page.getByTestId("practice-ask-ai-fab");
  await expect(fab).toBeInViewport();
  const option = page.getByRole("button", { name: /冒泡排序/ });
  const theme = page.getByRole("button", { name: "切换暗色主题" });
  const filing = page.locator("footer").getByRole("link", { name: /ICP备/ });
  for (const target of [option, theme, filing]) {
    await target.scrollIntoViewIfNeeded();
    const box = (await target.boundingBox())!;
    const ai = (await fab.boundingBox())!;
    const overlaps =
      ai.x < box.x + box.width && ai.x + ai.width > box.x &&
      ai.y < box.y + box.height && ai.y + ai.height > box.y;
    expect.soft(overlaps, target.toString()).toBe(false);
  }

  await expectQuizFooterAboveInset(page, 34);
  const button = (await theme.boundingBox())!;
  await page.mouse.click(button.x + button.width / 2, button.y + button.height / 2);
  await expect(page.getByTestId("practice-ask-ai-panel")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "切换浅色主题" })).toBeVisible();
});

test("短屏底部安全区内，问 AI 有回答时仍保留至少 65% 阅读空间", async ({ page }) => {
  await setupCompactQuiz(page);
  await page.route("**/api/v1/practice/ask-ai", (route) => route.fulfill({
    contentType: "text/event-stream; charset=utf-8",
    body: [
      'event: meta\ndata: {"mode":"hint","request_id":"req_hint"}\n\n',
      'event: delta\ndata: {"content":"先比较递归树深度。"}\n\n',
      'event: done\ndata: {"finish_reason":"stop"}\n\n',
    ].join(""),
  }));
  await openQuiz(page);
  await page.getByTestId("practice-ask-ai-fab").click();
  await page.getByTestId("practice-ask-ai-quick-hint-approach").click();
  await expect(page.getByTestId("practice-ask-ai-msg-assistant")).toContainText("先比较递归树深度");
  const panel = page.getByTestId("practice-ask-ai-panel");
  const reading = await panel.locator(".overflow-y-auto").boundingBox();
  expect(reading!.height / (await panel.boundingBox())!.height).toBeGreaterThanOrEqual(0.65);
  const input = (await page.getByTestId("practice-ask-ai-input").boundingBox())!;
  expect(input.y + input.height).toBeLessThanOrEqual(664 - 34);
  await page.keyboard.press("Escape");
  await expect(panel).toBeHidden();
  await expect(page.getByTestId("practice-ask-ai-fab")).toBeFocused();
});
