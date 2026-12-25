import { expect, test } from "@playwright/test";
import { mockGuestGateway, mockSignedInGateway } from "./support/gateway";
import { contrastViolations, revealTextBackgrounds } from "./support/color-contrast";
import { expectTouchTargets } from "./support/touch-targets";
import { typographyViolations } from "./support/typography";

const bankID = "11111111-1111-4111-8111-111111111111";
const bankVersionID = "22222222-2222-4222-8222-222222222222";
const hardBankID = "33333333-3333-4333-8333-333333333333";
const hardBankVersionID = "44444444-4444-4444-8444-444444444444";
const freshBankID = "55555555-5555-4555-8555-555555555555";
const freshBankVersionID = "66666666-6666-4666-8666-666666666666";

const CATALOG_BANKS = [
  {
    bank_id: bankID,
    bank_version_id: bankVersionID,
    name: "离散数学",
    question_count: 120,
    available: true,
    chapters: [{ id: "ch01", name: "命题逻辑" }],
    objective_difficulty: {
      level: "medium",
      correct_rate: 0.68,
      sample_count: 124,
    },
    community_difficulty: {
      summary_level: "hard",
      average_score: 2.42,
      rating_count: 12,
      distribution: { easy: 2, medium: 3, hard: 7 },
    },
  },
  {
    bank_id: hardBankID,
    bank_version_id: hardBankVersionID,
    name: "Java 程序设计",
    question_count: 96,
    available: true,
    chapters: [{ id: "ch01", name: "面向对象基础" }],
    objective_difficulty: {
      level: "hard",
      correct_rate: 0.42,
      sample_count: 64,
    },
    community_difficulty: {
      summary_level: "insufficient_data",
      average_score: 2.5,
      rating_count: 2,
      distribution: { easy: 0, medium: 1, hard: 1 },
    },
  },
  {
    bank_id: freshBankID,
    bank_version_id: freshBankVersionID,
    name: "软件工程过程性测试",
    question_count: 40,
    available: true,
    chapters: [{ id: "ch01", name: "需求分析" }],
    objective_difficulty: {
      level: "insufficient_data",
      correct_rate: null,
      sample_count: 6,
    },
    community_difficulty: {
      summary_level: "insufficient_data",
      average_score: null,
      rating_count: 0,
      distribution: { easy: 0, medium: 0, hard: 0 },
    },
  },
];

for (const viewport of [
  { label: "1440", width: 1440, height: 900 },
  { label: "390", width: 390, height: 844 },
]) {
  test.describe(`题库难度展示与主观体感评价（${viewport.label}px）`, () => {
    test.use({
      viewport: { width: viewport.width, height: viewport.height },
      contextOptions: { reducedMotion: "reduce" },
    });

    test("题库目录展示客观正确率与同学体感，且对比度、排版与触控尺寸全部达标", async ({ page }) => {
      await mockGuestGateway(page);
      await page.route("**/api/v1/practice/catalog", (route) =>
        route.fulfill({
          json: { banks: CATALOG_BANKS, request_id: "req_catalog_difficulty" },
        })
      );

      await page.goto("/practice", { waitUntil: "domcontentloaded" });
      await expect(page.locator("html[data-scroll-memory='ready']")).toHaveCount(1);

      await expect(page.getByText("正确率 68% · 适中")).toBeVisible();
      await expect(page.getByText("同学体感：偏难（12 人）")).toBeVisible();
      await expect(page.getByText("正确率 42% · 偏难")).toBeVisible();
      await expect(page.getByText("同学体感：评价积累中（2 人）")).toBeVisible();
      await expect(page.getByText("难度统计中")).toBeVisible();

      const bodyText = await page.locator("main").innerText();
      expect(bodyText).not.toMatch(/QuizCraft|\bMCP\b|\bAPI\b/i);

      const widths = await page.evaluate(() => ({
        client: document.documentElement.clientWidth,
        scroll: document.documentElement.scrollWidth,
      }));
      expect(widths.scroll).toBeLessThanOrEqual(widths.client + 1);

      await revealTextBackgrounds(page);
      expect(await contrastViolations(page)).toEqual([]);
      expect(await typographyViolations(page)).toEqual([]);
      if (viewport.width <= 400) {
        await expectTouchTargets(page, "/practice (difficulty cards)");
      }
    });

    test("详情组卷页：未达作答门槛展示清晰进度提示，达门槛可提交并修改体感难度", async ({ page }) => {
      await mockSignedInGateway(page);
      await page.route("**/api/v1/practice/catalog", (route) =>
        route.fulfill({
          json: { banks: CATALOG_BANKS, request_id: "req_setup_difficulty" },
        })
      );

      // 1. 先验证未达门槛（已答 4/10 题，完成 0 轮）的提示状态。
      await page.route(`**/api/v1/practice/banks/${bankID}/difficulty`, (route) =>
        route.fulfill({
          json: {
            request_id: "req_diff_ineligible",
            data: {
              bank_id: bankID,
              objective_difficulty: CATALOG_BANKS[0].objective_difficulty,
              community_difficulty: CATALOG_BANKS[0].community_difficulty,
              my_rating: null,
              can_rate: false,
              answered_count: 4,
              required_count: 10,
              completed_session_count: 0,
              required_sessions: 1,
            },
          },
        })
      );

      await page.goto(
        `/practice/quiz?bank_id=${bankID}&bank_version_id=${bankVersionID}`,
        { waitUntil: "domcontentloaded" }
      );
      await expect(page.getByTestId("bank-difficulty-panel")).toBeVisible();
      await expect(page.getByTestId("difficulty-rating-gate-hint")).toContainText(
        "在本题库作答满 10 题或完成 1 轮练习后即可评价体感难度（当前已作答 4/10 题）。"
      );
      await expect(page.getByTestId("difficulty-rate-hard")).toHaveCount(0);

      // 2. 切换为达标态（can_rate: true），验证首次评价提交与二次修改回显聚合。
      let currentRating: number | null = null;
      let currentRatingUpdatedAt: string | null = null;
      const distribution = { easy: 2, medium: 3, hard: 7 };
      const putBodies: unknown[] = [];
      const putKeys: string[] = [];

      await page.unroute(`**/api/v1/practice/banks/${bankID}/difficulty`);
      await page.route(`**/api/v1/practice/banks/${bankID}/difficulty`, (route) => {
        const total = distribution.easy + distribution.medium + distribution.hard;
        return route.fulfill({
          json: {
            request_id: "req_diff_eligible",
            data: {
              bank_id: bankID,
              objective_difficulty: CATALOG_BANKS[0].objective_difficulty,
              community_difficulty: {
                summary_level: "hard",
                average_score: 2.42,
                rating_count: total,
                distribution: { ...distribution },
              },
              my_rating: currentRating,
              ...(currentRatingUpdatedAt ? { my_rating_updated_at: currentRatingUpdatedAt } : {}),
              can_rate: true,
              answered_count: 12,
              required_count: 10,
              completed_session_count: 1,
              required_sessions: 1,
            },
          },
        });
      });

      await page.route(`**/api/v1/practice/banks/${bankID}/difficulty-rating`, async (route) => {
        expect(route.request().method()).toBe("PUT");
        const key = (await route.request().headerValue("idempotency-key")) ?? "";
        expect(key.length).toBeGreaterThanOrEqual(16);
        putKeys.push(key);
        const body = route.request().postDataJSON() as { rating: 1 | 2 | 3 };
        putBodies.push(body);

        if (currentRating === 1) distribution.easy -= 1;
        if (currentRating === 2) distribution.medium -= 1;
        if (currentRating === 3) distribution.hard -= 1;
        currentRating = body.rating;
        currentRatingUpdatedAt =
          putBodies.length === 1 ? "2026-12-25T09:50:00Z" : "2026-12-25T09:52:00Z";
        if (currentRating === 1) distribution.easy += 1;
        if (currentRating === 2) distribution.medium += 1;
        if (currentRating === 3) distribution.hard += 1;

        const total = distribution.easy + distribution.medium + distribution.hard;
        const summaryLevel = distribution.hard >= 8 ? "hard" : "medium";
        await route.fulfill({
          status: 200,
          json: {
            request_id: `req_rate_${putBodies.length}`,
            data: {
              bank_id: bankID,
              objective_difficulty: CATALOG_BANKS[0].objective_difficulty,
              community_difficulty: {
                summary_level: summaryLevel,
                average_score: summaryLevel === "hard" ? 2.46 : 2.38,
                rating_count: total,
                distribution: { ...distribution },
              },
              my_rating: currentRating,
              my_rating_updated_at: currentRatingUpdatedAt,
              can_rate: true,
              answered_count: 12,
              required_count: 10,
              completed_session_count: 1,
              required_sessions: 1,
            },
          },
        });
      });

      await page.reload({ waitUntil: "domcontentloaded" });
      await expect(page.getByTestId("difficulty-rate-hard")).toBeVisible();

      // 首次提交：偏难
      await page.getByTestId("difficulty-rate-hard").click();
      await expect(page.getByText("体感评价已保存：偏难")).toBeVisible();
      await expect(page.getByText("已评为「偏难」（2026-12-25），点击可随时修改")).toBeVisible();
      await expect(page.getByTestId("difficulty-rate-hard")).toHaveAttribute("aria-pressed", "true");
      await expect(page.getByTestId("community-difficulty-box")).toContainText("偏难（13 人）");
      await expect(page.getByTestId("community-difficulty-box")).toContainText("8 人");

      // 修改评价：适中（UPSERT，总人数仍为 13 人）
      await page.getByTestId("difficulty-rate-medium").click();
      await expect(page.getByText("体感评价已更新：适中")).toBeVisible();
      await expect(page.getByTestId("difficulty-rate-medium")).toHaveAttribute("aria-pressed", "true");
      await expect(page.getByTestId("difficulty-rate-hard")).toHaveAttribute("aria-pressed", "false");
      await expect(page.getByTestId("community-difficulty-box")).toContainText("适中（13 人）");

      expect(putBodies).toEqual([{ rating: 3 }, { rating: 2 }]);
      expect(putKeys[0]).not.toBe(putKeys[1]);

      const widths = await page.evaluate(() => ({
        client: document.documentElement.clientWidth,
        scroll: document.documentElement.scrollWidth,
      }));
      expect(widths.scroll).toBeLessThanOrEqual(widths.client + 1);

      await revealTextBackgrounds(page);
      expect(await contrastViolations(page)).toEqual([]);
      expect(await typographyViolations(page)).toEqual([]);
      if (viewport.width <= 400) {
        await expectTouchTargets(page, "/practice/quiz (difficulty panel)");
      }
    });
  });
}
