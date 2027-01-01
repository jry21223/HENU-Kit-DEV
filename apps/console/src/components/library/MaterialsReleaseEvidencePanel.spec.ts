import { describe, expect, it } from "vitest";
import {
  RELEASE_STAGE_ORDER,
  isValidReleaseDeliveryID,
  releaseEvidenceActionMeta,
  releaseEvidenceProjectionMeta,
  releaseEvidenceStageStatusMeta,
  releaseEvidenceStateMeta,
} from "@/lib/materials-release-evidence";

describe("materials release evidence view model", () => {
  it.each([
    ["missing_receipt", "缺回执"],
    ["single_object_only", "仅单对象成功"],
    ["in_maintenance", "维护中"],
    ["unknown_commit", "未知提交"],
    ["recovering", "恢复中"],
    ["verified", "已验证"],
    ["waiting", "等待执行"],
    ["superseded", "已被替代"],
    ["failed_before_maintenance", "维护前失败"],
  ])("distinguishes state %s as %s", (state, label) => {
    expect(releaseEvidenceStateMeta(state).label).toBe(label);
  });

  it("maps unrecognized states fail-closed to unknown never verified", () => {
    const meta = releaseEvidenceStateMeta("webhook_ok_assumed_published");
    expect(meta.label).toBe("未知状态");
    expect(meta.color).not.toBe("success");
  });

  it.each([
    ["wait", "继续等待"],
    ["inspect", "按说明核查"],
    ["recover_by_runbook", "按手册恢复"],
    ["none", "无需操作"],
    ["unexpected", "按说明核查"],
  ])("maps recommended action %s to %s", (action, label) => {
    expect(releaseEvidenceActionMeta(action).label).toBe(label);
  });

  it.each([
    ["ok", "只读投影正常"],
    ["missing", "投影缺失（不阻塞发布）"],
    ["unreadable", "投影不可读（不阻塞发布）"],
    ["stale", "投影已过期（请核对来源时间）"],
  ])("distinguishes projection status %s", (status, label) => {
    expect(releaseEvidenceProjectionMeta(status).label).toBe(label);
  });

  it("exposes all six correlated stages in order", () => {
    expect(RELEASE_STAGE_ORDER.map((s) => s.key)).toEqual([
      "accepted",
      "prepared",
      "sealed",
      "oss_commit",
      "activation",
      "download_readback",
    ]);
    expect(releaseEvidenceStageStatusMeta("unknown").label).toBe("结果未知");
  });

  it("validates delivery IDs and rejects path traversal", () => {
    expect(isValidReleaseDeliveryID("del-2026-12-20-abc")).toBe(true);
    expect(isValidReleaseDeliveryID("11111111-2222-4333-8444-555555555555")).toBe(true);
    expect(isValidReleaseDeliveryID("../etc/passwd")).toBe(false);
    expect(isValidReleaseDeliveryID("del/sub")).toBe(false);
    expect(isValidReleaseDeliveryID("")).toBe(false);
  });
});
