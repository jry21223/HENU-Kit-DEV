import { describe, expect, it } from "vitest";
import {
  canShowCoverTaskRetryAction,
  coverTaskStatusMeta,
  formatWaitDuration,
  isValidCoverTaskID,
  type CoverTaskRetryEligibility,
} from "@/lib/cover-tasks";

const baseEligibility: CoverTaskRetryEligibility = {
  allowed: true,
  reason_code: "ELIGIBLE_FOR_RETRY",
  reason: "eligible",
  current_input_valid: true,
  has_active_lease: false,
  version_compatible: true,
  safe_to_recompute: true,
};

describe("CoverTasksPanel helpers", () => {
  it("distinguishes undispatched, running, lease_expired, quarantined, outcome_unknown, completed, and skipped", () => {
    expect(coverTaskStatusMeta("undispatched").label).toContain("未发");
    expect(coverTaskStatusMeta("running").label).toContain("执行中");
    expect(coverTaskStatusMeta("lease_expired").label).toContain("租约已过期");
    expect(coverTaskStatusMeta("quarantined").label).toContain("已隔离");
    expect(coverTaskStatusMeta("outcome_unknown").label).toContain("结果未知");
    expect(coverTaskStatusMeta("completed").label).toContain("已完成");
    expect(coverTaskStatusMeta("skipped").label).toContain("已跳过");
  });

  it("formats wait durations clearly", () => {
    expect(formatWaitDuration(0)).toBe("0 秒");
    expect(formatWaitDuration(45)).toBe("45 秒");
    expect(formatWaitDuration(125)).toBe("2 分 5 秒");
    expect(formatWaitDuration(3660)).toBe("1 小时 1 分");
  });

  it("enables retry action only when both library.manage and server retry_eligibility.allowed are true", () => {
    expect(canShowCoverTaskRetryAction({ retry_eligibility: baseEligibility }, true)).toBe(true);
    expect(canShowCoverTaskRetryAction({ retry_eligibility: baseEligibility }, false)).toBe(false);
    expect(
      canShowCoverTaskRetryAction(
        { retry_eligibility: { ...baseEligibility, allowed: false, reason_code: "BAD_INPUT_UNFIXED" } },
        true,
      ),
    ).toBe(false);
    expect(
      canShowCoverTaskRetryAction(
        { retry_eligibility: { ...baseEligibility, allowed: false, reason_code: "OUTCOME_UNKNOWN" } },
        true,
      ),
    ).toBe(false);
  });

  it("validates canonical cover task UUIDs", () => {
    expect(isValidCoverTaskID("11111111-1111-4111-8111-111111111111")).toBe(true);
    expect(isValidCoverTaskID("not-a-uuid")).toBe(false);
  });
});
