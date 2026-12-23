import { expect, test, type Browser, type Page } from "@playwright/test";
import { mockGuestGateway } from "./support/gateway";

test("question pager styles load only when a session shows questions", async ({ page }) => {
  await mockGuestGateway(page);
  await mockPractice(page);
  const styles: Array<Promise<string>> = [];
  page.on("response", (response) => {
    if (response.headers()["content-type"]?.includes("text/css")) {
      styles.push(response.text());
    }
  });

  await page.goto("/practice/quiz");
  await expect(page.getByRole("heading", { name: "请先选择题库" })).toBeVisible();
  await page.waitForLoadState("networkidle");

  expect((await Promise.all(styles)).some((css) => css.includes(".practice-question-pager"))).toBe(false);

  await page.goto(`/practice/quiz?bank_id=${bankID}&bank_version_id=${bankVersionID}`);
  await expect(page.getByRole("heading", { name: "组卷设置" })).toBeVisible();
  await page.waitForLoadState("networkidle");
  expect((await Promise.all(styles)).some((css) => css.includes(".practice-question-pager"))).toBe(false);

  let releaseStyles = () => {};
  const styleGate = new Promise<void>((resolve) => { releaseStyles = resolve; });
  await page.route(/\.css(?:\?|$)/, async (route) => {
    await styleGate;
    await route.continue();
  });
  await page.getByLabel("题数 / COUNT").fill("3");
  try {
    await page.getByTestId("practice-session-start").click();
    await expect(page.getByRole("status").filter({ hasText: "加载题目" })).toBeVisible();
  } finally {
    releaseStyles();
  }
  await expect(page.getByRole("heading", { name: questions[0].content })).toBeVisible();
  await expect.poll(async () => (await Promise.all(styles)).some((css) => css.includes(".practice-question-pager"))).toBe(true);
  await expect(page.getByTestId("practice-question-pager")).toHaveCSS("overflow-x", "hidden");
  await expect(page.getByTestId("practice-question-pager")).toHaveCSS("touch-action", "pan-y");
});

const bankID = "33333333-3333-4333-8333-333333333333";
const bankVersionID = "44444444-4444-4444-8444-444444444444";
const sessionID = "22222222-2222-4222-8222-222222222222";

const questions = [
  {
    question_id: "55555555-5555-4555-8555-555555555551",
    question_version_id: "66666666-6666-4666-8666-666666666661",
    type: "single",
    chapter_id: "chapter-1",
    chapter: "第一章",
    content: "第一题：选择甲。",
    options: ["甲", "乙"],
  },
  {
    question_id: "55555555-5555-4555-8555-555555555552",
    question_version_id: "66666666-6666-4666-8666-666666666662",
    type: "blank",
    chapter_id: "chapter-2",
    chapter: "第二章",
    content: "第二题：填写草稿。",
  },
  {
    question_id: "55555555-5555-4555-8555-555555555553",
    question_version_id: "66666666-6666-4666-8666-666666666663",
    type: "single",
    chapter_id: "chapter-3",
    chapter: "第三章",
    content: "第三题：末题边界。",
    options: ["丙", "丁"],
  },
] as const;

async function newMobilePage(browser: Browser, baseURL: string | undefined, reducedMotion: "reduce" | "no-preference" = "no-preference") {
  const context = await browser.newContext({
    baseURL,
    viewport: { width: 390, height: 844 },
    hasTouch: true,
    isMobile: true,
    reducedMotion,
  });
  return { context, page: await context.newPage() };
}

async function mockPractice(page: Page, firstContent?: string) {
  let answerCalls = 0;
  const answerKeys: string[] = [];
  await page.route("**/api/v1/practice/catalog", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        banks: [{
          bank_id: bankID,
          bank_version_id: bankVersionID,
          name: "移动练习题库",
          question_count: 3,
          available: true,
          chapters: questions.map((question) => ({ id: question.chapter_id, name: question.chapter })),
        }],
        request_id: "req_swipe_catalog",
      }),
    })
  );
  await page.route("**/api/v1/practice/sessions", (route) =>
    route.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_swipe_session",
        data: {
          session_id: sessionID,
          bank_id: bankID,
          bank_version_id: bankVersionID,
          mode: "random",
          excluded_unavailable_count: 0,
          questions: firstContent ? questions.map((item, index) => index === 0 ? { ...item, content: firstContent } : item) : questions,
        },
      }),
    })
  );
  await page.route(`**/api/v1/practice/sessions/${sessionID}/answers`, async (route) => {
    answerCalls += 1;
    answerKeys.push((await route.request().headerValue("idempotency-key")) ?? "");
    if (answerCalls === 1) {
      await route.fulfill({
        status: 503,
        contentType: "application/json",
        body: JSON.stringify({ error: "practice_commands_unavailable", request_id: "req_swipe_retry" }),
      });
      return;
    }
    await route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_swipe_answer",
        data: {
          question_id: questions[0].question_id,
          question_version_id: questions[0].question_version_id,
          correct: true,
          replayed: false,
          expected_answer: 0,
          analysis: "服务端保留的第一题解析。",
        },
      }),
    });
  });
  return { answerKeys, answerCalls: () => answerCalls };
}

async function startPractice(page: Page) {
  await page.goto(`/practice/quiz?bank_id=${bankID}&bank_version_id=${bankVersionID}`);
  await page.getByLabel("题数 / COUNT").fill("3");
  await page.getByTestId("practice-session-start").click();
  await expect(page.getByRole("heading", { name: questions[0].content })).toBeVisible();
}

async function touchGesture(page: Page, selector: string, deltaX: number, deltaY: number) {
  await touchPath(page, selector, [{ x: deltaX, y: deltaY }]);
}

async function touchPath(page: Page, selector: string, points: Array<{ x: number; y: number }>) {
  const target = selector.includes("practice-question-card") ? page.locator(selector) : page.getByTestId("practice-question-card").locator(selector);
  await target.evaluate((element, delta) => {
    const dispatch = (type: string, x: number, y: number) => {
      element.dispatchEvent(new PointerEvent(type, {
        bubbles: true, cancelable: true, pointerId: 1, pointerType: "touch",
        isPrimary: true, clientX: x, clientY: y,
      }));
    };
    dispatch("pointerdown", 250, 320);
    // Cross the intent threshold before following the rest of the drag.
    const first = delta[0] ?? { x: 0, y: 0 };
    dispatch("pointermove", 250 + first.x * 0.2, 320 + first.y * 0.2);
    for (const point of delta) dispatch("pointermove", 250 + point.x, 320 + point.y);
    const end = delta.at(-1) ?? { x: 0, y: 0 };
    dispatch("pointerup", 250 + end.x, 320 + end.y);
  }, points);
}

test("390px touch swipe navigates without losing drafts, retry identity, or server results", async ({ browser, baseURL }) => {
  const { context, page } = await newMobilePage(browser, baseURL);
  const commands = await mockPractice(page);
  await startPractice(page);
  const card = "[data-testid='practice-question-card']";

  await page.getByRole("button", { name: /甲/ }).click();
  await page.getByRole("button", { name: "确认", exact: true }).click();
  await expect(page.getByRole("button", { name: "重试提交" })).toBeVisible();

  await touchGesture(page, card, -110, 8);
  await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();
  await page.getByLabel("填写答案").fill("保留这份草稿");
  await touchGesture(page, card, 6, 2);
  await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();
  await touchGesture(page, card, 12, 140);
  await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();
  // Vertical lock never hijacks scroll even if a vertical swipe curves horizontally later.
  await touchPath(page, card, [{ x: 4, y: 20 }, { x: 140, y: 80 }]);
  await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();
  await touchGesture(page, "input[aria-label='填写答案']", -120, 4);
  await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();

  await touchGesture(page, card, 110, 5);
  await expect(page.getByRole("heading", { name: questions[0].content })).toBeVisible();
  await expect(page.getByRole("button", { name: "重试提交" })).toBeVisible();
  await page.getByRole("button", { name: "重试提交" }).click();
  await expect(page.getByText("服务端保留的第一题解析。")).toBeVisible();
  expect(commands.answerCalls()).toBe(2);
  expect(commands.answerKeys[0]).toBeTruthy();
  expect(commands.answerKeys[1]).toBe(commands.answerKeys[0]);

  await page.getByRole("button", { name: "下一道题" }).click();
  await expect(page.getByLabel("填写答案")).toHaveValue("保留这份草稿");
  await expect(page.getByRole("button", { name: "下一道题" })).toBeFocused();
  await page.getByLabel("填写答案").press("ArrowRight");
  await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();
  await page.getByRole("heading", { name: questions[1].content }).click();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("heading", { name: questions[2].content })).toBeVisible();
  await touchGesture(page, card, -120, 2);
  await expect(page.getByRole("heading", { name: questions[2].content })).toBeVisible();
  await page.keyboard.press("ArrowLeft");
  await page.getByRole("button", { name: "上一道题" }).click();
  await expect(page.getByText("服务端保留的第一题解析。")).toBeVisible();
  await touchGesture(page, card, 120, 3);
  await expect(page.getByRole("heading", { name: questions[0].content })).toBeVisible();
  expect(commands.answerCalls()).toBe(2);

  // 上一题 / 下一题是一组有名字的按钮，读屏读得出「题目导航」。
  await expect(page.getByRole("group", { name: "题目导航" })).toBeVisible();
  // 纠错入口是文字按钮，点击区同样撑到 44px 高（DESIGN_SYSTEM §13）。
  const feedbackToggleBox = await page.getByRole("button", { name: "这道题有问题？提交纠错 +" }).boundingBox();
  expect(feedbackToggleBox?.height ?? 0).toBeGreaterThanOrEqual(44);
  await page.getByRole("button", { name: "这道题有问题？提交纠错 +" }).click();
  const correction = page.getByTestId("practice-question-card").locator("[data-feedback] textarea");
  await correction.fill("移动端纠错输入保持可用");
  await touchGesture(page, "[data-feedback] textarea", -120, 3);
  await expect(correction).toHaveValue("移动端纠错输入保持可用");

  const favorite = page.getByRole("button", { name: "登录后收藏" });
  await expect(favorite).toBeEnabled();
  // 收藏和纠错里有边框的按钮本身做到 44px 高（DESIGN_SYSTEM §13）。
  for (const name of [
    "登录后收藏",
    "答案有误",
    "修改 / 补充解析",
    "题干 / 选项有误",
    "缺图 / 公式异常",
    "其他 / 内容过时",
    "提交纠错",
  ]) {
    await expect(page.getByRole("button", { name, exact: true }), name).toHaveCSS("min-height", "44px");
  }

  const width = await page.evaluate(() => ({ client: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth }));
  expect(width.scroll).toBeLessThanOrEqual(width.client + 1);
  await favorite.click();
  await expect(page).toHaveURL(/\/api\/v1\/auth\/login\?return_to=/);
  await context.close();
});

test("reduced motion reaches the same swipe destination while mouse drag does nothing", async ({ browser, baseURL }) => {
  const { context, page } = await newMobilePage(browser, baseURL, "reduce");
  await mockPractice(page);
  await startPractice(page);
  const card = page.getByTestId("practice-question-card");

  const box = await card.boundingBox();
  if (!box) throw new Error("question card is not visible");
  await page.mouse.move(box.x + box.width - 30, box.y + 100);
  await page.mouse.down();
  await page.mouse.move(box.x + 30, box.y + 104);
  await page.mouse.up();
  await expect(page.getByRole("heading", { name: questions[0].content })).toBeVisible();

  await touchGesture(page, "[data-testid='practice-question-card']", -120, 4);
  await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();
  await context.close();
});

test("runtime reduced motion survives viewport changes and restores normal swipe animation", async ({ browser, browserName, baseURL }) => {
  test.skip(browserName !== "chromium", "CDP supplies real touchscreen input in Chromium");
  const { context, page } = await newMobilePage(browser, baseURL);
  await page.setViewportSize({ width: 1366, height: 844 });
  await mockPractice(page);
  await startPractice(page);
  const session = await context.newCDPSession(page);
  const track = page.getByTestId("practice-question-track");
  const settleFrames = () => page.evaluate(() => new Promise<void>((resolve) => {
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
  }));
  const swipeAndSampleAnimations = async () => {
    const card = page.getByTestId("practice-question-card");
    const stem = card.getByRole("heading");
    await stem.scrollIntoViewIfNeeded();
    const cardBox = (await card.boundingBox())!;
    const stemBox = (await stem.boundingBox())!;
    const x = cardBox.x + cardBox.width - 30;
    const y = stemBox.y + 12;
    await session.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y }] });
    for (const offset of [20, 70, 120]) {
      await session.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: x - offset, y }] });
    }
    const samples = await track.evaluateHandle((element) => {
      const frames: number[][] = [];
      const sample = () => {
        frames.push(element.getAnimations().flatMap((animation) => {
          const duration = animation.effect?.getTiming().duration;
          return animation.playState === "running" && typeof duration === "number" && duration > 0 ? [duration] : [];
        }));
        if (frames.length < 20) requestAnimationFrame(sample);
      };
      document.addEventListener("touchend", () => requestAnimationFrame(sample), { once: true });
      return frames;
    });
    await session.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await expect.poll(() => samples.evaluate((frames) => frames.length)).toBe(20);
    const durations = (await samples.jsonValue()).flat();
    await samples.dispose();
    return durations;
  };

  await page.emulateMedia({ reducedMotion: "reduce" });
  await settleFrames();
  await page.setViewportSize({ width: 390, height: 844 });
  await settleFrames();
  const reducedDurations = await swipeAndSampleAnimations();
  await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();
  expect(reducedDurations).toEqual([]);

  await page.emulateMedia({ reducedMotion: "no-preference" });
  await settleFrames();
  await page.setViewportSize({ width: 1366, height: 844 });
  await settleFrames();
  await page.setViewportSize({ width: 390, height: 844 });
  await settleFrames();
  const normalDurations = await swipeAndSampleAnimations();
  await expect(page.getByRole("heading", { name: questions[2].content })).toBeVisible();
  expect(normalDurations).toContain(220);
  await context.close();
});

test("real mobile touch follows the finger 1:1, supports flick/snap-back/rubber-band, suppresses clicks, and yields to wide code & KaTeX", async ({ browser, browserName, baseURL }, testInfo) => {
  test.skip(browserName !== "chromium", "CDP supplies real touchscreen input in Chromium");
  const { context, page } = await newMobilePage(browser, baseURL);
  await mockPractice(
    page,
    `阅读下面公式与代码：\n\n$$${"x_i+".repeat(24)}x_{25}=\\sum_{k=1}^{n}a_k$$\n\n\`\`\`java\nList<String> list = new ArrayList<>();\n  list.add("a very long value that extends beyond the mobile code viewport");\n\`\`\``
  );
  await page.goto(`/practice/quiz?bank_id=${bankID}&bank_version_id=${bankVersionID}`);
  await page.getByLabel("题数 / COUNT").fill("3");
  await page.getByTestId("practice-session-start").click();

  const card = page.getByTestId("practice-question-card");
  const track = page.getByTestId("practice-question-track");
  const code = card.locator("pre");
  const formula = card.locator(".question-display");
  await expect(code).toContainText("List<String>");
  await expect(code).toHaveCSS("font-size", "14px");
  await expect(card.locator(".hljs-keyword")).not.toHaveCount(0);
  await expect(formula).toBeVisible();
  expect(await formula.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
  await page.screenshot({ path: testInfo.outputPath("markdown-mobile.png"), fullPage: true });

  await code.focus();
  await code.press("ArrowRight");
  await expect(page.getByRole("heading", { name: questions[1].content })).toHaveCount(0);
  await code.evaluate((element) => { element.scrollLeft = 0; element.blur(); });

  const session = await context.newCDPSession(page);
  const touch = async (type: "touchStart" | "touchMove" | "touchEnd", x: number, y: number) => {
    await session.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x, y }] });
  };

  // 1. Wide code block scrolls horizontally without changing question.
  await code.scrollIntoViewIfNeeded();
  const codeBox = (await code.boundingBox())!;
  const codeX = codeBox.x + codeBox.width - 24;
  const codeY = codeBox.y + 30;
  await touch("touchStart", codeX, codeY);
  for (let offset = 15; offset <= 135; offset += 15) await touch("touchMove", codeX - offset, codeY);
  await touch("touchEnd", codeX - 135, codeY);
  await expect.poll(() => code.evaluate((el) => el.scrollLeft)).toBeGreaterThan(40);
  await expect(page.getByRole("heading", { name: questions[1].content })).toHaveCount(0);

  // 2. Wide KaTeX display formula scrolls horizontally without changing question.
  await formula.scrollIntoViewIfNeeded();
  const formulaBox = (await formula.boundingBox())!;
  const formulaX = formulaBox.x + formulaBox.width - 24;
  const formulaY = formulaBox.y + formulaBox.height / 2;
  await touch("touchStart", formulaX, formulaY);
  for (let offset = 15; offset <= 135; offset += 15) await touch("touchMove", formulaX - offset, formulaY);
  await touch("touchEnd", formulaX - 135, formulaY);
  await expect.poll(() => formula.evaluate((el) => el.scrollLeft)).toBeGreaterThan(40);
  await expect(page.getByRole("heading", { name: questions[1].content })).toHaveCount(0);

  // 3. First-question right-drag applies bounded rubber-band resistance (~0.25x) and bounces back.
  const stem = card.getByRole("heading");
  await stem.scrollIntoViewIfNeeded();
  const stemBox = (await stem.boundingBox())!;
  const beforeStart = (await card.boundingBox())!;
  const rbX = beforeStart.x + 40;
  const rbY = stemBox.y + 12;
  await touch("touchStart", rbX, rbY);
  await touch("touchMove", rbX + 20, rbY);
  await touch("touchMove", rbX + 120, rbY);
  const rbOffset = await track.evaluate((el) => new DOMMatrixReadOnly(getComputedStyle(el).transform).m41);
  expect(rbOffset).toBeGreaterThan(20);
  expect(rbOffset).toBeLessThanOrEqual(40);
  await touch("touchEnd", rbX + 120, rbY);
  await expect.poll(async () => Math.abs(await track.evaluate((el) => new DOMMatrixReadOnly(getComputedStyle(el).transform).m41))).toBeLessThan(1);
  await expect(page.getByRole("heading", { name: questions[1].content })).toHaveCount(0);

  // 4. Slow sub-threshold drag starting on an option button follows finger, snaps back, and suppresses click!
  const optionA = card.getByRole("button", { name: /甲/ });
  await optionA.scrollIntoViewIfNeeded();
  const optBox = (await optionA.boundingBox())!;
  const optStartX = optBox.x + optBox.width - 30;
  const optStartY = optBox.y + optBox.height / 2;
  await touch("touchStart", optStartX, optStartY);
  await touch("touchMove", optStartX - 18, optStartY);
  await page.waitForTimeout(80);
  await touch("touchMove", optStartX - 42, optStartY);
  await page.waitForTimeout(140);
  const midSnapOffset = await track.evaluate((el) => new DOMMatrixReadOnly(getComputedStyle(el).transform).m41);
  expect(midSnapOffset).toBeLessThan(-35);
  expect(midSnapOffset).toBeGreaterThan(-50);
  await touch("touchEnd", optStartX - 42, optStartY);
  await expect.poll(async () => Math.abs(await track.evaluate((el) => new DOMMatrixReadOnly(getComputedStyle(el).transform).m41))).toBeLessThan(1);
  // Confirm button remains disabled: dragging on Option A must NOT select Option A.
  await expect(page.getByRole("button", { name: "确认", exact: true })).toBeDisabled();
  await expect(page.getByRole("heading", { name: questions[1].content })).toHaveCount(0);

  // 5. Real-time 1:1 follow during drag past threshold navigates to Q2 smoothly.
  await stem.scrollIntoViewIfNeeded();
  const before = (await card.boundingBox())!;
  const dragX = before.x + before.width - 30;
  const dragY = (await stem.boundingBox())!.y + 12;
  await touch("touchStart", dragX, dragY);
  await touch("touchMove", dragX - 20, dragY);
  await touch("touchMove", dragX - 70, dragY);
  await touch("touchMove", dragX - 120, dragY);
  await expect.poll(async () => (await card.boundingBox())!.x).toBeLessThan(before.x - 100);
  await touch("touchEnd", dragX - 120, dragY);
  await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();

  // 6. Fast flick (short distance ~42px, high speed) navigates to Q3.
  const q2Card = page.getByTestId("practice-question-card");
  const q2Heading = q2Card.getByRole("heading");
  const q2Box = (await q2Card.boundingBox())!;
  const flickX = q2Box.x + q2Box.width - 35;
  const flickY = (await q2Heading.boundingBox())!.y + 12;
  await touch("touchStart", flickX, flickY);
  await touch("touchMove", flickX - 16, flickY);
  await touch("touchMove", flickX - 44, flickY);
  await touch("touchEnd", flickX - 44, flickY);
  await expect(page.getByRole("heading", { name: questions[2].content })).toBeVisible();

  // 7. Return via button and confirm no horizontal page overflow.
  await page.getByRole("button", { name: "上一道题" }).click();
  await page.getByRole("button", { name: "上一道题" }).click();
  await expect(page.getByTestId("practice-question-card").locator("pre")).toBeVisible();
  const width = await page.evaluate(() => ({ client: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth }));
  expect(width.scroll).toBeLessThanOrEqual(width.client + 1);
  await context.close();
});

test("a two-finger pinch cancels navigation before and after horizontal intent locks", async ({ browser, browserName, baseURL }) => {
  test.skip(browserName !== "chromium", "CDP supplies genuine simultaneous touchscreen contacts");
  const { context, page } = await newMobilePage(browser, baseURL);
  await mockPractice(page);
  await startPractice(page);
  const session = await context.newCDPSession(page);
  const send = (type: "touchStart" | "touchMove" | "touchEnd", points: { x: number; y: number; id: number }[]) =>
    session.send("Input.dispatchTouchEvent", { type, touchPoints: points });

  for (const { initialDrag, secondX } of [
    { initialDrag: 0, secondX: 80 },
    { initialDrag: 60, secondX: 80 },
    { initialDrag: 0, secondX: 10 },
  ]) {
    const stem = page.getByTestId("practice-question-card").getByRole("heading");
    await stem.scrollIntoViewIfNeeded();
    const y = (await stem.boundingBox())!.y + 15;
    await send("touchStart", [{ x: 270, y, id: 1 }]);
    if (initialDrag) {
      await send("touchMove", [{ x: 245, y, id: 1 }]);
      await send("touchMove", [{ x: 210, y, id: 1 }]);
    }
    await send("touchStart", [{ x: 270 - initialDrag, y, id: 1 }, { x: secondX, y, id: 2 }]);
    for (let step = 1; step <= 4; step++) {
      await send("touchMove", [{ x: 270 - initialDrag - step * (initialDrag ? 20 : 35), y, id: 1 }, { x: secondX + step * 7.5, y, id: 2 }]);
    }
    await send("touchEnd", []);
    await expect(page.getByRole("heading", { name: questions[0].content })).toBeVisible();
    // The next fresh one-finger gesture remains usable after cancellation.
    await touchGesture(page, "[data-testid='practice-question-card']", -120, 4);
    await expect(page.getByRole("heading", { name: questions[1].content })).toBeVisible();
    await page.getByRole("button", { name: "上一道题" }).click();
  }
  await context.close();
});
