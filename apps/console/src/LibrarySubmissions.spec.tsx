import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { App as AntApp, ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import type { ConsoleLibrarySubmission } from "./lib/console-extensions";
import { consoleTheme } from "./theme";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const fullSession = {
  user: { id: "171f1c6f-7b10-4c92-91a2-b39bf5af5302" },
  access_context: {
    permissions: [
      "console.overview.read",
      "library.read",
      "library.review",
      "library.manage",
    ],
    scopes: [
      { kind: "platform" },
      { kind: "product", product_code: "library" },
    ],
    verified_at: "2026-11-28T04:00:00Z",
  },
  expires_at: "2026-11-28T08:00:00Z",
};

const readOnlySession = {
  ...fullSession,
  access_context: {
    ...fullSession.access_context,
    permissions: ["console.overview.read", "library.read"],
  },
};

function renderLibrary(path = "/library") {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <ConfigProvider
      locale={zhCN}
      theme={{ ...consoleTheme, token: { ...consoleTheme.token, motion: false } }}
    >
      <AntApp>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={[path]}>
            <App />
          </MemoryRouter>
        </QueryClientProvider>
      </AntApp>
    </ConfigProvider>,
  );
}

const samplePendingTextbook: ConsoleLibrarySubmission = {
  id: "11111111-1111-4111-8111-111111111111",
  submitter_user_id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
  status: "pending_review",
  subject: "计算机网络",
  material_type: "textbook",
  title: "计算机网络开源教材",
  proposed_filename: "计算机网络开源教材.pdf",
  original_filename: "net-book.pdf",
  content_type: "application/pdf",
  year: "2026",
  college: "计算机学院",
  byte_size: 2048 * 1024,
  sha256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  oss_object_key: "submissions/pending/11111111-1111-4111-8111-111111111111/net-book.pdf",
  attribution_mode: "named",
  attribution_role: "collector",
  public_display_name: "李四",
  source_type: "teacher-handout",
  source_note: "任课教师公开发布的开源讲义合集",
  license_status: "learning-reference",
  review_status: null,
  no_pii_confirmed: true,
  copyright_confirmed: true,
  version: 1,
  created_at: "2026-11-28T01:00:00Z",
  updated_at: "2026-11-28T01:00:00Z",
};

const sampleDuplicateHashItem: ConsoleLibrarySubmission = {
  ...samplePendingTextbook,
  id: "22222222-2222-4222-8222-222222222222",
  submitter_user_id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
  status: "pr_open",
  title: "计算机网络同哈希投稿",
  attribution_mode: "anonymous",
  public_display_name: "",
  github_pr_number: 42,
  github_pr_url: "https://github.com/jry21223/HENU-Final-Review/pull/42",
  github_branch: "submission/22222222-2222-4222-8222-222222222222",
  version: 2,
};

const sampleFailedPRItem: ConsoleLibrarySubmission = {
  ...samplePendingTextbook,
  id: "33333333-3333-4333-8333-333333333333",
  status: "pr_failed",
  title: "操作系统期末回忆版",
  material_type: "exam",
  sha256: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
  pr_error: "GitHub workflow dispatch returned 502",
  version: 3,
};

describe("LibraryPage submission review", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    window.sessionStorage.clear();
  });

  it("handles submission filtering, 60s download grant, textbook evidence guard, approve pr_creating/pr_failed, reject & retry-pr", async () => {
    const approveCalls: { key: string | null; body: Record<string, unknown> }[] = [];
    const rejectCalls: { key: string | null; body: Record<string, unknown> }[] = [];
    const retryCalls: { key: string | null; body: Record<string, unknown> }[] = [];
    const listQueries: string[] = [];
    const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);

    let submissions = [
      { ...samplePendingTextbook },
      { ...sampleDuplicateHashItem },
      { ...sampleFailedPRItem },
    ];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.endsWith("/session")) return jsonResponse({ data: fullSession, request_id: "req_s" });
      if (url.endsWith("/readiness")) {
        return jsonResponse({
          data: {
            management: "ready",
            reason: "native_catalog_ready",
            capabilities: { workspace: true, commands: true, operation_results: true, review: true },
            checked_at: fullSession.expires_at,
          },
          request_id: "req_r",
        });
      }
      if (url.endsWith("/api/v1/library")) {
        return jsonResponse({
          data: { degraded: false, courses: [], submissions: [], materials: [], corrections: [] },
          request_id: "req_lib",
        });
      }
      if (url.includes("/api/v1/library/submissions/") && url.endsWith("/download-grant")) {
        return jsonResponse(
          {
            data: {
              method: "GET",
              location: "https://henukit.oss-cn-beijing.aliyuncs.com/submissions/pending/secret-signed-url",
              expires_at: "2026-11-28T05:01:00Z",
            },
            request_id: "req_dg",
          },
          201,
        );
      }
      if (url.includes("/api/v1/library/submissions/") && url.endsWith("/approve")) {
        const parsed = JSON.parse(String(init?.body)) as Record<string, unknown>;
        approveCalls.push({ key: new Headers(init?.headers).get("Idempotency-Key"), body: parsed });
        const next: ConsoleLibrarySubmission = {
          ...samplePendingTextbook,
          status: "pr_failed",
          review_status: "verified",
          license_status: "authorized-redistribution",
          source_note: String(parsed.source_note ?? ""),
          pr_error: "GitHub dispatch 502 temporary error",
          version: 2,
        };
        submissions = submissions.map((s) => (s.id === next.id ? next : s));
        return jsonResponse({ data: next, request_id: "req_app" }, 200);
      }
      if (url.includes("/api/v1/library/submissions/") && url.endsWith("/retry-pr")) {
        const parsed = JSON.parse(String(init?.body)) as Record<string, unknown>;
        retryCalls.push({ key: new Headers(init?.headers).get("Idempotency-Key"), body: parsed });
        if (url.includes(samplePendingTextbook.id)) {
          return jsonResponse(
            {
              error: {
                code: "SUBMISSION_PR_CREATION_IN_PROGRESS",
                message: "当前入库任务仍在有效期内",
              },
              request_id: "req_retry_conflict",
            },
            409,
          );
        }
        const retried: ConsoleLibrarySubmission = {
          ...sampleFailedPRItem,
          status: "pr_creating",
          pr_error: null,
          version: 4,
        };
        submissions = submissions.map((s) => (s.id === retried.id ? retried : s));
        return jsonResponse({ data: retried, request_id: "req_retry_ok" }, 200);
      }
      if (url.includes("/api/v1/library/submissions/") && url.endsWith("/reject")) {
        const parsed = JSON.parse(String(init?.body)) as Record<string, unknown>;
        rejectCalls.push({ key: new Headers(init?.headers).get("Idempotency-Key"), body: parsed });
        const rejected: ConsoleLibrarySubmission = {
          ...samplePendingTextbook,
          status: "rejected",
          review_note: String(parsed.review_note ?? ""),
          version: 2,
        };
        submissions = submissions.map((s) => (s.id === rejected.id ? rejected : s));
        return jsonResponse({ data: rejected, request_id: "req_rej" }, 200);
      }
      if (url.includes("/api/v1/library/submissions/")) {
        const id = url.split("/api/v1/library/submissions/")[1];
        const found = submissions.find((s) => s.id === id);
        return found ? jsonResponse({ data: found, request_id: "req_det" }) : jsonResponse({}, 404);
      }
      if (url.includes("/api/v1/library/submissions")) {
        listQueries.push(url);
        const statusParam = new URL(url, "https://console.henukit.cn").searchParams.get("status");
        const filtered = statusParam ? submissions.filter((s) => s.status === statusParam) : submissions;
        return jsonResponse({ data: { submissions: filtered }, request_id: "req_list" });
      }
      return jsonResponse({}, 404);
    });

    renderLibrary();
    fireEvent.click(await screen.findByText("用户投稿审核"));
    expect(screen.queryByText("贡献榜赛季管理")).toBeNull();

    expect(await screen.findByText("计算机网络开源教材")).toBeTruthy();
    expect(screen.getAllByText("同哈希多条").length).toBeGreaterThanOrEqual(1);
    const prLink = screen.getByText(/PR #42/).closest("a")!;
    expect(prLink.getAttribute("target")).toBe("_blank");
    expect(prLink.getAttribute("rel")).toContain("noopener");

    // Status filter sends query param
    fireEvent.mouseDown(screen.getByLabelText("投稿状态筛选"));
    fireEvent.click(await screen.findByText("待审核 (pending_review)"));
    await waitFor(() =>
      expect(listQueries.some((q) => q.includes("status=pending_review"))).toBe(true),
    );

    // Open textbook submission review drawer
    fireEvent.click((await screen.findAllByText("审核处理"))[0].closest("button")!);
    expect(await screen.findByText(/公开 GitHub Pull Request 隐私与版权核验警示/)).toBeTruthy();

    // 60s download grant opens URL without persisting raw OSS URL in DOM
    fireEvent.click(screen.getByText(/下载暂存文件核验（60 秒有效）/).closest("button")!);
    await waitFor(() =>
      expect(openSpy).toHaveBeenCalledWith(
        "https://henukit.oss-cn-beijing.aliyuncs.com/submissions/pending/secret-signed-url",
        "_blank",
        "noopener,noreferrer",
      ),
    );
    expect(await screen.findByText(/已签发 60 秒临时只读下载授权/)).toBeTruthy();
    expect(document.body.textContent).not.toContain("secret-signed-url");

    // Textbook guard: attempting approve without authorized-redistribution fails client-side
    const drawer = document.querySelector(".ant-drawer-content-wrapper") as HTMLElement;
    expect(drawer).toBeTruthy();
    fireEvent.change(within(drawer).getByLabelText("来源与授权说明 (source_note)"), {
      target: { value: "出版社官方\n开源授权许可" },
    });
    fireEvent.click(within(drawer).getByText("审核通过并创建 PR").closest("button")!);
    expect(await within(drawer).findByText("电子版教材未满足强制核验条件")).toBeTruthy();
    expect(approveCalls).toHaveLength(0);

    // Switch license_status to authorized-redistribution and submit approve -> 200 pr_failed outcome
    fireEvent.mouseDown(within(drawer).getByLabelText("许可状态 (license_status)"));
    fireEvent.click(await screen.findByText("授权再分发 (authorized-redistribution)"));
    fireEvent.click(within(drawer).getByText("审核通过并创建 PR").closest("button")!);

    await waitFor(() => expect(approveCalls).toHaveLength(1));
    expect(approveCalls[0].key).toBeTruthy();
    expect(approveCalls[0].body).toMatchObject({
      version: 1,
      material_type: "textbook",
      review_status: "verified",
      license_status: "authorized-redistribution",
      source_note: "出版社官方 开源授权许可",
    });
    expect(await within(drawer).findByText("已记录审核通过，但同步创建 GitHub PR 失败")).toBeTruthy();

    // Retry PR right from pr_failed state -> surfaces 409 SUBMISSION_PR_CREATION_IN_PROGRESS
    fireEvent.click(within(drawer).getByText("重试创建 PR").closest("button")!);
    await waitFor(() => expect(retryCalls).toHaveLength(1));
    expect(retryCalls[0].body).toEqual({ version: 2 });
    expect(await within(drawer).findByText("当前 PR 创建仍在进行中，请等待超时后再重试。")).toBeTruthy();

    // Retry PR on sampleFailedPRItem succeeds -> transitions to pr_creating (200)
    fireEvent.click(within(drawer).getByLabelText("关闭"));
    fireEvent.mouseDown(screen.getByLabelText("投稿状态筛选"));
    const allOpts = await screen.findAllByText("全部");
    fireEvent.click(allOpts[allOpts.length - 1]);
    expect(await screen.findByText("操作系统期末回忆版")).toBeTruthy();
    const failedRow = screen.getByText("操作系统期末回忆版").closest("tr")!;
    fireEvent.click(within(failedRow).getByText("审核处理").closest("button")!);
    const retryDrawer = (() => { const nodes = document.querySelectorAll(".ant-drawer-content-wrapper"); return nodes[nodes.length - 1] as HTMLElement; })();
    fireEvent.click(within(retryDrawer).getByText("重试创建 PR").closest("button")!);
    expect(await within(retryDrawer).findByText("已重新触发 GitHub PR 创建")).toBeTruthy();
  }, 15000);

  it.each([
    {
      failure: "service unavailable",
      status: 503,
      code: "DEPENDENCY_UNAVAILABLE",
      notice: "暂时无法确认驳回结果，请稍后重试。",
      retryVersion: 3,
    },
    {
      failure: "version conflict",
      status: 409,
      code: "SUBMISSION_VERSION_CONFLICT",
      notice: "此次驳回未完成，请核对最新投稿状态后再操作。",
      retryVersion: 4,
    },
  ])("rejects a failed PR submission after $failure", async ({ status, code, notice, retryVersion }) => {
    let submission = { ...sampleFailedPRItem };
    const rejectCalls: { body: unknown; key: string | null }[] = [];
    let listRequests = 0;
    const detailPath = `/api/v1/library/submissions/${submission.id}`;
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      const { pathname } = new URL(url, "https://console.henukit.cn");
      if (pathname.endsWith("/session")) return jsonResponse({ data: fullSession, request_id: "req_session" });
      if (pathname.endsWith("/readiness")) {
        return jsonResponse({
          data: {
            management: "ready",
            reason: "native_catalog_ready",
            capabilities: { workspace: true, commands: true, operation_results: true, review: true },
            checked_at: fullSession.expires_at,
          },
          request_id: "req_readiness",
        });
      }
      if (pathname === "/api/v1/library") {
        return jsonResponse({
          data: { degraded: false, courses: [], submissions: [], materials: [], corrections: [] },
          request_id: "req_library",
        });
      }
      if (pathname === "/api/v1/library/submissions") {
        listRequests++;
        return jsonResponse({ data: { submissions: [submission] }, request_id: "req_submissions" });
      }
      if (pathname === detailPath) return jsonResponse({ data: submission, request_id: "req_detail" });
      if (pathname === `${detailPath}/reject` && init?.method === "POST") {
        const body = JSON.parse(String(init.body)) as { version: number; review_note: string };
        rejectCalls.push({ body, key: new Headers(init.headers).get("Idempotency-Key") });
        if (rejectCalls.length === 1) {
          submission = { ...submission, version: retryVersion };
          return jsonResponse({
            error: { code, message: "Reject request failed" },
            request_id: "req_reject_failed",
          }, status);
        }
        submission = { ...submission, status: "rejected", version: body.version + 1, review_note: body.review_note };
        return jsonResponse({ data: submission, request_id: "req_rejected" });
      }
      return jsonResponse({}, 404);
    });

    renderLibrary();
    fireEvent.click(await screen.findByText("用户投稿审核"));
    fireEvent.click((await screen.findByText("审核处理")).closest("button")!);
    const title = await screen.findByText(`投稿审核详情 · ${submission.title}`);
    const drawer = within(title.closest<HTMLElement>('[role="dialog"]')!);
    expect(drawer.queryByText("重试创建 PR")).toBeTruthy();
    expect(drawer.queryByText(/投稿人可重新上传，资料库会再次检查文件是否重复/)).toBeTruthy();
    const upstreamHint = drawer.getByText(/请先检查 GitHub.*如有仍开放的 PR，请先关闭，再驳回/);
    expect(upstreamHint.textContent).toContain(`submission/${submission.id}`);
    const reject = drawer.getByText("驳回并释放稿件").closest("button")!;

    fireEvent.click(reject);
    expect(await drawer.findByText("请填写驳回原因")).toBeTruthy();
    expect(rejectCalls).toHaveLength(0);

    const reason = "请核对公开授权后重新投稿";
    fireEvent.change(drawer.getByLabelText(/驳回原因/), { target: { value: reason } });
    fireEvent.click(reject);
    expect(await screen.findByText(notice)).toBeTruthy();
    if (status === 409) {
      await waitFor(() => expect(listRequests).toBe(2));
    }
    expect(await drawer.findByText(`v${retryVersion}`)).toBeTruthy();
    expect(drawer.getByText("PR 失败")).toBeTruthy();
    expect(drawer.getByLabelText(/驳回原因/)).toHaveProperty("value", reason);
    expect(rejectCalls[0].body).toEqual({ version: 3, review_note: reason });
    expect(rejectCalls[0].key).toBeTruthy();

    fireEvent.click(reject);
    expect(await drawer.findByText("已驳回投稿，将通过站内通知告知投稿人。")).toBeTruthy();
    expect(drawer.getByText("已驳回")).toBeTruthy();
    expect(drawer.getByText(`v${retryVersion + 1}`)).toBeTruthy();
    expect(drawer.queryByText("重试创建 PR")).toBeNull();
    expect(drawer.queryByText("驳回并释放稿件")).toBeNull();
    expect(rejectCalls).toHaveLength(2);
    expect(rejectCalls[1].body).toEqual({ version: retryVersion, review_note: reason });
    if (status === 409) {
      expect(rejectCalls[1].key).toBeTruthy();
      expect(rejectCalls[1].key).not.toBe(rejectCalls[0].key);
    } else {
      expect(rejectCalls[1].key).toBe(rejectCalls[0].key);
    }
  }, 15000);

  it("gates submission actions for library.read-only operator", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.endsWith("/session")) return jsonResponse({ data: readOnlySession, request_id: "req_s" });
      if (url.endsWith("/readiness")) {
        return jsonResponse({
          data: {
            management: "ready",
            reason: "native_catalog_ready",
            capabilities: { workspace: true, commands: true, operation_results: true, review: true },
            checked_at: fullSession.expires_at,
          },
          request_id: "req_r",
        });
      }
      if (url.endsWith("/api/v1/library")) {
        return jsonResponse({
          data: { degraded: false, courses: [], submissions: [], materials: [], corrections: [] },
          request_id: "req_lib",
        });
      }
      if (url.includes("/api/v1/library/submissions/")) {
        return jsonResponse({ data: samplePendingTextbook, request_id: "req_det" });
      }
      if (url.includes("/api/v1/library/submissions")) {
        return jsonResponse({ data: { submissions: [samplePendingTextbook] }, request_id: "req_sub" });
      }
      return jsonResponse({}, 404);
    });

    renderLibrary();
    fireEvent.click(await screen.findByText("用户投稿审核"));
    expect(screen.queryByText("贡献榜赛季管理")).toBeNull();
    expect(await screen.findByText("当前账号仅具备查看权限")).toBeTruthy();
    fireEvent.click((await screen.findByText("查看详情")).closest("button")!);
    expect(await screen.findByText(/公开 GitHub Pull Request 隐私与版权核验警示/)).toBeTruthy();
    expect(screen.queryByText(/下载暂存文件核验/)).toBeNull();
    expect(screen.queryByText("审核通过并创建 PR")).toBeNull();
    expect(screen.queryByText("确认驳回")).toBeNull();

  }, 15000);

  it("submits submission reject with normalized review_note", async () => {
    const rejectCalls: Record<string, unknown>[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.endsWith("/session")) return jsonResponse({ data: fullSession, request_id: "req_s" });
      if (url.endsWith("/readiness")) {
        return jsonResponse({
          data: {
            management: "ready",
            reason: "native_catalog_ready",
            capabilities: { workspace: true, commands: true, operation_results: true, review: true },
            checked_at: fullSession.expires_at,
          },
          request_id: "req_r",
        });
      }
      if (url.endsWith("/api/v1/library")) {
        return jsonResponse({
          data: { degraded: false, courses: [], submissions: [], materials: [], corrections: [] },
          request_id: "req_lib",
        });
      }
      if (url.includes("/api/v1/library/submissions/") && url.endsWith("/reject")) {
        const parsed = JSON.parse(String(init?.body)) as Record<string, unknown>;
        rejectCalls.push(parsed);
        return jsonResponse({
          data: { ...samplePendingTextbook, status: "rejected", review_note: String(parsed.review_note), version: 2 },
          request_id: "req_rej",
        });
      }
      if (url.includes("/api/v1/library/submissions/")) {
        return jsonResponse({ data: samplePendingTextbook, request_id: "req_det" });
      }
      if (url.includes("/api/v1/library/submissions")) {
        return jsonResponse({ data: { submissions: [samplePendingTextbook] }, request_id: "req_sub" });
      }
      return jsonResponse({}, 404);
    });

    renderLibrary();
    fireEvent.click(await screen.findByText("用户投稿审核"));
    fireEvent.click((await screen.findByText("审核处理")).closest("button")!);
    expect(await screen.findByText("驳回投稿")).toBeTruthy();
    const reviewDialog = document.querySelector(".ant-drawer-content-wrapper") as HTMLElement;
    fireEvent.change(within(reviewDialog).getByLabelText("驳回原因"), {
      target: { value: "包含个人联系方式\n请去除页眉微信号后重投" },
    });
    fireEvent.click(within(reviewDialog).getByText("确认驳回").closest("button")!);
    await waitFor(() => expect(rejectCalls).toHaveLength(1));
    expect(rejectCalls[0]).toEqual({
      version: 1,
      review_note: "包含个人联系方式 请去除页眉微信号后重投",
    });

    fireEvent.click(within(reviewDialog).getByLabelText("关闭"));
  }, 15000);

  it("handles approve returning status=pr_creating and download-grant SUBMISSION_OBJECT_NOT_FOUND", async () => {
    const noteSubmission: ConsoleLibrarySubmission = {
      ...samplePendingTextbook,
      id: "55555555-5555-4555-8555-555555555555",
      material_type: "note",
      title: "算法导论期中笔记",
      proposed_filename: "算法导论期中笔记.pdf",
      sha256: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
      review_status: null,
      version: 1,
    };

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.endsWith("/session")) return jsonResponse({ data: fullSession, request_id: "req_s" });
      if (url.endsWith("/readiness")) {
        return jsonResponse({
          data: {
            management: "ready",
            reason: "native_catalog_ready",
            capabilities: { workspace: true, commands: true, operation_results: true, review: true },
            checked_at: fullSession.expires_at,
          },
          request_id: "req_r",
        });
      }
      if (url.endsWith("/api/v1/library")) {
        return jsonResponse({
          data: { degraded: false, courses: [], submissions: [], materials: [], corrections: [] },
          request_id: "req_lib",
        });
      }
      if (url.endsWith("/download-grant")) {
        return jsonResponse(
          { error: { code: "SUBMISSION_OBJECT_NOT_FOUND", message: "暂存对象不存在" }, request_id: "req_miss" },
          400,
        );
      }
      if (url.endsWith("/approve")) {
        return jsonResponse({
          data: { ...noteSubmission, status: "pr_creating", review_status: "basic-reviewed", version: 2 },
          request_id: "req_ok",
        });
      }
      if (url.includes("/api/v1/library/submissions/")) {
        return jsonResponse({ data: noteSubmission, request_id: "req_det" });
      }
      if (url.includes("/api/v1/library/submissions")) {
        return jsonResponse({ data: { submissions: [noteSubmission] }, request_id: "req_sub" });
      }
      return jsonResponse({}, 404);
    });

    renderLibrary();
    fireEvent.click(await screen.findByText("用户投稿审核"));
    fireEvent.click((await screen.findByText("审核处理")).closest("button")!);
    expect(await screen.findByText(/公开 GitHub Pull Request 隐私与版权核验警示/)).toBeTruthy();

    fireEvent.click(screen.getByText(/下载暂存文件核验（60 秒有效）/).closest("button")!);
    expect(await screen.findByText("未找到暂存文件，请确认文件是否已上传完成或已被清理。")).toBeTruthy();

    const drawer = (() => { const nodes = document.querySelectorAll(".ant-drawer-content-wrapper"); return nodes[nodes.length - 1] as HTMLElement; })();
    fireEvent.click(within(drawer).getByText("审核通过并创建 PR").closest("button")!);
    expect(await within(drawer).findByText("已通过审核并触发 GitHub PR 创建")).toBeTruthy();
  }, 15000);
});
