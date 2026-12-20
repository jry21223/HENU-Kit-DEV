import { describe, expect, it } from "vitest";
import {
  platformDesiredStateLabel,
  platformNodeStatusLabel,
  platformProcessStatusLabel,
  platformWorkerControlActions,
  platformWorkerStatusSummary,
} from "./PlatformPage";

describe("platform node status labels", () => {
  it.each([
    ["online", "节点在线"],
    ["process_disconnected", "进程失联"],
    ["no_capacity", "没有可用槽位"],
  ])("distinguishes %s", (status, label) => {
    expect(platformNodeStatusLabel(status)).toBe(label);
  });

  it("does not turn unknown input into a healthy state", () => {
    expect(platformNodeStatusLabel("stale-health-value")).toBe("状态未知");
  });

  it.each([
    ["online", "在线"],
    ["draining", "排空中"],
    ["drained", "已排空"],
    ["disconnected", "失联"],
    ["unknown", "未知"],
    ["unexpected", "未知"],
  ])("maps worker process status %s to %s", (status, label) => {
    expect(platformProcessStatusLabel(status)).toBe(label);
  });

  it.each([
    ["running", "运行"],
    ["paused", "暂停接单"],
    ["draining", "排空中"],
    ["revoked", "已撤权"],
    ["unknown", "未知"],
  ])("maps desired state %s to %s", (desired, label) => {
    expect(platformDesiredStateLabel(desired)).toBe(label);
  });

  it("restricts worker control actions by permission, desired state, and revocation", () => {
    expect(
      platformWorkerControlActions({ desired_state: "running" }, { desired_state: "running" }, false),
    ).toEqual([]);
    expect(
      platformWorkerControlActions({ desired_state: "running" }, { desired_state: "running" }, true),
    ).toEqual(["pause", "drain"]);
    expect(
      platformWorkerControlActions({ desired_state: "running" }, { desired_state: "paused" }, true),
    ).toEqual(["drain", "resume"]);
    expect(
      platformWorkerControlActions({ desired_state: "running" }, { desired_state: "draining" }, true),
    ).toEqual(["pause", "resume"]);
    expect(
      platformWorkerControlActions({ desired_state: "revoked" }, { desired_state: "paused" }, true),
    ).toEqual([]);
    expect(
      platformWorkerControlActions({ desired_state: "running" }, { desired_state: "revoked" }, true),
    ).toEqual([]);
  });

  it("shows only desired state and last confirmed time when offline, and distinguishes draining from drained", () => {
    const offlineSummary = platformWorkerStatusSummary(
      { desired_state: "running", last_heartbeat_at: "2026-12-20T00:10:00Z" },
      {
        status: "disconnected",
        desired_state: "paused",
        slots_used: 0,
        active_leases: 0,
        last_heartbeat_at: "2026-12-20T00:09:59Z",
      },
      (v) => v,
    );
    expect(offlineSummary).toContain("暂停接单");
    expect(offlineSummary).toContain("2026-12-20T00:09:59Z");
    expect(offlineSummary).not.toContain("已排空");

    const drainingSummary = platformWorkerStatusSummary(
      { desired_state: "running" },
      { status: "draining", desired_state: "draining", slots_used: 1, active_leases: 1 },
    );
    expect(drainingSummary).toContain("排空中");
    expect(drainingSummary).toContain("在途 1");
    expect(drainingSummary).not.toContain("已排空");

    const drainedSummary = platformWorkerStatusSummary(
      { desired_state: "running" },
      { status: "drained", desired_state: "draining", slots_used: 0, active_leases: 0 },
    );
    expect(drainedSummary).toContain("已排空");

    const revokedSummary = platformWorkerStatusSummary(
      { desired_state: "revoked" },
      { status: "unknown", desired_state: "revoked", slots_used: 0 },
    );
    expect(revokedSummary).toContain("已撤权");
  });
});
