import { describe, expect, it } from "vitest";
import {
  SWIPE_EDGE_GUARD_PX,
  SWIPE_FLICK_MIN_DISTANCE_PX,
  SWIPE_FLICK_VELOCITY_PX_PER_MS,
  SWIPE_MAX_DISTANCE_PX,
  SWIPE_MIN_DISTANCE_PX,
  SWIPE_RUBBER_BAND_FACTOR,
  SWIPE_RUBBER_BAND_MAX_PX,
  SWIPE_SETTLE_DURATION_MS,
  SWIPE_SETTLE_EASING,
  applyRubberBand,
  computeInstantVelocity,
  computeSwipeDistanceThreshold,
  createClickSuppressor,
  getSettleTransition,
  isEdgeGuardTouch,
  lockSwipeAxis,
  resolveSwipeOutcome,
  shouldIgnoreSwipeStart,
  type SwipeTargetNode,
} from "./swipe-gesture";

function fakeNode(
  options: {
    tagName?: string;
    contentEditable?: boolean;
    scrollWidth?: number;
    clientWidth?: number;
    overflowX?: string;
    attributes?: Record<string, string>;
    parent?: SwipeTargetNode | null;
  } = {}
): SwipeTargetNode {
  const attrs = options.attributes ?? {};
  return {
    tagName: (options.tagName ?? "DIV").toUpperCase(),
    isContentEditable: options.contentEditable ?? false,
    scrollWidth: options.scrollWidth ?? 300,
    clientWidth: options.clientWidth ?? 300,
    overflowX: options.overflowX ?? "visible",
    getAttribute: (name: string) => attrs[name] ?? null,
    parentElement: options.parent ?? null,
  };
}

describe("practice mobile swipe gesture engine", () => {
  describe("one-shot direction locking", () => {
    it("stays pending below the lock distance threshold", () => {
      expect(lockSwipeAxis("pending", 4, 1)).toBe("pending");
      expect(lockSwipeAxis("pending", -7.5, 2)).toBe("pending");
      expect(lockSwipeAxis("pending", 0, 7)).toBe("pending");
    });

    it("locks horizontal only when |dx| > |dy| * 1.2 past lock distance", () => {
      expect(lockSwipeAxis("pending", 10, 4)).toBe("horizontal");
      expect(lockSwipeAxis("pending", -12, 8)).toBe("horizontal");
      // Equal or steeper vertical movement locks vertical, never horizontal
      expect(lockSwipeAxis("pending", 10, 9)).toBe("vertical");
      expect(lockSwipeAxis("pending", 12, 10)).toBe("vertical");
      expect(lockSwipeAxis("pending", -8, 12)).toBe("vertical");
    });

    it("never switches axes once locked", () => {
      // Once locked vertical, strong later horizontal movement never hijacks scroll
      expect(lockSwipeAxis("vertical", -140, 12)).toBe("vertical");
      // Once locked horizontal, natural thumb vertical arc never cancels drag
      expect(lockSwipeAxis("horizontal", -90, 80)).toBe("horizontal");
      expect(lockSwipeAxis("cancelled", -100, 0)).toBe("cancelled");
    });

    it("guards system edge-back zones near viewport borders", () => {
      expect(isEdgeGuardTouch(SWIPE_EDGE_GUARD_PX, 390)).toBe(true);
      expect(isEdgeGuardTouch(10, 390)).toBe(true);
      expect(isEdgeGuardTouch(390 - SWIPE_EDGE_GUARD_PX, 390)).toBe(true);
      expect(isEdgeGuardTouch(385, 390)).toBe(true);
      expect(isEdgeGuardTouch(SWIPE_EDGE_GUARD_PX + 1, 390)).toBe(false);
      expect(isEdgeGuardTouch(200, 390)).toBe(false);
      expect(isEdgeGuardTouch(10, 0)).toBe(false);
    });
  });

  describe("distance threshold and flick velocity decision", () => {
    it("computes 25% container width threshold clamped to 72-88px", () => {
      expect(computeSwipeDistanceThreshold(240)).toBe(SWIPE_MIN_DISTANCE_PX);
      expect(computeSwipeDistanceThreshold(320)).toBe(80);
      expect(computeSwipeDistanceThreshold(350)).toBe(87.5);
      expect(computeSwipeDistanceThreshold(480)).toBe(SWIPE_MAX_DISTANCE_PX);
      expect(computeSwipeDistanceThreshold(0)).toBe(SWIPE_MAX_DISTANCE_PX);
    });

    it("computes instantaneous horizontal velocity from recent drag samples and drops stale pauses", () => {
      expect(
        computeInstantVelocity(
          [
            { x: 300, t: 0 },
            { x: 260, t: 50 },
            { x: 220, t: 100 },
          ],
          100
        )
      ).toBeCloseTo(-0.8, 3);

      // Pause longer than 120ms before releasing zeroes out flick velocity
      expect(
        computeInstantVelocity(
          [
            { x: 300, t: 0 },
            { x: 220, t: 50 },
          ],
          260
        )
      ).toBe(0);

      // Only recent samples within 100ms window govern flick direction
      expect(
        computeInstantVelocity(
          [
            { x: 300, t: 0 },
            { x: 200, t: 100 },
            { x: 240, t: 150 },
          ],
          160
        )
      ).toBeGreaterThan(0.5);
    });

    it("navigates on slow drag past distance threshold and snaps back below threshold", () => {
      expect(
        resolveSwipeOutcome({ dx: -90, velocityX: -0.1, containerWidth: 350, index: 1, count: 3 })
      ).toEqual({ targetIndex: 2, navigated: true, direction: 1 });

      expect(
        resolveSwipeOutcome({ dx: 90, velocityX: 0.1, containerWidth: 350, index: 1, count: 3 })
      ).toEqual({ targetIndex: 0, navigated: true, direction: -1 });

      expect(
        resolveSwipeOutcome({ dx: -60, velocityX: -0.1, containerWidth: 350, index: 1, count: 3 })
      ).toEqual({ targetIndex: 1, navigated: false, direction: 0 });
    });

    it("navigates on fast flick >= 0.35 px/ms with >= 24px displacement and rejects shorter or reversed flicks", () => {
      expect(
        resolveSwipeOutcome({
          dx: -SWIPE_FLICK_MIN_DISTANCE_PX,
          velocityX: -SWIPE_FLICK_VELOCITY_PX_PER_MS,
          containerWidth: 350,
          index: 0,
          count: 3,
        })
      ).toEqual({ targetIndex: 1, navigated: true, direction: 1 });

      expect(
        resolveSwipeOutcome({
          dx: 32,
          velocityX: 0.55,
          containerWidth: 350,
          index: 2,
          count: 3,
        })
      ).toEqual({ targetIndex: 1, navigated: true, direction: -1 });

      // Too short even if fast
      expect(
        resolveSwipeOutcome({
          dx: -(SWIPE_FLICK_MIN_DISTANCE_PX - 1),
          velocityX: -0.9,
          containerWidth: 350,
          index: 0,
          count: 3,
        })
      ).toEqual({ targetIndex: 0, navigated: false, direction: 0 });

      // Reversed flick velocity cancels navigation even at moderate displacement
      expect(
        resolveSwipeOutcome({
          dx: -50,
          velocityX: 0.45,
          containerWidth: 350,
          index: 1,
          count: 3,
        })
      ).toEqual({ targetIndex: 1, navigated: false, direction: 0 });
    });
  });

  describe("first and last question rubber-band resistance", () => {
    it("applies 0.25 resistance capped at max travel at boundaries and stays 1:1 when neighbor exists", () => {
      expect(applyRubberBand(80, { canPrev: false, canNext: true, containerWidth: 350 })).toBe(
        80 * SWIPE_RUBBER_BAND_FACTOR
      );
      expect(applyRubberBand(400, { canPrev: false, canNext: true, containerWidth: 350 })).toBe(
        SWIPE_RUBBER_BAND_MAX_PX
      );
      expect(applyRubberBand(-80, { canPrev: true, canNext: false, containerWidth: 350 })).toBe(
        -80 * SWIPE_RUBBER_BAND_FACTOR
      );
      expect(applyRubberBand(-400, { canPrev: true, canNext: false, containerWidth: 350 })).toBe(
        -SWIPE_RUBBER_BAND_MAX_PX
      );

      // Valid direction tracks 1:1 up to container width
      expect(applyRubberBand(-120, { canPrev: false, canNext: true, containerWidth: 350 })).toBe(-120);
      expect(applyRubberBand(120, { canPrev: true, canNext: false, containerWidth: 350 })).toBe(120);
      expect(applyRubberBand(-500, { canPrev: false, canNext: true, containerWidth: 350 })).toBe(-350);
    });

    it("never navigates past the first or last question", () => {
      expect(
        resolveSwipeOutcome({ dx: 180, velocityX: 1.2, containerWidth: 350, index: 0, count: 3 })
      ).toEqual({ targetIndex: 0, navigated: false, direction: 0 });

      expect(
        resolveSwipeOutcome({ dx: -180, velocityX: -1.2, containerWidth: 350, index: 2, count: 3 })
      ).toEqual({ targetIndex: 2, navigated: false, direction: 0 });
    });
  });

  describe("internal horizontal scroller and editable control exemption", () => {
    it("exempts editable inputs, textareas, selects, and contenteditable nodes", () => {
      const boundary = fakeNode({ tagName: "DIV" });
      for (const tagName of ["INPUT", "TEXTAREA", "SELECT"]) {
        expect(shouldIgnoreSwipeStart(fakeNode({ tagName, parent: boundary }), boundary)).toBe(true);
      }
      const editableChild = fakeNode({
        tagName: "SPAN",
        parent: fakeNode({ tagName: "DIV", contentEditable: true, parent: boundary }),
      });
      expect(shouldIgnoreSwipeStart(editableChild, boundary)).toBe(true);
    });

    it("exempts genuinely overflowing KaTeX display formulas, wide tables, and code blocks", () => {
      const boundary = fakeNode({ tagName: "DIV" });

      const wideFormula = fakeNode({
        tagName: "SPAN",
        scrollWidth: 680,
        clientWidth: 310,
        overflowX: "auto",
        attributes: { class: "question-display", "data-no-question-swipe": "true" },
        parent: boundary,
      });
      const katexChild = fakeNode({ tagName: "SPAN", parent: wideFormula });
      expect(shouldIgnoreSwipeStart(katexChild, boundary)).toBe(true);

      const wideCode = fakeNode({
        tagName: "PRE",
        scrollWidth: 520,
        clientWidth: 310,
        overflowX: "auto",
        attributes: { "data-no-question-swipe": "true" },
        parent: boundary,
      });
      expect(shouldIgnoreSwipeStart(fakeNode({ tagName: "CODE", parent: wideCode }), boundary)).toBe(true);

      const wideTableWrap = fakeNode({
        tagName: "DIV",
        scrollWidth: 500,
        clientWidth: 310,
        overflowX: "auto",
        parent: boundary,
      });
      expect(shouldIgnoreSwipeStart(fakeNode({ tagName: "TD", parent: wideTableWrap }), boundary)).toBe(true);
    });

    it("allows swiping on non-overflowing formulas/code and on option buttons", () => {
      const boundary = fakeNode({ tagName: "DIV" });

      const shortFormula = fakeNode({
        tagName: "SPAN",
        scrollWidth: 310,
        clientWidth: 310,
        overflowX: "auto",
        attributes: { "data-no-question-swipe": "true" },
        parent: boundary,
      });
      expect(shouldIgnoreSwipeStart(fakeNode({ tagName: "SPAN", parent: shortFormula }), boundary)).toBe(false);

      const optionButton = fakeNode({
        tagName: "BUTTON",
        scrollWidth: 310,
        clientWidth: 310,
        overflowX: "visible",
        parent: boundary,
      });
      expect(shouldIgnoreSwipeStart(fakeNode({ tagName: "SPAN", parent: optionButton }), boundary)).toBe(false);
    });
  });

  describe("post-drag click suppression", () => {
    it("suppresses the trailing click after horizontal drag and clears on next pointer start or expiry", () => {
      const suppressor = createClickSuppressor();
      expect(suppressor.consume(1000)).toBe(false);

      // Trailing click right after horizontal drag is suppressed once
      suppressor.arm(1000);
      expect(suppressor.consume(1030)).toBe(true);
      expect(suppressor.consume(1040)).toBe(false);

      // Fresh pointer/touch start immediately clears suppression so fast next tap works
      suppressor.arm(2000);
      suppressor.clear();
      expect(suppressor.consume(2020)).toBe(false);

      // Expired window does not block later clicks
      suppressor.arm(3000);
      expect(suppressor.consume(3500)).toBe(false);
    });
  });

  describe("prefers-reduced-motion behavior", () => {
    it("disables slide transitions under reduced motion and uses cubic-bezier easing normally", () => {
      expect(getSettleTransition(true)).toEqual({
        durationMs: 0,
        transition: "none",
      });

      expect(getSettleTransition(false)).toEqual({
        durationMs: SWIPE_SETTLE_DURATION_MS,
        transition: `transform ${SWIPE_SETTLE_DURATION_MS}ms ${SWIPE_SETTLE_EASING}`,
      });
    });
  });
});
