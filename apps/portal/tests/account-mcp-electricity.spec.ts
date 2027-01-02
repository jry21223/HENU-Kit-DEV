import { mkdirSync } from "node:fs";
import path from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { contrastViolations, revealTextBackgrounds } from "./support/color-contrast";
import { expectTouchTargets } from "./support/touch-targets";
import { typographyViolations } from "./support/typography";

const SESSION = {
  user_id: "11111111-1111-4111-8111-111111111111",
  display_name: "小河同学",
  expires_at: "2030-01-01T00:00:00Z",
};

const SCREENSHOT_DIR = process.env.ELECTRICITY_SCREENSHOT_DIR?.trim() || "";

async function maybeShot(page: Page, filename: string) {
  if (!SCREENSHOT_DIR) return;
  mkdirSync(SCREENSHOT_DIR, { recursive: true });
  await page.evaluate(() => {
    const el = document.querySelector('[data-electricity-section="true"]');
    if (!el) return;
    const top = Math.max(0, window.scrollY + el.getBoundingClientRect().top - 64);
    window.scrollTo({ top, behavior: "instant" as ScrollBehavior });
  });
  await page.waitForTimeout(150);
  await page.screenshot({ path: path.join(SCREENSHOT_DIR, filename), fullPage: false });
}

function makeSnapshot(overrides: {
  campusBound?: boolean;
  electricity: Record<string, unknown>;
}) {
  return {
    configured: true,
    user: { user_id: SESSION.user_id, display_name: SESSION.display_name },
    public_mcp_url: "https://henukit.cn/mcp/public",
    personal_mcp_url: "https://henukit.cn/mcp/personal",
    library_mcp_url: "https://henukit.cn/mcp/library",
    kb_mcp_url: "https://henukit.cn/mcp/kb",
    public_tools: [{ name: "campus_calendar", description: "查询河南大学校历与周次" }],
    personal_read_tools: [{ name: "query_electricity", description: "只读查询本人宿舍电表余量" }],
    personal_write_tools: [],
    campus_account: { bound: overrides.campusBound ?? true, degraded: false, warning: "" },
    electricity: overrides.electricity,
    tokens: [],
    recent_calls: [],
  };
}

async function installBaseRoutes(page: Page, snapshot: Record<string, unknown>) {
  await page.route("**/api/v1/session", async (route) => {
    await route.fulfill({ contentType: "application/json", body: JSON.stringify(SESSION) });
  });
  await page.route("**/api/v1/account/mcp", async (route) => {
    await route.fulfill({ contentType: "application/json", body: JSON.stringify(snapshot) });
  });
}

async function installCatalogRoutes(page: Page) {
  await page.route("**/api/v1/account/mcp/electricity/catalog**", async (route) => {
    const url = new URL(route.request().url());
    const level = url.searchParams.get("level");
    const areaId = url.searchParams.get("area_id");
    const buildId = url.searchParams.get("build_id");

    let items: Array<{ id: string; name: string }> = [];
    if (level === "campus") {
      items = [
        { id: "jm", name: "金明校区" },
        { id: "lzh", name: "龙子湖校区" },
      ];
    } else if (level === "building" && areaId === "jm") {
      items = [{ id: "jm26", name: "东苑26号公寓" }];
    } else if (level === "building" && areaId === "lzh") {
      items = [{ id: "lzh2", name: "二斋" }];
    } else if (level === "floor" && buildId === "jm26") {
      items = [{ id: "f6", name: "6层" }];
    } else if (level === "floor" && buildId === "lzh2") {
      items = [{ id: "f2", name: "2层" }];
    } else if (level === "room" && buildId === "jm26") {
      items = [
        { id: "r638", name: "638房间" },
        { id: "r639", name: "639房间" },
      ];
    } else if (level === "room" && buildId === "lzh2") {
      items = [{ id: "r205", name: "205房间" }];
    }
    await route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({ level, items, cached_at: "2027-01-02T03:00:00Z" }),
    });
  });
}

async function pickOption(page: Page, triggerId: string, optionLabel: string) {
  await page.locator(`#${triggerId}`).click();
  await page.getByRole("option", { name: optionLabel, exact: true }).click();
}

async function assertElectricityA11y(page: Page, label: string) {
  await revealTextBackgrounds(page);
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow, `${label} horizontal overflow`).toBeLessThanOrEqual(1);
  expect(await contrastViolations(page, '[data-electricity-section="true"]'), `${label} contrast`).toEqual([]);
  expect(await typographyViolations(page), `${label} typography`).toEqual([]);
  await expectTouchTargets(page, label, { within: '[data-electricity-section="true"]' });

  const text = await page.locator('[data-electricity-section="true"]').innerText();
  for (const forbidden of ["学生自主运营", "roomverify", "cookie", "referer", "schoolcode", "payProId", "businesstype", "17wanxiao"]) {
    expect(text, `${label} leaked forbidden text ${forbidden}`).not.toContain(forbidden);
  }
}

test("not_configured degrades gracefully on mobile and desktop", async ({ page }) => {
  await installBaseRoutes(page, makeSnapshot({
    campusBound: true,
    electricity: { provider_configured: false, account_bound: true, bound: false },
  }));

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/account/mcp", { waitUntil: "networkidle" });
  const section = page.locator('[data-electricity-section="true"]');
  await expect(section.locator('[data-electricity-state="not_configured"]')).toBeVisible();
  await expect(section).toContainText("宿舍电表查询暂未开通");
  await assertElectricityA11y(page, "mobile 390x844 not_configured");
  await maybeShot(page, "mobile-390x844-01-not-configured.png");

  await page.setViewportSize({ width: 1440, height: 900 });
  await assertElectricityA11y(page, "desktop 1440x900 not_configured");
  await maybeShot(page, "desktop-1440x900-light-01-not-configured.png");
});

test("account_unbound guides focus back to campus username input", async ({ page }) => {
  await installBaseRoutes(page, makeSnapshot({
    campusBound: false,
    electricity: { provider_configured: true, account_bound: false, bound: false },
  }));

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/account/mcp", { waitUntil: "networkidle" });
  const section = page.locator('[data-electricity-section="true"]');
  await expect(section.locator('[data-electricity-state="account_unbound"]')).toBeVisible();
  await expect(section).toContainText("需先绑定校园账号");
  await assertElectricityA11y(page, "mobile 390x844 account_unbound");
  await maybeShot(page, "mobile-390x844-02-account-unbound.png");

  await section.getByRole("button", { name: "前往绑定校园账号" }).click();
  await expect(page.locator('input[name="username"]')).toBeFocused();
});

test("cascading bind flow covers dual-meter, Longzihu single-meter, bound summary, unbind, and short mobile viewport", async ({ page }) => {
  await installBaseRoutes(page, makeSnapshot({
    campusBound: true,
    electricity: { provider_configured: true, account_bound: true, bound: false },
  }));
  await installCatalogRoutes(page);

  await page.route("**/api/v1/account/mcp/electricity/bind", async (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    expect(body).toEqual({
      area_id: "jm",
      build_id: "jm26",
      level_id: "f6",
      room: "638房间",
    });
    await route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        electricity: {
          provider_configured: true,
          account_bound: true,
          bound: true,
          campus: "金明校区",
          building: "东苑26号公寓",
          floor: "6层",
          room: "638房间",
          dorm_label: "金明校区 · 东苑26号公寓 6层 638房间",
          meters: [
            { meter: "aircon", label: "空调表" },
            { meter: "lighting", label: "照明表" },
          ],
          bound_at: "2027-01-02T03:00:00Z",
        },
        message: "宿舍电表已绑定。",
      }),
    });
  });

  await page.route("**/api/v1/account/mcp/electricity/unbind", async (route) => {
    expect(route.request().postDataJSON()).toEqual({});
    await route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        electricity: { provider_configured: true, account_bound: true, bound: false },
      }),
    });
  });

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/account/mcp", { waitUntil: "networkidle" });
  const section = page.locator('[data-electricity-section="true"]');
  await expect(section.locator('[data-electricity-state="unbound"]')).toBeVisible();

  // Select Longzihu single-meter first to verify unknown-meter hint.
  await pickOption(page, "electricity-campus", "龙子湖校区");
  await pickOption(page, "electricity-building", "二斋");
  await expect(section).toContainText("表型待确认");
  await assertElectricityA11y(page, "mobile 390x844 longzihu hint");
  await maybeShot(page, "mobile-390x844-04-longzihu-single-meter.png");

  // Switch to Jinming dual-meter building and complete all 4 levels.
  await pickOption(page, "electricity-campus", "金明校区");
  await pickOption(page, "electricity-building", "东苑26号公寓");
  await pickOption(page, "electricity-floor", "6层");
  await pickOption(page, "electricity-room", "638房间");
  await expect(section).toContainText("将自动同时关联两块电表");
  await assertElectricityA11y(page, "mobile 390x844 unbound form filled");
  await maybeShot(page, "mobile-390x844-03-unbound-form-filled.png");

  await page.setViewportSize({ width: 390, height: 664 });
  await assertElectricityA11y(page, "mobile 390x664 unbound form filled");
  await maybeShot(page, "mobile-390x664-03-unbound-form-filled.png");

  // Bind and check summary card.
  await section.getByRole("button", { name: "绑定宿舍电表" }).click();
  await expect(section.locator('[data-electricity-state="bound"]')).toBeVisible();
  await expect(section).toContainText("空调表");
  await expect(section).toContainText("照明表");
  await expect(section).toContainText("宿舍电表已绑定。");
  await assertElectricityA11y(page, "mobile 390x664 bound summary");
  await maybeShot(page, "mobile-390x664-05-bound-dual-meter.png");

  await page.setViewportSize({ width: 390, height: 844 });
  await assertElectricityA11y(page, "mobile 390x844 bound summary");
  await maybeShot(page, "mobile-390x844-05-bound-dual-meter.png");

  await page.setViewportSize({ width: 1440, height: 900 });
  await assertElectricityA11y(page, "desktop 1440x900 light bound summary");
  await maybeShot(page, "desktop-1440x900-light-05-bound-dual-meter.png");

  await page.emulateMedia({ colorScheme: "dark" });
  await assertElectricityA11y(page, "desktop 1440x900 dark-emulated bound summary");
  await maybeShot(page, "desktop-1440x900-dark-emulated-05-bound-dual-meter.png");

  // Unbind returns to cascading form.
  await page.emulateMedia({ colorScheme: "light" });
  await section.getByRole("button", { name: "解除电表绑定" }).click();
  await expect(section.locator('[data-electricity-state="unbound"]')).toBeVisible();
  await expect(section).toContainText("已解除宿舍电表绑定。");
});

test("closed-set errors distinguish upstream maintenance from ambiguous room candidates", async ({ page }) => {
  await installBaseRoutes(page, makeSnapshot({
    campusBound: true,
    electricity: { provider_configured: true, account_bound: true, bound: false },
  }));
  await installCatalogRoutes(page);

  let mode: "session_expired" | "ambiguous" = "session_expired";
  await page.route("**/api/v1/account/mcp/electricity/bind", async (route) => {
    if (mode === "session_expired") {
      await route.fulfill({
        status: 503,
        contentType: "application/json",
        body: JSON.stringify({
          error: "ELECTRICITY_SESSION_EXPIRED",
          error_code: "ELECTRICITY_SESSION_EXPIRED",
          message: "upstream raw cookie leaked",
          request_id: "req_elec_maint_01",
        }),
      });
    } else {
      await route.fulfill({
        status: 409,
        contentType: "application/json",
        body: JSON.stringify({
          error: "ELECTRICITY_ROOM_AMBIGUOUS",
          error_code: "ELECTRICITY_ROOM_AMBIGUOUS",
          request_id: "req_elec_ambig_02",
          candidates: [
            { campus: "金明校区", building: "东苑26号公寓", floor: "5层", room: "638房间" },
            { campus: "金明校区", building: "东苑26号公寓", floor: "6层", room: "638房间" },
          ],
        }),
      });
    }
  });

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/account/mcp", { waitUntil: "networkidle" });
  const section = page.locator('[data-electricity-section="true"]');

  await pickOption(page, "electricity-campus", "金明校区");
  await pickOption(page, "electricity-building", "东苑26号公寓");
  await pickOption(page, "electricity-floor", "6层");
  await pickOption(page, "electricity-room", "638房间");
  await section.getByRole("button", { name: "绑定宿舍电表" }).click();

  const expiredAlert = section.locator('[data-electricity-error="ELECTRICITY_SESSION_EXPIRED"]');
  await expect(expiredAlert).toBeVisible();
  await expect(expiredAlert).toContainText("无需重新绑定校园账号");
  await expect(expiredAlert).not.toContainText("upstream raw cookie");
  await assertElectricityA11y(page, "mobile 390x844 session expired");
  await maybeShot(page, "mobile-390x844-06-error-session-expired.png");

  mode = "ambiguous";
  await section.getByRole("button", { name: "绑定宿舍电表" }).click();
  const ambigAlert = section.locator('[data-electricity-error="ELECTRICITY_ROOM_AMBIGUOUS"]');
  await expect(ambigAlert).toBeVisible();
  await expect(ambigAlert).toContainText("5层");
  await expect(ambigAlert).toContainText("6层");
  await assertElectricityA11y(page, "mobile 390x844 ambiguous room");
  await maybeShot(page, "mobile-390x844-07-error-ambiguous.png");

  await page.setViewportSize({ width: 1440, height: 900 });
  await assertElectricityA11y(page, "desktop 1440x900 ambiguous room");
  await maybeShot(page, "desktop-1440x900-light-07-error-ambiguous.png");
});
