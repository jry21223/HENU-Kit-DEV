import { describe, expect, it } from "vitest";
import {
  ASK_AI_DESKTOP_DEFAULT_SIZE,
  ASK_AI_DESKTOP_EXPANDED_SIZE,
  ASK_AI_DESKTOP_MIN_HEIGHT,
  ASK_AI_DESKTOP_MIN_WIDTH,
  ASK_AI_MOBILE_MAX_RATIO,
  ASK_AI_MOBILE_MIN_RATIO,
  ASK_AI_SIZE_STORAGE_KEY,
  ASK_AI_SIZE_STORAGE_VERSION,
  clampDesktopSize,
  computeDesktopResizeDelta,
  computeMobileResizeRatio,
  getDefaultDesktopSize,
  getDesktopBounds,
  getExpandedDesktopSize,
  getMobileBounds,
  getStoredDesktopSize,
  isDesktopSizeExpanded,
  parseAskAiSizePreference,
  readAskAiSizePreference,
  resolveMobileHeightPx,
  toggleDesktopSize,
  writeAskAiSizePreference,
} from "./ask-ai-size";

describe("ask-ai-size helpers", () => {
  it("clamps desktop dimensions strictly within min and dynamic viewport max bounds", () => {
    const viewport = { width: 1440, height: 900 };
    const bounds = getDesktopBounds(viewport);
    expect(bounds).toEqual({
      minWidth: ASK_AI_DESKTOP_MIN_WIDTH,
      maxWidth: 1392,
      minHeight: ASK_AI_DESKTOP_MIN_HEIGHT,
      maxHeight: 812,
    });

    expect(clampDesktopSize({ width: 100, height: 120 }, viewport)).toEqual({
      width: ASK_AI_DESKTOP_MIN_WIDTH,
      height: ASK_AI_DESKTOP_MIN_HEIGHT,
    });
    expect(clampDesktopSize({ width: 3000, height: 2000 }, viewport)).toEqual({
      width: 1392,
      height: 812,
    });
    expect(clampDesktopSize({ width: 640.4, height: 700.6 }, viewport)).toEqual({
      width: 640,
      height: 701,
    });
  });

  it("re-clamps cleanly when viewport shrinks below default or expanded size", () => {
    const smallViewport = { width: 820, height: 500 };
    expect(getDefaultDesktopSize(smallViewport)).toEqual({
      width: 436,
      height: 412,
    });
    expect(getExpandedDesktopSize(smallViewport)).toEqual({
      width: 760,
      height: 412,
    });
    expect(
      clampDesktopSize({ width: 900, height: 750 }, smallViewport)
    ).toEqual({
      width: 772,
      height: 412,
    });
  });

  it("handles extreme tiny viewports without inverting min/max", () => {
    const tiny = { width: 320, height: 320 };
    const bounds = getDesktopBounds(tiny);
    expect(bounds.minWidth).toBeLessThanOrEqual(bounds.maxWidth);
    expect(bounds.minHeight).toBeLessThanOrEqual(bounds.maxHeight);
    expect(clampDesktopSize({ width: 500, height: 500 }, tiny)).toEqual({
      width: bounds.maxWidth,
      height: bounds.maxHeight,
    });
  });

  it("computes bottom-right anchored desktop resize deltas accurately", () => {
    const viewport = { width: 1440, height: 900 };
    const start = { width: 436, height: 620 };

    // Drag left edge left by 180px -> widens by 180px, height unchanged
    expect(
      computeDesktopResizeDelta({
        direction: "left",
        startSize: start,
        deltaX: -180,
        deltaY: 40,
        viewport,
      })
    ).toEqual({ width: 616, height: 620 });

    // Drag top edge up by 120px -> heightens by 120px, width unchanged
    expect(
      computeDesktopResizeDelta({
        direction: "top",
        startSize: start,
        deltaX: -60,
        deltaY: -120,
        viewport,
      })
    ).toEqual({ width: 436, height: 740 });

    // Drag top-left corner up-left -> resizes both axes and clamps
    expect(
      computeDesktopResizeDelta({
        direction: "top-left",
        startSize: start,
        deltaX: -264,
        deltaY: -300,
        viewport,
      })
    ).toEqual({ width: 700, height: 812 });

    // Dragging too far right/down stops at min bounds
    expect(
      computeDesktopResizeDelta({
        direction: "top-left",
        startSize: start,
        deltaX: 500,
        deltaY: 500,
        viewport,
      })
    ).toEqual({
      width: ASK_AI_DESKTOP_MIN_WIDTH,
      height: ASK_AI_DESKTOP_MIN_HEIGHT,
    });
  });

  it("toggles cleanly between default and expanded reading sizes", () => {
    const viewport = { width: 1440, height: 900 };
    expect(isDesktopSizeExpanded(ASK_AI_DESKTOP_DEFAULT_SIZE, viewport)).toBe(false);
    const expanded = toggleDesktopSize(ASK_AI_DESKTOP_DEFAULT_SIZE, viewport);
    expect(expanded).toEqual(ASK_AI_DESKTOP_EXPANDED_SIZE);
    expect(isDesktopSizeExpanded(expanded, viewport)).toBe(true);
    expect(toggleDesktopSize(expanded, viewport)).toEqual(ASK_AI_DESKTOP_DEFAULT_SIZE);

    // User manually dragged wider/taller than expanded preset -> toggle restores default
    expect(isDesktopSizeExpanded({ width: 920, height: 790 }, viewport)).toBe(true);
    expect(toggleDesktopSize({ width: 920, height: 790 }, viewport)).toEqual(
      ASK_AI_DESKTOP_DEFAULT_SIZE
    );
  });

  it("clamps mobile drawer height within 45%-92% and safe-area top inset", () => {
    const bounds = getMobileBounds(844, 0);
    expect(bounds.minHeight).toBe(Math.round(844 * ASK_AI_MOBILE_MIN_RATIO));
    expect(bounds.maxHeight).toBe(Math.floor(844 * ASK_AI_MOBILE_MAX_RATIO));
    expect(bounds.defaultHeight).toBe(640);

    // With a large notch/safe-area inset, maxHeight respects safe area
    const notched = getMobileBounds(700, 88);
    expect(notched.maxHeight).toBeLessThanOrEqual(700 - 88 - 12);

    // Default ratio fallback
    expect(resolveMobileHeightPx(undefined, 844)).toBe(640);
    expect(resolveMobileHeightPx(0.1, 844)).toBe(bounds.minHeight);
    expect(resolveMobileHeightPx(0.99, 844)).toBe(bounds.maxHeight);

    // Drag up by 140px from 640 -> clamps to maxHeight
    const draggedUp = computeMobileResizeRatio({
      startHeightPx: 640,
      deltaY: -140,
      viewportHeight: 844,
    });
    expect(draggedUp.heightPx).toBe(bounds.maxHeight);
    expect(draggedUp.ratio).toBeLessThanOrEqual(ASK_AI_MOBILE_MAX_RATIO);

    // Drag down by 320px from 640 -> clamps to minHeight
    const draggedDown = computeMobileResizeRatio({
      startHeightPx: 640,
      deltaY: 320,
      viewportHeight: 844,
    });
    expect(draggedDown.heightPx).toBe(bounds.minHeight);
    expect(draggedDown.ratio).toBeGreaterThanOrEqual(ASK_AI_MOBILE_MIN_RATIO);
  });

  it("parses, validates, reads, and writes localStorage preferences resiliently", () => {
    expect(parseAskAiSizePreference(null)).toEqual({ version: ASK_AI_SIZE_STORAGE_VERSION });
    expect(parseAskAiSizePreference("{invalid-json")).toEqual({
      version: ASK_AI_SIZE_STORAGE_VERSION,
    });
    expect(
      parseAskAiSizePreference(JSON.stringify({ version: 99, desktop: { width: 800, height: 700 } }))
    ).toEqual({ version: ASK_AI_SIZE_STORAGE_VERSION });
    expect(
      parseAskAiSizePreference(
        JSON.stringify({
          version: 1,
          desktop: { width: "bad", height: 700 },
          mobileHeightRatio: 1.5,
        })
      )
    ).toEqual({
      version: 1,
      mobileHeightRatio: ASK_AI_MOBILE_MAX_RATIO,
    });

    const map = new Map<string, string>();
    const memoryStorage = {
      getItem: (key: string) => map.get(key) ?? null,
      setItem: (key: string, value: string) => {
        map.set(key, value);
      },
    };

    expect(
      writeAskAiSizePreference(
        { version: 1, desktop: { width: 720, height: 740 }, mobileHeightRatio: 0.88 },
        memoryStorage
      )
    ).toBe(true);
    expect(map.has(ASK_AI_SIZE_STORAGE_KEY)).toBe(true);

    const loaded = readAskAiSizePreference(memoryStorage);
    expect(loaded).toEqual({
      version: 1,
      desktop: { width: 720, height: 740 },
      mobileHeightRatio: 0.88,
    });
    // Reading back under a smaller viewport still clamps safely
    expect(getStoredDesktopSize(loaded, { width: 768, height: 600 })).toEqual({
      width: 720,
      height: 512,
    });

    // Private browsing / quota exceptions never throw
    const throwingStorage = {
      getItem: () => {
        throw new Error("SecurityError");
      },
      setItem: () => {
        throw new Error("QuotaExceededError");
      },
    };
    expect(readAskAiSizePreference(throwingStorage)).toEqual({
      version: ASK_AI_SIZE_STORAGE_VERSION,
    });
    expect(
      writeAskAiSizePreference({ version: 1, desktop: { width: 500, height: 600 } }, throwingStorage)
    ).toBe(false);
  });
});
