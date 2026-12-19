import { describe, expect, it } from "vitest";
import { platformNodeStatusLabel } from "./PlatformPage";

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
});
