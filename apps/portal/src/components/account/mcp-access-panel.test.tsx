// @vitest-environment jsdom

import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import AccountMcpPage from "@/app/account/(console)/mcp/page";
import { AccountConsoleSessionProvider } from "./account-console-session";

vi.mock("./use-reveal", () => ({ useReveal: () => {} }));

const user = { user_id: "11111111-1111-4111-8111-111111111111", display_name: "河大同学" };
const unbound = { bound: false, degraded: false, warning: "" };
const snapshot = {
  configured: true,
  user,
  public_mcp_url: "https://henukit.cn/mcp/public",
  personal_mcp_url: "https://henukit.cn/mcp/personal",
  library_mcp_url: "https://henukit.cn/mcp/library",
  kb_mcp_url: "https://henukit.cn/mcp/kb",
  public_tools: [{ name: "campus_calendar", description: "查询学校校历" }],
  personal_read_tools: [],
  personal_write_tools: [],
  campus_account: unbound,
  tokens: [],
  recent_calls: [{ id: 1, created_at: "2026-12-05T09:00:00Z", tool_name: "query_schedule", token_prefix: "hb_pat_prefix", required_scope: "campus:read", ok: true, latency_ms: 27 }],
};

const path = "/api/v1/account/mcp";

describe("Account Console MCP access", () => {
  let container: HTMLDivElement;
  let root: Root;
  const requireLogin = vi.fn();

  beforeEach(() => {
    vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
    vi.stubEnv("NEXT_PUBLIC_PORTAL_REQUIRE_GATEWAY", "1");
    vi.stubEnv("NEXT_PUBLIC_PORTAL_GATEWAY_URL", "");
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
  });

  afterEach(async () => {
    await act(async () => root.unmount());
    container.remove();
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
    requireLogin.mockClear();
  });

  async function open() {
    await act(async () => root.render(
      <AccountConsoleSessionProvider session={{ ...user, expires_at: "2030-01-01T00:00:00Z" }} requireLogin={requireLogin}>
        <AccountMcpPage />
      </AccountConsoleSessionProvider>,
    ));
  }

  function getButton(label: string) {
    const button = [...container.querySelectorAll("button")].find((element) => element.textContent === label);
    if (!button) throw new Error(`Missing button: ${label}`);
    return button;
  }

  function getInput(name: string) {
    const field = container.querySelector<HTMLInputElement>(`input[name="${name}"]`);
    if (!field) throw new Error(`Missing input: ${name}`);
    return field;
  }

  it("renders the dedicated account page and public links when personal access is unconfigured", async () => {
    const fetch = vi.fn().mockResolvedValue(Response.json({ configured: false, library_mcp_url: snapshot.library_mcp_url, kb_mcp_url: "" }));
    vi.stubGlobal("fetch", fetch);

    await open();

    expect(container.querySelector("h1")?.textContent).toBe("外部接入");
    expect(container.textContent).toContain("个人 MCP 暂未开启");
    expect(container.textContent).toContain(snapshot.library_mcp_url);
    expect(container.querySelector("form")).toBeNull();
    expect(fetch).toHaveBeenCalledWith(path, expect.objectContaining({ credentials: "same-origin", cache: "no-store" }));
  });

  it("keeps the outage inline and allows a retry", async () => {
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(Response.json(snapshot)));

    await open();
    expect(container.textContent).toContain("MCP 接入服务暂时不可用");
    await act(async () => getButton("重试").click());
    expect(container.textContent).toContain("查询学校校历");
    expect(container.textContent).toContain("query_schedule");
    expect(container.textContent).toContain("27 ms");
  });

  it("copies the selected public client configuration", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json(snapshot)));
    const clipboard = vi.fn().mockResolvedValue(undefined);
    const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: clipboard } });
    try {
      await open();
      const cursor = getButton("Cursor");
      await act(async () => cursor.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, button: 0 })));
      await act(async () => getButton("复制配置").click());
      expect(cursor.getAttribute("aria-selected")).toBe("true");
      expect(JSON.parse(clipboard.mock.calls[0][0])).toEqual({ mcpServers: {
        "henu-public": { url: snapshot.public_mcp_url },
        "henu-library": { url: snapshot.library_mcp_url },
        "henu-kb": { url: snapshot.kb_mcp_url },
      } });
    } finally {
      if (original) Object.defineProperty(navigator, "clipboard", original);
      else Reflect.deleteProperty(navigator, "clipboard");
    }
  });

  it("issues a token once, lets the user dismiss the secret, and revokes it from the list", async () => {
    const plaintext = "hb_pat_once_only";
    const token = {
      token_id: "tok_123", label: "课程查询", token_prefix: "hb_pat_pref", scopes: ["campus:read"],
      expires_at: null, revoked_at: null,
    };
    const fetch = vi.fn()
      .mockResolvedValueOnce(Response.json(snapshot))
      .mockResolvedValueOnce(Response.json({ token, plaintext_token: plaintext }, { status: 201 }))
      .mockResolvedValueOnce(Response.json({ revoked: true, token: { ...token, revoked_at: "2026-12-06T12:00:00Z" } }));
    vi.stubGlobal("fetch", fetch);

    await open();
    const ttlTrigger = container.querySelector<HTMLButtonElement>("#mcp-ttl-days");
    expect(ttlTrigger?.textContent).toContain("7 天");
    await act(async () => ttlTrigger?.click());
    const options = Array.from(document.querySelectorAll<HTMLElement>("[role='option']"));
    expect(options.map((el) => el.textContent?.trim())).toEqual(["1 天", "7 天", "永久"]);
    const permanent = options.find((el) => el.textContent?.includes("永久"));
    await act(async () => permanent?.click());
    expect(ttlTrigger?.textContent).toContain("永久");
    getInput("label").value = token.label;
    await act(async () => getInput("label").form?.requestSubmit());
    expect(fetch).toHaveBeenNthCalledWith(2, `${path}/tokens`, expect.objectContaining({
      method: "POST",
      mode: "same-origin",
      referrerPolicy: "same-origin",
      body: JSON.stringify({ label: token.label, scopes: ["campus:read"], ttl_days: 0 }),
    }));
    expect(container.textContent).toContain(plaintext);
    expect(container.textContent).toContain(`Bearer ${plaintext}`);
    expect(container.textContent).toContain("永久有效");
    await act(async () => getButton("关闭明文").click());
    expect(container.textContent).not.toContain(plaintext);
    await act(async () => getButton("吊销").click());
    expect(fetch).toHaveBeenNthCalledWith(3, `${path}/tokens/tok_123/revoke`, expect.objectContaining({ method: "POST" }));
    expect(container.textContent).toContain("已吊销");
    expect(container.textContent).not.toContain(plaintext);
  });

  it.each([
    [400, "IDS_REDIRECT_FAILED", "统一认证", "ids.henu.edu.cn"],
    [400, "IDS_CAPTCHA_REQUIRED", "验证码", "ids.henu.edu.cn"],
    [400, "IDS_MFA_REQUIRED", "二次认证", "安全验证"],
    [400, "IDS_PASSWORD_CHANGE_REQUIRED", "修改密码", "新密码"],
    [400, "IDS_SECURITY_ACTION_REQUIRED", "安全处理", "ids.henu.edu.cn"],
    [400, "IDS_INVALID_CREDENTIALS", "学号或密码", "大小写"],
    [504, "IDS_UPSTREAM_TIMEOUT", "超时", "刷新"],
    [503, "IDS_UPSTREAM_UNAVAILABLE", "统一认证", "维护"],
    [400, "JW_ACCOUNT_LOCKED", "锁定", "教务处"],
    [400, "JW_RATE_LIMITED", "频繁", "1 至 3 分钟"],
    [400, "JW_ACCESS_DENIED", "拒绝", "xk.henu.edu.cn"],
    [502, "JW_REDIRECT_FAILED", "教务系统", "xk.henu.edu.cn"],
    [500, "STORE_WRITE_FAILED", "保存", "排查编号"],
    [503, "GATEWAY_UPSTREAM_UNAVAILABLE", "绑定服务", "刷新"],
    [400, "BIND_FAILED", "稍后重试", "排查编号"],
    [429, "RATE_LIMITED", "频繁", "片刻"],
    [400, "STORE_VERIFY_FAILED", "绑定状态", "刷新"],
    [400, "IDS_ACCOUNT_LOCKED", "锁定", "解锁"],
    [400, "JW_RESULT_UNKNOWN", "教务", "查看"],
    [400, "secret-unknown", "稍后重试", "排查编号"],
  ] as const)("shows a safe binding hint and action guidance for %i %s", async (status, code, hint, actionHint) => {
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(Response.json(snapshot))
      .mockResolvedValueOnce(Response.json({
        error: code,
        message: "敏感 secret-stack",
        action_hint: "secret-action",
      }, { status })));
    await open();
    getInput("username").value = "20261234";
    const password = getInput("password");
    password.value = "secret-password";
    await act(async () => password.form?.requestSubmit());
    const alert = container.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain(hint);
    expect(alert?.textContent).toContain(actionHint);
    expect(alert?.querySelector("code")?.textContent).toBe(code === "secret-unknown" ? "BIND_FAILED" : code);
    expect(container.textContent).not.toContain("secret");
    expect(password.value).toBe("");
  });

  it("discloses structured redirect diagnostics on demand and copies sanitized fields without credentials", async () => {
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(Response.json(snapshot))
      .mockResolvedValueOnce(Response.json({
        error: "JW_REDIRECT_FAILED",
        error_code: "JW_REDIRECT_FAILED",
        message: "raw https://ids.henu.edu.cn/?ticket=ST-secret",
        stage: "jw_redirect",
        reason: "redirect_blocked",
        detail_code: "host_not_allowed",
        retryable: true,
        http_status: 302,
        request_id: "hb_trace_20261229_jw",
        redirect_reason: "host_not_allowed",
        from_host: "ids",
        to_host: "xk",
      }, { status: 400 })));

    const clipboard = vi.fn().mockResolvedValue(undefined);
    const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: clipboard } });
    try {
      await open();
      getInput("username").value = "2026998877";
      const password = getInput("password");
      password.value = "my-secret-pass";
      await act(async () => password.form?.requestSubmit());

      const card = container.querySelector('[data-campus-bind-error="JW_REDIRECT_FAILED"]');
      const alert = card?.querySelector('[role="alert"]');
      expect(alert?.textContent).toContain("可重试");
      expect(alert?.textContent).toContain("统一认证已通过");
      expect(alert?.querySelector('[role="status"]')).toBeNull();

      const toggle = card?.querySelector<HTMLButtonElement>('button[aria-expanded]');
      expect(toggle?.getAttribute("aria-expanded")).toBe("false");
      expect(card?.textContent).not.toContain("hb_trace_20261229_jw");

      await act(async () => toggle?.click());
      expect(toggle?.getAttribute("aria-expanded")).toBe("true");
      expect(card?.textContent).toContain("jw_redirect");
      expect(card?.textContent).toContain("host_not_allowed");
      expect(card?.textContent).toContain("ids → xk");
      expect(card?.textContent).toContain("302");
      expect(card?.textContent).toContain("hb_trace_20261229_jw");

      const copyButton = [...container.querySelectorAll("button")].find((btn) => btn.textContent?.includes("复制排查信息"));
      expect(copyButton).toBeTruthy();
      await act(async () => copyButton?.click());

      expect(clipboard).toHaveBeenCalledOnce();
      const copied = clipboard.mock.calls[0][0] as string;
      expect(copied).toContain("error_code: JW_REDIRECT_FAILED");
      expect(copied).toContain("stage: jw_redirect");
      expect(copied).toContain("reason: redirect_blocked");
      expect(copied).toContain("detail_code: host_not_allowed");
      expect(copied).toContain("redirect_reason: host_not_allowed");
      expect(copied).toContain("redirect_hosts: ids -> xk");
      expect(copied).toContain("http_status: 302");
      expect(copied).toContain("request_id: hb_trace_20261229_jw");
      expect(copied).not.toContain("2026998877");
      expect(copied).not.toContain("my-secret-pass");
      expect(copied).not.toContain("ST-secret");
      expect(copyButton?.getAttribute("data-copy-state")).toBe("copied");
      expect(copyButton?.textContent).toContain("已复制排查信息");
    } finally {
      if (original) Object.defineProperty(navigator, "clipboard", original);
      else Reflect.deleteProperty(navigator, "clipboard");
    }
  });

  it("shows non-retryable browser guidance for IDS_CAPTCHA_REQUIRED and focuses password on retry", async () => {
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(Response.json(snapshot))
      .mockResolvedValueOnce(Response.json({
        error: "IDS_CAPTCHA_REQUIRED",
        stage: "ids_form",
        reason: "captcha_required",
        retryable: false,
        request_id: "req_captcha_01",
      }, { status: 400 })));

    await open();
    getInput("username").value = "20261234";
    const password = getInput("password");
    password.value = "campus-secret";
    await act(async () => password.form?.requestSubmit());

    const card = container.querySelector('[data-campus-bind-error="IDS_CAPTCHA_REQUIRED"]');
    expect(card?.textContent).toContain("需先处理");
    const idsLink = card?.querySelector<HTMLAnchorElement>('a[href="https://ids.henu.edu.cn"]');
    expect(idsLink?.textContent).toContain("前往统一认证");
    expect(idsLink?.getAttribute("rel")).toContain("noopener");
    await act(async () => getButton("处理后重新绑定").click());
    expect(document.activeElement).toBe(password);
  });

  it("shows a local network error without revealing the exception", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce(Response.json(snapshot))
      .mockRejectedValueOnce(new Error("secret-stack")));
    await open();
    getInput("username").value = "20261234";
    const password = getInput("password");
    password.value = "secret-password";
    await act(async () => password.form?.requestSubmit());
    const alert = container.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain("检查网络");
    expect(alert?.querySelector("code")?.textContent).toBe("PORTAL_NETWORK_ERROR");
    expect(container.textContent).not.toContain("secret");
  });

  it("clears the campus password before binding returns and allows unbinding", async () => {
    const username = "20261234";
    const password = "campus-password";
    let finishBinding!: (response: Response) => void;
    const fetch = vi.fn()
      .mockResolvedValueOnce(Response.json(snapshot))
      .mockReturnValueOnce(new Promise<Response>((resolve) => { finishBinding = resolve; }))
      .mockResolvedValueOnce(Response.json({ campus_account: unbound }));
    vi.stubGlobal("fetch", fetch);

    await open();
    getInput("username").value = username;
    const passwordField = getInput("password");
    expect(passwordField.type).toBe("password");
    passwordField.value = password;
    await act(async () => passwordField.form?.requestSubmit());
    expect(fetch).toHaveBeenNthCalledWith(2, `${path}/campus-account/bind`, expect.objectContaining({
      method: "POST", body: JSON.stringify({ username, password }),
    }));
    expect(passwordField.value).toBe("");
    await act(async () => finishBinding(Response.json({ campus_account: { ...unbound, bound: true } })));
    expect(container.textContent).toContain("已绑定");
    await act(async () => getButton("解除校园绑定").click());
    expect(fetch).toHaveBeenNthCalledWith(3, `${path}/campus-account/unbind`, expect.objectContaining({ method: "POST" }));
    expect(container.textContent).toContain("未绑定");
  });

  it("uses the Account Console login handler when the Portal Session expires", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ error: "LOGIN_REQUIRED" }, { status: 401 })));

    await open();

    expect(requireLogin).toHaveBeenCalledOnce();
    expect(container.querySelector("form")).toBeNull();
  });
});
