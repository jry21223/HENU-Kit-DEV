import { expect, test } from "@playwright/test";

test("Account Center requests a login code through the bounded status contract", async ({
  page,
}) => {
  await page.addInitScript(() => {
    window.localStorage.clear();
  });
  let bootstrapCalls = 0;
  let codeCalls = 0;
  await page.route("**/account-auth/account/bootstrap?flow=login", async (route) => {
    bootstrapCalls += 1;
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: {
          flow: "login",
          csrf_token: "csrf-token-with-at-least-thirty-two-characters",
        },
        request_id: "req_browser_account_bootstrap",
      }),
    });
  });
  await page.route("**/account-auth/login/code", async (route) => {
    codeCalls += 1;
    const request = route.request();
    expect(request.headers()["accept"]).toBe("application/json");
    expect(request.headers()["x-henukit-form-response"]).toBe("status");
    expect(request.postData()).toBe(
      "csrf_token=csrf-token-with-at-least-thirty-two-characters&email=student%40henu.edu.cn&return_to=%2Fapi%2Fv1%2Fauth%2Flogin%3Freturn_to%3D%252Faccount"
    );
    await route.fulfill({
      status: 204,
      headers: { "X-Verification-Expires": "2026-08-24T07:30:00Z" },
    });
  });

  await page.goto("/account/login", { waitUntil: "networkidle" });
  const email = page.getByLabel("学校邮箱");
  await email.fill("student");
  await expect(page.getByText("将发送至 student@henu.edu.cn")).toBeVisible();
  await page.getByRole("button", { name: "发送验证码" }).click();

  await expect(page.getByText("验证码已发送，请查收学校邮箱。")).toBeVisible();
  // 发出验证码的结果由 status 告诉读屏软件，焦点不用离开发送按钮。
  await expect(page.getByRole("status").filter({ hasText: "验证码已发送" })).toHaveText(
    "验证码已发送，请查收学校邮箱。"
  );
  expect(bootstrapCalls).toBe(1);
  expect(codeCalls).toBe(1);
});

test("Account Center announces field errors and ties them to their inputs", async ({ page }) => {
  await page.addInitScript(() => window.localStorage.clear());
  await page.goto("/account/login", { waitUntil: "networkidle" });

  // 验证码登录，什么都没填就提交：两条错误都作为 alert 读出，并挂在各自的输入框上。
  await page.getByRole("button", { name: "登录", exact: true }).click();
  const email = page.getByLabel("学校邮箱");
  const code = page.getByLabel("邮箱验证码");
  // Next 自带的路由播报也是 role="alert"，只看正文里的提示。
  const alerts = page.locator("main").getByRole("alert");
  await expect(alerts).toHaveText(["请输入邮箱前缀（自动补全 @henu.edu.cn）", "请输入 6 位数字验证码"]);
  await expect(email).toHaveAttribute("aria-invalid", "true");
  await expect(email).toHaveAccessibleDescription(/请输入邮箱前缀（自动补全 @henu\.edu\.cn）/);
  await expect(code).toHaveAttribute("aria-invalid", "true");
  await expect(code).toHaveAccessibleDescription("请输入 6 位数字验证码");

  // 密码登录的字段错误同样挂在密码框上；改对的字段不再标为无效。
  await page.getByRole("button", { name: "密码登录" }).click();
  await email.fill("student");
  await page.getByRole("button", { name: "登录", exact: true }).click();
  const password = page.getByLabel("密码 / PASSWORD");
  await expect(alerts).toHaveText(["密码至少 10 个字符"]);
  await expect(password).toHaveAttribute("aria-invalid", "true");
  await expect(password).toHaveAccessibleDescription("密码至少 10 个字符");
  await expect(email).not.toHaveAttribute("aria-invalid", "true");
});

test("Account Center shows actionable Bootstrap failures without backend details", async ({
  page,
}) => {
  await page.addInitScript(() => {
    window.localStorage.clear();
  });
  await page.route("**/account-auth/account/bootstrap?flow=login", async (route) => {
    await route.fulfill({
      status: 503,
      contentType: "application/json",
      body: JSON.stringify({
        error: { code: "DEPENDENCY_UNAVAILABLE", message: "redis unavailable" },
        request_id: "req_browser_account_unavailable",
      }),
    });
  });

  await page.goto("/account/login", { waitUntil: "networkidle" });
  const email = page.getByLabel("学校邮箱");
  await email.fill("student");
  await expect(page.getByText("将发送至 student@henu.edu.cn")).toBeVisible();
  await page.getByRole("button", { name: "发送验证码" }).click();

  await expect(page.getByText("登录服务暂时不可用，请稍后再试")).toBeVisible();
  await expect(page.getByText("redis unavailable")).toHaveCount(0);
});

test("Account Center resumes a trusted Portal OAuth continuation after password login", async ({
  page,
}) => {
  await page.addInitScript(() => window.localStorage.clear());
  const continuation = "opaque-browser-continuation";
  let resumeCalls = 0;
  await page.route(
    `**/account-auth/account/bootstrap?flow=login&continuation=${continuation}`,
    async (route) => {
      expect(route.request().headers()["referer"]).toBeUndefined();
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: {
            flow: "login",
            csrf_token: "csrf-token-with-at-least-thirty-two-characters",
            continuation: { available: true, product_name: "HENU Kit" },
          },
          request_id: "req_browser_continuation",
        }),
      });
    }
  );
  await page.route("**/account-auth/login/password", async (route) => {
    expect(route.request().postData()).toBe(
      "csrf_token=csrf-token-with-at-least-thirty-two-characters&email=student%40henu.edu.cn&password=correct+horse+battery+staple&return_to=%2Fapi%2Fv1%2Fauth%2Flogin%3Freturn_to%3D%252Faccount"
    );
    await route.fulfill({ status: 204 });
  });
  await page.route("**/account-auth/account/continuation/resume", async (route) => {
    resumeCalls += 1;
    expect(route.request().method()).toBe("POST");
    expect(route.request().postData()).toBe(
      "continuation=opaque-browser-continuation&csrf_token=csrf-token-with-at-least-thirty-two-characters"
    );
    await route.fulfill({
      status: 200,
      contentType: "text/html",
      body: "<!doctype html><title>resumed</title><p>OAuth resumed</p>",
    });
  });

  const accountResponse = await page.goto(`/account/login?continuation=${continuation}&product_name=伪造产品`, {
    waitUntil: "networkidle",
  });
  expect(accountResponse?.headers()["referrer-policy"]).toBe("no-referrer");
  const contentSecurityPolicy = accountResponse?.headers()["content-security-policy"];
  expect(contentSecurityPolicy).toContain(
    "frame-ancestors 'none'"
  );
  expect(contentSecurityPolicy).toContain(
    "form-action 'self' https://console.henukit.cn"
  );
  await expect(page.getByText("登录后继续前往 HENU Kit")).toBeVisible();
  await expect(page.getByText("伪造产品")).toHaveCount(0);
  await page.getByRole("button", { name: "密码登录" }).click();
  await page.getByLabel("学校邮箱").fill("student");
  await page.getByLabel("密码 / PASSWORD").fill("correct horse battery staple");
  await page.getByRole("button", { name: "登录", exact: true }).click();

  await expect(page.getByText("OAuth resumed")).toBeVisible();
  expect(resumeCalls).toBe(1);
});

test("Account Center renders an actionable continuation failure without internal detail", async ({
  page,
}) => {
  await page.addInitScript(() => window.localStorage.clear());
  await page.route(
    "**/account-auth/account/bootstrap?flow=login&continuation=expired-handle",
    async (route) => {
      await route.fulfill({
        status: 410,
        contentType: "application/json",
        body: JSON.stringify({
          error: {
            code: "OAUTH_CONTINUATION_UNAVAILABLE",
            message: "redis key and callback detail",
          },
          request_id: "req_browser_continuation_expired",
        }),
      });
    }
  );

  await page.goto("/account/login?continuation=expired-handle", {
    waitUntil: "networkidle",
  });
  await expect(
    page.getByRole("heading", { name: "登录链接已过期或不可继续" })
  ).toBeVisible();
  await expect(page.getByText("请求编号：req_browser_continuation_expired")).toBeVisible();
  await expect(page.getByRole("link", { name: "重新开始登录" })).toHaveAttribute(
    "href",
    "/api/v1/auth/login?return_to=%2Faccount"
  );
  await expect(page.getByText("redis key and callback detail")).toHaveCount(0);
});

test("Account Center renders a retryable continuation service failure with request id", async ({
  page,
}) => {
  await page.addInitScript(() => window.localStorage.clear());
  let bootstrapCalls = 0;
  await page.route(
    "**/account-auth/account/bootstrap?flow=login&continuation=service-handle",
    async (route) => {
      bootstrapCalls += 1;
      expect(route.request().headers()["referer"]).toBeUndefined();
      if (bootstrapCalls > 1) {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            data: {
              flow: "login",
              csrf_token: "csrf-token-with-at-least-thirty-two-characters",
              continuation: { available: true, product_name: "HENU Kit" },
            },
            request_id: "req_browser_continuation_retried",
          }),
        });
        return;
      }
      await route.fulfill({
        status: 503,
        contentType: "application/json",
        body: JSON.stringify({
          error: {
            code: "DEPENDENCY_UNAVAILABLE",
            message: "redis unavailable",
          },
          request_id: "req_browser_continuation_service",
        }),
      });
    }
  );

  await page.goto("/account/login?continuation=service-handle", {
    waitUntil: "networkidle",
  });
  await expect(page.getByRole("heading", { name: "登录暂时不可用" })).toBeVisible();
  await expect(page.getByText("暂时无法验证这次登录，请稍后重试。")).toBeVisible();
  await expect(page.getByText("请求编号：req_browser_continuation_service")).toBeVisible();
  await expect(page.getByRole("link", { name: "提交工单" })).toHaveAttribute(
    "href", "/account/tickets?source=%2Faccount%2Flogin&request_id=req_browser_continuation_service"
  );
  await expect(page).toHaveURL(/\/account\/login$/);
  await expect(page.getByText("redis unavailable")).toHaveCount(0);
  await page.getByRole("button", { name: "重新尝试" }).click();
  await expect(page.getByText("登录后继续前往 HENU Kit")).toBeVisible();
  await expect(page).toHaveURL(/\/account\/login$/);
  expect(bootstrapCalls).toBe(2);
});

test("Core-side continuation failure offers a fresh safe OAuth start", async ({
  page,
}) => {
  await page.goto(
    "/account/login?continuation_error=service&request_id=req_core_continuation_service",
    { waitUntil: "networkidle" }
  );

  await expect(page.getByRole("heading", { name: "登录暂时不可用" })).toBeVisible();
  await expect(
    page.getByRole("link", { name: "重新开始登录" })
  ).toHaveAttribute("href", "/api/v1/auth/login?return_to=%2Faccount");
});

test("unsupported application recovery does not promise a retry that cannot succeed", async ({
  page,
}) => {
  await page.goto(
    "/account/login?continuation_error=unsupported&request_id=req_unsupported_application",
    { waitUntil: "networkidle" }
  );

  await expect(
    page.getByRole("heading", { name: "此应用暂不支持统一登录" })
  ).toBeVisible();
  await expect(
    page.getByText("请返回原应用；如需继续使用，请联系该应用的维护者。")
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "返回上一步" })).toBeVisible();
  await expect(page.getByRole("link", { name: "重新开始登录" })).toHaveCount(0);
});

test("OAuth continuation Account Center remains operable at 360px with reduced motion", async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.addInitScript(() => window.localStorage.clear());
  await page.route(
    "**/account-auth/account/bootstrap?flow=login&continuation=mobile-handle",
    async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: {
            flow: "login",
            csrf_token: "csrf-token-with-at-least-thirty-two-characters",
            continuation: { available: true, product_name: "HENU Kit" },
          },
          request_id: "req_mobile_continuation",
        }),
      });
    }
  );

  await page.goto("/account/login?continuation=mobile-handle", {
    waitUntil: "networkidle",
  });
  await expect(page.getByText("登录后继续前往 HENU Kit")).toBeVisible();
  await expect(page.getByRole("button", { name: "登录", exact: true })).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
  ).toBe(true);
  await page.keyboard.press("Tab");
  await expect(page.locator(":focus")).toBeVisible();
});

test("a signed-in visit to the login page follows next only to a path on this site", async ({ page }) => {
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({
        user_id: "11111111-1111-4111-8111-111111111111",
        display_name: "小河同学",
        expires_at: "2030-01-01T00:00:00Z",
      }),
    })
  );
  // 真跳出去时在这里接住，不依赖外网，也能看见跳到了哪。
  const offSite: string[] = [];
  await page.route(/^https?:\/\/evil\.example\//, (route) => {
    offSite.push(route.request().url());
    return route.fulfill({ contentType: "text/html", body: "<!doctype html><title>off site</title>" });
  });

  // 都以 / 开头，浏览器却会解析到另一个站点：协议相对地址、反斜杠、URL 解析时会被删掉的制表符。
  for (const next of ["//evil.example/phish", "/\\evil.example/phish", "/\t/evil.example/phish"]) {
    await page.goto(`/account/login?next=${encodeURIComponent(next)}`);
    // 已登录：不跟随这个 next，回到登录后的默认页。冷启动时 /account 要先编译，超时只为盖住它。
    await expect(page, next).toHaveURL(/\/account$/, { timeout: 30_000 });
  }
  expect(offSite).toEqual([]);

  // 本站路径照常跟随，查询参数一并保留。
  await page.goto(`/account/login?next=${encodeURIComponent("/account/security?from=login")}`);
  await expect(page).toHaveURL(/\/account\/security\?from=login$/);
});
