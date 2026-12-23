"use client";

import { useEffect, useLayoutEffect, useRef, useSyncExternalStore, type ReactNode } from "react";
import {
  SWIPE_CARD_GAP_PX,
  SWIPE_MOBILE_MAX_WIDTH_PX,
  SWIPE_SETTLE_DURATION_MS,
  applyRubberBand,
  computeInstantVelocity,
  createClickSuppressor,
  getSettleTransition,
  isEdgeGuardTouch,
  lockSwipeAxis,
  resolveSwipeOutcome,
  shouldIgnoreDomSwipeStart,
  type SwipeAxis,
  type SwipeSample,
} from "@/lib/practice/swipe-gesture";
import "./question-pager.css";

const REDUCED_MOTION_QUERY = "(prefers-reduced-motion: reduce)";

function subscribeMotion(notify: () => void) {
  const query = window.matchMedia(REDUCED_MOTION_QUERY);
  query.addEventListener("change", notify);
  return () => query.removeEventListener("change", notify);
}
const getMotion = () => window.matchMedia(REDUCED_MOTION_QUERY).matches;
const getServerMotion = () => false;

type ActiveGesture = {
  source: "touch" | "pointer";
  pointerId: number;
  startX: number;
  startY: number;
  lastDx: number;
  axis: SwipeAxis;
  containerWidth: number;
  samples: SwipeSample[];
};

const MAX_SAMPLES = 8;

export default function QuestionPager({
  count,
  index,
  disabled,
  onChange,
  renderQuestion,
}: {
  count: number;
  index: number;
  disabled: boolean;
  onChange: (index: number) => void;
  renderQuestion: (index: number, active: boolean) => ReactNode;
}) {
  const viewportRef = useRef<HTMLDivElement>(null);
  const trackRef = useRef<HTMLDivElement>(null);
  const gestureRef = useRef<ActiveGesture | null>(null);
  const multiTouchRef = useRef(false);
  const touchActiveRef = useRef(false);
  const activePointerIdsRef = useRef<Set<number>>(new Set());
  const clickSuppressorRef = useRef(createClickSuppressor());

  const settleTimerRef = useRef<number | null>(null);
  const pendingTargetRef = useRef<number | null>(null);
  const settlingSnapRef = useRef(false);
  const swipeCommittedIndexRef = useRef<number | null>(null);
  const prevIndexRef = useRef(index);

  const indexRef = useRef(index);
  const countRef = useRef(count);
  const disabledRef = useRef(disabled);
  const onChangeRef = useRef(onChange);

  const reducedMotion = useSyncExternalStore(subscribeMotion, getMotion, getServerMotion);
  const reducedMotionRef = useRef(reducedMotion);

  useLayoutEffect(() => {
    indexRef.current = index;
    countRef.current = count;
    disabledRef.current = disabled;
    onChangeRef.current = onChange;
    reducedMotionRef.current = reducedMotion;
  }, [index, count, disabled, onChange, reducedMotion]);

  // Synchronize track position cleanly on question change with zero remount flicker,
  // and smoothly reset vertical scroll if the user had scrolled down past the card top.
  useLayoutEffect(() => {
    const track = trackRef.current;
    const viewport = viewportRef.current;
    const prevIndex = prevIndexRef.current;
    prevIndexRef.current = index;

    if (!track) return;

    // Any external or committed index change invalidates in-flight swipe timers/gestures.
    if (settleTimerRef.current !== null) {
      window.clearTimeout(settleTimerRef.current);
      settleTimerRef.current = null;
    }
    pendingTargetRef.current = null;
    settlingSnapRef.current = false;
    gestureRef.current = null;

    const fromSwipe = swipeCommittedIndexRef.current === index;
    swipeCommittedIndexRef.current = null;
    if (prevIndex !== index) {
      clickSuppressorRef.current.clear();
    }

    if (fromSwipe || prevIndex === index) {
      track.style.transition = "none";
      track.style.transform = "translate3d(0, 0, 0)";
      if (viewport) viewport.dataset.swipeState = "idle";
    } else {
      const reduced = window.matchMedia(REDUCED_MOTION_QUERY).matches;
      const step = index - prevIndex;
      if (!reduced && Math.abs(step) === 1) {
        const enterOffset = step > 0 ? 20 : -20;
        track.style.transition = "none";
        track.style.transform = `translate3d(${enterOffset}px, 0, 0)`;
        void track.offsetWidth;
        const { transition } = getSettleTransition(false);
        track.style.transition = transition;
        track.style.transform = "translate3d(0, 0, 0)";
      } else {
        track.style.transition = "none";
        track.style.transform = "translate3d(0, 0, 0)";
      }
      if (viewport) viewport.dataset.swipeState = "idle";
    }

    if (prevIndex !== index && viewport) {
      const headerHeight = document.querySelector("header")?.getBoundingClientRect().height ?? 0;
      const top = viewport.getBoundingClientRect().top;
      const safeTop = headerHeight + 16;
      if (top < safeTop) {
        const targetY = Math.max(0, window.scrollY + top - safeTop);
        const reduced = window.matchMedia(REDUCED_MOTION_QUERY).matches;
        window.scrollTo({ top: targetY, behavior: reduced ? "auto" : "smooth" });
      }
    }
  }, [index]);

  useEffect(() => {
    const viewport = viewportRef.current;
    const track = trackRef.current;
    if (!viewport || !track) return;

    const clearSettleTimer = () => {
      if (settleTimerRef.current !== null) {
        window.clearTimeout(settleTimerRef.current);
        settleTimerRef.current = null;
      }
    };

    const resetTrackImmediate = () => {
      clearSettleTimer();
      pendingTargetRef.current = null;
      settlingSnapRef.current = false;
      track.style.transition = "none";
      track.style.transform = "translate3d(0, 0, 0)";
      viewport.dataset.swipeState = "idle";
    };

    const finalizePendingNavigation = () => {
      clearSettleTimer();
      const target = pendingTargetRef.current;
      pendingTargetRef.current = null;
      settlingSnapRef.current = false;
      if (target !== null && target !== indexRef.current) {
        swipeCommittedIndexRef.current = target;
        onChangeRef.current(target);
      } else {
        track.style.transition = "none";
        track.style.transform = "translate3d(0, 0, 0)";
        viewport.dataset.swipeState = "idle";
      }
    };

    const isSwipeEnabled = () => {
      if (disabledRef.current || countRef.current <= 1) return false;
      return window.innerWidth <= SWIPE_MOBILE_MAX_WIDTH_PX;
    };

    const beginGesture = (
      source: "touch" | "pointer",
      pointerId: number,
      clientX: number,
      clientY: number,
      target: EventTarget | null,
      now: number
    ) => {
      // A fresh tap/touch immediately disarms any prior post-drag click suppression.
      clickSuppressorRef.current.clear();

      if (pendingTargetRef.current !== null) {
        finalizePendingNavigation();
      }
      if (!isSwipeEnabled() || multiTouchRef.current) return;
      if (isEdgeGuardTouch(clientX, window.innerWidth)) return;
      if (shouldIgnoreDomSwipeStart(target, viewport)) return;

      const containerWidth = viewport.getBoundingClientRect().width;
      gestureRef.current = {
        source,
        pointerId,
        startX: clientX,
        startY: clientY,
        lastDx: 0,
        axis: "pending",
        containerWidth,
        samples: [{ x: clientX, t: now }],
      };
    };

    const moveGesture = (
      source: "touch" | "pointer",
      pointerId: number,
      clientX: number,
      clientY: number,
      now: number,
      preventDefault: () => void
    ) => {
      const gesture = gestureRef.current;
      if (!gesture || gesture.source !== source || gesture.pointerId !== pointerId) return;
      if (gesture.axis === "vertical" || gesture.axis === "cancelled") return;

      const dx = clientX - gesture.startX;
      const dy = clientY - gesture.startY;
      const nextAxis = lockSwipeAxis(gesture.axis, dx, dy);
      gesture.axis = nextAxis;

      if (nextAxis === "pending") return;
      if (nextAxis === "vertical") {
        viewport.dataset.swipeState = "vertical";
        return;
      }

      // Locked horizontal: prevent native diagonal drift and track finger 1:1 on GPU.
      preventDefault();
      gesture.lastDx = dx;
      gesture.samples.push({ x: clientX, t: now });
      if (gesture.samples.length > MAX_SAMPLES) gesture.samples.shift();

      const applied = applyRubberBand(dx, {
        canPrev: indexRef.current > 0,
        canNext: indexRef.current < countRef.current - 1,
        containerWidth: gesture.containerWidth,
      });

      track.style.transition = "none";
      track.style.transform = `translate3d(${applied}px, 0, 0)`;
      viewport.dataset.swipeState = "dragging";
    };

    const endGesture = (
      source: "touch" | "pointer",
      pointerId: number,
      now: number,
      cancelled: boolean
    ) => {
      const gesture = gestureRef.current;
      if (!gesture || gesture.source !== source || gesture.pointerId !== pointerId) return;
      gestureRef.current = null;

      if (gesture.axis !== "horizontal") {
        viewport.dataset.swipeState = "idle";
        return;
      }

      // Prevent trailing click from accidentally selecting options or clicking submit.
      clickSuppressorRef.current.arm(now);

      const reduced = reducedMotionRef.current || window.matchMedia(REDUCED_MOTION_QUERY).matches;
      const velocityX = cancelled ? 0 : computeInstantVelocity(gesture.samples, now);
      const outcome = cancelled
        ? { targetIndex: indexRef.current, navigated: false, direction: 0 as const }
        : resolveSwipeOutcome({
            dx: gesture.lastDx,
            velocityX,
            containerWidth: gesture.containerWidth,
            index: indexRef.current,
            count: countRef.current,
          });

      if (reduced) {
        if (outcome.navigated) {
          swipeCommittedIndexRef.current = outcome.targetIndex;
          track.style.transition = "none";
          track.style.transform = "translate3d(0, 0, 0)";
          viewport.dataset.swipeState = "idle";
          onChangeRef.current(outcome.targetIndex);
        } else {
          resetTrackImmediate();
        }
        return;
      }

      const { durationMs, transition } = getSettleTransition(false);
      const stride = (gesture.containerWidth || viewport.getBoundingClientRect().width) + SWIPE_CARD_GAP_PX;
      const targetOffset = outcome.navigated ? -outcome.direction * stride : 0;

      // Flush the dragged transform so the settle transition always starts from
      // the live drag offset even when synthetic events fire in a single tick.
      void track.offsetWidth;

      pendingTargetRef.current = outcome.navigated ? outcome.targetIndex : null;
      settlingSnapRef.current = !outcome.navigated;
      viewport.dataset.swipeState = outcome.navigated ? "settling-change" : "settling-snap";
      track.style.transition = transition;
      track.style.transform = `translate3d(${targetOffset}px, 0, 0)`;

      clearSettleTimer();
      settleTimerRef.current = window.setTimeout(finalizePendingNavigation, durationMs + 50);
    };

    const onTransitionEnd = (event: TransitionEvent) => {
      if (event.target !== track || event.propertyName !== "transform") return;
      if (pendingTargetRef.current === null && !settlingSnapRef.current) return;
      finalizePendingNavigation();
    };

    const onClickCapture = (event: MouseEvent) => {
      if (clickSuppressorRef.current.consume(performance.now())) {
        event.preventDefault();
        event.stopPropagation();
      }
    };

    // Document-level capture listeners detect a second simultaneous finger anywhere
    // on screen (including outside the card) and cancel swipe cleanly for native zoom.
    const onDocumentTouchStart = (event: TouchEvent) => {
      touchActiveRef.current = event.touches.length > 0;
      if (event.touches.length >= 2) {
        multiTouchRef.current = true;
        if (gestureRef.current) {
          gestureRef.current.axis = "cancelled";
          gestureRef.current = null;
          resetTrackImmediate();
        }
      }
    };

    const onDocumentTouchMove = (event: TouchEvent) => {
      if (event.touches.length >= 2 && (gestureRef.current || pendingTargetRef.current !== null)) {
        multiTouchRef.current = true;
        gestureRef.current = null;
        resetTrackImmediate();
      }
    };

    const onDocumentTouchEnd = (event: TouchEvent) => {
      touchActiveRef.current = event.touches.length > 0;
      if (event.touches.length === 0) {
        multiTouchRef.current = false;
        activePointerIdsRef.current.clear();
      }
    };

    const onTouchStart = (event: TouchEvent) => {
      touchActiveRef.current = event.touches.length > 0;
      if (event.touches.length !== 1 || multiTouchRef.current) return;
      const touch = event.touches[0];
      // Upgrade any same-frame pointerdown fallback to the native TouchEvent path
      // so non-passive touchmove can prevent diagonal scroll drift.
      if (gestureRef.current?.source === "pointer") {
        gestureRef.current = null;
        activePointerIdsRef.current.clear();
      }
      beginGesture("touch", touch.identifier, touch.clientX, touch.clientY, event.target, performance.now());
    };

    const onTouchMove = (event: TouchEvent) => {
      if (multiTouchRef.current || event.touches.length !== 1) return;
      const gesture = gestureRef.current;
      if (!gesture || gesture.source !== "touch") return;
      const touch = Array.from(event.touches).find((item) => item.identifier === gesture.pointerId);
      if (!touch) return;
      moveGesture("touch", touch.identifier, touch.clientX, touch.clientY, performance.now(), () => {
        if (event.cancelable) event.preventDefault();
      });
    };

    const onTouchEnd = (event: TouchEvent) => {
      const gesture = gestureRef.current;
      if (!gesture || gesture.source !== "touch") return;
      const ended = Array.from(event.changedTouches).find((item) => item.identifier === gesture.pointerId);
      if (!ended) return;
      endGesture("touch", ended.identifier, performance.now(), false);
    };

    const onTouchCancel = (event: TouchEvent) => {
      const gesture = gestureRef.current;
      if (!gesture || gesture.source !== "touch") return;
      const cancelled = Array.from(event.changedTouches).find((item) => item.identifier === gesture.pointerId);
      if (!cancelled) return;
      endGesture("touch", cancelled.identifier, performance.now(), true);
    };

    // PointerEvent fallback supports synthetic touch PointerEvents (e.g. Playwright tests)
    // while ignoring mouse pointers and avoiding double-handling real TouchEvents.
    const onPointerDown = (event: PointerEvent) => {
      // Any fresh pointer interaction (mouse, pen, or touch) disarms prior drag click suppression.
      clickSuppressorRef.current.clear();
      if (event.pointerType !== "touch") return;
      if (touchActiveRef.current) return;
      activePointerIdsRef.current.add(event.pointerId);
      if (activePointerIdsRef.current.size >= 2) {
        multiTouchRef.current = true;
        gestureRef.current = null;
        resetTrackImmediate();
        return;
      }
      if (!event.isPrimary) return;
      beginGesture("pointer", event.pointerId, event.clientX, event.clientY, event.target, performance.now());
    };

    const onPointerMove = (event: PointerEvent) => {
      if (event.pointerType !== "touch") return;
      const gesture = gestureRef.current;
      if (!gesture || gesture.source !== "pointer" || gesture.pointerId !== event.pointerId) return;
      moveGesture("pointer", event.pointerId, event.clientX, event.clientY, performance.now(), () => {});
    };

    const onPointerUp = (event: PointerEvent) => {
      if (event.pointerType !== "touch") return;
      activePointerIdsRef.current.delete(event.pointerId);
      if (activePointerIdsRef.current.size === 0) multiTouchRef.current = false;
      const gesture = gestureRef.current;
      if (!gesture || gesture.source !== "pointer" || gesture.pointerId !== event.pointerId) return;
      endGesture("pointer", event.pointerId, performance.now(), false);
    };

    const onPointerCancel = (event: PointerEvent) => {
      if (event.pointerType !== "touch") return;
      activePointerIdsRef.current.delete(event.pointerId);
      if (activePointerIdsRef.current.size === 0) multiTouchRef.current = false;
      const gesture = gestureRef.current;
      if (!gesture || gesture.source !== "pointer" || gesture.pointerId !== event.pointerId) return;
      endGesture("pointer", event.pointerId, performance.now(), true);
    };

    const docCapturePassive = { capture: true, passive: true } as const;
    document.addEventListener("touchstart", onDocumentTouchStart, docCapturePassive);
    document.addEventListener("touchmove", onDocumentTouchMove, docCapturePassive);
    document.addEventListener("touchend", onDocumentTouchEnd, docCapturePassive);
    document.addEventListener("touchcancel", onDocumentTouchEnd, docCapturePassive);

    viewport.addEventListener("touchstart", onTouchStart, { passive: true });
    viewport.addEventListener("touchmove", onTouchMove, { passive: false });
    viewport.addEventListener("touchend", onTouchEnd, { passive: true });
    viewport.addEventListener("touchcancel", onTouchCancel, { passive: true });
    viewport.addEventListener("pointerdown", onPointerDown, { passive: true });
    viewport.addEventListener("pointermove", onPointerMove, { passive: true });
    viewport.addEventListener("pointerup", onPointerUp, { passive: true });
    viewport.addEventListener("pointercancel", onPointerCancel, { passive: true });
    viewport.addEventListener("click", onClickCapture, { capture: true });
    track.addEventListener("transitionend", onTransitionEnd);

    return () => {
      clearSettleTimer();
      document.removeEventListener("touchstart", onDocumentTouchStart, docCapturePassive);
      document.removeEventListener("touchmove", onDocumentTouchMove, docCapturePassive);
      document.removeEventListener("touchend", onDocumentTouchEnd, docCapturePassive);
      document.removeEventListener("touchcancel", onDocumentTouchEnd, docCapturePassive);

      viewport.removeEventListener("touchstart", onTouchStart);
      viewport.removeEventListener("touchmove", onTouchMove);
      viewport.removeEventListener("touchend", onTouchEnd);
      viewport.removeEventListener("touchcancel", onTouchCancel);
      viewport.removeEventListener("pointerdown", onPointerDown);
      viewport.removeEventListener("pointermove", onPointerMove);
      viewport.removeEventListener("pointerup", onPointerUp);
      viewport.removeEventListener("pointercancel", onPointerCancel);
      viewport.removeEventListener("click", onClickCapture, { capture: true });
      track.removeEventListener("transitionend", onTransitionEnd);
    };
  }, []);

  return (
    <div
      ref={viewportRef}
      className="practice-question-pager practice-question-track min-w-0 max-w-full"
      data-testid="practice-question-pager"
      data-swipe-state="idle"
      data-settle-duration-ms={reducedMotion ? 0 : SWIPE_SETTLE_DURATION_MS}
    >
      <div
        ref={trackRef}
        className="practice-question-track-inner"
        data-testid="practice-question-track"
      >
        {index > 0 ? (
          <div
            key={`slide-${index - 1}`}
            className="practice-question-slide practice-question-slide-prev"
            data-question-slide="prev"
            inert
            aria-hidden="true"
          >
            {renderQuestion(index - 1, false)}
          </div>
        ) : null}

        <div
          key={`slide-${index}`}
          className="practice-question-slide practice-question-slide-active"
          data-question-slide="active"
        >
          {renderQuestion(index, true)}
        </div>

        {index < count - 1 ? (
          <div
            key={`slide-${index + 1}`}
            className="practice-question-slide practice-question-slide-next"
            data-question-slide="next"
            inert
            aria-hidden="true"
          >
            {renderQuestion(index + 1, false)}
          </div>
        ) : null}
      </div>
    </div>
  );
}
