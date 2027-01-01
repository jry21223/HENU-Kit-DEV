import { fireEvent, render, screen, within } from "@testing-library/react";
import { ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";
import { afterEach, describe, expect, it, vi } from "vitest";
import { LibraryMaterialsReadOnlyPanel } from "./components/library/LibraryMaterialsReadOnlyPanel";
import {
  fetchConsoleMaterialAccessStatus,
  fetchConsoleMaterials,
} from "./lib/console-gateway";
import { consoleTheme } from "./theme";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const RELEASE_A = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb";
const RELEASE_B = "dddddddddddddddddddddddddddddddddddddddd-eeeeeeeeeeeeeeee";
const MATERIAL_1 = "11111111-1111-4111-8111-111111111111";
const MATERIAL_2 = "22222222-2222-4222-8222-222222222222";
const MATERIAL_3 = "33333333-3333-4333-8333-333333333333";
const SHA_1 = "1".repeat(64);
const SHA_2 = "2".repeat(64);
const SHA_3 = "3".repeat(64);
const OPAQUE_CURSOR_1 = "opaque_cursor_page_2.signature_abc";

const readOnlySession = {
  user: { id: "171f1c6f-7b10-4c92-91a2-b39bf5af5302" },
  access_context: {
    permissions: ["library.read"],
    scopes: [{ kind: "product", product_code: "library" }],
    verified_at: "2027-01-01T06:00:00Z",
  },
  expires_at: "2027-01-01T08:00:00Z",
};

function renderLibrary() {
  return render(
    <ConfigProvider
      locale={zhCN}
      theme={{ ...consoleTheme, token: { ...consoleTheme.token, motion: false } }}
    >
      <LibraryMaterialsReadOnlyPanel />
    </ConfigProvider>,
  );
}

describe("Library read-only materials workspace (Phase 1B)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    window.sessionStorage.clear();
  });

  it("renders the active release read-only shell without write controls", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.includes("/api/v1/library/materials")) {
        return jsonResponse({
          data: {
            release_id: RELEASE_A,
            next_cursor: null,
            checked_at: "2027-01-01T06:00:00Z",
            materials: [],
          },
          request_id: "req_materials_empty",
        });
      }
      return jsonResponse({}, 404);
    });

    renderLibrary();

    expect(screen.getByText("当前已激活资料版本（只读）")).toBeTruthy();
    expect(await screen.findByText("当前页暂无可展示的公开资料记录。")).toBeTruthy();
    expect(screen.getByText(RELEASE_A)).toBeTruthy();

    const buttonLabels = screen.getAllByRole("button").map((button) => button.textContent ?? "");
    for (const forbidden of ["撤回", "批量", "替换", "恢复", "上传", "编辑", "删除", "新建", "重试"]) {
      expect(buttonLabels.some((label) => label.includes(forbidden))).toBe(false);
    }
    expect(document.body.textContent).not.toContain("object_key");
    expect(document.body.textContent).not.toContain("signed_url");
  });

  it("handles 409 MATERIAL_CURSOR_VERSION_CONFLICT by guiding reload from page 1", async () => {
    let pageCalls = 0;
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.includes("/api/v1/session")) {
        return jsonResponse({ data: readOnlySession, request_id: "req_session" });
      }
      if (url.includes("/api/v1/library/readiness")) {
        return jsonResponse({
          data: {
            management: "not_ready",
            reason: "management_migration_pending",
            capabilities: { workspace: false, commands: false, operation_results: false },
            checked_at: "2027-01-01T06:00:00Z",
          },
          request_id: "req_readiness",
        });
      }
      if (url.includes("/api/v1/library/materials")) {
        pageCalls += 1;
        if (url.includes(`cursor=${encodeURIComponent(OPAQUE_CURSOR_1)}`)) {
          return jsonResponse(
            {
              error: {
                code: "MATERIAL_CURSOR_VERSION_CONFLICT",
                message: "active release changed",
              },
              request_id: "req_conflict",
            },
            409,
          );
        }
        return jsonResponse({
          data: {
            release_id: pageCalls > 2 ? RELEASE_B : RELEASE_A,
            next_cursor: pageCalls > 2 ? null : OPAQUE_CURSOR_1,
            checked_at: "2027-01-01T06:02:00Z",
            materials: [
              {
                material_id: MATERIAL_1,
                release_id: pageCalls > 2 ? RELEASE_B : RELEASE_A,
                revision: pageCalls > 2 ? "rev-new" : "rev-old",
                sha256: SHA_1,
                status: "published",
                access_level: "public_free",
                capabilities: { preview: true, download: true },
              },
            ],
          },
          request_id: "req_page",
        });
      }
      return jsonResponse({}, 404);
    });

    renderLibrary();
    expect(await screen.findByText("rev-old")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "下一页" }));
    expect(await screen.findByText("已激活资料版本已切换，当前分页游标已失效")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "从第一页重新加载" }));
    expect(await screen.findByText("rev-new")).toBeTruthy();
    expect(screen.getByText(RELEASE_B)).toBeTruthy();
  }, 15000);

  it("validates manual UUID lookup and surfaces 404 cleanly", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.includes("/api/v1/session")) {
        return jsonResponse({ data: readOnlySession, request_id: "req_session" });
      }
      if (url.includes("/api/v1/library/readiness")) {
        return jsonResponse({
          data: {
            management: "not_ready",
            reason: "management_migration_pending",
            capabilities: { workspace: false, commands: false, operation_results: false },
            checked_at: "2027-01-01T06:00:00Z",
          },
          request_id: "req_readiness",
        });
      }
      if (url.includes(`/api/v1/library/materials/${MATERIAL_2}/access-status`)) {
        return jsonResponse(
          { error: { code: "MATERIAL_NOT_FOUND", message: "not found" }, request_id: "req_404" },
          404,
        );
      }
      if (url.includes("/api/v1/library/materials")) {
        return jsonResponse({
          data: {
            release_id: null,
            next_cursor: null,
            checked_at: "2027-01-01T06:00:00Z",
            materials: [],
          },
          request_id: "req_empty",
        });
      }
      return jsonResponse({}, 404);
    });

    renderLibrary();
    expect(await screen.findByText("暂无已激活版本")).toBeTruthy();
    expect(await screen.findByText("当前暂无已激活的资料发布版本。")).toBeTruthy();

    const input = screen.getByLabelText("按资料 UUID 查询访问状态");
    fireEvent.change(input, { target: { value: "not-a-uuid" } });
    fireEvent.click(screen.getByRole("button", { name: /查询访问状态/ }));
    expect(await screen.findByText("资料 ID 格式无效，请输入规范的 UUID。")).toBeTruthy();

    fireEvent.change(input, { target: { value: MATERIAL_2 } });
    fireEvent.click(screen.getByRole("button", { name: /查询访问状态/ }));
    expect(await screen.findByText("当前已激活版本中未找到该资料")).toBeTruthy();
  });

  it("enforces generated client contract validation for materials endpoints", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch");

    expect(await fetchConsoleMaterials({ limit: 0 })).toEqual({ state: "invalid" });
    expect(await fetchConsoleMaterials({ cursor: "" })).toEqual({ state: "invalid" });
    expect(await fetchConsoleMaterialAccessStatus("not-a-uuid")).toEqual({ state: "invalid" });
    expect(fetchMock).not.toHaveBeenCalled();

    fetchMock.mockResolvedValueOnce(
      jsonResponse(
        {
          error: { code: "MATERIAL_CURSOR_VERSION_CONFLICT", message: "changed" },
          request_id: "req_c",
        },
        409,
      ),
    );
    expect(await fetchConsoleMaterials({ cursor: OPAQUE_CURSOR_1 })).toEqual({
      state: "conflict",
      code: "MATERIAL_CURSOR_VERSION_CONFLICT",
    });

    // Reject payload leaking forbidden object_key field
    fetchMock.mockResolvedValueOnce(
      jsonResponse({
        data: {
          release_id: RELEASE_A,
          next_cursor: null,
          checked_at: "2027-01-01T06:00:00Z",
          materials: [
            {
              material_id: MATERIAL_1,
              release_id: RELEASE_A,
              revision: "v1",
              sha256: SHA_1,
              status: "published",
              access_level: "public_free",
              capabilities: { preview: true, download: true },
              object_key: "secret/path.pdf",
            },
          ],
        },
        request_id: "req_leak",
      }),
    );
    expect(await fetchConsoleMaterials()).toEqual({ state: "unavailable" });
  });
});
