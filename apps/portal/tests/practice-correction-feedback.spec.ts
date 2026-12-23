import { expect, test, type Page } from "@playwright/test";
import { mockSignedInGateway } from "./support/gateway";

const bankID = "33333333-3333-4333-8333-333333333333";
const bankVersionID = "44444444-4444-4444-8444-444444444444";
const sessionID = "22222222-2222-4222-8222-222222222222";

const QUESTIONS = [
  {
    question_id: "55555555-5555-4555-8555-555555555551",
    question_version_id: "66666666-6666-4666-8666-666666666661",
    type: "single",
    chapter_id: "chapter-1",
    chapter: "高等数学",
    content: "当 $x \\to 0$ 时，极限 $\\lim_{x \\to 0} \\frac{\\sin x}{x}$ 的值为？",
    options: ["0", "1", "2", "不存在"],
  },
  {
    question_id: "55555555-5555-4555-8555-555555555552",
    question_version_id: "66666666-6666-4666-8666-666666666662",
    type: "multi",
    chapter_id: "chapter-1",
    chapter: "操作系统",
    content: "以下哪些调度算法可能导致进程饥饿？（多选）",
    options: ["最短作业优先（SJF）", "时间片轮转（RR）", "非抢占优先级调度", "先来先服务（FCFS）"],
  },
  {
    question_id: "55555555-5555-4555-8555-555555555553",
    question_version_id: "66666666-6666-4666-8666-666666666663",
    type: "judge",
    chapter_id: "chapter-1",
    chapter: "计算机网络",
    content: "TCP 三次握手的第三次报文可以携带应用层数据。",
  },
];

async function setupCorrectionQuiz(page: Page) {
  const submitted: Array<Record<string, unknown>> = [];
  let seq = 0;

  await mockSignedInGateway(page);
  await page.route("**/api/v1/practice/catalog", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        banks: [
          {
            bank_id: bankID,
            bank_version_id: bankVersionID,
            name: "计算机基础",
            question_count: 42,
            available: true,
            chapters: [{ id: "chapter-1", name: "第一章" }],
          },
        ],
        request_id: "req_correction_catalog",
      }),
    })
  );
  await page.route(`**/api/v1/practice/banks/${bankID}/favorites`, (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({ request_id: "req_fav", data: [] }),
    })
  );
  await page.route("**/api/v1/practice/sessions", (route) =>
    route.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_correction_session",
        data: {
          session_id: sessionID,
          bank_id: bankID,
          bank_version_id: bankVersionID,
          mode: "random",
          excluded_unavailable_count: 0,
          questions: QUESTIONS,
        },
      }),
    })
  );
  await page.route("**/api/v1/practice/feedback", (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    submitted.push(body);
    seq += 1;
    const id = `88888888-8888-4888-8888-88888888880${seq}`;
    return route.fulfill({
      status: 202,
      contentType: "application/json",
      body: JSON.stringify({
        request_id: `req_fb_${seq}`,
        data: {
          operation_id: `99999999-9999-4999-8999-99999999990${seq}`,
          state: "succeeded",
          idempotency_key: route.request().headers()["idempotency-key"] ?? "idem",
          request_id: `req_fb_${seq}`,
          resource_id: id,
        },
      }),
    });
  });
  await page.route("**/api/v1/practice/feedback/*/status", (route) => {
    const last = submitted[submitted.length - 1];
    const id = route.request().url().split("/feedback/")[1]?.split("/status")[0] ?? "";
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        request_id: "req_fb_status",
        data: {
          feedback_id: id,
          bank_id: bankID,
          question_id: last?.question_id ?? QUESTIONS[0].question_id,
          question_version_id: last?.question_version_id ?? QUESTIONS[0].question_version_id,
          category: last?.category ?? "wrong_answer",
          status: "pending",
          created_at: "2026-12-23T09:00:00Z",
          updated_at: "2026-12-23T09:00:00Z",
        },
      }),
    });
  });

  await page.goto(`/practice/quiz?bank_id=${bankID}&bank_version_id=${bankVersionID}`);
  await page.getByLabel("题数 / COUNT").fill("3");
  await page.getByTestId("practice-session-start").click();
  await expect(page.getByTestId("practice-question-card")).toBeVisible();

  return { submitted };
}

test("low-cognitive-load correction presets support 1-click answer, explanation fix, and zero-typing media/formula", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { submitted } = await setupCorrectionQuiz(page);

  const feedback = page.getByTestId("practice-question-card").locator("[data-feedback]");
  await feedback.getByRole("button", { name: "这道题有问题？提交纠错 +" }).click();

  // Clean Chinese heading and single-sentence footer; no legacy English prefix or "第 2 题".
  await expect(feedback).toContainText("题内纠错");
  await expect(feedback).not.toContainText("CORRECTION");
  await expect(feedback).toContainText("提交后自动关联本题，核实后同步更新。");
  await expect(feedback.locator("textarea")).not.toHaveAttribute("placeholder", /第 2 题/);

  // 1) Single-choice 答案有误: 1-click quick option B -> submit without typing.
  const quickGroup = feedback.getByRole("group", { name: "建议答案" });
  await quickGroup.getByRole("button", { name: "B", exact: true }).click();
  await feedback.getByRole("button", { name: "提交纠错", exact: true }).click();
  await expect(feedback).toContainText("反馈已提交，感谢你的建议！");
  await expect(feedback).toContainText("已受理");

  // 2) 修改 / 补充解析: dedicated placeholder + explanation submission.
  await feedback.getByRole("button", { name: "修改 / 补充解析", exact: true }).click();
  await expect(feedback.locator("textarea")).toHaveAttribute(
    "placeholder",
    "写出你建议的解析，或指出哪一步推导/公式有误（支持粘贴公式）"
  );
  await feedback.locator("textarea").fill("第一步可直接用等价无穷小 $\\sin x \\sim x$ 得出 1。");
  await feedback.getByRole("button", { name: "提交纠错", exact: true }).click();
  await expect(feedback).toContainText("反馈已提交，感谢你的建议！");

  // 3) 缺图 / 公式异常: zero-typing 1-click submit.
  await feedback.getByRole("button", { name: "缺图 / 公式异常", exact: true }).click();
  await expect(feedback.locator("textarea")).toHaveValue("");
  await feedback.getByRole("button", { name: "提交纠错", exact: true }).click();
  await expect(feedback).toContainText("反馈已提交，感谢你的建议！");

  // 4) Switch to question 2 (multi choice): pick C and A + optional note.
  await page.getByRole("button", { name: "第 2 题，未答", exact: true }).click();
  const feedback2 = page.getByTestId("practice-question-card").locator("[data-feedback]");
  await feedback2.getByRole("button", { name: "这道题有问题？提交纠错 +" }).click();
  await feedback2.getByRole("group", { name: "建议答案" }).getByRole("button", { name: "C", exact: true }).click();
  await feedback2.getByRole("group", { name: "建议答案" }).getByRole("button", { name: "A", exact: true }).click();
  await feedback2.locator("textarea").fill("SJF 和非抢占优先级调度都可能造成饥饿");
  await feedback2.getByRole("button", { name: "提交纠错", exact: true }).click();
  await expect(feedback2).toContainText("反馈已提交，感谢你的建议！");

  // 5) Switch to question 3 (judge): pick 正确 -> 1-click submit.
  await page.getByRole("button", { name: "第 3 题，未答", exact: true }).click();
  const feedback3 = page.getByTestId("practice-question-card").locator("[data-feedback]");
  await feedback3.getByRole("button", { name: "这道题有问题？提交纠错 +" }).click();
  await feedback3.getByRole("group", { name: "建议答案" }).getByRole("button", { name: "正确", exact: true }).click();
  await feedback3.getByRole("button", { name: "提交纠错", exact: true }).click();
  await expect(feedback3).toContainText("反馈已提交，感谢你的建议！");

  expect(submitted).toEqual([
    {
      bank_id: bankID,
      question_id: QUESTIONS[0].question_id,
      question_version_id: QUESTIONS[0].question_version_id,
      category: "wrong_answer",
      detail: "建议答案：B",
    },
    {
      bank_id: bankID,
      question_id: QUESTIONS[0].question_id,
      question_version_id: QUESTIONS[0].question_version_id,
      category: "explanation_issue",
      detail: "第一步可直接用等价无穷小 $\\sin x \\sim x$ 得出 1。",
    },
    {
      bank_id: bankID,
      question_id: QUESTIONS[0].question_id,
      question_version_id: QUESTIONS[0].question_version_id,
      category: "media_or_formula",
      detail: "题目缺图或公式显示异常",
    },
    {
      bank_id: bankID,
      question_id: QUESTIONS[1].question_id,
      question_version_id: QUESTIONS[1].question_version_id,
      category: "wrong_answer",
      detail: "建议答案：A、C\n说明：SJF 和非抢占优先级调度都可能造成饥饿",
    },
    {
      bank_id: bankID,
      question_id: QUESTIONS[2].question_id,
      question_version_id: QUESTIONS[2].question_version_id,
      category: "wrong_answer",
      detail: "建议答案：正确",
    },
  ]);
});

test("mobile 390px renders all 5 presets cleanly without wrap misalignment or horizontal overflow", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await setupCorrectionQuiz(page);

  const feedback = page.getByTestId("practice-question-card").locator("[data-feedback]");
  await feedback.getByRole("button", { name: "这道题有问题？提交纠错 +" }).click();

  const presetNames = [
    "答案有误",
    "修改 / 补充解析",
    "题干 / 选项有误",
    "缺图 / 公式异常",
    "其他 / 内容过时",
  ];
  for (const name of presetNames) {
    const button = feedback.getByRole("button", { name, exact: true });
    await expect(button).toBeVisible();
    const box = await button.boundingBox();
    expect(box, name).not.toBeNull();
    expect(box!.height, `${name} height >= 44px`).toBeGreaterThanOrEqual(44);
    expect(box!.height, `${name} stays single-line`).toBeLessThanOrEqual(52);
    expect(box!.x + box!.width, `${name} fits within 390px`).toBeLessThanOrEqual(390);
  }

  for (const label of ["A", "B", "C", "D"]) {
    const quickBtn = feedback.getByRole("group", { name: "建议答案" }).getByRole("button", { name: label, exact: true });
    const box = await quickBtn.boundingBox();
    expect(box, label).not.toBeNull();
    expect(box!.height).toBeGreaterThanOrEqual(44);
    expect(box!.width).toBeGreaterThanOrEqual(44);
  }

  const widths = await page.evaluate(() => ({
    client: document.documentElement.clientWidth,
    scroll: document.documentElement.scrollWidth,
  }));
  expect(widths.scroll).toBeLessThanOrEqual(widths.client + 1);
});
