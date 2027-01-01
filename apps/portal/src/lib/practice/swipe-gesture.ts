export type SwipeAxis = "pending" | "horizontal" | "vertical" | "cancelled";

export type SwipeSample = {
  x: number;
  t: number;
};

export type SwipeOutcome = {
  targetIndex: number;
  navigated: boolean;
  direction: -1 | 0 | 1;
};

export type SwipeTargetNode = {
  tagName: string;
  isContentEditable: boolean;
  scrollWidth: number;
  clientWidth: number;
  overflowX: string;
  getAttribute(name: string): string | null;
  parentElement: SwipeTargetNode | null;
};

export const SWIPE_LOCK_DISTANCE_PX = 8;
export const SWIPE_AXIS_RATIO = 1.2;
export const SWIPE_DISTANCE_RATIO = 0.25;
export const SWIPE_MIN_DISTANCE_PX = 72;
export const SWIPE_MAX_DISTANCE_PX = 88;
export const SWIPE_FLICK_VELOCITY_PX_PER_MS = 0.35;
export const SWIPE_FLICK_MIN_DISTANCE_PX = 24;
export const SWIPE_RUBBER_BAND_FACTOR = 0.25;
export const SWIPE_RUBBER_BAND_MAX_PX = 56;
export const SWIPE_EDGE_GUARD_PX = 20;
export const SWIPE_SETTLE_DURATION_MS = 220;
export const SWIPE_SETTLE_EASING = "cubic-bezier(0.22, 1, 0.36, 1)";
export const SWIPE_MOBILE_MAX_WIDTH_PX = 1023;
export const SWIPE_CARD_GAP_PX = 16;

const VELOCITY_WINDOW_MS = 100;
const VELOCITY_STALE_MS = 120;
const CLICK_SUPPRESS_WINDOW_MS = 400;
const HORIZONTAL_OVERFLOW_EPSILON_PX = 1;
const EDITABLE_TAGS = new Set(["INPUT", "TEXTAREA", "SELECT"]);

/**
 * One-shot axis lock: waits until movement crosses SWIPE_LOCK_DISTANCE_PX,
 * then permanently locks to "horizontal" only when |dx| > |dy| * 1.2.
 * Once locked, the gesture never switches axes mid-touch.
 */
export function lockSwipeAxis(current: SwipeAxis, dx: number, dy: number): SwipeAxis {
  if (current !== "pending") return current;
  const absX = Math.abs(dx);
  const absY = Math.abs(dy);
  if (Math.max(absX, absY) < SWIPE_LOCK_DISTANCE_PX) return "pending";
  return absX > absY * SWIPE_AXIS_RATIO ? "horizontal" : "vertical";
}

/**
 * Protects browser/OS horizontal edge-back gestures near the viewport edges.
 */
export function isEdgeGuardTouch(clientX: number, viewportWidth: number): boolean {
  if (!Number.isFinite(viewportWidth) || viewportWidth <= SWIPE_EDGE_GUARD_PX * 2) return false;
  return clientX <= SWIPE_EDGE_GUARD_PX || clientX >= viewportWidth - SWIPE_EDGE_GUARD_PX;
}

/**
 * Distance threshold: 25% of container width, bounded to [72px, 88px].
 */
export function computeSwipeDistanceThreshold(containerWidth: number): number {
  if (!Number.isFinite(containerWidth) || containerWidth <= 0) return SWIPE_MAX_DISTANCE_PX;
  const raw = containerWidth * SWIPE_DISTANCE_RATIO;
  return Math.max(SWIPE_MIN_DISTANCE_PX, Math.min(SWIPE_MAX_DISTANCE_PX, raw));
}

/**
 * Instantaneous horizontal velocity (px/ms) over the trailing ~100ms of drag.
 * Returns 0 if the finger paused longer than 120ms before release.
 */
export function computeInstantVelocity(samples: readonly SwipeSample[], endTime: number): number {
  if (samples.length < 2) return 0;
  const latest = samples[samples.length - 1];
  if (endTime - latest.t > VELOCITY_STALE_MS) return 0;
  let reference = samples[samples.length - 2];
  for (let i = samples.length - 2; i >= 0; i -= 1) {
    if (latest.t - samples[i].t <= VELOCITY_WINDOW_MS) {
      reference = samples[i];
    } else {
      break;
    }
  }
  const dt = latest.t - reference.t;
  if (dt <= 0) return 0;
  return (latest.x - reference.x) / dt;
}

/**
 * Maps raw finger displacement to on-screen card translation:
 * 1:1 within valid neighbor range, or damped rubber-band resistance at first/last edges.
 */
export function applyRubberBand(
  dx: number,
  options: { canPrev: boolean; canNext: boolean; containerWidth: number }
): number {
  if (dx === 0) return 0;
  const pullingPastStart = dx > 0 && !options.canPrev;
  const pullingPastEnd = dx < 0 && !options.canNext;
  if (pullingPastStart || pullingPastEnd) {
    const damped = Math.min(SWIPE_RUBBER_BAND_MAX_PX, Math.abs(dx) * SWIPE_RUBBER_BAND_FACTOR);
    return Math.sign(dx) * damped;
  }
  const limit = Number.isFinite(options.containerWidth) && options.containerWidth > 0 ? options.containerWidth : Infinity;
  return Math.sign(dx) * Math.min(limit, Math.abs(dx));
}

/**
 * Decides whether a released horizontal drag switches questions or snaps back.
 * Triggers when either:
 * 1) |dx| >= computeSwipeDistanceThreshold(containerWidth), OR
 * 2) |dx| >= 24px AND instantaneous velocity >= 0.35 px/ms in the same direction.
 */
export function resolveSwipeOutcome(input: {
  dx: number;
  velocityX: number;
  containerWidth: number;
  index: number;
  count: number;
}): SwipeOutcome {
  const { dx, velocityX, containerWidth, index, count } = input;
  if (count <= 1 || dx === 0) return { targetIndex: index, navigated: false, direction: 0 };

  const direction: -1 | 1 = dx < 0 ? 1 : -1;
  const targetIndex = index + direction;
  if (targetIndex < 0 || targetIndex >= count) {
    return { targetIndex: index, navigated: false, direction: 0 };
  }

  const absX = Math.abs(dx);
  const distanceThreshold = computeSwipeDistanceThreshold(containerWidth);
  const sameDirectionVelocity = dx < 0 ? -velocityX : velocityX;
  const opposingFlick = sameDirectionVelocity <= -SWIPE_FLICK_VELOCITY_PX_PER_MS;
  if (opposingFlick && absX < distanceThreshold) {
    return { targetIndex: index, navigated: false, direction: 0 };
  }

  const passedDistance = absX >= distanceThreshold;
  const passedFlick =
    absX >= SWIPE_FLICK_MIN_DISTANCE_PX && sameDirectionVelocity >= SWIPE_FLICK_VELOCITY_PX_PER_MS;

  if (passedDistance || passedFlick) {
    return { targetIndex, navigated: true, direction };
  }
  return { targetIndex: index, navigated: false, direction: 0 };
}

function isScrollableOverflow(overflowX: string): boolean {
  return overflowX === "auto" || overflowX === "scroll";
}

/**
 * Determines whether a touch starting on `start` should be yielded to native editing
 * or native horizontal scrolling (wide KaTeX display formulas, wide Markdown tables,
 * overflowing code blocks, and form inputs).
 */
export function shouldIgnoreSwipeStart(
  start: SwipeTargetNode | null,
  boundary: SwipeTargetNode | null
): boolean {
  let node: SwipeTargetNode | null = start;
  while (node && node !== boundary) {
    const tag = node.tagName.toUpperCase();
    if (EDITABLE_TAGS.has(tag) || node.isContentEditable) return true;
    const editableAttr = node.getAttribute("contenteditable");
    if (editableAttr === "" || editableAttr === "true") return true;
    if (node.getAttribute("data-swipe-ignore") === "true") return true;

    const hasHorizontalOverflow = node.scrollWidth > node.clientWidth + HORIZONTAL_OVERFLOW_EPSILON_PX;
    if (hasHorizontalOverflow && isScrollableOverflow(node.overflowX)) {
      return true;
    }
    node = node.parentElement;
  }
  return false;
}

/**
 * Browser DOM adapter for `shouldIgnoreSwipeStart`.
 */
export function shouldIgnoreDomSwipeStart(
  target: EventTarget | null,
  boundary: Element | null
): boolean {
  if (!(target instanceof Element)) return false;
  let current: Element | null = target;
  while (current && current !== boundary) {
    const tag = current.tagName.toUpperCase();
    if (EDITABLE_TAGS.has(tag)) return true;
    if (current instanceof HTMLElement && current.isContentEditable) return true;
    const editableAttr = current.getAttribute("contenteditable");
    if (editableAttr === "" || editableAttr === "true") return true;
    if (current.getAttribute("data-swipe-ignore") === "true") return true;

    if (current.scrollWidth > current.clientWidth + HORIZONTAL_OVERFLOW_EPSILON_PX) {
      const overflowX = window.getComputedStyle(current).overflowX;
      if (isScrollableOverflow(overflowX)) return true;
    }
    current = current.parentElement;
  }
  return false;
}

/**
 * Suppresses the trailing click emitted right after a horizontal drag completes,
 * while immediately disarming on the next pointer/touch start or expiry window.
 */
export function createClickSuppressor() {
  let until = 0;
  return {
    arm(now: number) {
      until = now + CLICK_SUPPRESS_WINDOW_MS;
    },
    clear() {
      until = 0;
    },
    consume(now: number): boolean {
      if (until > 0 && now <= until) {
        until = 0;
        return true;
      }
      until = 0;
      return false;
    },
  };
}

export function getSettleTransition(reducedMotion: boolean): {
  durationMs: number;
  transition: string;
} {
  if (reducedMotion) {
    return { durationMs: 0, transition: "none" };
  }
  return {
    durationMs: SWIPE_SETTLE_DURATION_MS,
    transition: `transform ${SWIPE_SETTLE_DURATION_MS}ms ${SWIPE_SETTLE_EASING}`,
  };
}
