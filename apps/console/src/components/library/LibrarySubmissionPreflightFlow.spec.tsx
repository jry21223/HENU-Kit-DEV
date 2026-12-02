import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ConfigProvider } from "antd";
import { afterEach, describe, expect, it, vi } from "vitest";
import { LibrarySubmissionReviewTab } from "./LibrarySubmissionReviewTab";
import {
  approveLibrarySubmission, fetchLibrarySubmissionDetail, fetchLibrarySubmissions,
  type ConsoleLibrarySubmission,
} from "@/lib/console-extensions";

vi.mock("@/lib/console-extensions", () => ({
  approveLibrarySubmission: vi.fn(),
  fetchLibrarySubmissionDetail: vi.fn(),
  fetchLibrarySubmissions: vi.fn(),
}));
vi.mock("./LibrarySubmissionReviewDrawer", () => ({ LibrarySubmissionReviewDrawer: () => null }));

const make = (id: string, digit: string, title: string): ConsoleLibrarySubmission => ({
  id, title, status: "pending_review", sha256: digit.repeat(64), byte_size: 100, content_type: "application/pdf",
  subject: "线性代数", material_type: "exam", year: "2024-2025", no_pii_confirmed: true,
  copyright_confirmed: true, source_note: "已核对公开来源", license_status: "authorized-redistribution",
  version: 1, proposed_filename: title + ".pdf", original_filename: title + ".pdf",
  source_type: "course-group", attribution_mode: "anonymous", attribution_role: "collector",
  public_display_name: "", submitter_user_id: "submitter", oss_object_key: "staged",
  created_at: "2026-12-01T00:00:00Z", updated_at: "2026-12-01T00:00:00Z",
});

function importJson(json: string, read = async () => json) {
  const file = new File([json], "report.json", { type: "application/json" });
  Object.defineProperty(file, "text", { value: read });
  fireEvent.change(screen.getByLabelText("本地预审报告"), { target: { files: [file] } });
}
function report(item: ConsoleLibrarySubmission, findings: Array<Record<string, unknown>> = []) {
  return JSON.stringify({ schema_version: 1, files: [{ sha256: item.sha256, byte_size: item.byte_size, pages: 3, findings }] });
}
async function selectClean(title: string) {
  const row = (await screen.findByText(title)).closest("tr")!;
  const checkbox = await within(row).findByRole("checkbox") as HTMLInputElement;
  await waitFor(() => expect(checkbox.disabled).toBe(false));
  fireEvent.click(checkbox);
  return screen.findByRole("button", { name: "批量确认（1）" });
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("Console preflight batch", () => {
  it("never dispatches a flagged file, and requires a separate confirmation for an eligible one", { timeout: 15000 }, async () => {
    const clean = make("clean", "a", "已核实的练习卷");
    const flagged = make("flagged", "b", "只有三页的卷");
    vi.mocked(fetchLibrarySubmissions).mockResolvedValue({ state: "authenticated", data: [clean, flagged] });
    vi.mocked(fetchLibrarySubmissionDetail).mockResolvedValue({ state: "authenticated", data: clean });
    vi.mocked(approveLibrarySubmission).mockResolvedValue({ state: "succeeded", data: { ...clean, status: "pr_creating", version: 2 } });
    render(<ConfigProvider theme={{ token: { motion: false } }}><LibrarySubmissionReviewTab canReview /></ConfigProvider>);
    await screen.findByText(clean.title);
    const json = JSON.stringify({ schema_version: 1, files: [clean, flagged].map(item => ({
      sha256: item.sha256, byte_size: item.byte_size, pages: 3,
      findings: item.id === flagged.id ? [{ code: "missing_pages", expected: 4 }] : [],
    })) });
    importJson(json);

    const eligibleRow = (await screen.findByText(clean.title)).closest("tr")!;
    const blockedRow = (await screen.findByText(flagged.title)).closest("tr")!;
    await waitFor(() => expect((within(blockedRow).getByRole("checkbox") as HTMLInputElement).disabled).toBe(true));
    expect(within(blockedRow).getByText(/疑似缺页/)).toBeTruthy();
    fireEvent.click(within(eligibleRow).getByRole("checkbox"));
    const button = await screen.findByRole("button", { name: "批量确认（1）" });
    expect(approveLibrarySubmission).not.toHaveBeenCalled();
    fireEvent.click(button);
    expect(approveLibrarySubmission).not.toHaveBeenCalled();
    expect(await screen.findByText(/提交到公开 GitHub PR/)).toBeTruthy();
    expect(screen.getByText(clean.sha256.slice(0, 12))).toBeTruthy();
    fireEvent.click(await screen.findByRole("button", { name: "确认进入 PR 流程" }));
    await waitFor(() => expect(approveLibrarySubmission).toHaveBeenCalledTimes(1));
    expect(approveLibrarySubmission).toHaveBeenCalledWith(clean.id, expect.objectContaining({ version: 1 }), expect.any(String));
    expect(await screen.findByText(/已进入 PR 流程 1 份.*尚未发布到 Kit/)).toBeTruthy();
  });
});

describe("Console preflight snapshots", () => {
  it("invalidates open confirmation as soon as a replacement report begins reading", { timeout: 15000 }, async () => {
    const item = make("waiting", "c", "待证据更新的试卷");
    vi.mocked(fetchLibrarySubmissions).mockResolvedValue({ state: "authenticated", data: [item] });
    render(<ConfigProvider theme={{ token: { motion: false } }}><LibrarySubmissionReviewTab canReview /></ConfigProvider>);
    await screen.findByText(item.title);
    importJson(report(item));
    fireEvent.click(await selectClean(item.title));
    await screen.findByRole("button", { name: "确认进入 PR 流程" });
    let finish!: (json: string) => void;
    const deferred = new Promise<string>(resolve => { finish = resolve; });
    const replacement = report(item, [{ code: "qr_unchecked" }]);
    importJson(replacement, () => deferred);
    await waitFor(() => expect(screen.queryByRole("button", { name: "确认进入 PR 流程" })).toBeNull());
    expect(approveLibrarySubmission).not.toHaveBeenCalled();
    finish(replacement);
    expect(await screen.findByText("二维码检测未完成")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "批量确认（1）" })).toBeNull();
  });

  it("clears selections on refresh and skips a version changed since the next selection", { timeout: 15000 }, async () => {
    const item = make("changed", "d", "版本变动的试卷");
    let currentVersion = 1;
    vi.mocked(fetchLibrarySubmissions).mockImplementation(async () => ({
      state: "authenticated", data: [{ ...item, version: currentVersion }],
    }));
    vi.mocked(fetchLibrarySubmissionDetail).mockResolvedValue({ state: "authenticated", data: { ...item, version: 3 } });
    render(<ConfigProvider theme={{ token: { motion: false } }}><LibrarySubmissionReviewTab canReview /></ConfigProvider>);
    await screen.findByText(item.title);
    importJson(report(item));
    await selectClean(item.title);
    currentVersion = 2;
    fireEvent.click(screen.getByRole("button", { name: "刷新投稿列表" }));
    await screen.findByText(item.title);
    expect(screen.queryByRole("button", { name: "批量确认（1）" })).toBeNull();
    fireEvent.click(await selectClean(item.title));
    fireEvent.click(await screen.findByRole("button", { name: "确认进入 PR 流程" }));
    expect(await screen.findByText(/已跳过 1 份/)).toBeTruthy();
    expect(approveLibrarySubmission).not.toHaveBeenCalled();
  });
});

it("keeps a known hard hold when a new report reuses the digest with a wrong size", { timeout: 15000 }, async () => {
  const item = make("held", "e", "含联系方式的试卷");
  vi.mocked(fetchLibrarySubmissions).mockResolvedValue({ state: "authenticated", data: [item] });
  render(<ConfigProvider theme={{ token: { motion: false } }}><LibrarySubmissionReviewTab canReview /></ConfigProvider>);
  await screen.findByText(item.title);
  importJson(report(item, [{ code: "contact", page: 1 }]));
  await screen.findByText("暂缓公开");
  importJson(report({ ...item, byte_size: 250 }));
  await screen.findByText(/列表只采用 SHA-256 和大小均匹配/);
  expect(screen.getByText("暂缓公开")).toBeTruthy();
  const row = screen.getByText(item.title).closest("tr")!;
  expect((within(row).getByRole("checkbox") as HTMLInputElement).disabled).toBe(true);
  expect(approveLibrarySubmission).not.toHaveBeenCalled();
});
