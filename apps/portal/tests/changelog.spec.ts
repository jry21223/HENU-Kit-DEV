import { expect, test } from "@playwright/test";
import { CHANGELOG_ENTRIES, formatChangelogDate, getLatestChangelogEntry } from "../src/data/changelog";
import { contrastViolations, revealTextBackgrounds } from "./support/color-contrast";
import { mockGatewayWithContent, VIEWPORTS, waitForHydration } from "./support/readability-routes";
import { expectTouchTargets } from "./support/touch-targets";
import { typographyViolations } from "./support/typography";

test.use({ contextOptions: { reducedMotion: "reduce" } });

test.beforeEach(async ({ page }) => {
  await mockGatewayWithContent(page);
});

test.describe("更新日志入口与页面", () => {
  test("首页与子站页脚均可点击「更新日志」直达 /changelog 并展示完整里程碑", async ({ page }) => {
    const latest = getLatestChangelogEntry();

    // 1. 首页大页脚入口
    await page.goto("/");
    await waitForHydration(page);
    const homeFooter = page.getByRole("contentinfo").last();
    const homeLink = homeFooter.getByRole("link", { name: new RegExp(`更新日志\\s*${latest.shortDate.replace(".", "\\.")}`) });
    await expect(homeLink).toBeVisible();
    await expect(homeLink).toHaveAttribute("href", "/changelog");
    await homeLink.click();

    await expect(page).toHaveURL(/\/changelog$/);
    await expect(page).toHaveTitle("更新日志 | HENU Kit");
    await expect(page.getByRole("heading", { level: 1, name: "更新日志" })).toBeVisible();
    await expect(page.locator("main")).toContainText(
      `共 ${CHANGELOG_ENTRIES.length} 期更新 · 最近更新 ${formatChangelogDate(latest.date)}`
    );
    for (const entry of CHANGELOG_ENTRIES) {
      await expect(page.getByRole("heading", { level: 2, name: entry.title })).toBeVisible();
    }
    await expect(
      page.getByRole("contentinfo").last().getByRole("link", { name: /更新日志/ })
    ).toHaveAttribute("aria-current", "page");

    // 2. 子站页脚入口（/library）
    await page.goto("/library");
    await waitForHydration(page);
    const subFooter = page.getByRole("contentinfo").last();
    const subLink = subFooter.getByRole("link", { name: /更新日志/ });
    await expect(subLink).toBeVisible();
    await subLink.click();
    await expect(page).toHaveURL(/\/changelog$/);
    await expect(page.getByRole("heading", { level: 1, name: "更新日志" })).toBeVisible();

    // 3. 顶部返回链接回到首页
    await page.locator("header [data-back-link]").first().click();
    await expect(page).toHaveURL(/\/$/);
  });

  for (const viewport of VIEWPORTS) {
    test(`/changelog 在 ${viewport.label}px 下无横向溢出、触控热区达标、排版合规且 Axe 对比度 0 违规`, async ({
      page,
    }) => {
      await page.setViewportSize({ width: viewport.width, height: viewport.height });
      await page.goto("/changelog");
      await waitForHydration(page);
      await expect(page.getByRole("heading", { level: 1, name: "更新日志" })).toBeVisible();

      const overflow = await page.evaluate(() => ({
        clientWidth: document.documentElement.clientWidth,
        scrollWidth: document.documentElement.scrollWidth,
      }));
      expect(overflow.scrollWidth, `overflow at ${viewport.label}px`).toBeLessThanOrEqual(
        overflow.clientWidth + 1
      );

      await expectTouchTargets(page, `/changelog (${viewport.label}px)`);
      expect(await typographyViolations(page), `/changelog (${viewport.label}px) 排版违规`).toEqual([]);

      await revealTextBackgrounds(page);
      expect(await contrastViolations(page), `/changelog (${viewport.label}px) 对比度违规`).toEqual([]);
    });
  }
});

test("页脚切换主题后，正文与底色互换，刷新仍保留选择", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 664 });
  await page.goto("/changelog");
  await waitForHydration(page);
  const body = page.locator("body");
  const light = await body.evaluate((el) => ({
    paper: getComputedStyle(el).backgroundColor,
    ink: getComputedStyle(el).color,
  }));
  const toDark = page.getByRole("button", { name: "切换暗色主题" });
  const toLight = page.getByRole("button", { name: "切换浅色主题" });
  await toDark.click();
  await expect(body).toHaveCSS("background-color", light.ink);
  await expect(page.getByRole("heading", { level: 1 })).toHaveCSS("color", light.paper);
  await expectTouchTargets(page, "暗色页脚", { within: "footer" });
  await page.reload();
  await expect(body).toHaveCSS("background-color", light.ink);
  await toLight.click();
  await expect(body).toHaveCSS("background-color", light.paper);
});

for (const height of [664, 844]) {
  test(`390×${height} 新年祝福在页脚之后，展开和收起均留出底部空间`, async ({ page }) => {
    await page.clock.setFixedTime(new Date("2027-01-02T08:00:00+08:00"));
    await page.setViewportSize({ width: 390, height });
    await page.goto("/changelog");
    await waitForHydration(page);
    const trigger = page.getByRole("button", { name: "打开 2027 新年祝福" });
    const card = page.getByRole("region", { name: "2027 新年祝福" });
    const dismiss = page.getByRole("button", { name: "关闭并隐藏 2027 新年祝福" });
    await expect(trigger).toBeVisible();
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const checkSpacing = async (element: typeof trigger) => {
      await expect(element).toBeInViewport({ ratio: 1 });
      const layout = await element.evaluate((el) => ({
        gap: el.getBoundingClientRect().top - document.querySelector("footer")!.getBoundingClientRect().bottom,
        bottom: window.innerHeight - el.getBoundingClientRect().bottom,
        overflow: document.documentElement.scrollWidth - window.innerWidth,
      }));
      expect(layout.gap).toBeGreaterThanOrEqual(0);
      expect(layout.bottom).toBeGreaterThanOrEqual(12);
      expect(layout.overflow).toBeLessThanOrEqual(0);
    };
    await checkSpacing(trigger);
    await trigger.click();
    await checkSpacing(card);
    await expect(trigger).toBeHidden();
    const collapse = page.getByRole("button", { name: "收起 2027 新年祝福" });
    await expect(collapse).toBeFocused();
    await collapse.click();
    await expect(trigger).toBeFocused();
    await trigger.click();
    await expect(collapse).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(trigger).toBeFocused();
    await trigger.click();
    await dismiss.click();
    await expect(card).toBeHidden();
    await expect(trigger).toBeHidden();
  });
}
