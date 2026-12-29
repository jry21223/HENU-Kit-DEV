import { expect, test } from "@playwright/test";
import { contrastViolations, revealTextBackgrounds } from "./support/color-contrast";
import { mockGuestGateway } from "./support/gateway";

const BANK_IDS = {
  cn: "11111111-1111-4111-8111-111111111111",
  ds: "22222222-2222-4222-8222-222222222222",
  os: "33333333-3333-4333-8333-333333333333",
  db: "44444444-4444-4444-8444-444444444444",
  la: "55555555-5555-4555-8555-555555555555",
  prob: "66666666-6666-4666-8666-666666666666",
  mao: "77777777-7777-4777-8777-777777777777",
  marx: "88888888-8888-4888-8888-888888888888",
};

const REALISTIC_BOARD_DATA = {
  summary: {
    total_active: 190,
    pending: 0,
    in_progress: 0,
    blocked: 0,
    resolved: 190,
    bank_count: 8,
    updated_at: "2026-12-29T12:00:00Z",
  },
  by_bank: [
    { bank_id: BANK_IDS.cn, bank_key: "computer-network", bank_name: "计算机网络", total: 42, pending: 0, in_progress: 0, blocked: 0, resolved: 42, last_resolved_at: "2026-12-29T11:30:00Z" },
    { bank_id: BANK_IDS.ds, bank_key: "data-structures", bank_name: "数据结构", total: 36, pending: 0, in_progress: 0, blocked: 0, resolved: 36, last_resolved_at: "2026-12-29T10:15:00Z" },
    { bank_id: BANK_IDS.os, bank_key: "operating-system", bank_name: "操作系统", total: 29, pending: 0, in_progress: 0, blocked: 0, resolved: 29, last_resolved_at: "2026-12-28T16:40:00Z" },
    { bank_id: BANK_IDS.db, bank_key: "database-system", bank_name: "数据库系统原理", total: 24, pending: 0, in_progress: 0, blocked: 0, resolved: 24, last_resolved_at: "2026-12-28T14:20:00Z" },
    { bank_id: BANK_IDS.la, bank_key: "linear-algebra", bank_name: "线性代数", total: 19, pending: 0, in_progress: 0, blocked: 0, resolved: 19, last_resolved_at: "2026-12-27T20:10:00Z" },
    { bank_id: BANK_IDS.prob, bank_key: "probability", bank_name: "概率论与数理统计", total: 16, pending: 0, in_progress: 0, blocked: 0, resolved: 16, last_resolved_at: "2026-12-27T11:05:00Z" },
    { bank_id: BANK_IDS.mao, bank_key: "mao-thought", bank_name: "毛概", total: 14, pending: 0, in_progress: 0, blocked: 0, resolved: 14, last_resolved_at: "2026-12-26T18:00:00Z" },
    { bank_id: BANK_IDS.marx, bank_key: "marxism", bank_name: "马克思主义基本原理", total: 10, pending: 0, in_progress: 0, blocked: 0, resolved: 10, last_resolved_at: "2026-12-25T15:30:00Z" },
  ],
  by_category: [
    { category: "wrong_answer", label: "答案有误", count: 84, resolved: 84, pending: 0 },
    { category: "explanation_issue", label: "修改 / 补充解析", count: 51, resolved: 51, pending: 0 },
    { category: "question_issue", label: "题干 / 选项有误", count: 32, resolved: 32, pending: 0 },
    { category: "media_or_formula", label: "缺图 / 公式异常", count: 14, resolved: 14, pending: 0 },
    { category: "typo", label: "错别字", count: 9, resolved: 9, pending: 0 },
  ],
  recent_resolved: [
    { id: "FB-9A3C1E01", bank_id: BANK_IDS.cn, bank_key: "computer-network", bank_name: "计算机网络", chapter_name: "第四章 网络层", category: "wrong_answer", category_label: "答案有误", status: "resolved", updated_at: "2026-12-29T11:30:00Z", summary: "建议答案：B 说明：CIDR 最长前缀匹配应选择 /26 子网路由" },
    { id: "FB-8B2D4F02", bank_id: BANK_IDS.ds, bank_key: "data-structures", bank_name: "数据结构", chapter_name: "第六章 图", category: "explanation_issue", category_label: "修改 / 补充解析", status: "resolved", updated_at: "2026-12-29T10:15:00Z", summary: "补充 Dijkstra 算法不能处理负权边的反例说明" },
    { id: "FB-7C1E5A03", bank_id: BANK_IDS.os, bank_key: "operating-system", bank_name: "操作系统", chapter_name: "第三章 内存管理", category: "question_issue", category_label: "题干 / 选项有误", status: "resolved", updated_at: "2026-12-28T16:40:00Z", summary: "<script>window.__xss_fired=true</script>' or '1'='1" },
    { id: "FB-6D0F6B04", bank_id: BANK_IDS.db, bank_key: "database-system", bank_name: "数据库系统原理", chapter_name: "第五章 关系数据理论", category: "wrong_answer", category_label: "答案有误", status: "resolved", updated_at: "2026-12-28T14:20:00Z", summary: "建议答案：C 说明：存在非主属性对码的传递依赖，属于 2NF 非 3NF" },
  ],
};

test.describe("Practice feedback board", () => {
  test.beforeEach(async ({ page }) => {
    await mockGuestGateway(page);
  });

  test("renders sanitized metrics, filters by bank, and neutralizes injection payloads", async ({ page }) => {
    const requestedUrls: string[] = [];
    await page.route("**/api/v1/practice/feedback-board*", async (route) => {
      const url = new URL(route.request().url());
      requestedUrls.push(url.pathname + url.search);
      const bankId = url.searchParams.get("bank_id");
      if (bankId === BANK_IDS.cn) {
        const cnBank = REALISTIC_BOARD_DATA.by_bank[0];
        await route.fulfill({
          json: {
            request_id: "req_fb_cn",
            data: {
              ...REALISTIC_BOARD_DATA,
              bank_id: bankId,
              summary: {
                ...REALISTIC_BOARD_DATA.summary,
                total_active: cnBank.total,
                resolved: cnBank.resolved,
                pending: cnBank.pending,
              },
              recent_resolved: REALISTIC_BOARD_DATA.recent_resolved.filter((item) => item.bank_id === bankId),
            },
          },
        });
        return;
      }
      await route.fulfill({
        json: { request_id: "req_fb_all", data: REALISTIC_BOARD_DATA },
      });
    });

    await page.goto("/practice/feedback", { waitUntil: "domcontentloaded" });

    await expect(page.getByRole("heading", { name: "题库反馈与勘误看板", level: 1 })).toBeVisible();
    await expect(page.getByTestId("kpi-resolved")).toHaveText("190");
    await expect(page.getByTestId("kpi-pending")).toHaveText("0");
    await expect(page.getByTestId("kpi-banks")).toHaveText("8");

    // Verify XSS/SQLi probe never executed AND is never rendered verbatim.
    const xssFired = await page.evaluate(() => Boolean((window as unknown as { __xss_fired?: boolean }).__xss_fired));
    expect(xssFired).toBe(false);
    const bodyText = await page.locator("main").innerText();
    expect(bodyText).not.toContain("<script>");
    expect(bodyText).not.toContain("' or '1'='1");
    expect(bodyText).toContain("已核验并处理");
    expect(bodyText).toContain("CIDR 最长前缀匹配");

    // Filter by a specific bank.
    await page.getByTestId("feedback-bank-computer-network").click();
    await expect(page.getByTestId("kpi-resolved")).toHaveText("42");
    await expect(page.getByTestId("feedback-recent-item")).toHaveCount(1);
    expect(requestedUrls.some((u) => u.includes(`bank_id=${BANK_IDS.cn}`))).toBe(true);

    // Reset filter back to all banks.
    await page.getByRole("button", { name: "查看全部题库" }).click();
    await expect(page.getByTestId("kpi-resolved")).toHaveText("190");
    await expect(page.getByTestId("feedback-recent-item")).toHaveCount(4);

    // Axe color-contrast check (light mode).
    await revealTextBackgrounds(page);
    expect(await contrastViolations(page, "main")).toEqual([]);
  });

  test("degrades gracefully when backend is unavailable", async ({ page }) => {
    await page.route("**/api/v1/practice/feedback-board*", (route) =>
      route.fulfill({
        status: 503,
        json: {
          error: "practice_feedback_board_unavailable",
          message: "勘误看板暂时不可用，请稍后再试",
          request_id: "req_fb_down",
        },
      })
    );

    await page.goto("/practice/feedback", { waitUntil: "domcontentloaded" });
    await expect(page.getByTestId("feedback-board-error")).toBeVisible();
    await expect(page.getByRole("button", { name: "重新加载" })).toBeVisible();
    await expect(page.getByRole("link", { name: "返回题库" })).toBeVisible();
  });

  test("maintains zero horizontal overflow and zero contrast violations on 390x664 mobile", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 664 });
    await page.route("**/api/v1/practice/feedback-board*", (route) =>
      route.fulfill({ json: { request_id: "req_fb_mobile", data: REALISTIC_BOARD_DATA } })
    );

    await page.goto("/practice/feedback", { waitUntil: "domcontentloaded" });
    await expect(page.getByTestId("kpi-resolved")).toHaveText("190");

    const overflow = await page.evaluate(() => ({
      clientWidth: document.documentElement.clientWidth,
      scrollWidth: document.documentElement.scrollWidth,
    }));
    expect(overflow.scrollWidth).toBeLessThanOrEqual(overflow.clientWidth + 1);

    await revealTextBackgrounds(page);
    expect(await contrastViolations(page, "main")).toEqual([]);
  });
});
