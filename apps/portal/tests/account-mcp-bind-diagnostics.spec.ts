import { expect, test, type Page } from "@playwright/test";
import { contrastViolations, revealTextBackgrounds } from "./support/color-contrast";
import { expectTouchTargets } from "./support/touch-targets";
import { typographyViolations } from "./support/typography";

const SESSION = {
  user_id: "11111111-1111-4111-8111-111111111111",
  display_name: "小河同学",
  expires_at: "2030-01-01T00:00:00Z",
};

const MCP_SNAPSHOT = {
  configured: true,
  user: { user_id: SESSION.user_id, display_name: SESSION.display_name },
  public_mcp_url: "https://henukit.cn/mcp/public",
  personal_mcp_url: "https://henukit.cn/mcp/personal",
  library_mcp_url: "https://henukit.cn/mcp/library",
  kb_mcp_url: "https://henukit.cn/mcp/kb",
  public_tools: [{ name: "campus_calendar", description: "查询河南大学校历与周次" }],
  personal_read_tools: [{ name: "query_schedule", description: "查询个人课表" }],
  personal_write_tools: [],
  campus_account: { bound: false, degraded: false, warning: "" },
  tokens: [],
  recent_calls: [],
};

async function installMcpMocks(
  page: Page,
  bindResponse: { status: number; body: Record<string, unknown> }
) {
  await page.route("**/api/v1/session", async (route) => {
    await route.fulfill({ contentType: "application/json", body: JSON.stringify(SESSION) });
  });
  await page.route("**/api/v1/account/mcp", async (route) => {
    await route.fulfill({ contentType: "application/json", body: JSON.stringify(MCP_SNAPSHOT) });
  });
  await page.route("**/api/v1/account/mcp/campus-account/bind", async (route) => {
    await route.fulfill({
      status: bindResponse.status,
      contentType: "application/json",
      body: JSON.stringify(bindResponse.body),
    });
  });
}

async function submitCampusBind(page: Page) {
  await page.goto("/account/mcp", { waitUntil: "networkidle" });
  await expect(page.getByRole("heading", { name: "校园账号绑定" })).toBeVisible();
  await page.locator('input[name="username"]').fill("2026000001");
  await page.locator('input[name="password"]').fill("sample-pass-not-real");
  await page.getByRole("button", { name: "绑定校园账号" }).click();
}

test("JW_REDIRECT_FAILED discloses sanitized diagnostics, copies without credentials, and passes contrast/touch/typography checks", async ({
  page,
}) => {
  await page.addInitScript(() => {
    let copiedText = "";
    Object.defineProperty(window, "__copiedDiagnostics", {
      configurable: true,
      get: () => copiedText,
    });
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: {
        writeText: async (text: string) => {
          copiedText = text;
        },
      },
    });
  });

  await installMcpMocks(page, {
    status: 400,
    body: {
      error: "JW_REDIRECT_FAILED",
      error_code: "JW_REDIRECT_FAILED",
      message: "统一认证已通过，但跳转回教务系统（xk.henu.edu.cn）时未完成。",
      action_hint: "请稍后重试；若教务系统正值高峰或维护，可先在浏览器确认能否进入 xk.henu.edu.cn，必要时携带排查编号反馈给维护人员。",
      stage: "jw_redirect",
      reason: "redirect_blocked",
      detail_code: "host_not_allowed",
      retryable: true,
      http_status: 302,
      request_id: "req_jw_redirect_20261229",
      req_id: "req_jw_redirect_20261229",
      redirect_reason: "host_not_allowed",
      from_host: "ids",
      to_host: "xk",
    },
  });

  await page.setViewportSize({ width: 1440, height: 900 });
  await submitCampusBind(page);

  const card = page.locator('[data-campus-bind-error="JW_REDIRECT_FAILED"]');
  await expect(card).toBeVisible();
  await expect(card).toContainText("统一认证已通过，但跳转回教务系统（xk.henu.edu.cn）时未完成。");
  await expect(card).toContainText("可重试");

  const toggle = card.getByRole("button", { name: /排查详情/ });
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  await expect(card).toContainText("jw_redirect");
  await expect(card).toContainText("host_not_allowed");
  await expect(card).toContainText("ids → xk");
  await expect(card).toContainText("req_jw_redirect_20261229");

  await card.getByRole("button", { name: "复制排查信息" }).click();
  await expect(card.getByRole("button", { name: "已复制排查信息" })).toBeVisible();
  const copied = await page.evaluate(() => (window as unknown as { __copiedDiagnostics: string }).__copiedDiagnostics);
  expect(copied).toContain("error_code: JW_REDIRECT_FAILED");
  expect(copied).toContain("redirect_reason: host_not_allowed");
  expect(copied).toContain("redirect_hosts: ids -> xk");
  expect(copied).toContain("request_id: req_jw_redirect_20261229");
  expect(copied).not.toContain("2026000001");
  expect(copied).not.toContain("sample-pass-not-real");

  await revealTextBackgrounds(page);
  expect(await contrastViolations(page, '[data-campus-bind-error="JW_REDIRECT_FAILED"]')).toEqual([]);
  expect(await typographyViolations(page)).toEqual([]);
  await expectTouchTargets(page, "desktop JW_REDIRECT_FAILED card", {
    within: '[data-campus-bind-error="JW_REDIRECT_FAILED"]',
  });

  // Mobile 390x844 check: zero horizontal overflow, contrast, typography, and 44px touch targets.
  await page.setViewportSize({ width: 390, height: 844 });
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow).toBeLessThanOrEqual(1);
  expect(await contrastViolations(page, '[data-campus-bind-error="JW_REDIRECT_FAILED"]')).toEqual([]);
  expect(await typographyViolations(page)).toEqual([]);
  await expectTouchTargets(page, "mobile JW_REDIRECT_FAILED card", {
    within: '[data-campus-bind-error="JW_REDIRECT_FAILED"]',
  });
});

test("IDS_CAPTCHA_REQUIRED and IDS_INVALID_CREDENTIALS render non-retryable actionable guidance", async ({
  page,
}) => {
  await installMcpMocks(page, {
    status: 400,
    body: {
      error: "IDS_CAPTCHA_REQUIRED",
      error_code: "IDS_CAPTCHA_REQUIRED",
      stage: "ids_form",
      reason: "captcha_required",
      detail_code: "captcha_required",
      retryable: false,
      http_status: 400,
      request_id: "req_ids_captcha_20261229",
    },
  });

  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.setViewportSize({ width: 1440, height: 900 });
  await submitCampusBind(page);

  const captchaCard = page.locator('[data-campus-bind-error="IDS_CAPTCHA_REQUIRED"]');
  await expect(captchaCard).toBeVisible();
  await expect(captchaCard).toContainText("需先处理");
  await expect(captchaCard).toContainText("统一认证当前需要图形或滑动验证码");
  await expect(captchaCard.getByRole("link", { name: /前往统一认证/ })).toHaveAttribute(
    "href",
    "https://ids.henu.edu.cn"
  );

  // Switch mock to IDS_INVALID_CREDENTIALS and verify username preservation + password clearing.
  await page.unroute("**/api/v1/account/mcp/campus-account/bind");
  await page.route("**/api/v1/account/mcp/campus-account/bind", async (route) => {
    await route.fulfill({
      status: 400,
      contentType: "application/json",
      body: JSON.stringify({
        error: "IDS_INVALID_CREDENTIALS",
        error_code: "IDS_INVALID_CREDENTIALS",
        stage: "ids_submit",
        reason: "invalid_credentials",
        detail_code: "invalid_credentials",
        retryable: false,
        http_status: 400,
        request_id: "req_ids_invalid_20261229",
      }),
    });
  });

  await page.locator('input[name="password"]').fill("another-sample-pass");
  await page.getByRole("button", { name: "绑定校园账号" }).click();

  const invalidCard = page.locator('[data-campus-bind-error="IDS_INVALID_CREDENTIALS"]');
  await expect(invalidCard).toBeVisible();
  await expect(invalidCard).toContainText("统一认证提示学号或密码错误，请核对后重试。");
  await expect(page.locator('input[name="username"]')).toHaveValue("2026000001");
  await expect(page.locator('input[name="password"]')).toHaveValue("");
  await invalidCard.getByRole("button", { name: "核对学号与密码" }).click();
  await expect(page.locator('input[name="username"]')).toBeFocused();
});
