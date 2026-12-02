export interface SelectOption {
  value: string;
  label: string;
  badge?: string | number;
  keywords?: readonly string[];
  disabled?: boolean;
}

export interface PopoverRect {
  top: number;
  left: number;
  width: number;
  height: number;
  bottom: number;
  right: number;
}

export interface PopoverPlacement {
  left: number;
  top: number;
  width: number;
  maxHeight: number;
  placement: "bottom" | "top";
}

/**
 * Case-insensitive substring filter across option label, value, and optional keywords.
 */
export function filterSelectOptions(
  options: readonly SelectOption[],
  query: string
): SelectOption[] {
  const normalized = query.trim().toLowerCase();
  if (!normalized) return [...options];
  return options.filter((option) => {
    if (option.label.toLowerCase().includes(normalized)) return true;
    if (option.value.toLowerCase().includes(normalized)) return true;
    if (option.keywords?.some((keyword) => keyword.toLowerCase().includes(normalized))) {
      return true;
    }
    return false;
  });
}

/**
 * Finds the next non-disabled option index when moving with ArrowDown (+1) or ArrowUp (-1).
 */
export function findNextEnabledIndex(
  options: readonly SelectOption[],
  currentIndex: number,
  direction: 1 | -1
): number {
  const count = options.length;
  if (count === 0) return -1;
  const start =
    currentIndex >= 0 && currentIndex < count
      ? currentIndex
      : direction === 1
        ? -1
        : count;
  for (let step = 1; step <= count; step += 1) {
    const candidate = (start + direction * step + count * 2) % count;
    if (!options[candidate]?.disabled) {
      return candidate;
    }
  }
  return -1;
}

/**
 * Finds the first or last non-disabled option index for Home / End navigation.
 */
export function findBoundaryEnabledIndex(
  options: readonly SelectOption[],
  boundary: "first" | "last"
): number {
  if (options.length === 0) return -1;
  if (boundary === "first") {
    return options.findIndex((option) => !option.disabled);
  }
  for (let index = options.length - 1; index >= 0; index -= 1) {
    if (!options[index]?.disabled) return index;
  }
  return -1;
}

/**
 * Returns whether the trimmed query already matches an option label or value (case-insensitive).
 */
export function hasExactOptionMatch(
  options: readonly SelectOption[],
  rawValue: string
): boolean {
  const normalized = rawValue.trim().toLowerCase();
  if (!normalized) return false;
  return options.some(
    (option) =>
      option.label.trim().toLowerCase() === normalized ||
      option.value.trim().toLowerCase() === normalized
  );
}

/**
 * Computes collision-aware popover coordinates within the viewport, flipping above the
 * trigger when space below is tight and converting to host-local coordinates when
 * portaled into a dialog overlay host.
 */
export function computePopoverPosition(params: {
  triggerRect: PopoverRect;
  viewportWidth: number;
  viewportHeight: number;
  hostRect?: { left: number; top: number } | null;
  preferredMaxHeight?: number;
  minWidth?: number;
  maxWidth?: number;
  gap?: number;
  margin?: number;
}): PopoverPlacement {
  const {
    triggerRect,
    viewportWidth,
    viewportHeight,
    hostRect = null,
    preferredMaxHeight = 288,
    minWidth = 176,
    maxWidth = 360,
    gap = 4,
    margin = 8,
  } = params;

  const availableViewportWidth = Math.max(120, viewportWidth - margin * 2);
  const desiredWidth = Math.max(triggerRect.width, minWidth);
  const width = Math.min(desiredWidth, maxWidth, availableViewportWidth);

  const clampedLeft = Math.max(
    margin,
    Math.min(triggerRect.left, viewportWidth - margin - width)
  );

  const spaceBelow = Math.max(0, viewportHeight - triggerRect.bottom - gap - margin);
  const spaceAbove = Math.max(0, triggerRect.top - gap - margin);
  const minComfortableHeight = 160;
  const openAbove = spaceBelow < minComfortableHeight && spaceAbove > spaceBelow;
  const placement: "bottom" | "top" = openAbove ? "top" : "bottom";
  const maxHeight = Math.max(
    112,
    Math.min(preferredMaxHeight, openAbove ? spaceAbove : spaceBelow)
  );

  const viewportTop = openAbove
    ? Math.max(margin, triggerRect.top - gap - maxHeight)
    : triggerRect.bottom + gap;

  const offsetX = hostRect ? hostRect.left : 0;
  const offsetY = hostRect ? hostRect.top : 0;

  return {
    left: Math.round(clampedLeft - offsetX),
    top: Math.round(viewportTop - offsetY),
    width: Math.round(width),
    maxHeight: Math.round(maxHeight),
    placement,
  };
}
