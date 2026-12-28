import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { DisclosurePanel } from "@/components/disclosure-panel";
import { InviteCopyButton } from "@/components/invite-copy-button";
import { detectSensitiveInfo } from "@/lib/exam-scope/submission";
import {
  buildCourseDirectUrl,
  buildCourseInviteText,
  buildExamScopeInviteText,
  buildLibraryInviteText,
  buildLibrarySubmitUrl,
} from "./share-invite";

describe("share-invite copy builders", () => {
  it("builds exam scope invite copy with real counts and zero sensitive info", () => {
    const text = buildExamScopeInviteText({
      total: 6,
      verified: 2,
      pendingReview: 3,
      collecting: 1,
      scheduleTotal: 22,
      origin: "https://henukit.cn",
    });

    expect(text).toContain("已收录 6 门课程");
    expect(text).toContain("已核实 2");
    expect(text).toContain("待复核 3");
    expect(text).toContain("待补充 1");
    expect(text).toContain("22 场公共考期");
    expect(text).toContain("https://henukit.cn/exam-scope");
    expect(detectSensitiveInfo(text)).toEqual([]);
  });

  it("builds direct course invite links with ?submit=<slug> and ?course=<slug>", () => {
    expect(buildCourseDirectUrl("data-structures", "course", "https://henukit.cn/")).toBe(
      "https://henukit.cn/exam-scope?course=data-structures"
    );
    expect(buildCourseDirectUrl("python-development", "submit", "https://henukit.cn")).toBe(
      "https://henukit.cn/exam-scope?submit=python-development"
    );

    const collectingCopy = buildCourseInviteText({
      courseName: "Python 开发与应用",
      collegeName: "软件学院",
      slug: "python-development",
      status: "collecting",
      origin: "https://henukit.cn",
    });
    expect(collectingCopy).toContain("Python 开发与应用");
    expect(collectingCopy).toContain("https://henukit.cn/exam-scope?submit=python-development");
    expect(collectingCopy).toContain("补充");
    expect(detectSensitiveInfo(collectingCopy)).toEqual([]);

    const verifiedCopy = buildCourseInviteText({
      courseName: "数据结构",
      collegeName: "软件学院",
      slug: "data-structures",
      status: "verified",
      origin: "https://henukit.cn",
    });
    expect(verifiedCopy).toContain("核对");
    expect(detectSensitiveInfo(verifiedCopy)).toEqual([]);
  });

  it("builds library invite copy with graceful fallback when counts are unavailable", () => {
    expect(buildLibrarySubmitUrl("https://henukit.cn")).toBe(
      "https://henukit.cn/library?submit=1"
    );

    const withCounts = buildLibraryInviteText({
      materialCount: 636,
      subjectCount: 28,
      origin: "https://henukit.cn",
    });
    expect(withCounts).toContain("636 份");
    expect(withCounts).toContain("28 个科目");
    expect(withCounts).toContain("https://henukit.cn/library?submit=1");
    expect(detectSensitiveInfo(withCounts)).toEqual([]);

    const fallback = buildLibraryInviteText({
      materialCount: null,
      subjectCount: null,
      origin: "https://henukit.cn",
    });
    expect(fallback).not.toContain("null");
    expect(fallback).not.toContain("undefined");
    expect(fallback).toContain("https://henukit.cn/library?submit=1");
    expect(detectSensitiveInfo(fallback)).toEqual([]);
  });

  it("falls back to canonical henukit.cn origin for non-http origins", () => {
    expect(buildLibrarySubmitUrl("javascript:alert(1)")).toBe(
      "https://henukit.cn/library?submit=1"
    );
  });
});

describe("InviteCopyButton and DisclosurePanel accessibility", () => {
  it("renders accessible copy button with reduced-motion guards and 44px target", () => {
    const html = renderToStaticMarkup(
      <InviteCopyButton
        getText={() => "test"}
        idleLabel="邀请同学共建"
        ariaLabel="复制邀请文案"
      />
    );

    expect(html).toContain('aria-label="复制邀请文案"');
    expect(html).toContain('data-copy-state="idle"');
    expect(html).toContain("min-h-11");
    expect(html).toContain("min-w-11");
    expect(html).toContain("active:scale-[0.98]");
    expect(html).toContain("motion-reduce:transition-none");
    expect(html).toContain("motion-reduce:transform-none");
    expect(html).toContain('aria-live="polite"');
  });

  it("toggles aria-hidden and visibility cleanly in DisclosurePanel", () => {
    const closedHtml = renderToStaticMarkup(
      <DisclosurePanel id="p1" open={false}>
        <p>折叠内容</p>
      </DisclosurePanel>
    );
    expect(closedHtml).toContain('aria-hidden="true"');
    expect(closedHtml).toContain("grid-rows-[0fr]");
    expect(closedHtml).toContain("invisible");
    expect(closedHtml).toContain("motion-reduce:transition-none");

    const openHtml = renderToStaticMarkup(
      <DisclosurePanel id="p1" open={true}>
        <p>展开内容</p>
      </DisclosurePanel>
    );
    expect(openHtml).toContain('aria-hidden="false"');
    expect(openHtml).toContain("grid-rows-[1fr]");
    expect(openHtml).toContain("visible");
  });
});
