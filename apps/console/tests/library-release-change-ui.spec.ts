import { expect, test, type Page } from "@playwright/test";

const operatorId = "171f1c6f-7b10-4c92-91a2-b39bf5af5302";
const releaseID = "a".repeat(40) + "-" + "b".repeat(16);

const session = {
  user: { id: operatorId },
  access_context: {
    permissions: ["console.overview.read", "library.read", "library.review"],
    scopes: [{ kind: "platform" }, { kind: "product", product_code: "library" }],
    verified_at: "2027-01-01T06:00:00Z",
  },
  expires_at: "2027-01-01T08:00:00Z",
};

async function installStage4CMock(page: Page) {
  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url());
    const pathname = url.pathname;
    const json = (data: unknown, status = 200) => route.fulfill({
      status,
      contentType: "application/json",
      body: JSON.stringify({ data, request_id: "req_stage4c_e2e" }),
    });

    if (pathname === "/api/v1/session") return json(session);
    if (pathname === "/api/v1/overview") return json({ generated_at: "2027-01-01T06:00:00Z", modules: [] });
    if (pathname === "/api/v1/library/readiness") {
      return json({
        management: "ready",
        reason: "native_catalog_ready",
        capabilities: {
          workspace: true,
          commands: true,
          operation_results: true,
          courses_write: false,
          materials_write: false,
          review: true,
          publish: false,
          releases_read: true,
        },
        checked_at: "2027-01-01T06:00:00Z",
      });
    }
    if (pathname === "/api/v1/library") {
      return json({
        degraded: false,
        courses: [],
        materials: [],
        submissions: [],
        corrections: [],
        releases: [{ release_id: releaseID, state: "active", activated_at: "2027-01-01T05:00:00Z", snapshot_count: 12 }],
        downloads: [],
        download_stats: { total_starts: 12, last_24h_starts: 2 },
      });
    }
    if (pathname === "/api/v1/library/release-evidence") {
      return json({
        read_only: true,
        non_blocking: true,
        projection_status: "ok",
        projection_note: "当前只读投影已同步。",
        checked_at: "2027-01-01T06:00:00Z",
        versions: {
          app_version: "v2.6.0",
          materials_tool_version: "runner-1.4.0",
          active_materials_release_id: releaseID,
        },
        deliveries: [],
      });
    }
    if (pathname === "/api/v1/console/release-change-requests/dry-run") {
      return json({
        ready: false,
        operation: "replacement",
        all_match: false,
        expected_active_release_id: releaseID,
        expected_active_receipt_sha256: "1".repeat(64),
        expected_retained_release_id: "c".repeat(40) + "-" + "d".repeat(16),
        expected_retained_receipt_sha256: "2".repeat(64),
        retained_release_present: false,
      });
    }
    return json({});
  });
}

async function assertNoHorizontalOverflow(page: Page, label: string) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow, `horizontal overflow at ${label}`).toBeLessThanOrEqual(2);
}

const MATRIX = [
  { name: "mobile-390x844-light", height: 844, colorScheme: "light" as const },
  { name: "mobile-390x844-dark", height: 844, colorScheme: "dark" as const },
  { name: "mobile-390x664-light", height: 664, colorScheme: "light" as const },
  { name: "mobile-390x664-dark", height: 664, colorScheme: "dark" as const },
];

test.describe("Stage 4C release change request UI", () => {
  for (const combo of MATRIX) {
    test(`${combo.name}: guarded drawer and visible bottom controls`, async ({ browser }, testInfo) => {
      const context = await browser.newContext({ viewport: { width: 390, height: combo.height }, colorScheme: combo.colorScheme });
      const page = await context.newPage();
      const errors: string[] = [];
      page.on("pageerror", (error) => errors.push(error.message));
      await installStage4CMock(page);
      await page.goto("/library");

      await expect(page.getByRole("tab", { name: "公开版本与下载统计" })).toBeVisible();
      const releaseTab = page.getByRole("tab", { name: "公开版本与下载统计" });
      await releaseTab.focus();
      await releaseTab.press("Enter");
      await expect(page.getByText("版本替换与恢复请求").first()).toBeVisible();
      await expect(page.getByText("change_requests_ready=false")).toBeVisible();
      await assertNoHorizontalOverflow(page, `${combo.name} release-tab`);

      await page.getByRole("button", { name: "打开请求表单" }).click();
      const drawer = page.getByRole("dialog");
      await expect(drawer).toBeVisible();
      await expect(drawer.getByText("不会直接激活版本")).toBeVisible();
      const dryRun = drawer.getByRole("button", { name: "执行只读 dry-run" });
      await expect(dryRun).toBeVisible();
      const box = await dryRun.boundingBox();
      expect(box).not.toBeNull();
      expect((box?.y ?? 0) + (box?.height ?? 0)).toBeLessThanOrEqual(combo.height + 2);
      await assertNoHorizontalOverflow(page, `${combo.name} drawer`);
      await page.screenshot({ path: testInfo.outputPath(`${combo.name}-drawer.png`), fullPage: false });

      await drawer.getByRole("button", { name: "关闭" }).click();
      await expect(drawer).toBeHidden();
      expect(errors).toEqual([]);
      await context.close();
    });
  }
});
