import { expect, test } from "@playwright/test";

const COVER_SVG_DATA_URL =
  "data:image/svg+xml;utf8," +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="600" height="800" viewBox="0 0 600 800">' +
      '<rect width="600" height="800" fill="#fbfaf7"/>' +
      '<rect x="36" y="36" width="528" height="728" fill="none" stroke="#18181b" stroke-width="2"/>' +
      '<text x="64" y="120" font-family="monospace" font-size="24" fill="#18181b">HENU KIT LIBRARY</text>' +
      '<text x="64" y="210" font-family="sans-serif" font-size="40" font-weight="bold" fill="#18181b">5·比较文学大纲</text>' +
      '<line x1="64" y1="250" x2="536" y2="250" stroke="#d4d4d8" stroke-width="2"/>' +
      '<rect x="64" y="290" width="440" height="16" fill="#e4e4e7"/>' +
      '<rect x="64" y="328" width="380" height="16" fill="#e4e4e7"/>' +
      '<rect x="64" y="366" width="410" height="16" fill="#e4e4e7"/>' +
      "</svg>"
  );

const MATERIAL_WITH_COVER = {
  id: "mat-cover-01",
  type: "handout",
  subject: "比较文学",
  title: "5·比较文学大纲",
  author: "资料库收录",
  intro: "比较文学学科基础、核心流派与中西文学比较方法论梳理。",
  toc: ["学科定义与研究对象", "影响研究与平行研究", "跨文化阐发与译介学"],
  pages: [],
  price: 0,
  previewPages: 0,
  downloads: 12,
  fileSize: 55808,
  fileFormat: "pdf",
  coverUrl: COVER_SVG_DATA_URL,
  pageCount: 18,
  downloadAvailable: true,
};

const NON_PDF_WITH_COVER = {
  ...MATERIAL_WITH_COVER,
  id: "mat-cover-docx",
  title: "5·比较文学课程提纲",
  fileFormat: "docx",
};

const MATERIAL_NO_COVER = {
  id: "mat-fallback-01",
  type: "exam",
  subject: "比较文学",
  title: "比较文学真题集",
  author: "资料库收录",
  intro: "",
  toc: [],
  pages: [],
  price: 0,
  previewPages: 0,
  downloads: 3,
  fileSize: 124928,
  fileFormat: "docx",
  downloadAvailable: true,
};

const RELATED_ITEMS = [
  MATERIAL_WITH_COVER,
  MATERIAL_NO_COVER,
  {
    id: "mat-rel-02",
    type: "note",
    subject: "比较文学",
    title: "比较文学期末题型提示",
    author: "资料库收录",
    intro: "",
    toc: [],
    pages: [],
    price: 0,
    previewPages: 0,
    downloads: 5,
    fileSize: 40960,
    fileFormat: "pptx",
    downloadAvailable: true,
  },
];

for (const viewport of [
  { name: "desktop", width: 1440, height: 1000 },
  { name: "mobile", width: 390, height: 844 },
]) {
  test(`${viewport.name} material detail renders cover preview, lightbox, and structured metadata`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await page.route("**/api/v1/library/materials", (route) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({ materials: RELATED_ITEMS, request_id: "req_materials" }),
      })
    );
    await page.route("**/api/v1/library/materials/mat-cover-01", (route) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({ material: MATERIAL_WITH_COVER, request_id: "req_detail" }),
      })
    );

    await page.goto("/library/item/mat-cover-01", { waitUntil: "domcontentloaded" });

    await expect(page.getByRole("navigation", { name: "面包屑" })).toContainText("书库");
    await expect(page.locator('[data-library-cover="image"]')).toBeVisible();
    await expect(page.locator('[data-library-thumb="binding"]').first()).toBeVisible();
    await expect(page.getByText("PDF 文档")).toBeVisible();
    await expect(page.getByText("54.5 KB").first()).toBeVisible();

    // PDF detail page removes redundant "预览封面" button; cover click opens multi-page preview
    await expect(page.getByRole("button", { name: "预览封面", exact: true })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "查看封面", exact: true })).toHaveCount(0);
    await expect(page.locator("[data-library-detail-preview]")).toBeVisible();

    // Non-PDF material with cover keeps "查看封面" button and cover lightbox
    await page.route("**/api/v1/library/materials/mat-cover-docx", (route) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({ material: NON_PDF_WITH_COVER, request_id: "req_detail_docx" }),
      })
    );
    await page.goto("/library/item/mat-cover-docx", { waitUntil: "domcontentloaded" });
    const viewCoverButton = page.getByRole("button", { name: "查看封面", exact: true });
    await expect(viewCoverButton).toBeVisible();
    await viewCoverButton.click();

    const dialog = page.getByRole("dialog", { name: /封面大图预览/ });
    await expect(dialog).toBeVisible();
    await dialog.getByRole("button", { name: "关闭封面预览" }).click();
    await expect(dialog).toHaveCount(0);

    const overflow = await page.evaluate(() => ({
      client: document.documentElement.clientWidth,
      scroll: document.documentElement.scrollWidth,
    }));
    expect(overflow.scroll).toBeLessThanOrEqual(overflow.client + 2);
  });

  test(`${viewport.name} material detail falls back to document placeholder when cover is absent`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await page.route("**/api/v1/library/materials", (route) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({ materials: RELATED_ITEMS, request_id: "req_materials" }),
      })
    );
    await page.route("**/api/v1/library/materials/mat-fallback-01", (route) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify({ material: MATERIAL_NO_COVER, request_id: "req_detail" }),
      })
    );

    await page.goto("/library/item/mat-fallback-01", { waitUntil: "domcontentloaded" });

    const cover = page.locator('[data-library-cover="typeset"]');
    await expect(cover).toBeVisible();
    await expect(cover).toContainText("DOCX");
    await expect(cover).toContainText("比较文学真题集");
    await expect(page.getByRole("button", { name: "查看封面", exact: true })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "预览封面", exact: true })).toHaveCount(0);

    const overflow = await page.evaluate(() => ({
      client: document.documentElement.clientWidth,
      scroll: document.documentElement.scrollWidth,
    }));
    expect(overflow.scroll).toBeLessThanOrEqual(overflow.client + 2);
  });
}

for (const fileFormat of ["pptx", "pdf"]) {
  test(`landscape ${fileFormat} keeps the entire page between the cover labels`, async ({ page }) => {
    const material = {
      ...MATERIAL_WITH_COVER,
      fileFormat,
      coverUrl: "/landscape.svg",
    };
    await page.route("**/landscape.svg", (route) => route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="640" height="361"><rect width="640" height="361" fill="navy"/></svg>',
    }));
    await page.route("**/api/v1/library/materials", (route) =>
      route.fulfill({ json: { materials: [material, MATERIAL_NO_COVER] } })
    );
    await page.route(`**/api/v1/library/materials/${material.id}`, (route) =>
      route.fulfill({ json: { material } })
    );
    await page.goto(`/library/item/${material.id}`);
    const cover = page.locator('[data-library-cover="image"]');
    const image = cover.locator("img");
    await image.hover();
    await expect(image).toHaveCSS("object-fit", "contain");
    await expect(image).toHaveCSS("scale", "none");
    const bounds = await image.boundingBox();
    const pages = await cover.getByText("18 页").boundingBox();
    const caption = await cover.getByText("放大 ↗").boundingBox();
    expect(bounds!.y).toBeGreaterThanOrEqual(pages!.y + pages!.height);
    expect(bounds!.y + bounds!.height).toBeLessThanOrEqual(caption!.y);
  });
}

test.describe("touch devices", () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

  test("related covers are visible without hover", async ({ page }) => {
    await page.route("**/api/v1/library/materials", (route) =>
      route.fulfill({ json: { materials: RELATED_ITEMS } })
    );
    await page.route(`**/api/v1/library/materials/${MATERIAL_NO_COVER.id}`, (route) =>
      route.fulfill({ json: { material: MATERIAL_NO_COVER } })
    );
    await page.goto(`/library/item/${MATERIAL_NO_COVER.id}`);
    const preview = page.locator('[data-library-thumb] img').first();
    await expect(preview).toBeVisible();
    await expect(preview).toHaveCSS("object-fit", "contain");
    await expect(preview).toHaveCSS("object-position", "50% 50%");
  });
});
