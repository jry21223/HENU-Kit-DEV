export interface AskAiDesktopSize {
  width: number;
  height: number;
}

export interface AskAiViewportSize {
  width: number;
  height: number;
}

export interface AskAiStoredSizePreference {
  version: 1;
  desktop?: AskAiDesktopSize;
  mobileHeightRatio?: number;
}

export type AskAiResizeDirection = "left" | "top" | "top-left" | "mobile-top";

export interface AskAiDesktopBounds {
  minWidth: number;
  maxWidth: number;
  minHeight: number;
  maxHeight: number;
}

export interface AskAiMobileBounds {
  minHeight: number;
  maxHeight: number;
  defaultHeight: number;
}

export const ASK_AI_SIZE_STORAGE_KEY = "henukit.practice.ask_ai_size.v1";
export const ASK_AI_SIZE_STORAGE_VERSION = 1;
export const ASK_AI_DESKTOP_BREAKPOINT = 768;

export const ASK_AI_DESKTOP_MIN_WIDTH = 340;
export const ASK_AI_DESKTOP_MIN_HEIGHT = 360;
/** Horizontal margin reserved for right-6 (24px) plus left safety margin (24px). */
export const ASK_AI_DESKTOP_HORIZONTAL_MARGIN = 48;
/** Vertical margin reserved for bottom-6 (24px) plus top navbar clearance (64px). */
export const ASK_AI_DESKTOP_VERTICAL_MARGIN = 88;

export const ASK_AI_DESKTOP_DEFAULT_SIZE: AskAiDesktopSize = {
  width: 436,
  height: 620,
};

export const ASK_AI_DESKTOP_EXPANDED_SIZE: AskAiDesktopSize = {
  width: 760,
  height: 760,
};

export const ASK_AI_MOBILE_MIN_RATIO = 0.45;
export const ASK_AI_MOBILE_MAX_RATIO = 0.92;
export const ASK_AI_MOBILE_DEFAULT_RATIO = 0.8;
export const ASK_AI_MOBILE_DEFAULT_MAX_PX = 640;
export const ASK_AI_MOBILE_TOP_SAFETY_PX = 12;

export const ASK_AI_KEYBOARD_STEP_PX = 24;
export const ASK_AI_KEYBOARD_LARGE_STEP_PX = 48;

function clampNumber(value: number, min: number, max: number): number {
  if (!Number.isFinite(value)) return min;
  if (max <= min) return max;
  return Math.min(max, Math.max(min, value));
}

function isFinitePositive(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value) && value > 0;
}

export function getDesktopBounds(viewport: AskAiViewportSize): AskAiDesktopBounds {
  const safeViewportW = isFinitePositive(viewport.width) ? viewport.width : 1440;
  const safeViewportH = isFinitePositive(viewport.height) ? viewport.height : 900;

  const maxWidth = Math.max(240, Math.floor(safeViewportW - ASK_AI_DESKTOP_HORIZONTAL_MARGIN));
  const maxHeight = Math.max(240, Math.floor(safeViewportH - ASK_AI_DESKTOP_VERTICAL_MARGIN));

  const minWidth = Math.min(ASK_AI_DESKTOP_MIN_WIDTH, maxWidth);
  const minHeight = Math.min(ASK_AI_DESKTOP_MIN_HEIGHT, maxHeight);

  return { minWidth, maxWidth, minHeight, maxHeight };
}

export function clampDesktopSize(
  size: AskAiDesktopSize,
  viewport: AskAiViewportSize
): AskAiDesktopSize {
  const bounds = getDesktopBounds(viewport);
  return {
    width: Math.round(clampNumber(size.width, bounds.minWidth, bounds.maxWidth)),
    height: Math.round(clampNumber(size.height, bounds.minHeight, bounds.maxHeight)),
  };
}

export function getDefaultDesktopSize(viewport: AskAiViewportSize): AskAiDesktopSize {
  return clampDesktopSize(ASK_AI_DESKTOP_DEFAULT_SIZE, viewport);
}

export function getExpandedDesktopSize(viewport: AskAiViewportSize): AskAiDesktopSize {
  return clampDesktopSize(ASK_AI_DESKTOP_EXPANDED_SIZE, viewport);
}

export function isDesktopSizeExpanded(
  size: AskAiDesktopSize,
  viewport: AskAiViewportSize
): boolean {
  const expanded = getExpandedDesktopSize(viewport);
  const current = clampDesktopSize(size, viewport);
  const defaultSize = getDefaultDesktopSize(viewport);

  // On viewports where expanded and default converge, treat as not expanded.
  if (
    expanded.width <= defaultSize.width + 24 &&
    expanded.height <= defaultSize.height + 24
  ) {
    return false;
  }

  return current.width >= expanded.width - 24 && current.height >= expanded.height - 24;
}

export function toggleDesktopSize(
  current: AskAiDesktopSize,
  viewport: AskAiViewportSize
): AskAiDesktopSize {
  return isDesktopSizeExpanded(current, viewport)
    ? getDefaultDesktopSize(viewport)
    : getExpandedDesktopSize(viewport);
}

export function getMobileBounds(
  viewportHeight: number,
  safeAreaTopPx = 0,
  defaultRatio = ASK_AI_MOBILE_DEFAULT_RATIO
): AskAiMobileBounds {
  const safeHeight = isFinitePositive(viewportHeight) ? viewportHeight : 844;
  const safeTop = typeof safeAreaTopPx === "number" && Number.isFinite(safeAreaTopPx) && safeAreaTopPx > 0
    ? safeAreaTopPx
    : 0;

  const hardMax = Math.max(240, Math.floor(safeHeight - safeTop - ASK_AI_MOBILE_TOP_SAFETY_PX));
  const maxHeight = Math.min(hardMax, Math.floor(safeHeight * ASK_AI_MOBILE_MAX_RATIO));
  const rawMin = Math.round(safeHeight * ASK_AI_MOBILE_MIN_RATIO);
  const minHeight = Math.min(maxHeight, Math.max(240, rawMin));
  const defaultHeight = Math.round(
    clampNumber(
      Math.min(ASK_AI_MOBILE_DEFAULT_MAX_PX, safeHeight * defaultRatio),
      minHeight,
      maxHeight
    )
  );

  return { minHeight, maxHeight, defaultHeight };
}

export function clampMobileHeightRatio(ratio: number): number {
  return Number(clampNumber(ratio, ASK_AI_MOBILE_MIN_RATIO, ASK_AI_MOBILE_MAX_RATIO).toFixed(4));
}

export function resolveMobileHeightPx(
  ratio: number | null | undefined,
  viewportHeight: number,
  safeAreaTopPx = 0
): number {
  const bounds = getMobileBounds(viewportHeight, safeAreaTopPx);
  if (!isFinitePositive(ratio)) {
    return bounds.defaultHeight;
  }
  const safeHeight = isFinitePositive(viewportHeight) ? viewportHeight : 844;
  const desired = safeHeight * clampMobileHeightRatio(ratio);
  return Math.round(clampNumber(desired, bounds.minHeight, bounds.maxHeight));
}

export function computeDesktopResizeDelta(params: {
  direction: Exclude<AskAiResizeDirection, "mobile-top">;
  startSize: AskAiDesktopSize;
  deltaX: number;
  deltaY: number;
  viewport: AskAiViewportSize;
}): AskAiDesktopSize {
  const { direction, startSize, deltaX, deltaY, viewport } = params;
  // Panel is anchored bottom-right: dragging left (-dx) widens, dragging up (-dy) heightens.
  const nextWidth =
    direction === "left" || direction === "top-left"
      ? startSize.width - deltaX
      : startSize.width;
  const nextHeight =
    direction === "top" || direction === "top-left"
      ? startSize.height - deltaY
      : startSize.height;

  return clampDesktopSize({ width: nextWidth, height: nextHeight }, viewport);
}

export function computeMobileResizeRatio(params: {
  startHeightPx: number;
  deltaY: number;
  viewportHeight: number;
  safeAreaTopPx?: number;
}): { heightPx: number; ratio: number } {
  const bounds = getMobileBounds(params.viewportHeight, params.safeAreaTopPx);
  // Bottom drawer: dragging up (-dy) increases height.
  const nextPx = Math.round(
    clampNumber(params.startHeightPx - params.deltaY, bounds.minHeight, bounds.maxHeight)
  );
  const safeHeight = isFinitePositive(params.viewportHeight) ? params.viewportHeight : 844;
  return {
    heightPx: nextPx,
    ratio: clampMobileHeightRatio(nextPx / safeHeight),
  };
}

export function parseAskAiSizePreference(raw: string | null): AskAiStoredSizePreference {
  if (!raw) {
    return { version: ASK_AI_SIZE_STORAGE_VERSION };
  }
  try {
    const parsed = JSON.parse(raw) as Record<string, unknown> | null;
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      return { version: ASK_AI_SIZE_STORAGE_VERSION };
    }
    if (parsed.version !== ASK_AI_SIZE_STORAGE_VERSION) {
      return { version: ASK_AI_SIZE_STORAGE_VERSION };
    }

    const result: AskAiStoredSizePreference = { version: ASK_AI_SIZE_STORAGE_VERSION };

    const desktop = parsed.desktop;
    if (desktop && typeof desktop === "object" && !Array.isArray(desktop)) {
      const record = desktop as Record<string, unknown>;
      if (isFinitePositive(record.width) && isFinitePositive(record.height)) {
        result.desktop = {
          width: Math.round(record.width),
          height: Math.round(record.height),
        };
      }
    }

    if (isFinitePositive(parsed.mobileHeightRatio)) {
      result.mobileHeightRatio = clampMobileHeightRatio(parsed.mobileHeightRatio);
    }

    return result;
  } catch {
    return { version: ASK_AI_SIZE_STORAGE_VERSION };
  }
}

export function readAskAiSizePreference(
  storage?: Pick<Storage, "getItem">
): AskAiStoredSizePreference {
  try {
    const target =
      storage ?? (typeof window !== "undefined" ? window.localStorage : undefined);
    if (!target) return { version: ASK_AI_SIZE_STORAGE_VERSION };
    return parseAskAiSizePreference(target.getItem(ASK_AI_SIZE_STORAGE_KEY));
  } catch {
    return { version: ASK_AI_SIZE_STORAGE_VERSION };
  }
}

export function writeAskAiSizePreference(
  preference: AskAiStoredSizePreference,
  storage?: Pick<Storage, "setItem">
): boolean {
  try {
    const target =
      storage ?? (typeof window !== "undefined" ? window.localStorage : undefined);
    if (!target) return false;
    const sanitized: AskAiStoredSizePreference = {
      version: ASK_AI_SIZE_STORAGE_VERSION,
      ...(preference.desktop &&
      isFinitePositive(preference.desktop.width) &&
      isFinitePositive(preference.desktop.height)
        ? {
            desktop: {
              width: Math.round(preference.desktop.width),
              height: Math.round(preference.desktop.height),
            },
          }
        : {}),
      ...(isFinitePositive(preference.mobileHeightRatio)
        ? { mobileHeightRatio: clampMobileHeightRatio(preference.mobileHeightRatio) }
        : {}),
    };
    target.setItem(ASK_AI_SIZE_STORAGE_KEY, JSON.stringify(sanitized));
    return true;
  } catch {
    return false;
  }
}

export function getStoredDesktopSize(
  preference: AskAiStoredSizePreference,
  viewport: AskAiViewportSize
): AskAiDesktopSize {
  if (!preference.desktop) {
    return getDefaultDesktopSize(viewport);
  }
  return clampDesktopSize(preference.desktop, viewport);
}
