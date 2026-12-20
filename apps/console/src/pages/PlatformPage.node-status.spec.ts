import { describe, expect, it } from "vitest";
import { platformNodeStatusLabel, platformProcessStatusLabel } from "./PlatformPage";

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
    ["disconnected", "失联"],
    ["unknown", "未知"],
    ["unexpected", "未知"],
  ])("maps worker process status %s to %s", (status, label) => {
    expect(platformProcessStatusLabel(status)).toBe(label);
  });
});
