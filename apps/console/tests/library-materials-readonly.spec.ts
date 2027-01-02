import { expect, test, type Page } from "@playwright/test";

const env = (globalThis as { process?: { env?: Record<string, string | undefined>; cwd?: () => string } }).process;
const SCREENSHOT_DIR =
  env?.env?.LIBRARY_ACCEPTANCE_DIR || "test-results/library-materials-phase1b";

const RELEASE_A = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb";
const RELEASE_B = "dddddddddddddddddddddddddddddddddddddddd-eeeeeeeeeeeeeeee";
const MATERIAL_1 = "11111111-1111-4111-8111-111111111111";
const MATERIAL_2 = "22222222-2222-4222-8222-222222222222";
const MATERIAL_3 = "33333333-3333-4333-8333-333333333333";
const OPAQUE_CURSOR_PAGE_2 = "eyJ2IjoxLCJyIjoiYWFhIn0.sig_page_2";

const readOnlySession = {
  user: { id: "171f1c6f-7b10-4c92-91a2-b39bf5af5302" },
  access_context: {
    permissions: ["console.overview.read", "library.read"],
    scopes: [{ kind: "platform" }, { kind: "product", product_code: "library" }],
    verified_at: "2027-01-01T06:00:00Z",
  },
  expires_at: "2027-01-01T08:00:00Z",
};

const page1Items = [
  {
    material_id: MATERIAL_1,
    release_id: RELEASE_A,
    revision: "v2027.01.01-calculus-final-pdf",
    sha256: "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809",
    status: "published",
    access_level: "public_free",
    capabilities: { preview: true, download: true },
  },
  {
    material_id: MATERIAL_2,
    release_id: RELEASE_A,
    revision: "v2027.01.01-linear-algebra-slides",
    sha256: "2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f8091a",
    status: "published",
    access_level: "authenticated",
    capabilities: { preview: false, download: true },
  },
];

const page2Items = [
  {
    material_id: MATERIAL_3,
    release_id: RELEASE_A,
    revision: "v2026.12.28-probability-archive",
    sha256: "3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f8091a2b",
    status: "withdrawn",
    access_level: "restricted",
    capabilities: { preview: false, download: false },
  },
];

async function installLibraryMock(page: Page, options?: { conflictOnCursor?: boolean }) {
  let conflictTriggered = false;
  await page.route("**/api/v1/**", async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const pathname = url.pathname;
    const json = (data: unknown, status = 200) =>
      route.fulfill({
        status,
        contentType: "application/json",
        body: JSON.stringify({ data, request_id: "req_lib_e2e" }),
      });

    if (pathname === "/api/v1/session") return json(readOnlySession);
    if (pathname === "/api/v1/overview") {
      return json({ generated_at: "2027-01-01T06:00:00Z", modules: [] });
    }
    if (pathname === "/api/v1/library/readiness") {
      return json({
        management: "not_ready",
        reason: "management_migration_pending",
        capabilities: { workspace: false, commands: false, operation_results: false },
        checked_at: "2027-01-01T06:00:00Z",
      });
    }
    if (pathname === "/api/v1/library/materials") {
      const cursor = url.searchParams.get("cursor");
      if (cursor === OPAQUE_CURSOR_PAGE_2) {
        if (options?.conflictOnCursor && !conflictTriggered) {
          conflictTriggered = true;
          return route.fulfill({
            status: 409,
            contentType: "application/json",
            body: JSON.stringify({
              error: {
                code: "MATERIAL_CURSOR_VERSION_CONFLICT",
                message: "active release changed",
              },
              request_id: "req_conflict",
            }),
          });
        }
        return json({
          release_id: RELEASE_A,
          next_cursor: null,
          checked_at: "2027-01-01T06:01:00Z",
          materials: page2Items,
        });
      }
      if (conflictTriggered) {
        return json({
          release_id: RELEASE_B,
          next_cursor: null,
          checked_at: "2027-01-01T06:02:00Z",
          materials: [
            {
              ...page1Items[0],
              release_id: RELEASE_B,
              revision: "v2027.01.01-calculus-release-b",
            },
          ],
        });
      }
      return json({
        release_id: RELEASE_A,
        next_cursor: OPAQUE_CURSOR_PAGE_2,
        checked_at: "2027-01-01T06:00:00Z",
        materials: page1Items,
      });
    }
    if (pathname === `/api/v1/library/materials/${MATERIAL_1}/access-status`) {
      return json(page1Items[0]);
    }
    if (pathname === `/api/v1/library/materials/${MATERIAL_2}/access-status`) {
      return json(page1Items[1]);
    }
    if (pathname === `/api/v1/library/materials/${MATERIAL_3}/access-status`) {
      return json(page2Items[0]);
    }
    if (pathname === "/api/v1/library/release-evidence") {
      return json({
        read_only: true,
        non_blocking: true,
        projection_status: "ok",
        projection_note: "当前只读投影已同步，仅展示脱敏回执。",
        projected_at: "2027-01-01T05:59:00Z",
        source_at: "2027-01-01T05:58:00Z",
        checked_at: "2027-01-01T06:00:00Z",
        versions: {
          app_version: "v2.6.0",
          materials_tool_version: "materials-runner-1.4.0",
          active_materials_release_id: RELEASE_A,
        },
        deliveries: [
          {
            delivery_id: "del-2027-01-01-001",
            correlation_kind: "webhook_delivery",
            repository: "jry21223/HENU-Kit-Materials",
            ref: "refs/heads/main",
            source_sha: "f".repeat(40),
            release_id: RELEASE_A,
            receipt_sha256: "a".repeat(64),
            release_commit_sha256: "b".repeat(64),
            state: "verified",
            recommended_action: "none",
            guidance: "六阶段回执已全部确认。",
            runbook_ref: "docs/operations/henukit-materials-oss-release.md",
            webhook_succeeded_not_published: false,
            accepted_at: "2027-01-01T05:50:00Z",
            updated_at: "2027-01-01T05:58:00Z",
            stages: {
              accepted: { status: "confirmed", summary: "Webhook 交付已受理", observed_at: "2027-01-01T05:50:00Z" },
              prepared: { status: "confirmed", summary: "候选产物已准备", observed_at: "2027-01-01T05:52:00Z" },
              sealed: { status: "confirmed", summary: "版本已封存", observed_at: "2027-01-01T05:54:00Z" },
              oss_commit: { status: "confirmed", summary: "完整 OSS 提交完成", observed_at: "2027-01-01T05:56:00Z" },
              activation: { status: "confirmed", summary: "已原子激活", observed_at: "2027-01-01T05:57:00Z" },
              download_readback: { status: "confirmed", summary: "下载回读通过", observed_at: "2027-01-01T05:58:00Z", download_starts_since_activation: 3 },
            },
          },
        ],
      });
    }
    return json({});
  });
}

async function assertNoHorizontalOverflow(page: Page, label: string) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(overflow, `horizontal overflow at ${label}`).toBeLessThanOrEqual(2);
}

const MATRIX = [
  { name: "desktop-1440x960-light", width: 1440, height: 960, colorScheme: "light" as const },
  { name: "desktop-1440x960-dark", width: 1440, height: 960, colorScheme: "dark" as const },
  { name: "mobile-390x844-light", width: 390, height: 844, colorScheme: "light" as const },
  { name: "mobile-390x844-dark", width: 390, height: 844, colorScheme: "dark" as const },
  { name: "mobile-390x664-light", width: 390, height: 664, colorScheme: "light" as const },
  { name: "mobile-390x664-dark", width: 390, height: 664, colorScheme: "dark" as const },
];

test.describe("Library materials read-only acceptance matrix", () => {
  for (const combo of MATRIX) {
    test(`${combo.name}: read-only flow, pagination, access-status drawer, evidence tab, zero overflow`, async ({
      browser,
    }) => {
      const context = await browser.newContext({
        viewport: { width: combo.width, height: combo.height },
        colorScheme: combo.colorScheme,
      });
      const page = await context.newPage();
      const errors: string[] = [];
      page.on("pageerror", (err) => errors.push(err.message));
      page.on("console", (msg) => {
        if (msg.type() === "error") errors.push(msg.text());
      });

      await installLibraryMock(page);
      await page.goto("/library");

      await expect(page.locator("#library-heading")).toBeVisible();
      await expect(page.getByText("资料在线管理功能尚未就绪")).toBeVisible();
      await expect(page.getByText("当前已激活资料版本（只读）")).toBeVisible();
      await expect(page.getByText("可预览").first()).toBeVisible();
      await expect(page.getByText("不可预览").first()).toBeVisible();

      // Verify NO write buttons exist when readiness=not_ready
      const buttons = await page.getByRole("button").allTextContents();
      for (const forbidden of ["撤回", "批量", "替换", "恢复", "上传", "编辑", "删除", "新建", "重试"]) {
        expect(buttons.some((label) => label.includes(forbidden))).toBe(false);
      }

      // Check theme actually applied
      const bgColor = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
      if (combo.colorScheme === "dark") {
        expect(bgColor).toBe("rgb(15, 17, 21)");
      } else {
        expect(bgColor).toBe("rgb(246, 247, 249)");
      }

      await assertNoHorizontalOverflow(page, `${combo.name} page-1`);
      await page.screenshot({
        path: `${SCREENSHOT_DIR}/${combo.name}-page1.png`,
        fullPage: true,
      });

      // Paginate forward and back
      await page.getByRole("button", { name: "下一页" }).click();
      await expect(page.getByText("已撤回")).toBeVisible();
      await expect(page.getByText("受限访问")).toBeVisible();
      await assertNoHorizontalOverflow(page, `${combo.name} page-2`);
      await page.getByRole("button", { name: "上一页" }).click();
      await expect(page.getByText("公开免费").first()).toBeVisible();

      // Open single-material access-status drawer
      await page.getByRole("button", { name: /查看访问状态/ }).first().click();
      const drawer = page.getByRole("dialog");
      await expect(drawer).toBeVisible();
      await expect(drawer.getByText("只读能力快照")).toBeVisible();
      await assertNoHorizontalOverflow(page, `${combo.name} drawer`);
      if (combo.width === 1440 || combo.height === 844) {
        await page.screenshot({
          path: `${SCREENSHOT_DIR}/${combo.name}-drawer.png`,
          fullPage: false,
        });
      }
      await drawer.getByRole("button", { name: "关闭" }).click();
      await expect(drawer).toBeHidden();

      // Switch to release evidence tab
      await page.getByRole("tab", { name: "发布证据与审计" }).click();
      await expect(page.getByText("只读审计与发布证据入口")).toBeVisible();
      await expect(page.getByText("del-2027-01-01-001").first()).toBeVisible();
      await assertNoHorizontalOverflow(page, `${combo.name} evidence-tab`);
      if (combo.width === 1440 || combo.height === 844) {
        await page.screenshot({
          path: `${SCREENSHOT_DIR}/${combo.name}-evidence.png`,
          fullPage: true,
        });
      }

      expect(errors).toEqual([]);
      await context.close();
    });
  }

  test("409 MATERIAL_CURSOR_VERSION_CONFLICT prompts restart from page 1", async ({ browser }) => {
    const context = await browser.newContext({
      viewport: { width: 1440, height: 960 },
      colorScheme: "light",
    });
    const page = await context.newPage();
    await installLibraryMock(page, { conflictOnCursor: true });
    await page.goto("/library");

    await expect(page.getByText("v2027.01.01-ca").or(page.getByText(/v2027\.01\.01-calculus/))).toBeVisible();
    await page.getByRole("button", { name: "下一页" }).click();
    await expect(page.getByText("已激活资料版本已切换，当前分页游标已失效")).toBeVisible();
    await page.getByRole("button", { name: "从第一页重新加载" }).click();
    await expect(page.getByText(RELEASE_B)).toBeVisible();
    await context.close();
  });
});
