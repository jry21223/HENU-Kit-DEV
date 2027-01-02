import { expect, test, type Page } from "@playwright/test";
import { mkdirSync } from "node:fs";
import path from "node:path";
import { contrastViolations } from "./support/color-contrast";
import { expectTouchTargets } from "./support/touch-targets";

async function expectCardContrast(page: Page) {
  const styleHandle = await page.addStyleTag({
    content: `
      *, *::before, *::after { background-image: none !important; }
      [aria-hidden="true"] { visibility: hidden !important; }
    `,
  });
  try {
    expect(await contrastViolations(page, '[data-testid="practice-question-card"]')).toEqual([]);
  } finally {
    await styleHandle.evaluate((el) => el.parentNode?.removeChild(el));
  }
}

const bankID = "33333333-3333-4333-8333-333333333333";
const bankVersionID = "44444444-4444-4444-8444-444444444444";
const sessionID = "22222222-2222-4222-8222-222222222222";
const q3BlankID = "55555555-5555-4555-8555-555555555551";
const q3BlankVerID = "66666666-6666-4666-8666-666666666661";
const q15BlankID = "55555555-5555-4555-8555-555555555552";
const q15BlankVerID = "66666666-6666-4666-8666-666666666662";
const q1BlankID = "55555555-5555-4555-8555-555555555553";
const q1BlankVerID = "66666666-6666-4666-8666-666666666663";

const screenshotDir = process.env.BLANK_UX_SCREENSHOT_DIR ?? "";

async function saveShot(page: Page, name: string) {
  if (!screenshotDir) return;
  mkdirSync(screenshotDir, { recursive: true });
  // Wait for GSAP wrong-answer shake / explanation height reveal to settle before capturing.
  await page.waitForFunction(() => {
    const card = document.querySelector('[data-testid="practice-question-card"]');
    if (!card) return true;
    const transform = getComputedStyle(card).transform;
    if (transform && transform !== "none" && transform !== "matrix(1, 0, 0, 1, 0, 0)") return false;
    const verdict = card.querySelector('[data-testid="practice-verdict"]');
    if (verdict && verdict.textContent?.trim()) {
      const explain = Array.from(card.querySelectorAll("div")).find((el) =>
        el.textContent?.includes("解析 / EXPLAIN")
      );
      if (explain && explain.getBoundingClientRect().height < 40) return false;
    }
    return true;
  });
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.screenshot({ path: path.join(screenshotDir, name), fullPage: true, animations: "disabled" });
}

type MockQuestion = {
  question_id: string;
  question_version_id: string;
  type: "blank";
  chapter_id: string;
  chapter: string;
  content: string;
  blank_count: number;
  blank_input_mode: "code" | "text";
};

const PYTHON_3_BLANK: MockQuestion = {
  question_id: q3BlankID,
  question_version_id: q3BlankVerID,
  type: "blank",
  chapter_id: "ch-03",
  chapter: "第3章 函数（4）",
  content: [
    "以下代码运行结果为：",
    "func2中的a= [填空1]",
    "func1中的a= [填空2]",
    "[填空3]",
    "```python",
    "def func0():",
    "    a = 10",
    "    def func1():",
    "        a = 100",
    "        def func2():",
    "            nonlocal a",
    "            a = 1000",
    '            print("func2中的a=", a)',
    "        func2()",
    '        print("func1中的a=", a)',
    "    func1()",
    "    print(a)",
    "func0()",
    "```",
    "请按空格编号顺序作答，各答案之间用英文分号（;）分隔。",
  ].join("\n"),
  blank_count: 3,
  blank_input_mode: "code",
};

const NETWORK_15_BLANK: MockQuestion = {
  question_id: q15BlankID,
  question_version_id: q15BlankVerID,
  type: "blank",
  chapter_id: "ch-04",
  chapter: "第4章 网络层",
  content:
    "请依次补全路由表与子网掩码的 15 处关键参数：[填空1]–[填空15]。\n请按空格编号顺序作答，各答案之间用英文分号（;）分隔。",
  blank_count: 15,
  blank_input_mode: "text",
};

const NETWORK_15_EXPECTED = [
  "255.255.255.0",
  "/24",
  "192.168.1.0",
  "192.168.1.1",
  "192.168.1.254",
  "192.168.1.255",
  "254",
  "0.0.0.0",
  "GE0/0",
  "GE0/1",
  "10.0.0.1",
  "10.0.0.2",
  "OSPF",
  "Area 0",
  "64",
];

function build15BlankResult(userAnswer: unknown) {
  const userSlots = Array.isArray(userAnswer)
    ? userAnswer.map((item) => (typeof item === "string" ? item : ""))
    : [];
  const blank_results = NETWORK_15_EXPECTED.map((expected, index) => {
    const user_value = userSlots[index] ?? "";
    return {
      index: index + 1,
      user_value,
      correct: user_value.trim() === expected,
      expected_value: expected,
    };
  });
  return {
    question_id: q15BlankID,
    question_version_id: q15BlankVerID,
    correct: blank_results.every((item) => item.correct),
    replayed: false,
    expected_answer: [NETWORK_15_EXPECTED.join(";")],
    analysis: "按前缀长度 /24 计算子网掩码、网络号、可用主机范围与默认路由出口。",
    blank_results,
  };
}

const PYTHON_SINGLE_BLANK: MockQuestion = {
  question_id: q1BlankID,
  question_version_id: q1BlankVerID,
  type: "blank",
  chapter_id: "ch-04",
  chapter: "第4章 Python面向对象",
  content:
    "直接使用 `@property` 装饰器可以定义 getter，如需为属性 `score` 定义 setter，需要用到的装饰器是 [填空1]。",
  blank_count: 1,
  blank_input_mode: "code",
};

async function openBlankSession(
  page: Page,
  questions: MockQuestion[],
  viewport: { width: number; height: number },
  onSubmitAnswer: (payload: { question_id: string; answer: unknown }) => Record<string, unknown>
) {
  const submittedPayloads: Array<{ question_id: string; answer: unknown }> = [];
  await page.route("**/api/v1/practice/catalog", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        banks: [
          {
            bank_id: bankID,
            bank_version_id: bankVersionID,
            name: "Python 开发与应用",
            question_count: 15,
            available: true,
            chapters: [{ id: "ch-03", name: "第3章 函数（4）" }],
          },
        ],
        request_id: "req_blank_catalog",
      }),
    })
  );
  await page.route("**/api/v1/practice/sessions", (route) =>
    route.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_blank_session",
        data: {
          session_id: sessionID,
          bank_id: bankID,
          bank_version_id: bankVersionID,
          mode: "random",
          excluded_unavailable_count: 0,
          questions,
        },
      }),
    })
  );
  await page.route(`**/api/v1/practice/sessions/${sessionID}/answers`, async (route) => {
    const raw = route.request().postDataJSON() as { question_id: string; answer: unknown };
    submittedPayloads.push(raw);
    await route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_blank_answer",
        data: onSubmitAnswer(raw),
      }),
    });
  });

  await page.setViewportSize(viewport);
  await page.goto(`/practice/quiz?bank_id=${bankID}&bank_version_id=${bankVersionID}`);
  await page.getByLabel("题数 / COUNT").fill(String(questions.length));
  await page.getByTestId("practice-session-start").click();
  await expect(page.getByTestId("practice-question-card")).toBeVisible();
  return submittedPayloads;
}

test("desktop 1440px: 3-blank Python question strips semicolon hint, advances on Enter, splits paste, and renders Swiss proofread table", async ({
  page,
}) => {
  const submitted = await openBlankSession(
    page,
    [PYTHON_3_BLANK, NETWORK_15_BLANK, PYTHON_SINGLE_BLANK],
    { width: 1440, height: 900 },
    (payload) => {
      if (payload.question_id === q3BlankID) {
        return {
          question_id: q3BlankID,
          question_version_id: q3BlankVerID,
          correct: false,
          replayed: false,
          expected_answer: ["1000;1000;10", "func2中的a= 1000;func1中的a= 1000;10"],
          analysis: "func2 中的 nonlocal a 修改的是 func1 中的局部变量 a。",
          blank_results: [
            { index: 1, user_value: "1000", correct: true, expected_value: "1000" },
            { index: 2, user_value: "100", correct: false, expected_value: "1000" },
            { index: 3, user_value: "10", correct: true, expected_value: "10" },
          ],
        };
      }
      if (payload.question_id === q15BlankID) {
        return build15BlankResult(payload.answer);
      }
      return {
        question_id: payload.question_id,
        question_version_id: q1BlankVerID,
        correct: true,
        replayed: false,
        expected_answer: "@score.setter",
        analysis: "使用 @属性名.setter 定义 setter。",
        blank_results: [
          { index: 1, user_value: "@score.setter", correct: true, expected_value: "@score.setter" },
        ],
      };
    }
  );

  const card = page.getByTestId("practice-question-card");
  // Legacy manual semicolon boilerplate and verbose helper prose are absent.
  await expect(card).not.toContainText("英文分号");
  await expect(card).not.toContainText("按 Enter 跳转");

  const blank1 = card.getByLabel("空 01", { exact: true });
  const blank2 = card.getByLabel("空 02", { exact: true });
  const blank3 = card.getByLabel("空 03", { exact: true });

  await expect(blank1).toBeVisible();
  await expect(blank2).toBeVisible();
  await expect(blank3).toBeVisible();

  await expect(blank1).toHaveAttribute("autocapitalize", "none");
  await expect(blank1).toHaveAttribute("autocorrect", "off");
  await expect(blank1).toHaveAttribute("spellcheck", "false");
  await expect(blank1).toHaveAttribute("enterkeyhint", "next");
  await expect(blank3).toHaveAttribute("enterkeyhint", "done");

  // Smart paste splitting across slots with fullwidth semicolons.
  await blank1.focus();
  await blank1.evaluate((el) => {
    const dt = new DataTransfer();
    dt.setData("text/plain", "1000；100；10");
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  });
  await expect(blank1).toHaveValue("1000");
  await expect(blank2).toHaveValue("100");
  await expect(blank3).toHaveValue("10");
  await expect(card.getByRole("button", { name: "确认", exact: true })).toBeEnabled();

  await saveShot(page, "desktop-1440-multi-blank-input.png");
  await expectCardContrast(page);

  // Clear blank 2 & 3, verify Enter skips to next unfilled blank and submits on last blank.
  await blank2.fill("");
  await blank3.fill("");
  await blank1.focus();
  await blank1.press("Enter");
  await expect(blank2).toBeFocused();
  await blank2.fill("100");
  await blank2.press("Enter");
  await expect(blank3).toBeFocused();
  await blank3.fill("10");
  await blank3.press("Enter");

  await expect(card.getByTestId("practice-verdict")).toContainText("回答错误");
  expect(submitted).toHaveLength(1);
  expect(submitted[0].answer).toEqual(["1000", "100", "10"]);

  // Per-blank hairline proofread table renders ✓ / ✗ with expected values and zero raw semicolon dump.
  await expect(card.getByTestId("blank-result-1")).toContainText("正确");
  await expect(card.getByTestId("blank-result-2")).toContainText("错误");
  await expect(card.getByTestId("blank-result-2")).toContainText("1000");
  await expect(card.getByTestId("blank-result-3")).toContainText("正确");
  await expect(card).not.toContainText("其他可接受参考答案");
  await expect(card).not.toContainText("1000;1000;10");

  await saveShot(page, "desktop-1440-multi-blank-feedback.png");
  await expectCardContrast(page);

  // Next question: 15-blank compact Swiss grid input and feedback.
  await card.getByRole("button", { name: "下一题 →" }).click();
  await expect(card.getByTestId("multi-blank-group")).toHaveAttribute("data-blank-count", "15");
  const slot1 = card.getByLabel("空 01", { exact: true });
  const slot15 = card.getByLabel("空 15", { exact: true });
  await expect(slot15).toBeVisible();
  await expect(card).not.toContainText("英文分号");
  expect(await slot1.getAttribute("placeholder")).toBeNull();
  await slot1.focus();
  await saveShot(page, "desktop-1440-15-blank-input.png");
  await expectCardContrast(page);

  // Paste 15 answers (with 3 intentional mistakes) and submit to verify compact proofread grid.
  const fifteenAnswers = NETWORK_15_EXPECTED.map((val, index) => {
    if (index === 3) return "192.168.1.2";
    if (index === 7) return "";
    if (index === 12) return "RIP";
    return val;
  });
  await slot1.evaluate((el, text) => {
    const dt = new DataTransfer();
    dt.setData("text/plain", text);
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  }, fifteenAnswers.join(";"));
  await card.getByRole("button", { name: "确认", exact: true }).click();
  await expect(card.getByTestId("blank-results-comparison")).toBeVisible();
  await expect(card.getByTestId("blank-result-4")).toHaveAttribute("data-correct", "false");
  await expect(card.getByTestId("blank-result-4")).toContainText("192.168.1.1");
  await expect(card.getByTestId("blank-result-8")).toContainText("未填写");
  await expect(card.getByTestId("blank-result-13")).toContainText("OSPF");
  await expect(card).not.toContainText("255.255.255.0;/24");
  await saveShot(page, "desktop-1440-15-blank-feedback.png");
  await expectCardContrast(page);

  // Third question: single-blank input submits on Enter.
  await page.getByRole("button", { name: "第 3 题，未答" }).click();
  const singleInput = card.getByLabel("填写答案", { exact: true });
  await expect(singleInput).toHaveAttribute("enterkeyhint", "done");
  await singleInput.fill("@score.setter");
  await singleInput.press("Enter");
  await expect(card.getByTestId("practice-verdict")).toContainText("回答正确");
  expect(submitted[2].answer).toBe("@score.setter");
});

test("mobile 390px: multi-blank inputs and 15-blank compact grid satisfy touch targets and contrast", async ({
  page,
}) => {
  await openBlankSession(
    page,
    [PYTHON_3_BLANK, NETWORK_15_BLANK],
    { width: 390, height: 844 },
    (payload) => {
      if (payload.question_id === q15BlankID) {
        return build15BlankResult(payload.answer);
      }
      return {
        question_id: q3BlankID,
        question_version_id: q3BlankVerID,
        correct: false,
        replayed: false,
        expected_answer: ["1000;1000;10", "func2中的a= 1000;func1中的a= 1000;10"],
        analysis: "func2 中的 nonlocal a 修改外层 func1 的局部变量 a。",
        blank_results: [
          { index: 1, user_value: "1000", correct: true, expected_value: "1000" },
          { index: 2, user_value: "100", correct: false, expected_value: "1000" },
          { index: 3, user_value: "10", correct: true, expected_value: "10" },
        ],
      };
    }
  );

  const card = page.getByTestId("practice-question-card");
  await expect(card.getByLabel("空 01", { exact: true })).toBeVisible();
  await expectTouchTargets(page, "mobile 3-blank input", { within: '[data-testid="practice-question-card"]' });
  await saveShot(page, "mobile-390-multi-blank-input.png");
  await expectCardContrast(page);

  await card.getByLabel("空 01", { exact: true }).fill("1000");
  await card.getByLabel("空 02", { exact: true }).fill("100");
  await card.getByLabel("空 03", { exact: true }).fill("10");
  await card.getByRole("button", { name: "确认", exact: true }).click();
  await expect(card.getByTestId("blank-results-comparison")).toBeVisible();
  await expect(card).not.toContainText("其他可接受参考答案");
  await saveShot(page, "mobile-390-multi-blank-feedback.png");
  await expectCardContrast(page);

  // Verify 15-blank compact 2-column grid on mobile has zero horizontal overflow.
  await card.getByRole("button", { name: "下一题 →" }).click();
  const mobileSlot1 = card.getByLabel("空 01", { exact: true });
  await expect(card.getByLabel("空 15", { exact: true })).toBeVisible();
  const hasInputOverflow = await page.evaluate(
    () => document.documentElement.scrollWidth > document.documentElement.clientWidth
  );
  expect(hasInputOverflow).toBe(false);
  await expectTouchTargets(page, "mobile 15-blank grid", { within: '[data-testid="practice-question-card"]' });
  await mobileSlot1.focus();
  await saveShot(page, "mobile-390-15-blank-input.png");
  await expectCardContrast(page);

  const fifteenAnswers = NETWORK_15_EXPECTED.map((val, index) => {
    if (index === 3) return "192.168.1.2";
    if (index === 7) return "";
    if (index === 12) return "RIP";
    return val;
  });
  await mobileSlot1.evaluate((el, text) => {
    const dt = new DataTransfer();
    dt.setData("text/plain", text);
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  }, fifteenAnswers.join(";"));
  await card.getByRole("button", { name: "确认", exact: true }).click();
  await expect(card.getByTestId("blank-results-comparison")).toBeVisible();
  const hasFeedbackOverflow = await page.evaluate(
    () => document.documentElement.scrollWidth > document.documentElement.clientWidth
  );
  expect(hasFeedbackOverflow).toBe(false);
  await saveShot(page, "mobile-390-15-blank-feedback.png");
  await expectCardContrast(page);
});

test("收藏和多空题操作启用时不从禁用色渐变到可读色", async ({ page }) => {
  let finishSession!: () => void;
  const session = new Promise<void>((resolve) => { finishSession = resolve; });
  await page.route("**/api/v1/session", async (route) => {
    await session;
    await route.fulfill({ status: 401, json: {} });
  });
  await openBlankSession(page, [NETWORK_15_BLANK], { width: 390, height: 664 }, ({ answer }) =>
    build15BlankResult(answer)
  );

  const card = page.getByTestId("practice-question-card");
  const favorite = card.getByRole("button", { name: /收藏/ });
  const confirm = card.getByRole("button", { name: "确认", exact: true });
  await expect(favorite).toBeDisabled();
  await expect(confirm).toBeDisabled();

  // 从启用首帧开始记录。只在稳定后做 axe 检查会漏掉中间的低对比度帧。
  const transitions = await card.evaluateHandle((element) => {
    const colors: string[] = [];
    element.addEventListener("transitionrun", (event) => {
      const button = event.target;
      if (!(event instanceof TransitionEvent) || !(button instanceof HTMLButtonElement) || button.disabled) return;
      if (!/收藏|确认|查看结算/.test(button.textContent ?? "")) return;
      if (event.propertyName === "color" || event.propertyName === "background-color") {
        colors.push(`${button.textContent} ${event.propertyName}`);
      }
    });
    return colors;
  });
  finishSession();
  await expect(favorite).toBeEnabled();
  await card.getByLabel("空 01", { exact: true }).fill("255.255.255.0");
  await expect(confirm).toBeEnabled();
  await confirm.click();
  await expect(card.getByRole("button", { name: /查看结算/ })).toBeEnabled();
  await expectCardContrast(page);
  expect(await transitions.jsonValue()).toEqual([]);
});
