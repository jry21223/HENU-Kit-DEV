import { expect, test } from "@playwright/test";
import { mockGuestGateway } from "./support/gateway";

test.use({ viewport: { width: 390, height: 844 } });
test.beforeEach(async ({ page }) => {
  await mockGuestGateway(page);
});

test("工作台一屏进入五个模块，回到首页继续最近模块", async ({ page }) => {
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: "继续上次的工作" }),
  ).toBeVisible();
  const primary = page.getByRole("link", { name: /继续打开/ });
  await expect(primary).toHaveAttribute("href", "/practice");
  for (const [href, title] of [
    ["library", "资料库"],
    ["food", "美食榜"],
    ["campus", "校园互助"],
    ["career", "求职雷达"],
  ]) {
    const card = page.getByRole("main").locator("a[href='/" + href + "']");
    await expect(card).toHaveAccessibleName(title);
    await expect(card.locator(".kit-face:not(.kit-note)")).toHaveText(title + "→");
    await expect(card).toBeInViewport({ ratio: 1 });
  }
  await expect(primary).toHaveText("智能刷题继续打开→");
  await expect(page.getByRole("main")).not.toContainText(/WORKBENCH|上次打开|ORANGE RUN|KIT NOTE/);
  await expect(page.locator("main canvas")).toBeInViewport();
  await expect(
    page.getByRole("navigation", { name: "底部导航" }).getByRole("link"),
  ).toHaveCount(1);
  await page.getByRole("button", { name: "校园", exact: true }).click();
  await page
    .getByRole("dialog")
    .getByRole("link", { name: /校园互助/ })
    .click();
  await expect(page).toHaveURL(/\/campus$/);
  await page
    .getByRole("navigation", { name: "底部导航" })
    .getByText("首页")
    .click({ position: { x: 77, y: 20 } });
  await expect(primary).toHaveAttribute("href", "/campus");
});

for (const ua of [false, true]) {
  test.describe(ua ? "Android UA" : "Android query", () => {
    if (ua) test.use({ userAgent: "Mozilla/5.0 HENU-Kit-Android/3.7.000" });
    test("嵌入态隐藏网页导航和页脚，跨页面保持", async ({ page }) => {
      await page.goto(ua ? "/" : "/?client=android");
      await expect(
        page.getByRole("heading", { name: "继续上次的工作" }),
      ).toBeVisible();
      for (const path of ["/", "/library"]) {
        if (path !== "/") await page.goto(path);
        await expect(page.locator("html")).toHaveAttribute(
          "data-android",
          "true",
        );
        await expect(page.locator("header:visible")).toHaveCount(0);
        await expect(page.locator("footer:visible")).toHaveCount(0);
        await expect(
          page.getByRole("navigation", { name: "底部导航" }),
        ).toBeHidden();
      }
    });
  });
}

test("我的提供非官方下载说明和源码", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "我的", exact: true }).click();
  await page.getByRole("button", { name: /Android 客户端下载/ }).click();
  const modal = page.getByRole("dialog", { name: "Android 客户端下载" });
  await expect(modal).toContainText("同学自研开源客户端（非官方）");
  await expect(modal.getByRole("link", { name: /Gitee/ })).toHaveAttribute(
    "href",
    "https://gitee.com/taylorchengitee/Android-exam-solving-assistant/releases",
  );
  await expect(modal.getByRole("link", { name: /GitHub/ })).toHaveAttribute(
    "href",
    "https://github.com/Coder-Taylor/Henu-Kit-App",
  );
});

for (const [title, paths] of [
  ["学习", ["/library", "/practice"]],
  ["校园", ["/food", "/campus", "/career"]],
] as const) {
  test(title + "抽屉不改地址，支持键盘、遮罩和切回桌面", async ({ page }) => {
    await page.goto("/");
    const trigger = page.getByRole("button", { name: title, exact: true });
    await trigger.click();
    const dialog = page.getByRole("dialog", { name: title });
    await expect(dialog).toBeVisible();
    await expect(dialog).not.toContainText(/LEARNING|CAMPUS|[LC]-0|OPEN|LIB\.|PRACT\.|HELP|FOOD|CAREER/);
    await expect(dialog.getByText("进入模块", { exact: false })).toHaveCount(paths.length);
    expect(
      await dialog
        .getByRole("link")
        .evaluateAll((links) => links.map((link) => link.getAttribute("href"))),
    ).toEqual(paths);
    await expect(page).toHaveURL(/\/$/);
    await expect(page.locator("body")).toHaveCSS("overflow", "hidden");
    await page.keyboard.press("Escape");
    await expect(trigger).toBeFocused();
    await trigger.click();
    await page.mouse.click(100, 40);
    await expect(dialog).toBeHidden();
    await trigger.click();
    await page.setViewportSize({ width: 1440, height: 900 });
    await expect(dialog).toBeHidden();
    await expect(page.locator(".snap-screen")).toHaveCount(7);
    await expect(
      page.getByRole("navigation", { name: "底部导航" }),
    ).toHaveCount(0);
    await expect(page.locator("body")).not.toHaveCSS("overflow", "hidden");
  });
}

test("四张地标加载，卡片按原版节奏翻出提示后回正，减弱动效时保持静止", async ({
  page,
}) => {
  const loaded = new Set<string>();
  page.on("response", (response) => {
    if (response.ok() && response.url().includes("/landmarks/"))
      loaded.add(response.url().split("/").pop()!);
  });
  await page.clock.install();
  await page.goto("/");
  await expect(page.locator("main canvas")).toBeVisible();
  await expect
    .poll(() => [...loaded].sort())
    .toEqual([
      "auditorium.svg",
      "preparatory_school.svg",
      "south_gate.svg",
      "youlan_hall.svg",
    ]);
  const frame = () =>
    page
      .locator("main canvas")
      .evaluate((canvas: HTMLCanvasElement) => canvas.toDataURL());
  const initial = await frame();
  await page.clock.fastForward(500);
  expect((await frame()) === initial).toBe(false);
  await page.clock.fastForward(29000);
  const flipped = page.locator('[data-paper="flip"]');
  await expect(flipped.first().locator(".kit-note")).toContainText(/课程资料|大家正在吃|校园信息|岗位扫描/);
  // A second card can start 520–800ms after the first one.
  await page.clock.fastForward(850);
  await page.clock.fastForward(3500);
  await page.clock.fastForward(1500);
  await expect(flipped).toHaveCount(0);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.waitForFunction(
    () => matchMedia("(prefers-reduced-motion: reduce)").matches,
  );
  await page.clock.fastForward(500);
  const still = await frame();
  await page.clock.fastForward(72000);
  await expect(flipped).toHaveCount(0);
  expect((await frame()) === still).toBe(true);
});

test("普通浏览器开新标签不继承嵌入态，当前标签可显式退出", async ({
  page,
  context,
}) => {
  await page.goto("/?client=android");
  const other = await context.newPage();
  await other.goto("/");
  await expect(
    other.getByRole("navigation", { name: "底部导航" }),
  ).toBeVisible();
  await page.goto("/?client=web");
  await expect(
    page.getByRole("navigation", { name: "底部导航" }),
  ).toBeVisible();
});
