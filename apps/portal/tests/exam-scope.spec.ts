import { expect, test } from "@playwright/test";
import { contrastViolations, revealTextBackgrounds } from "./support/color-contrast";
import { mockGatewayWithContent, VIEWPORTS, waitForHydration } from "./support/readability-routes";
import { expectTouchTargets } from "./support/touch-targets";
import { typographyViolations } from "./support/typography";

test.use({ contextOptions: { reducedMotion: "reduce" } });

test.beforeEach(async ({ page }) => {
  await mockGatewayWithContent(page);
});

test.describe("期末范围墙：学院分块三级交互", () => {
  test("一级学院墙 → 二级学院课程 → 三级课程详情 → 留白块预填 → 考期速查全链路", async ({
    page,
  }) => {
    // 1. 首页快捷入口进入一级学院墙
    await page.goto("/");
    await waitForHydration(page);
    const quickLink = page
      .getByRole("navigation", { name: "常用功能" })
      .getByRole("link", { name: "期末范围", exact: true });
    await expect(quickLink).toBeVisible();
    await quickLink.click();

    await expect(page).toHaveURL(/\/exam-scope$/);
    await expect(page).toHaveTitle("期末范围墙 | HENU Kit");
    await expect(page.getByRole("heading", { level: 1, name: "期末范围墙" })).toBeVisible();

    // 首屏干净呈现学院砖块：2 个实体块 + 4 个柔和留白块
    const wall = page.getByTestId("exam-scope-college-wall");
    await expect(wall).toBeVisible();
    await expect(page.getByTestId("college-brick-software-college")).toHaveAttribute(
      "data-brick-kind",
      "filled"
    );
    await expect(page.getByTestId("college-brick-public-general")).toHaveAttribute(
      "data-brick-kind",
      "filled"
    );
    await expect(page.getByTestId("college-brick-ai-college")).toHaveAttribute(
      "data-brick-kind",
      "blank"
    );

    // 考期速查默认收起，保证首屏 100% 属于学院墙
    await expect(page.locator("#exam-schedule-disclosure")).toHaveAttribute("aria-hidden", "true");

    // 2. 点开柔和留白块（人工智能学院）→ 投稿抽屉自动预填对应学院，顶部 Agent 提示词条同步带上学院上下文
    await page.getByTestId("college-brick-ai-college").click();
    const blankDialog = page.getByRole("dialog");
    await expect(blankDialog).toBeVisible();
    await expect(blankDialog.locator("#submit-college")).toHaveValue("人工智能学院");
    const agentBar = blankDialog.getByTestId("exam-scope-agent-prompt-bar");
    await expect(agentBar).toBeVisible();
    await agentBar.getByRole("button", { name: "预览" }).click();
    await expect(blankDialog.getByTestId("exam-scope-agent-prompt-text")).toContainText(
      "https://henukit.cn/mcp/library"
    );
    await expect(blankDialog.getByTestId("exam-scope-agent-prompt-text")).toContainText(
      "exam_scope_submit"
    );
    await expect(blankDialog.getByTestId("exam-scope-agent-prompt-text")).toContainText(
      "college：人工智能学院"
    );
    const copyAgentBtn = agentBar.getByRole("button", { name: "复制给 Agent 的 MCP 填写提示词" });
    await copyAgentBtn.click();
    await expect(copyAgentBtn).toHaveAttribute("data-copy-state", "copied");
    await blankDialog.getByRole("button", { name: "关闭窗口" }).click();
    await expect(blankDialog).toHaveCount(0);

    // 一级单行年级筛选栏：默认全部（17 门），切换到大一后动态更新学院砖块课程数
    const gradeBar = page.getByTestId("exam-scope-grade-filter");
    await expect(gradeBar).toBeVisible();
    await gradeBar.getByTestId("grade-filter-freshman").click();
    await expect(page).toHaveURL(/\/exam-scope\?grade=freshman$/);
    await expect(page.getByTestId("college-brick-public-general")).toContainText("5 门课程");
    await expect(page.getByTestId("college-brick-software-college")).toContainText("3 门课程");
    await gradeBar.getByTestId("grade-filter-all").click();
    await expect(page).toHaveURL(/\/exam-scope$/);

    // 3. 点开实体块：软件学院（二级视图按年级分段展示大一 / 大二）
    await page.getByTestId("college-brick-software-college").click();
    await expect(page).toHaveURL(/\/exam-scope\?college=software-college$/);
    await expect(page.getByRole("heading", { level: 1, name: "软件学院" })).toBeVisible();
    await expect(page.getByTestId("college-grade-group-freshman")).toBeVisible();
    await expect(page.getByTestId("college-grade-group-sophomore")).toBeVisible();
    await expect(page.getByTestId("course-item-data-structures")).toBeVisible();
    await expect(page.getByTestId("course-item-digital-logic")).toBeVisible();
    await expect(page.getByTestId("course-item-computer-networks")).toBeVisible();
    await expect(page.getByTestId("course-item-python-development")).toBeVisible();
    await expect(page.getByTestId("course-item-cpp-programming-basics")).toBeVisible();

    // 4. 点开数据结构（三级视图）
    await page.getByTestId("course-item-data-structures").click();
    await expect(page).toHaveURL(/\/exam-scope\?course=data-structures$/);
    const dsDetail = page.getByTestId("exam-scope-detail-data-structures");
    await expect(dsDetail).toBeVisible();
    await expect(dsDetail).toContainText("已核实");
    await expect(dsDetail).toContainText("Floyd");
    await expect(dsDetail.getByRole("link", { name: "查资料 →" })).toHaveAttribute(
      "href",
      `/library?q=${encodeURIComponent("数据结构")}`
    );
    await expect(dsDetail.getByRole("link", { name: "去刷题 →" })).toHaveAttribute(
      "href",
      "/practice?bank=data_structures"
    );

    // 返回二级 → 返回一级
    await page.getByTestId("back-to-college-btn").click();
    await expect(page.getByRole("heading", { level: 1, name: "软件学院" })).toBeVisible();
    await page.getByTestId("back-to-wall-btn").click();
    await expect(page.getByTestId("exam-scope-college-wall")).toBeVisible();

    // 5. 点开公共基础课 → 验证按年级分段 + 概率论双考期防混淆与混合推断 + 高数 A(一) 往年推断详情
    await page.getByTestId("college-brick-public-general").click();
    await expect(page.getByRole("heading", { level: 1, name: "公共基础课" })).toBeVisible();
    await expect(page.getByTestId("college-grade-group-freshman")).toBeVisible();
    await expect(page.getByTestId("college-grade-group-sophomore")).toBeVisible();
    await expect(page.getByTestId("college-grade-group-general")).toBeVisible();

    await page.getByTestId("course-item-advanced-math-a1").click();
    const mathDetail = page.getByTestId("exam-scope-detail-advanced-math-a1");
    await expect(mathDetail).toBeVisible();
    await expect(mathDetail.getByTestId("exam-scope-inferred-banner")).toContainText(
      "往年真题推断 · 仅供参考"
    );
    await expect(mathDetail.getByTestId("exam-scope-evidence-list")).toContainText(
      "推断依据（4 份往年真题）"
    );
    await page.getByTestId("back-to-college-btn").click();

    await page.getByTestId("course-item-probability-statistics-a").click();
    const probDetail = page.getByTestId("exam-scope-detail-probability-statistics-a");
    await expect(probDetail).toBeVisible();
    await expect(probDetail.getByTestId("exam-scope-mixed-inferred-badge")).toContainText(
      "题型据往年真题推断"
    );
    await expect(probDetail).toContainText("2027-01-10");
    await expect(probDetail).toContainText("2027-01-05");
    await expect(probDetail).toContainText("10:50–12:50");
    await expect(probDetail).toContainText("注意区分");
    await expect(probDetail).toContainText("仅供考期参考，考场座号与最终时间以教务系统为准");

    // 回到学院墙并展开考期速查（验证 17+5 = 22 场全部保留）
    await page.getByRole("button", { name: "回到学院墙" }).click();
    await page.getByRole("button", { name: /考期速查（2026-2027-1）/ }).click();
    await expect(page.locator("#exam-schedule-disclosure")).toHaveAttribute("aria-hidden", "false");

    const scheduleFilters = page.getByRole("group", { name: "按类别筛选考期" });
    await expect(scheduleFilters.getByRole("button", { name: "全部（22）" })).toBeVisible();
    await scheduleFilters.getByRole("button", { name: "公共必修课（17）" }).click();
    await expect(page.getByTestId("exam-schedule-group-public")).toBeVisible();
    await expect(page.getByTestId("exam-schedule-group-software_2025")).toHaveCount(0);

    await scheduleFilters.getByRole("button", { name: "软件学院 25 级（5）" }).click();
    await expect(page.getByTestId("exam-schedule-group-software_2025")).toBeVisible();
    await expect(
      page.getByTestId("exam-schedule-item-sw25-2027-01-10-probability")
    ).toContainText("勿与 1 月 5 日数学学院公共课混淆");

    // 从考期表点击「查看范围 →」直达三级课程详情
    await page
      .getByTestId("exam-schedule-item-sw25-2027-01-09-data-structures")
      .getByRole("link", { name: "查看范围 →" })
      .click();
    await expect(page.getByTestId("exam-scope-detail-data-structures")).toBeVisible();

    // 子站页脚入口（/library -> /exam-scope）与返回首页
    await page.goto("/library");
    await waitForHydration(page);
    await page.getByRole("contentinfo").last().getByRole("link", { name: "期末范围墙" }).click();
    await expect(page).toHaveURL(/\/exam-scope$/);
    await page.locator("header [data-back-link]").first().click();
    await expect(page).toHaveURL(/\/$/);
  });

  test("支持 ?course= / ?college= / ?submit= URL 直达兼容", async ({ page }) => {
    await page.goto("/exam-scope?course=probability-statistics-a");
    await waitForHydration(page);
    await expect(page.getByTestId("exam-scope-detail-probability-statistics-a")).toBeVisible();

    await page.goto("/exam-scope?college=software-college");
    await waitForHydration(page);
    await expect(page.getByTestId("college-course-list-software-college")).toBeVisible();

    await page.goto("/exam-scope?submit=data-structures");
    await waitForHydration(page);
    const dsDialog = page.getByRole("dialog");
    await expect(dsDialog).toBeVisible();
    await expect(dsDialog.locator("#submit-course")).toHaveValue("数据结构");
    await dsDialog.getByRole("button", { name: "预览" }).click();
    await expect(dsDialog.getByTestId("exam-scope-agent-prompt-text")).toContainText(
      "course_name：数据结构"
    );
    await expect(dsDialog.getByTestId("exam-scope-agent-prompt-text")).toContainText(
      "target_slug：data-structures"
    );

    await page.goto("/exam-scope?submit=python-development");
    await waitForHydration(page);
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();
    await expect(dialog.locator("#submit-course")).toHaveValue("Python 开发与应用");
  });

  test("投稿抽屉校验必填项、拦截手机号隐私并真实提交入待审核队列", async ({ page }) => {
    let postedBody: Record<string, unknown> | null = null;
    await page.route("**/api/v1/exam-scopes/submissions", async (route) => {
      if (route.request().method() === "POST") {
        postedBody = route.request().postDataJSON() as Record<string, unknown>;
        await route.fulfill({
          status: 201,
          contentType: "application/json",
          body: JSON.stringify({
            data: {
              submission_id: "33333333-3333-4333-8333-333333333333",
              status: "pending",
              submitted_at: "2026-12-26T06:30:00Z",
              wall_url: "https://henukit.cn/exam-scope",
              message: "已收到你的考试范围投稿，当前处于待人工核实状态。",
            },
            request_id: "req_pw_es_sub",
          }),
        });
        return;
      }
      await route.continue();
    });

    await page.goto("/exam-scope");
    await waitForHydration(page);

    await page.locator("header").getByRole("button", { name: "投稿 / 补充" }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();

    // 空提交触发校验
    await dialog.getByRole("button", { name: "提交待审核" }).click();
    await expect(dialog.getByText("请填写 2–40 字的课程名称。")).toBeVisible();
    await expect(dialog.getByText("请至少填写 10 字复习范围、重点章节或不考提示。")).toBeVisible();

    // 含手机号触发隐私拦截
    await dialog.getByLabel(/课程名称/).fill("操作系统");
    await dialog
      .getByLabel(/复习范围、重点章节或不考提示/)
      .fill("重点复习进程调度与死锁章节，有问题联系 13812345678 确认。");
    await dialog.getByRole("button", { name: "提交待审核" }).click();
    await expect(dialog.getByText(/包含疑似手机号/)).toBeVisible();
    expect(postedBody).toBeNull();

    // 移除隐私后提交
    await dialog
      .getByLabel(/复习范围、重点章节或不考提示/)
      .fill("重点复习进程调度、死锁处理、虚拟内存分页置换与文件系统章节。");
    await dialog.getByRole("button", { name: "提交待审核" }).click();

    const successResult = dialog.getByTestId("exam-scope-submit-success");
    await expect(successResult).toBeVisible();
    await expect(successResult).toContainText("已提交 · 待人工审核");
    expect(postedBody).toMatchObject({
      course_name: "操作系统",
      term: "2026-winter",
    });
  });

  for (const viewport of VIEWPORTS) {
    test(`/exam-scope 在 ${viewport.label}px 下无横向溢出、触控热区达标、排版合规且 Axe 对比度 0 违规`, async ({
      page,
    }) => {
      await page.setViewportSize({ width: viewport.width, height: viewport.height });
      await page.goto("/exam-scope");
      await waitForHydration(page);
      await expect(page.getByTestId("exam-scope-college-wall")).toBeVisible();

      const overflow = await page.evaluate(() => ({
        clientWidth: document.documentElement.clientWidth,
        scrollWidth: document.documentElement.scrollWidth,
      }));
      expect(overflow.scrollWidth, `overflow at ${viewport.label}px`).toBeLessThanOrEqual(
        overflow.clientWidth + 1
      );

      await expectTouchTargets(page, `/exam-scope (${viewport.label}px)`);
      expect(await typographyViolations(page), `/exam-scope (${viewport.label}px) 排版违规`).toEqual([]);

      await revealTextBackgrounds(page);
      expect(await contrastViolations(page), `/exam-scope (${viewport.label}px) 对比度违规`).toEqual([]);

      // 打开投稿抽屉同样验证无溢出、触控热区、排版与对比度
      await page.locator("header").getByRole("button", { name: "投稿 / 补充" }).click();
      await expect(page.getByRole("dialog")).toBeVisible();
      await expectTouchTargets(page, `/exam-scope 投稿抽屉 (${viewport.label}px)`, {
        within: "[role='dialog']",
      });
      expect(
        await typographyViolations(page),
        `/exam-scope 投稿抽屉 (${viewport.label}px) 排版违规`
      ).toEqual([]);
      expect(
        await contrastViolations(page, "[role='dialog']"),
        `/exam-scope 投稿抽屉 (${viewport.label}px) 对比度违规`
      ).toEqual([]);
    });
  }
});
