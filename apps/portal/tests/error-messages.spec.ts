import { expect, test, type Page, type Route } from "@playwright/test";
import { libraryCountsFor } from "./support/library-counts";

/**
 * 资料库接口返回 HTML 错误页（反向代理 404、WAF 挑战页）时，首页 01 与 /library
 * 都只给中文、可恢复的提示（#533）：一条主信息加「重试」，有请求编号时显示为错误编号；
 * 不出现 Not Found、接口路径、HTTP 状态文本或内部组件名。
 */

const HTML_404 =
  "<!DOCTYPE html><html><head><title>404 Not Found</title></head><body><h1>Not Found</h1><hr><center>nginx</center></body></html>";
const LEAKS = /Not Found|nginx|\/api\/|Gateway|HTTP|Invalid JSON|DATA SOURCE|OFFLINE|数据源不可用/;

const MATERIAL = {
  id: "11111111-1111-4111-8111-111111111111", type: "note", subject: "高等数学",
  title: "极限复习笔记", author: "资料库收录", intro: "", toc: [], pages: [],
  price: 0, previewPages: 0, downloads: 12, downloadAvailable: true, fileSize: 4096,
};

const CATALOG = {
  materials: [MATERIAL],
  statistics: {
    releaseId: "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
    materialCount: 1,
    downloadStarts: 12,
    countingSince: "2026-08-11T00:00:00Z",
    asOf: "2026-08-11T01:00:00Z",
  },
  request_id: "req_library_ok",
};

/**
 * Fails the library reads with an HTML page until recover() is called: the
 * catalog that /library lists and the type counts the home block shows (#555).
 */
async function breakLibraryCatalog(page: Page, status: number) {
  let broken = true;
  const fail = (route: Route, recovered: unknown) =>
    broken
      ? route.fulfill({
          status,
          headers: { "Content-Type": "text/html", "X-Request-Id": "req_edge404" },
          body: HTML_404,
        })
      : route.fulfill({ json: recovered });
  await page.route("**/api/v1/library/materials", (route) => fail(route, CATALOG));
  await page.route("**/api/v1/library/material-counts", (route) => fail(route, libraryCountsFor(CATALOG.materials)));
  return () => {
    broken = false;
  };
}

test.use({ contextOptions: { reducedMotion: "reduce" } });

for (const [name, status] of [
  ["an HTML 404", 404],
  ["an HTML page served as 200", 200],
] as const) {
  test(`home library block turns ${name} into a Chinese message it can retry`, async ({ page }) => {
    const recover = await breakLibraryCatalog(page, status);
    await page.goto("/");
    await expect(page.locator("html")).toHaveAttribute("data-scroll-memory", "ready");

    const section = page.locator("section").filter({ has: page.getByRole("heading", { name: "资料库", level: 2 }) });
    const alert = section.getByRole("alert");
    await expect(alert).toContainText("服务暂时不可用，请稍后再试。");
    await expect(alert).toContainText("错误编号：req_edge404");
    await expect(section).not.toContainText(LEAKS);
    await expect(page.locator("body")).not.toContainText("Not Found");

    recover();
    await alert.getByRole("button", { name: "重试" }).click();
    await expect(section.getByRole("alert")).toHaveCount(0);
    await expect(section.getByRole("heading", { name: "笔记总结" })).toBeVisible();
  });
}

test("/library turns an HTML 404 into one Chinese message with retry", async ({ page }) => {
  const recover = await breakLibraryCatalog(page, 404);
  await page.goto("/library");
  await expect(page.locator("html")).toHaveAttribute("data-scroll-memory", "ready");

  const alert = page.locator("main").getByRole("alert");
  await expect(alert).toContainText("资料库暂时无法加载，请稍后重试。");
  await expect(alert).toContainText("错误编号：req_edge404");
  await expect(alert).not.toContainText("服务暂时不可用，请稍后再来");
  await expect(page.locator("main")).not.toContainText(LEAKS);
  // 失败只说一次：书架区不再叠一句空状态。
  await expect(page.locator("main")).not.toContainText("加载不出来");
  await expect(page.getByText(/资料库当前暂无公开资料|无匹配资料/)).toHaveCount(0);

  recover();
  await alert.getByRole("button", { name: "重试" }).click();
  await expect(page.locator("main").getByRole("alert")).toHaveCount(0);
  await expect(page.getByRole("link", { name: /极限复习笔记/ })).toBeVisible();
});

test("/food says a failed ranking load once, in the error banner only (#549)", async ({ page }) => {
  await page.route("**/api/v1/food/posts", (route) =>
    route.fulfill({
      status: 503,
      json: { error: { code: "DEPENDENCY_UNAVAILABLE", message: "unavailable" }, request_id: "req_food_down" },
    })
  );
  await page.goto("/food");
  await expect(page.locator("html")).toHaveAttribute("data-scroll-memory", "ready");

  const alert = page.locator("main").getByRole("alert");
  await expect(alert).toHaveCount(1);
  await expect(alert.getByRole("button", { name: "重试" })).toBeVisible();
  await expect(alert).toContainText("错误编号：req_food_down");
  // 与 /library、/campus 一致：失败只由提示条说明，列表区不再叠一句空状态。
  await expect(page.getByText(/榜单暂时加载不出来/)).toHaveCount(0);
  await expect(page.locator("main")).not.toContainText(LEAKS);
  // 筛选行右侧的状态也不再说还在同步：请求已经失败了。
  await expect(page.locator("main")).not.toContainText("同步中");
});

/**
 * 互助单详情分清两种失败（与资料详情、美食详情一致）：单子不存在时只显示 404 页；
 * 服务不可用、返回 HTML 或断网时说明暂时读不到，并给「重试」。
 */
const CAMPUS_ITEM = {
  id: "campus-bookcase", type: "sell", category: "flea", title: "九成新书架", desc: "宿舍搬家出",
  price: 20, seller: "同学乙", credit: 0, dealsDone: 0, wants: 0, place: "金明校区", status: "open", time: "2026-09-21",
};

test("a campus item that does not exist says so once, without an error line or retry", async ({ page }) => {
  await page.route(`**/api/v1/campus/items/${CAMPUS_ITEM.id}`, (route) =>
    route.fulfill({ status: 404, json: { error: "not_found", request_id: "req_campus_gone" } })
  );
  await page.goto(`/campus/item/${CAMPUS_ITEM.id}`);
  await expect(page.locator("html")).toHaveAttribute("data-scroll-memory", "ready");

  const main = page.locator("main");
  await expect(main.getByText("单子不存在或已下架", { exact: true })).toBeVisible();
  await expect(main).toContainText("404 / NOT FOUND");
  // 不存在就只说不存在：不叠一句“稍后再试”，也不给帮不上忙的重试。
  await expect(main.getByRole("alert")).toHaveCount(0);
  await expect(main).not.toContainText(/暂时不可用|稍后|重试/);
  await expect(main.locator("[data-back-link]")).toHaveAttribute("href", "/campus");
});

const CAMPUS_FAILURES = [
  {
    name: "is unavailable",
    message: "服务暂时不可用，请稍后再试。",
    requestId: "req_campus_down",
    fail: (route: Route) =>
      route.fulfill({ status: 503, json: { error: "upstream_unavailable", request_id: "req_campus_down" } }),
  },
  {
    name: "comes back as an HTML page",
    message: "服务暂时不可用，请稍后再试。",
    requestId: null,
    fail: (route: Route) => route.fulfill({ status: 200, contentType: "text/html", body: HTML_404 }),
  },
  {
    name: "cannot be reached",
    message: "网络连接失败，请检查网络后重试。",
    requestId: null,
    fail: (route: Route) => route.abort("internetdisconnected"),
  },
];

for (const failure of CAMPUS_FAILURES) {
  test(`a campus item that ${failure.name} is not reported as missing and can be retried`, async ({ page }) => {
    let broken = true;
    await page.route(`**/api/v1/campus/items/${CAMPUS_ITEM.id}`, (route) =>
      broken
        ? failure.fail(route)
        : route.fulfill({ json: { item: CAMPUS_ITEM, messages: [], request_id: "req_campus_item" } })
    );
    await page.goto(`/campus/item/${CAMPUS_ITEM.id}`);
    await expect(page.locator("html")).toHaveAttribute("data-scroll-memory", "ready");

    const main = page.locator("main");
    const alert = main.getByRole("alert");
    await expect(alert).toContainText(failure.message);
    if (failure.requestId) await expect(alert).toContainText(`错误编号：${failure.requestId}`);
    else await expect(alert).not.toContainText("错误编号");
    // 暂时读不到不等于单子不存在。
    await expect(main).not.toContainText(/404|NOT FOUND|不存在或已下架/);
    await expect(main).not.toContainText(LEAKS);
    await expect(main.locator("[data-back-link]")).toHaveAttribute("href", "/campus");

    broken = false;
    await alert.getByRole("button", { name: "重试" }).click();
    await expect(main.getByRole("heading", { level: 1, name: CAMPUS_ITEM.title })).toBeVisible();
    await expect(main.getByRole("alert")).toHaveCount(0);
  });
}

/**
 * 每个出错提示条在有请求编号时都显示错误编号（#554），方便用户提工单时附上；
 * Gateway 自己的中文提示原样展示，其余仍是各页面自己的中文兜底。
 */
const UNAVAILABLE_PAGES = [
  {
    name: "a food post",
    path: "/food/post/post-unavailable",
    endpoint: "**/api/v1/food/posts/post-unavailable",
    body: { error: "food_service_unavailable", message: "服务暂时不可用，请稍后再来", request_id: "req_food_post_down" },
    message: "服务暂时不可用，请稍后再来",
  },
  {
    name: "the campus list",
    path: "/campus",
    endpoint: "**/api/v1/campus/items",
    body: { error: "upstream_unavailable", request_id: "req_campus_list_down" },
    message: "互助信息暂时无法加载，请重试。",
  },
  {
    name: "a library material",
    path: `/library/item/${MATERIAL.id}`,
    endpoint: `**/api/v1/library/materials/${MATERIAL.id}`,
    body: { error: "LIBRARY_TEMPORARILY_UNAVAILABLE", message: "资料库暂时无法加载，请稍后重试。", request_id: "req_material_down" },
    message: "资料详情暂时无法加载，请稍后重试。",
  },
  {
    name: "the favorites overview",
    path: "/practice/favorites",
    endpoint: "**/api/v1/practice/favorites",
    body: { error: "practice favorites are temporarily unavailable", message: "收藏暂时不可用，请稍后再试", request_id: "req_favorites_down" },
    message: "收藏暂时不可用，请稍后再试",
  },
  {
    name: "a favorites folder",
    path: "/practice/favorites/bank-down",
    endpoint: "**/api/v1/practice/banks/bank-down/favorites",
    body: { error: "practice favorites are temporarily unavailable", message: "收藏暂时不可用，请稍后再试", request_id: "req_folder_down" },
    message: "收藏暂时不可用，请稍后再试",
  },
];

for (const failure of UNAVAILABLE_PAGES) {
  test(`${failure.name} that cannot be read shows its error number (#554)`, async ({ page }) => {
    await page.route(failure.endpoint, (route) => route.fulfill({ status: 503, json: failure.body }));
    await page.goto(failure.path);
    await expect(page.locator("html")).toHaveAttribute("data-scroll-memory", "ready");

    const alert = page.locator("main").getByRole("alert");
    await expect(alert).toContainText(failure.message);
    await expect(alert).toContainText(`错误编号：${failure.body.request_id}`);
    await expect(page.locator("main")).not.toContainText(LEAKS);
  });
}

test("a library failure opens an editable ticket with only the path and error number", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 720 });
  await breakLibraryCatalog(page, 404);
  await page.route("**/api/v1/session", (route) => route.fulfill({
    json: { user_id: "11111111-1111-4111-8111-111111111111", display_name: "同学", expires_at: "2030-01-01T00:00:00Z" },
  }));
  await page.route("**/api/v1/account/tickets", (route) => {
    expect(route.request().method()).toBe("GET");
    return route.fulfill({ json: { data: { tickets: [] }, request_id: "req_list" } });
  });
  await page.goto("/library?search=private#section");
  const alert = page.locator("main").getByRole("alert");
  await expect(alert.getByRole("button", { name: "重试" })).toBeVisible();
  await alert.getByRole("link", { name: "提交工单" }).click();
  await expect(page).toHaveURL(/\/account\/tickets\?source=%2Flibrary&request_id=req_edge404$/);
  await expect(page.getByLabel("问题说明")).toHaveValue("出错页面：/library\n错误编号：req_edge404\n\n");
  await page.getByLabel("标题").fill("无法查看资料");
  await expect(page.getByLabel("标题")).toHaveValue("无法查看资料");
});

test("ticket sign-in keeps the error context but drops unrelated parameters", async ({ page }) => {
  await page.route("**/api/v1/session", (route) => route.fulfill({ status: 401, json: {} }));
  await page.goto("/account/tickets?source=%2Flibrary&request_id=req_edge404&extra=private");
  await expect(page).toHaveURL((url) => url.pathname === "/account/login" &&
    url.searchParams.get("next") === "/account/tickets?source=%2Flibrary&request_id=req_edge404");
});
