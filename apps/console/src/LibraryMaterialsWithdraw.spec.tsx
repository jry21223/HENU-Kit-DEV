import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";
import { afterEach, describe, expect, it, vi } from "vitest";
import { LibraryMaterialsReadOnlyPanel } from "./components/library/LibraryMaterialsReadOnlyPanel";
import { confirmConsoleLibraryMaterialChangeRequest, fetchConsoleLibraryMaterialChangeRequest } from "./lib/console-gateway";
import { consoleTheme } from "./theme";

const RELEASE_ID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb";
const RELEASE_SHA = "f".repeat(64);
const MATERIAL_ID = "11111111-1111-4111-8111-111111111111";
const MATERIAL_SHA = "1".repeat(64);
const REQUEST_ID = "22222222-2222-4222-8222-222222222222";

function jsonResponse(body: unknown, status = 200) {
  const envelope = body && typeof body === "object" && !Array.isArray(body)
    ? { ...(body as Record<string, unknown>), request_id: "req_withdraw_test" }
    : body;
  return new Response(JSON.stringify(envelope), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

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

function renderPanel(props: { changeRequestsReady?: boolean; canReview?: boolean } = {}) {
  return render(
    <ConfigProvider locale={zhCN} theme={{ ...consoleTheme, token: { ...consoleTheme.token, motion: false } }}>
      <LibraryMaterialsReadOnlyPanel {...props} />
    </ConfigProvider>,
  );
}

describe("Library material withdrawal request UI", () => {
  afterEach(() => vi.restoreAllMocks());

  it("keeps withdrawal controls hidden when the change-request gate or review permission is absent", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      jsonResponse({
        data: {
          release_id: RELEASE_ID,
          next_cursor: null,
          checked_at: "2027-01-01T06:00:00Z",
          materials: [],
        },
      }),
    );

    renderPanel({ changeRequestsReady: false, canReview: true });
    await screen.findByText("当前页暂无可展示的公开资料记录。");
    expect(screen.queryByText("申请撤回当前活动资料")).toBeNull();
    expect(screen.queryByRole("button", { name: /撤回/ })).toBeNull();
  });

  it("shows an all-or-none dry run, TTL, confirmation modal and pending root-runner status", async () => {
    let confirmationBody: Record<string, unknown> | undefined;
    let confirmationKey = "";
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.includes("/api/v1/library/materials")) {
        return jsonResponse({
          data: {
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
          },
        });
      }
      if (url.includes("/api/v1/library/audit")) return jsonResponse({ data: auditPage() });
      if (url.includes("/dry-run")) {
        return jsonResponse({
          data: {
            ready: true,
            operation: "withdraw",
            all_present: true,
            all_match: true,
            expected_release_id: RELEASE_ID,
            expected_release_sha256: RELEASE_SHA,
            candidate_diffs: [{ material_id: MATERIAL_ID, expected_sha256: MATERIAL_SHA, expected_revision: "revision-1", result: "match" }],
            confirmation_token: "token-" + "x".repeat(40),
            confirmation_expires_at: new Date(Date.now() + 120000).toISOString(),
          },
        });
      }
      if (url.endsWith("/material-change-requests")) {
        confirmationBody = JSON.parse(String(init?.body)) as Record<string, unknown>;
        confirmationKey = new Headers(init?.headers).get("Idempotency-Key") ?? "";
        return jsonResponse({
          data: {
            request_id: REQUEST_ID,
            operation: "withdraw",
            status: "pending",
            expires_at: new Date(Date.now() + 900000).toISOString(),
            created_at: "2027-01-01T06:00:00Z",
            items: [{ material_id: MATERIAL_ID, status: "pending" }],
          },
        }, 201);
      }
      return jsonResponse({}, 404);
    });

    renderPanel({ changeRequestsReady: true, canReview: true });
    await screen.findByText("已读取活动 release SHA");
    const checkboxes = screen.getAllByRole("checkbox");
    fireEvent.click(checkboxes[checkboxes.length - 1]);
    fireEvent.click(screen.getByRole("button", { name: "校验并预览撤回请求" }));

    const modal = await screen.findByRole("dialog");
    expect(within(modal).getByText("全有且全部匹配")).toBeTruthy();
    expect(within(modal).getByText(/确认令牌有效期/)).toBeTruthy();
    expect(within(modal).getByText("提交后仍需 root runner 处理")).toBeTruthy();
    fireEvent.click(within(modal).getByRole("button", { name: "提交撤回请求" }));

    await screen.findByText("待处理");
    expect(screen.getByText(/待 root runner 处理/)).toBeTruthy();
    expect(screen.getByText(/活动资料快照未改变/)).toBeTruthy();
    expect(confirmationBody?.operation).toBe("withdraw");
    expect(confirmationBody?.confirmation_token).toMatch(/^token-/);
    expect(confirmationKey.length).toBeGreaterThanOrEqual(8);
  }, 15_000);

  it("surfaces a rejected status returned by the Gateway", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch");
    fetchMock.mockResolvedValueOnce(jsonResponse({
      data: {
        request_id: REQUEST_ID,
        operation: "withdraw",
        status: "rejected",
        expires_at: "2027-01-01T06:15:00Z",
        created_at: "2027-01-01T06:00:00Z",
        items: [{ material_id: MATERIAL_ID, status: "rejected", reason: "material_version_changed" }],
      },
    }, 200));
    expect(await fetchConsoleLibraryMaterialChangeRequest(REQUEST_ID)).toMatchObject({ state: "authenticated", request: { status: "rejected" } });

    fetchMock.mockResolvedValueOnce(jsonResponse({ error: { code: "IDEMPOTENCY_CONFLICT" } }, 409));
    const result = await confirmConsoleLibraryMaterialChangeRequest({
      operation: "withdraw",
      confirmation_token: "x".repeat(40),
      expected_release_id: RELEASE_ID,
      expected_release_sha256: RELEASE_SHA,
      materials: [{ material_id: MATERIAL_ID, expected_sha256: MATERIAL_SHA, expected_revision: "revision-1" }],
    }, "idem-key-123");
    expect(result).toEqual({ state: "conflict", code: "IDEMPOTENCY_CONFLICT" });
  });
});
