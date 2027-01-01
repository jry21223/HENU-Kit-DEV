import { expect, test } from "@playwright/test";

const BANK_ID = "33333333-3333-4333-8333-333333333333";
const BANK_VERSION_ID = "44444444-4444-4444-8444-444444444444";

const VIEWPORTS = [
  { name: "390x844-light", width: 390, height: 844, colorScheme: "light" as const },
  { name: "390x844-dark", width: 390, height: 844, colorScheme: "dark" as const },
  { name: "390x664-light", width: 390, height: 664, colorScheme: "light" as const },
  { name: "390x664-dark", width: 390, height: 664, colorScheme: "dark" as const },
];

for (const viewport of VIEWPORTS) {
  test(`政治题库来源弹窗在 ${viewport.name} 可关闭且不横向溢出`, async ({ page }) => {
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    await page.emulateMedia({ colorScheme: viewport.colorScheme });
    await page.route("**/api/v1/practice/catalog", async (route) => {
      await route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({
          request_id: "req_political_notice",
          banks: [{
            bank_id: BANK_ID,
            bank_version_id: BANK_VERSION_ID,
            name: "马克思主义基本原理",
            question_count: 42,
            available: true,
            chapters: [{ id: "chapter-1", name: "第一章" }],
          }],
        }),
      });
    });

    await page.goto(`/practice/quiz?bank_id=${BANK_ID}&bank_version_id=${BANK_VERSION_ID}`);
    await expect(page.getByRole("heading", { name: "组卷设置" })).toBeVisible();
    const dialog = page.getByTestId("political-quiz-attribution-dialog");
    await expect(dialog).toBeVisible();
    await expect(dialog).toContainText("河南大学考试墙");
    await expect(dialog).toContainText("河南大学小过儿");
    await expect(dialog).toContainText("2139034270");
    await expect(dialog).toContainText("2221565155");
    await expect(dialog).toContainText("本学期考试结束后，这些思政题目将下架");
    await page.screenshot({
      path: `test-results/practice-attribution-modal-${viewport.name}.png`,
      fullPage: false,
    });

    await page.getByTestId("political-quiz-attribution-dismiss").click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole("button", { name: "开始练习 →" })).toBeVisible();

    const widths = await page.evaluate(() => ({
      client: document.documentElement.clientWidth,
      scroll: document.documentElement.scrollWidth,
    }));
    expect(widths.scroll).toBeLessThanOrEqual(widths.client + 1);
  });
}
