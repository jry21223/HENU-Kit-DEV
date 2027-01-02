import { expect, test, type Page } from "@playwright/test";
import { contrastViolations } from "./support/color-contrast";

const MATERIALS = [
  {
    id: "library-cpp", type: "textbook", subject: "C++",
    title: "C++_教材_C++PrimerPlus第6版", author: "资料库收录", intro: "", toc: [], pages: [],
    price: 0, previewPages: 0, downloads: 12, downloadAvailable: true, fileSize: 4096,
  },
  {
    id: "library-python", type: "exercise", subject: "Python程序设计",
    title: "Python程序设计_题库练习_期末复习题_文字版", author: "资料库收录", intro: "", toc: [], pages: [],
    price: 0, previewPages: 0, downloads: 8, downloadAvailable: true, fileSize: 8192,
  },
  {
    id: "library-spring", type: "note", subject: "Spring与后端",
    title: "Spring与后端_笔记_AOP面向切面编程", author: "资料库收录", intro: "", toc: [], pages: [],
    price: 0, previewPages: 0, downloads: 5, downloadAvailable: true, fileSize: 2048,
  },
  {
    id: "library-plain", type: "note", subject: "高等数学",
    title: "极限复习笔记", author: "资料库收录", intro: "", toc: [], pages: [],
    price: 0, previewPages: 0, downloads: 1, downloadAvailable: true, fileSize: 1024,
  },
  {
    id: "library-identifier", type: "note", subject: "数据库",
    title: "数据库_笔记_primary_key 与 user_id", author: "资料库收录", intro: "", toc: [], pages: [],
    price: 0, previewPages: 0, downloads: 3, downloadAvailable: true, fileSize: 1024,
  },
  {
    id: "library-unknown", type: "note", subject: "数据库",
    title: "数据库_实验_primary_key_v2", author: "资料库收录", intro: "", toc: [], pages: [],
    price: 0, previewPages: 0, downloads: 2, downloadAvailable: true, fileSize: 1024,
  },
  {
    id: "library-chapter", type: "handout", subject: "高等数学",
    title: "高等数学_讲义_2020级_第1章_扫描版_含答案", author: "资料库收录", intro: "", toc: [], pages: [],
    price: 0, previewPages: 0, downloads: 4, downloadAvailable: true, fileSize: 1024,
  },
];

async function mockCatalog(page: Page, materials = MATERIALS) {
  await page.route("**/api/v1/library/materials", (route) => route.fulfill({
    contentType: "application/json",
    body: JSON.stringify({
      materials,
      statistics: {
        releaseId: "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
        materialCount: materials.length,
        downloadStarts: 99,
        countingSince: "2026-08-11T00:00:00Z",
        asOf: "2026-08-11T01:00:00Z",
      },
      request_id: "req_library_discovery",
    }),
  }));
}

test("readable cards preserve subject, type, source-title search and the owner download", async ({ page }) => {
  await mockCatalog(page);
  const source = MATERIALS[0];
  await page.route(`**/api/v1/library/materials/${source.id}`, (route) => route.fulfill({
    contentType: "application/json",
    body: JSON.stringify({ material: source, request_id: "req_library_detail" }),
  }));
  await page.goto("/library");

  const cppCard = page.getByRole("link", { name: /C\+\+PrimerPlus第6版/ });
  await expect(cppCard.getByRole("heading", { name: "C++PrimerPlus第6版", exact: true })).toBeVisible();
  await expect(cppCard.getByText("C++", { exact: true })).toBeVisible();
  await expect(cppCard.getByText("电子版教材", { exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "期末复习题 · 文字版", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "AOP面向切面编程", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "极限复习笔记", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "primary_key 与 user_id", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "数据库 · 实验 · primary_key_v2", exact: true })).toBeVisible();

  const search = page.getByLabel("搜索资料");
  await search.fill(source.title);
  await expect(cppCard).toBeVisible();
  await expect(page.getByRole("link", { name: /AOP面向切面编程/ })).toHaveCount(0);
  await search.fill("Spring与后端");
  await expect(page.getByRole("link", { name: /AOP面向切面编程/ })).toBeVisible();
  // 照着卡片上的易读标题（带间隔号）搜索，也能找到这张卡（#549）。
  await search.fill("期末复习题 · 文字版");
  await expect(page.getByRole("link", { name: /期末复习题 · 文字版/ })).toBeVisible();
  await expect(cppCard).toHaveCount(0);
  await search.fill("C++PrimerPlus第6版");
  await cppCard.click();

  await expect(page.getByRole("heading", { name: "C++PrimerPlus第6版", exact: true })).toBeVisible();
  await expect(page.getByText("原始标题", { exact: true })).toHaveCount(0);
  await expect(page.locator("main").getByText(source.title, { exact: true })).toHaveCount(0);
  await expect(page.getByRole("link", { name: /下载资料/ })).toHaveAttribute("href", `/api/v1/library/materials/${source.id}/download`);
});

test("390px Library search and filters are reachable on arrival and preserve owner totals", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ reducedMotion: "reduce" });
  await mockCatalog(page);
  await page.goto("/library");

  const search = page.getByLabel("搜索资料");
  await expect(search).toBeInViewport({ ratio: 1 });
  const subject = page.getByRole("combobox", { name: "按科目筛选" });
  await expect(subject).toBeInViewport({ ratio: 1 });
  const textbooks = page.getByRole("button", { name: "电子版教材", exact: true });
  await expect(textbooks).toBeInViewport({ ratio: 1 });
  await expect(page.getByText("搜索资料", { exact: true })).toBeVisible();
  const controls = [search, subject, ...await page.getByRole("search", { name: "资料搜索与筛选" }).getByRole("button").all()];
  for (const control of controls) {
    const bounds = await control.boundingBox();
    expect(bounds?.height).toBeGreaterThanOrEqual(44);
    expect(bounds?.width).toBeGreaterThanOrEqual(44);
  }

  await search.focus();
  await page.keyboard.press("Tab");
  await expect(subject).toBeFocused();
  await subject.click();
  const subjectSearch = page.getByRole("searchbox", { name: "搜索科目…" });
  await expect(subjectSearch).toBeFocused();
  await subjectSearch.fill("不存在的科目");
  await expect(page.getByText("无匹配科目", { exact: true })).toBeVisible();
  await subjectSearch.fill("c++");
  const cppOption = page.getByRole("option", { name: /C\+\+/ });
  await expect(cppOption).toContainText("1");
  await page.keyboard.press("Enter");
  await expect(subject).toHaveAttribute("data-value", "C++");
  await expect(subject).toContainText("C++");
  await textbooks.click();
  await expect(textbooks).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("heading", { name: "C++PrimerPlus第6版", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "极限复习笔记", exact: true })).toHaveCount(0);
  await expect(page.getByText("收录资料", { exact: true }).locator("..").locator('span[aria-hidden="true"]')).toHaveText("7");
  await expect(page.getByText("累计下载", { exact: true }).locator("..").locator('span[aria-hidden="true"]')).toHaveText("99");
  const sizes = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, client: document.documentElement.clientWidth }));
  expect(sizes.scroll).toBeLessThanOrEqual(sizes.client);
});

test("readable titles show segments with middle dots while the source title stays raw (#549)", async ({ page }) => {
  await mockCatalog(page);
  const source = MATERIALS.find((material) => material.id === "library-chapter")!;
  await page.route(`**/api/v1/library/materials/${source.id}`, (route) => route.fulfill({
    contentType: "application/json",
    body: JSON.stringify({ material: source, request_id: "req_library_detail" }),
  }));
  await page.goto("/library");
  await expect(page.locator("html")).toHaveAttribute("data-scroll-memory", "ready");

  const card = page.getByRole("link", { name: /2020级 · 第1章/ });
  await expect(card.getByRole("heading", { name: "2020级 · 第1章 · 扫描版 · 含答案", exact: true })).toBeVisible();
  // 公开目录只有免费资料（契约 price 恒为 0）：卡片不再逐张标“免费”，筛选栏也没有价格一组。
  await expect(page.locator("main").getByText("免费", { exact: true })).toHaveCount(0);
  await expect(page.getByRole("group", { name: "资料价格" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "收费", exact: true })).toHaveCount(0);

  await card.click();
  const title = "2020级 · 第1章 · 扫描版 · 含答案";
  await expect(page.getByRole("heading", { level: 1, name: title, exact: true })).toBeVisible();
  await expect(page.getByText("原始标题", { exact: true })).toHaveCount(0);
  await expect(page.locator("main").getByText(source.title, { exact: true })).toHaveCount(0);
  // 易读标题在详情页 H1 展示（原始标题不在用户端展示）。
  await expect(page.getByRole("heading", { level: 1, name: title, exact: true })).toHaveCount(1);
  await expect(page.getByText("收藏功能即将上线")).toHaveCount(0);
  await expect(page.locator("main").getByText("免费", { exact: true })).toHaveCount(0);
  await expect(page.getByRole("link", { name: /下载资料/ })).toBeVisible();
});

test("material intro and clickable knowledge tags render cleanly, filter search, and stay overflow-free at 390px", async ({ page }) => {
  const enrichedMaterials = [
    {
      id: "library-discrete",
      type: "note",
      subject: "离散数学",
      title: "离散数学_笔记_期末复习自总结",
      author: "资料库收录",
      intro: "梳理命题逻辑、布尔代数与图论高频考点，含真题例题，适合考前查漏补缺。",
      tags: ["布尔代数", "命题逻辑", "图论", "期末复习"],
      toc: [],
      pages: [],
      price: 0,
      previewPages: 0,
      downloads: 42,
      downloadAvailable: true,
      fileSize: 20480,
      fileFormat: "pdf",
    },
    {
      id: "library-algo",
      type: "handout",
      subject: "算法设计与分析",
      title: "算法设计与分析_复习讲义_总复习",
      author: "资料库收录",
      intro: "面向算法设计与分析课程总复习，梳理分治、贪心、动态规划与回溯方法。",
      tags: ["动态规划", "分治法", "贪心策略"],
      toc: [],
      pages: [],
      price: 0,
      previewPages: 0,
      downloads: 31,
      downloadAvailable: true,
      fileSize: 51200,
      fileFormat: "pptx",
    },
  ];
  await page.route("**/api/v1/library/materials", (route) => route.fulfill({
    contentType: "application/json",
    body: JSON.stringify({
      materials: enrichedMaterials,
      statistics: {
        releaseId: "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
        materialCount: enrichedMaterials.length,
        downloadStarts: 73,
        countingSince: "2026-08-11T00:00:00Z",
        asOf: "2026-08-11T01:00:00Z",
      },
      request_id: "req_library_intro_tags",
    }),
  }));
  await page.route("**/api/v1/library/materials/library-discrete", (route) => route.fulfill({
    contentType: "application/json",
    body: JSON.stringify({ material: enrichedMaterials[0], request_id: "req_library_discrete" }),
  }));

  // Desktop 1440px: cards show up to 3 tags, search matches intro & tags, clicking tag on detail filters list
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/library");
  const discreteCard = page.getByRole("link", { name: /期末复习自总结/ });
  await expect(discreteCard).toBeVisible();
  await expect(discreteCard.locator("[data-card-tags] span")).toHaveCount(3);
  await expect(discreteCard.getByText("布尔代数", { exact: true })).toBeVisible();

  const search = page.getByLabel("搜索资料");
  await search.fill("动态规划");
  await expect(page.getByRole("link", { name: /总复习/ })).toBeVisible();
  await expect(discreteCard).toHaveCount(0);
  await search.fill("查漏补缺");
  await expect(discreteCard).toBeVisible();

  await discreteCard.click();
  await expect(page.getByText(enrichedMaterials[0].intro, { exact: true })).toBeVisible();
  const tagLinks = page.locator("[data-library-tags] a");
  await expect(tagLinks).toHaveCount(4);
  for (const link of await tagLinks.all()) {
    const box = await link.boundingBox();
    expect(box?.height).toBeGreaterThanOrEqual(44);
    expect(box?.width).toBeGreaterThanOrEqual(44);
  }
  await page.locator("[data-library-tags]").getByRole("link", { name: "布尔代数", exact: true }).click();
  await expect(page).toHaveURL(/\/library\?q=/);
  await expect(page.getByLabel("搜索资料")).toHaveValue("布尔代数");
  await expect(page.getByRole("link", { name: /期末复习自总结/ })).toBeVisible();
  await expect(page.getByRole("link", { name: /总复习/ })).toHaveCount(0);

  // Mobile 390px: zero horizontal overflow on both list and detail
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/library");
  await expect(page.getByRole("link", { name: /期末复习自总结/ })).toBeVisible();
  const listSizes = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, client: document.documentElement.clientWidth }));
  expect(listSizes.scroll).toBeLessThanOrEqual(listSizes.client);

  await page.goto("/library/item/library-discrete");
  await expect(page.getByText(enrichedMaterials[0].intro, { exact: true })).toBeVisible();
  const detailSizes = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, client: document.documentElement.clientWidth }));
  expect(detailSizes.scroll).toBeLessThanOrEqual(detailSizes.client);
});

for (const [index, fileFormat] of ["docx", "txt", "md"].entries()) {
  test(`固定浅底的 ${fileFormat} 封面在深浅主题中均可读`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    const source = { ...MATERIALS[index], fileFormat };
    await mockCatalog(page, [source]);
    const material = { ...source, toc: index ? [] : ["第一章"] };
    await page.route(`**/api/v1/library/materials/${material.id}`, (route) =>
      route.fulfill({ json: { material, request_id: "req_cover_readability" } })
    );
    await page.goto("/library");
    const link = page.locator(`a[href="/library/item/${material.id}"]`);
    const mark = link.locator('[data-library-thumb="binding"] span').last();
    await expect(mark).toHaveText(fileFormat.toUpperCase());
    const lightColor = await mark.evaluate((el) => getComputedStyle(el).color);
    await page.getByRole("button", { name: "切换暗色主题" }).click();
    await expect(page.locator("html")).toHaveClass(/\bdark\b/);
    await expect.soft(mark).toHaveCSS("color", lightColor, { timeout: 1000 });
    await link.click();
    const cover = '[data-library-cover="typeset"]';
    await expect(page.locator(cover)).toBeVisible();
    await page.locator(cover).scrollIntoViewIfNeeded();
    expect.soft(await contrastViolations(page, cover)).toEqual([]);
    await page.getByRole("button", { name: "切换浅色主题" }).click();
    await page.locator(cover).scrollIntoViewIfNeeded();
    expect(await contrastViolations(page, cover)).toEqual([]);
  });
}
