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
    const file = new File([json], "report.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: async () => json });
    fireEvent.change(screen.getByLabelText("本地预审报告"), { target: { files: [file] } });

    const eligibleRow = (await screen.findByText(clean.title)).closest("tr")!;
    const blockedRow = (await screen.findByText(flagged.title)).closest("tr")!;
    await waitFor(() => expect((within(blockedRow).getByRole("checkbox") as HTMLInputElement).disabled).toBe(true));
    expect(within(blockedRow).getByText(/疑似缺页/)).toBeTruthy();
    fireEvent.click(within(eligibleRow).getByRole("checkbox"));
    const button = await screen.findByRole("button", { name: "批量确认（1）" });
    expect(approveLibrarySubmission).not.toHaveBeenCalled();
    fireEvent.click(button);
    expect(approveLibrarySubmission).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole("button", { name: "确认进入 PR 流程" }));
    await waitFor(() => expect(approveLibrarySubmission).toHaveBeenCalledTimes(1));
    expect(approveLibrarySubmission).toHaveBeenCalledWith(clean.id, expect.objectContaining({ version: 1 }), expect.any(String));
    expect(await screen.findByText(/已进入 PR 流程 1 份.*尚未发布到 Kit/)).toBeTruthy();
  });
});
