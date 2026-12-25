import { expect, test, type Page } from "@playwright/test";
import type { PortalLibrarySubmission } from "../src/lib/api/types";
import { contrastViolations } from "./support/color-contrast";

const SESSION = {
  user_id: "11111111-1111-4111-8111-111111111111",
  display_name: "河大同学",
  expires_at: "2030-01-01T00:00:00Z",
};

const ATTRIBUTED_MATERIAL = {
  id: "11111111-1111-4111-8111-111111111111",
  type: "note",
  subject: "高等数学",
  title: "极限与连续整理笔记",
  author: "资料库收录",
  intro: "",
  toc: [],
  pages: [],
  price: 0,
  previewPages: 0,
  downloads: 24,
  downloadAvailable: true,
  fileSize: 4096,
  attribution: {
    authors: ["陈同学"],
    collectors: ["河大高数学习小组"],
  },
};

const PLAIN_MATERIAL = {
  id: "22222222-2222-4222-8222-222222222222",
  type: "exam",
  subject: "数据结构",
  title: "期末真题汇编",
  author: "资料库收录",
  intro: "",
  toc: [],
  pages: [],
  price: 0,
  previewPages: 0,
  downloads: 18,
  downloadAvailable: true,
  fileSize: 8192,
};

const LEADERBOARD_RESPONSE = {
  data: {
    season: {
      id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
      slug: "2026-fall",
      name: "2026 秋季资料共创赛",
      starts_at: "2026-09-01T00:00:00Z",
      ends_at: "2026-12-31T23:59:59Z",
      prize_summary: "前三名获河大定制纪念周边与学习礼盒",
      claim_guidance: "赛季结算后通过站内系统通知联系领奖",
      status: "active",
    },
    season_rankings: [
      { rank: 1, display_name: "陈同学", is_anonymous: false, count: 6, last_credited_at: "2026-11-20T08:00:00Z" },
      { rank: 2, display_name: "匿名同学 #a1b2", is_anonymous: true, count: 4, last_credited_at: "2026-11-21T08:00:00Z" },
      { rank: 3, display_name: "河大同学", is_anonymous: false, count: 3, last_credited_at: "2026-11-22T08:00:00Z" },
    ],
    my_rank: { rank: 3, display_name: "河大同学", is_anonymous: false, count: 3, last_credited_at: "2026-11-22T08:00:00Z" },
    all_time_rankings: [
      { rank: 1, display_name: "陈同学", is_anonymous: false, count: 12, last_credited_at: "2026-11-20T08:00:00Z" },
      { rank: 2, display_name: "匿名同学 #a1b2", is_anonymous: true, count: 4, last_credited_at: "2026-11-21T08:00:00Z" },
      { rank: 3, display_name: "河大同学", is_anonymous: false, count: 3, last_credited_at: "2026-11-22T08:00:00Z" },
    ],
    historical_acknowledgements: [
      { name: "河大高数学习小组", role: "collector", count: 8 },
      { name: "陈同学", role: "author", count: 5 },
    ],
    as_of: "2026-11-28T00:00:00Z",
  },
  request_id: "req_lb_test",
};

async function mockCatalog(page: Page) {
  await page.route("**/api/v1/library/materials", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        materials: [ATTRIBUTED_MATERIAL, PLAIN_MATERIAL],
        statistics: {
          releaseId: "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
          materialCount: 2,
          downloadStarts: 42,
          countingSince: "2026-08-11T00:00:00Z",
          asOf: "2026-11-28T00:00:00Z",
        },
        request_id: "req_cat_test",
      }),
    })
  );
}

test("compact contributor strip & unified leaderboard drawer deduplicate contributors cleanly on desktop and 390px mobile", async ({ page }) => {
  await mockCatalog(page);
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(SESSION) })
  );
  await page.route("**/api/v1/library/leaderboard", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(LEADERBOARD_RESPONSE) })
  );

  await page.goto("/library");
  const strip = page.locator("[data-library-contributor-strip]");
  await expect(strip).toContainText("资料库贡献榜");
  await expect(strip).toContainText("#1");
  await expect(strip).toContainText("陈同学");
  await expect(strip).toContainText("12份");
  await expect(strip).toContainText("河大高数学习小组");
  await expect(strip).toContainText("匿名同学 #a1b2");

  await strip.getByRole("button", { name: "查看完整榜单" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("tab")).toHaveCount(0);
  await expect(dialog).not.toContainText(/赛季|共创赛|领奖|本期排名|学习礼盒/);
  await expect(dialog).not.toContainText("历史贡献总榜");
  await expect(dialog).not.toContainText("贡献者致谢");
  await expect(dialog.locator("[data-library-leaderboard-summary]")).toContainText("已署名贡献 · 4 位同学 · 27 份资料");
  // 陈同学 appears ONCE with deduplicated count 12 (never 17 and never duplicated)
  await expect(dialog.locator("[data-leaderboard-entry]").filter({ hasText: "陈同学" })).toHaveCount(1);
  await expect(dialog.locator("[data-leaderboard-entry]").filter({ hasText: "陈同学" })).toContainText("12");
  await expect(dialog).toContainText("河大高数学习小组");
  await expect(dialog).toContainText("投稿");
  await dialog.getByRole("button", { name: "关闭窗口" }).click();

  // 390px mobile: zero horizontal overflow and search/filter controls stay visible
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/library");
  await expect(page.locator("[data-library-contributor-strip]")).toBeVisible();
  await expect(page.getByLabel("搜索资料")).toBeInViewport({ ratio: 1 });
  const sizes = await page.evaluate(() => ({
    scroll: document.documentElement.scrollWidth,
    client: document.documentElement.clientWidth,
  }));
  expect(sizes.scroll).toBeLessThanOrEqual(sizes.client);
});

test("merged leaderboard deduplicates overlapping online & manifest contributors, passes axe contrast, and stays unclipped across viewports", async ({
  page,
}) => {
  await mockCatalog(page);
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ error: "not authenticated" }) })
  );
  await page.route("**/api/v1/library/leaderboard", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        data: {
          season: null,
          season_rankings: [],
          my_rank: null,
          all_time_rankings: [
            { rank: 1, display_name: "chen", is_anonymous: false, count: 11, last_credited_at: "2026-12-20T08:00:00Z" },
            { rank: 2, display_name: "流沙", is_anonymous: false, count: 3, last_credited_at: "2026-12-21T08:00:00Z" },
            { rank: 3, display_name: "失联奇男子", is_anonymous: false, count: 1, last_credited_at: "2026-12-22T08:00:00Z" },
          ],
          historical_acknowledgements: [
            { name: "李浩宇", role: "collector", count: 185 },
            { name: "Les Mains négatives", role: "collector", count: 83 },
            { name: "程芷嘉", role: "collector", count: 23 },
            { name: "郭麟阁（Floatend）", role: "author", count: 14 },
            { name: "chen", role: "collector", count: 11 },
            { name: "陈梓俊（Coder-Taylor）", role: "collector", count: 9 },
            { name: "于子倬", role: "collector", count: 5 },
            { name: "🌟", role: "collector", count: 4 },
            { name: "流沙", role: "author", count: 3 },
            { name: "沙仁如麻薯", role: "collector", count: 3 },
            { name: "陈梓俊", role: "collector", count: 2 },
            { name: "折木柯南", role: "author", count: 1 },
          ],
          as_of: "2026-12-26T00:00:00Z",
        },
        request_id: "req_lb_merged",
      }),
    })
  );

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/library");
  const strip = page.locator("[data-library-contributor-strip]");
  await expect(strip).toContainText("资料库贡献榜");
  await expect(strip).toContainText("李浩宇");
  await expect(strip).toContainText("185份");
  await expect(strip).toContainText("Les Mains négatives");
  await expect(strip).toContainText("程芷嘉");
  await expect(strip).toContainText("34份");
  await expect(strip).not.toContainText("虚位以待");

  await strip.getByRole("button", { name: "查看完整榜单" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("tab")).toHaveCount(0);
  await expect(dialog).not.toContainText("历史贡献总榜");
  await expect(dialog).not.toContainText("贡献者致谢");
  await expect(dialog.locator("[data-library-leaderboard-summary]")).toContainText("已署名贡献 · 11 位同学 · 344 份资料");
  // 程芷嘉 merges 陈梓俊（Coder-Taylor）(9) + 陈梓俊(2) -> 34 份; 陈梓俊/Coder-Taylor never appear separately
  const chengRows = dialog.locator("[data-leaderboard-entry]").filter({ hasText: "程芷嘉" });
  await expect(chengRows).toHaveCount(1);
  await expect(chengRows).toContainText("34");
  await expect(dialog).not.toContainText(/陈梓俊|Coder-Taylor/i);
  // 郭麟阁（Floatend） displays nickname-only "Floatend" without real-name prefix
  const floatendRows = dialog.locator("[data-leaderboard-entry]").filter({ hasText: "Floatend" });
  await expect(floatendRows).toHaveCount(1);
  await expect(floatendRows).toContainText("14 份");
  await expect(dialog).not.toContainText("郭麟阁");
  // chen and 流沙 appear ONCE each with deduplicated counts (11 and 3, never 22 or 6)
  const chenRows = dialog.locator("[data-leaderboard-entry]").filter({ hasText: "chen" });
  await expect(chenRows).toHaveCount(1);
  await expect(chenRows).toContainText("11 份");
  await expect(dialog.locator("[data-leaderboard-entry]").filter({ hasText: "流沙" })).toHaveCount(1);
  await expect(dialog.locator("[data-leaderboard-entry]").filter({ hasText: "失联奇男子" })).toHaveCount(1);
  await expect(dialog).toContainText("折木柯南");

  // Axe color-contrast audit on desktop 1440x900 with merged leaderboard dialog open
  expect(await contrastViolations(page, '[role="dialog"]')).toEqual([]);

  for (const viewport of [
    { width: 1440, height: 900 },
    { width: 1280, height: 800 },
    { width: 1180, height: 720 },
    { width: 1024, height: 768 },
    { width: 844, height: 390 },
    { width: 390, height: 844 },
  ]) {
    await page.setViewportSize(viewport);
    const dialogBox = await dialog.boundingBox();
    expect(dialogBox).not.toBeNull();
    expect(dialogBox!.x).toBeGreaterThanOrEqual(0);
    expect(dialogBox!.x + dialogBox!.width).toBeLessThanOrEqual(viewport.width + 0.5);
    expect(dialogBox!.y).toBeGreaterThanOrEqual(0);
    expect(dialogBox!.y + dialogBox!.height).toBeLessThanOrEqual(viewport.height + 0.5);

    const submitButton = dialog.getByRole("button", { name: "我要投稿 +" });
    await expect(submitButton).toBeInViewport({ ratio: 1 });
    const submitBox = await submitButton.boundingBox();
    expect(submitBox).not.toBeNull();
    expect(submitBox!.x + submitBox!.width).toBeLessThanOrEqual(viewport.width + 0.5);
    expect(submitBox!.y + submitBox!.height).toBeLessThanOrEqual(viewport.height + 0.5);

    const overflow = await page.evaluate(() => ({
      scroll: document.documentElement.scrollWidth,
      client: document.documentElement.clientWidth,
    }));
    expect(overflow.scroll).toBeLessThanOrEqual(overflow.client);
  }

  // Axe color-contrast audit on 390x844 mobile with merged leaderboard dialog open
  expect(await contrastViolations(page, '[role="dialog"]')).toEqual([]);
});

test("375x812 mobile first screen keeps 2nd material card heading above the fold and top-3 entries unclipped across all states", async ({
  page,
}) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.emulateMedia({ reducedMotion: "reduce" });
  await mockCatalog(page);

  const assertTop3VisibleWithoutClipping = async (
    expectedHeading: string,
    expectedEntries: Array<{ rank: number; display_name: string; count: number }>
  ) => {
    const strip = page.locator("[data-library-contributor-strip]");
    const headingSpan = strip.locator("span").first();
    await expect(headingSpan).toHaveText(expectedHeading);
    await expect(headingSpan).toHaveAttribute("title", expectedHeading);

    const ol = strip.getByRole("list", { name: "贡献前三名" });
    await expect(ol).toBeVisible();
    const items = ol.locator("li");
    await expect(items).toHaveCount(expectedEntries.length);

    const olBox = await ol.boundingBox();
    expect(olBox).not.toBeNull();
    expect(olBox!.width).toBeGreaterThan(0);

    for (let i = 0; i < expectedEntries.length; i += 1) {
      const entry = expectedEntries[i];
      const item = items.nth(i);
      await expect(item).toBeVisible();
      const liBox = await item.boundingBox();
      expect(liBox).not.toBeNull();
      expect(liBox!.width).toBeGreaterThan(0);
      expect(liBox!.x).toBeGreaterThanOrEqual(olBox!.x - 0.5);
      expect(liBox!.x + liBox!.width).toBeLessThanOrEqual(olBox!.x + olBox!.width + 0.5);

      const rankSpan = item.locator("span").nth(0);
      const nameSpan = item.locator("span").nth(1);
      const countSpan = item.locator("span").nth(2);

      await expect(rankSpan).toHaveText(`#${entry.rank}`);
      await expect(nameSpan).toHaveText(entry.display_name);
      await expect(nameSpan).toHaveAttribute("title", entry.display_name);
      await expect(countSpan).toHaveText(`${entry.count}份`);

      for (const criticalSpan of [rankSpan, countSpan]) {
        const box = await criticalSpan.boundingBox();
        expect(box).not.toBeNull();
        expect(box!.width).toBeGreaterThan(0);
        expect(box!.x).toBeGreaterThanOrEqual(liBox!.x - 0.5);
        expect(box!.x + box!.width).toBeLessThanOrEqual(liBox!.x + liBox!.width + 0.5);
        expect(box!.x).toBeGreaterThanOrEqual(olBox!.x - 0.5);
        expect(box!.x + box!.width).toBeLessThanOrEqual(olBox!.x + olBox!.width + 0.5);
        const clipped = await criticalSpan.evaluate((el) => el.scrollWidth > el.clientWidth + 0.5);
        expect(clipped).toBe(false);
      }

      const nameBox = await nameSpan.boundingBox();
      expect(nameBox).not.toBeNull();
      expect(nameBox!.width).toBeGreaterThan(0);
      expect(nameBox!.x).toBeGreaterThanOrEqual(liBox!.x - 0.5);
      expect(nameBox!.x + nameBox!.width).toBeLessThanOrEqual(liBox!.x + liBox!.width + 0.5);
    }
  };

  const assertFirstScreenInvariants = async (expectedButtonCount: number) => {
    const strip = page.locator("[data-library-contributor-strip]");
    await expect(strip).toBeVisible();
    const stripBox = await strip.boundingBox();
    expect(stripBox).not.toBeNull();

    const stripButtons = strip.getByRole("button");
    await expect(stripButtons).toHaveCount(expectedButtonCount);
    const buttonBoxes = await Promise.all(
      (await stripButtons.all()).map((button) => button.boundingBox())
    );
    for (const box of buttonBoxes) {
      expect(box).not.toBeNull();
      expect(box!.width).toBeGreaterThanOrEqual(44);
      expect(box!.height).toBeGreaterThanOrEqual(44);
    }
    const rowTops = new Set(buttonBoxes.map((box) => Math.round(box!.y)));
    expect(rowTops.size).toBe(1);

    const cards = page.locator('main a[href^="/library/item/"]');
    await expect(cards).toHaveCount(2);
    const secondTitle = cards.nth(1).getByRole("heading");
    await expect(secondTitle).toBeInViewport({ ratio: 1 });
    const titleBox = await secondTitle.boundingBox();
    expect(titleBox).not.toBeNull();
    expect(812 - (titleBox!.y + titleBox!.height)).toBeGreaterThanOrEqual(15);

    const overflow = await page.evaluate(() => ({
      scroll: document.documentElement.scrollWidth,
      client: document.documentElement.clientWidth,
    }));
    expect(overflow.scroll).toBeLessThanOrEqual(overflow.client);
    return Math.round(stripBox!.height);
  };

  // 1) Ready state — standard fixture (signed-in, active season + 3 contributors + 3 buttons)
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(SESSION) })
  );
  await page.route("**/api/v1/library/leaderboard", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(LEADERBOARD_RESPONSE) })
  );
  await page.goto("/library");
  await assertTop3VisibleWithoutClipping("资料库贡献榜", [
    { rank: 1, display_name: "陈同学", count: 12 },
    { rank: 2, display_name: "河大高数学习小组", count: 8 },
    { rank: 3, display_name: "匿名同学 #a1b2", count: 4 },
  ]);
  const readyHeight = await assertFirstScreenInvariants(3);

  // 2) Ready state — long contributor display names at 375px and 360px
  const longNameResponse = {
    ...LEADERBOARD_RESPONSE,
    data: {
      ...LEADERBOARD_RESPONSE.data,
      season: {
        ...LEADERBOARD_RESPONSE.data.season,
        name: "2026—2027 学年秋季学期公开学习资料共创赛",
      },
      all_time_rankings: [
        { rank: 1, display_name: "河南大学计算机学院资料整理同学", is_anonymous: false, count: 16, last_credited_at: "2026-11-20T08:00:00Z" },
        { rank: 2, display_name: "匿名同学 #a1b2c3d4", is_anonymous: true, count: 12, last_credited_at: "2026-11-21T08:00:00Z" },
        { rank: 3, display_name: "河大软件工程真题志愿整理员", is_anonymous: false, count: 9, last_credited_at: "2026-11-22T08:00:00Z" },
      ],
    },
  };
  await page.unroute("**/api/v1/library/leaderboard");
  await page.route("**/api/v1/library/leaderboard", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(longNameResponse) })
  );
  await page.goto("/library");
  await assertTop3VisibleWithoutClipping(
    "资料库贡献榜",
    longNameResponse.data.all_time_rankings
  );
  const longReadyHeight = await assertFirstScreenInvariants(3);
  expect(longReadyHeight).toBe(readyHeight);

  // Narrowest supported mobile width (360px): all 3 entries, ranks & counts still stay unclipped with zero overflow
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto("/library");
  await assertTop3VisibleWithoutClipping(
    "资料库贡献榜",
    longNameResponse.data.all_time_rankings
  );
  const overflow360 = await page.evaluate(() => ({
    scroll: document.documentElement.scrollWidth,
    client: document.documentElement.clientWidth,
  }));
  expect(overflow360.scroll).toBeLessThanOrEqual(overflow360.client);
  await page.setViewportSize({ width: 375, height: 812 });

  // 3) Unavailable / 503 state (guest, 2 buttons) — constant strip height (0px CLS)
  await page.unroute("**/api/v1/session");
  await page.unroute("**/api/v1/library/leaderboard");
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ error: "not authenticated" }) })
  );
  await page.route("**/api/v1/library/leaderboard", (route) =>
    route.fulfill({
      status: 503,
      contentType: "application/json",
      body: JSON.stringify({ error: "LIBRARY_TEMPORARILY_UNAVAILABLE", message: "贡献排行榜暂时无法加载，请稍后重试。" }),
    })
  );
  await page.goto("/library");
  await expect(page.locator("[data-library-contributor-strip]")).toContainText(
    "榜单暂未加载，不影响浏览与投稿"
  );
  const unavailableHeight = await assertFirstScreenInvariants(2);
  expect(unavailableHeight).toBe(readyHeight);

  // 4) Loading state (pending leaderboard response, guest, 2 buttons) — constant strip height (0px CLS)
  let releaseLeaderboard!: () => void;
  const leaderboardPending = new Promise<void>((resolve) => {
    releaseLeaderboard = resolve;
  });
  await page.unroute("**/api/v1/library/leaderboard");
  await page.route("**/api/v1/library/leaderboard", async (route) => {
    await leaderboardPending;
    await route.fulfill({ contentType: "application/json", body: JSON.stringify(LEADERBOARD_RESPONSE) });
  });
  try {
    await page.goto("/library");
    await expect(page.locator("[data-library-contributor-strip]")).toContainText("贡献榜加载中…");
    const loadingHeight = await assertFirstScreenInvariants(2);
    expect(loadingHeight).toBe(readyHeight);
  } finally {
    releaseLeaderboard();
  }
});

test("leaderboard 503 degrades gracefully without role=alert and keeps catalog & submit entry usable", async ({ page }) => {
  await mockCatalog(page);
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ error: "not authenticated" }) })
  );
  await page.route("**/api/v1/library/leaderboard", (route) =>
    route.fulfill({
      status: 503,
      contentType: "application/json",
      body: JSON.stringify({ error: "LIBRARY_TEMPORARILY_UNAVAILABLE", message: "贡献排行榜暂时无法加载，请稍后重试。" }),
    })
  );

  await page.goto("/library");
  await expect(page.getByRole("link", { name: /极限与连续整理笔记/ })).toBeVisible();
  await expect(page.locator("main").getByRole("alert")).toHaveCount(0);
  await expect(page.locator("[data-library-contributor-strip]")).toContainText(
    "榜单暂未加载，不影响浏览与投稿"
  );
  await page.getByRole("button", { name: "我要投稿 +" }).click();

  const dialog = page.getByRole("dialog");
  await expect(dialog.locator("[data-library-submit-auth-gate]")).toBeVisible();
  await expect(dialog).toContainText("@henu.edu.cn");
  await expect(dialog.getByRole("button", { name: /去登录/ })).toBeVisible();
  await expect(dialog.getByRole("link", { name: "前往账户中心" })).toHaveAttribute("href", "/account");
  await expect(dialog.locator("form")).toHaveCount(0);
});

test("full direct OSS submission flow, error handling (429/409), and my submissions withdraw", async ({ page }) => {
  const subId = "33333333-3333-4333-8333-333333333333";
  let ossPutCalled = false;
  let ossPutContentType = "";
  let intentCallCount = 0;

  let mySubs: PortalLibrarySubmission[] = [
    {
      id: "44444444-4444-4444-8444-444444444444",
      status: "published",
      subject: "高等数学",
      material_type: "note",
      title: "历史已上架资料",
      proposed_filename: "历史已上架资料.pdf",
      original_filename: "历史已上架资料.pdf",
      byte_size: 2048,
      sha256: "a".repeat(64),
      attribution_mode: "named",
      attribution_role: "author",
      public_display_name: "河大同学",
      source_type: "personal-note",
      source_note: "本人整理",
      license_status: "learning-reference",
      no_pii_confirmed: true,
      copyright_confirmed: true,
      github_pr_number: 58,
      github_pr_url: "https://github.com/jry21223/HENU-Final-Review/pull/58",
      published_material_id: ATTRIBUTED_MATERIAL.id,
      version: 3,
      created_at: "2026-11-20T08:00:00Z",
      updated_at: "2026-11-21T08:00:00Z",
    },
  ];

  await mockCatalog(page);
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(SESSION) })
  );
  await page.route("**/api/v1/library/leaderboard", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(LEADERBOARD_RESPONSE) })
  );
  await page.route("**/api/v1/library/submissions/upload-intents", async (route) => {
    intentCallCount += 1;
    expect(route.request().headers()["idempotency-key"]).toMatch(/^library-upload:/);
    if (intentCallCount === 1) {
      await route.fulfill({
        status: 429,
        headers: { "Retry-After": "45" },
        contentType: "application/json",
        body: JSON.stringify({
          error: "SUBMISSION_RATE_LIMITED",
          message: "请求过于频繁，请稍后再试",
          request_id: "req_rl",
        }),
      });
      return;
    }
    if (intentCallCount === 2) {
      await route.fulfill({
        status: 409,
        contentType: "application/json",
        body: JSON.stringify({
          error: "SUBMISSION_DUPLICATE_MATERIAL",
          message: "该文件已存在于资料库或审核队列中，无需重复投稿",
          request_id: "req_dup",
        }),
      });
      return;
    }
    const body = route.request().postDataJSON();
    expect(body.sha256).toMatch(/^[0-9a-f]{64}$/);
    expect(body.subject).toBe("高等数学");
    expect(body.no_pii_confirmed).toBe(true);
    expect(body.copyright_confirmed).toBe(true);
    await route.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({
        data: {
          submission: {
            id: subId,
            status: "uploading",
            subject: body.subject,
            material_type: body.material_type,
            title: body.title,
            proposed_filename: body.original_filename,
            original_filename: body.original_filename,
            byte_size: body.byte_size,
            sha256: body.sha256,
            attribution_mode: body.attribution_mode,
            attribution_role: body.attribution_role,
            public_display_name: body.public_display_name ?? "",
            source_type: body.source_type,
            source_note: body.source_note,
            license_status: body.license_status,
            no_pii_confirmed: true,
            copyright_confirmed: true,
            version: 1,
            created_at: "2026-11-28T08:00:00Z",
            updated_at: "2026-11-28T08:00:00Z",
          },
          upload_url: "https://oss-mock.local/submissions/pending/test.pdf",
          upload_method: "PUT",
          upload_headers: { "Content-Type": "application/pdf" },
          expires_at: "2026-11-28T08:10:00Z",
        },
        request_id: "req_intent_ok",
      }),
    });
  });

  await page.route("https://oss-mock.local/**", async (route) => {
    ossPutCalled = route.request().method() === "PUT";
    ossPutContentType = route.request().headers()["content-type"] ?? "";
    await route.fulfill({ status: 200, body: "" });
  });

  await page.route(`**/api/v1/library/submissions/${subId}/finalize`, async (route) => {
    expect(route.request().headers()["idempotency-key"]).toMatch(/^library-finalize:/);
    const body = route.request().postDataJSON();
    expect(body.sha256).toMatch(/^[0-9a-f]{64}$/);
    const finalized: PortalLibrarySubmission = {
      id: subId,
      status: "pending_review",
      subject: "高等数学",
      material_type: "note",
      title: "微积分核心公式",
      proposed_filename: "微积分核心公式.pdf",
      original_filename: "微积分核心公式.pdf",
      byte_size: body.byte_size,
      sha256: body.sha256,
      attribution_mode: "named",
      attribution_role: "collector",
      public_display_name: "河大同学",
      source_type: "personal-note",
      source_note: "2026 秋季本人整理",
      license_status: "learning-reference",
      no_pii_confirmed: true,
      copyright_confirmed: true,
      version: 2,
      created_at: "2026-11-28T08:00:00Z",
      updated_at: "2026-11-28T08:00:05Z",
    };
    mySubs = [finalized, ...mySubs];
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: finalized, request_id: "req_finalize_ok" }),
    });
  });

  await page.route("**/api/v1/library/submissions/mine", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({ data: { submissions: mySubs }, request_id: "req_mine_ok" }),
    })
  );

  await page.route(`**/api/v1/library/submissions/${subId}/withdraw`, async (route) => {
    expect(route.request().headers()["idempotency-key"]).toMatch(/^library-withdraw:/);
    const body = route.request().postDataJSON();
    expect(body.version).toBe(2);
    const withdrawn: PortalLibrarySubmission = { ...mySubs[0], status: "withdrawn", version: 3 };
    mySubs = [withdrawn, ...mySubs.slice(1)];
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: withdrawn, request_id: "req_withdraw_ok" }),
    });
  });

  await page.goto("/library");
  await page.getByRole("button", { name: "我要投稿 +" }).click();
  const dialog = page.getByRole("dialog");

  // Chinese file picker trigger renders without native English "Choose File" button
  await expect(dialog.getByText("选择资料文件", { exact: true })).toBeVisible();
  await expect(dialog.getByText("尚未选择文件", { exact: true })).toBeVisible();
  await expect(dialog.getByText(/Choose File|No file chosen/i)).toHaveCount(0);
  const nativeFileBox = await dialog.locator("#submission-file").boundingBox();
  expect(nativeFileBox).not.toBeNull();
  expect(nativeFileBox!.width).toBeLessThanOrEqual(2);
  expect(nativeFileBox!.height).toBeLessThanOrEqual(2);

  // Client-side extension guard
  await dialog.locator("#submission-file").setInputFiles({
    name: "malware.exe",
    mimeType: "application/octet-stream",
    buffer: Buffer.from("nope"),
  });
  await expect(dialog.getByRole("alert")).toContainText("仅支持 pdf、pptx、ppt、docx、md、txt、zip");

  // Valid PDF upload
  await dialog.locator("#submission-file").setInputFiles({
    name: "微积分核心公式.pdf",
    mimeType: "application/pdf",
    buffer: Buffer.from("%PDF-1.4 sample content for submission test"),
  });
  await expect(dialog.getByText("重新选择文件", { exact: true })).toBeVisible();
  await expect(dialog.locator("#submission-title")).toHaveValue("微积分核心公式");
  await dialog.locator("#submission-subject").fill("高等数学");
  await dialog.locator("#submission-source-note").fill("2026 秋季本人整理");
  await dialog.getByRole("checkbox", { name: /不包含个人姓名/ }).check();
  await dialog.getByRole("checkbox", { name: /不侵犯他人知识产权/ }).check();

  const assertAlertInDialogViewport = async () => {
    const alert = dialog.getByRole("alert");
    await expect(alert).toHaveCount(1);
    await expect(alert).toBeVisible();
    await expect(alert).toBeInViewport({ ratio: 1 });
    const [dialogRect, alertRect] = await Promise.all([
      dialog.boundingBox(),
      alert.boundingBox(),
    ]);
    expect(dialogRect).not.toBeNull();
    expect(alertRect).not.toBeNull();
    expect(alertRect!.y).toBeGreaterThanOrEqual(dialogRect!.y - 1);
    expect(alertRect!.y + alertRect!.height).toBeLessThanOrEqual(
      dialogRect!.y + dialogRect!.height + 1
    );
  };

  // Attempt 1: 429 rate limited with Retry-After: 45 — alert stays immediately visible in dialog viewport
  await dialog.getByRole("button", { name: "提交资料审核" }).click();
  await expect(dialog.getByRole("alert")).toContainText("45 秒");
  await assertAlertInDialogViewport();

  // Attempt 2: 409 duplicate material — alert stays immediately visible in dialog viewport
  await dialog.getByRole("button", { name: "提交资料审核" }).click();
  await expect(dialog.getByRole("alert")).toContainText("无需重复投稿");
  await assertAlertInDialogViewport();

  // Attempt 3: full success (upload-intent -> OSS PUT -> finalize)
  await dialog.getByRole("button", { name: "提交资料审核" }).click();
  await expect(dialog.locator("[data-library-submit-success]")).toBeVisible();
  expect(ossPutCalled).toBe(true);
  expect(ossPutContentType).toBe("application/pdf");

  // Switch to「我的投稿」and verify status badges, PR link, published link, and withdraw
  await dialog.getByRole("button", { name: "查看我的投稿" }).click();
  await expect(dialog).toContainText("微积分核心公式");
  await expect(dialog).toContainText("待审核");
  await expect(dialog.getByRole("link", { name: "查看已上架资料 →" })).toHaveAttribute(
    "href",
    `/library/item/${ATTRIBUTED_MATERIAL.id}`
  );
  await expect(dialog.getByRole("link", { name: /查看收录进度 \(#58\)/ })).toHaveAttribute(
    "href",
    "https://github.com/jry21223/HENU-Final-Review/pull/58"
  );

  await dialog.getByRole("button", { name: "撤回投稿" }).click();
  await expect(dialog).toContainText("已撤回");
});

test("material detail renders optional attribution and omits block when absent", async ({ page }) => {
  await mockCatalog(page);
  await page.route(`**/api/v1/library/materials/${ATTRIBUTED_MATERIAL.id}`, (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({ material: ATTRIBUTED_MATERIAL, request_id: "req_det_attr" }),
    })
  );
  await page.route(`**/api/v1/library/materials/${PLAIN_MATERIAL.id}`, (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({ material: PLAIN_MATERIAL, request_id: "req_det_plain" }),
    })
  );

  await page.goto(`/library/item/${ATTRIBUTED_MATERIAL.id}`);
  const attrBlock = page.locator("[data-library-attribution]");
  await expect(attrBlock).toBeVisible();
  await expect(attrBlock).toContainText("原创署名：陈同学");
  await expect(attrBlock).toContainText("整理贡献：河大高数学习小组");

  await page.goto(`/library/item/${PLAIN_MATERIAL.id}`);
  await expect(page.getByRole("heading", { level: 1, name: "期末真题汇编" })).toBeVisible();
  await expect(page.locator("[data-library-attribution]")).toHaveCount(0);
});

test("account notifications renders safe internal action_href and rejects off-site links", async ({ page }) => {
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(SESSION) })
  );
  await page.route("**/api/v1/account/notifications", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        data: {
          notifications: [
            {
              id: "55555555-5555-4555-8555-555555555555",
              title: "你的资料投稿已上架",
              body: "《极限与连续整理笔记》已正式上架并计入历史贡献总榜。",
              kind: "submission_published",
              action_href: `/library/item/${ATTRIBUTED_MATERIAL.id}`,
              created_at: "2026-11-28T08:00:00Z",
            },
            {
              id: "66666666-6666-4666-8666-666666666666",
              title: "异常链接过滤测试",
              body: "此通知带有不安全外链，不应渲染跳转链接。",
              kind: "system",
              action_href: "//evil.example/phish",
              created_at: "2026-11-28T07:00:00Z",
            },
          ],
        },
        request_id: "req_notif_action_href",
      }),
    })
  );

  await page.goto("/account/notifications");
  const actionLinks = page.getByRole("link", { name: "查看详情 →" });
  await expect(actionLinks).toHaveCount(1);
  await expect(actionLinks.first()).toHaveAttribute("href", `/library/item/${ATTRIBUTED_MATERIAL.id}`);
  const box = await actionLinks.first().boundingBox();
  expect(box?.height).toBeGreaterThanOrEqual(44);
});

test("custom paper-ink Select and Combobox work cleanly on /library and inside SubmissionModal without clipping or closing the dialog on Escape", async ({
  page,
}) => {
  await mockCatalog(page);
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(SESSION) })
  );
  await page.route("**/api/v1/library/leaderboard", (route) =>
    route.fulfill({ contentType: "application/json", body: JSON.stringify(LEADERBOARD_RESPONSE) })
  );

  await page.goto("/library");
  await expect(page.locator("select")).toHaveCount(0);
  await expect(page.locator("datalist")).toHaveCount(0);

  // 1) /library subject searchable combobox: Escape closes popover and returns focus; ArrowDown + Enter selects
  const subjectTrigger = page.getByRole("combobox", { name: "按科目筛选" });
  await subjectTrigger.click();
  const subjectSearch = page.getByRole("searchbox", { name: "搜索科目…" });
  await expect(subjectSearch).toBeFocused();
  await expect(page.getByRole("option", { name: /全部科目/ })).toContainText("2");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("listbox")).toHaveCount(0);
  await expect(subjectTrigger).toBeFocused();

  await subjectTrigger.click();
  await subjectSearch.fill("数据");
  await expect(page.getByRole("option", { name: /数据结构/ })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(subjectTrigger).toHaveAttribute("data-value", "数据结构");
  await expect(page.getByRole("link", { name: /期末真题汇编/ })).toBeVisible();
  await expect(page.getByRole("link", { name: /极限与连续整理笔记/ })).toHaveCount(0);

  // 2) SubmissionModal inside Radix Dialog: zero native select/datalist, Escape closes only popover, clicks select options cleanly
  await page.getByRole("button", { name: "我要投稿 +" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog.locator("select")).toHaveCount(0);
  await expect(dialog.locator("datalist")).toHaveCount(0);

  const typeTrigger = dialog.locator("#submission-type");
  await typeTrigger.click();
  const typeListbox = page.getByRole("listbox");
  await expect(typeListbox).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(typeListbox).toHaveCount(0);
  // Dialog stays open after Escape dismissed the dropdown!
  await expect(dialog).toBeVisible();

  await typeTrigger.click();
  await page.getByRole("option", { name: "电子版教材", exact: true }).click();
  await expect(typeTrigger).toHaveAttribute("data-value", "textbook");
  await expect(dialog.locator("#submission-license-status")).toHaveAttribute(
    "data-value",
    "authorized-redistribution"
  );
  await expect(dialog).toContainText("电子版教材合规提醒");

  // 3) Subject editable Combobox (allowCustomValue): pick existing suggestion, then type brand-new subject + Escape safety
  const subjectInput = dialog.locator("#submission-subject");
  await subjectInput.click();
  await expect(page.getByRole("option", { name: "数据结构", exact: true })).toBeVisible();
  await page.getByRole("option", { name: "数据结构", exact: true }).click();
  await expect(subjectInput).toHaveValue("数据结构");

  await subjectInput.fill("离散数学");
  const customOpt = page.getByRole("option", { name: /使用新课程：「离散数学」/ });
  await expect(customOpt).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(customOpt).toHaveCount(0);
  await expect(dialog).toBeVisible();
  await expect(subjectInput).toHaveValue("离散数学");

  // 4) Scrolling SubmissionModal scrolls the close button away cleanly without overlapping form controls or clipping popovers
  for (const viewport of [
    { width: 1440, height: 900 },
    { width: 375, height: 812 },
  ]) {
    await page.setViewportSize(viewport);
    const scrollBody = dialog.locator('[data-dialog-scroll-body="true"]');
    await expect(scrollBody).toBeVisible();
    await scrollBody.evaluate((el) => {
      el.scrollTop = 260;
    });

    const dialogBox = await dialog.boundingBox();
    const closeBox = await dialog.getByRole("button", { name: "关闭窗口" }).boundingBox();
    expect(dialogBox).not.toBeNull();
    expect(closeBox).not.toBeNull();

    // Close button scrolls out of the dialog's visible top edge and never overlaps visible scrolled-up controls
    const closeScrolledAboveDialog = closeBox!.y + closeBox!.height <= dialogBox!.y + 1;
    if (!closeScrolledAboveDialog) {
      for (const selector of [
        "#submission-type",
        "#submission-source-type",
        "#submission-license-status",
        "#submission-attribution-mode",
        "#submission-attribution-role",
      ]) {
        const controlBox = await dialog.locator(selector).boundingBox();
        if (!controlBox) continue;
        const overlaps =
          closeBox!.x < controlBox.x + controlBox.width &&
          controlBox.x < closeBox!.x + closeBox!.width &&
          closeBox!.y < controlBox.y + controlBox.height &&
          controlBox.y < closeBox!.y + closeBox!.height;
        expect(overlaps, `${viewport.width}px close button overlaps ${selector}`).toBe(false);
      }
    }

    // Popover opened after scrolling remains visible and unclipped
    const roleTrigger = dialog.locator("#submission-attribution-role");
    await roleTrigger.scrollIntoViewIfNeeded();
    await roleTrigger.click();
    const roleListbox = page.getByRole("listbox");
    await expect(roleListbox).toBeVisible();
    await expect(roleListbox).toBeInViewport({ ratio: 1 });
    await page.keyboard.press("Escape");
    await expect(roleListbox).toHaveCount(0);
    await expect(dialog).toBeVisible();
  }
});
