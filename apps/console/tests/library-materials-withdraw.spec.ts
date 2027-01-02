import { expect, test, type Page } from "@playwright/test";

const env = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process;
const SCREENSHOT_DIR = env?.env?.LIBRARY_ACCEPTANCE_DIR || "test-results/library-materials-phase3";
const RELEASE_ID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb";
const RELEASE_SHA = "f".repeat(64);
const MATERIAL_ID = "11111111-1111-4111-8111-111111111111";
const MATERIAL_SHA = "1".repeat(64);
const REQUEST_ID = "22222222-2222-4222-8222-222222222222";

const MATRIX = [
  { name: "desktop-1440x960-light", width: 1440, height: 960, colorScheme: "light" as const },
  { name: "desktop-1440x960-dark", width: 1440, height: 960, colorScheme: "dark" as const },
  { name: "mobile-390x844-light", width: 390, height: 844, colorScheme: "light" as const },
  { name: "mobile-390x844-dark", width: 390, height: 844, colorScheme: "dark" as const },
  { name: "mobile-390x664-light", width: 390, height: 664, colorScheme: "light" as const },
  { name: "mobile-390x664-dark", width: 390, height: 664, colorScheme: "dark" as const },
];

function auditPage() {
  return {
    active_release: {
      release_id: RELEASE_ID,
      receipt_sha256: RELEASE_SHA,
      activation_digest: "a".repeat(64),
      activated_at: "2027-01-01T06:00:00Z",
      material_counts: { total: 1, published: 1, withdrawn: 0, public_free: 1, authenticated: 0, restricted: 0 },
    },
    checked_at: "2027-01-01T06:00:00Z",
    events: [],
    next_cursor: null,
    read_only: true,
    release_id: RELEASE_ID,
    release_evidence: {
      delivery_count: 0,
      projection_note: "只读投影",
      projection_status: "ok",
      webhook_succeeded_not_published: false,
    },
  };
}

async function installMock(page: Page) {
  await page.route("**/api/v1/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const json = (data: unknown, status = 200) =>
      route.fulfill({ status, contentType: "application/json", body: JSON.stringify({ data, request_id: "req_withdraw_e2e" }) });

    if (url.pathname === "/api/v1/session") {
      return json({
        user: { id: "171f1c6f-7b10-4c92-91a2-b39bf5af5302" },
        access_context: {
          permissions: ["console.overview.read", "library.read", "library.review"],
          scopes: [{ kind: "platform" }, { kind: "product", product_code: "library" }],
          verified_at: "2027-01-01T06:00:00Z",
        },
        expires_at: "2027-01-01T08:00:00Z",
      });
    }
    if (url.pathname === "/api/v1/overview") return json({ generated_at: "2027-01-01T06:00:00Z", modules: [] });
    if (url.pathname === "/api/v1/library/readiness") {
      return json({
        management: "ready",
        reason: "native_catalog_ready",
        capabilities: { workspace: true, commands: true, operation_results: true, review: true, change_requests_ready: true },
        checked_at: "2027-01-01T06:00:00Z",
      });
    }
    if (url.pathname === "/api/v1/library") {
      return json({ courses: [], materials: [], submissions: [], corrections: [], degraded: false, releases: [], download_stats: undefined });
    }
    if (url.pathname === "/api/v1/library/materials") {
      return json({
        release_id: RELEASE_ID,
        next_cursor: null,
        checked_at: "2027-01-01T06:00:00Z",
        materials: [{
          material_id: MATERIAL_ID,
          release_id: RELEASE_ID,
          revision: "revision-1",
          sha256: MATERIAL_SHA,
          status: "published",
          access_level: "public_free",
          capabilities: { preview: false, download: true },
        }],
      });
    }
    if (url.pathname === "/api/v1/library/audit") return json(auditPage());
    if (url.pathname === "/api/v1/library/material-change-requests/dry-run") {
      return json({
        ready: true,
        operation: "withdraw",
        all_present: true,
        all_match: true,
        expected_release_id: RELEASE_ID,
        expected_release_sha256: RELEASE_SHA,
        candidate_diffs: [{ material_id: MATERIAL_ID, expected_sha256: MATERIAL_SHA, expected_revision: "revision-1", result: "match" }],
        confirmation_token: "token-" + "x".repeat(40),
        confirmation_expires_at: new Date(Date.now() + 120000).toISOString(),
      });
    }
    if (url.pathname === "/api/v1/library/material-change-requests" && request.method() === "POST") {
      return json({
        request_id: REQUEST_ID,
        operation: "withdraw",
        status: "pending",
        expires_at: new Date(Date.now() + 900000).toISOString(),
        created_at: "2027-01-01T06:00:00Z",
        items: [{ material_id: MATERIAL_ID, status: "pending" }],
      }, 201);
    }
    if (url.pathname === `/api/v1/library/material-change-requests/${REQUEST_ID}`) {
      return json({
        request_id: REQUEST_ID,
        operation: "withdraw",
        status: "pending",
        expires_at: new Date(Date.now() + 900000).toISOString(),
        created_at: "2027-01-01T06:00:00Z",
        items: [{ material_id: MATERIAL_ID, status: "pending" }],
      });
    }
    return json({});
  });
}

async function assertNoHorizontalOverflow(page: Page, label: string) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow, `horizontal overflow at ${label}`).toBeLessThanOrEqual(2);
}

test.describe("Library material withdrawal responsive acceptance", () => {
  for (const combo of MATRIX) {
    test(`${combo.name}: dry-run modal and pending status`, async ({ browser }) => {
      const context = await browser.newContext({ viewport: { width: combo.width, height: combo.height }, colorScheme: combo.colorScheme });
      const page = await context.newPage();
      const errors: string[] = [];
      page.on("pageerror", (error) => errors.push(error.message));
      await installMock(page);
      await page.goto("/library");

      await expect(page.getByText("申请撤回当前活动资料")).toBeVisible();
      await expect(page.getByText("已读取活动 release SHA")).toBeVisible();
      await assertNoHorizontalOverflow(page, `${combo.name} page`);
      await page.screenshot({ path: `${SCREENSHOT_DIR}/${combo.name}-page.png`, fullPage: true });

      const checkboxes = page.getByRole("checkbox");
      await checkboxes.last().check();
      await page.getByRole("button", { name: "校验并预览撤回请求" }).click();
      const modal = page.getByRole("dialog");
      await expect(modal).toBeVisible();
      await expect(modal.getByText("全有且全部匹配")).toBeVisible();
      await expect(modal.getByText("提交后仍需 root runner 处理")).toBeVisible();
      await assertNoHorizontalOverflow(page, `${combo.name} modal`);
      await page.screenshot({ path: `${SCREENSHOT_DIR}/${combo.name}-modal.png`, fullPage: false });
      await modal.screenshot({ path: `${SCREENSHOT_DIR}/${combo.name}-modal-dialog.png` });

      await modal.getByRole("button", { name: "提交撤回请求" }).click();
      await expect(page.getByText("待处理", { exact: true })).toBeVisible();
      await expect(page.getByText(/待 root runner 处理/)).toBeVisible();
      await expect(page.getByText(/活动资料快照未改变/)).toBeVisible();
      await assertNoHorizontalOverflow(page, `${combo.name} pending`);
      expect(errors).toEqual([]);
      await context.close();
    });
  }
});
