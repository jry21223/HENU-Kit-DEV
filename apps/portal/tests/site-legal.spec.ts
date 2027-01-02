import { expect, test, type Page } from "@playwright/test";

/**
 * 每个页面都要固定展示主体声明与协议入口（DESIGN_SYSTEM §16）：首页在最后一屏的大页脚里，
 * 子站、账户中心、登录页与协议页在各自的页脚里。登录与支付还要在操作前再次说明主体，
 * 并告知继续即同意《用户协议》和《隐私政策》。
 */

const DISCLAIMER = "学生自主运营 · 非河南大学官方项目";
/** 须与工信部备案系统中 henukit.cn 的网站备案号逐字一致。 */
const ICP_FILING = "苏ICP备2025220034号-3";

async function expectLegalFooter(page: Page) {
  const footer = page.getByRole("contentinfo").last();
  await expect(footer).toContainText(DISCLAIMER);
  await expect(footer.getByRole("link", { name: /更新日志/ })).toHaveAttribute("href", "/changelog");
  await expect(footer.getByRole("link", { name: "隐私政策" })).toHaveAttribute("href", "/privacy");
  await expect(footer.getByRole("link", { name: "用户协议" })).toHaveAttribute("href", "/terms");
  const icp = footer.getByRole("link", { name: ICP_FILING, exact: true });
  await expect(icp).toHaveAttribute("href", "https://beian.miit.gov.cn/");
  await expect(icp).toHaveAttribute("target", "_blank");
}

for (const path of [
  "/",
  "/library",
  "/practice",
  "/food",
  "/campus",
  "/career",
  "/account",
  "/account/login",
  "/account/recover",
  "/bind/qq",
  "/exam-scope",
  "/changelog",
  "/privacy",
  "/terms",
]) {
  test(`${path} carries the disclaimer and the legal links in its footer`, async ({ page }) => {
    await page.goto(path, { waitUntil: "domcontentloaded" });
    await expectLegalFooter(page);
  });
}

for (const doc of [
  {
    path: "/privacy",
    heading: "隐私政策",
    sections: [/我们收集哪些信息/, /Cookie/, /委托处理与对外提供/, /你的权利/, /联系我们/],
  },
  {
    path: "/terms",
    heading: "用户协议",
    sections: [/账户/, /用户发布的内容/, /终身会员与支付/, /联系我们/],
  },
]) {
  test(`${doc.path} is a readable public document`, async ({ page }) => {
    const response = await page.goto(doc.path);
    expect(response?.status()).toBe(200);
    await expect(page).toHaveTitle(`${doc.heading} | HENU Kit`);
    await expect(page.locator("h1")).toHaveCount(1);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(doc.heading);
    for (const section of doc.sections) {
      await expect(page.getByRole("heading", { level: 2, name: section })).toBeVisible();
    }
    await expect(page.locator("main")).toContainText("最近更新：2026 年 11 月 28 日");
    await expect(page.locator("main")).toContainText("非河南大学官方");
  });
}

test("the privacy policy reflects Campus Mutual Aid publishing and two-way contact exchange", async ({ page }) => {
  await page.goto("/privacy");
  const main = page.locator("main");
  await expect(page.getByRole("heading", { level: 3, name: "互助平台" })).toBeVisible();
  await expect(main).not.toContainText("互助平台目前只提供浏览");
  await expect(main).not.toContainText("发布、接单和结算尚未开放");
  await expect(main).toContainText("最多 6 张图片");
  await expect(main).toContainText("联系方式簿");
  await expect(main).toContainText("运营后台也无法查看你的私人联系方式");
  await expect(main).toContainText("双方主动同意交换");
  await expect(main).toContainText("隐藏后单子及其图片不可公开访问");
  await expect(main).toContainText("不提供资金托管或在线支付结算");
});

test("the user agreement reflects Campus Mutual Aid rules and no online custody", async ({ page }) => {
  await page.goto("/terms");
  const main = page.locator("main");
  await expect(main).not.toContainText("互助平台（目前仅提供浏览）");
  await expect(main).toContainText("互助与闲置信息发布");
  await expect(main).toContainText("双方同意后的联系方式交换");
  await expect(main).toContainText("不提供在线支付或资金托管");
  await expect(main).toContainText("线下交接与结算由双方自行核实");
});

test("the privacy policy and user agreement reflect Library submissions and contributor leaderboard", async ({ page }) => {
  await page.goto("/privacy");
  const privacyMain = page.locator("main");
  await expect(page.getByRole("heading", { level: 3, name: "资料库" })).toBeVisible();
  await expect(privacyMain).toContainText("SHA-256 摘要");
  await expect(privacyMain).toContainText("匿名同学 #xxxx");
  await expect(privacyMain).toContainText("投稿进度通知");
  await expect(privacyMain).not.toContainText(/赛季|领奖/);

  await page.goto("/terms");
  const termsMain = page.locator("main");
  await expect(termsMain).toContainText("单个文件不超过 100 MB");
  await expect(termsMain).toContainText("电子版教材");
  await expect(termsMain).toContainText("对应的贡献分值将同步扣减");
  await expect(termsMain).toContainText("历史贡献总榜");
  await expect(termsMain).not.toContainText(/赛季|领奖/);
});

/** DESIGN_SYSTEM §1 的完整声明；§16 要求首页首屏出现它，页脚只放短版。 */
const FULL_STATEMENT = "HENU Kit 是由河南大学学生自主发起并维护的校园工具项目，非河南大学官方产品，不代表学校官方立场。";

for (const viewport of [
  { width: 390, height: 844 },
  { width: 1440, height: 900 },
]) {
  test(`the home page states the full non-official statement on its first screen at ${viewport.width}px`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await page.goto("/", { waitUntil: "domcontentloaded" });
    const statement = page.locator("main").getByText(FULL_STATEMENT, { exact: true });
    await expect(statement).toBeVisible();
    const box = await statement.boundingBox();
    expect(box, "声明要在首屏里，不必滚动就能看到").not.toBeNull();
    expect(box!.y + box!.height).toBeLessThanOrEqual(viewport.height);
  });
}

test("the user agreement does not fix a price the payment settings can change", async ({ page }) => {
  await page.goto("/terms");
  const main = page.locator("main");
  // 付款金额由 Account Portfolio 的配置决定，协议写死价格会在改价后过时。
  await expect(main).not.toContainText("¥");
  await expect(main).toContainText("以开通页面显示的金额为准");
});

test("the privacy policy covers the HENU Bot QQ binding the site offers", async ({ page }) => {
  await page.goto("/privacy");
  const main = page.locator("main");
  await expect(page.getByRole("heading", { level: 3, name: "QQ 机器人绑定（HENU Bot）" })).toBeVisible();
  // 绑定保存的是 QQ 为机器人分配的用户标识，不是 QQ 号；解绑入口与链接有效期要写明。
  await expect(main).toContainText("不是 QQ 号");
  await expect(main).toContainText("5 分钟");
  await expect(main).toContainText("安全设置");
  await expect(main).toContainText("QQ 开放平台");
  // HENU Bot 每次代你操作都会读账户信息，发给它的消息交给 AI 模型服务理解，解绑后留下的授权记录里有 QQ 用户标识。
  await expect(main).toContainText("账户标识和展示名");
  await expect(main).toContainText("发给 HENU Bot 的消息");
  await expect(main).toContainText("QQ 用户标识");
});

test("legal documents and the footer fit a 360px screen", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 740 });
  for (const path of ["/exam-scope", "/changelog", "/privacy", "/terms", "/library"]) {
    await page.goto(path, { waitUntil: "domcontentloaded" });
    await expectLegalFooter(page);
    const width = await page.evaluate(() => ({
      client: document.documentElement.clientWidth,
      scroll: document.documentElement.scrollWidth,
    }));
    expect(width.scroll, path).toBeLessThanOrEqual(width.client + 2);
  }
});

test("registration states the operator and asks for agreement before an account is created", async ({ page }) => {
  await page.goto("/account/login", { waitUntil: "domcontentloaded" });
  // 水合前点击只是一次无效的点击：先等客户端外壳就绪（与 sub-site-back-navigation 同一个标记）。
  await expect(page.locator("html[data-scroll-memory='ready']")).toHaveCount(1);
  await page.getByRole("tab", { name: "注册" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "注册" })).toBeVisible();

  const consent = page.locator("[data-account-consent]");
  await expect(consent).toContainText("已阅读并同意");
  await expect(consent).toContainText("非河南大学官方项目");
  await expect(consent.getByRole("link", { name: "《用户协议》" })).toHaveAttribute("href", "/terms");
  await expect(consent.getByRole("link", { name: "《隐私政策》" })).toHaveAttribute("href", "/privacy");

  // 展示名会被公开展示，收集时就要说清楚，而且它是必填项。
  const name = page.getByLabel(/展示名/);
  await expect(name).toHaveAttribute("aria-describedby", /reg-name-hint/);
  await expect(page.locator("#reg-name-hint")).toContainText("公开显示");
  await expect(name).not.toHaveAttribute("placeholder", /可选/);
  // 展示名不是登录标识，不能让密码管理器把它当成用户名保存。
  await expect(name).toHaveAttribute("autocomplete", "nickname");
});

for (const [width, height] of [
  [320, 664], [360, 844], [390, 664], [390, 844], [768, 844], [1024, 844], [1440, 900],
]) {
  test(`资料库加载中，新年入口不增加滚动范围（${width}×${height}）`, async ({ page }) => {
    await page.clock.setFixedTime(new Date("2027-01-02T08:00:00+08:00"));
    await page.setViewportSize({ width, height });
    // 目录返回前比较同一页的两种状态，直接量文档，避免页脚增高掩盖回归。
    await page.route("**/api/v1/library/materials", () => undefined);
    await page.goto("/library", { waitUntil: "domcontentloaded" });
    const trigger = page.getByRole("button", { name: "打开 2027 新年祝福" });
    await expect(trigger).toBeVisible();
    await page.evaluate(() => document.fonts.ready);
    const measure = () => page.evaluate(() => ({
      height: document.documentElement.scrollHeight,
      width: document.documentElement.scrollWidth,
    }));
    const before = await measure();
    expect(before.width).toBe(width);
    const box = await trigger.boundingBox();
    expect(box?.height).toBeGreaterThanOrEqual(44);
    expect(box?.width).toBeGreaterThanOrEqual(44);
    await trigger.click();
    await page.getByRole("button", { name: "关闭并隐藏 2027 新年祝福" }).click();
    await expect(trigger).toHaveCount(0);
    await expectLegalFooter(page);
    expect(await measure()).toEqual(before);
  });
}

test("本地存储不可写时，离开资料库后仍保留本次关闭选择", async ({ page }) => {
  await page.clock.setFixedTime(new Date("2027-01-02T08:00:00+08:00"));
  await page.goto("/library");
  await page.getByRole("button", { name: "打开 2027 新年祝福" }).click();
  await page.evaluate(() => {
    const write = Storage.prototype.setItem;
    Storage.prototype.setItem = function (key, value) {
      if (this === window.localStorage) throw new DOMException("Quota exceeded", "QuotaExceededError");
      write.call(this, key, value);
    };
  });
  await page.getByRole("button", { name: "关闭并隐藏 2027 新年祝福" }).click();
  await page.getByRole("contentinfo").getByRole("link", { name: /更新日志/ }).click();
  await expect(page.getByRole("heading", { level: 1, name: "更新日志" })).toBeVisible();
  await expect(page.locator("[data-new-year-easter-egg]")).toHaveCount(0);
});
