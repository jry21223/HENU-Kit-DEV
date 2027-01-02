import { fireEvent, render, screen } from "@testing-library/react";
import { ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";
import { StrictMode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { LibraryAuditPanel } from "./LibraryAuditPanel";
import { consoleTheme } from "@/theme";

const RELEASE = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb";
const DIGEST = "c".repeat(64);
const EVENT = "11111111-1111-4111-8111-111111111111";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function renderPanel() {
  return render(
    <ConfigProvider locale={zhCN} theme={{ ...consoleTheme, token: { ...consoleTheme.token, motion: false } }}>
      <LibraryAuditPanel />
    </ConfigProvider>,
  );
}

function page(events: unknown[] = []) {
  return {
    data: {
      read_only: true,
      release_id: RELEASE,
      next_cursor: null,
      checked_at: "2027-01-01T06:00:00Z",
      active_release: {
        release_id: RELEASE,
        receipt_sha256: DIGEST,
        activation_digest: DIGEST,
        activated_at: "2027-01-01T05:57:00Z",
        material_counts: { total: 2, published: 1, withdrawn: 1, public_free: 1, authenticated: 1, restricted: 0 },
      },
      release_evidence: {
        projection_status: "missing",
        projection_note: "暂无 runner 投影",
        delivery_count: 0,
        webhook_succeeded_not_published: false,
      },
      events,
    },
    request_id: "req_audit",
  };
}

describe("Library audit panel", () => {
  afterEach(() => vi.restoreAllMocks());

  it("shows the empty audit state", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(jsonResponse(page()));
    renderPanel();
    fireEvent.click(screen.getByRole("button", { name: /查看审计/ }));
    expect(await screen.findByText("当前活动版本暂无激活切换记录。"));
    expect(screen.getByText("暂无 runner 投影")).toBeTruthy();
  });

  it("guides a cursor conflict back to the first page", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(jsonResponse({ error: { code: "AUDIT_CURSOR_VERSION_CONFLICT", message: "changed" }, request_id: "req_conflict" }, 409));
    renderPanel();
    fireEvent.click(screen.getByRole("button", { name: /查看审计/ }));
    expect(await screen.findByText("活动资料版本已切换，审计游标已失效")).toBeTruthy();
    expect(screen.getByRole("button", { name: "从第一页重新加载" })).toBeTruthy();
  });

  it.each([
    ["denied", 403, "没有资料库审计读取权限"],
    ["unavailable", 503, "暂时无法读取资料库审计"],
  ])("surfaces %s without exposing write controls", async (_name, status, title) => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(jsonResponse({}, status));
    renderPanel();
    fireEvent.click(screen.getByRole("button", { name: /查看审计/ }));
    expect(await screen.findByText(title)).toBeTruthy();
    expect(screen.queryByText("发布")).toBeNull();
  });

  it("renders an activation event in the audit drawer", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(jsonResponse(page([
      {
        event_id: EVENT,
        event_type: "release_activated",
        occurred_at: "2027-01-01T05:57:00Z",
        outcome: "succeeded",
        release_id: RELEASE,
        previous_release_id: null,
        activation_digest: DIGEST,
        material_count: 2,
        summary: "Activated public release with 2 materials",
      },
    ])));
    renderPanel();
    fireEvent.click(screen.getByRole("button", { name: /查看审计/ }));
    expect(await screen.findByText("Activated public release with 2 materials")).toBeTruthy();
    expect(screen.getAllByText(/只读/).length).toBeGreaterThan(0);
    expect(document.body.textContent).not.toContain("object_key");
    expect(document.body.textContent).not.toContain("signed_url");
  });

  it("ignores a stale response after the drawer request is superseded", async () => {
    const pending: Array<(response: Response) => void> = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(() => new Promise((resolve) => {
      pending.push(resolve);
    }));
    renderPanel();
    fireEvent.click(screen.getByRole("button", { name: /查看审计/ }));
    expect(pending).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "关闭" }));
    fireEvent.click(screen.getByRole("button", { name: /查看审计/ }));
    expect(pending).toHaveLength(2);

    const event = {
      event_id: EVENT,
      event_type: "release_activated",
      occurred_at: "2027-01-01T05:57:00Z",
      outcome: "succeeded",
      release_id: RELEASE,
      previous_release_id: null,
      activation_digest: DIGEST,
      material_count: 2,
      summary: "fresh response",
    };
    pending[0](jsonResponse(page([{ ...event, summary: "stale response" }])));
    pending[1](jsonResponse(page([event])));
    expect(await screen.findByText("fresh response")).toBeTruthy();
    expect(screen.queryByText("stale response")).toBeNull();
  });

  it("keeps the audit result under React StrictMode remounts", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(jsonResponse(page([
      {
        event_id: EVENT,
        event_type: "release_activated",
        occurred_at: "2027-01-01T05:57:00Z",
        outcome: "succeeded",
        release_id: RELEASE,
        previous_release_id: null,
        activation_digest: DIGEST,
        material_count: 2,
        summary: "strict mode response",
      },
    ])));
    render(
      <StrictMode>
        <ConfigProvider locale={zhCN} theme={{ ...consoleTheme, token: { ...consoleTheme.token, motion: false } }}>
          <LibraryAuditPanel />
        </ConfigProvider>
      </StrictMode>,
    );
    fireEvent.click(screen.getByRole("button", { name: /查看审计/ }));
    expect(await screen.findByText("strict mode response")).toBeTruthy();
  });
});
