import { fireEvent, render, screen } from "@testing-library/react";
import { ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ConsoleContext, type ConsoleContextValue } from "@/lib/console-context";
import { consoleTheme } from "@/theme";
import { LibraryReleaseChangePanel } from "./LibraryReleaseChangePanel";

const ACTIVE_ID = "a".repeat(40) + "-" + "b".repeat(16);
const RETAINED_ID = "c".repeat(40) + "-" + "d".repeat(16);
const sessionContext: ConsoleContextValue = {
  authState: "authenticated",
  permissions: ["library.read", "library.review"],
  scopes: [{ kind: "product", product_code: "library" }],
  principalGeneration: 1,
  sessionExpired: false,
  overviewState: "ready",
  authorizedNav: [],
  refreshSession: async () => {},
  refreshOverview: async () => {},
  requestSignOut: () => {},
};

function renderPanel(value: Partial<ConsoleContextValue> = {}) {
  return render(
    <ConfigProvider locale={zhCN} theme={{ ...consoleTheme, token: { ...consoleTheme.token, motion: false } }}>
      <ConsoleContext.Provider value={{ ...sessionContext, ...value }}>
        <LibraryReleaseChangePanel />
      </ConsoleContext.Provider>
    </ConfigProvider>,
  );
}

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

afterEach(() => vi.restoreAllMocks());

describe("LibraryReleaseChangePanel", () => {
  it("gates the request form when library.review is absent", () => {
    renderPanel({ permissions: ["library.read"] });
    expect(screen.getByText("需要 library.review 权限")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "打开请求表单" })).toBeNull();
  });

  it("keeps queue disabled when change_requests_ready is false after dry-run", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      jsonResponse({
        data: {
          ready: false,
          operation: "replacement",
          all_match: false,
          expected_active_release_id: ACTIVE_ID,
          expected_active_receipt_sha256: "1".repeat(64),
          expected_retained_release_id: RETAINED_ID,
          expected_retained_receipt_sha256: "2".repeat(64),
          retained_release_present: false,
        },
      }),
    );
    renderPanel();
    fireEvent.click(screen.getByRole("button", { name: "打开请求表单" }));
    expect(screen.getByRole("dialog")).toBeTruthy();

    fireEvent.change(screen.getByLabelText(/活动版本 ID/), { target: { value: ACTIVE_ID } });
    fireEvent.change(screen.getByLabelText(/活动版本回执 SHA-256/), { target: { value: "1".repeat(64) } });
    fireEvent.change(screen.getByLabelText(/保留版本 ID/), { target: { value: RETAINED_ID } });
    fireEvent.change(screen.getByLabelText(/保留版本回执 SHA-256/), { target: { value: "2".repeat(64) } });
    fireEvent.click(screen.getByRole("button", { name: "执行只读 dry-run" }));

    expect(await screen.findByText("请求能力尚未就绪")).toBeTruthy();
    const queueButton = screen.getByRole("button", { name: "队列未启用" });
    expect((queueButton as HTMLButtonElement).disabled).toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock.mock.calls[0]?.[0]).toBe("/api/v1/console/release-change-requests/dry-run");
  });

  it("keeps the public wording explicit that no activation occurs", () => {
    renderPanel();
    expect(screen.getByText(/不会执行版本替换、恢复或激活/)).toBeTruthy();
  });
});
