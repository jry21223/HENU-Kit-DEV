import { expect, test } from "@playwright/test";

test.describe("QQ 交流群入口与二维码弹窗", () => {
  test("首页页脚按需打开交流群弹窗并支持一键复制群号", async ({ page, context }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    const qrRequests: string[] = [];
    page.on("request", (request) => {
      if (request.url().includes("henu-kit-qq-group.svg")) {
        qrRequests.push(request.url());
      }
    });

    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/");
    await expect(page.locator("html")).toHaveAttribute("data-scroll-memory", "ready");

    // 首屏不预加载群二维码图片
    expect(qrRequests).toEqual([]);

    const footer = page.getByRole("contentinfo").last();
    const trigger = footer.getByRole("button", { name: "交流群", exact: true });
    await trigger.scrollIntoViewIfNeeded();
    await expect(trigger).toBeVisible();
    await trigger.click();

    const dialog = page.getByRole("dialog", { name: "加入 QQ 交流群" });
    await expect(dialog).toBeVisible();
    await expect(dialog).toContainText("河大Kit | Keep In Touch");
    await expect(dialog).toContainText("1031855485");

    const qrImage = dialog.getByRole("img", { name: /河大Kit \| Keep In Touch QQ 群二维码/ });
    await expect(qrImage).toBeVisible();
    await expect
      .poll(() =>
        qrImage.evaluate((el) => el instanceof HTMLImageElement && el.complete && el.naturalWidth > 0)
      )
      .toBe(true);
    expect(qrRequests.length).toBeGreaterThanOrEqual(1);
    const qrBox = await qrImage.boundingBox();
    expect(qrBox).not.toBeNull();
    expect(Math.abs((qrBox?.width ?? 0) - (qrBox?.height ?? 0))).toBeLessThanOrEqual(2);
    const svgRes = await page.request.get("/images/henu-kit-qq-group.svg");
    expect(svgRes.ok()).toBe(true);
    const svgBody = await svgRes.text();
    expect(svgBody).toContain('<rect width="410" height="410" fill="#F2F0EA"');

    const darkSvgRes = await page.request.get("/images/henu-kit-qq-group-dark.svg");
    expect(darkSvgRes.ok()).toBe(true);
    const darkSvgBody = await darkSvgRes.text();
    expect(darkSvgBody).toContain('<rect width="410" height="410" fill="#161513"');
    expect(darkSvgBody).toContain('fill="#FF4500"');

    const copyBtn = dialog.getByRole("button", { name: "复制群号", exact: true });
    await copyBtn.click();
    await expect(dialog.getByRole("button", { name: "已复制", exact: true })).toBeVisible();
    const copied = await page.evaluate(() => navigator.clipboard.readText());
    expect(copied).toBe("1031855485");

    await dialog.getByRole("button", { name: "关闭窗口", exact: true }).click();
    await expect(dialog).toBeHidden();
  });

  test("子站模块切换弹窗可打开交流群弹窗且适配 360px 移动端", async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    await page.goto("/library");
    await expect(page.locator("html")).toHaveAttribute("data-scroll-memory", "ready");

    await page.getByRole("button", { name: "切换站点模块", exact: true }).click();
    const switcher = page.getByRole("dialog", { name: "切换站点模块" });
    await expect(switcher).toBeVisible();

    const groupBtn = switcher.getByRole("button", { name: /交流群/ });
    await expect(groupBtn).toBeVisible();
    await groupBtn.click();

    await expect(switcher).toBeHidden();
    const dialog = page.getByRole("dialog", { name: "加入 QQ 交流群" });
    await expect(dialog).toBeVisible();

    const box = await dialog.boundingBox();
    expect(box?.x ?? -1).toBeGreaterThanOrEqual(0);
    expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(361);
    expect((box?.y ?? 0) + (box?.height ?? 0)).toBeLessThanOrEqual(801);
  });
});
