import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { Combobox } from "./combobox";
import { Select } from "./select";
import {
  computePopoverPosition,
  filterSelectOptions,
  findBoundaryEnabledIndex,
  findNextEnabledIndex,
  hasExactOptionMatch,
  type SelectOption,
} from "./select-utils";

const SAMPLE_OPTIONS: SelectOption[] = [
  { value: "all", label: "全部科目", badge: 12 },
  { value: "高等数学", label: "高等数学", badge: 5, keywords: ["math", "gaoshu"] },
  { value: "C++", label: "C++", badge: 3 },
  { value: "disabled-item", label: "已停用科目", disabled: true },
  { value: "数据结构", label: "数据结构", badge: 4 },
];

describe("Select & Combobox SSR markup", () => {
  it("renders a rectilinear paper-ink custom combobox trigger without a native select element", () => {
    const html = renderToStaticMarkup(
      <Select
        aria-label="排序"
        value="default"
        onValueChange={() => {}}
        options={[
          { value: "default", label: "默认" },
          { value: "latest", label: "最新发布" },
        ]}
      />
    );

    expect(html).not.toMatch(/<(?:select|datalist)\b/i);
    expect(html).toContain('role="combobox"');
    expect(html).toContain('aria-haspopup="listbox"');
    expect(html).toContain('aria-expanded="false"');
    expect(html).toContain('data-value="default"');
    expect(html).toContain("rounded-none");
    expect(html).toContain("appearance-none");
    expect(html).toContain("min-h-11");
    expect(html).toContain("min-w-11");
    expect(html).toContain("bg-paper-raised");
    expect(html).toContain("默认");
    expect(html).toMatch(/<svg[^>]*aria-hidden="true"[^>]*class="[^"]*pointer-events-none/);
  });

  it("supports underline variant and placeholder fallback", () => {
    const html = renderToStaticMarkup(
      <Select
        id="career-job-type"
        variant="underline"
        value=""
        placeholder="请选择类型"
        onValueChange={() => {}}
        options={[{ value: "daily_intern", label: "日常实习" }]}
      />
    );

    expect(html).toContain('id="career-job-type"');
    expect(html).toContain("border-b");
    expect(html).toContain("请选择类型");
  });

  it("renders Combobox in searchable button mode and allowCustomValue input mode without native select or datalist elements", () => {
    const searchableHtml = renderToStaticMarkup(
      <Combobox
        id="library-subject"
        aria-label="按科目筛选"
        value="all"
        onValueChange={() => {}}
        options={SAMPLE_OPTIONS}
      />
    );
    expect(searchableHtml).not.toMatch(/<(?:select|datalist)\b/i);
    expect(searchableHtml).toContain('id="library-subject"');
    expect(searchableHtml).toContain('role="combobox"');
    expect(searchableHtml).toContain("全部科目");

    const customHtml = renderToStaticMarkup(
      <Combobox
        id="submission-subject"
        allowCustomValue
        value="概率论"
        onValueChange={() => {}}
        options={SAMPLE_OPTIONS}
        placeholder="如：高等数学"
      />
    );
    expect(customHtml).not.toMatch(/<(?:select|datalist)\b/i);
    expect(customHtml).toContain("<input");
    expect(customHtml).toContain('id="submission-subject"');
    expect(customHtml).toContain('role="combobox"');
    expect(customHtml).toContain('aria-autocomplete="list"');
    expect(customHtml).toContain('value="概率论"');
  });
});

describe("select-utils", () => {
  it("filters options case-insensitively across label, value, and keywords", () => {
    expect(filterSelectOptions(SAMPLE_OPTIONS, "")).toHaveLength(SAMPLE_OPTIONS.length);
    expect(filterSelectOptions(SAMPLE_OPTIONS, "c++").map((o) => o.value)).toEqual(["C++"]);
    expect(filterSelectOptions(SAMPLE_OPTIONS, "GAOSHU").map((o) => o.value)).toEqual(["高等数学"]);
    expect(filterSelectOptions(SAMPLE_OPTIONS, "数据结构").map((o) => o.value)).toEqual(["数据结构"]);
    expect(filterSelectOptions(SAMPLE_OPTIONS, "不存在的课程")).toEqual([]);
  });

  it("skips disabled items and wraps around on ArrowDown / ArrowUp / Home / End", () => {
    expect(findNextEnabledIndex(SAMPLE_OPTIONS, 2, 1)).toBe(4);
    expect(findNextEnabledIndex(SAMPLE_OPTIONS, 4, 1)).toBe(0);
    expect(findNextEnabledIndex(SAMPLE_OPTIONS, 4, -1)).toBe(2);
    expect(findNextEnabledIndex(SAMPLE_OPTIONS, 0, -1)).toBe(4);
    expect(findBoundaryEnabledIndex(SAMPLE_OPTIONS, "first")).toBe(0);
    expect(findBoundaryEnabledIndex(SAMPLE_OPTIONS, "last")).toBe(4);
    expect(
      findNextEnabledIndex([{ value: "x", label: "X", disabled: true }], -1, 1)
    ).toBe(-1);
  });

  it("detects exact option matches case-insensitively", () => {
    expect(hasExactOptionMatch(SAMPLE_OPTIONS, " c++ ")).toBe(true);
    expect(hasExactOptionMatch(SAMPLE_OPTIONS, "概率论与数理统计")).toBe(false);
    expect(hasExactOptionMatch(SAMPLE_OPTIONS, "   ")).toBe(false);
  });

  it("computes collision-aware popover placement, clamping horizontally and flipping above near viewport bottom", () => {
    const below = computePopoverPosition({
      triggerRect: { top: 200, left: 260, width: 120, height: 44, bottom: 244, right: 380 },
      viewportWidth: 375,
      viewportHeight: 812,
      minWidth: 200,
    });
    expect(below.placement).toBe("bottom");
    expect(below.width).toBe(200);
    expect(below.left).toBe(167); // 375 - 8 - 200
    expect(below.top).toBe(248);

    const flippedInDialog = computePopoverPosition({
      triggerRect: { top: 700, left: 120, width: 220, height: 44, bottom: 744, right: 340 },
      viewportWidth: 1280,
      viewportHeight: 800,
      hostRect: { left: 100, top: 80 },
      preferredMaxHeight: 280,
    });
    expect(flippedInDialog.placement).toBe("top");
    expect(flippedInDialog.left).toBe(20);
    expect(flippedInDialog.maxHeight).toBe(280);
    expect(flippedInDialog.top).toBe(336); // (700 - 4 - 280) - 80

    const wideTrigger = computePopoverPosition({
      triggerRect: { top: 240, left: 100, width: 480, height: 44, bottom: 284, right: 580 },
      viewportWidth: 1280,
      viewportHeight: 800,
      maxWidth: Math.max(360, 480),
    });
    expect(wideTrigger.width).toBe(480);
    expect(wideTrigger.left).toBe(100);
  });
});
